package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/ai"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type songStagePalette struct {
	Version int             `json:"version"`
	Colors  ai.StagePalette `json:"colors"`
	Theme   *ai.StageTheme  `json:"theme,omitempty"`
	Cover   bool            `json:"cover,omitempty"`
	// v3：锁定的舞台配置。Locked 表示用户手动改过，随机不再覆盖这首歌。
	Style      string `json:"style,omitempty"`
	Background string `json:"background,omitempty"`
	Locked     bool   `json:"locked,omitempty"`
}

type stageSong struct {
	key string
	// 无稳定来源身份时仅按本次播放项区分，绝不写入设置。
	entry uint64
	item  *music.Track
}
type stagePaletteJob struct{ useWhenReady bool }
type stagePaletteState struct {
	jobs         map[stageSong]*stagePaletteJob
	excerptFor   stageSong
	temporaryFor stageSong
	temporary    songStagePalette
	ink          stageInk
	lastColors   ai.StagePalette
	lastInk      stageInk
}
type stageInk struct{ bg, primary, secondary, accent mygostyle.Color }

func (a *app) stageSong(tr *music.Track) stageSong {
	if tr == nil {
		return stageSong{}
	}
	if key := a.lyricTimingKey(tr); key != "" {
		digest := sha256.Sum256([]byte(key))
		return stageSong{key: hex.EncodeToString(digest[:])}
	}
	if order, at := a.pl.PlayOrder(); tr == a.pl.Current() && at >= 0 && at < len(order) {
		return stageSong{entry: a.pl.QueueEntryID(order[at])}
	}
	return stageSong{item: tr}
}

func (a *app) songStagePalette(song stageSong) songStagePalette {
	if song.key != "" {
		return a.settings.SongStagePalettes[song.key]
	}
	if a.stagePalette.temporaryFor == song {
		return a.stagePalette.temporary
	}
	return songStagePalette{}
}

func (a *app) storeStagePalette(song stageSong, entry songStagePalette) error {
	if song.key == "" {
		if song == a.stageSong(a.pl.Current()) {
			a.stagePalette.temporaryFor, a.stagePalette.temporary = song, entry
		}
		return nil
	}
	if a.settings.SongStagePalettes == nil {
		a.settings.SongStagePalettes = make(map[string]songStagePalette)
	}
	a.settings.SongStagePalettes[song.key] = entry
	return a.settings.save()
}

func stageExcerpt(lines []lyrics.Line) string {
	var excerpt []rune
	count := 0
	for _, line := range lines {
		text := strings.TrimSpace(line.Text)
		if text == "" {
			continue
		}
		if count > 0 {
			excerpt = append(excerpt, '\n')
		}
		for _, ch := range text {
			if len(excerpt) >= 300 {
				break
			}
			excerpt = append(excerpt, ch)
		}
		count++
		if count >= 8 || len(excerpt) >= 300 {
			break
		}
	}
	return strings.TrimSpace(string(excerpt))
}

