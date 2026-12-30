package app

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func collabApp() *app {
	a := newTestApp()
	without(a, "account", "signIn", "isLiked")
	const count = 18
	for i := range count {
		id := fmt.Sprint(i)
		al := music.Album{ID: id, Name: fmt.Sprintf("Studio %02d", i), Artists: []music.Artist{{Name: "Glass Lake"}}, Released: "2025", ImageURL: "demo:" + id}
		a.savedAlbums = append(a.savedAlbums, al)
		col := hsvColor(float64(i)*360/float64(count), .84, .92)
		img := coverImage(col, col.Mix(s.Hex("#172230"), .55))
		giveCover(a, al.ImageURL, img)
	}
	names := []string{"雾屿", "林北屿", "南窗", "江渡", "沐夏", "声岛", "鹿鸣", "星桥", "弧光", "顾迟"}
	people := make([]music.Artist, len(names))
	for i, name := range names {
		people[i] = music.Artist{ID: fmt.Sprint(i), Name: name}
		a.artists[people[i].ID] = &artistData{page: &music.ArtistPage{Artist: people[i]}}
	}
	for j, link := range [][3]int{{0, 1, 6}, {0, 2, 5}, {0, 3, 4}, {0, 4, 3}, {0, 5, 3}, {0, 6, 2}, {0, 7, 2}, {0, 8, 2}, {0, 9, 1}, {1, 3, 2}, {2, 4, 1}, {1, 9, 3}, {5, 6, 2}} {
		for i := range link[2] {
			id := fmt.Sprintf("pair-%d-%d", j, i)
			tr := song(id, []string{"她写的夏天", "逆风的晴天", "回声经过海面", "海边公路", "交换季节", "告别月台"}[i])
			tr.Artists = []music.Artist{people[link[0]], people[link[1]]}
			tr.Album = a.savedAlbums[(i*7+j)%18]
			tr.Album.Released = fmt.Sprint(2026 - i)
			tr.Credits = &music.WorkCredits{Writers: []music.Artist{people[4]}, Producers: []music.Artist{people[7]}}
			for _, ar := range tr.Artists {
				p := a.artists[ar.ID].page
				p.Tracks = append(p.Tracks, tr)
			}
		}
	}
	a.route = route{src: a.id, page: pageArtist, id: "0"}
	return a
}

// 同一歌曲出现在多个缓存时只算一次，不连同名不同 ID、其他来源或仅有专辑署名的人。
func TestCollabCredits(t *testing.T) {
	a := collabApp()
	tr := a.artists["0"].page.Tracks[0]
	a.recent = []music.Track{tr}
	other := tr
	other.ID = "other"
	other.Artists = []music.Artist{tr.Artists[0], {ID: "alias", Name: tr.Artists[1].Name}}
	other.Album.Artists = []music.Artist{{ID: "album-only", Name: "Solo"}}
	a.recent = append(a.recent, other)
	tr.Source = "another"
	tr.ID = "foreign"
	a.likedList = []music.Track{tr}
	g := a.library.collabIndex(nil)
	if len(g.works[0][partners("id:0", "id:alias")]) != 1 || g.people["id:album-only"].ID != "" {
		t.Fatal("artist IDs or album credits merged")
	}
	if n := len(g.works[0][partners("id:0", "id:1")]); n != 6 {
		t.Fatal(n)
	}
	if len(g.works[1][partners("id:0", "id:4")]) == 0 || len(g.works[2][partners("id:0", "id:7")]) == 0 || len(g.works[1][partners("id:4", "id:4")]) != 0 {
		t.Fatal("invalid writer/producer attribution")
	}
}

