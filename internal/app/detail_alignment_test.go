package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// detailAlignmentApp 让最新专辑与热门首曲同名，热门顺序与普通列表不同，并预装专辑数据避免请求。
func detailAlignmentApp() (*app, *music.ArtistPage, music.Album) {
	a := showcaseApp()
	page := a.artists["7"].page
	page.HotTracks = []music.Track{page.Tracks[1], page.Tracks[0]}
	latest := page.Albums[1]
	latest.Name = page.HotTracks[0].Name
	page.Albums[1] = latest
	a.albums[latest.ID] = &albumData{album: &music.AlbumPage{Album: latest, Tracks: page.Tracks}}
	return a, page, latest
}

// 同名时专辑入口、热歌入口和专辑播放图标各自走自己的目标，不因同名互相顶掉。
func TestDetailAlignmentSameNameTargets(t *testing.T) {
	t.Run("latest album opens its own page", func(t *testing.T) {
		a, _, latest := detailAlignmentApp()
		tt := ui.NewTester(a.view, 1440, 900)
		settled(tt)
		if err := tt.Click(T("Album") + " · " + latest.Name); err != nil {
			t.Fatalf("latest album entry not clickable: %v", err)
		}
		settled(tt)
		if a.route.page != pageAlbum || a.route.id != latest.ID {
			t.Fatalf("opened %+v, want album %q", a.route, latest.ID)
		}
	})

	t.Run("hot song plays from the hot list", func(t *testing.T) {
		a, page, _ := detailAlignmentApp()
		tt := ui.NewTester(a.view, 1440, 900)
		settled(tt)
		hot, ok := tt.AccessByRole(ui.RoleButton, page.HotTracks[0].Name)
		if !ok || hot.Offscreen {
			t.Fatalf("no visible hot row button for %q", page.HotTracks[0].Name)
		}
		tt.ClickAt(hot.Bounds.Center())
		settled(tt)
		if cur := a.pl.Current(); cur == nil || cur.ID != page.HotTracks[0].ID {
			t.Fatalf("playing %+v, want hot song %q", cur, page.HotTracks[0].ID)
		}
		if q := a.pl.Queue(); len(q) != len(page.HotTracks) {
			t.Fatalf("queued %d songs, want the hot list", len(q))
		}
		// 点的是热门行而不是同名专辑：页面仍停在歌手页。
		if a.route.page != pageArtist || a.route.id != "7" {
			t.Fatalf("hot song click left the artist page: %+v", a.route)
		}
		// 来源记的是普通列表里的下标，不是热门列表里的位置。
		if a.playSource == nil || a.playSource.row != 1 {
			t.Fatalf("play source = %+v, want row 1 of the page tracks", a.playSource)
		}
	})

	t.Run("album play icon keeps the artist page", func(t *testing.T) {
		a, _, latest := detailAlignmentApp()
		tt := ui.NewTester(a.view, 1440, 900)
		settled(tt)
		play, ok := tt.AccessByRole(ui.RoleButton, Tf("Play %s", latest.Name))
		if !ok || play.Offscreen {
			t.Fatalf("no visible play button for album %q", latest.Name)
		}
		tt.ClickAt(play.Bounds.Center())
		settled(tt)
		if a.route.page != pageArtist || a.route.id != "7" {
			t.Fatalf("album play icon opened the album: %+v", a.route)
		}
		if a.pl.Current() == nil {
			t.Fatal("album play icon did not start playback")
		}
	})

	t.Run("latest album opens without hot songs", func(t *testing.T) {
		a, page, latest := detailAlignmentApp()
		page.HotTracks = nil
		tt := ui.NewTester(a.view, 1440, 900)
		settled(tt)
		if err := tt.Click(T("Album") + " · " + latest.Name); err != nil {
			t.Fatalf("latest album entry not clickable without hot songs: %v", err)
		}
		settled(tt)
		if a.route.page != pageAlbum || a.route.id != latest.ID {
			t.Fatalf("opened %+v, want album %q", a.route, latest.ID)
		}
	})
}
