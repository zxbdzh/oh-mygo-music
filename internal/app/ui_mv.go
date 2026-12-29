package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/mv"
)

// mvDialogState 是 MV 绑定面板的状态。搜索和写入绑定都在后台，
// 结果通过 post 回到主线程，避免网络请求卡住视图。
type mvDialogState struct {
	open       *ui.Signal[bool]
	rev        *ui.Signal[int]
	track      *music.Track
	query      string
	busy       bool
	searchErr  string
	bindErr    string
	hint       string
	candidates []mv.Candidate
	epoch      uint64
}

// mvSearchAllSources 同时搜两个源。一个源失败不影响另一个；都失败才报错，
// 这样网易云服务没开时仍能看到 B 站结果。
var mvSearchAllSources = func(ctx context.Context, query, cookie string) ([]mv.Candidate, error) {
	// 走 mvSourceFor：装了插件就用插件，没装时才是内置的 API 服务。
	sources := []mv.Source{
		mvSourceFor(mv.SourceNetease, "", mv.QualityOptions{}),
		mvSourceFor(mv.SourceBilibili, cookie, mv.QualityOptions{}),
	}
	type answer struct {
		candidates []mv.Candidate
		err        error
	}
	answers := make(chan answer, len(sources))
	for _, source := range sources {
		go func(s mv.Source) {
			found, err := s.Search(ctx, query)
			answers <- answer{found, err}
		}(source)
	}
	var found []mv.Candidate
	var firstErr error
	successes := 0
	for range sources {
		got := <-answers
		if got.err != nil {
			if firstErr == nil {
				firstErr = got.err
			}
			continue
		}
		successes++
		found = append(found, got.candidates...)
	}
	if successes == 0 {
		return nil, firstErr
	}
	return found, nil
}

// rankCandidates 按源分组、组内按匹配分排序。两个源的评分口径不同，
// 不能混在一起排；界面也按这个顺序插入组标题。
// 每源只留前 3 条：面板首屏要能同时看到两个组的来源，更多靠搜索词细化。
func (a *app) rankCandidates(found []mv.Candidate, tr music.Track) []mv.Candidate {
	duration := time.Duration(tr.Duration) * time.Millisecond
	out := make([]mv.Candidate, 0, len(found))
	for _, id := range a.mvSourceOrder() {
		group := make([]mv.Candidate, 0, len(found))
		for _, candidate := range found {
			if candidateSource(candidate) == id {
				group = append(group, candidate)
			}
		}
		out = append(out, mv.Rank(group, tr.Name, tr.ArtistNames(), duration, 3)...)
	}
	return out
}