func (a *app) stagePaletteMenu(menu *ui.Menu) {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	song := a.stageSong(tr)
	entry := a.songStagePalette(song)
	job := a.stagePalette.jobs[song]
	exists := entry.hasColors()
	coverLabel := T("Use Cover Colors")
	savedLabel := T("Use Saved Colors")
	cover := menu.Item(coverLabel).Radio(!exists || entry.Cover)
	if cover.Chosen() {
		if job != nil {
			job.useWhenReady = false
		}
		if exists && !entry.Cover {
			entry.Cover = true
			if a.storeStagePalette(song, entry) != nil {
				a.toast = T("Colors applied for this session; could not save")
			}
		}
	}
	selected, selectedLabel := cover, coverLabel
	active := songStagePalette{}
	if exists {
		saved := menu.Item(savedLabel).Radio(!entry.Cover)
		if saved.Chosen() {
			if job != nil {
				job.useWhenReady = true
			}
			entry.Cover = false
			if a.storeStagePalette(song, entry) != nil {
				a.toast = T("Colors applied for this session; could not save")
			}
		}
		if !entry.Cover {
			selected, selectedLabel, active = saved, savedLabel, entry
		}
	}
	ink, _ := stageThemeInk(stageWebKey{light: !a.pal.dark, art: a.npArt}, active)
	lines, _ := a.pl.Lyrics()
	line, word := stagePaletteSample(a.stageLyrics(tr, lines), active.Theme)
	// 在当前选项里显示实际颜色；禁用菜单项会把整张色样一起调灰。
	selected.Content(func(item ui.MenuItemContent) {
		c := item.Context
		ui.Column(c).Style(mygostyle.Gap(6), mygostyle.Padding(4, 0)).Children(func() {
			ui.Row(c).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(item.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(c, selectedLabel).Style(mygostyle.FontSize(13), mygostyle.TextColor(item.Text), mygostyle.Grow(1))
				for i, color := range []mygostyle.Color{ink.bg, ink.primary, ink.secondary, ink.accent} {
					// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(item.Muted.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
					ui.Box(c.Key(i)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.Radius(4), mygostyle.Background(color), mygostyle.BorderWidth(1), mygostyle.BorderColor(item.Muted.Alpha(0.45)))
				}
			})
			if word.Word != "" {
				before, after, _ := strings.Cut(line, word.Word)
				// TODO(mygo 1.0): .Background(ink.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(ink.primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spans([]ui.Span{c}).Style(mygostyle.Padding(7, 9), mygostyle.Radius(6), mygostyle.Background(ink.bg), mygostyle.FontSize(13), mygostyle.TextColor(ink.primary)).
					Children(func() {
						ui.Text(c, before)
						// TODO(mygo 1.0): .TextColor(readableOn(ink.bg, mygostyle.Hex(word.Color))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(c, word.Word).Style(mygostyle.TextColor(readableOn(ink.bg, mygostyle.Hex(word.Color))), mygostyle.FontWeight(650))
						ui.Text(c, after)
					})
			}
		})
	})
	menu.Separator()
	if strings.TrimSpace(a.settings.AIBaseURL) == "" || strings.TrimSpace(a.settings.AIModel) == "" {
		// TODO(mygo 1.0): this handler changes a.settingsPage, a.settingsQuery, a.stagePanelOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		menu.Item(T("Configure AI Connection")).OnClick(func() {
			a.settingsPage, a.settingsQuery = "ai", ""
			a.stagePanelOpen = false
			a.openSettings()
		})
		return
	}
	include := a.stagePalette.excerptFor == song
	// TODO(mygo 1.0): this handler changes a.stagePalette.excerptFor, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	menu.Item(T("Include Lyric Excerpt")).Subtitle(T("Up to 8 lines and 300 characters")).Checked(include).Disabled(job != nil || len(lines) == 0).OnClick(func() {
		a.stagePalette.excerptFor = song
		if include {
			a.stagePalette.excerptFor = stageSong{}
		}
	})
	label := T("Generate Song Colors")
	if exists {
		label = T("Regenerate Song Colors")
	}
	if job != nil {
		label = T("Generating Colors…")
	}
	menu.Item(label).Subtitle(T("Uses your configured model and may incur a charge")).Disabled(job != nil || strings.TrimSpace(tr.Name) == "").OnClick(func() {
		a.generateStagePalette(tr)
	})
}

// 预览只用当前显示歌词里实际命中的词，避免用另一首或原文已隐藏的摘录。
func stagePaletteSample(lines []lyrics.Line, theme *ai.StageTheme) (string, ai.StageWordColor) {
	if !theme.Valid() || len(theme.WordColors) == 0 {
		return "", ai.StageWordColor{}
	}
	for _, line := range lines {
		for _, word := range theme.WordColors {
			if strings.Contains(line.Text, word.Word) {
				return line.Text, word
			}
		}
	}
	return "", ai.StageWordColor{}
}

