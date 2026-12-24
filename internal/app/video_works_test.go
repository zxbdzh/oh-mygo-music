package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/upload"
)

func videoTestFile(t *testing.T, w *videoWork, portrait bool) {
	t.Helper()
	v := &w.Versions[videoVersionIndex(portrait)]
	v.Output = filepath.Join(t.TempDir(), "test.mp4")
	if err := os.WriteFile(v.Output, []byte("test video"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(v.Output)
	if err != nil {
		t.Fatal(err)
	}
	v.State, v.Size, v.Modified = videoReady, info.Size(), info.ModTime().UnixNano()
}

// 按默认和最小窗口检查作品、制作、投稿以及二次确认布局，不访问平台或启动编码器。
func TestVideoWorkFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, size := range [][2]float32{{1180, 780}, {880, 580}} {
		a := newTestApp()
		ch := posts(a)
		a.art = newArtCache(a.post)
		tracks := framesTracks(a)
		a.pl.Cue(tracks)
		a.pl.SetLyrics(nil)
		a.restoreVideoWorks(filepath.Join(t.TempDir(), "works.json"))
		a.settings.StageStyle = "cadenza"
		a.settings.UploadSignedIn = map[string]bool{"bilibili": true}
		a.uploadPreset("bilibili").Description = "《{song}》\n{artist} · Polar Night"
		for _, tr := range tracks[1:4] {
			a.openStageVideoExport(tr)
		}
		a.videoWorks[0].Results["douyin"] = &uploadResult{State: uploadUncertain}
		a.openStageVideoExport(tracks[0])
		w := a.stageVideoDraft.work
		tt := ui.NewTester(a.view, size[0], size[1])
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		frame := func(name string) {
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("video-%s-%.0f.png", name, size[0]), tt.Image())
		}
		frame("editor")
		if err := tt.Click(T("Video preview position")); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(T("Use Frame as Cover")); err != nil {
			t.Fatal(err)
		}
		frame("cover")
		if err := tt.Click(T("Tall 9:16")); err != nil {
			t.Fatal(err)
		}
		frame("portrait")
		videoTestFile(t, w, false)
		// 选帧封面与成片一同保存，否则投稿校验会拦截确认框。
		cover, err := stagePreviewFiles.ReadFile("stagepreviews/cadenza.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if err := atomicWrite(a.videoCoverPath(w, false), cover); err != nil {
			t.Fatal(err)
		}
		w.Versions[0].HasCover = true
		a.open(route{page: pageVideoWorks})
		// 让作品页真正从临时文件加载选帧封面，不把异步加载前的占位框截进图里。
		settled(tt)
		until(t, ch, func() bool { return len(a.art.busy) == 0 })
		frame("works")
		a.openVideoPublish(w)
		frame("publish")
		a.confirmVideoWorkUpload(w, uploadPlatforms[0])
		if a.uploadAsk == nil || len(a.uploadQueue) != 0 {
			t.Fatal("未停在投稿确认页")
		}
		frame("confirm")
	}
}

// 小窗放大精剪仍须同时看得到帧、时间轴和底部操作，帮助不应被上层视频裁切。
func TestVideoClipFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	defer i18n.SetLanguage(previous)
	i18n.SetLanguage(i18n.Chinese)
	a, tt, posted := videoPreviewFixture(t)
	tt.SetDark(true)
	tt.Resize(1280, 840)
	settled(tt)
	clickShare(t, tt, T("Clip"))
	e := a.videoPreview.editor
	until(t, posted, func() bool { tt.Frame(); return !e.t.loading })
	e.t.setRange(5*time.Second, 18*time.Second)
	e.t.seek(12 * time.Second)
	e.t.cover(true)
	capture := func(name string) {
		settled(tt)
		saveFrame(t, dir, "video-clip-"+name+".png", tt.Image())
	}
	capture("1280")
	tt.Resize(880, 580)
	settled(tt)
	clickShare(t, tt, T("Expand timeline"))
	capture("880")
	clickShare(t, tt, T("Clip shortcuts"))
	capture("help")
}
// 专辑图失效的草稿仍有样式预览，已导出的封面到达后应替换它。
func TestVideoWorkThumbnail(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.art = newArtCache(a.post)
	a.restoreVideoWorks(filepath.Join(t.TempDir(), "works.json"))
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	w.Track.Album.ImageURL = "cover:expired"
	a.art.art[sized(w.Track.Album.ImageURL, 600)] = &artwork{failed: true}
	w.Versions[0].Style = "cadenza"
	if got := a.videoWorkThumbnail(w); got == nil || got != stagePreviews()["cadenza"] {
		t.Fatal("专辑图失效后未使用样式预览")
	}
	videoTestFile(t, w, false)
	cover, err := stagePreviewFiles.ReadFile("stagepreviews/classic.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(a.videoCoverPath(w, false), cover); err != nil {
		t.Fatal(err)
	}
	w.Versions[0].HasCover = true
	var thumb *ui.Bitmap
	tt := ui.NewTester(func() {
		ui.Dynamic(func() { thumb = a.videoWorkThumbnail(w) })
	}, 320, 180)
	tt.Frame()
	until(t, ch, func() bool { return len(a.art.busy) == 0 })
	tt.Frame()
	if thumb == nil || thumb == stagePreviews()["cadenza"] {
		t.Fatal("异步到达的成片封面未显示")
	}
}

