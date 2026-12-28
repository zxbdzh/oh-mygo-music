package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	ds "mygo-music/internal/devicesync"
	"mygo-music/internal/plugin"
)

type syncGroups struct{ SkipLayout, SkipSongs bool }

func (g syncGroups) includes(k string) bool {
	return !(g.SkipLayout && strings.HasPrefix(k, "layout/") || g.SkipSongs && strings.HasPrefix(k, "song/"))
}

func syncJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// 每个偏好、栏顺序、单曲字段单独比较。复用备份白名单，不遍历完整 settings。
func flattenBackup(b settingsBackup) ds.Values {
	out := ds.Values{}
	fields := func(prefix string, v any) {
		var m map[string]json.RawMessage
		_ = json.Unmarshal([]byte(syncJSON(v)), &m)
		for k, x := range m {
			out[prefix+k] = string(x)
		}
	}
	fields("pref/", b.Preferences)
	if l := b.Layout; l != nil {
		out["layout/start"] = syncJSON(l.Layout.Start)
		out["layout/sidebarWidth"] = syncJSON(l.SidebarWidth)
		out["layout/railWidth"] = syncJSON(l.RailWidth)
		fields("layout/order/", l.Layout.Order)
		fields("layout/hidden/", l.Layout.Hidden)
	}
	if s := b.Songs; s != nil {
		fields("song/layers/", s.Layers)
		fields("song/offsets/", s.Offsets)
		fields("song/originalChinese/", s.Chinese)
		fields("song/overrides/", s.Overrides)
	}
	return out
}

func syncBackup(v ds.Values, g syncGroups) (settingsBackup, error) {
	b := settingsBackup{Format: backupFormat, Preferences: &backupPreferences{}}
	if !g.SkipLayout {
		b.Layout = &backupLayout{}
	}
	if !g.SkipSongs {
		b.Songs = &backupSongs{}
	}
	fields := map[string]map[string]json.RawMessage{}
	for k, x := range v {
		if !g.includes(k) {
			continue
		}
		prefix, name, ok := strings.Cut(k, "/")
		if !ok || name == "" || x == "" || !json.Valid([]byte(x)) {
			return b, errInvalidBackup
		}
		switch prefix {
		case "pref":
		case "layout", "song":
			if sub, id, ok := strings.Cut(name, "/"); ok {
				prefix += "/" + sub
				name = id
			}
		case "source", "account", "enabled", "sources":
			continue
		default:
			return b, ds.ErrVersion
		}
		if fields[prefix] == nil {
			fields[prefix] = map[string]json.RawMessage{}
		}
		fields[prefix][name] = json.RawMessage(x)
	}
	decode := func(prefix string, dst any) bool {
		f := fields[prefix]
		if len(f) == 0 {
			return true
		}
		buf, err := json.Marshal(f)
		if err != nil {
			return false
		}
		d := json.NewDecoder(bytes.NewReader(buf))
		d.DisallowUnknownFields()
		return d.Decode(dst) == nil
	}
	if !decode("pref", b.Preferences) {
		return b, errInvalidBackup
	}
	if l := b.Layout; l != nil {
		tmp := struct {
			Start                   string
			SidebarWidth, RailWidth float64
		}{}
		if !decode("layout", &tmp) || !decode("layout/order", &l.Layout.Order) || !decode("layout/hidden", &l.Layout.Hidden) {
			return b, errInvalidBackup
		}
		l.Layout.Start, l.SidebarWidth, l.RailWidth = tmp.Start, tmp.SidebarWidth, tmp.RailWidth
	}
	if s := b.Songs; s != nil {
		if !decode("song/layers", &s.Layers) || !decode("song/offsets", &s.Offsets) || !decode("song/originalChinese", &s.Chinese) || !decode("song/overrides", &s.Overrides) {
			return b, errInvalidBackup
		}
	}
	if err := b.validate(); err != nil {
		return b, err
	}
	canonical := flattenBackup(b)
	for k, x := range canonical {
		if v[k] != x {
			return b, errInvalidBackup
		}
	}
	for k, x := range v {
		if g.includes(k) && (strings.HasPrefix(k, "pref/") || strings.HasPrefix(k, "layout/") || strings.HasPrefix(k, "song/")) && canonical[k] != x {
			return b, errInvalidBackup
		}
	}
	return b, nil
}

type syncProfile struct{ ID, Name string }
type syncSource struct{ Repo string }

func sourceOrigin(lib *library) string {
	if p := pluginOf(lib); p != nil {
		if o := p.Origin(); o != nil {
			if repo, err := plugin.ParseRepo(o.Repo); err == nil {
				return repo
			}
		}
	}
	return ""
}

