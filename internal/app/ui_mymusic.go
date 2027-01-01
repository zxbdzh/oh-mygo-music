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
		d.message = T("The playlist file is corrupt or incompatible. Overwriting is disabled.")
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
			return nil, errors.New(T("Could not save locally. Your original playlists are intact."))
		}
		return func() { d.store = next; d.reset(T("Saved locally. Changes have not synced to WebDAV yet.")) }, nil
	})
}

var mmChooseFile = func(a *app, save bool) (string, error) {
	filters := []mygo.FileFilter{{Name: "myMusic", Extensions: []string{"json"}}}
	if save {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: T("Export Online Playlists"), DefaultPath: "playlists" + mmSuffix, Filters: filters, CreateDirectories: true})
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Import Online Playlists"), Filters: filters})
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

// 完整写入后再创建最终文件，避免检查与保存之间出现的同名文件被替换。
func mmExportNew(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mymusic-*.tmp")
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err == nil {
		// FAT/exFAT 不支持硬链接。只允许同目录、不替换已有文件的移动。
		err = mmMoveNew(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func (a *app) mmFileAction(export []mmList) {
	d := &a.mobileLists
	a.mmRun(func() (func(), error) {
		path, err := mmChooseFile(a, export != nil)
		if err != nil {
			return nil, errors.New(T("Could not open the file picker"))
		}
		if path == "" {
			return nil, nil
		}
		if export != nil {
			if !strings.HasSuffix(strings.ToLower(path), mmSuffix) {
				path = strings.TrimSuffix(path, filepath.Ext(path)) + mmSuffix
			}
			b, err := mmEncode(export)
			if err != nil {
				return nil, err
			}
			if err := mmExportNew(path, b); errors.Is(err, os.ErrExist) {
				return nil, errors.New(T("This file already exists. Choose a new .mymusic.json filename."))
			} else if err != nil {
				return nil, errors.New(T("Export failed. Check file permissions."))
			}
			return func() { d.reset(Tf("Exported · %s", filepath.Base(path))) }, nil
		}
		b, err := mmReadFile(path)
		if err != nil {
			return nil, errors.New(T("Could not read the file or it exceeds 64 MB"))
		}
		lists, skipped, err := mmDecode(b)
		if err != nil {
			return nil, err
		}
		return func() {
			d.preview("import", lists)
			d.message = Tf("%s · Skipped %d local, duplicate or invalid tracks", filepath.Base(path), skipped)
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
			add(mmList{Name: Tf("%s · My Favorites", lib.name()), Kind: mmFavorites}, lib.likedList)
		} else if lib.can("liked") {
			missing++
		}
		for _, pl := range lib.mine {
			if pl.Fixed || !mmID(pl.ID) {
				continue
			}
			l := mmList{Name: pl.Name, Source: &mmSource{Provider: lib.id, ID: pl.ID}}
			row := lib.membership(pl.ID)
			if row != nil && row.Pending != nil {
				missing++
				continue
			}
			if row.complete() && row.hasTracks() && len(row.Tracks) == row.Total && pl.TrackCount <= row.Total {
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
		return func() { d.store = next; d.reset(T("Sync complete. Remote data verified. You can undo local changes.")) }, nil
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
	desc := Tf("%d songs", len(l.Tracks))
	if unavailable > 0 {
		desc += " · " + Tf("%d unavailable songs retained", unavailable)
	}
	if l.Source != nil {
		desc += " · " + Tf("Source · %s / %s", l.Source.Provider, l.Source.ID)
	} else if len(providers) > 0 {
		desc += " · " + strings.Join(providers, "、")
	}
	return desc
}

func (a *app) mobileListSettings(row settingsRow, block settingsBlock) {
	d, p := &a.mobileLists, a.pal
	if a.settingsQuery != "" {
		row(T("Online Playlist Transfer"), T("myMusic · Import, export, favorites and WebDAV"), func() {
			actionButton(T("Open Transfer")).OnClick(func() { a.open(route{page: pageSettings, id: "mobile-playlists"}) })
		})
		return
	}
	block(T("Online Playlist Transfer"), func() {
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
			line(T("Processing…"))
		} else if d.message != "" {
			line(d.message)
		}
		if d.broken {
			return
		}
		if d.focus != nil {
			l := *d.focus
			group(func() {
				button(T("Back to Playlists"), func() { d.focus = nil; d.confirm = "" })
				if d.mode == "" && l.Kind != mmFavorites {
					button(T("Delete Playlist"), func() { d.confirm = "list" })
				}
			})
			line(l.Name + " · " + a.mmDescription(l))
			if d.confirm == "list" {
				group(func() {
					button(T("Cancel"), func() { d.confirm = "" })
					button(T("Confirm Playlist Deletion"), func() { m := d.store.Current.copy(); m.remove(l, -1, mmNow()); a.mmSave(m) })
				})
			}
			start := d.page * 20
			end := min(start+20, len(l.Tracks))
			if len(l.Tracks) > 20 {
				group(func() {
					if start > 0 {
						button(T("Previous page"), func() { d.page-- })
					}
					line(fmt.Sprintf("%d–%d / %d", start+1, end, len(l.Tracks)))
					if end < len(l.Tracks) {
						button(T("Next page"), func() { d.page++ })
					}
				})
			}
			for i := start; i < end; i++ {
				t := l.Tracks[i]
				tr := a.mmPlayable(t)
				desc := t.Artist + " · " + t.Provider + " / " + t.ID
				if tr.Unavailable {
					desc += " · " + T("Unavailable, kept in playlist")
				}
				row(fmt.Sprintf("%d  %s", i+1, t.Title), desc, func() {
					group(func() {
						if !tr.Unavailable {
							button(T("Play"), func() {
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
								button(T("Confirm Removal"), func() { m := d.store.Current.copy(); m.remove(l, i, mmNow()); a.mmSave(m) })
							} else {
								button(T("Remove"), func() { d.confirm = t.key() })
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
			line(T("Share online songs between your phone and computer. These copies are separate from your streaming service playlists."))
			group(func() {
				main(T("Import File"), false, func() { a.mmFileAction(nil) })
				button(T("Export File"), func() { d.preview("export", d.store.Current.visible()) })
				button(T("From Services"), func() {
					lists, n := a.mmPlatform()
					d.preview("platform", lists)
					d.message = Tf("Only complete copies are shown. Load the %d missing or incomplete items on the service page first.", n)
				})
				button("WebDAV", func() { d.mode = "dav"; d.message = "" })
			})
			group(func() {
				button(T("New Playlist"), func() { d.mode = "new" })
				if d.store.Previous != nil {
					button(T("Undo Last Change"), func() { d.mode = "undo" })
				}
			})
			for _, l := range d.store.Current.visible() {
				row(l.Name, a.mmDescription(l), func() { button(TC("View", "playlist"), func() { view(l) }) })
			}
		case "undo":
			line(T("Restore playlists and favorites to their previous state on this device. Changes to the drive require confirmation at the next sync."))
			group(func() {
				button(T("Cancel"), cancel)
				main(T("Undo Locally"), false, func() { a.mmSave(d.store.rollback(mmNow())) })
			})
		case "new":
			field(T("Playlist Name"), T("Enter a name"), &d.name, false)
			group(func() {
				button(T("Cancel"), cancel)
				main(T("Create"), false, func() {
					name := strings.TrimSpace(d.name)
					if name == "" {
						d.message = T("Enter a playlist name")
						return
					}
					m := d.store.Current.copy()
					m.add(mmList{Name: name}, true, mmNow())
					a.mmSave(m)
				})
			})
		case "add":
			line(Tf("Add to a transfer playlist · %s", d.picks[0].list.Tracks[0].Title))
			button(T("Cancel"), cancel)
			for _, l := range d.store.Current.visible() {
				row(l.Name, a.mmDescription(l), func() {
					button(T("Add"), func() {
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
			title := T("Import Preview")
			if d.mode == "export" {
				title = T("Export Preview")
			}
			line(Tf("%s · %d of %d selected · .mymusic.json", title, len(selected), len(d.picks)))
			group(func() {
				button(T("Cancel"), cancel)
				button(T("Select All / Clear"), func() {
					all := len(selected) != len(d.picks)
					for i := range d.picks {
						d.picks[i].include = all
					}
				})
				if d.mode != "export" {
					main(T("Import Selected"), len(selected) == 0, func() {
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
					main(T("Export Selected"), len(selected) == 0, func() { a.mmFileAction(selected) })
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
						button(TC("View", "playlist"), func() { view(l) })
						if d.mode != "export" && merge {
							label := T("Merge by Name")
							if l.Kind == mmFavorites {
								label = T("Merge Favorites")
							}
							if v.separate {
								label = T("Create Separate")
							}
							button(label, func() { v.separate = !v.separate })
						}
						switchSetting(&v.include, "", refresh).Label(Tf("Select %d %s", i+1, l.Name)).Disabled(d.busy)
					})
				})
			}
		case "dav":
			if d.plan == nil {
				line(T("Manual sync for online playlist copies and favorites only. Use an existing folder. The password is only used for this connection."))
				field(T("Drive URL"), "https://example.com/dav/", &d.dav.cfg.Server, false)
				field(T("Directory"), "myMusic", &d.dav.cfg.Directory, false)
				field(T("Username"), "WebDAV", &d.dav.cfg.Username, false)
				field(T("Password"), T("Not stored"), &d.dav.pass, true)
				group(func() { button(T("Cancel"), cancel); main(T("Preview Sync"), false, func() { a.mmCloud(false) }) })
				line(T("mymusic-library.json is unencrypted. Identity data, credentials or incompatible fields prevent uploads."))
				return
			}
			plan := d.plan
			preview, err := d.store.compare(plan.Remote, d.choices)
			if err != nil {
				line(err.Error())
				button(T("Cancel"), cancel)
				return
			}
			blocked := !plan.Create && preview.needsWrite() && (plan.ReadOnly || !mmStrong(plan.Revision))
			if plan.ReadOnly {
				line(errMMReadOnly.Error())
			} else if plan.Create {
				line(T("Confirm to create mymusic-library.json in the existing folder"))
			} else if blocked {
				line(T("The drive did not provide a strong ETag. Uploads are disabled."))
			}
			line(Tf("Changes %d · Deletions %d · Conflicts %d", len(preview.Changes), len(preview.Deletes), len(plan.Conflicts)))
			group(func() {
				button(T("Cancel"), cancel)
				button(T("Preview Again"), func() { a.mmCloud(false) })
				main(T("Confirm sync"), blocked || len(d.choices) < len(plan.Conflicts), func() { a.mmCloud(true) })
			})
			for _, v := range plan.Conflicts {
				label := func(l mmList) string {
					if l.Deleted != "" {
						return Tf("%s (deleted)", l.Name)
					}
					return Tf("%s (%d songs)", l.Name, len(l.Tracks))
				}
				line(Tf("Local · %s   Drive · %s", label(v.Here), label(v.There)))
				group(func() {
					if v.Here.Deleted == "" {
						button(T("View Local"), func() { view(v.Here) })
					}
					if v.There.Deleted == "" {
						button(T("View Drive"), func() { view(v.There) })
					}
				})
				group(func() {
					for i, opt := range []string{"local", "remote", "merge"} {
						name := []string{T("Keep Local"), T("Keep Drive"), T("Merge Both")}[i]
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
