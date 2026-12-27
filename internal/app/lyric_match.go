package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/amll"
	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type lyricMatchState struct {
	track       *music.Track
	key         betterlyrics.SongKey
	attempt     int
	center      *library
	centerEpoch uint64
	listener    string
	query       *ui.Signal[string]
	lib         *library // nil 代表 AMLL，不改变浏览音源或队列。
	epoch       uint64
	cancel      context.CancelFunc
	rev         *ui.Signal[int]
	tracks      []music.Track
	selected    int
	preview     *music.Lyrics
	lines       []lyrics.Line
	status      string
	saving      bool
}

func (a *app) openLyricMatch(tr *music.Track) {
	if tr == nil || tr != a.pl.Current() || a.inAudiobook() {
		return
	}
	a.beginLyricMatch(tr, nil)
}

func (a *app) beginLyricMatch(tr *music.Track, center *library) {
	key := a.betterLyricsSongKey(*tr)
	if a.betterLyricsOverrides == nil || key.StableID == "" || key.Source == "" {
		a.say(T("Cannot save lyrics for this song"))
		return
	}
	query := strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
	a.lyricMatch = &lyricMatchState{track: tr, key: key, attempt: a.pl.Feedback().Attempt, query: ui.NewSignal(query), rev: ui.NewSignal(0), selected: -1}
	if center != nil {
		a.lyricMatch.center = center
		a.lyricMatch.centerEpoch = center.pageEpoch
		a.lyricMatch.listener = center.listener()
	}
	ensureSignal(&a.lyricMatchOpen).Set(true)
	if center != nil {
		d := a.lyricMatch
		current, _ := a.pl.Lyrics()
		switch {
		case a.betterLyricsOverrides.Instrumental(key):
			d.status = T("Instrumental")
		case a.betterLyricsOverrides.Has(key):
			d.lines = lyrics.FromSource(a.betterLyricsOverrides.Get(key))
		case a.pl.Current() != nil && a.betterLyricsSongKey(*a.pl.Current()) == key && len(current) > 0:
			d.lines = current
		default:
			if id := a.settings.LyricBindings[center.bindingKey(tr.ID)]; id != "" {
				a.loadLyricPreview(d, nil, id, -1)
			} else if center.can("lyrics") {
				a.loadLyricPreview(d, center, tr.ID, -1)
			}
		}
	}
}

func (a *app) lyricMatchCurrent(d *lyricMatchState) bool {
	if a.lyricMatch != d || !a.lyricMatchOpen.Peek() || a.betterLyricsSongKey(*d.track) != d.key {
		return false
	}
	if d.center != nil {
		return a.route.page == pageLyricCenter && a.library == d.center && a.libraryCurrent(d.center, d.centerEpoch) && d.center.listener() == d.listener
	}
	return a.pl.Current() == d.track && a.pl.Feedback().Attempt == d.attempt
}

func (d *lyricMatchState) reset(lib *library) {
	if d.cancel != nil {
		d.cancel()
	}
	d.lib, d.tracks, d.selected, d.preview, d.lines, d.status = lib, nil, -1, nil, nil, ""
	if lib != nil {
		d.epoch = lib.pageEpoch
	}
	bump(d.rev)
}

// 同名录音优先比较歌手、专辑和时长；不跨版本自动写入。
func lyricScore(seed, tr music.Track) int {
	score := 0
	if strings.EqualFold(seed.Name, tr.Name) {
		score += 8
	}
	if len(seed.Artists) > 0 && strings.EqualFold(seed.ArtistNames(), tr.ArtistNames()) {
		score += 4
	}
	if seed.Album.Name != "" && strings.EqualFold(seed.Album.Name, tr.Album.Name) {
		score += 2
	}
	if seed.Duration > 0 && tr.Duration > 0 && (seed.Length()-tr.Length()).Abs() <= 2*time.Second {
		score++
	}
	return score
}

func (a *app) searchLyrics(d *lyricMatchState) {
	q := strings.TrimSpace(d.query.Peek())
	if q == "" || !a.lyricMatchCurrent(d) || d.saving {
		return
	}
	lib := d.lib
	d.reset(lib)
	d.status = T("Searching…")
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() {
		tracks, err := lyricCandidates(ctx, lib, q)
		a.post(func() {
			if ctx.Err() != nil || !a.lyricMatchCurrent(d) {
				return
			}
			defer bump(d.rev)
			if lib != nil && !a.libraryCurrent(lib, d.epoch) {
				d.status = T("Search again after changing source")
				return
			}
			if err != nil {
				d.status = lyricMatchError(err, T("The search failed"))
				return
			}
			slices.SortStableFunc(tracks, func(x, y music.Track) int { return cmp.Compare(lyricScore(*d.track, y), lyricScore(*d.track, x)) })
			d.tracks = tracks
			if len(tracks) == 0 {
				d.status = T("No matches. Try the song title alone.")
				return
			}
			a.previewLyrics(d, 0)
		})
	}()
}

