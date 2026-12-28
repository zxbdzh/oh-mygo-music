package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
)

const backupFormat = "oh-mygo-music/settings/v1"
const maxBackupBytes = 32 << 20

var errInvalidBackup = errors.New("invalid settings backup")

// 不序列化整个 settings。新增的密钥、路径、账号、历史和授权默认不会进入备份。
type backupPreferences struct {
	Language                string             `json:"language"`
	Appearance              string             `json:"appearance"`
	Accent                  string             `json:"accent"`
	AccentFollowsCover      bool               `json:"accentFollowsCover"`
	Glass                   string             `json:"glass"`
	ReduceMotion            bool               `json:"reduceMotion"`
	CoverBackdrop           bool               `json:"coverBackdrop"`
	CoverBackdropStyle      coverBackdropStyle `json:"coverBackdropStyle"`
	GrowFromCover           bool               `json:"growFromCover"`
	Smoke                   bool               `json:"smoke"`
	Fog                     bool               `json:"fog"`
	Quality                 string             `json:"quality"`
	Normalize               bool               `json:"normalize"`
	CrossfadeEnabled        bool               `json:"crossfadeEnabled"`
	CrossfadeDurationMs     int                `json:"crossfadeDurationMs"`
	AutoMixEnabled          bool               `json:"autoMixEnabled"`
	PlaybackFadeEnabled     bool               `json:"playbackFadeEnabled"`
	PauseFadeOutMs          int                `json:"pauseFadeOutMs"`
	PlayFadeInMs            int                `json:"playFadeInMs"`
	AutoMatchLyrics         bool               `json:"autoMatchLyrics"`
	HidePlaybackTranslation bool               `json:"hidePlaybackTranslation"`
	HideRomanization        bool               `json:"hideRomanization"`
	PlaybackLayers          lyricLayers        `json:"playbackLayers"`
	LyricsScript            string             `json:"lyricsScript"`
	LyricsOffsetMs          int                `json:"lyricsOffsetMs"`
	HotComments             bool               `json:"hotComments"`
	CardTemplate            string             `json:"cardTemplate"`
	CardSquare              bool               `json:"cardSquare"`
	CardPalette             string             `json:"cardPalette"`
	CardFont                string             `json:"cardFont"`
	CardAlignment           string             `json:"cardAlignment"`
	CardTextSize            string             `json:"cardTextSize"`
	HideCardTranslation     bool               `json:"hideCardTranslation"`
	DownloadQuality         string             `json:"downloadQuality"`
	DownloadLyrics          bool               `json:"downloadLyrics"`
	DownloadCoverOff        bool               `json:"downloadCoverOff"`
	PromptDownload          bool               `json:"promptDownload"`
	Shortcuts               shortcutConfig     `json:"globalShortcuts"`
}

type backupLayout struct {
	Layout       desktopLayout `json:"layout"`
	SidebarWidth float64       `json:"sidebarWidth"`
	RailWidth    float64       `json:"railWidth"`
}

type backupSongs struct {
	Layers    map[string]lyricLayers         `json:"layers,omitempty"`
	Chinese   map[string]bool                `json:"originalChinese,omitempty"`
	Offsets   map[string]int                 `json:"offsets,omitempty"`
	Overrides betterlyrics.PortableOverrides `json:"overrides,omitempty"`
}

type settingsBackup struct {
	Format      string             `json:"format"`
	Preferences *backupPreferences `json:"preferences,omitempty"`
	Layout      *backupLayout      `json:"layout,omitempty"`
	Songs       *backupSongs       `json:"songs,omitempty"`
}

func (s settings) preferencesBackup() *backupPreferences {
	return &backupPreferences{
		Language:                s.Language,
		Appearance:              s.Appearance,
		Accent:                  s.Accent,
		AccentFollowsCover:      s.AccentFollowsCover,
		Glass:                   s.Glass,
		ReduceMotion:            s.ReduceMotion,
		CoverBackdrop:           s.CoverBackdrop,
		CoverBackdropStyle:      s.CoverBackdropStyle,
		GrowFromCover:           s.GrowFromCover,
		Smoke:                   s.Smoke,
		Fog:                     s.Fog,
		Quality:                 s.Quality,
		Normalize:               s.Normalize,
		CrossfadeEnabled:        s.CrossfadeEnabled,
		CrossfadeDurationMs:     s.CrossfadeDurationMs,
		AutoMixEnabled:          s.AutoMixEnabled,
		PlaybackFadeEnabled:     s.PlaybackFadeEnabled,
		PauseFadeOutMs:          s.PauseFadeOutMs,
		PlayFadeInMs:            s.PlayFadeInMs,
		AutoMatchLyrics:         s.AutoMatchLyrics,
		HidePlaybackTranslation: s.HidePlaybackTranslation,
		HideRomanization:        s.HideRomanization,
		PlaybackLayers:          s.PlaybackLayers,
		LyricsScript:            s.LyricsScript,
		LyricsOffsetMs:          s.LyricsOffsetMs,
		HotComments:             s.HotComments,
		CardTemplate:            s.CardTemplate,
		CardSquare:              s.CardSquare,
		CardPalette:             s.CardPalette,
		CardFont:                s.CardFont,
		CardAlignment:           s.CardAlignment,
		CardTextSize:            s.CardTextSize,
		HideCardTranslation:     s.HideCardTranslation,
		DownloadQuality:         s.DownloadQuality,
		DownloadLyrics:          s.DownloadLyrics,
		DownloadCoverOff:        s.DownloadCoverOff,
		PromptDownload:          s.PromptDownload,
		Shortcuts:               completeShortcuts(s.Shortcuts),
	}
}

