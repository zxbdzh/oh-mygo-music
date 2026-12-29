package app

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 待播提示跟随插队，歌词预览跟随跳播和译文开关，悬停本身不切换页面或播放。
func TestPlaybackHintsFollowChanges(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a := newTestApp()
	posts(a)
	tracks := framesTracks(a)
	a.pl.Cue(tracks[:5:5])
	a.pl.SetLyrics(lyrics.Build("[00:02]A window facing east\n[00:06]The morning train\n[00:11]Over the river", "[00:02]向东的窗\n[00:06]清晨的列车"))
	a.pl.Hold(3 * time.Second)
	a.pl.SetStream(&music.Stream{Quality: "lossless", Type: "flac", SampleRate: 44100, BitRate: 924000, Platform: "Studio", URL: "https://invalid.example/private", Headers: map[string]string{"Test": "not-for-display"}})
	tt := ui.NewTester(a.view, 980, 640)
	tt.SetDark(true)
	settled(tt)
	hover := func(label string) {
		t.Helper()
		tt.MoveTo(barButtonBounds(t, tt, label).Center())
		settled(tt)
	}
	hover(T("Queue"))
	if !tt.HasText(tracks[3].Name) || tt.HasText(tracks[4].Name) {
		t.Fatalf("incorrect queue window: %q", tt.Texts())
	}
	saveHoverFrame(t, tt, "queue-hint")
	a.pl.PlayNext(tracks[6])
	settled(tt)
	if !tt.HasText(tracks[6].Name) || tt.HasText(tracks[3].Name) || a.queueOpen.Peek() {
		t.Fatal("preview failed to update after insertion or opened the drawer")
	}
	hover(T("Lyrics"))
	if !tt.HasText("向东的窗") || !strings.Contains(strings.Join(tt.Texts(), " "), "The morning train") {
		t.Fatalf("lyric preview missing translation or next line: %q", tt.Texts())
	}
	saveHoverFrame(t, tt, "lyrics-hint")
	a.pl.Hold(7 * time.Second)
	settled(tt)
	if !tt.HasText("清晨的列车") || tt.HasText("向东的窗") {
		t.Fatal("seek left the old translation in the preview")
	}
	a.settings.HidePlaybackTranslation = true
	bump(a.settingsRev)
	settled(tt)
	if tt.HasText("清晨的列车") || !tt.HasText("The morning train") || a.nowPlaying.Peek() {
		t.Fatal("display preference or playback page changed unexpectedly")
	}
	if err := tt.Hover(T("Switch quality")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	visible := strings.Join(tt.Texts(), " ")
	if !tt.HasText("44.1 kHz") || !tt.HasText("924 kbps") || !tt.HasText("FLAC") || strings.Contains(visible, "private") || strings.Contains(visible, "not-for-display") {
		t.Fatal("wrong stream metadata or leaked request data")
	}
	saveHoverFrame(t, tt, "quality-hint")
	if a.pl.Current().ID != tracks[0].ID || a.pl.Position() != 7*time.Second {
		t.Fatal("preview changed playback")
	}
}

// 预览不占用正式加载标记，不写入换账号后的歌单。
func TestPlaylistHintLateReply(t *testing.T) {
	a := editTestApp()
	posted := posts(a)
	pl := &a.mine[1]
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("old", "old account track")}}, nil
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(160), s.Margin(30)).Children(func() { a.playlistCard(pl) })
	}, 460, 520)
	settled(tt)
	tt.MoveTo(ui.Point{X: 78, Y: 82})
	settled(tt)
	if a.library.hover == nil || a.loadingPl[pl.ID] {
		t.Fatal("missing preview request or blocked normal playlist playback")
	}
	a.library.forgetPages()
	runPost(t, posted)
	settled(tt)
	if a.library.hover != nil || a.playlists[pl.ID] != nil || tt.HasText("old account track") {
		t.Fatal("old account preview survived the switch")
	}
}

// 歌手链接停稳后补齐资料，点击仍打开歌手页，不能触发歌曲行播放。
func TestArtistHintLoadsOnRest(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	tracks := framesTracks(a)
	ar := tracks[0].Artists[0]
	fake(a).artist = func(id string) (*music.ArtistPage, error) {
		return &music.ArtistPage{Artist: ar, HotTracks: tracks[1:4], Description: "A coastal quartet"}, nil
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Padding(30)).Children(func() { a.artistLinks(&tracks[0], a.pal.text, a.pal.accent) })
	}, 500, 480)
	settled(tt)
	link, ok := tt.AccessByRole(ui.RoleLink, ar.Name)
	if !ok {
		t.Fatal("no artist link")
	}
	tt.MoveTo(link.Bounds.Center())
	tt.Advance(650 * time.Millisecond)
	tt.MoveTo(ui.Point{X: 460, Y: 445})
	settled(tt)
	if a.library.hover != nil {
		t.Fatal("requested artist after the pointer left")
	}
	tt.MoveTo(link.Bounds.Center())
	settled(tt)
	runPost(t, posted)
	settled(tt)
	if !tt.HasText("A coastal quartet") || a.artists[ar.ID] != nil {
		t.Fatalf("missing preview or changed navigation cache: %q", tt.Texts())
	}
	tt.ClickAt(link.Bounds.Center())
	if a.route.page != pageArtist || a.route.id != ar.ID || a.pl.Current() != nil {
		t.Fatal("hover intercepted artist navigation")
	}
}

// 对照真实曲库内的歌单摘要和歌手简介，检查长文本、列表截断与头像布局。
func TestCatalogHintFrames(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a := editTestApp()
	posts(a)
	tracks := framesTracks(a)
	pl := a.playlists["10"]
	pl.ImageURL, pl.Tracks, pl.TrackCount = "cover:1", tracks, len(tracks)
	a.mine[0].ImageURL = pl.ImageURL
	ar := tracks[0].Artists[0]
	ar.ImageURL = "cover:2"
	a.artists[ar.ID] = &artistData{page: &music.ArtistPage{Artist: ar, Description: "来自海边的四人乐队，用合成器和木吉他记录北方港口的四季。", HotTracks: tracks[1:4]}}
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	row := barButtonBounds(t, tt, pl.Name)
	tt.MoveTo(ui.Point{X: row.X + 20, Y: row.Center().Y})
	settled(tt)
	saveFrame(t, dir, "playlist-hint.png", tt.Image())
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.SetDark(true)
	settled(tt)
	link, ok := tt.AccessByRole(ui.RoleLink, ar.Name)
	if !ok || link.Offscreen {
		t.Fatal("missing artist link")
	}
	tt.MoveTo(link.Bounds.Center())
	settled(tt)
	saveFrame(t, dir, "artist-hint.png", tt.Image())
}
