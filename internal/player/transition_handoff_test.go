package player

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/audio"

	"mygo-music/internal/listening"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 已知轨号时按真实碟序判断，缺号时不能把歌单、随机或过滤后的跳轨当成相邻曲。
func TestTransitionAlbumOrder(t *testing.T) {
	a := music.Track{ID: "a", Source: "s", Album: music.Album{ID: "al"}, TrackNumber: 3, AlbumPosition: 3}
	b := a
	b.ID, b.TrackNumber, b.AlbumPosition = "b", 4, 4
	if !consecutiveAlbumTracks(a, b, true) || !consecutiveAlbumTracks(a, b, false) {
		t.Fatal("known adjacent tracks lost their boundary")
	}
	for _, change := range []func(*music.Track){
		func(tr *music.Track) { tr.TrackNumber = 5 },
		func(tr *music.Track) { tr.DiscNumber = 2 },
		func(tr *music.Track) { tr.Album.ID = "other" },
		func(tr *music.Track) { tr.Source = "other" },
		func(tr *music.Track) { tr.ShowID = "book" },
		func(tr *music.Track) { tr.ID = a.ID },
	} {
		other := b
		change(&other)
		if consecutiveAlbumTracks(a, other, false) {
			t.Fatalf("unexpected pair: %+v", other)
		}
	}
	b.TrackNumber = 0
	if !consecutiveAlbumTracks(a, b, false) || consecutiveAlbumTracks(a, b, true) {
		t.Fatal("missing track number ignored album order or shuffle")
	}
	for _, pos := range []int{0, 5} {
		b.AlbumPosition = pos
		if consecutiveAlbumTracks(a, b, false) {
			t.Fatalf("unknown or skipped slot %d", pos)
		}
	}
}

func settleTransition(posted chan func()) {
	for range 12 {
		synctest.Wait()
		pumpTransitionPosts(posted)
	}
}

func setAlbumTestAudio(t *testing.T, src *transitionSource) {
	t.Helper()
	wav, err := os.ReadFile(src.file)
	if err != nil {
		t.Fatal(err)
	}
	for n := 12000; n < 180000; n++ {
		binary.LittleEndian.PutUint32(wav[44+n*4:], 0x20002000)
	}
	if err := os.WriteFile(src.file, wav, 0600); err != nil {
		t.Fatal(err)
	}
}

// 曾经整曲扫描和缓冲解码都会删掉边缘静音，连续轨间的两个 250ms 应完整保留。
func TestTransitionAlbumOriginalSamples(t *testing.T) {
	for _, tc := range []struct {
		next int
		fade bool
	}{{2, true}, {2, false}, {3, true}} {
		synctest.Test(t, func(t *testing.T) {
			p, posted, src := transitionPlayerFixture(t)
			defer p.stop()
			cfg := p.transitionSettings()
			cfg.Crossfade = tc.fade
			p.Transitions = func() TransitionSettings { return cfg }
			setAlbumTestAudio(t, src)
			album := music.Album{ID: "album"}
			p.PlayQueue([]music.Track{{ID: "a", Source: "test", Album: album, TrackNumber: 1}, {ID: "b", Source: "test", Album: album, TrackNumber: tc.next}}, 0)
			settleTransition(posted)
			out := p.out.(*transitionTestOutput)
			consume := func(frames int) {
				buf := make([]float32, frames*2)
				readTransitionSamples(t, out.decoder, buf)
				out.captured = append(out.captured, buf...)
				out.frame.Add(int64(frames))
				p.commitTransitions()
			}
			if tc.next == 3 {
				consume(120001)
				if p.Current().ID != "b" || p.Position() < 250*time.Millisecond {
					t.Fatalf("skipped track lost configured fade: %s %v", p.Current().ID, p.Position())
				}
				return
			}
			end := 192000
			if tc.fade {
				end -= 12000
			}
			consume(end)
			if p.Current().ID != "a" || p.Position() != 4*time.Second {
				t.Fatalf("premature handoff at %s %v", p.Current().ID, p.Position())
			}
			consume(12001)
			if p.Current().ID != "b" || p.Position() != 12001*time.Second/48000 {
				t.Fatalf("incoming origin: %s %v", p.Current().ID, p.Position())
			}
			if out.captured[(end-12000)*2-1] == 0 || out.captured[(end+12000)*2] == 0 {
				t.Fatal("audio missing around boundary")
			}
			for _, sample := range out.captured[(end-12000)*2 : (end+12000)*2] {
				if sample != 0 {
					t.Fatal("album silence shortened or mixed")
				}
			}
		})
	}
}