// 校准时间按版本保存；统计受影响歌曲时将同一首的录音版本合在一起。
func portableSong(key string, timing bool) string {
	source, id, _ := strings.Cut(key, "\x00")
	if timing {
		var parts []string
		if json.Unmarshal([]byte(key), &parts) != nil || len(parts) < 2 || len(parts) > 3 {
			return ""
		}
		if len(parts) == 3 && strings.ContainsAny(parts[2], "/\\\x00") {
			return ""
		}
		canonical, _ := json.Marshal(parts)
		if key != string(canonical) {
			return ""
		}
		source, id = parts[0], parts[1]
	}
	if source == "" || source == local.ID || id == "" || strings.ContainsAny(source+id, "/\\\x00") {
		return ""
	}
	return source + "\x00" + id
}

func (a *app) songsBackup() *backupSongs {
	s := a.settings
	out := &backupSongs{maps.Clone(s.SongLyricLayers), maps.Clone(s.ChineseLyrics), maps.Clone(s.SongLyricsOffsets), a.betterLyricsOverrides.Portable()}
	maps.DeleteFunc(out.Layers, func(k string, _ lyricLayers) bool { return portableSong(k, false) == "" })
	maps.DeleteFunc(out.Chinese, func(k string, _ bool) bool { return portableSong(k, false) == "" })
	maps.DeleteFunc(out.Offsets, func(k string, _ int) bool { return portableSong(k, true) == "" })
	for k := range out.Overrides {
		if portableSong(k, false) == "" {
			delete(out.Overrides, k)
		}
	}
	return out
}

func (b settingsBackup) validate() error {
	if b.Format != backupFormat || b.Preferences == nil && b.Layout == nil && b.Songs == nil {
		return errInvalidBackup
	}
	if p := b.Preferences; p != nil {
		if !slices.Contains([]string{i18n.System, i18n.English, i18n.Chinese}, p.Language) ||
			!slices.Contains([]string{"system", "dark", "light"}, p.Appearance) ||
			!slices.Contains([]string{"standard", "high", "lossless"}, p.Quality) ||
			!slices.Contains([]string{"", "system", "on", "off"}, p.Glass) ||
			p.LyricsOffsetMs < -lyricOffsetLimit || p.LyricsOffsetMs > lyricOffsetLimit ||
			p.CoverBackdropStyle.Blur < 0 || p.CoverBackdropStyle.Blur > 100 || p.CoverBackdropStyle.Shade < 0 || p.CoverBackdropStyle.Shade > 100 ||
			len(p.Shortcuts.Bindings) != len(shortcutDefaults) {
			return errInvalidBackup
		}
		if _, err := validateShortcuts(p.Shortcuts); err != nil {
			return errInvalidBackup
		}
	}
	if l := b.Layout; l != nil {
		if !slices.Contains([]string{"", "last", "recent", "playing", "wall"}, l.Layout.Start) ||
			l.SidebarWidth < 0 || l.SidebarWidth > sidebarMaxWidth || l.RailWidth < 0 || l.RailWidth > railMaxWidth {
			return errInvalidBackup
		}
		for group, order := range l.Layout.Order {
			if layoutGroups[group] == nil || !slices.Equal(order, l.Layout.order(group)) {
				return errInvalidBackup
			}
		}
		for k := range l.Layout.Hidden {
			if layoutNames[k] == "" || k == "options" {
				return errInvalidBackup
			}
		}
	}
	if songs := b.Songs; songs != nil {
		for k := range songs.Layers {
			if portableSong(k, false) == "" {
				return errInvalidBackup
			}
		}
		for k := range songs.Chinese {
			if portableSong(k, false) == "" {
				return errInvalidBackup
			}
		}
		for k, v := range songs.Offsets {
			if portableSong(k, true) == "" || v < -lyricOffsetLimit || v > lyricOffsetLimit {
				return errInvalidBackup
			}
		}
		for k := range songs.Overrides {
			if portableSong(k, false) == "" {
				return errInvalidBackup
			}
		}
		if !songs.Overrides.Valid() {
			return errInvalidBackup
		}
	}
	return nil
}

