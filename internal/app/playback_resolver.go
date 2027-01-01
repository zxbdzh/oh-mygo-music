package app

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 只保留音源对本曲的答复，不把 URL、请求头或用户的期望档位当作实测音质。
type streamProbe struct {
	quality string
	bitrate int
}

type switchCandidate struct {
	group          *crossGroup
	track          music.Track
	same, verified bool
	probe          streamProbe
}

func (a *app) requestedQuality() string {
	if a.pl != nil && a.pl.Quality != nil {
		return a.pl.RequestedQuality()
	}
	return a.settings.Quality
}

func switchLibrary(lib *library) bool {
	return lib.id != local.ID && lib.can("stream") && lib.src.Info().Playback != music.PlaybackRemote && !canResumeBooks(lib)
}

func (a *app) findReplacement(fb player.PlaybackFeedback, onExhausted func()) bool {
	tr := a.pl.AudioTrack()
	if tr == nil || tr.Source == local.ID || strings.TrimSpace(tr.Name) == "" || !a.pl.CanSwitchSource(fb) {
		return false
	}
	return a.startSwitch(fb, onExhausted)
}

func (a *app) startSwitch(fb player.PlaybackFeedback, onExhausted func()) bool {
	auto := onExhausted != nil
	original, audio := *a.pl.Current(), *a.pl.AudioTrack()
	d := &playbackSwitchDialog{failure: fb, current: a.pl.Current(), position: a.pl.Position(), probes: make(map[[2]string]streamProbe)}
	d.search.query = strings.TrimSpace(audio.Name + " " + audio.ArtistNames())
	d.search.kind = music.SearchTracks
	for _, lib := range a.libs {
		back := lib.id == original.Source && original.Source != audio.Source && !a.pl.AudioRejected(original)
		if !switchLibrary(lib) || !lib.can("search") && !back || lib.id == audio.Source && !auto {
			continue
		}
		d.search.groups = append(d.search.groups, &crossGroup{lib: lib, epoch: lib.pageEpoch, page: paged{loading: true}})
	}
	if auto && len(d.search.groups) == 0 {
		return false
	}
	// 主动操作优先于后台恢复。旧的搜索和预读不能在手选之后接管。
	if a.autoSwitch != nil {
		a.autoSwitch.deadline.Stop()
		a.autoSwitch = nil
		a.pl.CancelSourceSwitch()
	}
	if auto {
		d.onExhausted = onExhausted
		a.autoSwitch = d
	} else {
		a.playbackSwitch = d
		bump(a.candidatesRev)
	}
	if len(d.search.groups) == 0 {
		return true
	}
	quality := a.pl.RequestedQuality()
	// 插件搜索不一定支持取消。到期只使用已返回的结果，慢来源不能卡住整轮恢复。
	d.deadline = time.AfterFunc(10*time.Second, func() {
		a.post(func() {
			if !a.switchActive(d) || d.search.settled() {
				return
			}
			for _, g := range d.search.groups {
				if g.page.loading {
					g.page.loading = false
					g.page.err = T("The search failed")
				}
			}
			a.switchUpdated(d)
		})
	})
	for _, g := range d.search.groups {
		search := g.lib.can("search")
		go func() {
			var res *music.SearchResult
			var err error
			if search {
				res, err = answered(g.lib.src.Search(d.search.query, music.SearchTracks, 0))
			}
			a.post(func() {
				if !a.switchActive(d) || !g.page.loading {
					return
				}
				if !a.libraryCurrent(g.lib, g.epoch) {
					g.page.loading = false
					g.page.err = T("The search failed")
					a.switchUpdated(d)
					return
				}
				if err == nil && res != nil {
					appendSearchPage(g.lib, &g.res, &g.page, res)
				}
				// 已知原曲 ID，无搜索能力或搜索失败仍可尝试切回；已失败条目照常排除。
				tracks := g.res.Tracks
				if original.Source == g.lib.id && original.Source != audio.Source {
					tracks = append([]music.Track{original}, tracks...)
				}
				seen := map[string]bool{}
				g.res.Tracks = nil
				var pending []music.Track
				for _, tr := range tracks {
					if tr.Source != g.lib.id || tr.ID == "" || tr.Unavailable || tr.Preview || tr.ShowID != "" || seen[tr.ID] || tr.Source == audio.Source && tr.ID == audio.ID || a.pl.AudioRejected(tr) {
						continue
					}
					seen[tr.ID] = true
					if sameRecording(audio, tr) && len(pending) < 3 {
						pending = append(pending, tr)
					} else {
						g.res.Tracks = append(g.res.Tracks, tr)
					}
				}
				if len(pending) == 0 {
					g.page.loading = false
					a.switchUpdated(d)
					return
				}
				go a.probeSwitch(d, g, pending, quality)
			})
		}()
	}
	return true
}

