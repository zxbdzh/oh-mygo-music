package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

type albumTrack struct {
	TrackID    string `json:"trackId"`
	Title      string `json:"title"`
	Artists    string `json:"artists"`
	DurationMs int64  `json:"durationMs"`
}

// 专辑曲序在打开时冻结，重复收录的曲目不能按 ID 去重。仅向服务发送公开字段和不可逆的录音标识。
type albumShare struct {
	lib      *library
	source   music.Source
	epoch    uint64
	tracks   []music.Track
	metadata shareMetadata
}

func (a *app) openAlbumShare(lib *library, page *music.AlbumPage) {
	if a.leaveShareClip(func() { a.openAlbumShare(lib, page) }) {
		return
	}
	al := page.Album
	quality := a.settings.Quality
	if quality == "" {
		quality = "high"
	}
	m := shareMetadata{SourceID: lib.id, TrackID: fmt.Sprintf("album:%x", sha256.Sum256([]byte(al.ID))),
		Title: al.Name, Artists: artistNames(al.Artists), Mode: "full", Quality: quality, Template: "vinyl"}
	tracks := slices.Clone(page.Tracks)
	for i := range tracks {
		tr := &tracks[i]
		if tr.Source == "" {
			tr.Source = lib.id
		}
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(tr.ID+"\x00"+tr.PlaybackID)))
		m.AlbumTracks = append(m.AlbumTracks, albumTrack{id, tr.Name, tr.ArtistNames(), max(0, tr.Duration)})
		m.DurationMs += max(0, tr.Duration)
	}
	d := &shareDraft{open: ui.NewSignal(true), album: &albumShare{lib, lib.src, lib.pageEpoch, tracks, m},
		track:        music.Track{Source: lib.id, Name: al.Name, Album: al, Artists: slices.Clone(al.Artists)},
		presentation: &sharePresentation{template: m.Template}, onlineQuality: quality, onlineMode: m.Mode}
	a.switchShareDraft(d)
	a.loadShareCover(d)
	a.requestShareRender()
}

func (album *albumShare) available(a *app) bool {
	if len(album.tracks) == 0 || len(album.tracks) > 200 || !a.libraryCurrent(album.lib, album.epoch) {
		return false
	}
	for i := range album.tracks {
		tr := &album.tracks[i]
		if tr.ID == "" || tr.Source != album.lib.id || !a.canDownload(tr) {
			return false
		}
	}
	return true
}

func (a *app) albumShareDialog(d *shareDraft, backdrop, panel ui.Element) {
	p, size := a.pal, ui.Current().Size()
	fitWindowDialog(backdrop, panel, func() ui.Size {
		w := size.Get()
		return ui.Size{Width: min(820, w.Width-24), Height: min(644, w.Height-24)}
	})
	panel.Label(T("Share Album")).Style(s.Background(p.bg), s.Radius(16), s.Overflow(s.Clip))
	ui.Row().Style(s.Height(52), s.PaddingX(16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(T("Share Album")).Style(s.FontSize(16), s.FontWeight(650))
		ui.Spacer()
		iconButton(iconX, 18, p.muted, T("Close Share Card")).OnClick(func() { d.open.Set(false) })
	})
	ui.Row().Style(s.Align(s.Stretch), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Dynamic(func() {
				a.shareRev.Get()
				a.shareStage(d, d.sheet, false)
			})
		})
		ui.Column().Style(s.Width(326), s.Padding(12, 18), s.Gap(6)).Children(func() {
			ui.Text(d.track.Name).Style(s.FontSize(20), s.FontWeight(700), s.MaxLines(2)).TooltipTruncated()
			meta := i18n.Songs(len(d.album.tracks))
			if artists := d.album.metadata.Artists; artists != "" {
				meta = artists + " · " + meta
			}
			ui.Text(meta).Style(s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			ui.ScrollView().TrackScroll(d.sheet.lines).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				for i, tr := range d.album.tracks {
					ui.Row().Style(s.Height(34), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Textf("%02d", i+1).Style(s.Width(28), s.TextColor(p.faint))
						ui.Text(tr.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
						ui.Text(clock(tr.Length())).Style(s.TextColor(p.muted), s.FontSize(12))
					})
				}
			})
			ui.Dynamic(func() {
				a.shareRev.Get()
				if d.onlinePublishing || a.shareLinkReady(d) {
					return
				}
				info := T("Upload all tracks. Only share audio you have permission to distribute.")
				if !d.album.available(a) {
					info = T("Album link unavailable. You can still save the card.")
				}
				ui.Text(info).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
			})
		})
	})
	ui.Dynamic(func() {
		a.shareRev.Get()
		locked := d.onlinePublishing || d.exporting || d.coverLoading || d.rendering
		ui.Row().Style(s.Height(56), s.Align(s.Center), s.PaddingX(12), s.Gap(6)).Children(func() {
			if a.shareLinkReady(d) {
				a.shareAction(T("Copy Listen Link"), iconLink, locked, true).OnClick(func() { a.copyOnlineShareLink(d) })
			} else {
				a.shareAction(T("Create Album Link"), iconLink, locked || !d.album.available(a), true).OnClick(func() { a.publishOnlineShare(d) })
			}
			ui.Spacer()
			disabled := locked || !a.shareImageReady(d)
			a.shareAction(T("Save PNG"), nil, disabled, false).OnClick(func() { a.saveShareImage(d) })
			a.shareAction(T("Copy Image"), iconCopyImage, disabled, false).OnClick(func() { a.copyShareImage(d) })
		})
	})
}