func (a *app) deviceValues(g syncGroups) ds.Values {
	s := a.settings
	b := settingsBackup{Preferences: s.preferencesBackup()}
	if !g.SkipLayout {
		b.Layout = &backupLayout{s.Layout, s.SidebarWidth, s.RailWidth}
	}
	if !g.SkipSongs {
		b.Songs = a.songsBackup()
	}
	v := flattenBackup(b)
	order := slices.Clone(s.SourceOrder)
	for _, lib := range a.allLibs {
		if !slices.Contains(order, lib.id) {
			order = append(order, lib.id)
		}
		v["source/"+lib.id] = syncJSON(syncSource{sourceOrigin(lib)})
		v["enabled/"+lib.id] = syncJSON(!slices.Contains(s.DisabledPlugins, lib.id))
		if acc := lib.account; acc != nil && acc.ID != "" && !lib.accountFailed {
			v["account/music/"+lib.id] = syncJSON(syncProfile{acc.ID, acc.Name})
		}
	}
	v["sources/order"] = syncJSON(order)
	if a.mvCredential != "" && !a.mvFromPlugin && a.mvID > 0 {
		v["account/mv/bilibili"] = syncJSON(syncProfile{strconv.FormatInt(a.mvID, 10), a.mvAccount})
	}
	// 投稿只记录需重新扫码的平台；浏览器会话和上次检查结果均不恢复为登录。
	for platform, on := range s.UploadSignedIn {
		if on {
			v["account/upload/"+platform] = syncJSON(syncProfile{})
		}
	}
	return v
}

func validateSources(v ds.Values) error {
	for k, x := range v {
		kind, id, _ := strings.Cut(k, "/")
		switch kind {
		case "account":
			role, provider, ok := strings.Cut(id, "/")
			var profile syncProfile
			if !ok || provider == "" || !slices.Contains([]string{"music", "mv", "upload"}, role) || json.Unmarshal([]byte(x), &profile) != nil || syncJSON(profile) != x && x != "null" {
				return errInvalidBackup
			}
		case "source":
			var p syncSource
			if json.Unmarshal([]byte(x), &p) != nil || syncJSON(p) != x && x != "null" {
				return errInvalidBackup
			}
			if p.Repo != "" {
				if repo, err := plugin.ParseRepo(p.Repo); err != nil || repo != p.Repo {
					return errInvalidBackup
				}
			}
		case "enabled":
			if x != "true" && x != "false" {
				return errInvalidBackup
			}
		case "sources":
			var order []string
			if id != "order" || json.Unmarshal([]byte(x), &order) != nil || len(order) > 2048 {
				return errInvalidBackup
			}
			seen := map[string]bool{}
			for _, id := range order {
				if id == "" || seen[id] {
					return errInvalidBackup
				}
				seen[id] = true
			}
		default:
			continue
		}
		if len(id) > 512 || strings.ContainsAny(id, "\\\x00\r\n") {
			return errInvalidBackup
		}
	}
	return nil
}

// 同步的删除仅作用于白名单，普通文件导入仍沿用原来的增量恢复。
func (a *app) applyDeviceValues(v ds.Values, g syncGroups) error {
	b, err := syncBackup(v, g)
	if err != nil {
		return err
	}
	if err := validateSources(v); err != nil {
		return err
	}
	next := a.settings
	var removed []string
	if b.Songs != nil {
		old := a.songsBackup()
		next.SongLyricLayers = maps.Clone(next.SongLyricLayers)
		next.ChineseLyrics = maps.Clone(next.ChineseLyrics)
		next.SongLyricsOffsets = maps.Clone(next.SongLyricsOffsets)
		for k := range old.Layers {
			delete(next.SongLyricLayers, k)
		}
		for k := range old.Chinese {
			delete(next.ChineseLyrics, k)
		}
		for k := range old.Offsets {
			delete(next.SongLyricsOffsets, k)
		}
		for k := range old.Overrides {
			if _, ok := b.Songs.Overrides[k]; !ok {
				removed = append(removed, k)
			}
		}
	}
	next.DisabledPlugins = slices.Clone(next.DisabledPlugins)
	if order := v["sources/order"]; order != "" {
		next.SourceOrder = nil
		if err := json.Unmarshal([]byte(order), &next.SourceOrder); err != nil {
			return errInvalidBackup
		}
	}
	for _, lib := range a.allLibs {
		if v["source/"+lib.id] != syncJSON(syncSource{sourceOrigin(lib)}) {
			continue
		}
		on := v["enabled/"+lib.id]
		if on == "" {
			continue
		}
		if on == "false" && !slices.Contains(next.DisabledPlugins, lib.id) {
			if a.pl != nil && a.pl.Current() != nil && a.trackLib(a.pl.Current()) == lib {
				return errors.New(N("Switch tracks before disabling the active source."))
			}
			next.DisabledPlugins = append(next.DisabledPlugins, lib.id)
		} else if on == "true" {
			next.DisabledPlugins = slices.DeleteFunc(next.DisabledPlugins, func(id string) bool { return id == lib.id })
		}
	}
	changed := !slices.Equal(next.SourceOrder, a.settings.SourceOrder) || !slices.Equal(next.DisabledPlugins, a.settings.DisabledPlugins)
	if len(a.allLibs) > 0 && !slices.ContainsFunc(a.allLibs, func(l *library) bool { return !slices.Contains(next.DisabledPlugins, l.id) }) {
		return errors.New(N("Keep at least one available source."))
	}
	if err := a.applyBackup(b, true, next, removed); err != nil {
		return err
	}
	if changed {
		a.enabledChanged()
		if a.library != nil && a.libOf(a.library.id) == nil {
			a.leaveSource()
		}
	}
	return nil
}