func readSettingsBackup(path string) (*settingsBackup, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBackupBytes+1))
	if err != nil || len(data) > maxBackupBytes {
		return nil, errInvalidBackup
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var b settingsBackup
	if decoder.Decode(&b) != nil || decoder.Decode(new(any)) != io.EOF || b.validate() != nil {
		return nil, errInvalidBackup
	}
	return &b, nil
}

func (b settingsBackup) write(path string) error {
	if err := b.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil || len(data) > maxBackupBytes {
		return errInvalidBackup
	}
	return atomicWrite(path, data)
}

func (songs backupSongs) counts(current *backupSongs) (added, conflicts int) {
	changes := map[string]bool{}
	record := func(k string, exists, different bool) {
		if exists && !different {
			return
		}
		changes[k] = changes[k] || exists
	}
	for k, v := range songs.Layers {
		old, ok := current.Layers[k]
		record(k, ok, old != v)
	}
	for k, v := range songs.Chinese {
		old, ok := current.Chinese[k]
		record(k, ok, old != v)
	}
	for k, v := range songs.Offsets {
		old, ok := current.Offsets[k]
		record(portableSong(k, true), ok, old != v)
	}
	for k, v := range songs.Overrides {
		old, ok := current.Overrides[k]
		record(k, ok, old.Instrumental != v.Instrumental || !reflect.DeepEqual(old.Lyrics, v.Lyrics))
	}
	for _, conflict := range changes {
		if conflict {
			conflicts++
		} else {
			added++
		}
	}
	return
}

func mergeSongSettings[T any](current, incoming map[string]T, replace bool) map[string]T {
	if len(incoming) == 0 {
		return current
	}
	next := make(map[string]T, len(current)+len(incoming))
	maps.Copy(next, current)
	for k, v := range incoming {
		if _, exists := current[k]; !exists || replace {
			next[k] = v
		}
	}
	return next
}

// 从确认时的设置合并，预览期间修改的其它分组和设备配置不回退。
func (a *app) restoreBackup(b settingsBackup, replace bool) error {
	return a.applyBackup(b, replace, a.settings, nil)
}

func (a *app) applyBackup(b settingsBackup, replace bool, next settings, removed []string) error {
	if p := b.Preferences; p != nil {
		// 偏好字段与 settings 共用 JSON 名，显式 false 和零值也须覆盖。
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		next.Shortcuts = nil
		if err := json.Unmarshal(data, &next); err != nil {
			return err
		}
	}
	if l := b.Layout; l != nil {
		next.Layout, next.SidebarWidth, next.RailWidth = l.Layout, l.SidebarWidth, l.RailWidth
	}
	var overrides betterlyrics.PortableOverrides
	if songs := b.Songs; songs != nil {
		next.SongLyricLayers = mergeSongSettings(next.SongLyricLayers, songs.Layers, replace)
		next.ChineseLyrics = mergeSongSettings(next.ChineseLyrics, songs.Chinese, replace)
		next.SongLyricsOffsets = mergeSongSettings(next.SongLyricsOffsets, songs.Offsets, replace)
		overrides = songs.Overrides
	}
	save := func() error { return a.betterLyricsOverrides.SyncPortable(overrides, replace, removed, next.save) }
	var err error
	if b.Preferences != nil && a.globalShortcuts != nil && a.globalShortcuts.registrar != nil {
		err = a.globalShortcuts.apply(*next.Shortcuts, false, func(cfg shortcutConfig) error { next.Shortcuts = &cfg; return save() })
	} else {
		err = save()
	}
	if err != nil {
		return err
	}
	old := a.settings
	a.settings = next
	if b.Preferences != nil {
		if old.Normalize != next.Normalize {
			a.setPlayerVolume(a.volume)
		}
		if old.Language != next.Language {
			a.setLanguage(next.Language)
		} else {
			next.applyGlass()
			if a.win != nil {
				next.applyAppearance()
			}
		}
	}
	if b.Preferences != nil || b.Songs != nil {
		bump(a.ps.lyricsRev)
		bump(ensureSignal(&a.lyricBatch.rev))
		if a.pl != nil && a.pl.Current() != nil && (len(overrides)+len(removed) > 0 || old.AutoMatchLyrics != next.AutoMatchLyrics) {
			a.reloadMatchedLyrics()
		}
	}
	bump(a.settingsRev)
	bump(a.widthRev)
	bump(a.pageRev)
	return nil
}
