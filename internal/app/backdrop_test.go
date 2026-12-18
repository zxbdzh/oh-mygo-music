package app

import (
	"image"
	"image/draw"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// The drift eases in as the music plays and glides to a stop as it
// pauses; the bass swells and settles.
func TestBackdropDrifts(t *testing.T) {
	var bd backdropCache
	now := time.Unix(0, 0)
	var quiet [player.Bands]float32
	for range 120 {
		now = now.Add(backdropFrame)
		bd.step(now, true, quiet, true)
	}
	if bd.speed != 1 || bd.drift <= 0 {
		t.Fatalf("playing: speed %v, drift %v", bd.speed, bd.drift)
	}
	var loud [player.Bands]float32
	for i := range loud {
		loud[i] = 1
	}
	now = now.Add(backdropFrame)
	bd.step(now, true, loud, true)
	if bd.level.group(0, 6) <= 0.2 {
		t.Errorf("bass %v on a beat", bd.level.group(0, 6))
	}
	moving := true
	for range 120 {
		now = now.Add(backdropFrame)
		moving = bd.step(now, false, quiet, false)
	}
	if moving || bd.speed != 0 {
		t.Errorf("paused: still moving, speed %v", bd.speed)
	}
	at := bd.drift
	now = now.Add(time.Second)
	bd.step(now, false, quiet, false)
	if bd.drift != at {
		t.Error("drifted while paused")
	}
}

// With MM_FRAMES set, saves the fog of a few covers' colors as it drifts,
// and on a beat, one row a color.
func TestBackdropDriftFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	const w, h = 300, 420
	var rows []*image.RGBA
	for _, tint := range []style.Color{style.RGB(220, 120, 160), style.RGB(90, 140, 220), style.RGB(240, 200, 110)} {
		shots := []struct{ drift, bass float32 }{{0, 0}, {2, 0}, {4, 0}, {4, 0.9}}
		row := image.NewRGBA(image.Rect(0, 0, w*len(shots), h))
		for i, s := range shots {
			tt := ui.NewTester(func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) { drawFog(p, r, tint, s.drift, s.bass) })
			}, w, h)
			tt.Frame()
			shot := tt.Image()
			draw.Draw(row, image.Rect(i*w, 0, (i+1)*w, h), shot, shot.Bounds().Min, draw.Src)
		}
		rows = append(rows, row)
	}
	out := image.NewRGBA(image.Rect(0, 0, rows[0].Bounds().Dx(), h*len(rows)))
	for i, r := range rows {
		draw.Draw(out, image.Rect(0, i*h, r.Bounds().Dx(), (i+1)*h), r, image.Point{}, draw.Src)
	}
	saveFrame(t, dir, "drift.png", out)
}

// 回归：漂移时模糊封面仍铺满窗口。早先放大以左上角为基准，漂到某些相位时左缘会露出纯色底。
func TestBackdropCoversWindowWhileDrifting(t *testing.T) {
	for _, size := range []struct{ w, h int }{{1180, 780}, {600, 900}} {
		// 有封面和没封面各渲染一次；两者的边缘若相同，说明封面没有铺到边。
		open := func(cover bool) (*app, *ui.Tester) {
			a := newTestApp()
			tr := song("7", "Northern Lights", "Solveig")
			if cover {
				tr = coveredSong(a)
			}
			a.pl.Cue([]music.Track{tr})
			a.nowPlaying.Set(true)
			a.npPane.Set(paneLyrics)
			tt := ui.NewTester(a.view, float32(size.w), float32(size.h))
			tt.SetDark(true)
			tt.Advance(2 * time.Second)
			tt.Frame() // 先让封面淡入完成
			tt.Advance(2 * time.Second)
			return a, tt
		}
		coveredApp, coveredTT := open(true)
		bareApp, bareTT := open(false)
		// 横向位移的一个完整周期是 70，17.5 和 52.5 是两个极值。
		for _, drift := range []float64{0, 8.75, 17.5, 26.25, 35, 43.75, 52.5, 61.25} {
			for _, page := range []struct {
				a  *app
				tt *ui.Tester
			}{{coveredApp, coveredTT}, {bareApp, bareTT}} {
				page.a.backdropCache.drift = drift
				bump(page.a.settingsRev) // 没有状态变化就不会重画背景
				page.tt.Frame()
			}
			with, without := coveredTT.Image(), bareTT.Image()
			w, h := size.w, size.h-playerBarHeight
			for _, at := range []image.Point{{1, h / 2}, {w - 2, h / 2}, {w / 2, 1}, {w / 2, h - 2}} {
				c, d := with.RGBAAt(at.X, at.Y), without.RGBAAt(at.X, at.Y)
				gap := abs(int(c.R)-int(d.R)) + abs(int(c.G)-int(d.G)) + abs(int(c.B)-int(d.B))
				if gap < 60 {
					t.Errorf("drift %v, %dx%d, at %v: the wash does not reach the edge: %v over the base %v", drift, size.w, size.h, at, c, d)
				}
			}
		}
	}
}

// 普通播放页的文字颜色跟着背景走：蒙层压得住就用白，压不住才用深墨。
func TestReadingInkFollowsBackdropBrightness(t *testing.T) {
	a := newTestApp()
	a.npPane.Set(paneLyrics)
	a.npArt = &artwork{luma: 0.9}
	if a.readingLight() {
		t.Error("bright cover under the default veil should keep white ink")
	}
	a.settings.CoverBackdropStyle.Shade = 0
	if !a.readingLight() {
		t.Error("bright cover with the shade turned down should take dark ink")
	}
	a.npArt = &artwork{luma: 0.1}
	if a.readingLight() {
		t.Error("dark cover should keep white ink")
	}
}

// 封面背景曾溢出播放页：它画在离屏表面的 4px 余量里，底栏改成玻璃后没有实底遮住，
// 底栏上沿就露出一条没压暗的封面。底栏最上面几行必须是同一种底色。
func TestBackdropStopsAtThePlayerBar(t *testing.T) {
	for _, dark := range []bool{true, false} {
		a := newTestApp()
		a.pl.Cue([]music.Track{coveredSong(a)})
		a.nowPlaying.Set(true)
		a.npPane.Set(paneLyrics)
		tt := ui.NewTester(a.view, 1180, 780)
		tt.SetDark(dark)
		tt.Advance(2 * time.Second)
		tt.Frame()
		img := tt.Image()
		top := 780 - playerBarHeight
		for _, x := range []int{2, 300, 590, 880, 1177} {
			c, d := img.RGBAAt(x, top+1), img.RGBAAt(x, top+8)
			if c != d {
				t.Errorf("dark=%v, x=%d: the bar's top rows differ, %v over %v: the backdrop spills into the bar", dark, x, c, d)
			}
		}
	}
}
