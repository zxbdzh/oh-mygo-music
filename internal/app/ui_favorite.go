package app

import (
	"cmp"
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 不复用平台喜欢页，避免平台分页回包和本机收藏互相覆盖。
func (a *app) appFavoritesPage() {
	lib := a.library
	if !a.settings.FavoriteTargets[lib.id].AppOnly {
		a.centered(T("Only in this app"), func() { a.open(route{page: pageSettings, id: "favorites"}) })
		return
	}
	var tracks []music.Track
	for id, tr := range a.settings.AppFavorites[lib.favoriteScope()] {
		if tr.Source == lib.id && id == tr.ID {
			tracks = append(tracks, tr)
		}
	}
	slices.SortFunc(tracks, func(a, b music.Track) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	a.trackRows(tracks, true, func() {
		pageTitle(T("App favorites"))
		if len(tracks) > 0 {
			ui.Row().Style(s.Gap(6), s.Padding(8, 0)).Children(func() { a.playButtons(tracks) })
		}
	}, func() {
		if len(tracks) == 0 {
			a.empty(T("Songs you like will show here"), a.emptySearch("app-favorites-search"))
		}
	})
}

func (a *app) favoriteLabel(lib *library) string {
	target := a.settings.FavoriteTargets[lib.id]
	if target.AppOnly {
		return T("Only in this app")
	}
	if target.Playlist == "" {
		return T("Platform likes")
	}
	if lib.favoritePlaylistReady(target) {
		for _, pl := range lib.mine {
			if pl.ID == target.Playlist && pl.Mine && !pl.Fixed {
				return Tf("Playlist · %s", pl.Name)
			}
		}
	}
	return T("Choose a playlist again")
}

func (a *app) changeFavoriteTarget(lib *library, target favoriteTarget) {
	if a.libOf(lib.id) != lib || len(lib.likeWrites)+len(lib.favoriteWrites) > 0 || target.Playlist != "" && (!lib.favoritePlaylistReady(target) || !favoriteWritable(lib.mine, target.Playlist)) {
		a.say(T("Couldn't save this favorite. Check your account and favorite destination."))
		bump(a.settingsRev)
		return
	}
	next := a.settings
	next.FavoriteTargets = maps.Clone(next.FavoriteTargets)
	if next.FavoriteTargets == nil {
		next.FavoriteTargets = map[string]favoriteTarget{}
	}
	if target == (favoriteTarget{}) {
		delete(next.FavoriteTargets, lib.id)
	} else {
		next.FavoriteTargets[lib.id] = target
	}
	if err := next.save(); err != nil {
		a.say(T("Couldn't save this favorite. Check your account and favorite destination."))
		bump(a.settingsRev)
		return
	}
	a.settings.FavoriteTargets = next.FavoriteTargets
	// 切换目标不能消费此前等待平台查询的点击。
	lib.pendingHeart = nil
	if pending := a.shortcutLikePending; pending != nil && pending.lib == lib {
		a.shortcutLikePending = nil
	}
	if target.Playlist != "" {
		a.syncPlaylistIndex(lib)
	}
	bump(a.settingsRev)
	bump(a.likesRev)
	bump(a.pageRev)
}

func (a *app) favoriteSettings(row settingsRow, block settingsBlock) {
	for _, lib := range a.libs {
		if lib.id == local.ID || isBooks(lib) || !lib.can("stream") && lib.src.Info().Playback != music.PlaybackRemote {
			continue
		}
		desc := T("Use the original song's source. App-only favorites skip automatic classification.")
		row(lib.name(), desc, func() {
			ui.Dynamic(func() {
				a.pageRev.Get()
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if lib.supportsFavoritePlaylist() {
						actionButton(T("Load playlists")).Key("favorite-lists-" + lib.id).OnClick(func() {
							if lib.signedOut() {
								a.promptSignIn(lib)
								return
							}
							if !lib.favoriteAccountReady() {
								a.loadAccount(lib)
							}
							a.loadMine(lib)
						})
					}
					targets := []favoriteTarget{{}, {AppOnly: true}}
					labels := []string{T("Platform likes"), T("Only in this app")}
					if lib.supportsFavoritePlaylist() && lib.favoriteAccountReady() {
						for _, pl := range lib.mine {
							if !pl.Mine || pl.Fixed || pl.ID == "" {
								continue
							}
							targets = append(targets, favoriteTarget{Playlist: pl.ID, Account: lib.listener()})
							labels = append(labels, Tf("Playlist · %s", pl.Name)+" · "+pl.ID)
						}
					}
					i := slices.Index(targets, a.settings.FavoriteTargets[lib.id])
					if i < 0 {
						i = len(labels)
						labels = append(labels, T("Choose a playlist again"))
					}
					choice("favorite-"+lib.id, lib.name(), labels, i, func(at int) {
						if at < len(targets) {
							a.changeFavoriteTarget(lib, targets[at])
						}
					})
				})
			})
		})
	}
}
