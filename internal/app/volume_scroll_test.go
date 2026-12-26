package app

import (
	"image"
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Scrolling any volume control changes the app's volume and clamps it;
// wheel distances from Windows used to turn it by a quarter or more.
func TestVolumeControlsScroll(t *testing.T) {
	for _, control := range []string{"button", "slider", "bar"} {
		t.Run(control, func(t *testing.T) {
			a := newTestApp()
			tt := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					switch control {
					case "button":
						a.volumeButton(white)
					case "slider":
						a.nativeVolumeSlider(popoverColors(false))
					case "bar":
						a.volumeSlider(white, white.Alpha(0.15), 110)
					}
				})
			}, 300, 300)
			for _, tc := range []struct {
				name    string
				start   float64
				dx, dy  float32
				precise bool
				want    float64
			}{
				{"wheel down 3 lines", 0.5, 0, 99, false, 0.47},
				{"wheel down 4 lines", 0.5, 0, 132, false, 0.47},
				{"wheel up", 0.5, 0, -132, false, 0.53},
				{"horizontal wheel", 0.5, 40, 0, false, 0.5},
				{"touchpad", 0.5, 0, 40, true, 0.4},
				{"horizontal touchpad", 0.5, 40, 0, true, 0.5},
				{"lower bound", 0.01, 0, 99, false, 0},
				{"upper bound", 0.99, 0, -99, false, 1},
			} {
				a.volume = tc.start
				tt.Frame()
				r, ok := tt.Find("Volume")
				if !ok {
					t.Fatal("no volume control")
				}
				x, y := r.X+r.W/2, r.Y+r.H/2
				if tc.precise {
					tt.Scroll(ui.Point{X: x, Y: y}, tc.dx, tc.dy)
				} else {
					tt.Wheel(ui.Point{X: x, Y: y}, tc.dx, tc.dy, false, 0)
				}
				if math.Abs(a.volume-tc.want) > 1e-9 {
					t.Errorf("%s: volume = %v, want %v", tc.name, a.volume, tc.want)
				}
			}
		})
	}
}

// 双击横向和弹层滑杆都要恢复默认值，下一次滚轮从复位后的音量继续。
func TestVolumeDoubleClick(t *testing.T) {
	for _, vertical := range []bool{true, false} {
		a := newTestApp()
		tt := ui.NewTester(func() {
			if vertical {
				a.nativeVolumeSlider(popoverColors(false))
			} else {
				a.volumeSlider(white, white.Alpha(0.15), 110)
			}
		}, 240, 200)
		tt.Frame()
		at := find(t, tt, "Volume").Center()
		tt.ClickCount(at, 2)
		want := defaultSettings().Volume
		if a.volume != want || a.settings.Volume != want || a.volumeSignal().Peek() != want {
			t.Fatalf("vertical=%v got %v, want %v", vertical, a.volume, want)
		}
		tt.Wheel(at, 0, 60, false, 0)
		if math.Abs(a.volume-(want-wheelVolumeStep)) > 1e-6 {
			t.Fatalf("wheel ignored reset: %v", a.volume)
		}
	}
}

// 横向拖动离开细轨道仍实时调音，松手后放开舞台播控，键盘继续从实际音量调节。
func TestBarVolumeDrag(t *testing.T) {
	a := newTestApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center)).Children(func() {
			a.volumeSlider(white, white.Alpha(0.15), 110)
		})
	}, 240, 120)
	r, ok := tt.Find(T("Volume"))
	if !ok {
		t.Fatal("missing volume slider")
	}
	check := func(want float64, held bool) {
		t.Helper()
		if math.Abs(a.volume-want) > 0.001 || a.settings.Volume != a.volume || a.controlsPopup.Peek() != held {
			t.Fatalf("volume %v, saved %v, controls held %v, want %v and %v", a.volume, a.settings.Volume, a.controlsPopup.Peek(), want, held)
		}
	}
	tt.Press(r.Center(), 0)
	check(0.5, true)
	tt.MoveTo(ui.Point{X: r.X - 5, Y: 10})
	check(0, true)
	tt.MoveTo(ui.Point{X: r.X + r.W + 5, Y: 10})
	check(1, true)
	end := ui.Point{X: r.X + 0.65*r.W, Y: 10}
	tt.MoveTo(end)
	check(0.65, true)
	tt.Release(end)
	check(0.65, false)
	tt.Key(0, ui.KeyLeft)
	check(0.64, false)
}

// 窄窗展开竖向滑杆后，拖到上端应立即调满，松手后方向键继续从实际音量调节。
func TestVolumePopoverDrag(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 760, 600)
	tt.SetDark(true)
	settled(tt)
	if err := tt.Click(T("Volume")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	slider, ok := tt.AccessByRole(ui.RoleSlider, T("Volume"))
	if !ok {
		t.Fatal("missing volume popover slider")
	}
	r := slider.Bounds
	tt.Press(r.Center(), 0)
	settled(tt)
	if math.Abs(a.volume-0.5) > 0.001 {
		t.Fatalf("volume at center = %v", a.volume)
	}
	saveHoverFrame(t, tt, "volume-popover-held")
	top := ui.Point{X: r.Center().X, Y: r.Y - 4}
	tt.MoveTo(top)
	settled(tt)
	if a.volume != 1 || a.settings.Volume != 1 {
		t.Fatalf("volume at top = %v, saved %v", a.volume, a.settings.Volume)
	}
	saveHoverFrame(t, tt, "volume-popover-top")
	tt.Release(top)
	tt.Key(0, ui.KeyDown)
	if math.Abs(a.volume-0.99) > 0.001 {
		t.Fatalf("volume after key = %v", a.volume)
	}
}

// 对照底栏原尺寸下的悬停、按压、端点和松手，覆盖亮暗底与封面强调色。
func TestBarVolumeFrames(t *testing.T) {
	dir := framesDir(t)
	for _, mode := range []string{"dark", "light", "lyrics"} {
		a, tt, _ := playingApp()
		tt.SetDark(mode != "light")
		tt.SetScale(2)
		a.nowPlaying.Set(mode == "lyrics")
		a.setPlayerVolume(0.62)
		settled(tt)
		r, ok := tt.Find(T("Volume"))
		if !ok {
			t.Fatal("missing volume slider")
		}
		at := func(x float32) ui.Point { return ui.Point{X: r.X + r.W*x, Y: r.Center().Y} }
		save := func(state string) {
			settled(tt)
			x, y := int(r.Center().X*2), int(r.Center().Y*2)
			saveFrame(t, dir, "volume-"+mode+"-"+state+".png", tt.Image().SubImage(image.Rect(x-350, y-80, x+240, y+80)))
		}
		tt.MoveTo(at(0.62))
		save("hover")
		tt.Press(at(0.62), 0)
		save("press")
		tt.MoveTo(at(0))
		save("min")
		tt.MoveTo(at(1))
		save("max")
		tt.Release(at(1))
		save("release")

		// 底栏曾沿用打开窗口时的玻璃状态，在同一窗口关闭再开启才能看出区别。
		for _, glass := range []string{"off", "on"} {
			a.settings.Glass = glass
			bump(a.settingsRev)
			settled(tt)
			tt.Press(at(0.62), 0)
			save("glass-" + glass)
			tt.Release(at(0.62))
		}
	}
}
