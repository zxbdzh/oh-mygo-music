package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	ds "mygo-music/internal/devicesync"
	"mygo-music/internal/i18n"
)

// 变更的尾项和录音版本也要能分辨，不能把内部 JSON 或整首歌词当预览值。
func TestDeviceDisplayValues(t *testing.T) {
	k := "song/offsets/" + syncJSON([]string{"demo", "track", "live"})
	if got := deviceLabel(k); !strings.Contains(got, "live") || strings.ContainsAny(got, "[]\"\x00") {
		t.Fatal(got)
	}
	if syncDisplay(k, "-100") != lyricOffsetLabel(-100) || syncDisplay(k, "100") == syncDisplay(k, "-100") {
		t.Fatal("lyric offset lost its direction")
	}
	cfg := completeShortcuts(nil)
	before := syncDisplay("pref/globalShortcuts", syncJSON(cfg))
	cfg.Bindings[shortcutShow] = shortcutBinding{Key: "Ctrl+Shift+H", Enabled: true}
	if after := syncDisplay("pref/globalShortcuts", syncJSON(cfg)); after == before || strings.Contains(after, "bindings") {
		t.Fatal("lost last shortcut", after)
	}
	if got := syncDisplay("song/overrides/demo\x00track", `{"lyrics":{"provider":"demo","lrc":"private lyric data"}}`); !strings.Contains(got, "demo") || strings.Contains(got, "private") {
		t.Fatal("unexpected override preview", got)
	}
}

func reviewFixture() *devicePlan {
	p := &devicePlan{mode: syncReview}
	p.cfg.Server, p.cfg.Directory = "https://sync.example.com/", "myMusic/"
	p.base = deviceBase{Revision: 3, Common: ds.Values{
		"pref/appearance":     `"system"`,
		"pref/lyricsOffsetMs": "0",
		"layout/order/bar":    syncJSON(layoutGroups[barKeys]),
	}}
	profile := syncJSON(syncProfile{ID: "A", Name: "Demo"})
	p.remote = ds.Values{"account/music/demo": profile}
	p.local = p.remote
	p.original = ds.Values{"account/music/demo": syncJSON(syncProfile{ID: "B"})}
	p.diffs = []ds.Difference{
		{Name: "pref/appearance", Here: `"light"`, There: `"dark"`, Conflict: true},
		{Name: "pref/reduceMotion", Here: "false", There: "true", Choice: ds.Remote},
		{Name: "pref/lyricsOffsetMs", Here: "-100", There: "200", Conflict: true},
		{Name: "pref/hidePlaybackTranslation", Here: "false", There: "true", Choice: ds.Local},
		{Name: "layout/order/source", Here: `["liked","savedAlbums","shows","stations","savedLyrics","manager"]`, There: syncJSON(layoutGroups["source"]), Choice: ds.Local},
		{Name: "layout/order/bar", Here: `["lyrics","queue","comments","volume","options"]`, There: `["queue","lyrics","comments","volume","options"]`, Conflict: true},
		{Name: "layout/sidebarWidth", Here: "260", There: "230", Choice: ds.Remote},
		{Name: "song/offsets/[\"demo\",\"1027\"]", Here: "-150", Choice: ds.Local},
	}
	return p
}

// 用同一组差异核对普通窗、小窗和浅色主题的预览，以及同步完成后的结果。
func TestDeviceReviewFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	for _, size := range []struct {
		name, lang string
		w, h       float32
		dark       bool
	}{
		{"overview", i18n.Chinese, 1152, 768, true},
		{"compact", i18n.Chinese, 880, 580, true},
		{"english", i18n.English, 880, 580, false},
	} {
		i18n.SetLanguage(size.lang)
		a := newTestApp()
		a.settingsPage = "device-sync"
		a.openSettings()
		p := reviewFixture()
		a.device.plan = p
		tt := ui.NewTester(a.view, size.w, size.h)
		tt.SetDark(size.dark)
		capture := func(suffix string) {
			bump(a.settingsRev)
			settled(tt)
			saveFrame(t, dir, size.name+suffix+".png", tt.Image())
		}
		capture("")
		a.device.review.detail = 5
		capture("-detail")
		a.device.review.detail = -1
		p.reviewPick(0, ds.Remote)
		p.reviewPick(2, ds.Local)
		p.reviewPick(5, ds.Local)
		capture("-selected")
		a.device.result, a.device.plan = deviceResults(p), nil
		capture("-done")
	}
}

