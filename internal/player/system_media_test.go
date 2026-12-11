package player

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"

	"mygo-music/internal/music"
)

type mediaRecorder struct {
	receive func(mygo.MediaCommand, time.Duration)
	info    mygo.NowPlayingInfo
	showing bool
}

func (m *mediaRecorder) OnCommand(fn func(mygo.MediaCommand, time.Duration)) func() {
	m.receive = fn
	return func() { m.receive = nil }
}
func (m *mediaRecorder) Set(info mygo.NowPlayingInfo) { m.info, m.showing = info, true }
func (m *mediaRecorder) SetPlayback(state mygo.PlaybackState, pos time.Duration) {
	m.info.State, m.info.Position = state, pos
}
func (m *mediaRecorder) Clear() { m.showing = false }

// 系统按钮调用现有播放器动作，重复的 Play 或 Pause 不会把状态切回去。
func TestSystemMediaCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posts, _ := transitionPlayerFixture(t)
		p.Transitions = nil
		defer func() {
			synctest.Wait()
			pumpTransitionPosts(posts)
			p.stop()
			time.Sleep(200 * time.Millisecond)
		}()
		// 切歌使用可加载的假音源，避免无音源失败后的自动跳曲干扰命令断言。
		p.Cue([]music.Track{{ID: "one", Source: "test", Duration: 30_000}, {ID: "two", Source: "test"}, {ID: "three", Source: "test"}})
		p.out = &transitionTestOutput{decoder: silence{}}
		m := new(mediaRecorder)
		p.startSystemMedia(m)
		command := func(cmd mygo.MediaCommand, pos time.Duration) {
			m.receive(cmd, pos)
			pumpTransitionPosts(posts)
		}
		command(mygo.MediaSeek, 7*time.Second)
		if p.Position() != 7*time.Second || m.info.Position != p.Position() {
			t.Fatalf("定位后：播放器=%v，系统=%v", p.Position(), m.info.Position)
		}
		for range 2 {
			command(mygo.MediaPlay, 0)
		}
		if !p.Playing() || m.info.State != mygo.PlaybackPlaying {
			t.Fatal("重复播放请求切回了暂停")
		}
		for range 2 {
			command(mygo.MediaPause, 0)
		}
		if p.Playing() || m.info.State != mygo.PlaybackPaused {
			t.Fatal("重复暂停请求切回了播放")
		}
		// 两个事件都在第一首时入队；切换后即使仍可上一首，也不能执行旧请求。
		m.receive(mygo.MediaNext, 0)
		m.receive(mygo.MediaPrevious, 0)
		synctest.Wait()
		pumpTransitionPosts(posts)
		if p.Current().ID != "two" {
			t.Fatalf("下一首后当前曲是 %s", p.Current().ID)
		}
		command(mygo.MediaPrevious, 0)
		if p.Current().ID != "one" {
			t.Fatalf("上一首切到了 %s", p.Current().ID)
		}
	})
}

// 加载时冻结系统进度，实际就绪后同一会话补齐时长、播放状态与定位能力。
func TestSystemMediaTimeline(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{Name: "Song", Artists: []music.Artist{{Name: "Artist"}}, Album: music.Album{Name: "Album"}}})
	p.playing, p.loading = true, true
	p.pending = 9 * time.Second
	m := new(mediaRecorder)
	p.startSystemMedia(m)
	if !m.showing || m.info.Title != "Song" || m.info.Artist != "Artist" || m.info.Album != "Album" ||
		m.info.State != mygo.PlaybackPaused || m.info.Position != p.pending || m.info.Commands&mygo.MediaSeek != 0 {
		t.Fatalf("加载中的媒体会话：%+v", m.info)
	}
	p.loading = false
	p.out = &mediaDurationOutput{transitionTestOutput{decoder: silence{}}}
	p.sync()
	if m.info.Duration != 42*time.Second || m.info.Commands&mygo.MediaSeek == 0 || m.info.State != mygo.PlaybackPlaying {
		t.Fatalf("就绪后的媒体会话：%+v", m.info)
	}
	p.playing, p.playback = false, &playbackAttempt{completed: true}
	p.sync()
	if m.info.State != mygo.PlaybackStopped {
		t.Fatalf("播完仍显示为 %v", m.info.State)
	}
}