func (a *app) switchActive(d *playbackSwitchDialog) bool {
	return (a.playbackSwitch == d || a.autoSwitch == d) && a.playbackSwitchCurrent(d)
}

// 同一插件串行询问，避免同时占用多个取流请求。实际交接仍须 prepareSwitch 读到首帧。
func (a *app) probeSwitch(d *playbackSwitchDialog, g *crossGroup, tracks []music.Track, quality string) {
	tr := tracks[0]
	st, err := g.lib.src.Stream(tr.ID, quality)
	a.post(func() {
		if !a.switchActive(d) || !g.page.loading {
			return
		}
		if a.libraryCurrent(g.lib, g.epoch) {
			if err == nil && st != nil && strings.TrimSpace(st.URL) != "" && !st.IsPreview() {
				// 插件可能以 bit/s 或 kbit/s 上报，与播放详情统一成 kbit/s 再比较。
				rate := st.BitRate
				if rate >= 10000 {
					rate = (rate + 500) / 1000
				}
				d.probes[[2]string{tr.Source, tr.ID}] = streamProbe{playbackQualityLevel(st.Quality), max(0, rate)}
				g.res.Tracks = append(g.res.Tracks, tr)
			} else {
				a.pl.RejectCandidate(d.failure, tr)
			}
			if len(tracks) > 1 {
				go a.probeSwitch(d, g, tracks[1:], quality)
				return
			}
		}
		g.page.loading = false
		a.switchUpdated(d)
	})
}

func (a *app) switchUpdated(d *playbackSwitchDialog) {
	if d.search.settled() {
		d.deadline.Stop()
	}
	if a.playbackSwitch == d {
		bump(a.candidatesRev)
		return
	}
	if a.autoSwitch == d && d.search.settled() {
		a.tryReplacement(d)
	}
}

func (a *app) tryReplacement(d *playbackSwitchDialog) {
	if a.autoSwitch != d || !a.playbackSwitchCurrent(d) {
		return
	}
	choices := a.switchCandidates(d)
	for _, choice := range choices {
		if choice.same && choice.verified && a.pl.ResumeSource(d.failure, choice.track, func(error) { a.tryReplacement(d) }) {
			return
		}
	}
	a.autoSwitch = nil
	// 不确定版本和未核验结果只能由用户点选。全失败保留原错误和重试入口。
	if len(choices) > 0 {
		a.playbackSwitch = d
	}
	bump(a.candidatesRev)
	// 先结束本轮，避免登录或配置回调刷新界面后重复通知。
	notify := d.onExhausted
	d.onExhausted = nil
	notify()
}

func (a *app) switchCandidates(d *playbackSwitchDialog) []switchCandidate {
	if !a.playbackSwitchCurrent(d) {
		return nil
	}
	var choices []switchCandidate
	for _, g := range d.search.groups {
		if !a.libraryCurrent(g.lib, g.epoch) || !switchLibrary(g.lib) {
			continue
		}
		for _, tr := range g.res.Tracks {
			if tr.ID == "" || tr.Source != g.lib.id || tr.Unavailable || tr.Preview || a.pl.AudioRejected(tr) {
				continue
			}
			probe, ok := d.probes[[2]string{tr.Source, tr.ID}]
			choices = append(choices, switchCandidate{g, tr, sameRecording(*a.pl.AudioTrack(), tr), ok, probe})
		}
	}
	pref := a.settings.SourcePreference
	preferred := strings.TrimPrefix(pref, "source:")
	if pref == "" {
		preferred = a.pl.Current().Source
	}
	// 地址只证明取流请求成功，切换前还需解码。稳定优先参考最近请求故障，同分沿用侧栏顺序。
	slices.SortStableFunc(choices, func(x, y switchCandidate) int {
		if x.verified != y.verified {
			if x.verified {
				return -1
			}
			return 1
		}
		if x.same != y.same {
			if x.same {
				return -1
			}
			return 1
		}
		switch pref {
		case "stable":
			badX, badY := x.group.lib.health.failure.category != "", y.group.lib.health.failure.category != ""
			if badX != badY {
				if badX {
					return 1
				}
				return -1
			}
			return 0
		case "quality":
		default:
			if x.track.Source != y.track.Source {
				if x.track.Source == preferred {
					return -1
				}
				if y.track.Source == preferred {
					return 1
				}
			}
		}
		return cmp.Or(cmp.Compare(slices.Index(music.Qualities, y.probe.quality), slices.Index(music.Qualities, x.probe.quality)), cmp.Compare(y.probe.bitrate, x.probe.bitrate))
	})
	return choices
}