// generateStagePalette 让模型为当前曲生成配色；样式和背景由随机开关决定，
// 不在这里选择。
func (a *app) generateStagePalette(tr *music.Track) {
	song := a.stageSong(tr)
	if tr == nil || a.stagePalette.jobs[song] != nil || strings.TrimSpace(tr.Name) == "" {
		return
	}
	if tr != a.pl.Current() {
		return
	}
	title, artist := tr.Name, tr.ArtistNames()
	var excerpt string
	if a.stagePalette.excerptFor == song {
		lines, _ := a.pl.Lyrics()
		excerpt = stageExcerpt(lines)
		a.stagePalette.excerptFor = stageSong{} // 歌词授权只对这次生成有效。
	}
	cfg := a.aiConfig(false)
	if a.stagePalette.jobs == nil {
		a.stagePalette.jobs = make(map[stageSong]*stagePaletteJob)
	}
	job := &stagePaletteJob{useWhenReady: true}
	a.stagePalette.jobs[song] = job
	a.toast = T("Generating Colors…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		theme, err := ai.GenerateStagePalette(ctx, newAIClient(cfg), title, artist, excerpt)
		a.post(func() {
			if a.stagePalette.jobs[song] != job {
				return
			}
			delete(a.stagePalette.jobs, song)
			current := song == a.stageSong(a.pl.Current())
			if err != nil {
				if current {
					a.toast = stagePaletteError(err)
				}
				return
			}
			// 生成期间也可能手选了样式或背景，按完成时的记录只更新配色。
			entry := a.songStagePalette(song)
			entry.Version, entry.Colors, entry.Theme, entry.Cover = 2, theme.Dark, &theme, !job.useWhenReady
			saveErr := a.storeStagePalette(song, entry)
			if !current {
				return
			}
			switch {
			case saveErr != nil && !job.useWhenReady:
				a.toast = T("Song colors are available for this session only")
			case saveErr != nil:
				a.toast = T("Colors applied for this session; could not save")
			case !job.useWhenReady:
				a.toast = T("Song colors saved")
			default:
				a.toast = T("Song colors applied")
			}
		})
	}()
}

func stagePaletteError(err error) string {
	var service *ai.HTTPError
	switch {
	case errors.Is(err, ai.ErrInvalidPalette):
		return T("Invalid palette from the model. Try generating again.")
	case errors.Is(err, context.DeadlineExceeded):
		return T("Color request timed out. Try again.")
	case errors.As(err, &service):
		switch service.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return T("Check the API key in AI settings.")
		case http.StatusTooManyRequests:
			return T("Model rate limit reached. Try again later.")
		}
	}
	return T("Could not reach the color service. Try again.")
}

