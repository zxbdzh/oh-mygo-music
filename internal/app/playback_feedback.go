package app

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// playbackStatusText 只根据脱敏阶段和失败分类生成安全提示，绝不直接输出原始插件错误。
func (a *app) playbackStatusText(fb player.PlaybackFeedback) (text string, isErr bool) {
	if fb.Failure != "" {
		return a.playbackFailureTitle(fb.Failure), true
	}
	switch fb.Stage {
	case "resolving":
		if fb.Tried > 0 {
			return Tf("Finding source (%d tried)…", fb.Tried), false
		}
		return T("Finding source…"), false
	case "recovering":
		if fb.Tried > 0 {
			return Tf("Recovering playback (%d tried)…", fb.Tried), false
		}
		return T("Recovering playback…"), false
	case "remote":
		return T("Connecting to player…"), false
	case "buffering":
		return T("Buffering…"), false
	}
	if a.pl != nil && a.pl.Loading() {
		return T("Buffering…"), false
	}
	return "", false
}

func (a *app) playbackFailureTitle(category string) string {
	switch category {
	case "sign-in":
		return T("Sign in required")
	case "setup":
		return T("Setup required")
	case "source-unavailable":
		return T("Source unavailable")
	case "unavailable":
		return T("Song unavailable")
	case "timeout":
		return T("Playback timed out")
	case "remote-elsewhere":
		return T("Playing elsewhere")
	default:
		return T("Couldn't play this song")
	}
}

func (a *app) playbackFailureDetail(fb player.PlaybackFeedback) string {
	name := a.sourceDisplayName(fb.Source)
	switch fb.Failure {
	case "sign-in":
		if name != "" {
			return Tf("Sign in to %s to play this song.", name)
		}
		return T("Sign in to this source to play this song.")
	case "setup":
		if name != "" {
			return Tf("%s needs setup or permission before playing.", name)
		}
		return T("This source needs setup or permission before playing.")
	case "source-unavailable":
		return T("This song's source is disabled or missing. Enable it in Source Settings.")
	case "unavailable":
		return T("This song is unavailable on the current source.")
	case "timeout":
		return T("Playback timed out before audio was ready.")
	case "remote-elsewhere":
		return T("This source is playing something else on another device.")
	default:
		return T("Playback failed before audio could finish.")
	}
}

func (a *app) sourceDisplayName(id string) string {
	if id == "" {
		return ""
	}
	for _, lib := range a.allLibs {
		if lib.id == id {
			return lib.name()
		}
	}
	return sanitizeToken(id)
}

func (a *app) actualPlaybackSourceName(tr *music.Track, st *music.Stream, fb player.PlaybackFeedback) string {
	if st != nil && st.Platform != "" {
		return st.Platform
	}
	if fb.Source != "" {
		return a.sourceDisplayName(fb.Source)
	}
	if tr != nil && tr.Source != "" {
		return a.sourceDisplayName(tr.Source)
	}
	return ""
}

// playbackPluginName 是正在为这次播放取流的插件，和实际发行的平台分开说。
func (a *app) playbackPluginName(tr *music.Track, fb player.PlaybackFeedback) string {
	id := fb.Source
	if id == "" && tr != nil {
		id = tr.Source
	}
	if id == "" {
		return ""
	}
	return a.sourceDisplayName(id)
}

// playbackSourceKind 说明这次音频从哪来。只有能确认时才给答案：缓存命中看
// 取流步骤，本地文件看流地址，其余是插件取流。
func (a *app) playbackSourceKind(st *music.Stream) string {
	if st == nil {
		return ""
	}
	if a.pl != nil {
		for _, step := range a.pl.PlaybackTrace() {
			if step.Kind == player.TraceCache && step.Result == "ok" {
				return T("Played from cache")
			}
		}
	}
	if _, isFile := music.PathOf(st.URL); isFile {
		return T("Local file")
	}
	return T("Fetched from the plugin")
}

func traceStepName(step player.TraceStep) string {
	switch step.Kind {
	case player.TracePrefetch:
		return T("Prefetch")
	case player.TraceCache:
		return T("Cache")
	case player.TraceSource:
		return T("Source")
	case player.TraceDecode:
		return T("Decode")
	default:
		return sanitizeToken(step.Kind)
	}
}

