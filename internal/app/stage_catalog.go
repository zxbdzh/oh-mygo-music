package app

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strconv"

	"mygo-music/internal/music"
)

// stageSongSeed 给随机选择一个稳定的种子：优先用歌词身份，其次播放项，
// 都没有时用音源和 ID 兜底。
func stageSongSeed(song stageSong) string {
	if song.key != "" {
		return song.key
	}
	if song.entry != 0 {
		return strconv.FormatUint(song.entry, 10)
	}
	if song.item != nil {
		return song.item.Source + "\x00" + song.item.ID
	}
	return ""
}

// randomStageChoice 按种子确定性取一个下标：同一首歌每次播放结果相同，
// 切走再切回来不会变。
// 取模依赖清单长度，因此增删样式会让已有歌曲的随机结果整体重排一次。
func randomStageChoice(song stageSong, salt string, n int) int {
	if n <= 0 {
		return -1
	}
	h := sha256.Sum256([]byte(stageSongSeed(song) + "\x00" + salt))
	return int(binary.BigEndian.Uint32(h[:4]) % uint32(n))
}

// randomStageStyle 统一使用渲染器的 ID，与手动选择的结果可直接比较。
func randomStageStyle(song stageSong) string {
	id := stageStyleID(stageStyles[randomStageChoice(song, "style", len(stageStyles))].id)
	// 只替换过去会落在空白上的歌曲，保留其余老用户的选择。
	if id == "mod:blank:blank" {
		return "classic"
	}
	return id
}

// randomStageBackground 从内置背景里选一个；url 依赖用户自己的地址，
// 不参与随机。
func randomStageBackground(song stageSong) string {
	ids := make([]string, 0, len(stageBackgrounds))
	for _, b := range stageBackgrounds {
		if b.id != "url" {
			ids = append(ids, b.id)
		}
	}
	return ids[randomStageChoice(song, "background", len(ids))]
}

// stageBackgroundLabel 返回背景的显示名；未知 id 原样返回。
func stageBackgroundLabel(id string) string {
	for _, b := range stageBackgrounds {
		if b.id == id {
			return T(b.label)
		}
	}
	return id
}

// 搭配只带舞台选项，歌曲身份与专属配色留在原曲。
type stageLook struct {
	Name       string                     `json:"name,omitempty"`
	Style      string                     `json:"style"`
	Background string                     `json:"background"`
	Intensity  string                     `json:"intensity"`
	Language   string                     `json:"language"`
	FontScale  float32                    `json:"fontScale"`
	Tunings    map[string]json.RawMessage `json:"tunings,omitempty"`
}

type stagePick struct {
	key  string
	look stageLook
}

// 仅在收藏或搭配变化后重建候选，避免逐字刷新时反复编码细调参数。
func (a *app) stagePicks() []stagePick {
	if a.stagePalette.picks != nil {
		return a.stagePalette.picks
	}
	picks := make([]stagePick, 0, len(a.settings.StageFavorites)+len(a.settings.StageLooks))
	for _, item := range stageStyles {
		id := stageStyleID(item.id)
		if id != "mod:blank:blank" && a.settings.StageFavorites[id] {
			picks = append(picks, stagePick{id, stageLook{Style: id}})
		}
	}
	for _, look := range a.settings.StageLooks {
		if look.Style == "mod:blank:blank" || !stageStylePick(look.Style) || look.Background == "url" || !stageBackgroundPick(look.Background) {
			continue
		}
		look.Style = stageStyleID(look.Style)
		if look.FontScale <= 0 {
			look.FontScale = 1
		}
		// 同名搭配也可能有不同细调，删除别的搭配不能让旧曲指向另一套。
		data, err := json.Marshal(look)
		if err != nil {
			continue
		}
		digest := sha256.Sum256(data)
		picks = append(picks, stagePick{hex.EncodeToString(digest[:]), look})
	}
	a.stagePalette.picks = picks
	return picks
}

func (a *app) assignedStageLook(song stageSong) stageLook {
	picks := a.stagePicks()
	key := a.settings.StageAssignments[song.key]
	// 没有收藏时也要记住内置分配，之后首次收藏只影响新歌。
	if key == "builtin" {
		return stageLook{Style: randomStageStyle(song)}
	}
	if key != "" {
		for _, pick := range picks {
			if pick.key == key {
				return pick.look
			}
		}
	}
	var pick stagePick
	if len(picks) == 0 {
		pick = stagePick{"builtin", stageLook{Style: randomStageStyle(song)}}
	} else {
		pick = picks[randomStageChoice(song, "look", len(picks))]
	}
	// 仅记录稳定的歌曲身份，沿用设置的保存时机，不在绘制时写磁盘。
	if song.key != "" {
		if a.settings.StageAssignments == nil {
			a.settings.StageAssignments = make(map[string]string)
		}
		a.settings.StageAssignments[song.key] = pick.key
	}
	return pick.look
}

// 换一个仅作用于试用，收藏不足两款时仍可继续浏览其他内置样式。
func (a *app) nextStageTrial() {
	tr := a.stageTrial
	if tr == nil {
		return
	}
	picks := a.stagePicks()
	start := 0
	for i, pick := range picks {
		if pick.look.Style == tr.look.Style && pick.look.Name == tr.look.Name {
			start = i + 1
			break
		}
	}
	for i := range picks {
		look := picks[(start+i)%len(picks)].look
		if look.Style == tr.look.Style && (look.Background == "" || look.Name == tr.look.Name) {
			continue
		}
		if look.Background != "" {
			a.tryStageLook(look)
		} else {
			tr.look.Style, tr.look.Name = look.Style, ""
			a.changeStageTrial()
		}
		return
	}
	for i, style := range stageStyles {
		if stageStyleID(style.id) == tr.look.Style {
			next := stageStyles[(i+1)%len(stageStyles)].id
			if next == "mod:blank:blank" {
				next = stageStyles[(i+2)%len(stageStyles)].id
			}
			tr.look.Style, tr.look.Name = stageStyleID(next), ""
			a.changeStageTrial()
			return
		}
	}
}