// mvButton 在 MV 页提供一个入口，已有绑定时把操作收在同一菜单里。
func (a *app) mvButton(tr *music.Track, video bool) {
	c := ui.Current()
	if tr == nil || tr.ShowID != "" {
		return
	}
	a.ensureMVStore()
	var binding mv.Binding
	var bound bool
	if a.mvStore != nil {
		binding, bound = a.mvStore.CurrentBinding(tr.Source, tr.ID)
	}
	label := T("Choose MV")
	// 自动匹配两次搜索都没拿到结果时，把原因写在按钮上，免得以为功能没生效。
	if !bound && a.mvAutoRefused(tr) {
		label = T("No MV found · Choose")
	}
	accessLabel := label
	if bound {
		label = T("Manage MV")
		accessLabel = label
		if video {
			info := a.mv.streamInfo()
			if resolution := info.Resolution(); resolution > 0 {
				label = Tf("%dp", resolution)
				if info.FPS > 0 {
					label = Tf("%dp · %d fps", resolution, info.FPS)
				}
				accessLabel = Tf("Manage MV: %s", label)
			}
		}
	}
	button := pillButton(iconVideo, label, style.RGBA(8, 11, 16, 0.45), white.Alpha(0.9)).Key("mv-open").Style(style.Height(30)).Label(accessLabel).Tooltip(accessLabel)
	if !bound {
		button.OnClick(func() {
			a.openMVDialog(tr)
		})
		return
	}
	a.mvHint(button, func() string { return accessLabel })
	services := c
	button.Menu(func(menu *ui.Menu) {
		if binding.Auto {
			// 自动匹配的结果要能一眼认出来，免得以为是自己挑的。
			menu.Item(T("Auto-matched")).Disabled(true)
		}
		// 当前画面来自哪个源，换源和排查时都要能看见。
		menu.Item(Tf("Source: %s", T(mv.SourceLabel(binding.MVSource)))).Disabled(true)
		menu.Item(T("Change")).OnClick(func() {
			a.openMVDialog(tr)
		})
		menu.Item(T("Open source")).OnClick(func() {
			// 用绑定自己的源生成页面地址，换源后不会仍打开 B 站。
			services.OpenURL(mvSourceFor(binding.MVSource, "", mv.QualityOptions{}).PageURL(binding.VideoID))
		})
		menu.Item(T("Watch mode")).OnClick(func() {
			// 进入观看模式时先收起控件，画面保持干净；点击画面再唤出。
			a.closeNowPlayingDrawer()
			a.mv.watching, a.mv.controls = true, false
			bump(a.mvRev)
		})
		menu.Separator()
		menu.Item(Tf("Video offset: %+d ms", binding.OffsetMs)).Disabled(true)
		for _, offset := range []struct {
			label string
			delta int
		}{{"Delay video by 100 ms", -100}, {"Advance video by 100 ms", 100}} {
			menu.Item(T(offset.label)).OnClick(func() {
				if err := a.mvStore.ChangeOffset(tr.Source, tr.ID, binding.MVSource, offset.delta); err != nil {
					a.say(T("Couldn't save the MV."))
				} else {
					a.mv.forceSync = true
				}
			})
		}
		menu.Separator()
		menu.Item(T("Remove")).OnClick(func() {
			if err := a.mvStore.DeleteBinding(tr.Source, tr.ID, binding.MVSource); err != nil {
				a.say(T("Couldn't save the MV."))
			} else {
				a.closeMV()
			}
		})
		menu.Separator()
		menu.Item(T("Copy MV diagnostics")).OnClick(func() {
			if err := copyText(a.mvDiagnostics()); err != nil {
				a.say(T("Could not copy MV diagnostics"))
			} else {
				a.say(T("Copied MV diagnostics"))
			}
		})
	})
}

func (a *app) openMVDialog(tr *music.Track) {
	if tr == nil {
		return
	}
	query := strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
	track := *tr
	open := ensureSignal(&a.mvDialog.open)
	// 每次重开沿用请求序号，防止上一首歌的结果写进新弹窗。
	a.mvDialog = mvDialogState{open: open, track: &track, query: query, epoch: a.mvDialog.epoch + 1}
	a.ensureMVStore()
	if a.mvStore != nil && a.mvStore.HasOtherSourceBinding(track.Source, track.Name, track.ArtistNames()) {
		a.mvDialog.hint = T("Another source has an MV for this song.")
	}
	a.searchMV()
	open.Set(true)
}

func (a *app) searchMV() {
	d := &a.mvDialog
	query := strings.TrimSpace(d.query)
	if query == "" || d.track == nil {
		return
	}
	d.epoch++
	epoch := d.epoch
	d.busy, d.searchErr, d.bindErr = true, "", ""
	d.candidates = nil
	bump(d.rev)
	tr := *d.track
	cookie := a.mvCookie()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		found, err := mvSearchAllSources(ctx, query, cookie)
		if err != nil {
			a.post(func() { a.mvSearchDone(epoch, nil, err) })
			return
		}
		ranked := a.rankCandidates(found, tr)
		a.post(func() { a.mvSearchDone(epoch, ranked, nil) })
	}()
}

func (a *app) mvSearchDone(epoch uint64, candidates []mv.Candidate, err error) {
	d := &a.mvDialog
	if epoch != d.epoch {
		return
	}
	defer bump(d.rev)
	d.busy = false
	if err != nil {
		d.searchErr = T("Couldn't search for MVs.")
		return
	}
	d.candidates = candidates
}

func (a *app) bindMV(c mv.Candidate) {
	d := &a.mvDialog
	defer bump(d.rev)
	if d.track == nil {
		return
	}
	a.ensureMVStore()
	if a.mvStore == nil {
		d.bindErr = T("Couldn't save the MV.")
		return
	}
	err := a.mvStore.PutBinding(mv.Binding{
		Source:      d.track.Source,
		TrackID:     d.track.ID,
		MVSource:    candidateSource(c),
		TrackName:   d.track.Name,
		TrackArtist: d.track.ArtistNames(),
		VideoID:     c.VideoID,
		Title:       c.Title,
		Uploader:    c.Uploader,
		Thumbnail:   mvThumbnail(c.Thumbnail),
		DurationMs:  c.Duration.Milliseconds(),
	})
	if err != nil {
		d.bindErr = T("Couldn't save the MV.")
		return
	}
	ensureSignal(&d.open).Set(false)
	a.closeMV()
}

