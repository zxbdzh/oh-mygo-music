package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

type playlistOrganizer struct {
	open       *ui.Signal[bool]
	rev        *ui.Signal[int]
	lib        *library
	epoch      uint64
	account    string
	playlist   *music.Playlist
	tracks     []music.Track
	pairs      []songPair
	start, tab int
	request    context.Context
	cancel     context.CancelFunc
	notice     string
	plan       *ai.PlaylistPlan
	selected   []*ui.Signal[bool]
}

type songPair struct {
	first, next int
	duplicate   bool
}

// 与播放栏共用版本拆分规则，只有相同来源和歌曲 ID 才标为重复。
func playlistPairs(tracks []music.Track) []songPair {
	type identity struct{ source, key string }
	ids, names := map[identity]int{}, map[identity]int{}
	var pairs []songPair
	for i, tr := range tracks {
		if tr.ID != "" {
			id := identity{tr.Source, tr.ID}
			if j, ok := ids[id]; ok {
				pairs = append(pairs, songPair{j, i, true})
				continue
			}
			ids[id] = i
		}
		title, _ := playbackTitle(strings.TrimSpace(tr.Name))
		artist := strings.TrimSpace(tr.ArtistNames())
		if title == "" || artist == "" {
			continue
		}
		key := identity{strings.ToLower(artist), strings.ToLower(title)}
		if j, ok := names[key]; ok {
			pairs = append(pairs, songPair{j, i, false})
		} else {
			names[key] = i
		}
	}
	return pairs
}

func (a *app) openOrganizer(pl *music.Playlist) {
	if pl == nil || len(pl.Tracks) == 0 || a.playlists[pl.ID] != pl {
		return
	}
	d := &a.organizer
	d.stop()
	open := ensureSignal(&d.open)
	// 选择目标歌单会关闭预览，回到同一份歌单时保留其他分组，避免再次请求模型。
	if d.plan != nil && d.playlist == pl && d.current(a) {
		d.notice = ""
		open.Set(true)
		return
	}
	*d = playlistOrganizer{open: open, rev: ui.NewSignal(0), lib: a.library, epoch: a.pageEpoch, account: a.listener(), playlist: pl, tracks: slices.Clone(pl.Tracks)}
	for i := range d.tracks {
		if d.tracks[i].Source == "" {
			d.tracks[i].Source = d.lib.id
		}
	}
	d.pairs = playlistPairs(d.tracks)
	open.Set(true)
}

// 预览、确认和实际写入都核对来源与账号，避免原来的第 n 首指向刷新后的另一首。
func (d *playlistOrganizer) current(a *app) bool {
	if d.lib != a.library || !a.libraryCurrent(d.lib, d.epoch) || d.lib.listener() != d.account || d.lib.playlists[d.playlist.ID] != d.playlist {
		return false
	}
	return slices.EqualFunc(d.tracks, d.playlist.Tracks, func(x, y music.Track) bool {
		return x.ID == y.ID && (y.Source == "" || x.Source == y.Source)
	})
}

func (d *playlistOrganizer) stop() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
		d.request = nil
	}
}

func (d *playlistOrganizer) batch() []music.Track {
	return d.tracks[d.start:min(len(d.tracks), d.start+ai.OrganizeLimit)]
}

func (a *app) analyzePlaylist() {
	d := &a.organizer
	if !d.open.Peek() || d.request != nil || !d.current(a) || !a.settings.aiReady(a.settings.AIOrganizeModel) {
		return
	}
	var songs []string
	for i, tr := range d.batch() {
		line := []rune(tr.Name + " / " + tr.ArtistNames())
		songs = append(songs, fmt.Sprintf("%d. %s", i+1, string(line[:min(160, len(line))])))
	}
	lang := "English"
	if i18n.Language() == i18n.Chinese {
		lang = "Simplified Chinese"
	}
	cfg := a.aiConfig(a.settings.AIOrganizeModel, false)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	d.request, d.cancel, d.notice = ctx, cancel, ""
	bump(d.rev)
	go func() {
		defer cancel()
		plan, err := newAIClient(cfg).Organize(ctx, songs, lang)
		a.post(func() {
			if a.quitting || d.request != ctx {
				return
			}
			d.stop()
			if !d.open.Peek() {
				return
			}
			defer bump(d.rev)
			if err != nil || !d.current(a) {
				d.notice = T("No usable plan. Try again or check the model.")
				return
			}
			d.plan = plan
			d.selected = make([]*ui.Signal[bool], len(songs))
			for i := range d.selected {
				d.selected[i] = ui.NewSignal(true)
			}
			d.tab = 1
		})
	}()
}

func (d *playlistOrganizer) selectedSongs(ids []int) []music.Track {
	var songs []music.Track
	seen := map[trackKey]bool{}
	for _, id := range ids {
		tr := d.batch()[id-1]
		key := trackKey{tr.Source, tr.ID}
		if !d.selected[id-1].Get() || seen[key] || tr.ID == "" || tr.Source != d.lib.id {
			continue
		}
		seen[key] = true
		songs = append(songs, tr)
	}
	return songs
}
