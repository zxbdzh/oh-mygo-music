package app

import (
	"context"
	"strings"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 自动选词不能沿用手选列表的模糊排序：同分的多个录音留给用户选。
func uniqueLyricID(track music.Track, candidates []music.Track) string {
	best, id := 0, ""
	for _, tr := range candidates {
		score := lyricScore(track, tr)
		if score < 12 || tr.ID == "" || tr.ShowID != "" {
			continue
		}
		if track.Duration > 0 && tr.Duration > 0 && (track.Length()-tr.Length()).Abs() > 2*time.Second {
			continue
		}
		if track.Album.Name != "" && tr.Album.Name != "" && !strings.EqualFold(track.Album.Name, tr.Album.Name) {
			continue
		}
		if score > best {
			best, id = score, tr.ID
		} else if score == best && id != tr.ID {
			id = ""
		}
	}
	return id
}

func lookupLyricMatch(ctx context.Context, lib *library, tr music.Track) *music.Lyrics {
	if ctx.Err() != nil {
		return nil
	}
	tracks, err := lyricCandidates(ctx, lib, tr.Name+" "+tr.ArtistNames())
	if err != nil || ctx.Err() != nil {
		return nil
	}
	id := uniqueLyricID(tr, tracks)
	if id == "" {
		return nil
	}
	result, err := candidateLyrics(ctx, lib, id)
	if err != nil || ctx.Err() != nil {
		return nil
	}
	return result
}

func instrumentalVersion(name string) bool {
	_, version := playbackTitle(name)
	return lyrics.IsInstrumentalVersion(version)
}

func (a *app) autoMatchLyrics(tr music.Track, original []lyrics.Line, apply func(*music.Lyrics, []lyrics.Line)) context.CancelFunc {
	if !a.settings.AutoMatchLyrics || tr.ShowID != "" || tr.ID == "" || strings.TrimSpace(tr.Name) == "" || strings.TrimSpace(tr.ArtistNames()) == "" {
		return nil
	}
	if instrumentalVersion(tr.Name) {
		return nil
	}
	key := a.betterLyricsSongKey(tr)
	lib := a.libOf(a.settings.LyricSupplement)
	var epoch uint64
	if lib != nil && lib != a.trackLib(&tr) && canSearchKind(lib, music.SearchTracks) && lib.can("lyrics") {
		epoch = lib.pageEpoch
	} else {
		lib = nil
	}
	owner := a.trackLib(&tr)
	ownerEpoch, listener := owner.pageEpoch, owner.listener()
	binding := a.settings.LyricBindings[owner.bindingKey(tr.ID)]
	baseName, extraName := owner.name(), ""
	if lib != nil {
		extraName = lib.name()
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		var primary *music.Lyrics
		if binding != "" {
			primary, _ = candidateLyrics(ctx, nil, binding)
		} else {
			primary = lookupLyricMatch(ctx, nil, tr)
		}
		var extra *music.Lyrics
		if lib != nil {
			extra = lookupLyricMatch(ctx, lib, tr)
		}
		if ctx.Err() != nil || primary == nil && extra == nil {
			return
		}
		result := fuseLyrics(tr.Length(), original, primary, extra, baseName, extraName)
		if result == nil {
			return
		}
		parsed := lyrics.FromSource(result)
		a.post(func() {
			// 切账号、手动换词及纯音乐标记都优先于已发出的查询。自动结果永不写进覆盖库。
			if binding != "" && (!a.libraryCurrent(owner, ownerEpoch) || owner.listener() != listener || a.settings.LyricBindings[owner.bindingKey(tr.ID)] != binding) {
				return
			}
			if ctx.Err() != nil || !a.settings.AutoMatchLyrics || a.betterLyricsOverrides.Has(key) || lib != nil && !a.libraryCurrent(lib, epoch) {
				return
			}
			// 同曲的原词已先发布；通知联动端重新取词，不能只更新播放位置。
			if a.betterLyricsServer != nil {
				a.betterLyricsServer.InvalidateLyrics()
			}
			apply(result, parsed)
		})
	}()
	return cancel
}