// 窄窗里长标题不能把末尾筛选项、版本入口和编辑区的开关挤出可点击范围。
func TestVideoProjectVersionNavigation(t *testing.T) {
	a := newTestApp()
	tr := stageVideoTestTrack()
	tr.Name = strings.Repeat("Across the Northern Lights ", 4) + "Live"
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.openStageVideoExport(tr)
	w := a.stageVideoDraft.work
	videoTestFile(t, w, false)
	a.open(route{page: pageVideoWorks})
	tt := ui.NewTester(a.view, 760, 580)
	tt.SetDark(true)
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	// 单点中心在窗口内时仍可能有半个按钮被裁掉。
	if r, ok := tt.Find(T("Completed")); !ok || r.X+r.W > 760 {
		t.Fatalf("末尾筛选按钮超出窗口 %v", r)
	}
	click(T("Draft"))
	show := T("Show versions") + " · " + tr.Name
	if _, ok := tt.Find(show); ok {
		t.Fatal("切到草稿后仍显示已导出作品")
	}
	click(T("Completed"))
	click(show)
	editPortrait := Tf("Edit %s", videoShape(true))
	click(show)
	if _, ok := tt.Find(editPortrait); ok {
		t.Fatal("收起作品后仍能操作竖屏版本")
	}
	click(show)
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	settled(tt)
	saveHoverFrame(t, tt, "video-project-versions")
	click(editPortrait)
	if a.route.page != pageVideoEditor || a.stageVideoDraft.work != w || !a.stageVideoDraft.portrait {
		t.Fatal("没有打开所选作品的竖屏版本")
	}
	saveHoverFrame(t, tt, "video-project-portrait")
	linked := w.Linked
	click(T("Link styles"))
	if w.Linked == linked {
		t.Fatal("未切换样式同步")
	}
}

// 关闭片段必须恢复整首；片段的第一帧歌词、节拍与频谱都要从音频起点开始。
func TestVideoClipClock(t *testing.T) {
	d := stageVideoDraft{clip: true, clipStart: 1500 * time.Millisecond, clipEnd: 4 * time.Second, cover: "frame", coverAt: 1500 * time.Millisecond, fadeInMs: 250, fadeOutMs: 500}
	job := stageVideoJob{options: stageVideoOptionsOf(d), levels: make([][player.Bands]float32, 50)}
	job.levels[48][0] = .75
	clock := job.frameClock(3)
	if clock.Pos != 1.6 || clock.Media != clock.Pos || len(clock.Levels) == 0 || clock.Levels[0] != .75 || job.options.coverAt-job.options.clipStart != 0 {
		t.Fatalf("时间轴不一致 %+v", clock)
	}
	if retry := stageVideoOptionsOf(retryStageVideoDraft(&job)); retry.fadeInMs != 250 || retry.fadeOutMs != 500 || retry.coverAt != d.coverAt || retry.clipStart != d.clipStart {
		t.Fatalf("重试丢失剪辑参数 %+v", retry)
	}
	d.clip = false
	if o := stageVideoOptionsOf(d); o.clipStart != 0 || o.clipEnd != 0 || o.fadeInMs != 0 || o.fadeOutMs != 0 {
		t.Fatalf("整首仍然截断 %+v", o)
	}
}