// 预览里点值、撤销和筛选只改当前计划，处理最后一项后回到全部差异。
func TestDeviceReviewControls(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "device-sync"
	a.openSettings()
	p := reviewFixture()
	a.device.plan = p
	tt := ui.NewTester(a.view, 1152, 768)
	settled(tt)
	click := func(name string) { clickShortcut(t, tt, name); settled(tt) }
	group := Tf("Group %s (%d)", deviceReviewGroup(p.diffs[0].Name), 2)
	click(group)
	if !a.device.review.folded[deviceReviewGroup(p.diffs[0].Name)] {
		t.Fatal("group did not collapse")
	}
	click(group)
	click(Tf("%s, %s, %s", deviceLabel(p.diffs[0].Name), T("Drive"), T("Dark")))
	if p.diffs[0].Choice != ds.Remote {
		t.Fatal("value click did not choose drive")
	}
	click(Tf("To choose %d", 2))
	click(T("Prefer local"))
	if p.diffs[0].Choice != ds.Remote || p.diffs[5].Choice != ds.Local || p.diffs[1].Choice != ds.Remote {
		t.Fatal("filtered selection changed resolved values")
	}
	click(T("Undo last step"))
	if p.diffs[2].Choice != ds.Pending || p.diffs[5].Choice != ds.Pending {
		t.Fatal("bulk undo did not restore both conflicts")
	}
	click(Tf("Review conflict: %s", deviceLabel(p.diffs[2].Name)))
	click(Tf("%s, %s, %s", deviceLabel(p.diffs[2].Name), T("Local"), lyricOffsetLabel(-100)))
	click(T("Next conflict"))
	if a.device.review.detail != 5 {
		t.Fatal("next conflict included an already resolved row")
	}
	x := p.diffs[5]
	click(Tf("%s, %s, %s", deviceLabel(x.Name), T("Local"), syncDisplay(x.Name, x.Here)))
	click(T("Check all differences"))
	if up, down, left := p.reviewCounts(); up != 5 || down != 3 || left != 0 || a.device.review.pendingOnly || a.device.review.detail != -1 {
		t.Fatal("review did not return to resolved list", up, down, left)
	}
	click(T("Cancel"))
	if a.device.plan != nil || a.device.enabled() || a.device.review.list != nil {
		t.Fatal("cancel retained preview or enabled sync")
	}
}

// 从小窗底部打开详情再返回，不应丢掉滚动位置或将原列表重置到顶部。
func TestDeviceReviewReturn(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "device-sync"
	a.openSettings()
	p := reviewFixture()
	a.device.plan = p
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	rv := &a.device.review
	rv.list.ScrollTo(0, 10000)
	settled(tt)
	label := Tf("Review conflict: %s", deviceLabel(p.diffs[5].Name))
	before := tabPoint(t, tt, label).Y
	clickShortcut(t, tt, label)
	settled(tt)
	clickShortcut(t, tt, T("Back to differences"))
	settled(tt)
	// 虚拟列表可能修正屏外行高的估算，用户关心的是屏内同一行的位置。
	if after := tabPoint(t, tt, label).Y; rv.list.Y() <= 0 || after < before-2 || after > before+2 {
		t.Fatalf("conflict moved from %v to %v", before, after)
	}
}

// 真实确认按钮要等冲突选完才生效，成功后只保留结果，不能从结果页重复发布。
func TestDeviceReviewConfirm(t *testing.T) {
	a, b, cloud := deviceFixture(t)
	a.settings.Appearance = "light"
	b.settings.Appearance = "system"
	deviceRun(t, a, func() { a.beginDevice(syncCreate) })
	deviceRun(t, a, a.confirmDevice)
	b.settingsPage = "device-sync"
	b.openSettings()
	deviceRun(t, b, func() { b.beginDevice(syncJoin) })
	p := b.device.plan
	if _, _, pending := p.reviewCounts(); pending != 1 {
		t.Fatal("expected one appearance conflict", pending)
	}
	// 应用布局会同步刷新窗口宽度绑定。和正式窗口一样，回调必须在 Tester 帧内运行。
	ch := make(chan func(), 64)
	tt := ui.NewTester(func() {
		post := ui.Current().Post
		b.postFn = func(fn func()) { ch <- func() { post(fn) } }
		b.view()
	}, 880, 580)
	settled(tt)
	if box, ok := tt.Find(T("Confirm sync")); ok {
		tt.ClickAt(box.Center())
		settled(tt)
	} else {
		t.Fatal("missing confirm button")
	}
	if b.device.busy || b.device.message != "" || b.device.enabled() || cloud.writes != 1 {
		t.Fatal("pending conflict reached confirmation")
	}
	clickShortcut(t, tt, Tf("%s, %s, %s", deviceLabel("pref/appearance"), T("Drive"), T("Light")))
	settled(tt)
	clickShortcut(t, tt, T("Confirm sync"))
	for b.device.busy {
		runPost(t, ch)
		tt.Frame()
	}
	settled(tt)
	if !b.device.enabled() || b.device.plan != nil || len(b.device.result) == 0 || b.settings.Appearance != "light" || cloud.writes != 1 {
		t.Fatal("unexpected sync result", b.device.message)
	}
	clickShortcut(t, tt, T("Back to sync settings"))
	settled(tt)
	if b.device.result != nil || cloud.writes != 1 {
		t.Fatal("closing the result repeated the sync")
	}
}
