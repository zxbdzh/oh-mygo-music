package app

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"mygo-music/internal/i18n"
)

var syncLabels = map[string]string{
	"language":                N("Language"),
	"appearance":              N("Appearance"),
	"accent":                  N("Accent Color"),
	"accentFollowsCover":      N("Follow cover color"),
	"glass":                   N("Liquid glass"),
	"reduceMotion":            N("Reduce Motion"),
	"coverBackdrop":           N("Cover Backdrop"),
	"coverBackdropStyle":      N("Backdrop style"),
	"growFromCover":           N("Expand from cover"),
	"smoke":                   N("Smoke"),
	"fog":                     N("Fog Backdrop"),
	"quality":                 N("Quality"),
	"normalize":               N("Volume Normalization"),
	"crossfadeEnabled":        N("Crossfade"),
	"crossfadeDurationMs":     N("Crossfade duration"),
	"autoMixEnabled":          N("Auto Mix"),
	"playbackFadeEnabled":     N("Playback fade"),
	"pauseFadeOutMs":          N("Pause fade-out"),
	"playFadeInMs":            N("Play fade-in"),
	"autoMatchLyrics":         N("Auto-match lyrics"),
	"hidePlaybackTranslation": N("Hide translation"),
	"hideRomanization":        N("Hide romanization"),
	"playbackLayers":          N("Lyric layers"),
	"lyricsScript":            N("Lyric script"),
	"lyricsOffsetMs":          N("Lyrics offset"),
	"hotComments":             N("Popular comments"),
	"cardTemplate":            N("Card template"),
	"cardSquare":              N("Square card"),
	"cardPalette":             N("Card palette"),
	"cardFont":                N("Card font"),
	"cardAlignment":           N("Card alignment"),
	"cardTextSize":            N("Card text size"),
	"hideCardTranslation":     N("Hide card translation"),
	"downloadQuality":         N("Download Quality"),
	"downloadLyrics":          N("Download lyrics"),
	"downloadCoverOff":        N("Skip cover download"),
	"promptDownload":          N("Ask before download"),
	"globalShortcuts":         N("Global Shortcuts"),
}

func deviceReviewGroup(k string) string {
	kind, id, _ := strings.Cut(k, "/")
	switch kind {
	case "layout":
		return T("Interface layout")
	case "song":
		return T("Online song lyrics")
	case "pref":
		switch id {
		case "quality", "normalize", "crossfadeEnabled", "crossfadeDurationMs", "autoMixEnabled", "playbackFadeEnabled", "pauseFadeOutMs", "playFadeInMs":
			return T("Sound and playback")
		case "downloadQuality", "downloadLyrics", "downloadCoverOff", "promptDownload":
			return T("Downloads and storage")
		case "autoMatchLyrics", "hidePlaybackTranslation", "hideRomanization", "playbackLayers", "lyricsScript", "lyricsOffsetMs", "hotComments", "smoke", "fog":
			return T("Lyrics and visuals")
		}
		if strings.HasPrefix(id, "card") || id == "hideCardTranslation" {
			return T("Lyrics Card")
		}
		return T("General and Appearance")
	}
	return T("Sources and accounts")
}

func deviceLabel(k string) string {
	kind, id, _ := strings.Cut(k, "/")
	part, item, _ := strings.Cut(id, "/")
	switch kind {
	case "pref":
		if name := syncLabels[id]; name != "" {
			return T(name)
		}
	case "account":
		switch part {
		case "music":
			return Tf("Music account · %s", item)
		case "mv":
			return Tf("MV account · %s", item)
		case "upload":
			return Tf("Upload account · %s", item)
		}
	case "source":
		return Tf("Source · %s", id)
	case "enabled":
		return Tf("Enable · %s", id)
	case "sources":
		return T("Source order")
	case "layout":
		switch id {
		case "start":
			return T("Startup page")
		case "sidebarWidth":
			return T("Sidebar width")
		case "railWidth":
			return T("Right panel width")
		case "order/top":
			return T("Main page order")
		case "order/source":
			return T("Sidebar order")
		case "order/bar":
			return T("Playback bar order")
		}
		if part == "hidden" && layoutNames[item] != "" {
			return Tf("Hide %s", T(layoutNames[item]))
		}
	case "song":
		// 校准键包含录音版本；其他键使用来源和歌曲 ID，均不展示原始序列化格式。
		if part == "offsets" {
			var key []string
			if json.Unmarshal([]byte(item), &key) == nil {
				return Tf("Lyric timing · %s", strings.Join(key, " · "))
			}
		}
		track := strings.ReplaceAll(item, "\x00", " · ")
		switch part {
		case "layers":
			return Tf("Lyric style · %s", track)
		case "originalChinese":
			return Tf("Original Chinese · %s", track)
		case "overrides":
			return Tf("Lyrics version · %s", track)
		}
	}
	return T("Unknown setting")
}

