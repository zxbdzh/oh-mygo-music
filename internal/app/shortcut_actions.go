package app

import (
	"log"
	"math"
	"runtime"

	"github.com/egoist/mygo"

	"mygo-music/internal/music"
)

func (a *app) initGlobalShortcuts() {
	var registrar shortcutRegistrar
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		registrar = mygo.GlobalShortcut
	}
	a.globalShortcuts = newShortcutManager(completeShortcuts(a.settings.Shortcuts), registrar, a.globalShortcutAction)
	if registrar != nil {
		a.globalShortcuts.retry()
	}
}

func (a *app) globalShortcutAction(id shortcutAction) {
	if a.quitting {
		return
	}
	switch id {
	case shortcutPlay:
		a.pl.TogglePlay()
	case shortcutPrev:
		a.pl.Prev()
	case shortcutNext:
		a.pl.Next()
	case shortcutUp:
		a.setPlayerVolume(a.volume + 0.05)
	case shortcutDown:
		a.setPlayerVolume(a.volume - 0.05)
	case shortcutMute:
		a.toggleMute()
	case shortcutLike:
		a.likeCurrentQuietly()
	case shortcutShow:
		if a.win != nil {
			if a.win.IsFocused() && !a.win.IsMinimized() && a.win.IsVisible() {
				a.win.Hide()
			} else {
				a.showMain()
			}
		}
	}
	a.redraw()
}

func validVolume(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0 && value <= 1
}

func (a *app) setPlayerVolume(value float64) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	value = min(1, max(0, value))
	// 拖动或降音量至零同样留下最近的非零值，和静音按钮保持一致。
	if value == 0 && validVolume(a.volume) {
		a.mutedFrom = a.volume
	}
	if value > 0 {
		a.mutedFrom = value
	}
	a.volume = value
	a.volumeSignal().Set(value)
	a.pl.SetVolume(value)
	if p := a.videoPreview; p != nil && p.audio != nil {
		p.audio.SetVolume(value, a.settings.Normalize)
	}
	if p := a.videoPreview; p != nil && p.editor != nil && p.editor.audio != nil {
		p.editor.audio.SetVolume(value, a.settings.Normalize)
	}
	if draft := a.sharing; draft != nil && draft.clipEditor != nil && draft.clipEditor.audio != nil {
		draft.clipEditor.audio.SetVolume(value, a.settings.Normalize)
	}
	a.settings.Volume, a.settings.MutedFrom = a.volume, a.mutedFrom
}

func (a *app) toggleMute() {
	if a.volume > 0 {
		a.mutedFrom = a.volume
		a.setPlayerVolume(0)
	} else {
		restore := a.mutedFrom
		if !validVolume(restore) {
			restore = 0.5
		}
		a.setPlayerVolume(restore)
	}
	// 静音后即刻保存历史，重启仍能恢复；退出时也会保存当前音量。
	if err := a.settings.save(); err != nil {
		log.Printf("saving volume: %v", err)
	}
}

type shortcutLikeRequest struct {
	lib        *library
	track      music.Track
	listener   string
	version    uint64
	epoch      uint64
	generation uint64
}

func (a *app) likeCurrentQuietly() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	lib := a.libOf(tr.Source)
	// 不回退到当前浏览来源，也不从后台引导登录或打开设置。
	if lib != nil && a.favoriteTarget(lib, tr) != (favoriteTarget{}) {
		if lib.accountUnknown() {
			a.awaitAccountForLike(lib, tr)
			return
		}
		a.toggleFavorite(lib, *tr, true)
		return
	}
	if lib == nil || lib.signedOut() || lib.needsSignIn || lib.needsSetup || !lib.canLike(tr) {
		return
	}
	// 账号还没确认时先问一次身份：聚合漫游会播放从未打开过的来源，它们的账号
	// 在启动时没有加载，直接返回会让快捷键静默失效。确认后由 resumeShortcutLike
	// 补上这次按键；确认前不写入，避免收藏落到别人的账号。
	if lib.accountUnknown() {
		a.awaitAccountForLike(lib, tr)
		return
	}
	liked, known := lib.liked[tr.ID]
	if !known || lib.likesPending[tr.ID] || lib.likesFailed[tr.ID] {
		if lib.can("isLiked") {
			generation := uint64(0)
			if a.globalShortcuts != nil {
				generation = a.globalShortcuts.generation
			}
			if pending := a.shortcutLikePending; pending != nil && pending.lib == lib && pending.track.ID == tr.ID && pending.listener == lib.listener() && pending.epoch == lib.likeEpoch && pending.generation == generation {
				return
			}
			a.shortcutLikePending = &shortcutLikeRequest{lib, *tr, lib.listener(), lib.likeVersions[tr.ID], lib.likeEpoch, generation}
			if lib.likesFailed[tr.ID] {
				delete(lib.liked, tr.ID)
			}
			a.askLiked(lib, []string{tr.ID})
		}
		return
	}
	a.setLike(lib, *tr, !liked, true)
}