// 加载时系统位置冻结；命令仍须保留播放意图、只开播一次，且不能串到新曲。
func TestSystemMediaCommandsWhileLoading(t *testing.T) {
	for _, name := range []string{"暂停", "播放", "重复播放", "旧曲命令"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, posts, source := transitionPlayerFixture(t)
				p.Transitions = nil
				source.gateID, source.gate = "one", make(chan struct{})
				released := false
				defer func() {
					if !released {
						close(source.gate)
					}
					synctest.Wait()
					pumpTransitionPosts(posts)
					p.stop()
					// stop 延迟关闭输出；在虚拟时间内释放文件，避免 Windows 清理临时目录时仍占用。
					time.Sleep(200 * time.Millisecond)
					pumpTransitionPosts(posts)
				}()
				outputs, plays := 0, 0
				p.newOutput = func(decoder audio.Decoder) audioOutput {
					outputs++
					return &mediaCountingOutput{transitionTestOutput: transitionTestOutput{decoder: decoder}, plays: &plays}
				}
				m := new(mediaRecorder)
				p.startSystemMedia(m)
				tracks := []music.Track{{ID: "one", Source: "test"}}
				if name == "暂停" || name == "重复播放" {
					p.PlayTrack(tracks, 0)
				} else {
					p.Restore(Session{Queue: tracks, Order: []int{0}})
				}
				synctest.Wait()
				pumpTransitionPosts(posts)
				if !p.loading || p.Ready() {
					t.Fatal("没有停留在音源加载阶段")
				}
				command := mygo.MediaPlay
				wantPlaying := name != "暂停" && name != "旧曲命令"
				if name == "暂停" {
					command = mygo.MediaPause
				}
				m.receive(command, 0)
				if name == "旧曲命令" {
					// 旧曲仍在加载时先入队；等新曲开始加载，再消费旧命令。
					p.Restore(Session{Queue: []music.Track{{ID: "two", Source: "test"}}, Order: []int{0}})
				}
				gen := p.gen
				wantState := mygo.PlaybackPaused
				checkCommand := func() {
					t.Helper()
					next(t, posts)
					if !p.loading || p.Ready() || p.Playing() != wantPlaying || m.info.State != wantState || p.gen != gen {
						t.Fatalf("命令后 loading=%v ready=%v playing=%v state=%v gen=%d，预期仍在加载且 playing=%v state=%v gen=%d", p.loading, p.Ready(), p.Playing(), m.info.State, p.gen, wantPlaying, wantState, gen)
					}
				}
				checkCommand()
				if name != "旧曲命令" {
					// 每条命令都检查，避免两次误切换刚好互相抵消。
					m.receive(command, 0)
					checkCommand()
				}
				close(source.gate)
				released = true
				// 不改音源配置；后台请求仍可能在读取 gate。
				for !p.Ready() {
					next(t, posts)
				}
				synctest.Wait()
				pumpTransitionPosts(posts)
				wantPlays := 0
				if wantPlaying {
					wantPlays = 1
					wantState = mygo.PlaybackPlaying
				}
				if p.Playing() != wantPlaying || p.out.Playing() != wantPlaying || m.info.State != wantState || outputs != 1 || plays != wantPlays {
					t.Fatalf("就绪后 playing=%v outputPlaying=%v state=%v outputs=%d plays=%d", p.Playing(), p.out.Playing(), m.info.State, outputs, plays)
				}
				if name == "旧曲命令" && p.Current().ID != "two" {
					t.Fatal("旧命令回到了旧曲")
				}
				source.mu.Lock()
				asked := source.requests["one"]
				source.mu.Unlock()
				if asked != 1 {
					t.Fatalf("当前流重复请求：%d", asked)
				}
			})
		})
	}
}

// 加载中曾以 Playing 被宿主外推；等待超过十秒仍须停在起点，旧会话不能污染新曲。
func TestSystemMediaLoadingTimelineFrozen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posts, source := transitionPlayerFixture(t)
		p.Transitions = nil
		source.gateID, source.gate = "one", make(chan struct{})
		defer func() {
			close(source.gate)
			synctest.Wait()
			pumpTransitionPosts(posts)
			p.StopSystemMedia()
			p.stop()
			time.Sleep(200 * time.Millisecond)
		}()
		old := new(mediaHostTimeline)
		p.startSystemMedia(old)
		p.PlayTrack([]music.Track{{ID: "one", Name: "Old", Source: "test"}}, 0)
		synctest.Wait()
		pumpTransitionPosts(posts)
		// 直接查询真实宿主的外推结果；不把 recorder 中保存的原始位置当成系统位置。
		time.Sleep(12 * time.Second)
		info, showing := old.Info()
		if !p.loading || p.Ready() || !showing || info.Position != 0 {
			t.Fatalf("加载等待后 loading=%v ready=%v showing=%v position=%v", p.loading, p.Ready(), showing, info.Position)
		}
		receive := old.receive
		receive(mygo.MediaPlay, 0)
		p.StopSystemMedia()
		current := new(mediaHostTimeline)
		p.startSystemMedia(current)
		p.Restore(Session{Queue: []music.Track{{ID: "two", Name: "New", Source: "test"}}, Order: []int{0}})
		// 新曲加载后才执行旧会话已排队的命令，随后还模拟一次迟到的旧会话回调。
		next(t, posts)
		receive(mygo.MediaPlay, 0)
		synctest.Wait()
		pumpTransitionPosts(posts)
		time.Sleep(12 * time.Second)
		info, showing = current.Info()
		_, oldShowing := old.Info()
		if oldShowing || !showing || info.Title != "New" || info.Position != 0 || p.Current().ID != "two" || p.Playing() {
			t.Fatalf("旧会话污染新曲：oldShowing=%v showing=%v info=%+v playing=%v", oldShowing, showing, info, p.Playing())
		}
		current.receive(mygo.MediaPlay, 0)
		pumpTransitionPosts(posts)
		time.Sleep(time.Second)
		info, _ = current.Info()
		if !p.Ready() || !p.Playing() || info.State != mygo.PlaybackPlaying || info.Position != time.Second {
			t.Fatalf("真正开播后没有恢复时间线：%+v", info)
		}
	})
}

