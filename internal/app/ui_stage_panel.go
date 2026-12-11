package app

import (
	"embed"
	"encoding/json"
	"image/jpeg"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 用 TestFoliaEmbeddedFrames 的自写歌词样例截取静帧，打开面板时不用并行启动各个渲染器。
//
//go:embed stagepreviews/*.jpg stagepreviews/motion/*.jpg
var stagePreviewFiles embed.FS

var stagePreviews = sync.OnceValue(func() map[string]*ui.Bitmap {
	previews := make(map[string]*ui.Bitmap, len(stageStyles))
	for _, style := range stageStyles {
		id := style.id
		if id == "" {
			id = "classic"
		}
		// 模组样式的 ID 带冒号（mod:<目录>:<名字>），文件名里换成短横线。
		file, err := stagePreviewFiles.Open("stagepreviews/" + strings.ReplaceAll(id, ":", "-") + ".jpg")
		if err != nil {
			continue
		}
		img, err := jpeg.Decode(file)
		file.Close()
		if err == nil {
			previews[style.id] = ui.NewBitmap(img)
		}
	}
	return previews
})

const (
	stagePreviewDelay = 280 * time.Millisecond
	stagePreviewFPS   = 12
	stagePreviewTileW = 160
	stagePreviewTileH = 90
)

type stagePreviewMotion struct {
	candidate string
	from      time.Time
	strip     *ui.Bitmap
	src       ui.Rect
}

// 播放原舞台样例的帧图，只解码当前候选；整个面板最多保留一张动态预览。
func (m *stagePreviewMotion) frame(candidate string) {
	c := ui.Current()
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Preferences().ReduceMotion || c.WindowHidden() {
		candidate = ""
	}
	if candidate != m.candidate {
		*m = stagePreviewMotion{candidate: candidate, from: c.Now().Add(stagePreviewDelay)}
	}
	if candidate == "" {
		return
	}
	if remain := m.from.Sub(c.Now()); remain > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(remain)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if m.strip == nil {
		// 模组样式的 ID 带冒号，和静帧一样换成短横线再找文件。
		file, err := stagePreviewFiles.Open("stagepreviews/motion/" + strings.ReplaceAll(candidate, ":", "-") + ".jpg")
		if err != nil {
			return
		}
		img, err := jpeg.Decode(file)
		file.Close()
		if err != nil || img.Bounds().Dx() != stagePreviewTileW || img.Bounds().Dy()%stagePreviewTileH != 0 {
			return
		}
		m.strip = ui.NewBitmap(img)
	}
	_, h := m.strip.Size()
	frameStep := time.Second / stagePreviewFPS
	frame := min(int(c.Now().Sub(m.from)/frameStep), h/stagePreviewTileH-1)
	if frame < h/stagePreviewTileH-1 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(m.from.Add(time.Duration(frame+1) * frameStep).Sub(c.Now()))
	}
	m.src = ui.Rect{Y: float32(frame * stagePreviewTileH), W: stagePreviewTileW, H: stagePreviewTileH}
}

func (a *app) saveStageDisplay() {
	if err := a.settings.save(); err != nil {
		a.toast = T("Could not save display preferences")
	}
}

func (a *app) stagePanel() {
	c := ui.Current()
	if !a.stagePanelOpen {
		a.stagePreview = stagePreviewMotion{}
		return
	}
	if !a.nowPlaying || a.npPane != paneStage || a.pl.Current() == nil {
		a.stagePanelOpen = false
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	width := min(816, w-32)
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.stagePanelOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.stagePanelOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .38)))
		panel.Label(T("Stage Style")).Width(width).Height(min(582, h-32)).Padding(16, 20).Gap(12).
			Radius(16).Background(p.bg).Border(1, p.hairline).TextColor(p.text)
		// 鼠标停在一张卡上时按 Tab，预览应跟随键盘；再次移动鼠标即可接回。
		type previewInput struct {
			x, y     float32
			keyboard bool
		}
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		input := ui.Local(panel, "preview-input", func() previewInput { return previewInput{} })
		x, y, _ := backdrop.PointerPosition()
		if x != input.x || y != input.y {
			input.x, input.y, input.keyboard = x, y, false
		}
		panel.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown {
				input.keyboard = true
			}
		})
		ui.Row().Key("header").Style(s.Align(s.Center)).Children(func() {
			ui.Text(T("Stage Style")).Style(s.Grow(1), s.FontSize(20), s.FontWeight(700))
			// TODO(mygo 1.0): this handler changes a.stagePanelOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconX, 18, p.muted, T("Close")).Key("close").AutoFocus().OnClick(func() {
				a.stagePanelOpen = false
			})
		})
		a.stageStyleGrid("stage-styles", width, a.stageStyleFor(a.pl.Current()), input.keyboard, func(id string) {
			a.saveStageChoice(id, "")
		})
		a.stagePanelOptions()
	}).Key("stage-panel")

}

