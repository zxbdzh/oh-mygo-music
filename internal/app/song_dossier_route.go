package app

import "mygo-music/internal/music"

// songDossierLib 返回能打开这首歌档案的音源库，没有就返回 nil：节目和缺 ID 的曲目没有档案，
// 来源写明但已离线的曲目也不能当成当前音源的。
func (a *app) songDossierLib(tr *music.Track) *library {
	if tr == nil || tr.ID == "" || tr.ShowID != "" {
		return nil
	}
	if tr.Source == "" {
		return a.library
	}
	return a.libOf(tr.Source)
}

// openSongDossier 在主窗口打开这首歌的档案：先按来源存下入口快照，再走正常导航，
// 不播放、不改队列、不发新的资料查询。同一首歌再进一次会换成这次的快照。
func (a *app) openSongDossier(tr music.Track) {
	lib := a.songDossierLib(&tr)
	if lib == nil {
		return
	}
	tr.Source = lib.id
	if lib.dossiers == nil {
		lib.dossiers = map[string]music.Track{}
	}
	lib.dossiers[tr.ID] = tr
	bump(a.pageRev) // 同一首歌再进一次也要让页面重取这次的快照
	a.openPage(route{page: pageSongDossier, src: lib.id, id: tr.ID})
}