// 预读赶不上曲尾时，自动接续及变速重载要保留曲首，手动切歌仍按原设置裁切。
func TestTransitionAlbumFallback(t *testing.T) {
	for _, manual := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			p, posted, src := transitionPlayerFixture(t)
			defer p.stop()
			setAlbumTestAudio(t, src)
			src.gateID, src.gate = "b", make(chan struct{})
			album := music.Album{ID: "album"}
			p.PlayQueue([]music.Track{{ID: "a", Source: "test", Album: album, TrackNumber: 1}, {ID: "b", Source: "test", Album: album, TrackNumber: 2}}, 0)
			settleTransition(posted)
			var want time.Duration
			if manual {
				p.Next()
				want = 250 * time.Millisecond
			} else {
				p.ended()
			}
			close(src.gate)
			settleTransition(posted)
			for _, speed := range []float64{1, 2} {
				p.SetSpeed(speed)
				settleTransition(posted)
				if p.out == nil || p.Current().ID != "b" || p.Position() != want {
					t.Fatalf("manual=%v speed=%g: %s at %v, want b at %v", manual, speed, p.Current().ID, p.Position(), want)
				}
			}
		})
	}
}

// 普通队列从歌曲自动接到听书章节时不提前混入，定位到片头静音仍使用原始时间轴。
func TestTransitionPlayerChapterInMusicQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, src := transitionPlayerFixture(t)
		defer p.stop()
		setAlbumTestAudio(t, src)
		p.PlayQueue([]music.Track{
			{ID: "song", Source: "test"},
			{ID: "chapter", Source: listening.Source, ShowID: "book", Duration: 4500},
		}, 0)
		settleTransition(posted)
		// 歌曲去掉首尾静音后长 3.5 秒，3 秒时已在通常的 1 秒交叉窗口内。
		for range 300 {
			advanceTransitionPlayer(p, posted, 480)
		}
		if p.Current().ID != "song" {
			t.Fatal("chapter started during the preceding song")
		}
		for range 60 {
			advanceTransitionPlayer(p, posted, 480)
			if p.Current().ID == "chapter" {
				break
			}
		}
		settleTransition(posted)
		if p.Current().ID != "chapter" || p.Position() != 0 || p.Duration() != 4*time.Second {
			t.Fatalf("handoff: %s at %v of %v", p.Current().ID, p.Position(), p.Duration())
		}
		p.Seek(100 * time.Millisecond)
		settleTransition(posted)
		if p.out == nil || p.Position() != 100*time.Millisecond || p.Duration() != 4*time.Second {
			t.Fatalf("chapter seek: %v of %v", p.Position(), p.Duration())
		}
	})
}

