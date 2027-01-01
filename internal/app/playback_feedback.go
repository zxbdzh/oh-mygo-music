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
	if d := a.autoSwitch; d != nil && d.failure == fb && a.playbackSwitchCurrent(d) {
		return T("Recovering playback…"), false
	}
	if fb.Failure != "" {
		if fb.PausedAfter > 0 {
			return Tf("Paused after %d failed tracks", fb.PausedAfter), true
		}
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

// retryPlayback 做一个失败的播放最先需要的事：登录、配置音源，或原地重试这一次。
// 传入的反馈带着它那次的尝试号，过期的重试不会落到另一首歌上。
func (a *app) retryPlayback(fb player.PlaybackFeedback) {
	lib := a.libOf(fb.Source)
	switch fb.Failure {
	case "sign-in":
		if lib != nil && lib.can("signIn") {
			a.promptSignIn(lib)
		} else {
			a.openPlugins()
		}
	case "setup", "source-unavailable":
		a.openPlugins()
	default:
		if lib != nil {
			a.pl.RetryCurrent(fb.Attempt)
		}
	}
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

// 菜单勾选、候选排序和详情使用同一档位，只按平台给出的质量字段归类。
func playbackQualityLevel(quality string) string {
	level := strings.ToLower(strings.TrimSpace(quality))
	if level == "flac" || level == "wav" {
		return "lossless"
	}
	return level
}

func (a *app) qualityDisplayName(quality string) string {
	switch playbackQualityLevel(quality) {
	case "":
		return T("Quality unknown")
	case "lossless":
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
	if st.IsPreview() {
		return T("Preview only")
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
	if a.pl != nil && !fb.FailedAhead() {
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
		orNone(sanitizeToken(a.requestedQuality())),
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
		btn = pressGlass(ui.ButtonBase(), 999).Key("playback-details").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Gap(5), s.Radius(999), s.Align(s.Center), s.TextColor(fg), s.Background(bg)).Label(T("Playback details")).Tooltip(T("Playback details"))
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
		btn = pressGlass(ui.ButtonBase(), 4).Key("playback-details").Style(s.Height(16), s.Padding(0, 6, 0, 6), s.Gap(4), s.Radius(4), s.Align(s.Center), s.TextColor(fg), s.Background(bg)).Label(T("Playback details")).Tooltip(T("Playback details"))
		btn.Children(func() {
			if label != "" {
				ui.Text(label).Style(s.FontSize(10), s.FontWeight(700), s.SingleLine(true))
			}
		})
	}
	open := ui.NewSignal(a.playbackDetailsOpen && a.playbackDetailsAnchor == kind)
	a.holdStageControls(open)
	btn.OnClick(func() {
		if a.playbackDetailsOpen && a.playbackDetailsAnchor == kind {
			a.playbackDetailsOpen = false
		} else if tr != nil {
			a.playbackDetailsOpen = true
			a.playbackDetailsAnchor = kind
			a.playbackDetailsTrackID = tr.ID
			a.playbackDetailsSource = tr.Source
			a.playbackDetailsFailure = fb.Failure
		}
		open.Set(a.playbackDetailsOpen && a.playbackDetailsAnchor == kind)
	})
	a.popover(btn, open, func(panel ui.Element) {
		panel.Key("playback-details-popover")
		a.playbackDetailsPopover(panel, tr, fb, dark, open)
	}, popoverPlace(ui.SideTop, popoverAlign(centerAnchor)))

	ui.Watch(open.Get, func(shown, wasOpen bool) {
		if wasOpen && !shown {
			a.playbackDetailsOpen = false
		}
	})
}

func (a *app) playbackDetailsPopover(panel ui.Element, tr *music.Track, fb player.PlaybackFeedback, dark bool, open *ui.Signal[bool]) {
	if dark {
		a.npDarkGlass(panel)
	}
	c := ui.Current()
	th := a.sleepTheme(dark)
	pop, ink, muted, hover := th.pop, th.ink, th.muted, th.hover
	panelWidth := func() float32 { return min(336, max(220, c.Size().Get().Width-32)) }
	panel.Style(s.Margin(0, 0, 10, 0), s.Width(panelWidth), s.Padding(14), s.Gap(10), s.Radius(14), s.Background(pop.fill), s.BorderWidth(0.5), s.BorderColor(pop.edge), s.Shadow(s.BoxShadow{Y: 8, Blur: 28, Spread: -4, Color: s.RGBA(0, 0, 0, 0.24)}), s.TextColor(ink)).Label(T("Playback details"))

	title := T("Playback details")
	if fb.Failure != "" {
		title, _ = a.playbackStatusText(fb)
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(700), s.TextColor(ink), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if tr != nil && !fb.FailedAhead() {
			ui.Text(tr.Name).Style(s.FontSize(11.5), s.TextColor(muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		}
	})

	if fb.Failure != "" {
		ui.Text(a.playbackFailureDetail(fb)).Style(s.FontSize(12), s.TextColor(muted), s.LineHeight(1.4))
	}

	st := (*music.Stream)(nil)
	if a.pl != nil && !fb.FailedAhead() {
		st = a.pl.Stream()
	}
	// 外部播放器不交出音频流，音质与缓存都无法确认，不能替它猜。
	remote := false
	if st == nil && fb.Source != "" {
		if lib := a.libOf(fb.Source); lib != nil && lib.src.Info().Playback == music.PlaybackRemote {
			remote = true
		}
	}
	ui.Column().Style(s.Padding(8, 10), s.Gap(4), s.Radius(8), s.Background(hover)).Children(func() {
		if name := a.playbackPluginName(tr, fb); name != "" {
			ui.Text(Tf("Source: %s", name)).Style(s.FontSize(11.5), s.TextColor(ink))
		}
		if kind := a.playbackSourceKind(st); kind != "" {
			ui.Text(Tf("Source type: %s", kind)).Style(s.FontSize(11.5), s.TextColor(muted))
		} else if remote {
			ui.Text(T("Played by the external player")).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		if st != nil {
			if st.Platform != "" {
				ui.Text(Tf("Platform: %s", st.Platform)).Style(s.FontSize(11.5), s.TextColor(muted))
			} else {
				ui.Text(T("Platform: not reported")).Style(s.FontSize(11.5), s.TextColor(muted))
			}
		}
		if stageText, _ := a.playbackStatusText(fb); stageText != "" {
			ui.Text(Tf("Status: %s", stageText)).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		ui.Text(Tf("Requested quality: %s", a.qualityDisplayName(a.requestedQuality()))).Style(s.FontSize(11.5), s.TextColor(muted))
		if st != nil {
			quality := ui.Text(Tf("Actual quality: %s", a.streamQualityText(st))).Style(s.FontSize(11.5), s.TextColor(ink))
			a.qualityHint(quality, tr, st, 0)
		} else if remote {
			ui.Text(Tf("Actual quality: %s", a.qualityDisplayName(""))).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		if fb.Tried > 0 {
			ui.Text(Tf("Source attempts: %d", fb.Tried)).Style(s.FontSize(11.5), s.TextColor(muted))
		}
		if a.pl != nil && !fb.FailedAhead() {
			if steps := a.pl.PlaybackTrace(); len(steps) > 0 {
				ui.Text(T("This play")).Style(s.FontSize(11), s.FontWeight(700), s.TextColor(muted), s.Margin(4, 0, 0, 0))
				for i, step := range steps {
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
		if fb.Failure != "" && !loading && attempt > 0 {
			switch fb.Failure {
			case "sign-in":
				if lib != nil && lib.can("signIn") {
					primaryButton(T("Sign In")).Key("sign-in").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						open.Set(false)
						a.retryPlayback(fb)
					})
				} else {
					primaryButton(T("Open Plugins")).Key("open-settings").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						open.Set(false)
						a.retryPlayback(fb)
					})
				}
			case "setup", "source-unavailable":
				primaryButton(T("Open Plugins")).Key("open-settings").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
					open.Set(false)
					a.retryPlayback(fb)
				})
			default:
				if lib != nil {
					primaryButton(T("Retry playback")).Key("retry").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
						open.Set(false)
						a.retryPlayback(fb)
					})
				}
			}
			// 授权/登录后也允许直接原地重试，同时隔离过期尝试号。
			if lib != nil && (fb.Failure == "sign-in" || fb.Failure == "setup") {
				actionButton(T("Retry playback")).Key("retry-secondary").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
					open.Set(false)
					a.pl.RetryCurrent(attempt)
				})
			}
		}
		actionButton(T("Copy playback diagnostics")).Key("copy-diagnostics").Style(s.FontSize(12), s.Padding(6, 10)).OnClick(func() {
			copyText(a.playbackDiagnostics(fb, tr))
			open.Set(false)
			a.say(T("Copied playback diagnostics"))
		})
	})
	_ = time.Second
}