func (a *app) stagePanelOptions() {
	c := ui.Current()
	p := a.pal
	ui.Row().Key("stage-settings").Style(s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		a.stageControlMenu(
			pillButton(iconDown, T("Stage background"), p.sidebar, p.text).Key("background").Label(T("Stage background")),
			func(menu *ui.Menu) { a.stageBackgroundMenu(menu) })
		a.stageControlMenu(
			pillButton(iconDown, T("Song Colors"), p.sidebar, p.text).Key("colors").Label(T("Song Colors")),
			a.stagePaletteMenu)
		a.stageControlMenu(
			pillButton(iconDown, T("Beat effects"), p.sidebar, p.text).Key("beats").Label(T("Beat effects")),
			a.stageBeatMenu)
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if a.stageWeb.failed {
			// TODO(mygo 1.0): this handler changes a.stageWeb.failed, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			pillButton(nil, T("Retry full lyric stage"), p.sidebar, p.text).Key("retry").
				Label(T("Retry full lyric stage")).OnClick(func() {
				a.stageWeb.failed = false
			})
		} else if pillButton(nil, T("Style settings"), p.sidebar, p.text).Key("details").
			Label(T("Style settings")).Disabled(!a.stageWeb.ready).Clicked() {
			a.stagePanelOpen = false
			a.stageWeb.settingsOpen = true
		}
	})
	if a.stageWeb.ready {
		a.stageQuickTuning()
	}
	ui.Row().Key("motion-options").Style(s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Motion Intensity")).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(0, 6, 0, 0))
		for _, option := range stageIntensities {
			id := a.settings.StageIntensity
			picked := id == option.id || id == "" && option.id == "standard"
			fill, fg := p.sidebar, p.text
			if picked {
				fill, fg = p.accent, p.onAccent
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if pillButton(nil, T(option.label), fill, fg).Key(option.id).
				Label(T(option.label)).Selected(picked).Clicked() && !picked {
				a.settings.StageIntensity = option.id
				a.saveStageDisplay()
			}
		}
		// 火花由原生歌词绘制，完整网页舞台使用各主题自己的动效。
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.stageWeb.ready {
			ui.Box().Style(s.Grow(1))
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep a.settings.StageSparks in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if ui.Switch(&a.settings.StageSparks, T("Sparks")).Key("sparks").Changed() {
				a.saveStageDisplay()
			}
			// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Sparks")).Style(s.FontSize(12), s.TextColor(p.text))
		}
	})
	// 随机开关不需要 AI 连接；手动生成配色仍取决于 AI 配置。
	ui.Row().Key("auto-options").Style(s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Box().Style(s.Grow(1))
		// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep a.settings.StageRandom in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Switch(&a.settings.StageRandom, T("Random stage")).Key("stage-random").Changed() {
			a.saveStageDisplay()
		}
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Random stage")).Style(s.FontSize(12), s.TextColor(p.text))
		if a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
			pillButton(nil, T("Reset this song's stage"), p.sidebar, p.text).Key("reset-song-stage").OnClick(func() {
				a.resetStageChoice()
			})
		}
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.settings.StageRandom {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Unset styles and backgrounds vary by song.")).Style(s.FontSize(11), s.TextColor(p.muted))
	}
}

// 这里改的是主题本身的参数，和网页高级设置共用同一份保存值。
func (a *app) stageQuickTuning() {
	c := ui.Current()
	style := a.stageStyleFor(a.pl.Current())
	var tuning map[string]json.RawMessage
	_ = json.Unmarshal(a.settings.StageTunings[style], &tuning)
	if tuning == nil {
		tuning = make(map[string]json.RawMessage)
	}
	var key, caption string
	var value json.RawMessage
	switch style {
	case "fume":
		key, caption, value = "cameraTrackingMode", "Camera: Smooth", json.RawMessage(`"stepped"`)
		if string(tuning[key]) == `"stepped"` {
			caption, value = "Camera: Stepped", json.RawMessage(`"smooth"`)
		}
	case "partita":
		key, caption, value = "showGuideLines", "Guide lines: On", json.RawMessage(`false`)
		if string(tuning[key]) == "false" {
			caption, value = "Guide lines: Off", json.RawMessage(`true`)
		}
	default:
		return
	}
	p := a.pal
	// TODO(mygo 1.0): this handler changes tuning[key], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	pillButton(nil, T(caption), p.sidebar, p.text).Key("stage-quick-tuning").OnClick(func() {
		tuning[key] = value
		if encoded, err := json.Marshal(tuning); err == nil {
			a.saveStageTuning(style, encoded)
		}
	})
}

