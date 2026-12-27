package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/amll"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

const lyricPageSize = 30

// 只整理已载入的在线记录。重复出现的同一首歌只查一次，同名不同 ID 不合并。
func (a *app) centerTracks() []music.Track {
	if a.id == local.ID || isBooks(a.library) {
		return nil
	}
	seen := make(map[string]bool)
	var tracks []music.Track
	add := func(rows []music.Track) {
		for _, tr := range rows {
			if tr.ID == "" || tr.Unavailable || tr.ShowID != "" || tr.Source != "" && tr.Source != a.id || seen[tr.ID] {
				continue
			}
			tr.Source = a.id
			seen[tr.ID] = true
			tracks = append(tracks, tr)
		}
	}
	add(a.listeningHistory())
	add(a.likedList)
	for _, id := range slices.Sorted(maps.Keys(a.playlists)) {
		if pl := a.playlists[id]; pl != nil {
			add(pl.Tracks)
		}
	}
	for _, l := range a.book.items {
		if l.Track.Source == a.id && l.Listener == a.listener() {
			add([]music.Track{l.Track})
		}
	}
	return tracks
}

// 在线绑定只保存来源、账号、歌曲与 AMLL 编号的对应关系，不写入手选覆盖库。
func (l *library) bindingKey(id string) string {
	key, _ := json.Marshal([3]string{l.id, l.listener(), id})
	return string(key)
}

type lyricBatch struct {
	cancel               context.CancelFunc
	done, total, matched int
	results              map[string]string
	// 本次会话已验证的歌词能力，不保存在线歌词或发起列表预取。
	features map[string]lyricFeatures
	message  string
	rev      *ui.Signal[int]
	// 切主题或调整窗口可能重建页面，检索和分组应跟随当前音源而非视图。
	query            *ui.Signal[string]
	tab, group, page *ui.Signal[int]
}

func (b *lyricBatch) stop() {
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
		bump(ensureSignal(&b.rev))
	}
}

func (a *app) setLyricBinding(tr music.Track, id string) bool {
	key := a.library.bindingKey(tr.ID)
	next := a.settings
	next.LyricBindings = maps.Clone(next.LyricBindings)
	if next.LyricBindings == nil {
		next.LyricBindings = make(map[string]string)
	}
	if id == "" {
		delete(next.LyricBindings, key)
	} else {
		next.LyricBindings[key] = id
	}
	if next.save() != nil {
		a.say(T("Couldn't save lyrics"))
		return false
	}
	a.settings = next
	delete(a.lyricBatch.results, tr.ID)
	delete(a.lyricBatch.features, tr.ID)
	if current := a.pl.Current(); current != nil && a.betterLyricsSongKey(*current) == a.betterLyricsSongKey(tr) && a.settings.AutoMatchLyrics {
		a.reloadMatchedLyrics()
	}
	bump(ensureSignal(&a.lyricBatch.rev))
	return true
}

// 状态页签互斥。失败或未匹配的歌曲留在待核对页，仍可手动重试。
const (
	centerLinked = iota + 1
	centerPending
	centerReview
)

type lyricEntryStatus struct {
	label    string
	category int
	pending  bool
}

func (a *app) lyricStatus(tr music.Track) lyricEntryStatus {
	key := a.betterLyricsSongKey(tr)
	switch {
	case a.betterLyricsOverrides.Instrumental(key):
		return lyricEntryStatus{T("Instrumental"), centerLinked, false}
	case a.betterLyricsOverrides.Has(key):
		return lyricEntryStatus{T("Manual selection"), centerLinked, false}
	case a.settings.LyricBindings[a.library.bindingKey(tr.ID)] != "":
		return lyricEntryStatus{"AMLL", centerLinked, false}
	case instrumentalVersion(tr.Name):
		return lyricEntryStatus{T("Instrumental"), centerReview, false}
	case strings.TrimSpace(tr.Name) == "" || strings.TrimSpace(tr.ArtistNames()) == "":
		return lyricEntryStatus{T("Missing metadata"), centerReview, false}
	}
	if status := a.lyricBatch.results[tr.ID]; status != "" {
		return lyricEntryStatus{T(status), centerReview, true}
	}
	return lyricEntryStatus{T("Not linked"), centerPending, true}
}

type lyricFeatures struct{ timed, words, translation, roman bool }

func inspectLyricFeatures(lines []lyrics.Line) lyricFeatures {
	var f lyricFeatures
	for _, l := range lines {
		f.timed = f.timed || l.AtSource
		f.words = f.words || l.WordsSource
		f.translation = f.translation || l.Translation != ""
		f.roman = f.roman || l.Romanization != ""
	}
	return f
}

func (b *lyricBatch) rememberFeatures(id string, f lyricFeatures) {
	if b.features == nil {
		b.features = make(map[string]lyricFeatures)
	}
	b.features[id] = f
}

func resolveOnlineLyric(ctx context.Context, tr music.Track) (string, lyricFeatures, error) {
	candidates, err := amll.Search(ctx, tr.Name+" "+tr.ArtistNames())
	if err != nil {
		return "", lyricFeatures{}, err
	}
	id := uniqueLyricID(tr, candidates)
	if id == "" {
		return "", lyricFeatures{}, nil
	}
	raw, err := amll.Lyrics(ctx, id)
	if err != nil {
		return "", lyricFeatures{}, err
	}
	lines := matchingLines(tr.Length(), raw)
	if len(lines) == 0 {
		return "", lyricFeatures{}, nil
	}
	return id, inspectLyricFeatures(lines), nil
}

// 每次仅发一首。回到 UI 线程复查账号和手动覆盖，再决定是否写入、是否发下一首。
func (a *app) startLyricBatch(tracks []music.Track) {
	lib := a.library
	b := &lib.lyricBatch
	if !a.settings.AutoMatchLyrics || b.cancel != nil || lib.id == local.ID || isBooks(lib) || len(tracks) == 0 || len(tracks) > lyricPageSize {
		return
	}
	var pending []music.Track
	for _, tr := range tracks {
		if tr.Source == lib.id && tr.ID != "" && tr.ShowID == "" && !tr.Unavailable {
			if a.lyricStatus(tr).pending {
				pending = append(pending, tr)
			}
		}
	}
	if len(pending) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	epoch, listener := lib.pageEpoch, lib.listener()
	b.cancel, b.total, b.done, b.matched, b.message = cancel, len(pending), 0, 0, ""
	if b.results == nil {
		b.results = make(map[string]string)
	}
	var next func()
	next = func() {
		bump(ensureSignal(&b.rev))
		if b.done >= b.total {
			b.stop()
			return
		}
		tr := pending[b.done]
		go func() {
			id, features, err := resolveOnlineLyric(ctx, tr)
			a.post(func() {
				if ctx.Err() != nil {
					return
				}
				if !a.settings.AutoMatchLyrics || a.library != lib || !a.libraryCurrent(lib, epoch) || listener != lib.listener() {
					b.stop()
					return
				}
				b.done++
				if a.lyricStatus(tr).pending {
					switch {
					case err != nil:
						b.results[tr.ID] = N("Failed")
						if errors.Is(err, amll.ErrRateLimited) {
							b.message = T("Too many requests. Try again later.")
							b.stop()
							return
						}
					case id == "":
						b.results[tr.ID] = N("Check manually")
					case !a.setLyricBinding(tr, id):
						b.results[tr.ID] = N("Failed")
						b.stop()
						return
					default:
						b.rememberFeatures(tr.ID, features)
						b.matched++
					}
				}
				next()
			})
		}()
	}
	next()
}