// 合作人头像一次只补查一位：成功后隔几秒才查下一位，失败立即停止，重试只重发失败的歌手。
func TestCollabAvatarsLoadSlowly(t *testing.T) {
	real := sessionAfter
	var later func()
	sessionAfter = func(_ time.Duration, fn func()) { later = fn }
	t.Cleanup(func() { sessionAfter = real })

	a := collabApp()
	delete(a.artists, "1")
	delete(a.artists, "2")
	requests := make(chan string, 8)
	fail := false
	fake(a).artist = func(id string) (*music.ArtistPage, error) {
		requests <- id
		if fail {
			return nil, errors.New("rate limited")
		}
		return &music.ArtistPage{Artist: music.Artist{ID: id, Name: "补查 " + id, ImageURL: "face:" + id}}, nil
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 1280, 790)
	settled(tt)
	clickDownloadUI(t, tt, T("Collaborations"))
	settled(tt)
	if got := wait(t, requests, "the first artist"); got != "1" || a.library.connections.avatarBusy != "id:1" || len(requests) != 0 {
		t.Fatalf("first request: %q busy %q", got, a.library.connections.avatarBusy)
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "collabs-avatar-loading.png", tt.Image())
	}
	runPost(t, ch)
	tt.Frame()
	if later == nil || a.library.connections.avatarBusy != "" || len(requests) != 0 {
		t.Fatalf("second artist requested before the gap: scheduled %v busy %q", later != nil, a.library.connections.avatarBusy)
	}
	fail = true
	later()
	tt.Frame()
	if got := wait(t, requests, "the second artist"); got != "2" {
		t.Fatalf("asked %q, want the second artist after the gap", got)
	}
	runPost(t, ch)
	tt.Frame()
	if len(requests) != 0 || !a.library.connections.avatarStopped {
		t.Fatal("kept going after a failure")
	}
	fail = false
	clickDownloadUI(t, tt, T("Retry"))
	tt.Frame()
	if got := wait(t, requests, "the retry"); got != "2" {
		t.Fatalf("retry asked %q, want the failed artist again", got)
	}
}

// 点连线只换作品，点头像换中心，切回后从所选两人的作品播放。
func TestCollabExplore(t *testing.T) {
	a := collabApp()
	tt := ui.NewTester(a.view, 1280, 790)
	settled(tt)
	clickDownloadUI(t, tt, T("Collaborations"))
	settled(tt)
	if a.route.page != pageCollabs {
		t.Fatal(a.route)
	}
	b, ok := tt.Find(Tf("Center on %s", "南窗"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	root, _ := tt.Find(Tf("Center on %s", "雾屿"))
	pos := ui.Point{X: (b.Center().X + root.Center().X) / 2, Y: (b.Center().Y + root.Center().Y) / 2}
	tt.ClickAt(pos)
	settled(tt)
	if a.connections.view.pair != partners("id:0", "id:2") || a.pl.Current() != nil {
		t.Fatalf("edge: %+v", a.connections.view)
	}
	clickDownloadUI(t, tt, Tf("Center on %s", "南窗"))
	settled(tt)
	if a.connections.view.center != "id:2" {
		t.Fatal(a.connections.view)
	}
	clickDownloadUI(t, tt, T("Previous view"))
	settled(tt)
	tt.Press(pos, 0)
	dragged := ui.Point{X: pos.X + 26, Y: pos.Y + 18}
	tt.MoveTo(dragged)
	tt.Release(dragged)
	tt.Frame()
	if a.connections.view.x == 0 || a.connections.view.pair != partners("id:0", "id:2") {
		t.Fatal("drag changed the pair instead of panning")
	}
	clickDownloadUI(t, tt, T("Reset"))
	settled(tt)
	tt.Scroll(pos, 0, -70)
	tt.Frame()
	if a.connections.view.zoom <= 1 || a.connections.view.center != "id:0" {
		t.Fatal(a.connections.view)
	}
	clickDownloadUI(t, tt, T("Producers"))
	settled(tt)
	if a.connections.view.kind != 2 {
		t.Fatal(a.connections.view)
	}
	clickDownloadUI(t, tt, T("Previous view"))
	settled(tt)
	clickDownloadUI(t, tt, T("Play All"))
	tt.Frame()
	if len(a.pl.Queue()) != 5 || a.pl.Current() == nil || a.pl.Current().Source != a.id {
		t.Fatalf("wrong queue %d", len(a.pl.Queue()))
	}
}

// 检查星图在窄窗、宽窗下的节点、连线和能独立滚动的作品栏。
func TestCollabFrames(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(lang)
	for _, w := range []float32{1280, 880} {
		a := collabApp()
		tt := ui.NewTester(a.view, w, w*.525+118)
		tt.SetDark(w > 900)
		settled(tt)
		saveFrame(t, dir, fmt.Sprintf("artist-atlas-%.0f.png", w), tt.Image())
		clickDownloadUI(t, tt, T("Collaborations"))
		settled(tt)
		saveFrame(t, dir, fmt.Sprintf("collabs-%.0f.png", w), tt.Image())
	}
}
