package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
)

type mmPick struct {
	list              mmList
	include, separate bool
}

type mmState struct {
	store                              mmStore
	path, mode, message, name, confirm string
	busy, broken                       bool
	picks                              []mmPick
	focus                              *mmList
	page                               int
	dav                                mmDAV
	plan                               *mmPlan
	choices                            map[string]string
}

func (a *app) loadMobileLists(path string) {
	d := &a.mobileLists
	d.path = path
	b, err := mmReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	var state mmStore
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err != nil || !json.Valid(b) || dec.Decode(&state) != nil || state.Version != 1 || !state.Current.wire().valid() || state.Previous != nil && !state.Previous.wire().valid() || state.Base != nil && (!state.Base.valid() || state.Binding == "") {
		d.broken = true
		d.message = "互通歌单文件损坏或版本不兼容，已禁止覆盖"
		return
	}
	d.store = state
}

func (d *mmState) reset(message string) {
	*d = mmState{store: d.store, path: d.path, message: message, broken: d.broken}
}

// 离开连接页或开始搜索时丢弃密码和预览。已确认的后台写入仍须完成核对。
func (d *mmState) leaveDAV() {
	if d.mode == "dav" {
		d.dav.pass = ""
		d.plan, d.focus, d.choices = nil, nil, nil
	}
}

func (a *app) mmRun(work func() (func(), error)) {
	d := &a.mobileLists
	if d.busy || d.broken {
		return
	}
	d.busy = true
	d.message = ""
	bump(a.settingsRev)
	go func() {
		finish, err := work()
		a.post(func() {
			d.busy = false
			if err != nil {
				d.message = err.Error()
				if d.mode == "dav" {
					// 请求结果未知时旧预览和旧 ETag 不再可提交。
					d.plan, d.choices = nil, nil
				}
			} else if finish != nil {
				finish()
			}
			bump(a.settingsRev)
		})
	}()
}

func (a *app) mmSave(current mmLibrary) {
	d := &a.mobileLists
	next, path := d.store.changed(current), d.path
	a.mmRun(func() (func(), error) {
		b, err := next.encode()
		if err != nil {
			return nil, err
		}
		if path == "" || atomicWrite(path, b) != nil {
			return nil, errors.New("本机保存失败，原歌单已保留")
		}
		return func() { d.store = next; d.reset("已保存到本机，尚未同步到 WebDAV") }, nil
	})
}

var mmChooseFile = func(a *app, save bool) (string, error) {
	filters := []mygo.FileFilter{{Name: "myMusic", Extensions: []string{"json"}}}
	if save {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出在线歌单", DefaultPath: "playlists" + mmSuffix, Filters: filters, CreateDirectories: true})
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "导入在线歌单", Filters: filters})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (d *mmState) preview(mode string, lists []mmList) {
	d.reset("")
	d.mode = mode
	for _, l := range lists {
		d.picks = append(d.picks, mmPick{list: l, include: len(l.Tracks) > 0})
	}
}

func (a *app) mmFileAction(export []mmList) {
	d := &a.mobileLists
	a.mmRun(func() (func(), error) {
		path, err := mmChooseFile(a, export != nil)
		if err != nil {
			return nil, errors.New("无法打开文件选择器")
		}
		if path == "" {
			return nil, nil
		}
		if export != nil {
			if !strings.HasSuffix(strings.ToLower(path), mmSuffix) {
				path = strings.TrimSuffix(path, filepath.Ext(path)) + mmSuffix
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					return nil, errors.New("目标已存在，请指定新的 .mymusic.json 文件名")
				}
			}
			b, err := mmEncode(export)
			if err != nil {
				return nil, err
			}
			if atomicWrite(path, b) != nil {
				return nil, errors.New("导出失败，请检查文件权限")
			}
			return func() { d.reset("已导出 · " + filepath.Base(path)) }, nil
		}
		b, err := mmReadFile(path)
		if err != nil {
			return nil, errors.New("文件无法读取或超过 64 MB")
		}
		lists, skipped, err := mmDecode(b)
		if err != nil {
			return nil, err
		}
		return func() {
			d.preview("import", lists)
			d.message = fmt.Sprintf("%s · 跳过本地、重复或无效条目 %d 首", filepath.Base(path), skipped)
		}, nil
	})
}

