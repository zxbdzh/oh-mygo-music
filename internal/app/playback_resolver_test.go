package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 正常播放时可从窄窗底栏打开换源，偏好改变候选顺序，选中不可读地址仍保留原输出。
func TestPlaybackSwitchWhilePlaying(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	original := song("origin", "Northern Lights", "Polar Lights")
	original.Source = "fake"
	a.pl.Cue([]music.Track{original})
	a.pl.SetStream(&music.Stream{Quality: "high"})
	a.pl.Hold(42 * time.Second)
	entry := a.pl.QueueEntryID(0)
	path, err := filepath.Abs("no-such-stream.wav")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Coast", "Sky"} {
		src := newFakeSource(name)
		src.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			return &music.SearchResult{Tracks: []music.Track{song("same", original.Name, "Polar Lights"), song("live", original.Name+" (Live)", "Polar Lights")}}, nil
		}
		src.stream = func(id, q string) (*music.Stream, error) {
			if id != "same" {
				t.Errorf("probed uncertain version %s", id)
			}
			quality := ""
			if name == "Sky" {
				quality = "FLAC"
			}
			return &music.Stream{URL: music.FileURL(path), Quality: quality}, nil
		}
		lib := addFake(a, src)
		if name == "Sky" {
			lib.health.failure.category = "request"
		}
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	saveHoverFrame(t, tt, "playing-source-bar")
	click(T("Switch source"))
	d := a.playbackSwitch
	if d == nil {
		t.Fatal("switch unavailable during playback")
	}
	until(t, ch, d.search.settled)
	tt.Frame()
	top := func(want string) {
		t.Helper()
		choices := a.switchCandidates(d)
		if len(choices) != 4 || !choices[0].verified || choices[0].track.Source != want || choices[2].same || choices[2].verified {
			t.Fatalf("wanted %s first, got %+v", want, choices)
		}
	}
	prefer := func(label string) {
		t.Helper()
		click(T("Source preference"))
		settled(tt)
		if err := chooseMenuItem(tt, label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	prefer(T("Quality first"))
	top("Sky")
	saveHoverFrame(t, tt, "playing-source-choices")
	prefer(T("Stability first"))
	top("Coast")
	prefer(Tf("Prefer %s", "Sky"))
	top("Sky")
	click("Northern Lights · Sky · Polar Lights · 3:20")
	until(t, ch, func() bool { return slices.Contains(toastSaid(tt), T("Couldn't play the selected source.")) })
	if a.pl.QueueEntryID(0) != entry || !a.pl.Playing() || a.pl.Position() != 42*time.Second || a.pl.Current().Source != "fake" || a.pl.AudioTrack().Source != "fake" {
		t.Fatal("failed switch affected current audio")
	}
}

// 原平台优先时先准备同平台的其他可用录音，解码失败再试外部平台，取流不能重复尝试已失败的 ID。
func TestPlaybackSwitchOriginalFirst(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	a.pl.FindReplacement = a.findReplacement
	track := song("original", "Rain", "North")
	track.Source = "fake"
	path, err := filepath.Abs("missing-audio.wav")
	if err != nil {
		t.Fatal(err)
	}
	prepared := make(chan string, 4)
	alt := newFakeSource("other")
	addFake(a, alt)
	for _, src := range []*fakeSource{fake(a), alt} {
		calls := 0
		src.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			return &music.SearchResult{Tracks: []music.Track{track, song("same", "Rain", "North")}}, nil
		}
		src.stream = func(id, q string) (*music.Stream, error) {
			if id == track.ID {
				return nil, music.ErrUnavailable
			}
			calls++
			if calls > 1 {
				prepared <- src.Info().ID
			}
			quality := "standard"
			if src == alt {
				quality = "lossless"
			}
			return &music.Stream{URL: music.FileURL(path), Quality: quality}, nil
		}
	}
	a.pl.PlayTrack([]music.Track{track}, 0)
	until(t, ch, func() bool { return a.pl.Err() != "" && a.autoSwitch == nil })
	if len(prepared) != 2 || <-prepared != "fake" || <-prepared != "other" || a.pl.Current().ID != track.ID {
		t.Fatal("did not exhaust verified alternatives in original-platform order")
	}
}

