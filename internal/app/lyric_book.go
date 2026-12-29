package app

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type savedLyric struct {
	Track             music.Track
	Listener          string
	At                time.Duration
	Text, Translation string
	Saved             time.Time
}

// 分组、勾选和制卡共用同一边界，同名歌曲或同曲的不同录音不能合并。
type lyricSongKey struct {
	source, listener, id, playbackID string
}

func (l *savedLyric) songKey() lyricSongKey {
	return lyricSongKey{l.Track.Source, l.Listener, l.Track.ID, l.Track.PlaybackID}
}

func (l *savedLyric) sameSong(other *savedLyric) bool {
	return l.songKey() == other.songKey()
}

func (b *lyricBook) groups(source, listener, query string, mode int) [][]*savedLyric {
	cutoff := time.Now().AddDate(0, 0, -7)
	var groups [][]*savedLyric
	index := make(map[lyricSongKey]int)
	for _, l := range b.items {
		if l.Track.Source != source || l.Listener != listener || mode == 1 && l.Saved.Before(cutoff) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(l.Text+"\n"+l.Translation+"\n"+l.Track.Name+"\n"+l.Track.ArtistNames()), query) {
			continue
		}
		// 快照按收藏倒序存放，首次出现决定整首歌的位置，段内另按播放时间排。
		key := l.songKey()
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], l)
	}
	for _, lines := range groups {
		slices.SortStableFunc(lines, func(x, y *savedLyric) int { return cmp.Compare(x.At, y.At) })
	}
	if mode >= 2 {
		slices.SortStableFunc(groups, func(x, y []*savedLyric) int {
			a, b := &x[0].Track, &y[0].Track
			if mode == 2 && a.Name != b.Name {
				return strings.Compare(a.Name, b.Name)
			}
			return strings.Compare(a.ArtistNames(), b.ArtistNames())
		})
	}
	return groups
}

type lyricBook struct {
	items      []*savedLyric
	path       string
	unreadable bool
	writing    chan struct{}
	rev        *ui.Signal[int]
}

func (b *lyricBook) load(path string) {
	b.path = path
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	var items []*savedLyric
	if err != nil || json.Unmarshal(data, &items) != nil || slices.ContainsFunc(items, func(l *savedLyric) bool {
		return l == nil || l.Track.Source == "" || l.Track.ID == "" || l.At < 0 || strings.TrimSpace(l.Text) == ""
	}) {
		// 文件异常不能当成空收藏覆盖。
		b.unreadable = true
		return
	}
	b.items = items
}

func (b *lyricBook) find(l *savedLyric) int {
	return slices.IndexFunc(b.items, func(v *savedLyric) bool { return l.sameSong(v) && v.At == l.At && v.Text == l.Text })
}

func (a *app) toggleSavedLyric(line *savedLyric) {
	b := &a.book
	if b.unreadable || b.path == "" {
		a.say(T("Could not open saved lyrics"))
		return
	}
	lib := a.libOf(line.Track.Source)
	if lib == nil || lib.listener() != line.Listener {
		return
	}
	if i := b.find(line); i >= 0 {
		b.items = slices.Delete(b.items, i, i+1)
	} else {
		entry := *line
		entry.Saved = time.Now()
		b.items = append([]*savedLyric{&entry}, b.items...)
	}
	bump(ensureSignal(&b.rev))
	// 快速连点时串行替换整份快照，退出前等待末次写入。
	items, path, prev, done := slices.Clone(b.items), b.path, b.writing, make(chan struct{})
	b.writing = done
	go func() {
		if prev != nil {
			<-prev
		}
		data, err := json.Marshal(items)
		if err == nil {
			err = atomicWrite(path, data)
		}
		close(done)
		if err != nil {
			a.post(func() {
				if b.writing == done && !a.quitting {
					a.say(T("Could not save lyric changes"))
				}
			})
		}
	}()
}

func (a *app) replayLyric(l *savedLyric) {
	tr := l.Track
	if tr.Source != a.id || l.Listener != a.listener() {
		return
	}
	if sameTrack(&tr, a.pl.Current()) && tr.PlaybackID == a.pl.Current().PlaybackID {
		a.seekLyric(l.At)
		if !a.pl.Playing() {
			a.pl.TogglePlay()
		}
		return
	}
	// 只定位这次插播，不把收藏时间写进队列的永久起播位置。
	a.pl.PlayInsertedAt(tr, l.At+a.lyricOffset(&tr))
}

func (a *app) shareSavedLyrics(picks []*savedLyric) {
	if len(picks) == 0 || a.leaveShareClip(func() { a.shareSavedLyrics(picks) }) {
		return
	}
	d := a.savedLyricsDraft(picks)
	if d == nil {
		return
	}
	a.switchShareDraft(d)
	a.loadShareCover(d)
	a.requestShareRender()
}

func (a *app) savedLyricsDraft(picks []*savedLyric) *shareDraft {
	if len(picks) == 0 {
		return nil
	}
	first := picks[0]
	if first.Track.Source != a.id || first.Listener != a.listener() {
		return nil
	}
	// 用收藏快照制卡，歌词服务变更或不可用时仍保留原来的文字和时间。
	d := &shareDraft{open: ui.NewSignal(true), track: first.Track, selected: make(map[int]bool), onlineMode: "full", onlineQuality: a.settings.Quality, cardOnline: strings.TrimSpace(a.settings.ShareServerURL) != ""}
	for i, l := range picks {
		if !first.sameSong(l) {
			return nil
		}
		d.lines = append(d.lines, lyrics.Line{At: l.At, Text: l.Text, Translation: l.Translation})
		d.selected[i] = true
	}
	slices.SortStableFunc(d.lines, func(x, y lyrics.Line) int { return cmp.Compare(x.At, y.At) })
	d.position = d.lines[0].At
	return d
}