// 切换点取首句提前量和等响点中较早的一个，受末句、真实裁切和交叉长度限制。
func TestTransitionLyricWindow(t *testing.T) {
	p := New(func(func()) {})
	p.transition = newTransitionOutput(&transitionSamples{rate: 48000})
	p.transitionOffset = time.Second
	p.transition.voices[1] = &transitionVoice{decoder: &transitionBuffer{sourceSkip: 4800}}
	event := transitionEvent{id: 1, frame: 96000, overlap: 48000}
	for _, tc := range []struct{ last, first, want int64 }{
		{2700, 600, 200}, {2700, 1800, 500}, {3750, 600, 750}, {4300, 700, 1000}, {2500, 100, 0}, {0, 800, 0},
	} {
		p.lyrics = lyrics.FromSource(&music.Lyrics{Lines: []music.LyricLine{{Start: 2000, End: tc.last, Text: "last"}, {Start: 3900, Text: "作曲：署名"}}})
		next := &transitionPreparation{lyrics: &lyricResult{lines: lyrics.FromSource(&music.Lyrics{Lines: []music.LyricLine{{Text: "词：署名"}, {Start: tc.first, Text: "first"}}})}}
		if got := p.lyricSwitchFrame(event, next) - event.frame; got != tc.want*48 {
			t.Errorf("%+v: delay %d frames", tc, got)
		}
		next.lyrics = nil
		if p.lyricSwitchFrame(event, next) != event.frame {
			t.Fatal("missing lyrics delayed handoff")
		}
	}
}

// 空逐词数组仍可使用源提供的句子时间，不能把估算句尾当作演唱结束。
func TestTransitionLyricEmptyWords(t *testing.T) {
	line := lyrics.Line{Text: "line", At: time.Second, End: 2 * time.Second, WordsSource: true, AtSource: true, EndSource: true}
	if end, ok := sungBoundary([]lyrics.Line{line}, false); !ok || end != line.End {
		t.Fatalf("empty words: end=%v ok=%v", end, ok)
	}
	line.EndSource = false
	if _, ok := sungBoundary([]lyrics.Line{line}, false); ok {
		t.Fatal("estimated end used for handoff")
	}
}

// 播放进度越过经偏移修正的末词时，歌词、封面和播放记录一起交接，变速不重复折算。
func TestTransitionLyricHandoff(t *testing.T) {
	for _, speed := range []float64{1, 2} {
		synctest.Test(t, func(t *testing.T) {
			p, posted, src := transitionPlayerFixture(t)
			defer p.stop()
			var out *transitionTestOutput
			p.newOutput = func(decoder audio.Decoder) audioOutput {
				out = &transitionTestOutput{decoder: decoder}
				return out
			}
			p.SetSpeed(speed)
			p.LyricsOverride = func(tr music.Track) *music.Lyrics {
				if tr.ID == "a" {
					return &music.Lyrics{Lines: []music.LyricLine{{Start: 3000, Words: []music.LyricWord{{Text: "last", Start: 3100, End: 3500}}}}}
				}
				return &music.Lyrics{LRC: "[00:00.80]first"}
			}
			p.LyricOffset = func(tr *music.Track) time.Duration {
				if tr.ID == "a" {
					return 200 * time.Millisecond
				}
				return -100 * time.Millisecond
			}
			media := new(mediaRecorder)
			p.startSystemMedia(media)
			defer p.StopSystemMedia()
			track := func(id string) music.Track {
				path := filepath.Join(t.TempDir(), "cover.png")
				if err := os.WriteFile(path, []byte("art-"+id), 0600); err != nil {
					t.Fatal(err)
				}
				return music.Track{ID: id, Name: "song-" + id, Source: "test", Album: music.Album{ImageURL: music.FileURL(path)}}
			}
			p.PlayQueue([]music.Track{track("a"), track("b")}, 0)
			settleTransition(posted)
			// 通过实际输出端的解码器预读四秒内容，2 倍速时设备仅需两秒样本。
			if out == nil {
				t.Fatal("missing output")
			}
			readTransitionSamples(t, out.decoder, make([]float32, int(4*48000/speed)*2))
			check := func(ms int64, id, word string, n int) {
				t.Helper()
				out.frame.Store(int64(float64(ms*48) / speed))
				p.commitTransitions()
				settleTransition(posted)
				lines, loaded := p.Lyrics()
				if media.info.Title != "song-"+id || string(media.info.Artwork) != "art-"+id {
					t.Fatalf("%gx at %dms: media=%+v", speed, ms, media.info)
				}
				if p.Current().ID != id || !loaded || len(lines) != 1 || lines[0].Text != word || len(src.records()) != n {
					t.Fatalf("%gx at %dms: %+v lyrics=%v played=%v", speed, ms, p.Current(), lines, src.records())
				}
			}
			check(3010, "a", "last", 1)
			p.TogglePlay()
			synctest.Wait()
			pumpTransitionPosts(posted)
			time.Sleep(time.Second)
			pumpTransitionPosts(posted)
			if p.Playing() || p.Current().ID != "a" || p.Position() != 3010*time.Millisecond || out.closed {
				t.Fatal("pause restarted or promoted the pending mix")
			}
			p.TogglePlay()
			check(3699, "a", "last", 1)
			check(3700, "b", "first", 2)
			if p.Position() != 700*time.Millisecond || media.info.Position != p.Position() {
				t.Fatalf("song clock=%v media clock=%v", p.Position(), media.info.Position)
			}
		})
	}
}

