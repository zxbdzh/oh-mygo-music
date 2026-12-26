package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

var iconEditCard = strokeIcon(`<path d="m15 5 4 4M4 20l4-1L21 6a2 2 0 0 0-4-4L4 15l-1 6Z"/>`)

// 快捷制卡只截取点击时的播放内容，不覆盖正在编辑的寄语、剪辑和选句。
func (a *app) startQuickShare(tr *music.Track, line *lyrics.Line, online bool) {
	if !sameTrack(tr, a.pl.Current()) || tr.PlaybackID != a.pl.Current().PlaybackID || a.quitting {
		return
	}
	lines, loaded := a.pl.Lyrics()
	d := &shareDraft{
		open: ui.NewSignal(false), track: *tr, current: true, position: a.lyricPosition(),
		lines: slices.Clone(lines), selected: make(map[int]bool), cardOnline: online,
		onlineMode: "full", onlineQuality: a.settings.Quality,
	}
	index := initialShareLine(lines, d.position, true)
	if line != nil {
		index = slices.IndexFunc(a.displayedLyrics(tr, lines), func(l lyrics.Line) bool {
			return l.At == line.At && l.Text == line.Text
		})
		if index < 0 {
			return
		}
	}
	if index >= 0 {
		d.selected[index] = true
	}
	d.timingReliable = len(lines) > 0 && lines[len(lines)-1].At > 0
	a.sharePresentation(d)
	a.quickShare = d
	// 刚切歌时播放器还没有歌词，仍按点击时的位置选句。
	if !loaded || a.pl.LyricsFailed() {
		a.loadShareLyrics(d)
	}
	a.loadShareCover(d)
	a.requestShareRenderFor(d)
}

func (a *app) quickShareButton(tr *music.Track, p palette, compact bool) {
	ui.Dynamic(func() {
		a.shareRev.Get()
		a.settingsRev.Get()
		a.tasksRev.Get()
		online := strings.TrimSpace(a.settings.ShareServerURL) != ""
		d := a.quickShare
		if d == nil || !sameTrack(&d.track, tr) || d.track.PlaybackID != tr.PlaybackID || d.cardOnline != online {
			d = nil
		}
		busy := d != nil && (d.loading || d.coverLoading || d.rendering || d.onlinePublishing || d.exporting)
		ready := online && d != nil && a.shareImageReady(d)
		label, icon := T("Copy lyric card"), iconCopyImage
		if online && !ready {
			label, icon = T("Create Listen Link"), iconLink
		}
		if busy {
			label = T("Preparing card…")
		}
		run := func() {
			if ready {
				a.copyShareImage(d)
			} else if d != nil && d.backgroundTask != nil && !d.backgroundTask.removed && d.backgroundTask.state == backgroundTaskFailed {
				a.retryBackgroundShare(d)
			} else {
				a.startQuickShare(tr, nil, online)
			}
		}
		hint := label
		if online && !ready && !busy {
			hint = T("Upload the full song to create a listening link")
		}
		if compact {
			barButton(iconButton(icon, 16, p.text, label)).Key("bar-share").Style(s.Width(26), s.NoShrink(true)).Disabled(busy).Tooltip(hint).OnClick(run)
			return
		}
		ink := a.readingInk()
		small := ui.Current().Size().Get().Width < 950 || ui.Current().Size().Get().Height < 660
		group := ui.Row().Key("quick-share").Style(s.Height(38), s.Radius(19), s.Align(s.Center), s.Background(ink.Alpha(0.09)), s.BorderWidth(1), s.BorderColor(ink.Alpha(0.12)))
		if a.glassOn(ui.Current()) {
			group.Material(forcedGlass{interactive: true, dark: p.dark})
		}
		group.Children(func() {
			button := func(title string) ui.Element {
				return pressGlass(ui.ButtonBase(), 18).Label(title).Style(s.Height(36), s.PaddingX(11), s.Radius(18), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(ink.Alpha(0.1))), s.TextColor(ink))
			}
			main := button(label).Key("make-card").Disabled(busy).OnClick(run)
			if small || online && !ready && !busy {
				main.Tooltip(hint)
			}
			if ready {
				main.Style(s.Background(p.accent), s.TextColor(p.onAccent), s.Hover(s.Background(pillHoverColor(p.accent))))
			}
			main.Children(func() {
				ui.Icon(icon).Style(s.Width(16), s.Height(16))
				if !small {
					ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
				}
			})
			if !ready {
				ui.Box().Style(s.Width(1), s.Height(16), s.Background(ink.Alpha(0.2)))
			}
			if ready {
				title := T("Copy Title and Link")
				button(title).Key("copy-link-text").Tooltip(title).Disabled(busy).OnClick(func() {
					a.copyOnlineShareTitleAndLink(d)
				}).Children(func() {
					ui.Icon(iconLink).Style(s.Width(15), s.Height(15))
				})
			}
			button(T("Edit lyric card")).Key("edit-card").Tooltip(T("Edit lyric card")).OnClick(func() {
				if d != nil && d.cardSnapshot != nil && d.backgroundTask != nil && !d.backgroundTask.removed && a.findShareDraft(*tr, nil) == nil {
					a.openBackgroundShare(d)
					return
				}
				a.openShare(*tr)
			}).Children(func() {
				ui.Icon(iconEditCard).Style(s.Width(15), s.Height(15))
				if !small && !ready {
					ui.Text(T("Edit")).Style(s.FontSize(13))
				}
			})
		})
	})
}
