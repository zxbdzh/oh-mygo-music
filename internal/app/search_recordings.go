package app

import (
	"slices"
	"strings"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func searchRecordingCandidate(tr music.Track) bool {
	if tr.Source == "" || tr.Source == local.ID || tr.ID == "" || tr.ShowID != "" {
		return false
	}
	title := strings.TrimSpace(tr.Name)
	if title == "" || tr.Duration <= 0 || versionMarker.MatchString(title) || versionMarker.MatchString(tr.Album.Name) {
		return false
	}
	for _, text := range []string{strings.ToLower(title), strings.ToLower(tr.Album.Name)} {
		for _, marker := range []string{"\u91cd\u5236", "\u91cd\u88fd", "\u91cd\u5f55", "\u91cd\u9304", "\u73fe\u5834", "karaoke", "off vocal", "remaster"} {
			if strings.Contains(text, marker) {
				return false
			}
		}
	}
	for _, ar := range tr.Artists {
		switch strings.ToLower(strings.TrimSpace(ar.Name)) {
		case "", "unknown", "unknown artist", "various artists", "\u672a\u77e5\u6b4c\u624b", "\u672a\u77e5\u827a\u672f\u5bb6", "\u7fa4\u661f":
			return false
		}
	}
	return len(tr.Artists) > 0
}

// 同一来源有两个候选都能对上时，不让先返回或排在前面的版本抢先配对。
func ambiguousRecording(tr music.Track, candidates []*music.Track) bool {
	seen := map[string]string{}
	for _, other := range candidates {
		if tr.Source == other.Source || !sameRecording(tr, *other) {
			continue
		}
		if id := seen[other.Source]; id != "" && id != other.ID {
			return true
		}
		seen[other.Source] = other.ID
	}
	return false
}

// 逐个核对组内成员，避免用中间时长串起相差超过 5 秒的两首歌。
func matchesSearchRecording(group []music.Track, tr music.Track) bool {
	for _, other := range group {
		if tr.Source == other.Source || !sameRecording(tr, other) {
			return false
		}
	}
	return true
}

// 只在结果或修正改变时重算。按原来源和页内顺序取首个位置，回包先后不影响最终队列。
func (a *app) groupRecordings(cs *crossSearch) {
	manual := map[string]int{}
	for i, keys := range a.settings.SearchRecordings {
		for _, key := range keys {
			manual[key] = i
		}
	}
	type result struct {
		track      *music.Track
		key, title string
	}
	var results []result
	seen := map[string]bool{}
	candidates := map[string][]*music.Track{}
	for _, g := range cs.groups {
		for i := range g.res.Tracks {
			tr := &g.res.Tracks[i]
			item := result{track: tr, key: a.trackSelectionKey(tr)}
			if tr.Source != local.ID && tr.ID != "" && seen[item.key] {
				continue
			}
			seen[item.key] = true
			if _, fixed := manual[item.key]; !fixed && searchRecordingCandidate(*tr) {
				item.title = strings.ToLower(strings.TrimSpace(tr.Name))
				candidates[item.title] = append(candidates[item.title], tr)
			}
			results = append(results, item)
		}
	}
	var rows [][]music.Track
	fixed := map[int]int{}
	titles := map[string][]int{}
	for _, item := range results {
		tr, title := *item.track, item.title
		at := len(rows)
		if id, ok := manual[item.key]; ok && tr.Source != local.ID && tr.ShowID == "" && tr.ID != "" {
			if pos, found := fixed[id]; found {
				at = pos
			} else {
				fixed[id] = at
			}
		} else if title != "" && !ambiguousRecording(tr, candidates[title]) {
			for _, pos := range titles[title] {
				if matchesSearchRecording(rows[pos], tr) {
					// 同时命中多行时不猜版本。
					if at != len(rows) {
						at = len(rows)
						break
					}
					at = pos
				}
			}
			if at == len(rows) {
				titles[title] = append(titles[title], at)
			}
		}
		if at == len(rows) {
			rows = append(rows, nil)
		}
		rows[at] = append(rows[at], tr)
	}
	cs.tracks = make([]music.Track, 0, len(rows))
	cs.versions = make(map[string][]music.Track)
	expanded := ""
	for _, row := range rows {
		lead := row[0]
		// 已点选的版本保持原身份；其它行优先用音源未标为不可用的版本。
		for _, tr := range row {
			if lead.Unavailable && !tr.Unavailable {
				lead = tr
			}
			if cs.filter == "" && a.route.page == pageSearch && a.settings.SearchAll && a.route.query == cs.query &&
				(a.isTrackSelected(&tr) || sameTrack(cs.focused, &tr) && !tr.Unavailable) {
				lead = tr
				break
			}
		}
		cs.tracks = append(cs.tracks, lead)
		if len(row) > 1 {
			key := a.trackSelectionKey(&lead)
			cs.versions[key] = row
			for _, tr := range row {
				if a.trackSelectionKey(&tr) == cs.expanded {
					expanded = key
				}
			}
		}
	}
	cs.expanded = expanded
}

// 先前手动合并的版本即使这次未返回也要保留。拆分仅移出指定版本。
func (a *app) correctRecording(cs *crossSearch, tracks []music.Track, split bool) {
	if a.cross != cs || cs.filter != "" || len(tracks) == 0 {
		return
	}
	var keys []string
	for _, tr := range tracks {
		key := a.trackSelectionKey(&tr)
		if versions := cs.versions[key]; !split && len(versions) > 0 {
			for _, v := range versions {
				keys = append(keys, a.trackSelectionKey(&v))
			}
		} else {
			keys = append(keys, key)
		}
	}
	var updated [][]string
	for _, prior := range a.settings.SearchRecordings {
		var rest []string
		for _, key := range prior {
			if !slices.Contains(keys, key) {
				rest = append(rest, key)
			}
		}
		switch {
		case len(rest) == len(prior):
			updated = append(updated, prior)
		case !split:
			keys = append(keys, rest...)
		case len(rest) > 1:
			updated = append(updated, rest)
		}
	}
	old := a.settings.SearchRecordings
	a.settings.SearchRecordings = append(updated, keys)
	if err := a.settings.save(); err != nil {
		a.settings.SearchRecordings = old
		a.say(T("Could not save recording changes"))
		return
	}
	a.exitTrackSelect()
	cs.expanded = ""
	a.groupRecordings(cs)
	bump(a.pageRev)
}
