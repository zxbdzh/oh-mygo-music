package app

import (
	"net/url"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
)

// 绑定可持久化，缩略图不保留签名、用户信息或本地文件地址。
func mvThumbnail(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
	return u.String()
}

func (a *app) mvHint(button ui.Element, label func() string) {
	hoverTip(a, button, label, func(panel ui.Element) {
		tr := a.pl.Current()
		if tr == nil {
			return
		}
		a.ensureMVStore()
		if a.mvStore == nil {
			return
		}
		b, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID)
		if !ok {
			return
		}
		a.previewPanel(panel)
		a.musicTint(panel, tr.Album.ImageURL)
		panel.Style(s.Width(hintWidth(232)), s.Gap(5))
		if image := mvThumbnail(b.Thumbnail); image != "" {
			ui.Box().Style(s.Height(hintVideoHeight(232)), s.Radius(7), s.Overflow(s.Clip)).Children(func() {
				a.coverFillWith(image, 400, 7, iconVideo)
			})
		}
		title := b.Title
		if title == "" {
			title = tr.Name
		}
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
		ui.Dynamic(func() {
			a.mvRev.Get()
			parts := []string{T(mv.SourceLabel(b.MVSource))}
			duration := time.Duration(b.DurationMs) * time.Millisecond
			if a.mv.key == bindingKeyOf(tr) {
				if h := a.mv.streamInfo().Resolution(); h > 0 {
					parts = append(parts, Tf("%dp", h))
				}
				if a.mv.player != nil && a.mv.player.Duration() > 0 {
					duration = a.mv.player.Duration()
				}
			}
			if len(parts) == 1 && a.settings.MVQuality > 0 {
				parts = append(parts, Tf("Limit %dp", a.settings.MVQuality))
			}
			if duration > 0 {
				parts = append(parts, clock(duration))
			}
			hintLine(strings.Join(parts, " · "))
		})
	})
}

func (a *app) stageHint(button ui.Element, label func() string) {
	hoverTip(a, button, label, func(panel ui.Element) {
		if a.pl.Current() == nil {
			return
		}
		a.previewPanel(panel)
		a.musicTint(panel, a.pl.Current().Album.ImageURL)
		panel.Style(s.Width(hintWidth(216)), s.Gap(6))
		ui.Dynamic(func() {
			a.stageTrialRev.Get()
			style := stageStyleChoice(a.stageStyleFor(a.pl.Current()))
			// 单独的预览帧，不接管正在播放的舞台或试调面板的计时器。
			id := stageStyleID(style.id)
			frame := watchStagePreview(&stagePreviewMotion{}, ui.NewSignal(false), ui.NewSignal(id), ui.NewSignal(""))
			still := stagePreviews()[style.id]
			ui.Box().Style(s.Height(hintVideoHeight(216)), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
				if still != nil {
					ui.Image(still).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				}
				ui.DynamicOn(frame.Get, func(f stagePreviewMotion) {
					if f.strip != nil {
						ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, dst ui.Rect) {
							p.Clip(dst, 6, func() { p.ImageRegion(f.strip, f.src, dst, ui.ImageOptions{}) })
						})
					}
				})
			})
			hintLine(Tf("%s · %s", T("Stage Style"), T(style.label)))
		})
	})
}

func (a *app) similarHint(button ui.Element, tr *music.Track, label func() string) {
	if !a.drawerAvailable(tr, paneSimilar) {
		return
	}
	lib := a.trackLib(tr)
	hoverTip(a, button, label, func(panel ui.Element) {
		a.catalogPreview(panel, lib, hintKey{page: pageSimilar, id: tr.ID}, tr.Album.ImageURL, func(h *catalogHint) {
			ui.Text(T("Similar Songs")).Style(s.FontSize(14), s.FontWeight(600))
			for i := range min(hintRows(), len(h.similar)) {
				a.hintTrack(&h.similar[i], false)
			}
			if len(h.similar) == 0 {
				if h.similar != nil {
					hintLine(T("No similar songs"))
				} else if h.ready != nil && h.ready.Peek() {
					hintLine(T("Couldn't load similar songs"))
				}
			}
		})
	})
}

func (a *app) savedLineHint(button ui.Element, line *savedLyric, label string) {
	lib := a.libOf(line.Track.Source)
	if lib == nil {
		return
	}
	hoverTip(a, button, label, func(panel ui.Element) {
		if lib.listener() != line.Listener {
			return
		}
		var lines []lyrics.Line
		if tr := a.pl.Current(); sameTrack(tr, &line.Track) && tr.PlaybackID == line.Track.PlaybackID {
			lines, _ = a.pl.Lyrics()
		}
		if len(lines) == 0 {
			lines = lyrics.FromSource(a.betterLyricsOverrides.Get(a.betterLyricsSongKey(line.Track)))
		}
		key := hintKey{page: pageLyricBook}
		if len(lines) == 0 && lib.can("lyrics") {
			key.id = line.Track.ID
		}
		a.catalogPreview(panel, lib, key, line.Track.Album.ImageURL, func(h *catalogHint) {
			a.hintHeading(line.Track.Name, line.Track.Album.ImageURL, line.Track.ArtistNames(), false)
			context := lines
			if len(context) == 0 {
				context = h.lines
			}
			i := lyrics.Index(context, line.At)
			// 只在时间与原句都吻合时补上下文，避免同名不同录音串句。
			match := i >= 0 && context[i].At == line.At && strings.TrimSpace(context[i].Text) == strings.TrimSpace(line.Text)
			if match && i > 0 {
				hintLine(context[i-1].Text)
			}
			ui.Text(line.Text).Style(s.FontSize(15), s.FontWeight(600), s.MaxLines(3))
			hintLine(line.Translation)
			if match && i+1 < len(context) {
				hintLine(context[i+1].Text)
			}
		})
	})
}
