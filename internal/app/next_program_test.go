package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
)

// 真实歌曲右键只能插入所选曲；旧实现的整批预约会丢失原待播曲，窄首页封面则没有歌曲菜单。
func TestSongEntrypointsPreserveUpcomingQueue(t *testing.T) {
	for _, entry := range []string{"chart", "roaming-list", "home-title", "home-picks", "home-cover", "radio-song"} {
		t.Run(entry, func(t *testing.T) {
			a := newTestApp()
			without(a, "isLiked", "signIn")
			picked := song("picked", "Selected song")
			songs := []music.Track{picked, song("other", "Other suggestion")}
			label := picked.Name
			width := 1200
			a.pl.Cue(sourced(song("current", "Current song"), song("later", "Original upcoming"), song("last", "Last upcoming")))
			a.pl.Hold(42 * time.Second)
			switch entry {
			case "chart":
				a.playlists["chart"] = &music.Playlist{ID: "chart", Name: "Chart", Tracks: songs}
				a.browses["charts"] = &browseData{page: &music.Browse{Sections: []music.Section{{Playlists: []music.Playlist{{ID: "chart", Name: "Chart"}}}}}}
				a.route = route{page: pageBrowse, src: "fake", id: "charts"}
			case "roaming-list":
				a.browses["roaming"] = &browseData{page: &music.Browse{Sections: []music.Section{{Title: "Roaming", Tracks: songs}}}}
				a.route = route{page: pageBrowse, src: "fake", id: "roaming"}
			case "home-title", "home-picks", "home-cover":
				// 加第二个分区避免首页在推荐卡下方再铺一遍同名曲目。右侧预览用第二首，和卡片标题分开。
				a.home = &music.Browse{Sections: []music.Section{
					{Title: "Private roaming", Tracks: songs},
					{Title: "More", Tracks: []music.Track{song("more", "More songs")}},
				}}
				switch entry {
				case "home-picks":
					width = 1600
					picked, label = songs[1], songs[1].Name
				case "home-title":
					width = 800
				case "home-cover":
					label = "Selected song cover"
				}
			case "radio-song":
				a.stations, a.stationsOnce = []music.Station{{ID: "radio", Name: "Private roaming"}}, true
				a.route = route{page: pageStations, src: "fake"}
				a.pl.AttachRadio(radioName("fake", &a.stations[0]), func(func([]music.Track)) {})
				picked = a.pl.Queue()[0]
				label = picked.Name
			}
			tt := ui.NewTester(a.view, float32(width), 900)
			tt.Frame()
			if entry == "chart" {
				if err := tt.Click("Chart"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if a.route.page != pagePlaylist {
					t.Fatal("chart card did not open its songs")
				}
			}
			beforeRoute, beforeRadio := a.route, a.pl.Radio()
			queueSongNext(t, tt, label)
			want := []string{"current", picked.ID, "later", "last"}
			assertUpcomingIDs(t, a, want)
			if a.pl.Current().ID != "current" || a.pl.Position() != 42*time.Second || !a.pl.Playing() || a.route != beforeRoute || a.pl.Radio() != beforeRadio {
				t.Fatal("song menu changed current playback, page or radio")
			}
			for _, id := range []string{picked.ID, "later", "last"} {
				if err := tt.Click("Next"); err != nil {
					t.Fatal(err)
				}
				if a.pl.Current().ID != id {
					t.Fatalf("next played %q, want %q", a.pl.Current().ID, id)
				}
				assertUpcomingIDs(t, a, want)
			}
			if songs[0].Source != "" {
				t.Fatal("insertion mutated source page")
			}
		})
	}
}

// 首页封面与榜单歌曲沿用 PlayNext 的空队列开播、重复保留独立位置以及不可播禁用约定。
func TestSongEntrypointQueueEdges(t *testing.T) {
	for _, entry := range []string{"chart", "home-cover"} {
		for _, state := range []string{"empty", "duplicate", "unavailable"} {
			t.Run(fmt.Sprintf("%s/%s", entry, state), func(t *testing.T) {
				a := newTestApp()
				without(a, "isLiked", "signIn")
				picked := song("picked", "Selected song")
				picked.Unavailable = state == "unavailable"
				label := picked.Name
				if entry == "chart" {
					a.playlists["chart"] = &music.Playlist{ID: "chart", Name: "Chart", Tracks: []music.Track{picked}}
					a.route = route{page: pagePlaylist, src: "fake", id: "chart"}
				} else {
					a.home = &music.Browse{Sections: []music.Section{{Title: "Private roaming", Tracks: []music.Track{picked}}}}
					label = "Selected song cover"
				}
				if state != "empty" {
					a.pl.Cue(sourced(song("current", "Current song"), song("picked", "Already queued"), song("later", "Original upcoming")))
				}
				tt := ui.NewTester(a.view, 1200, 900)
				tt.Frame()
				if state == "unavailable" {
					if err := tt.RightClick(label); err != nil {
						t.Fatal(err)
					}
					if err := chooseMenuItem(tt, "Play Next"); err == nil {
						t.Fatal("unavailable song could be inserted")
					}
					assertUpcomingIDs(t, a, []string{"current", "picked", "later"})
					return
				}
				queueSongNext(t, tt, label)
				if state == "empty" {
					assertUpcomingIDs(t, a, []string{"picked"})
					if a.pl.Current() == nil || a.pl.Current().ID != "picked" {
						t.Fatal("empty queue did not select the song")
					}
				} else {
					assertUpcomingIDs(t, a, []string{"current", "picked", "picked", "later"})
					if a.pl.QueueEntryID(1) == a.pl.QueueEntryID(2) {
						t.Fatal("repeated songs share a queue position")
					}
				}
			})
		}
	}
}

func queueSongNext(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick(label); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Play Next"); err != nil {
		t.Fatalf("%v; menu %q", err, menuItems(tt))
	}
}

func assertUpcomingIDs(t *testing.T, a *app, want []string) {
	t.Helper()
	order, _ := a.pl.PlayOrder()
	got := make([]string, 0, len(order))
	for _, i := range order {
		tr := a.pl.Queue()[i]
		got = append(got, tr.ID)
		if tr.Source != "fake" {
			t.Fatalf("lost source: %+v", tr)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("play order %v, want %v", got, want)
	}
}