// awaitAccountForLike 记下这次收藏按键，并请来源确认账号。
func (a *app) awaitAccountForLike(lib *library, tr *music.Track) {
	if pending := a.shortcutLikePending; pending != nil && pending.lib == lib && pending.track.ID == tr.ID {
		return
	}
	generation := uint64(0)
	if a.globalShortcuts != nil {
		generation = a.globalShortcuts.generation
	}
	a.shortcutLikePending = &shortcutLikeRequest{lib, *tr, lib.listener(), lib.likeVersions[tr.ID], lib.likeEpoch, generation}
	a.loadAccount(lib)
}

// resumeShortcutLike 在来源确认账号后，补上等待中的那次收藏键。
func (a *app) resumeShortcutLike(lib *library) {
	pending := a.shortcutLikePending
	if pending == nil || pending.lib != lib {
		return
	}
	if lib.accountUnknown() || lib.signedOut() || lib.needsSignIn || lib.needsSetup {
		a.shortcutLikePending = nil
		return
	}
	current := a.pl.Current()
	// 按下时账号未知，listener 记为空；确认后同一账号不算换人，只有原本已知却变了才放弃。
	if pending.listener != "" && pending.listener != lib.listener() {
		a.shortcutLikePending = nil
		return
	}
	if current == nil || current.ID != pending.track.ID || current.Source != lib.id ||
		a.libOf(lib.id) != lib || pending.epoch != lib.likeEpoch {
		return
	}
	// 确认账号期间停用、录制或改了键，就不能让这次旧按键越过边界执行。
	if manager := a.globalShortcuts; manager != nil && (manager.stopped || manager.paused ||
		!manager.config.Enabled || !manager.config.Bindings[shortcutLike].Enabled ||
		manager.generation != pending.generation) {
		return
	}
	a.shortcutLikePending = nil
	a.likeCurrentQuietly()
}

func (a *app) resolveShortcutLike(lib *library, id string, success bool) {
	pending := a.shortcutLikePending
	if pending == nil || pending.lib != lib || pending.track.ID != id {
		return
	}
	a.shortcutLikePending = nil
	// 暂停或停用后再恢复，也不能让边界之前的异步收藏意图重新执行。
	if manager := a.globalShortcuts; manager != nil && (manager.generation != pending.generation || manager.stopped || manager.paused || !manager.config.Enabled || !manager.config.Bindings[shortcutLike].Enabled) {
		return
	}
	current := a.pl.Current()
	if !success || a.quitting || current == nil || current.ID != id || current.Source != lib.id ||
		a.libOf(lib.id) != lib || pending.listener != lib.listener() || pending.epoch != lib.likeEpoch ||
		pending.version != lib.likeVersions[id] || lib.signedOut() || lib.accountUnknown() ||
		lib.needsSignIn || lib.needsSetup || !lib.canLike(current) {
		return
	}
	a.setLike(lib, pending.track, !lib.liked[id], true)
}

func (a *app) saveShortcutConfig(cfg shortcutConfig) error {
	next := a.settings
	next.Shortcuts = &cfg
	next.Volume, next.MutedFrom = a.volume, a.mutedFrom
	if err := next.save(); err != nil {
		return err
	}
	a.settings = next
	return nil
}

func (a *app) applyShortcutConfig(cfg shortcutConfig, partial bool, row shortcutAction) {
	defer bump(a.settingsRev)
	err := a.globalShortcuts.apply(cfg, partial, a.saveShortcutConfig)
	if row == "" {
		a.shortcutEdit.error = err
	} else {
		if a.shortcutEdit.errors == nil {
			a.shortcutEdit.errors = map[shortcutAction]error{}
		}
		a.shortcutEdit.errors[row] = err
	}
	a.redraw()
}