type delayedLyricSource struct {
	*transitionSource
	release  chan struct{}
	prefetch chan context.Context
	ordinary atomic.Int32
}

func newDelayedLyricSource(src *transitionSource) *delayedLyricSource {
	return &delayedLyricSource{transitionSource: src, release: make(chan struct{}), prefetch: make(chan context.Context, 1)}
}

func (s *delayedLyricSource) Can(name string) bool {
	return name == "lyrics" || s.transitionSource.Can(name)
}

func (s *delayedLyricSource) Lyrics(id string) (*music.Lyrics, error) {
	if id == "instrumental" {
		return nil, nil
	}
	if id == "b" {
		s.ordinary.Add(1)
	}
	return &music.Lyrics{Lines: []music.LyricLine{{Start: 800, End: 3800, Text: id}}}, nil
}

func (s *delayedLyricSource) LyricsContext(ctx context.Context, id string) (*music.Lyrics, error) {
	if id == "b" {
		s.prefetch <- ctx
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.release:
		}
	}
	return s.Lyrics(id)
}

// 音源成功返回空歌词时应在首帧清掉上一曲歌词，并区分无词和请求失败。
func TestTransitionLyricNoLyrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, src := transitionPlayerFixture(t)
		defer p.stop()
		s := newDelayedLyricSource(src)
		p.Source = func(string) music.Source { return s }
		p.PlayQueue([]music.Track{{ID: "a", Source: "test"}, {ID: "instrumental", Source: "test"}}, 0)
		settleTransition(posted)
		if lines, loaded := p.Lyrics(); !loaded || len(lines) != 1 {
			t.Fatal("missing outgoing lyrics")
		}
		readTransitionSamples(t, p.transition, make([]float32, 144001*2))
		p.out.(*transitionTestOutput).frame.Store(144001)
		p.commitTransitions()
		if lines, loaded := p.Lyrics(); p.Current().ID != "instrumental" || !loaded || len(lines) != 0 || p.LyricsFailed() || p.LyricsUnsupported() {
			t.Fatal("empty lyrics did not replace the outgoing lyrics at handoff")
		}
	})
}