// stageStyleGrid 画出带预览和分组的样式选择，舞台设置和导出面板共用。
func (a *app) stageStyleGrid(key string, width float32, selected string, keyboard bool, onPick func(string)) {
	p := a.pal
	cols := 1
	if width >= 584 {
		cols = 2
	}
	previews := stagePreviews()
	var hovered, focused string
	ui.ScrollView().Key(key).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(8), s.Padding(1, 5, 1, 1)).Children(func() {
		// 按表现方式分节：组标题可折叠，收起后只留这一行。
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for gi, group := range stageStyleGroups {
			var styles []struct{ id, label, group string }
			for _, style := range stageStyles {
				if style.group == group.id {
					styles = append(styles, style)
				}
			}
			if len(styles) == 0 {
				continue
			}
			// 组里有当前选中的样式时标题用正文色，收起后也能看出选在哪组。
			title := p.muted
			for _, style := range styles {
				if stageStyleID(style.id) == stageStyleID(selected) {
					title = p.text
				}
			}
			header := ui.ButtonBase().Key("stage-group-"+group.id).Style(s.Height(24), s.Gap(4), s.Padding(0), s.Align(s.Center), s.AlignSelf(s.Start)).Label(T(group.label))
			header.Children(func() {
				icon := iconDown
				if a.stageCollapsed[group.id] {
					icon = iconForward
				}
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icon).Style(s.Width(12), s.Height(12), s.TextColor(p.muted))
				// TODO(mygo 1.0): .TextColor(title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T(group.label)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(title))
			})
			// TODO(mygo 1.0): this handler changes a.stageCollapsed, a.stageCollapsed[group.id], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			header.OnClick(func() {
				if a.stageCollapsed == nil {
					a.stageCollapsed = make(map[string]bool)
				}
				a.stageCollapsed[group.id] = !a.stageCollapsed[group.id]
			})
			if a.stageCollapsed[group.id] {
				continue
			}
			for first := 0; first < len(styles); first += cols {
				ui.Row().Key(gi*1000 + first).Style(s.Gap(8)).Children(func() {
					for _, style := range styles[first:min(first+cols, len(styles))] {
						picked := stageStyleID(style.id) == stageStyleID(selected)
						fill, edge := p.sidebar, p.hairline
						if picked {
							fill, edge = p.accent.Alpha(.09), p.accent.Alpha(.75)
						}
						card := ui.ButtonBase().Key(style.id).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(68), s.Gap(12), s.Padding(5, 12, 5, 5), s.Radius(9), s.Align(s.Center)).Label(T(style.label)).Selected(picked)
						id := stageStyleID(style.id)
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if card.Hovered() {
							hovered = id
						}
						if card.FocusVisible() {
							focused = id
						}
						if !picked && (hovered == id || focused == id) {
							fill = p.hover
						}
						// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						card.Style(s.Background(fill)).Border(1, edge).Children(func() {
							// 模组样式没有预置静帧，不占预览位，名字直接靠左排。
							if bmp := previews[style.id]; bmp != nil {
								preview := ui.Box().Key("preview").Style(s.Width(104), s.Height(56), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(5)).PassThrough(true)
								preview.Children(func() { ui.Image(bmp).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill)) })
								preview.DrawOver(func(p *ui.Painter, dst ui.Rect) {
									if strip := a.stagePreview.strip; strip != nil && a.stagePreview.candidate == id {
										p.Clip(dst, 5, func() { p.ImageRegion(strip, a.stagePreview.src, dst, ui.ImageOptions{}) })
									}
								})
								// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(T(style.label)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(650), s.TextColor(p.text), s.SingleLine(true))
							} else {
								// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(T(style.label)).Style(s.Grow(1), s.MinWidth(0), s.Margin(10, 0, 0, 0), s.FontSize(14), s.FontWeight(650), s.TextColor(p.text), s.SingleLine(true))
							}
							if picked {
								// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(p.accent))
							}
						})
						card.OnClick(func() {
							onPick(stageStyleID(style.id))
						})
					}
					if cols == 2 && first+1 == len(styles) {
						ui.Box().Style(s.Grow(1), s.Basis(0))
					}
				})
			}
		}
	})
	candidate := hovered
	if keyboard {
		candidate = focused
	}
	a.stagePreview.frame(candidate)
}