func traceResultText(step player.TraceStep) string {
	switch step.Result {
	case "ok":
		return T("ok")
	case "miss":
		return T("not found")
	case "":
		return T("in progress")
	}
	switch step.Reason {
	case "sign-in":
		return T("needs sign-in")
	case "setup":
		return T("needs setup")
	case "source-unavailable":
		return T("source unavailable")
	case "unavailable":
		return T("unavailable")
	case "timeout":
		return T("timed out")
	default:
		return T("failed")
	}
}

func (a *app) qualityDisplayName(quality string) string {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "":
		return T("Quality unknown")
	case "lossless", "flac", "wav":
		return T("Lossless")
	case "high":
		return T("High")
	case "standard":
		return T("Standard")
	default:
		return sanitizeToken(quality)
	}
}

func (a *app) streamQualityText(st *music.Stream) string {
	if st == nil {
		return ""
	}
	if st.Quality != "" {
		return a.qualityDisplayName(st.Quality)
	}
	// 未知音质必须保持明确未知，不能拿编码格式或请求音质代替。
	return T("Quality unknown")
}

// playbackOutcomeText 汇总成功交接后的实际来源和可确认音质，供播放页显示。
func (a *app) playbackOutcomeText(tr *music.Track, st *music.Stream, fb player.PlaybackFeedback) string {
	if st == nil {
		return ""
	}
	source := a.actualPlaybackSourceName(tr, st, fb)
	quality := a.streamQualityText(st)
	if source != "" && quality != "" {
		return source + " · " + quality
	}
	if quality != "" {
		return quality
	}
	return source
}

// playbackDiagnostics 严格按白名单字段输出脱敏诊断，禁止放入原始错误、URL、请求头或令牌。
func (a *app) playbackDiagnostics(fb player.PlaybackFeedback, tr *music.Track) string {
	sourceID := fb.Source
	if sourceID == "" && tr != nil {
		sourceID = tr.Source
	}
	stage := fb.Stage
	if stage == "" {
		switch {
		case fb.Failure != "":
			stage = "stopped"
		case a.pl != nil && a.pl.Playing():
			stage = "playing"
		default:
			stage = "idle"
		}
	}
	category := fb.Failure
	if category == "" {
		category = "none"
	}
	st := (*music.Stream)(nil)
	if a.pl != nil {
		st = a.pl.Stream()
	}
	actualQuality := "none"
	platform := "none"
	if st != nil {
		if st.Quality != "" {
			actualQuality = sanitizeToken(st.Quality)
		} else {
			actualQuality = "unknown"
		}
		if st.Platform != "" {
			platform = sanitizeToken(st.Platform)
		}
	}
	enabled := false
	mode := "unknown"
	accountState := "unsupported"
	processPerm := "none"
	lib := a.libOf(sourceID)
	if lib != nil {
		enabled = true
	} else {
		for _, candidate := range a.allLibs {
			if candidate.id == sourceID {
				lib = candidate
				break
			}
		}
	}
	if lib != nil {
		if lib.src.Info().Playback == music.PlaybackRemote {
			mode = "remote"
		} else if lib.can("stream") {
			mode = "stream"
		} else {
			mode = "browse"
		}
		if lib.can("account") {
			switch {
			case lib.accountUnknown():
				accountState = "unknown"
			case lib.account != nil:
				accountState = "signed-in"
			default:
				accountState = "signed-out"
			}
		}
		if g, ok := lib.src.(guarded); ok && len(g.Permissions().Process) > 0 {
			if g.Granted() {
				processPerm = "granted"
			} else {
				processPerm = "not-granted"
			}
		}
	}
	return fmt.Sprintf(
		"source=%s platform=%s mode=%s enabled=%t account=%s permission=%s stage=%s category=%s tried=%d requested_quality=%s actual_quality=%s",
		orNone(sanitizeToken(sourceID)),
		platform,
		mode,
		enabled,
		accountState,
		processPerm,
		sanitizeToken(stage),
		sanitizeToken(category),
		fb.Tried,
		orNone(sanitizeToken(a.settings.Quality)),
		actualQuality,
	)
}