// 旧实现即使关闭淡化也会提前请求相邻曲歌词，阻塞的请求在取消候选后仍不退出。
func TestTransitionLyricPrefetchLifetime(t *testing.T) {
	for _, mode := range []string{"album", "legacy", "cancel", "timeout", "late-timeout", "reload"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, posted, src := transitionPlayerFixture(t)
				defer p.stop()
				s := newDelayedLyricSource(src)
				defer close(s.release)
				p.Source = func(string) music.Source { return s }
				tracks := []music.Track{{ID: "a", Source: "test"}, {ID: "b", Source: "test"}}
				if mode == "legacy" {
					p.Source = func(string) music.Source { return struct{ music.Source }{s} }
				} else if mode == "album" {
					cfg := p.transitionSettings()
					cfg.Crossfade = false
					p.Transitions = func() TransitionSettings { return cfg }
					tracks[0].Album.ID, tracks[1].Album.ID = "al", "al"
					tracks[0].TrackNumber, tracks[1].TrackNumber = 1, 2
				}
				p.PlayQueue(tracks, 0)
				settleTransition(posted)
				if p.transitionNext == nil || !p.transitionNext.ready {
					t.Fatal("missing prepared audio")
				}
				if mode == "album" || mode == "legacy" {
					if len(s.prefetch) != 0 || s.ordinary.Load() != 0 {
						t.Fatal("unexpected speculative lyric request")
					}
				} else if len(s.prefetch) != 1 {
					t.Fatal("missing cancellable prefetch")
				}
				if mode == "cancel" {
					ctx := <-s.prefetch
					p.SetStopAfterTrack(true)
					settleTransition(posted)
					if ctx.Err() != context.Canceled {
						t.Fatal("discarded candidate kept requesting lyrics")
					}
					return
				}
				frames := 144001
				if mode == "album" {
					frames = 192001
				}
				expire := func() {
					t.Helper()
					ctx := <-s.prefetch
					for range 16 {
						time.Sleep(time.Second)
						settleTransition(posted)
					}
					if ctx.Err() != context.DeadlineExceeded {
						t.Fatal("stalled prefetch did not time out")
					}
				}
				if mode == "timeout" {
					expire()
				}
				readTransitionSamples(t, p.transition, make([]float32, frames*2))
				p.out.(*transitionTestOutput).frame.Store(int64(frames))
				p.commitTransitions()
				settleTransition(posted)
				// 旧逻辑只补取交接前的失败；重载造成的取消则不能再补取。
				if mode == "late-timeout" || mode == "reload" {
					if p.Current().ID != "b" || s.ordinary.Load() != 0 {
						t.Fatal("pending request was not handed off")
					}
					if mode == "late-timeout" {
						expire()
					} else {
						p.ReloadLyrics()
						settleTransition(posted)
					}
				}
				if lines, loaded := p.Lyrics(); p.Current().ID != "b" || s.ordinary.Load() != 1 || !loaded || len(lines) != 1 || lines[0].Text != "b" {
					t.Fatal("handoff did not load the incoming lyrics once")
				}
			})
		})
	}
}

// 预读结果来晚时按原首帧交接，若已手动选歌则不能用旧词覆盖新歌。
func TestTransitionLyricLateResult(t *testing.T) {
	for _, manual := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			p, posted, src := transitionPlayerFixture(t)
			defer p.stop()
			s := newDelayedLyricSource(src)
			p.Source = func(string) music.Source { return s }
			p.PlayQueue([]music.Track{{ID: "a", Source: "test"}, {ID: "b", Source: "test"}, {ID: "c", Source: "test"}}, 0)
			settleTransition(posted)
			out := p.out.(*transitionTestOutput)
			readTransitionSamples(t, p.transition, make([]float32, 144001*2))
			out.frame.Store(144001)
			p.commitTransitions()
			if p.Current().ID != "b" {
				t.Error("slow lyrics blocked first-frame handoff")
			}
			if len(s.prefetch) != 1 {
				close(s.release)
				t.Fatal("incoming lyrics were not prefetched")
			}
			ctx := <-s.prefetch
			if ctx.Err() != nil || s.ordinary.Load() != 0 {
				t.Error("handoff canceled or duplicated the incoming request")
			}
			want := "b"
			if manual {
				p.Next()
				want = "c"
				settleTransition(posted)
				if ctx.Err() != context.Canceled {
					t.Error("manual skip did not cancel the incoming request")
				}
				if s.ordinary.Load() != 0 {
					t.Error("manual skip retried stale lyrics")
				}
			}
			close(s.release)
			settleTransition(posted)
			if lines, loaded := p.Lyrics(); p.Current().ID != want || !loaded || len(lines) != 1 || lines[0].Text != want {
				t.Fatalf("wanted %s, got %s with lyrics %v", want, p.Current().ID, lines)
			}
		})
	}
}