// 双版必须串行启动，首版取消或失败不得卡住第二版，迟到回调也不能覆盖新版状态。
func TestVideoWorkSerialExport(t *testing.T) {
	oldStart, oldSave, oldFind := startStageVideoFunc, saveStageVideoAs, findStageVideoFFmpeg
	t.Cleanup(func() { startStageVideoFunc, saveStageVideoAs, findStageVideoFFmpeg = oldStart, oldSave, oldFind })
	findStageVideoFFmpeg = func(string) (string, bool) { return "ffmpeg", true }
	for _, mode := range []string{"cancel", "fail", "start", "success"} {
		a := newTestApp()
		a.openStageVideoExport(stageVideoTestTrack())
		w := a.stageVideoDraft.work
		w.Versions[1].Height = 720
		w.Versions[1].Clip, w.Versions[1].ClipStart, w.Versions[1].ClipEnd = true, time.Second, 5*time.Second
		dir := t.TempDir()
		saveStageVideoAs = func(_ *app, name, _ string) (string, error) { return filepath.Join(dir, name), nil }
		var calls []stageVideoOptions
		startStageVideoFunc = func(a *app, tr music.Track, out string, o stageVideoOptions) (*stageVideoJob, error) {
			if a.stageVideo != nil {
				t.Fatal("两个版本同时开始")
			}
			calls = append(calls, o)
			if mode == "start" && !o.portrait {
				return nil, errors.New("start")
			}
			if err := os.WriteFile(out, []byte("fake"), 0600); err != nil {
				t.Fatal(err)
			}
			return &stageVideoJob{track: tr, outputPath: out, options: o, recordDone: make(chan struct{})}, nil
		}
		a.exportVideoWork(&a.stageVideoDraft, -1)
		if mode != "start" {
			if len(calls) != 1 || len(a.stageVideoQueue) != 1 || w.Versions[1].State != videoQueued {
				t.Fatal("第二版未排队")
			}
			first := a.stageVideo
			switch mode {
			case "cancel":
				first.task.cancel()
			case "fail":
				a.finishStageVideoRecording(first, errors.New("encode"))
			case "success":
				a.finishStageVideoRecording(first, nil)
			}
			a.finishStageVideoRecording(first, nil)
		}
		if len(calls) != 2 || calls[0].portrait || !calls[1].portrait || calls[1].height != 720 || calls[1].clipStart != time.Second || a.stageVideo == nil {
			t.Fatalf("%s 启动顺序或切片错误 %+v", mode, calls)
		}
		a.finishStageVideoRecording(a.stageVideo, nil)
		want := map[string]string{"cancel": videoCanceled, "fail": videoFailed, "start": videoFailed, "success": videoReady}
		if w.busy() || w.Versions[0].State != want[mode] || !w.Versions[1].fileReady() || len(a.uploadQueue) != 0 || a.stageVideo != nil {
			t.Fatalf("%s 结束状态错误 %+v", mode, w.Versions)
		}
	}
}

// 取消编码器下载必须撤销同一批的两个版本，不得在草稿恢复时偷偷重启。
func TestVideoWorkCancelDownload(t *testing.T) {
	oldFind, oldSave := findStageVideoFFmpeg, saveStageVideoAs
	t.Cleanup(func() { findStageVideoFFmpeg, saveStageVideoAs = oldFind, oldSave })
	findStageVideoFFmpeg = func(string) (string, bool) { return "", false }
	saveStageVideoAs = func(_ *app, name, _ string) (string, error) { return name, nil }
	a := newTestApp()
	a.openStageVideoExport(stageVideoTestTrack())
	a.exportVideoWork(&a.stageVideoDraft, -1)
	if len(a.stageVideoQueue) != 1 || a.stageVideoDownload == nil || a.stageVideoDownload.draft.portrait {
		t.Fatal("第二版覆盖了下载确认")
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Cancel")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.stageVideoDownload != nil || len(a.stageVideoQueue) != 0 || a.stageVideoDraft.work.busy() || len(a.backgroundTasks) != 0 {
		t.Fatal("取消下载后仍在等待或导出")
	}
}