// 只取已确认账号完整载入的在线副本。分页中、过期及来源不明的数据不冒充完整歌单。
func (a *app) mmPlatform() ([]mmList, int) {
	var out []mmList
	missing := 0
	for _, lib := range a.libs {
		if !mmOnline(lib.id) || lib.signedOut() || lib.accountUnknown() || lib.accountFailed {
			continue
		}
		add := func(l mmList, tracks []music.Track) {
			for _, tr := range tracks {
				t := mmSong(lib.id, tr)
				if !t.valid() {
					missing++
					return
				}
				l.Tracks = append(l.Tracks, t)
			}
			out = append(out, l)
		}
		if lib.likedComplete() {
			add(mmList{Name: lib.name() + " · 我的收藏", Kind: mmFavorites}, lib.likedList)
		} else if lib.can("liked") {
			missing++
		}
		for _, pl := range lib.mine {
			if pl.Fixed || !mmID(pl.ID) {
				continue
			}
			l := mmList{Name: pl.Name, Source: &mmSource{Provider: lib.id, ID: pl.ID}}
			if row := lib.membership(pl.ID); row.complete() && row.hasTracks() && row.Pending == nil && len(row.Tracks) == row.Total && pl.TrackCount <= row.Total {
				add(l, row.Tracks)
			} else if p := lib.playlists[pl.ID]; p != nil && !lib.loadingPl[pl.ID] && !lib.freshPl[pl.ID] && lib.plErr[pl.ID] == "" && len(p.Tracks) > 0 && max(p.TrackCount, pl.TrackCount) == len(p.Tracks) {
				add(l, p.Tracks)
			} else {
				missing++
			}
		}
	}
	return out, missing
}

func (a *app) mmCloud(apply bool) {
	d := &a.mobileLists
	c, state, path, plan, choices := d.dav, d.store, d.path, d.plan, d.choices
	a.mmRun(func() (func(), error) {
		cfg, err := c.cfg.Normalize()
		if err != nil {
			return nil, err
		}
		c.cfg = cfg
		if !apply {
			p, err := c.preview(context.Background(), state)
			if err != nil {
				return nil, err
			}
			return func() {
				if d.dav.pass != "" {
					d.plan = &p
					d.choices = map[string]string{}
				}
			}, nil
		}
		next, err := c.apply(context.Background(), state, *plan, choices, path)
		if err != nil {
			return nil, err
		}
		return func() { d.store = next; d.reset("同步完成，已核对远端。可回退本机内容") }, nil
	})
}

func (a *app) mmDescription(l mmList) string {
	unavailable := 0
	var providers []string
	for _, t := range l.Tracks {
		if a.mmPlayable(t).Unavailable {
			unavailable++
		}
		if len(providers) < 4 && !slices.Contains(providers, t.Provider) {
			providers = append(providers, t.Provider)
		}
	}
	desc := fmt.Sprintf("%d 首", len(l.Tracks))
	if unavailable > 0 {
		desc += fmt.Sprintf(" · %d 首不可用，已保留", unavailable)
	}
	if l.Source != nil {
		desc += " · 来源 " + l.Source.Provider + " / " + l.Source.ID
	} else if len(providers) > 0 {
		desc += " · " + strings.Join(providers, "、")
	}
	return desc
}