// 复用真实宿主的时间线外推，仅替代原生事件入口，避免创建桌面窗口。
type mediaHostTimeline struct {
	mygo.NowPlayingModule
	receive func(mygo.MediaCommand, time.Duration)
}

func (m *mediaHostTimeline) OnCommand(fn func(mygo.MediaCommand, time.Duration)) func() {
	m.receive = fn
	return func() { m.receive = nil }
}

type mediaCountingOutput struct {
	transitionTestOutput
	plays *int
}

func (o *mediaCountingOutput) Play() {
	*o.plays++
	o.transitionTestOutput.Play()
}

type mediaDurationOutput struct{ transitionTestOutput }

func (*mediaDurationOutput) Duration() time.Duration { return 42 * time.Second }

// 封面晚到不能串到下一首；空队列和退出都清掉会话，且退出后的回调不能复活它。
func TestSystemMediaStaleCoverAndClose(t *testing.T) {
	posts := make(chan func(), 8)
	p := New(func(fn func()) { posts <- fn })
	path := filepath.Join(t.TempDir(), "cover.png")
	cover := []byte("cover")
	if err := os.WriteFile(path, cover, 0600); err != nil {
		t.Fatal(err)
	}
	p.Cue([]music.Track{{Name: "Old", Album: music.Album{ImageURL: music.FileURL(path)}}})
	m := new(mediaRecorder)
	p.startSystemMedia(m)
	p.loadCover(p.gen, p.track)
	p.Cue([]music.Track{{Name: "New", Album: music.Album{ImageURL: music.FileURL(path)}}})
	p.sync()
	next(t, posts)
	if m.info.Title != "New" || len(m.info.Artwork) != 0 {
		t.Fatalf("旧封面覆盖新曲：%+v", m.info)
	}
	p.loadCover(p.gen, p.track)
	next(t, posts)
	if !bytes.Equal(m.info.Artwork, cover) {
		t.Fatal("当前曲的封面未发布")
	}
	p.RemoveQueued(p.QueueEntryID(0))
	if m.showing {
		t.Fatal("移除最后一首后仍显示媒体会话")
	}
	p.Cue([]music.Track{{Name: "Exit", Album: music.Album{ImageURL: music.FileURL(path)}}})
	p.sync()
	p.loadCover(p.gen, p.track)
	receive := m.receive
	receive(mygo.MediaPlay, 0)
	p.StopSystemMedia()
	next(t, posts)
	next(t, posts)
	p.sync()
	if m.receive != nil || m.showing || p.Playing() {
		t.Fatal("退出未解除订阅或延迟回调重新激活了会话")
	}
}

// 切歌和关闭系统媒体会话都会取消正在等待的在线封面请求。
func TestSystemMediaCancelsStaleCover(t *testing.T) {
	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	defer srv.Close()

	p := New(func(func()) {})
	p.Cue([]music.Track{{Name: "Old", Album: music.Album{ImageURL: srv.URL}}})
	p.startSystemMedia(new(mediaRecorder))
	p.loadCover(p.gen, p.track)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("旧封面请求未开始")
	}

	p.Cue([]music.Track{{Name: "New", Album: music.Album{ImageURL: srv.URL}}})
	p.loadCover(p.gen, p.track)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("切歌后旧封面请求仍未取消")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("新封面请求未开始")
	}

	p.StopSystemMedia()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("关闭媒体会话后封面请求仍未取消")
	}
}

// 封面交给系统媒体会话前先过 SystemArtwork：番茄书源的 HEIC 等格式别的应用
// 解不出来，只显示占位图。
func TestSystemMediaConvertsCoverForTheSystem(t *testing.T) {
	posts := make(chan func(), 8)
	p := New(func(fn func()) { posts <- fn })
	path := filepath.Join(t.TempDir(), "cover.heic")
	if err := os.WriteFile(path, []byte("heic"), 0600); err != nil {
		t.Fatal(err)
	}
	SystemArtwork = func(b []byte) []byte { return append(b, "-jpeg"...) }
	defer func() { SystemArtwork = nil }()
	p.Cue([]music.Track{{Name: "Song", Album: music.Album{ImageURL: music.FileURL(path)}}})
	m := new(mediaRecorder)
	p.startSystemMedia(m)
	p.loadCover(p.gen, p.track)
	next(t, posts)
	if got := string(m.info.Artwork); got != "heic-jpeg" {
		t.Fatalf("系统媒体收到 %q", got)
	}
}
