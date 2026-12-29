package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

type outputList struct {
	current string
	others  []string
}

var readOutputs = systemOutputs

func (a *app) outputHint(button ui.Element, label string) {
	hoverTip(a, button, label, func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Width(hintWidth(274)), s.Gap(6))
		ui.Text(label).Style(s.FontWeight(600), s.FontSize(14))
		if a.pl.Remote() {
			hintLine(T("Played by the external player"))
			return
		}
		result := ui.NewSignal[*outputList](nil)
		ui.Dynamic(func() {
			out := result.Get()
			if out == nil || out.current == "" {
				hintLine(T("System audio output"))
			} else {
				hintLine(Tf("System output: %s", out.current))
			}
			if out != nil && len(out.others) > 0 {
				ui.Text(T("Other system outputs")).Style(s.FontSize(12), s.FontWeight(600))
				for _, name := range out.others[:min(4, len(out.others))] {
					hintLine(name)
				}
				if len(out.others) > 4 {
					hintLine(fmt.Sprintf("+%d", len(out.others)-4))
				}
			}
		})
		read := readOutputs
		a.loadHintOnce(func() func() {
			out := read()
			return func() { result.Set(&out) }
		})
	})
}

// 只在停稳后做一次系统查询。IO 不占用 UI 线程，结果只能回填仍在的那一张卡。
func (a *app) loadHintOnce(read func() func()) {
	active := true
	ui.OnCleanup(func() { active = false })
	ui.OnCleanup(ui.Current().After(120*time.Millisecond, func() {
		go func() {
			apply := read()
			a.post(func() {
				if active {
					apply()
				}
			})
		}()
	}))
}

func (a *app) cacheHint(lib *library, tr *music.Track) {
	cache := a.pl.Cache
	if cache == nil || lib == nil || lib.id == local.ID || tr.Unavailable || tr.ID == "" || tr.Source != "" && tr.Source != lib.id || lib.src.Info().Playback != music.PlaybackStream {
		return
	}
	track, epoch, quality := *tr, lib.pageEpoch, a.settings.Quality
	track.Source = lib.id
	result := ui.NewSignal("")
	ui.Show(func() bool { return result.Get() != "" }, func() { hintLine(result.Get()) })
	a.loadHintOnce(func() func() {
		size := cache.CachedBytes(track, quality)
		return func() {
			if !a.libraryCurrent(lib, epoch) || cache != a.pl.Cache || quality != a.settings.Quality {
				return
			}
			if size > 0 {
				result.Set(Tf("Cached for offline playback: %s", fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))))
			} else {
				result.Set(T("No complete cache at this quality"))
			}
		}
	})
}

func (a *app) selectionHint(anchor ui.Element, tracks, selected []music.Track) {
	if len(selected) == 0 {
		return
	}
	label := Tf("%d selected", len(selected))
	a.discoveryHint(anchor, label, "", func() {
		ui.Text(label).Style(s.FontWeight(600), s.FontSize(14))
		rows, unavailable := 0, 0
		for i := range tracks {
			if a.isTrackSelected(&tracks[i]) {
				rows++
			}
		}
		for i := range selected {
			if selected[i].Unavailable {
				unavailable++
			}
		}
		duration := detailDuration(len(selected), selected)
		if duration == "" {
			duration = T("Not reported")
		}
		hintLine(Tf("Duration after deduplication: %s", duration))
		hintLine(Tf("Duplicates: %d · Unavailable: %d", max(0, rows-len(selected)), unavailable))
	})
}

// MyGo 会在指针处重画整个来源行。减弱副本，并把真正的落点放在拖影以外。
func (a *app) trackDrag(row ui.Element, tr *music.Track) {
	dragging := ensureSignal(&a.intent.dragging)
	row.Drag(tr).OnDragging(func(on bool) {
		if on {
			dragging.Set(tr)
		} else {
			dragging.Set(nil)
		}
	}).Style(s.When(func() bool { return dragging.Get() == tr }, s.Opacity(.18)))
}

func (a *app) dropBadge(target ui.Element, label string, queue bool) {
	ui.AttachTo(target, ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 46}, func(panel ui.Element) {
		panel.IgnoreInput(true).Style(hintSurface(10), s.Padding(8, 11), s.MaxWidth(288), s.Gap(9), s.Direction(s.Horizontal), s.Align(s.Center))
		tr := ensureSignal(&a.intent.dragging).Peek()
		if tr != nil {
			a.cover(tr.Album.ImageURL, 80, 32, 5)
		}
		ui.Column().Style(s.MinWidth(0), s.Shrink(1), s.Gap(2)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
			if tr != nil {
				hintLine(tr.Name)
				if queue {
					hintLine(a.queuedMatches(a.id, []music.Track{*tr}))
				}
			}
		})
	})
}

// before == 0 是底栏队尾入口。清单中使用持久条目 ID，重复曲目也能独立定位。
func (a *app) queueDrop(target ui.Element, own *music.Track, before uint64) {
	over := ui.NewSignal(false)
	accept := func(tr *music.Track) bool {
		return tr != nil && tr != own && tr.ID != "" && !tr.Unavailable && !a.inAudiobook() && a.pl.Current() != nil && (tr.Source == "" || a.libOf(tr.Source) != nil)
	}
	target.OnDragOver(func(tr *music.Track, in bool) { over.Set(in && accept(tr)) })
	target.OnDrop(func(tr *music.Track, _ ui.Point) {
		if !accept(tr) {
			return
		}
		if before == 0 {
			a.queueSong(tr, false)
			return
		}
		copy := *tr
		if copy.Source == "" {
			copy.Source = a.id
		}
		if a.pl.EnqueueBefore(copy, before) {
			a.queueNotice(T("Added to the queue"))
		}
	})
	target.Children(func() {
		ui.Show(over.Get, func() {
			ui.Dynamic(func() {
				a.ps.queueRev.Get()
				order, at := a.pl.PlayOrder()
				if before == 0 {
					a.dropBadge(target, Tf("Drop at end · %d", len(order)+1), true)
					return
				}
				for i := at + 1; i < len(order); i++ {
					if a.pl.QueueEntryID(order[i]) != before {
						continue
					}
					ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(4), s.Right(4), s.Height(2), s.Radius(1), s.Background(a.pal.accent))
					a.dropBadge(target, Tf("Insert before · %d", i+1), true)
					return
				}
			})
		})
	})
}