// 任务卡展开或收起时都不能截走右侧核对按钮的点击，取消核对不应上传或清理失败记录。
func TestVideoWorkReviewWithBackgroundTasks(t *testing.T) {
	a := newTestApp()
	a.settings.UploadSignedIn = map[string]bool{"bilibili": true}
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	videoTestFile(t, w, false)
	a.openVideoPublish(w)
	u := a.attachVideoUpload(a.newBackgroundTask(w.Track.Name, T("Stage video")), w.Track, w.Versions[0].Output, nil)
	u.work = w
	r := &uploadResult{State: uploadFailed, problem: upload.FormDescription}
	w.Results["bilibili"], u.results["bilibili"] = r, r
	a.setUploadOutcome(u)
	tt := ui.NewTester(a.view, 1180, 780)
	for _, size := range [][2]float32{{1180, 780}, {880, 580}, {2560, 1392}} {
		tt.Resize(size[0], size[1])
		settled(tt)
		for _, open := range []bool{true, false} {
			if a.backgroundTasksOpen != open {
				t.Fatal("task toggle did not change the panel")
			}
			if err := tt.Click(T("Retry upload") + " · " + T(platformName("bilibili"))); err != nil || a.uploadAsk == nil {
				t.Fatalf("%.0f px, tasks open=%t: review blocked (%v)", size[0], open, err)
			}
			settled(tt)
			if err := tt.Click(T("Cancel")); err != nil || a.uploadAsk != nil || len(a.uploadQueue) != 0 || w.Results["bilibili"] != r {
				t.Fatalf("cancel changed the failed post: %v", err)
			}
			settled(tt)
			if err := tt.Click(T("Background Tasks") + " (1)"); err != nil {
				t.Fatal(err)
			}
			settled(tt)
		}
	}
}

// 作品入口与任务卡共用平台锁，重启后必须先核对，确认未收到也不能自动再发。
func TestVideoWorkPublicConfirmation(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "works.json")
	a.restoreVideoWorks(path)
	tr := stageVideoTestTrack()
	tr.URL, tr.Album.ImageURL = "secret-track", "secret-art"
	a.settings.StageBackgroundURL = "https://example.test/secret-background"
	a.openStageVideoExport(tr)
	w := a.stageVideoDraft.work
	videoTestFile(t, w, false)
	videoTestFile(t, w, true)
	a.settings.UploadSignedIn = map[string]bool{"bilibili": true, "douyin": true}
	a.settings.UploadSkipPublicConfirm = true
	a.openVideoPublish(w)
	ch := posts(a)
	var calls []uploadAttempt
	fakeUpload(t, func(ctx context.Context, attempt uploadAttempt, progress upload.Progress) error {
		calls = append(calls, attempt)
		if err := progress(upload.Submitting); err != nil {
			return err
		}
		return errors.New("timeout")
	})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	click(T("Title"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("New title")
	settled(tt)
	if w.Posts["bilibili"].Title != "New title" || w.Posts["douyin"].Title == "New title" || a.settings.UploadPresets["bilibili"] != nil {
		t.Fatal("平台文案没有独立保存")
	}
	label := T("Review Post") + " · " + T(platformName("bilibili"))
	click(label)
	if a.uploadAsk == nil || len(a.uploadQueue) > 0 {
		t.Fatal("未确认便发起投稿")
	}
	if button, ok := tt.Find(T("Publish publicly")); ok {
		tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
		settled(tt)
		if len(a.uploadQueue) != 0 || a.uploadAsk == nil {
			t.Fatal("未勾选确认就开始投稿")
		}
	}
	click(T("Cancel"))
	if a.uploadAsk != nil || len(w.Results) != 0 {
		t.Fatal("取消确认改变了投稿状态")
	}
	click(label)
	click(T("Publishing Settings"))
	if a.uploadAsk != nil || a.route.page != pageSettings || a.settingsPage != "upload" {
		t.Fatal("upload confirmation blocked the settings page")
	}
	a.back()
	settled(tt)
	click(label)
	click(T("I checked the account, video, cover and attribution"))
	click(T("Publish publicly"))
	until(t, ch, func() bool { return len(a.uploadQueue) == 0 })
	if len(calls) != 1 || calls[0].fields.title != "New title" || calls[0].platform != "bilibili" || calls[0].video != w.Versions[0].Output || w.Results["bilibili"].State != uploadUncertain {
		t.Fatalf("投稿快照或回执错误 %+v", calls)
	}
	a.removeBackgroundTask(a.backgroundTasks[0])
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "secret-") {
		t.Fatal("作品泄漏链接或未能保存")
	}
	b := newTestApp()
	b.settings.UploadSignedIn = a.settings.UploadSignedIn
	b.restoreVideoWorks(path)
	if len(b.videoWorks) != 1 || len(b.uploadQueue) != 0 || len(b.backgroundTasks) != 0 {
		t.Fatal("重启错误地启动了投递")
	}
	restored := b.videoWorks[0]
	restored.Posts["bilibili"].Portrait = true
	b.confirmVideoWorkUpload(restored, uploadPlatforms[0])
	if b.uploadAsk != nil {
		t.Fatal("换画幅绕过了待核对状态")
	}
	b.reviewVideoWorkUpload(restored, uploadPlatforms[0])
	if b.uploadAsk == nil || b.uploadAsk.review == nil {
		t.Fatal("重启后无法核对")
	}
	b.resolveUpload(b.uploadAsk.upload, "bilibili", false)
	b.uploadAsk = nil
	b.confirmVideoWorkUpload(restored, uploadPlatforms[0])
	if b.uploadAsk == nil || !slices.Equal(b.uploadAsk.targets, []string{"bilibili"}) || len(b.uploadQueue) != 0 {
		t.Fatal("核对后应只解锁该平台的确认")
	}
}