type stageTrialState struct {
	song                    stageSong
	title                   string
	look                    stageLook
	palette                 songStagePalette
	address                 *string
	original                string
	expanded                bool
	changed, reset, applied bool
}

func (a *app) tryingStage(song stageSong) bool {
	return a.stageTrial != nil && a.stagePanelOpen.Peek() && a.stageTrial.song == song
}

func (a *app) stageLookFor(tr *music.Track) stageLook {
	song := a.stageSong(tr)
	if a.tryingStage(song) {
		return a.stageTrial.look
	}
	return a.storedStageLook(song, a.songStagePalette(song))
}

func (a *app) storedStageLook(song stageSong, entry songStagePalette) stageLook {
	look := stageLook{Style: a.stageStyleSetting(), Background: a.stageBackgroundSetting(), Intensity: a.settings.StageIntensity, Language: a.settings.StageLanguage, FontScale: 1, Tunings: entry.Tunings}
	if a.settings.StageRandom && !entry.Locked {
		pick := a.assignedStageLook(song)
		if pick.Background != "" {
			return pick
		}
		look.Style, look.Background = pick.Style, randomStageBackground(song)
		return look
	}
	// 旧版只有锁而没有样式或背景的歌曲继续用全局默认。
	random := a.settings.StageRandom && (entry.Style != "" || entry.Background != "")
	if entry.Locked && entry.Style != "" && stageStylePick(entry.Style) {
		look.Style = entry.Style
	} else if random {
		look.Style = randomStageStyle(song)
	}
	if entry.Locked && stageBackgroundPick(entry.Background) {
		look.Background = entry.Background
	} else if random {
		look.Background = randomStageBackground(song)
	}
	if entry.Intensity != "" {
		look.Intensity = entry.Intensity
	}
	if entry.Language != nil {
		look.Language = *entry.Language
	}
	if entry.FontScale > 0 {
		look.FontScale = entry.FontScale
	}
	return look
}

func (a *app) stageTuning(look stageLook, target string) json.RawMessage {
	if raw := look.Tunings[target]; len(raw) != 0 {
		return raw
	}
	return a.settings.StageTunings[target]
}

func (a *app) beginStageTrial(tr *music.Track) {
	a.stageTrial = nil
	if tr != nil {
		song := a.stageSong(tr)
		entry := a.songStagePalette(song)
		look := a.storedStageLook(song, entry)
		// 调整时只替换对应的 JSON，其他样式及旧版全局参数保持原样。
		look.Tunings = maps.Clone(look.Tunings)
		a.stageTrial = &stageTrialState{song: song, title: tr.Name, original: look.Style, look: look, palette: entry}
	}
	a.stageWeb.settingsOpen = false
	bump(a.stageTrialRev)
}

func (a *app) changeStageTrial() {
	a.stageTrial.changed, a.stageTrial.reset = true, false
	bump(a.stageTrialRev)
}

func (a *app) saveStageTrial(trial *stageTrialState) {
	trial.applied = true
	if trial.address != nil {
		a.settings.StageBackgroundURL = *trial.address
	}
	look, entry := trial.look, trial.palette
	if !trial.reset {
		entry.Style, entry.Background, entry.Locked = look.Style, look.Background, true
		entry.Intensity, entry.Language, entry.FontScale = look.Intensity, &look.Language, look.FontScale
		entry.Tunings = look.Tunings
		if entry.Version == 0 {
			entry.Version = 3
		}
	}
	if err := a.storeStagePalette(trial.song, entry); err != nil {
		a.say(T("Could not save display preferences"))
	}
}

func (a *app) applyStageTrial() {
	if tr := a.pl.Current(); tr == nil || !a.tryingStage(a.stageSong(tr)) {
		return
	}
	trial := a.stageTrial
	a.stagePanelOpen.Set(false)
	a.beginStageTrial(nil)
	a.saveStageTrial(trial)
}

// 保存整套搭配时只复制当前样式和背景的有效参数，不带走别的样式。
func (a *app) stageLookSnapshot() stageLook {
	look := a.stageTrial.look
	look.Name = T(stageStyleChoice(look.Style).label) + " · " + stageBackgroundLabel(look.Background)
	params := make(map[string]json.RawMessage)
	for _, target := range []string{look.Style, "bg:" + look.Background} {
		if raw := a.stageTuning(look, target); len(raw) != 0 {
			params[target] = raw
		}
	}
	look.Tunings = params
	return look
}

func (a *app) tryStageLook(look stageLook) {
	look.Style = stageStyleID(stageStyleChoice(look.Style).id)
	if !stageBackgroundPick(look.Background) || look.Background == "url" && a.stageBackgroundURL(a.stageTrial.song) == "" {
		look.Background = "latent"
	}
	params := a.stageTrial.look.Tunings
	if params == nil {
		params = make(map[string]json.RawMessage)
	}
	for _, target := range []string{look.Style, "bg:" + look.Background} {
		delete(params, target)
		if raw := look.Tunings[target]; len(raw) != 0 {
			params[target] = raw
		}
	}
	look.Tunings = params
	a.stageTrial.look = look
	a.changeStageTrial()
}