func (a *app) mobileListSettings(row settingsRow, block settingsBlock) {
	d, p := &a.mobileLists, a.pal
	if a.settingsQuery != "" {
		row("在线歌单互通", "myMusic · 导入、导出、收藏和 WebDAV", func() {
			actionButton("打开互通").OnClick(func() { a.open(route{page: pageSettings, id: "mobile-playlists"}) })
		})
		return
	}
	block("在线歌单互通", func() {
		refresh := func() { bump(a.settingsRev) }
		line := func(v string) {
			ui.Text(v).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(p.muted), s.Margin(5, 0))
		}
		group := func(fn func()) { ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Margin(6, 0)).Children(fn) }
		button := func(label string, fn func()) {
			actionButton(label).Disabled(d.busy).OnClick(func() { fn(); refresh() })
		}
		main := func(label string, off bool, fn func()) {
			pillButton(nil, label, p.accent, p.onAccent).Disabled(d.busy || off).OnClick(func() { fn(); refresh() })
		}
		field := func(label, hint string, value *string, secret bool) {
			group(func() {
				ui.Text(label).Style(s.Width(70), s.FontSize(13), s.TextColor(p.muted))
				sig := ui.NewSignal(*value)
				ui.TextInput(sig).Password(secret).Placeholder(hint).Key(label).Label(label).Disabled(d.busy).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13)).OnChange(func() {
					*value = sig.Peek()
					if value == &d.dav.cfg.Server || value == &d.dav.cfg.Username {
						if d.dav.pass != "" {
							d.dav.pass = ""
							refresh()
						}
					}
				})
			})
		}
		cancel := func() { d.reset("") }
		if d.busy {
			line("正在处理…")
		} else if d.message != "" {
			line(d.message)
		}
		if d.broken {
			return
		}
		if d.focus != nil {
			l := *d.focus
			group(func() {
				button("返回歌单", func() { d.focus = nil; d.confirm = "" })
				if d.mode == "" && l.Kind != mmFavorites {
					button("删除歌单", func() { d.confirm = "list" })
				}
			})
			line(l.Name + " · " + a.mmDescription(l))
			if d.confirm == "list" {
				group(func() {
					button("取消", func() { d.confirm = "" })
					button("确认删除互通歌单", func() { m := d.store.Current.copy(); m.remove(l, -1, mmNow()); a.mmSave(m) })
				})
			}
			start := d.page * 20
			end := min(start+20, len(l.Tracks))
			if len(l.Tracks) > 20 {
				group(func() {
					if start > 0 {
						button("上一页", func() { d.page-- })
					}
					line(fmt.Sprintf("%d–%d / %d", start+1, end, len(l.Tracks)))
					if end < len(l.Tracks) {
						button("下一页", func() { d.page++ })
					}
				})
			}
			for i := start; i < end; i++ {
				t := l.Tracks[i]
				tr := a.mmPlayable(t)
				desc := t.Artist + " · " + t.Provider + " / " + t.ID
				if tr.Unavailable {
					desc += " · 不可用，已保留"
				}
				row(fmt.Sprintf("%d  %s", i+1, t.Title), desc, func() {
					group(func() {
						if !tr.Unavailable {
							button("播放", func() {
								var queue []music.Track
								for _, v := range l.Tracks[i:] {
									if tr := a.mmPlayable(v); !tr.Unavailable {
										queue = append(queue, tr)
									}
								}
								a.playTrackFrom(l.Name, queue, 0)
							})
						}
						if d.mode == "" {
							if d.confirm == t.key() {
								button("确认移除", func() { m := d.store.Current.copy(); m.remove(l, i, mmNow()); a.mmSave(m) })
							} else {
								button("移除", func() { d.confirm = t.key() })
							}
						}
					})
				})
			}
			return
		}
		view := func(l mmList) { d.focus = &l; d.page = 0; d.confirm = "" }
		switch d.mode {
		case "":
			line("在手机和电脑间交换在线歌曲。互通副本独立保存，不会修改平台歌单。")
			group(func() {
				main("导入文件", false, func() { a.mmFileAction(nil) })
				button("导出文件", func() { d.preview("export", d.store.Current.visible()) })
				button("从平台选取", func() {
					lists, n := a.mmPlatform()
					d.preview("platform", lists)
					d.message = fmt.Sprintf("仅显示完整副本。%d 项未载入或不完整，请先在平台页加载", n)
				})
				button("WebDAV", func() { d.mode = "dav"; d.message = "" })
			})
			group(func() {
				button("新建歌单", func() { d.mode = "new" })
				if d.store.Previous != nil {
					button("回退上一步", func() { d.mode = "undo" })
				}
			})
			for _, l := range d.store.Current.visible() {
				row(l.Name, a.mmDescription(l), func() { button("查看", func() { view(l) }) })
			}
		case "undo":
			line("恢复上一次修改前的互通歌单和收藏。网盘不会立即更改，下次同步需重新确认。")
			group(func() {
				button("取消", cancel)
				main("确认本机回退", false, func() { a.mmSave(d.store.rollback(mmNow())) })
			})
		case "new":
			field("歌单名", "输入名称", &d.name, false)
			group(func() {
				button("取消", cancel)
				main("创建", false, func() {
					name := strings.TrimSpace(d.name)
					if name == "" {
						d.message = "请输入歌单名"
						return
					}
					m := d.store.Current.copy()
					m.add(mmList{Name: name}, true, mmNow())
					a.mmSave(m)
				})
			})
		case "add":
			line("添加到互通歌单 · " + d.picks[0].list.Tracks[0].Title)
			button("取消", cancel)
			for _, l := range d.store.Current.visible() {
				row(l.Name, a.mmDescription(l), func() {
					button("加入", func() {
						m := d.store.Current.copy()
						tr := d.picks[0].list.Tracks
						if l.Kind == mmFavorites {
							m.add(mmList{Kind: mmFavorites, Tracks: tr}, false, mmNow())
						} else {
							for i, old := range m.Lists {
								if old.ID == l.ID {
									m.Lists[i].Tracks = mmUnion(old.Tracks, tr, mmImportKey)
									m.Lists[i].Updated = mmNow()
								}
							}
						}
						a.mmSave(m)
					})
				})
			}
		case "import", "export", "platform":
			var selected []mmList
			for _, pick := range d.picks {
				if pick.include {
					selected = append(selected, pick.list)
				}
			}
			title := "导入预览"
			if d.mode == "export" {
				title = "导出预览"
			}
			line(fmt.Sprintf("%s · 已选 %d / %d 个 · .mymusic.json", title, len(selected), len(d.picks)))
			group(func() {
				button("取消", cancel)
				button("全选 / 清空", func() {
					all := len(selected) != len(d.picks)
					for i := range d.picks {
						d.picks[i].include = all
					}
				})
				if d.mode != "export" {
					main("导入所选", len(selected) == 0, func() {
						m := d.store.Current.copy()
						for _, v := range d.picks {
							if v.include {
								m.add(v.list, v.separate, mmNow())
							}
						}
						a.mmSave(m)
					})
				}
				if d.mode != "import" {
					main("导出所选", len(selected) == 0, func() { a.mmFileAction(selected) })
				}
			})
			names := map[string]bool{}
			for i := range d.picks {
				v := &d.picks[i]
				l := v.list
				key := mmNameKey(l.Name)
				merge := l.Kind == mmFavorites || d.store.Current.named(l.Name) >= 0 || names[key]
				if v.include && (l.Kind != mmFavorites || v.separate) {
					names[key] = true
				}
				row(l.Name, a.mmDescription(l), func() {
					group(func() {
						button("查看", func() { view(l) })
						if d.mode != "export" && merge {
							label := "同名合并"
							if l.Kind == mmFavorites {
								label = "合并收藏"
							}
							if v.separate {
								label = "另建歌单"
							}
							button(label, func() { v.separate = !v.separate })
						}
						switchSetting(&v.include, "", refresh).Label(fmt.Sprintf("选择 %d %s", i+1, l.Name)).Disabled(d.busy)
					})
				})
			}
		case "dav":
			if d.plan == nil {
				line("手动同步 · 仅互通歌单与收藏。使用已有目录，密码仅用于本次连接。")
				field("网盘地址", "https://example.com/dav/", &d.dav.cfg.Server, false)
				field("目录", "myMusic", &d.dav.cfg.Directory, false)
				field("用户名", "WebDAV", &d.dav.cfg.Username, false)
				field("密码", "不会保存", &d.dav.pass, true)
				group(func() { button("取消", cancel); main("预览同步", false, func() { a.mmCloud(false) }) })
				line("mymusic-library.json · 明文存放，含身份、凭据或不兼容字段时禁止写入。")
				return
			}
			plan := d.plan
			preview, err := d.store.compare(plan.Remote, d.choices)
			if err != nil {
				line(err.Error())
				button("取消", cancel)
				return
			}
			blocked := !plan.Create && preview.needsWrite() && (plan.ReadOnly || !mmStrong(plan.Revision))
			if plan.ReadOnly {
				line(errMMReadOnly.Error())
			} else if plan.Create {
				line("目标不存在，确认后将在已有目录新建 mymusic-library.json")
			} else if blocked {
				line("网盘未提供强 ETag，已禁止上传")
			}
			line(fmt.Sprintf("变更 %d 项 · 删除 %d 项 · 冲突 %d 项", len(preview.Changes), len(preview.Deletes), len(plan.Conflicts)))
			group(func() {
				button("取消", cancel)
				button("重新预览", func() { a.mmCloud(false) })
				main("确认同步", blocked || len(d.choices) < len(plan.Conflicts), func() { a.mmCloud(true) })
			})
			for _, v := range plan.Conflicts {
				label := func(l mmList) string {
					if l.Deleted != "" {
						return l.Name + "（已删除）"
					}
					return fmt.Sprintf("%s（%d 首）", l.Name, len(l.Tracks))
				}
				line("本机 " + label(v.Here) + " · 网盘 " + label(v.There))
				group(func() {
					if v.Here.Deleted == "" {
						button("查看本机", func() { view(v.Here) })
					}
					if v.There.Deleted == "" {
						button("查看网盘", func() { view(v.There) })
					}
				})
				group(func() {
					for i, opt := range []string{"local", "remote", "merge"} {
						name := []string{"保留本机", "保留网盘", "合并保留"}[i]
						if d.choices[v.Here.ID] == opt {
							name = "✓ " + name
						}
						button(name, func() { d.choices[v.Here.ID] = opt })
					}
				})
			}
			for _, change := range preview.Deletes {
				line(change)
			}
			for _, change := range preview.Changes {
				line(change)
			}
		}
	})
}