// 拖动片段、选帧后切到另一版再重启，原版范围和封面不能丢失或互相覆盖。
func TestVideoWorkClipDraft(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "works.json")
	a.restoreVideoWorks(path)
	a.openStageVideoExport(stageVideoTestTrack())
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click(T("Clip")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	bar, ok := tt.Find(T("Clip timeline"))
	if !ok {
		t.Fatal("找不到片段控件")
	}
	y := bar.Y + clipWaveTop + 8
	tt.Drag(ui.Point{X: bar.X + 2, Y: y}, ui.Point{X: bar.X + bar.W*.25, Y: y})
	settled(tt)
	e := a.videoPreview.editor
	if e == nil || e.t.head != e.t.start || a.videoPreview.position.Peek() != e.t.head.Seconds() {
		t.Fatal("拖动手柄时画面与指针不一致")
	}
	at := ui.Point{X: bar.X + bar.W/2, Y: bar.Y + 8}
	tt.Press(at, 0)
	tt.Release(at)
	e.t.cover(true)
	e.t.fade(false)
	e.t.fade(true)
	if v := a.stageVideoDraft.work.Versions[0]; v.Clip || v.Cover != "" || v.FadeInMs != 0 || v.FadeOutMs != 0 {
		t.Fatal("完成前改动写入了原版")
	}
	for _, label := range []string{"Tall 9:16", "Continue Editing", "Tall 9:16", "Finish and leave"} {
		if err := tt.Click(T(label)); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	if !a.stageVideoDraft.portrait || a.videoPreview.editor != nil {
		t.Fatal("确认剪辑后未继续切换版本")
	}
	b := newTestApp()
	b.restoreVideoWorks(path)
	if len(b.videoWorks) != 1 {
		t.Fatal("没有恢复草稿")
	}
	v := b.videoWorks[0].Versions
	if v[0].FadeInMs != 250 || v[0].FadeOutMs != 250 || v[1].FadeInMs != 0 || v[1].FadeOutMs != 0 {
		t.Fatal("横竖版淡化未独立持久化")
	}
	if !v[0].Clip || v[0].ClipStart < 5*time.Second || v[0].ClipStart > 10*time.Second || v[0].Cover != "frame" || v[0].CoverAt <= v[0].ClipStart || v[0].CoverAt >= v[0].ClipEnd || v[1].Clip || v[1].Cover != "" {
		t.Fatalf("片段或封面恢复错误 %+v", v)
	}
}

// 矮窗核对时，漏填的必填项要能直接接收输入，补全前不能进入公开投稿确认。
func TestVideoWorkFocusMissingFields(t *testing.T) {
	a := newTestApp()
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	videoTestFile(t, w, false)
	a.settings.UploadSignedIn = map[string]bool{"bilibili": true}
	post := w.Posts["bilibili"]
	post.Title, post.Tags = "", ""
	a.openVideoPost(w, "bilibili")
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	for _, field := range []string{T("Title"), T("Tags")} {
		if err := tt.Click(T("Review Post") + " · " + T(platformName("bilibili"))); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if a.uploadAsk != nil || !tt.Focused(field) {
			t.Fatalf("未停在必填项 %q", field)
		}
		tt.Type("Music")
		settled(tt)
	}
	if post.Title != "Music" || post.Tags != "Music" {
		t.Fatal("修正内容没有保存到当前平台")
	}
}

// 确认前后文件被换掉或者账号失效都不得上传，提交检查点写入失败也必须停在点击前。
func TestVideoWorkUploadGuards(t *testing.T) {
	a := newTestApp()
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	videoTestFile(t, w, false)
	p := uploadPlatforms[0]
	a.confirmVideoWorkUpload(w, p)
	if a.uploadAsk != nil {
		t.Fatal("未确认账号就可以投稿")
	}
	a.settings.UploadSignedIn = map[string]bool{p.id: true}
	a.confirmVideoWorkUpload(w, p)
	ask := a.uploadAsk
	if ask == nil {
		t.Fatal("没有确认页")
	}
	if err := os.WriteFile(w.Versions[0].Output, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	ask.run(ask.targets)
	if len(a.backgroundTasks) != 0 {
		t.Fatal("错误上传了替换过的文件")
	}
	a.uploadAsk = nil
	videoTestFile(t, w, false)
	a.videoWorkPath = filepath.Join(w.Versions[0].Output, "invalid.json")
	ch := posts(a)
	clicked := false
	fakeUpload(t, func(ctx context.Context, attempt uploadAttempt, progress upload.Progress) error {
		if err := progress(upload.Submitting); err != nil {
			return err
		}
		clicked = true
		return nil
	})
	a.confirmVideoWorkUpload(w, p)
	a.uploadAsk.run(a.uploadAsk.targets)
	until(t, ch, func() bool { return len(a.uploadQueue) == 0 })
	if clicked || !errors.Is(w.Results[p.id].problem, errUploadCheckpoint) {
		t.Fatal("作品写入失败仍然提交")
	}
}

// 排队时新出现的文件没有得到覆盖授权，不能让后续版本碰到它。
func TestVideoWorkOccupiedQueuePath(t *testing.T) {
	a := newTestApp()
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	a.stageVideo = &stageVideoJob{}
	path := filepath.Join(t.TempDir(), "queued.mp4")
	a.startStageVideoTask(w.draft(false), path)
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	a.stageVideo = nil
	oldFind, oldStart := findStageVideoFFmpeg, startStageVideoFunc
	t.Cleanup(func() { findStageVideoFFmpeg, startStageVideoFunc = oldFind, oldStart })
	findStageVideoFFmpeg = func(string) (string, bool) { return "ffmpeg", true }
	startStageVideoFunc = func(*app, music.Track, string, stageVideoOptions) (*stageVideoJob, error) {
		t.Fatal("排队后出现的新文件仍被覆盖")
		return nil, nil
	}
	a.startNextStageVideo()
	if w.busy() || len(a.stageVideoQueue) > 0 || w.Versions[0].State != videoCanceled {
		t.Fatal("目标路径冲突卡住队列")
	}
}

// 退出时尚在导出的版本和正在提交的稿件只恢复状态，不重启导出或重复投稿。
func TestVideoWorkRestoreInterrupted(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "works.json")
	a.restoreVideoWorks(path)
	a.openStageVideoExport(stageVideoTestTrack())
	w := a.stageVideoDraft.work
	w.Versions[0].State, w.Versions[1].State = videoQueued, videoRunning
	w.Results["douyin"] = &uploadResult{State: uploadActive, Step: upload.Submitting}
	w.Results["bilibili"] = &uploadResult{State: uploadConfirmed}
	if !a.saveVideoWorks() {
		t.Fatal("记录没有保存")
	}
	b := newTestApp()
	b.restoreVideoWorks(path)
	r := b.videoWorks[0]
	if r.Versions[0].State != videoInterrupted || r.Versions[1].State != videoInterrupted || r.Results["douyin"].State != uploadUncertain || r.Results["bilibili"].State != uploadConfirmed || len(b.stageVideoQueue)+len(b.uploadQueue)+len(b.backgroundTasks) > 0 {
		t.Fatal("错误恢复了未完成的任务")
	}
}