// 原音源要求登录或配置时，自动搜索无结果曾吞掉通知，只有当前轮耗尽才应通知一次。
func TestPlaybackSwitchExhaustedSourceAction(t *testing.T) {
	for _, failure := range []error{music.ErrSignIn, music.ErrSetup} {
		a := newTestApp()
		ch := posts(a)
		usePostedPlayer(a)
		a.pl.FindReplacement = a.findReplacement
		calls := 0
		a.pl.Failed = func(source string, err error) {
			calls++
			if source != "fake" || err != failure || a.autoSwitch != nil {
				t.Fatalf("unexpected notification: %s %v", source, err)
			}
		}
		fake(a).stream = func(string, string) (*music.Stream, error) { return nil, failure }
		fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			return &music.SearchResult{}, nil
		}
		original := song("original", "Rain", "North")
		original.Source = "fake"
		a.pl.PlayTrack([]music.Track{original}, 0)
		until(t, ch, func() bool { return a.pl.Err() != "" })
		d := a.autoSwitch
		if d == nil || calls != 0 {
			t.Fatal("source action interrupted automatic search")
		}
		until(t, ch, func() bool { return a.autoSwitch == nil })
		a.tryReplacement(d)
		if calls != 1 || a.pl.Playing() || a.pl.Current().ID != original.ID {
			t.Fatalf("unexpected result after exhaustion: %d notifications", calls)
		}
	}
}

// 取流权限、试听与解码失败均不能接管；全失败原地停止，有不确定版本时只交用户选择。
func TestPlaybackSwitchExhaustion(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		a := newTestApp()
		ch := posts(a)
		usePostedPlayer(a)
		a.pl.FindReplacement = a.findReplacement
		original := song("original", "Rain", "North")
		original.Source = "fake"
		original.StartAt = 23000
		fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			return &music.SearchResult{Tracks: []music.Track{original}}, nil
		}
		requests := make(chan string, 10)
		path, err := filepath.Abs("missing-audio.wav")
		if err != nil {
			t.Fatal(err)
		}
		alt := newFakeSource("alt")
		alt.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			tracks := []music.Track{song("trial", "Rain", "North"), song("denied", "Rain", "North"), song("bad", "Rain", "North"), song("bad", "Rain", "North")}
			if uncertain {
				tracks = append(tracks, song("live", "Rain (Live)", "North"))
			}
			return &music.SearchResult{Tracks: tracks}, nil
		}
		alt.stream = func(id, q string) (*music.Stream, error) {
			requests <- id
			if id == "denied" {
				return nil, music.ErrSignIn
			}
			return &music.Stream{URL: music.FileURL(path), Preview: id == "trial"}, nil
		}
		addFake(a, alt)
		a.pl.PlayTrack([]music.Track{original}, 0)
		until(t, ch, func() bool { return a.pl.Err() != "" && a.autoSwitch == nil })
		if len(requests) != 4 || <-requests != "trial" || <-requests != "denied" || <-requests != "bad" || <-requests != "bad" {
			t.Fatal("wrong probe or handoff order")
		}
		if a.pl.Playing() || a.pl.Position() != 23*time.Second || a.pl.Current().ID != "original" || !a.pl.AudioRejected(original) || !a.pl.AudioRejected(music.Track{Source: "alt", ID: "bad"}) {
			t.Fatal("lost original state or failed candidate")
		}
		if (a.playbackSwitch != nil) != uncertain {
			t.Fatal("uncertain version not left to the listener")
		}
		if uncertain {
			choices := a.switchCandidates(a.playbackSwitch)
			if len(choices) != 1 || choices[0].track.ID != "live" {
				t.Fatal("failed candidates returned")
			}
		}
	}
}