func sanitizeToken(value string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func orNone(value string) string {
	if value == "" {
		return "none"
	}
	return value
}

func (a *app) syncPlaybackDetailsState(tr *music.Track, fb player.PlaybackFeedback) {
	if !a.playbackDetailsOpen {
		return
	}
	if tr == nil || (fb.Failure == "" && fb.Stage == "" && (a.pl == nil || a.pl.Stream() == nil)) {
		a.playbackDetailsOpen = false
		return
	}
	// 切歌或来源失效换代后立即关闭旧详情，防止过期操作继续展示。
	if tr.ID != a.playbackDetailsTrackID || tr.Source != a.playbackDetailsSource || (a.playbackDetailsFailure != "" && fb.Failure != a.playbackDetailsFailure) {
		a.playbackDetailsOpen = false
	}
}

func (a *app) playbackDetailsTrigger(kind string, tr *music.Track, fb player.PlaybackFeedback, fg, bg s.Color, label string, compact, dark, centerAnchor bool) {
	a.syncPlaybackDetailsState(tr, fb)
	var btn ui.Element
	if compact {
		btn = ui.ButtonBase().Key("playback-details").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Gap(5), s.Radius(999), s.Align(s.Center), s.TextColor(fg), s.Background(bg)).Label(T("Playback details")).Tooltip(T("Playback details"))
		btn.Children(func() {
			if fb.Failure != "" {
				ui.Icon(iconX).Style(s.Width(12), s.Height(12))
			} else {
				ui.Icon(iconQueue).Style(s.Width(12), s.Height(12))
			}
			if label != "" {
				ui.Text(label).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
		})
	} else {
		btn = ui.ButtonBase().Key("playback-details").Style(s.Height(16), s.Padding(0, 6, 0, 6), s.Gap(4), s.Radius(4), s.Align(s.Center), s.TextColor(fg), s.Background(bg)).Label(T("Playback details")).Tooltip(T("Playback details"))
		btn.Children(func() {
			if label != "" {
				ui.Text(label).Style(s.FontSize(10), s.FontWeight(700), s.SingleLine(true))
			}
		})
	}
	if btn.Clicked() {
		if a.playbackDetailsOpen && a.playbackDetailsAnchor == kind {
			a.playbackDetailsOpen = false
		} else if tr != nil {
			a.playbackDetailsOpen = true
			a.playbackDetailsAnchor = kind
			a.playbackDetailsTrackID = tr.ID
			a.playbackDetailsSource = tr.Source
			a.playbackDetailsFailure = fb.Failure
		}
	}
	open := a.playbackDetailsOpen && a.playbackDetailsAnchor == kind
	wasOpen := open
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.PopoverBase(btn, &open, func(panel ui.Element) {
		a.playbackDetailsPopover(panel, btn, tr, fb, dark, centerAnchor)
	}).Key("playback-details-popover")

	if wasOpen && !open {
		a.playbackDetailsOpen = false
	}
}

func (a *app) playbackDetailsPopover(panel, anchor ui.Element, tr *music.Track, fb player.PlaybackFeedback, dark, centerAnchor bool) {
	c := ui.Current()
	th := a.sleepTheme(dark)
	pop, ink, muted, hover := th.pop, th.ink, th.muted, th.hover
	if centerAnchor {
		panel.AttachTo(anchor, s.AnchorTop, s.AnchorBottom)
	} else {
		panel.AttachTo(anchor, s.AnchorTopStart, s.AnchorBottomStart)
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	panelWidth := min(336, max(220, w-32))
	panel.Style(s.Margin(0, 0, 10, 0)).Width(panelWidth).Padding(14).Gap(10).Radius(14).
		Background(pop.fill).Border(0.5, pop.edge).
		Shadow(0, 8, 28, -4, s.RGBA(0, 0, 0, 0.24)).
		TextColor(ink).Label(T("Playback details"))

	title := T("Playback details")
	if fb.Failure != "" {
		title = a.playbackFailureTitle(fb.Failure)
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(700), s.TextColor(ink), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if tr != nil {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr.Name).Style(s.FontSize(11.5), s.TextColor(muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		}
	})

	if fb.Failure != "" {
		// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.playbackFailureDetail(fb)).Style(s.FontSize(12), s.TextColor(muted), s.LineHeight(1.4))
	}

	st := (*music.Stream)(nil)
	if a.pl != nil {
		st = a.pl.Stream()
	}
	// 外部播放器不交出音频流，音质与缓存都无法确认，不能替它猜。
	remote := false
	if st == nil && fb.Source != "" {
		if lib := a.libOf(fb.Source); lib != nil && lib.src.Info().Playback == music.PlaybackRemote {
			remote = true
		}
	}
	// TODO(mygo 1.0): .Background(hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(8, 10), s.Gap(4), s.Radius(8), s.Background(hover)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if name := a.playbackPluginName(tr, fb); name != "" {
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Source: %s", name)).Style(s.FontSize(11.5), s.TextColor(ink))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if kind := a.playbackSourceKind(st); kind != "" {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Source type: %s", kind)).Style(s.FontSize(11.5), s.TextColor(muted))
		} else if remote {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Played by the external player")).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st != nil {
			if st.Platform != "" {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(Tf("Platform: %s", st.Platform)).Style(s.FontSize(11.5), s.TextColor(muted))
			} else {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Platform: not reported")).Style(s.FontSize(11.5), s.TextColor(muted))
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if stageText, _ := a.playbackStatusText(fb); stageText != "" {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Status: %s", stageText)).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("Requested quality: %s", a.qualityDisplayName(a.settings.Quality))).Style(s.FontSize(11.5), s.TextColor(muted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st != nil {
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Actual quality: %s", a.streamQualityText(st))).Style(s.FontSize(11.5), s.TextColor(ink))
		} else if remote {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Actual quality: %s", a.qualityDisplayName(""))).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		if fb.Tried > 0 {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Source attempts: %d", fb.Tried)).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.pl != nil {
			if steps := a.pl.PlaybackTrace(); len(steps) > 0 {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("This play")).Style(s.FontSize(11), s.FontWeight(700), s.TextColor(muted), s.Margin(4, 0, 0, 0))
				for i, step := range steps {
					// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(Tf("%d. %s · %s", i+1, traceStepName(step), traceResultText(step))).
						Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
				}
			}
		}
	})

	loading := a.pl != nil && a.pl.Loading()
	attempt := fb.Attempt
	lib := a.libOf(fb.Source)
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if fb.Failure != "" && !loading && attempt > 0 {
			switch fb.Failure {
			case "sign-in":
				if lib != nil && lib.can("signIn") {
					ui.PrimaryButton(T("Sign In")).Key("sign-in").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						a.playbackDetailsOpen = false
						a.promptSignIn(lib)
					})
				} else {
					ui.PrimaryButton(T("Open Plugins")).Key("open-settings").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						a.playbackDetailsOpen = false
						a.openPlugins()
					})
				}
			case "setup", "source-unavailable":
				ui.PrimaryButton(T("Open Plugins")).Key("open-settings").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
					a.playbackDetailsOpen = false
					a.openPlugins()
				})
			default:
				if lib != nil {
					ui.PrimaryButton(T("Retry playback")).Key("retry").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						a.playbackDetailsOpen = false
						a.pl.RetryCurrent(attempt)
					})
				}
			}
			// 授权/登录后也允许直接原地重试，同时隔离过期尝试号。
			if lib != nil && (fb.Failure == "sign-in" || fb.Failure == "setup") {
				ui.Button(T("Retry playback")).Key("retry-secondary").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
					a.playbackDetailsOpen = false
					a.pl.RetryCurrent(attempt)
				})
			}
		}
		ui.Button(T("Copy playback diagnostics")).Key("copy-diagnostics").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
			copyText(a.playbackDiagnostics(fb, tr))
			a.playbackDetailsOpen = false
			a.toast = T("Copied playback diagnostics")
		})
	})
	_ = time.Second
}
