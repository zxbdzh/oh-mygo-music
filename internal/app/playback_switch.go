package app

import (
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

type playbackSwitchDialog struct {
	failure     player.PlaybackFeedback
	search      crossSearch
	current     *music.Track
	position    time.Duration
	probes      map[[2]string]streamProbe
	deadline    *time.Timer
	onExhausted func()
}

func (a *app) playbackSwitchButton(tr *music.Track, fb player.PlaybackFeedback, fg, bg s.Color) {
	if tr == nil || tr.Source == local.ID || tr != a.pl.Current() || !a.pl.CanSwitchSource(fb) || strings.TrimSpace(tr.Name) == "" {
		return
	}
	btn := pressGlass(ui.ButtonBase(), 6).Key("switch-source").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.TextColor(fg)).Label(T("Switch source"))
	// 正常播放时和音质、平台同排，换用双箭头给来源留出位置。
	if fb.Failure == "" && !tr.Unavailable {
		btn.Style(s.PaddingX(4)).Tooltip(T("Switch source")).Children(func() {
			ui.Icon(iconReplaceQueue).Style(s.Width(16), s.Height(16))
		})
	} else {
		btn.Children(func() { ui.Text(T("Switch source")).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true)) })
	}
	btn.OnClick(func() {
		a.playbackDetailsOpen = false
		if tr == a.pl.Current() && a.pl.CanSwitchSource(fb) {
			a.startSwitch(fb, nil)
		}
	})
}

func (a *app) playbackSwitchCurrent(d *playbackSwitchDialog) bool {
	// 故障后手动定位会取消预读，也须结束等待中的自动恢复提示。
	if a.autoSwitch == d && d.position != a.pl.Position() {
		return false
	}
	return (d.current == nil || d.current == a.pl.Current()) && a.pl.CanSwitchSource(d.failure)
}

func (a *app) switchPreferenceMenu(p palette) {
	type option struct{ value, label string }
	options := []option{{"", T("Original platform")}, {"quality", T("Quality first")}, {"stable", T("Stability first")}}
	for _, lib := range a.libs {
		if switchLibrary(lib) && lib.can("search") {
			options = append(options, option{"source:" + lib.id, Tf("Prefer %s", lib.name())})
		}
	}
	label := options[0].label
	for _, o := range options {
		if o.value == a.settings.SourcePreference {
			label = o.label
		}
	}
	actionButton(label+" ▾").Label(T("Source preference")).Key("preference").Style(s.FontSize(12), s.MaxWidth(210), s.TextColor(p.text), s.Background(p.hover)).Menu(func(m *ui.Menu) {
		for _, o := range options {
			m.Item(o.label).Checked(o.value == a.settings.SourcePreference).OnClick(func() {
				a.settings.SourcePreference = o.value
				a.changed()
				bump(a.candidatesRev)
			})
		}
	})
}

func (a *app) playbackSwitchView() {
	ui.DynamicOn(a.candidatesRev.Get, func(int) {
		c := ui.Current()
		d := a.playbackSwitch
		if d == nil {
			return
		}
		open := ui.NewSignal(a.playbackSwitchCurrent(d))
		// 切歌或重试后使旧候选失效，迟到的结果仍按原播放代次校验。
		ui.Watch(a.ps.rev.Get, func(_, _ int) {
			if !a.playbackSwitchCurrent(d) {
				open.Set(false)
			}
		})
		ui.Watch(open.Get, func(show, _ bool) {
			if !show && a.playbackSwitch == d {
				if d.deadline != nil {
					d.deadline.Stop()
				}
				a.playbackSwitch = nil
				bump(a.candidatesRev)
			}
		})
		p := a.pal
		if a.npDarkSurface() {
			// 压在深色播放页上，卡片也要是深色的，否则浅色主题下它是周围唯一一块白。
			p = darkPalette
		}
		a.dialogWith(open, p, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
			panel.Style(s.Width(func() float32 { return min(480, c.Size().Get().Width-24) }), s.Height(func() float32 { return min(380, c.Size().Get().Height-24) }), s.Padding(16), s.Gap(10), s.Radius(12), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline)).Label(T("Switch source"))
			panel.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(T("Switch source")).Style(s.FontSize(15), s.FontWeight(700), s.Grow(1))
					a.switchPreferenceMenu(p)
				})
				ui.Text(T("Same recording resumes here. Other versions start over.")).Style(s.FontSize(12), s.TextColor(p.muted))
				ui.ScrollView().Key("switch-candidates").Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
					found, searching := false, !d.search.settled()
					if searching {
						ui.Text(T("Searching…")).Style(s.FontSize(12), s.TextColor(p.muted))
					}
					for _, choice := range a.switchCandidates(d) {
						g, track := choice.group, choice.track
						status := T("Unverified · starts over")
						choose := a.pl.SwitchSource
						if choice.same {
							choose = a.pl.ResumeSource
							status = T("Unverified · resume")
							if choice.verified {
								status = T("URL obtained") + " · " + a.qualityDisplayName(choice.probe.quality) + " · " + T("Resume")
							}
						}
						found = true
						meta := []string{g.lib.name()}
						for _, value := range []string{track.ArtistNames(), track.Album.Name} {
							if value != "" {
								meta = append(meta, value)
							}
						}
						if track.Duration > 0 {
							meta = append(meta, clock(track.Length()))
						}
						label := strings.Join(meta, " · ")
						row := ui.ButtonBase().Key("candidate:"+g.lib.id+"/"+track.ID).Style(s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Start), s.Padding(6, 8), s.Radius(6), s.Gap(2)).Label(track.Name + " · " + label)
						row.Style(s.Hover(s.Background(p.hover)))
						row.Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(track.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
								ui.Text(status).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
							})
							ui.Text(label).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
						})
						row.OnClick(func() {
							var progress *barHint
							if open.Peek() && a.playbackSwitch == d && a.libraryCurrent(g.lib, g.epoch) && choose(d.failure, track, func(err error) {
								// 撤下本次进度提示，保留等待期间用户触发的其他提示。
								if progress != nil && a.barHint == progress {
									a.hideBarHint()
								}
								if errors.Is(err, player.ErrSourceSwitchRemoteNotStopped) {
									a.say(T("Couldn't confirm the original source stopped. Pause it and try switching again."))
								} else {
									a.say(T("Couldn't play the selected source."))
								}
							}) {
								if a.winCtx != nil && !a.barHidden() {
									a.showBarHint(T("Switching source…"), "", nil)
									progress = a.barHint
								}
								open.Set(false)
							}
						})
					}
					if !found && !searching {
						ui.Text(T("No playable alternatives found.")).Style(s.FontSize(13), s.TextColor(p.muted))
					}
				})
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					actionButton(T("Close")).Key("close").OnClick(func() {
						open.Set(false)
					})
				})
			})
		})
	})
}