func syncDisplay(k, x string) string {
	if x == "" {
		return T("Not set")
	}
	if x == "null" {
		if recordKey(k) {
			return T("Removed")
		}
		return T("Default")
	}
	kind, id, _ := strings.Cut(k, "/")
	switch {
	case kind == "account":
		var profile syncProfile
		if json.Unmarshal([]byte(x), &profile) == nil {
			if profile.ID == "" {
				return T("Scan again to sign in")
			}
			return profile.Name + " (" + profile.ID + ")"
		}
	case kind == "source":
		var src syncSource
		if json.Unmarshal([]byte(x), &src) == nil {
			if src.Repo == "" {
				return T("Local source")
			}
			return src.Repo
		}
	case k == "sources/order" || strings.HasPrefix(k, "layout/order/"):
		var items []string
		if json.Unmarshal([]byte(x), &items) == nil && len(items) > 0 {
			if kind == "layout" {
				for i, item := range items {
					switch item {
					case "liked":
						items[i] = T("Liked songs")
					case "savedAlbums":
						items[i] = T("Saved albums")
					case "options":
						items[i] = T("More")
					default:
						items[i] = T(layoutNames[item])
					}
					if items[i] == "" {
						items[i] = T("Unavailable")
					}
				}
			}
			return strings.Join(items, " → ")
		}
	case strings.HasPrefix(k, "song/overrides/"):
		// 只取版本说明；不解码整首歌词，也不渲染歌词正文。
		var version struct {
			Instrumental bool
			Lyrics       struct{ Provider string }
			UpdatedAt    time.Time
		}
		if json.Unmarshal([]byte(x), &version) == nil {
			if version.Instrumental {
				return T("Instrumental")
			}
			name := version.Lyrics.Provider
			if name == "" {
				name = T("Selected lyrics")
			}
			if !version.UpdatedAt.IsZero() {
				name += " · " + version.UpdatedAt.Local().Format("2006-01-02 15:04:05")
			}
			return name
		}
	case k == "pref/lyricsOffsetMs" || strings.HasPrefix(k, "song/offsets/"):
		if value, err := strconv.Atoi(x); err == nil {
			return lyricOffsetLabel(value)
		}
	case k == "pref/playbackLayers" || strings.HasPrefix(k, "song/layers/"):
		var v lyricLayers
		if json.Unmarshal([]byte(x), &v) == nil {
			v = v.normalized()
			names := [3]string{T("Original lyrics"), T("Romanization"), T("Translation")}
			var parts []string
			for _, n := range v.Order {
				s := Tf("%s: size %d%%, opacity %d%%", names[n], v.Scale[n], v.Alpha[n])
				if v.Hidden[n] {
					s += " (" + T("Hidden") + ")"
				}
				parts = append(parts, s)
			}
			return strings.Join(parts, " · ")
		}
	case k == "pref/globalShortcuts":
		var cfg shortcutConfig
		if json.Unmarshal([]byte(x), &cfg) == nil {
			parts := []string{syncSwitch(cfg.Enabled)}
			for _, def := range shortcutDefaults {
				b := cfg.Bindings[def.id]
				label := T(def.label) + ": " + shortcutDisplay(b.Key)
				if !b.Enabled {
					label += " (" + T("Off") + ")"
				}
				parts = append(parts, label)
			}
			return strings.Join(parts, " · ")
		}
	case k == "pref/coverBackdropStyle":
		var v coverBackdropStyle
		if json.Unmarshal([]byte(x), &v) == nil {
			return Tf("Blur %g%% · Shade %g%%", v.Blur, v.Shade)
		}
	case k == "layout/sidebarWidth" || k == "layout/railWidth":
		if v, err := strconv.ParseFloat(x, 64); err == nil && v > 0 {
			return Tf("%g px", v)
		}
	case strings.HasSuffix(id, "Ms"):
		if v, err := strconv.Atoi(x); err == nil {
			return Tf("%d ms", v)
		}
	case x == "true" || x == "false":
		return syncSwitch(x == "true")
	default:
		var value string
		if json.Unmarshal([]byte(x), &value) == nil {
			return syncOption(id, value)
		}
	}
	return T("Default")
}

func syncSwitch(on bool) string {
	if on {
		return T("On")
	}
	return T("Off")
}

func syncOption(id, value string) string {
	switch id {
	case "accent":
		for _, v := range accentPresets {
			if value == v.id {
				return T(v.label)
			}
		}
	case "language":
		for _, v := range i18n.Languages {
			if value == v.Code {
				return v.Name
			}
		}
	case "quality", "downloadQuality":
		for _, v := range downloadQualityLevels {
			if value == v.level {
				return T(v.label)
			}
		}
	case "lyricsScript":
		for _, v := range lyricScripts {
			if value == v.id {
				return T(v.label)
			}
		}
	case "cardTemplate":
		for _, v := range cardTemplates {
			if value == v.id {
				return T(v.label)
			}
		}
	}
	if value == "" {
		switch id {
		case "start":
			return T("Home")
		case "cardPalette":
			return T("Follow Cover")
		case "cardFont":
			return T("Sans-serif")
		case "cardAlignment":
			return T("Center")
		case "cardTextSize":
			return T("Medium")
		}
		return T("Default")
	}
	if label := syncOptionNames[value]; label != "" {
		return T(label)
	}
	return T("Unavailable")
}

var syncOptionNames = map[string]string{
	"system": N("Follow System"), "light": N("Light"), "dark": N("Dark"), "on": N("On"), "off": N("Off"),
	"last": N("Last main page"), "recent": N("Recently Played"), "playing": N("Now Playing"), "wall": N("Cover wall"),
	"monochrome": N("Monochrome"), "serif": N("Serif"), "left": N("Left-aligned"), "small": N("Small"), "large": N("Large"),
}