func (a *app) mvDialogView() {
	p := a.pal
	d := &a.mvDialog
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(func() float32 { return min(560, ui.Current().Size().Get().Width-32) }), style.Height(func() float32 { return min(560, ui.Current().Size().Get().Height-32) }), style.Padding(20), style.Radius(18), style.Gap(12), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		panel.Children(func() {
			// 内容列占满面板高度：候选列表靠 Grow(1) 取剩余空间，父列若由内容
			// 撑高，列表就会撑到面板外面且不被裁剪。
			ui.Column().Style(style.Gap(10), style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(T("MV Background")).Style(style.FontSize(17), style.FontWeight(700))
					ui.Spacer()
					if a.mvCredential != "" {
						label := T("Bilibili signed in.")
						if a.mvAccount != "" {
							label = Tf("Signed in as %s", a.mvAccount)
						}
						ui.Text(label).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true))
						pillButton(nil, a.mvSignOutLabel(), p.hover.Over(p.bg), p.text).Key("mv-login-out").OnClick(func() {
							a.signOutMV()
						})
					} else {
						pillButton(nil, T("Sign In"), p.hover.Over(p.bg), p.text).Key("mv-login-open").OnClick(func() {
							ensureSignal(&a.mvDialog.open).Set(false)
							a.openMVLogin()
						})
					}
				})
				if d.track != nil {
					ui.Text(Tf("Choose an MV for %s", d.track.Name)).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
				}
				if d.hint != "" {
					ui.Text(d.hint).Style(style.FontSize(12), style.TextColor(p.muted))
				}
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					a.filterField(p, 36).Style(style.Grow(1)).Children(func() {
						query := ui.NewSignal(d.query)
						in := filterInput(p, query, T("Song and artist"), func() { d.query = query.Peek() }, nil)
						in.OnSubmit(a.searchMV).Key("mv-query")
					})
					capsuleButton(iconSearch, T("Search"), p.accent, p.onAccent).Key("mv-search").OnClick(a.searchMV)
				})
				ui.DynamicOn(ensureSignal(&d.rev).Get, func(int) {
					if d.searchErr != "" {
						ui.Text(d.searchErr).Style(style.FontSize(12), style.TextColor(p.muted))
					}
					if d.bindErr != "" {
						ui.Text(d.bindErr).Style(style.FontSize(12), style.TextColor(p.muted))
					}
					ui.ScrollView().Key("mv-candidates").Style(style.Grow(1)).Children(func() {
						if d.busy {
							ui.Text(T("Searching…")).Style(style.FontSize(13), style.TextColor(p.muted))
							return
						}
						lastSource := mv.SourceID("")
						for i, candidate := range d.candidates {
							row := candidate
							source := candidateSource(row)
							if source != lastSource {
								// 分组标题：两个源的分数不能直接比较，分开显示避免混排误导。
								ui.Text(T(mv.SourceLabel(source))).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.Padding(6, 0))
								lastSource = source
							}
							item := ui.ButtonBase().Key(i).Style(style.Width(style.Fill), style.NoShrink(true), style.Direction(style.Vertical), style.Align(style.Start), style.Padding(10, 12), style.Radius(10), style.Gap(3)).FocusRing(false).Label(row.Title)
							item.Style(style.Hover(style.Background(p.hover.Over(p.bg))))
							item.Children(func() {
								ui.Text(row.Title).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
								if row.Uploader != "" {
									ui.Text(row.Uploader).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true))
								}
								if len(row.Reasons) > 0 {
									ui.Text(strings.Join(mvReasons(row.Reasons), " · ")).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true))
								}
							})
							item.OnClick(func() {
								a.bindMV(row)
							})
						}
						if !d.busy && len(d.candidates) == 0 && d.searchErr == "" {
							ui.Text(T("No MV found.")).Style(style.FontSize(13), style.TextColor(p.muted))
						}
					})
				})
				ui.Row().Style(style.Justify(style.End)).Children(func() {
					pillButton(nil, T("Close"), p.hover.Over(p.bg), p.text).Key("mv-close").OnClick(func() {
						ensureSignal(&d.open).Set(false)
					})
				})
			})
		})
	})

}

func mvReasons(reasons []string) []string {
	out := make([]string, len(reasons))
	for i, reason := range reasons {
		out[i] = T(reason)
	}
	return out
}