func (a *app) uploadAlbum(ctx context.Context, album *albumShare, client *shareClient, key string, m shareMetadata, cover []byte, task *backgroundTask, generation uint64) (*shareResult, error) {
	created, err := retryShareRequest(ctx, func() (*shareResult, error) {
		return client.create(ctx, key, m, cover, "image/png", nil, nil, nil)
	})
	if err != nil {
		return created, err
	}
	dir, err := os.MkdirTemp("", "mygo-album-")
	if err != nil {
		return created, err
	}
	defer os.RemoveAll(dir)
	// 响应丢失或任务重试时只认服务端已校验的曲目数，不从头重传。
	last := -1
	for {
		result, err := retryShareRequest(ctx, func() (*shareResult, error) { return client.get(ctx, created.ID) })
		if err != nil {
			return created, err
		}
		i := result.CompletedTracks
		switch result.Status {
		case "ready":
			if result.URL != "" && i == len(album.tracks) {
				return result, nil
			}
		case "uploading", "processing":
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case <-time.After(500 * time.Millisecond):
				continue
			}
		case "awaiting_upload", "failed":
			if i <= last || i >= len(album.tracks) {
				break
			}
			tr := album.tracks[i]
			// 多首任务可能跨越账号切换，逐首回主线程确认仍是原始来源。
			valid := make(chan bool, 1)
			a.post(func() {
				ok := !a.quitting && a.libraryCurrent(album.lib, album.epoch) && task.generation == generation && !task.removed && task.state == backgroundTaskRunning
				if ok {
					task.updateShareStep(generation, T("Uploading online share…"), Tf("Track %d of %d", i+1, len(album.tracks))+" · "+tr.Name)
				}
				valid <- ok
			})
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case ok := <-valid:
				if !ok {
					return result, music.ErrUnavailable
				}
			}
			song, err := a.pl.FindSongContext(ctx, album.source, tr, m.Quality)
			if err != nil {
				return result, err
			}
			file := filepath.Join(dir, songFileName(&tr, song.Type))
			if err := song.SaveToContext(ctx, file); err != nil {
				return result, err
			}
			route := fmt.Sprintf("/api/shares/%s/audio?track=%d", created.ID, i)
			_, err = client.uploadAudioFile(ctx, route, file, nil)
			os.Remove(file)
			if err != nil {
				return result, err
			}
			last = i
			continue
		}
		return result, errors.New("album upload did not complete")
	}
}