func stageLuminance(c mygostyle.Color) float64 {
	linear := func(b uint8) float64 {
		v := float64(b) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func readableStageInk(colors ai.StagePalette) stageInk {
	bg := mygostyle.Hex(colors.Background)
	// 原生舞台的按钮是浅色。适配模型给的亮底，同时给极亮视频透出的 10% 预留对比度。
	for stageLuminance(bg) > 0.075 {
		bg = bg.Mix(mygostyle.RGB(0, 0, 0), 0.16)
	}
	worst := stageLuminance(bg.Alpha(0.90).Over(white))
	ink := func(s string) mygostyle.Color {
		c := mygostyle.Hex(s)
		for (stageLuminance(c)+0.05)/(worst+0.05) < 4.5 {
			c = c.Mix(white, 0.18)
		}
		return c
	}
	return stageInk{bg: bg, primary: ink(colors.Primary), secondary: ink(colors.Secondary), accent: ink(colors.Accent)}
}

func (a *app) resolveStageInk(tr *music.Track, accent mygostyle.Color) stageInk {
	base := stageInk{primary: white, secondary: white.Alpha(0.72), accent: accent}
	if len(a.settings.SongStagePalettes) == 0 && a.stagePalette.temporary.Version == 0 {
		return base
	}
	entry := a.songStagePalette(a.stageSong(tr))
	// 只锁定了样式和背景、没带配色的结果不应该覆盖当前的文字颜色。
	if !entry.hasColors() || entry.Cover {
		return base
	}
	if entry.Colors != a.stagePalette.lastColors {
		a.stagePalette.lastColors = entry.Colors
		a.stagePalette.lastInk = readableStageInk(entry.Colors)
	}
	return a.stagePalette.lastInk
}

// stageStyleFor 取当前曲实际使用的样式：手动改过的歌用手动设置，
// 否则随机开关打开时按歌曲身份固定随机。
func (a *app) stageStyleFor(tr *music.Track) string {
	song := a.stageSong(tr)
	entry := a.songStagePalette(song)
	if entry.Locked && entry.Style != "" && stageStylePick(entry.Style) {
		return entry.Style
	}
	// 旧版只保存了锁，无法恢复当时选的样式，仍沿用全局默认。
	if a.settings.StageRandom && (!entry.Locked || entry.Style != "" || entry.Background != "") {
		return randomStageStyle(song)
	}
	return a.stageStyleSetting()
}

func (a *app) stageStyleSetting() string {
	if a.settings.StageStyle == "" {
		return "classic"
	}
	return a.settings.StageStyle
}

// stageBackgroundFor 取当前曲实际使用的背景：手动改过的歌用手动设置，
// 否则随机开关打开时按歌曲身份固定随机。
func (a *app) stageBackgroundFor(tr *music.Track) string {
	song := a.stageSong(tr)
	entry := a.songStagePalette(song)
	if entry.Locked && entry.Background != "" && stageBackgroundPick(entry.Background) {
		return entry.Background
	}
	if a.settings.StageRandom && (!entry.Locked || entry.Style != "" || entry.Background != "") {
		return randomStageBackground(song)
	}
	return a.stageBackgroundSetting()
}

func (a *app) stageBackgroundSetting() string {
	if a.settings.StageBackground == "" {
		return "latent"
	}
	return a.settings.StageBackground
}

// stageBeatsFor 只按全局设置，节拍不参与随机。
func (a *app) stageBeatsFor(*music.Track) string {
	return a.settings.StageBeatMode
}

// saveStageChoice 同一首歌可分别指定样式和背景，另一项继续按舞台设置决定。
func (a *app) saveStageChoice(style, background string) {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	song := a.stageSong(tr)
	entry := a.songStagePalette(song)
	if style != "" {
		entry.Style = style
	}
	if background != "" {
		entry.Background = background
	}
	entry.Locked = true
	if entry.Version == 0 {
		entry.Version = 3
	}
	if err := a.storeStagePalette(song, entry); err != nil {
		a.toast = T("Could not save display preferences")
	}
}

func (a *app) resetStageChoice() {
	song := a.stageSong(a.pl.Current())
	entry := a.songStagePalette(song)
	entry.Style, entry.Background, entry.Locked = "", "", false
	if err := a.storeStagePalette(song, entry); err != nil {
		a.toast = T("Could not save display preferences")
	}
}

func (e songStagePalette) hasColors() bool {
	switch e.Version {
	case 1:
		return e.Colors.Valid()
	case 2:
		return e.Theme.Valid()
	case 3:
		return e.Theme.Valid() && e.Colors.Valid()
	}
	return false
}

// shareStageLook 一次分享要带的舞台外观：样式、明暗、配色与两份参数。
// 取值口径与舞台窗口保持一致，否则分享和桌面看到的不是同一份数据。
type shareStageLook struct {
	Style      string
	Appearance string
	Bg         string
	Theme      json.RawMessage
	Tuning     json.RawMessage
	BgTuning   json.RawMessage
}

func (a *app) shareStageFor(tr *music.Track) shareStageLook {
	style := a.stageStyleFor(tr)
	// 桌面内部用 classic 表示经典流光，分享契约用空 ID 表示同一样式。
	if style == "classic" {
		style = ""
	}
	bg := a.stageBackgroundFor(tr)
	// 嵌入网页背景是一个私人地址，分享出去等于公开，分享页沙箱里也多半加载不出来。
	if bg == "url" {
		bg = "latent"
	}
	entry := a.songStagePalette(a.stageSong(tr))
	if entry.Cover || !entry.hasColors() {
		entry = songStagePalette{}
	}
	look := shareStageLook{Style: style, Bg: bg, Appearance: "dark", Theme: a.shareStageTheme(tr, entry)}
	if !a.pal.dark {
		look.Appearance = "light"
	}
	// 参数按样式分开存；只带当前样式和当前背景两份，其余样式在分享页用默认值。
	if raw := a.settings.StageTunings[style]; len(raw) > 0 {
		look.Tuning = raw
	}
	if raw := a.settings.StageTunings["bg:"+bg]; len(raw) > 0 {
		look.BgTuning = raw
	}
	return look
}

// shareStageTheme 生成明暗两套配色，分享页按接收者的明暗偏好自己选一套。
func (a *app) shareStageTheme(tr *music.Track, entry songStagePalette) json.RawMessage {
	art := a.npArt
	if tr != a.pl.Current() {
		// 分享的不是当前曲时封面取色对不上，退回默认 tint 比用错颜色好。
		art = nil
	}
	palette := func(light bool) map[string]string {
		_, p := stageThemeInk(stageWebKey{light: light, art: art}, entry)
		return map[string]string{"background": p.Background, "primary": p.Primary, "secondary": p.Secondary, "accent": p.Accent}
	}
	theme := map[string]any{"light": palette(true), "dark": palette(false)}
	if entry.Theme.Valid() {
		theme["wordColors"], theme["lyricsIcons"] = entry.Theme.WordColors, entry.Theme.Icons
	}
	data, err := json.Marshal(theme)
	if err != nil {
		return nil
	}
	return data
}

// stageStylePick 说 id 是不是清单里的样式；classic 是 Flow 的空 ID 别名。
func stageStylePick(id string) bool {
	for _, s := range stageStyles {
		if s.id == id || id == "classic" && s.id == "" {
			return true
		}
	}
	return false
}

// stageBackgroundPick 只接受应用提供的背景类型。
func stageBackgroundPick(id string) bool {
	for _, b := range stageBackgrounds {
		if b.id == id {
			return true
		}
	}
	return false
}

func readableOn(bg, fg mygostyle.Color) mygostyle.Color {
	l := stageLuminance(bg)
	end := white
	if l > 0.179 {
		end = mygostyle.RGB(0, 0, 0)
	}
	for {
		f := stageLuminance(fg)
		if (max(l, f)+0.05)/(min(l, f)+0.05) >= 4.5 {
			return fg
		}
		next := fg.Mix(end, 0.16)
		if next == fg {
			return end
		}
		fg = next
	}
}

func stageThemeInk(key stageWebKey, entry songStagePalette) (stageInk, ai.StagePalette) {
	p := entry.Colors
	if entry.Theme.Valid() {
		if key.light {
			p = entry.Theme.Light
		} else {
			p = entry.Theme.Dark
		}
	}
	if !p.Valid() || key.light && !entry.Theme.Valid() {
		tint := mygostyle.Hex("#6377a2")
		if key.art != nil && !key.art.failed {
			tint = key.art.tint
		}
		if entry.Colors.Valid() {
			tint = mygostyle.Hex(entry.Colors.Accent)
		}
		if key.light {
			p = ai.StagePalette{Background: stageCSSColor(tint.Mix(white, .89)), Primary: "#192432", Secondary: "#435469", Accent: stageCSSColor(tint)}
		} else {
			p = ai.StagePalette{Background: stageCSSColor(tint.Mix(mygostyle.Hex("#080c16"), .86)), Primary: "#f0f1ef", Secondary: "#c6ceda", Accent: stageCSSColor(tint.Mix(mygostyle.Hex("#ffdf98"), .55))}
		}
	}
	bg := mygostyle.Hex(p.Background)
	ink := stageInk{bg: bg, primary: readableOn(bg, mygostyle.Hex(p.Primary)), secondary: readableOn(bg, mygostyle.Hex(p.Secondary)), accent: readableOn(bg, mygostyle.Hex(p.Accent))}
	return ink, p
}

func (a *app) webStageTheme(key stageWebKey, entry songStagePalette) map[string]any {
	ink, p := stageThemeInk(key, entry)
	a.stagePalette.ink = ink
	intensity := "normal"
	switch key.intensity {
	case "gentle":
		intensity = "calm"
	case "lively":
		intensity = "chaotic"
	}
	t := map[string]any{"name": "Oh MyGo", "fontStyle": "serif", "animationIntensity": intensity, "backgroundColor": p.Background, "primaryColor": stageCSSColor(ink.primary), "secondaryColor": stageCSSColor(ink.secondary), "accentColor": stageCSSColor(ink.accent)}
	if entry.Theme.Valid() {
		words := make([]ai.StageWordColor, 0, len(entry.Theme.WordColors))
		for _, w := range entry.Theme.WordColors {
			w.Color = stageCSSColor(readableOn(ink.bg, mygostyle.Hex(w.Color)))
			words = append(words, w)
		}
		t["wordColors"], t["lyricsIcons"] = words, entry.Theme.Icons
	}
	return t
}
