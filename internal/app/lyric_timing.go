package app

import (
	"encoding/json"
	"maps"
	"time"

	"mygo-music/internal/music"
)

const lyricOffsetLimit = 10000

func (a *app) lyricTimingIdentity(track *music.Track) (string, string) {
	if track == nil || track.ShowID != "" {
		return "", ""
	}
	identity := *track
	if identity.Source == "" && a.library != nil {
		identity.Source = a.library.id
	}
	key := a.betterLyricsSongKey(identity)
	if track.ID == "" || key.Source == "" || key.StableID == "" {
		return "", ""
	}
	base, _ := json.Marshal([]string{key.Source, key.StableID})
	recording := track.PlaybackID
	if a.pl != nil && track == a.pl.Current() {
		if stream := a.pl.Stream(); stream != nil && stream.PlaybackID != "" {
			recording = stream.PlaybackID
		}
	}
	if recording == "" {
		return string(base), ""
	}
	full, _ := json.Marshal([]string{key.Source, key.StableID, recording})
	return string(base), string(full)
}

func (a *app) lyricTimingKey(track *music.Track) string {
	base, full := a.lyricTimingIdentity(track)
	if full != "" {
		return full
	}
	return base
}

func (a *app) lyricOffset(track *music.Track) time.Duration {
	if track == nil || track.ShowID != "" {
		return 0
	}
	value := a.settings.LyricsOffsetMs
	if len(a.settings.SongLyricsOffsets) > 0 {
		if override, ok := a.settings.SongLyricsOffsets[a.lyricTimingKey(track)]; ok {
			value = override
		}
	}
	return time.Duration(min(lyricOffsetLimit, max(-lyricOffsetLimit, value))) * time.Millisecond
}

func (a *app) bindLyricOffsetToRecording(track *music.Track) {
	if len(a.settings.SongLyricsOffsets) == 0 {
		return
	}
	base, full := a.lyricTimingIdentity(track)
	if pending, ok := a.settings.SongLyricsOffsets[base]; ok && full != "" {
		// 在播放状态回调里绑定，绘制只读。加载期间最近保存的值（含显式零）优先。
		next := a.settings
		next.SongLyricsOffsets = maps.Clone(next.SongLyricsOffsets)
		delete(next.SongLyricsOffsets, base)
		next.SongLyricsOffsets[full] = pending
		a.saveLyricTiming(next)
	}
}

// 正值延后、负值提前；保留负时间，曲首前的歌词不能被过早点亮。
func (a *app) lyricPosition() time.Duration {
	return a.pl.Position() - a.lyricOffset(a.pl.Current())
}

func (a *app) seekLyric(at time.Duration) {
	// 点击歌词才换算回音频时间；编辑偏移本身绝不调用 Seek。
	target := max(0, at+a.lyricOffset(a.pl.Current()))
	if duration := a.pl.Duration(); duration > 0 {
		target = min(target, duration)
	}
	a.pl.Seek(target)
}

func (a *app) setLyricOffset(track *music.Track, value int, global, reset bool) bool {
	next := a.settings
	value = min(lyricOffsetLimit, max(-lyricOffsetLimit, value))
	if global {
		next.LyricsOffsetMs = value
	} else {
		base, full := a.lyricTimingIdentity(track)
		key := full
		if key == "" {
			key = base
		}
		if key == "" {
			return false
		}
		next.SongLyricsOffsets = maps.Clone(next.SongLyricsOffsets)
		if full != "" {
			delete(next.SongLyricsOffsets, base)
		}
		if reset {
			delete(next.SongLyricsOffsets, key)
		} else {
			if next.SongLyricsOffsets == nil {
				next.SongLyricsOffsets = make(map[string]int)
			}
			next.SongLyricsOffsets[key] = value
		}
	}
	if !a.saveLyricTiming(next) {
		return false
	}
	a.lyricAt = -2
	// 校准只改变歌词时钟，暂停时也必须重算当前句，不触发音频跳转。
	bump(a.ps.lyricsRev)
	a.publishBetterLyrics()
	a.redraw()
	return true
}

// 用音频的绝对位置减去源时间，不要把已经应用的偏移再算一次。
func (a *app) syncLyricLine(track *music.Track, at time.Duration) func() {
	key := a.lyricTimingKey(track)
	if track != a.pl.Current() || key == "" {
		return nil
	}
	delta := a.pl.Position() - at
	if delta.Abs() > lyricOffsetLimit*time.Millisecond {
		a.say(T("Choose a line within 10 seconds of playback"))
		return nil
	}
	previous, had := a.settings.SongLyricsOffsets[key]
	value := int(delta.Milliseconds())
	if !a.setLyricOffset(track, value, false, false) {
		return nil
	}
	return func() {
		if current, ok := a.settings.SongLyricsOffsets[key]; ok && current == value && track == a.pl.Current() && key == a.lyricTimingKey(track) {
			a.setLyricOffset(track, previous, false, !had)
		}
	}
}

func (a *app) saveLyricTiming(next settings) bool {
	// 沿用设置的原子写入，失败时保留原值，避免界面显示已保存但重启丢失。
	if err := next.save(); err != nil {
		a.say(T("Could not save lyric timing"))
		return false
	}
	a.settings = next
	return true
}