func lyricMatchError(err error, fallback string) string {
	switch {
	case errors.Is(err, amll.ErrRateLimited):
		return T("Too many requests. Try again later.")
	case errors.Is(err, music.ErrSignIn):
		return T("Sign in required")
	case errors.Is(err, music.ErrSetup):
		return T("Setup required")
	}
	return fallback
}

func lyricCandidates(ctx context.Context, lib *library, query string) ([]music.Track, error) {
	if lib == nil {
		return amll.Search(ctx, query)
	}
	res, err := answered(lib.src.Search(query, music.SearchTracks, 0))
	if err != nil {
		return nil, err
	}
	var tracks []music.Track
	for _, tr := range res.Tracks {
		if tr.ID != "" && (tr.Source == "" || tr.Source == lib.id) {
			tracks = append(tracks, tr)
		}
	}
	return tracks, nil
}

func candidateLyrics(ctx context.Context, lib *library, id string) (*music.Lyrics, error) {
	if lib == nil {
		return amll.Lyrics(ctx, id)
	}
	if src, ok := lib.src.(interface {
		LyricsContext(context.Context, string) (*music.Lyrics, error)
	}); ok {
		lookup, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		return src.LyricsContext(lookup, id)
	}
	return lib.src.Lyrics(id)
}

func (a *app) previewLyrics(d *lyricMatchState, i int) {
	if !a.lyricMatchCurrent(d) || d.saving {
		return
	}
	a.loadLyricPreview(d, d.lib, d.tracks[i].ID, i)
}

// 管理页打开时只读当前版本，只有主动搜索选出的候选才允许写入。
func (a *app) loadLyricPreview(d *lyricMatchState, lib *library, id string, i int) {
	if d.cancel != nil {
		d.cancel()
	}
	epoch := d.epoch
	if i < 0 {
		epoch = d.centerEpoch
	}
	d.selected, d.preview, d.lines, d.status = i, nil, nil, T("Loading…")
	bump(d.rev)
	if lib != nil && !a.libraryCurrent(lib, epoch) {
		d.status = T("Search again after changing source")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() {
		source, err := candidateLyrics(ctx, lib, id)
		lines := lyrics.FromSource(source)
		a.post(func() {
			// 取消对不支持 context 的音源只会废弃回调，不能让上次预览覆盖本次选择。
			if ctx.Err() != nil || !a.lyricMatchCurrent(d) {
				return
			}
			defer bump(d.rev)
			switch {
			case lib != nil && !a.libraryCurrent(lib, epoch):
				d.status = T("Search again after changing source")
			case err != nil:
				d.status = lyricMatchError(err, T("Couldn't load lyrics"))
			case len(lines) == 0:
				d.status = T("No lyrics")
			case i < 0:
				d.lines, d.status = lines, ""
				if binding := a.settings.LyricBindings[d.center.bindingKey(d.track.ID)]; (lib != nil && binding == "") || (lib == nil && binding == id) {
					d.center.lyricBatch.rememberFeatures(d.track.ID, inspectLyricFeatures(lines))
					bump(ensureSignal(&d.center.lyricBatch.rev))
				}
			default:
				d.preview, d.lines, d.status = source, lines, ""
			}
		})
	}()
}

type lyricChoice int

const (
	usePreview lyricChoice = iota
	markInstrumental
	restoreLyrics
)

// 确认时冻结歌曲键与候选，磁盘写入完成后仅刷新仍在播放的那首歌。
func (a *app) saveLyricMatch(d *lyricMatchState, choice lyricChoice) {
	if !a.lyricMatchCurrent(d) || d.saving {
		return
	}
	store, key, source := a.betterLyricsOverrides, d.key, d.preview
	if choice == usePreview {
		if source == nil {
			return
		}
		if d.lib != nil && !a.libraryCurrent(d.lib, d.epoch) {
			d.reset(nil)
			d.status = T("Search again after changing source")
			return
		}
		selected := *source
		selected.Provider = "AMLL"
		if d.lib != nil {
			selected.Provider = d.lib.name()
		}
		selected.TranslationProvider = ""
		source = &selected
	}
	if d.cancel != nil {
		d.cancel()
	}
	d.saving = true
	bump(d.rev)
	go func() {
		var err error
		switch {
		case choice == restoreLyrics:
			err = store.Delete(key)
		case choice == markInstrumental:
			err = store.MarkInstrumental(key)
		default:
			err = store.Put(key, *source)
		}
		a.post(func() {
			d.saving = false
			if err != nil {
				if a.lyricMatchCurrent(d) {
					d.status = T("Couldn't save lyrics")
					bump(d.rev)
				} else {
					a.say(T("Couldn't save lyrics"))
				}
				return
			}
			bump(ensureSignal(&a.lyricBatch.rev))
			if a.lyricMatch == d {
				a.lyricMatchOpen.Set(false)
			}
			if tr := a.pl.Current(); tr != nil && a.betterLyricsSongKey(*tr) == key {
				a.reloadMatchedLyrics()
			}
		})
	}()
}
