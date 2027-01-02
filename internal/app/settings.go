package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"

	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/player"
)

// settings are the listener's choices, kept in settings.json in the user
// data directory.
type settings struct {
	// Language is what the app speaks: i18n.English or i18n.Chinese, or
	// i18n.System for the system's.
	Language string `json:"language"`
	// Source is the ID of the source last used.
	Source string `json:"source,omitempty"`
	// 未设置的来源沿用平台喜欢。应用内收藏单独按来源和账号保存，不混入平台缓存。
	FavoriteTargets map[string]favoriteTarget         `json:"favoriteTargets,omitempty"`
	AppFavorites    map[string]map[string]music.Track `json:"appFavorites,omitempty"`
	// Captions writes down episodes as they play, for their captions, on this
	// device, once the listener has the model.
	Captions bool `json:"captions"`
	// AIEnabled 开启 AI 歌单建议；地址或模型为空时不出现入口。
	AIEnabled bool   `json:"aiEnabled"`
	AIBaseURL string `json:"aiBaseUrl,omitempty"`
	AIModel   string `json:"aiModel,omitempty"`
	// 各任务只覆盖模型名，连接与系统凭据共用。空值沿用旧版默认模型。
	AICollectionModel string `json:"aiCollectionModel,omitempty"`
	AIChatModel       string `json:"aiChatModel,omitempty"`
	AISearchModel     string `json:"aiSearchModel,omitempty"`
	AIOrganizeModel   string `json:"aiOrganizeModel,omitempty"`
	AIDJModel         string `json:"aiDJModel,omitempty"`
	AICardModel       string `json:"aiCardModel,omitempty"`
	AIPaletteModel    string `json:"aiPaletteModel,omitempty"`
	// AIWebProvider 联网方式：off 不联网；native 用服务商自己的联网增强；
	// tavily / anysearch 由应用先搜索再拼进提示词。空值兼容旧配置。
	AIWebProvider string `json:"aiWebProvider,omitempty"`
	// AIWebSearch 旧版布尔开关，只读它迁移成 aiWebProvider，不再写入。
	AIWebSearch bool `json:"aiWebSearch,omitempty"`
	// AIAutoAdd 高置信度时直接写入；默认关闭。
	AIAutoAdd         bool `json:"aiAutoAdd,omitempty"`
	AISmartCollection bool `json:"aiSmartCollection,omitempty"`
	AIStopLearning    bool `json:"aiStopLearning,omitempty"`
	// AIAutoSuggestDisabled 关闭喜欢后的自动推荐；默认开启，所以存反向值。
	AIAutoSuggestDisabled bool `json:"aiAutoSuggestDisabled,omitempty"`
	// AIManualSamples 手动建议时每张歌单给模型看的歌曲数；越大越准，消耗越多。
	// 不用 omitempty，显式设成 0（只看歌单名）也要能存下来。
	AIManualSamples int `json:"aiManualSamples"`
	// AIAutoSamples 喜欢后自动建议的样本数；默认 0，保持后台请求轻量。
	AIAutoSamples int `json:"aiAutoSamples"`
	// DisabledPlugins are the IDs of the plugins turned off. All are on until
	// then, the built-in one included.
	DisabledPlugins []string `json:"disabledPlugins,omitempty"`
	SourceOrder     []string `json:"sourceOrder,omitempty"`
	MVSyncSignedOut bool     `json:"mvSyncSignedOut,omitempty"`
	// PlayReportOff 关闭全部播放上报（听歌打卡）。反向存储：旧配置没有这项时
	// 保持默认开启，听众明确关闭后才跨重启保留。
	PlayReportOff bool `json:"playReportOff,omitempty"`
	// PlayReportOffSources 是单独关掉播放上报的源，其余源照常回传。
	PlayReportOffSources []string `json:"playReportOffSources,omitempty"`
	// PlayStatsOff 关闭本机听歌统计。反向存储：旧配置没有这项时默认开启，
	// 明确关闭后才跨重启保留；与平台上报互相独立。
	PlayStatsOff bool `json:"playStatsOff,omitempty"`
	// 用来源 ID 而非 Tab 下标，插件排序变化后仍能恢复同一份统计。
	StatisticsTab string `json:"statisticsTab,omitempty"`
	// PluginsChecked is when plugins were last checked for new versions, at each
	// start, and PluginUpdates the versions found, by plugin.
	PluginsChecked time.Time         `json:"pluginsChecked,omitzero"`
	PluginUpdates  map[string]string `json:"pluginUpdates,omitempty"`
	// PluginAutoUpdateOff 关闭插件的后台自动更新。反向存储：旧配置没有这项时
	// 保持默认开启，听众明确关闭后才跨重启保留。
	PluginAutoUpdateOff bool `json:"pluginAutoUpdateOff,omitempty"`
	// RoamPicks 是聚合漫游每个来源选中的站点，一个来源可以选多个；
	// RoamWeights 是每条轨道每轮取几首，键见 roamLane；RoamClosed 是听众
	// 主动关掉的来源。三者都跨重启保留。
	RoamPicks   roamPicks       `json:"roamPicks,omitempty"`
	RoamWeights map[string]int  `json:"roamWeights,omitempty"`
	RoamClosed  map[string]bool `json:"roamClosed,omitempty"`
	// RoamBatch 是聚合漫游每次刷新取几首：8 / 16 / 24 / 40，0 表示默认 8。
	// 歌多时封面墙更满，不再是几首来回铺。
	RoamBatch int `json:"roamBatch,omitempty"`
	// LastRunVersion 是上次运行的版本：升级后第一次打开时，用它算出跨过
	// 了哪些版本，弹一次更新内容。
	LastRunVersion string `json:"lastRunVersion,omitempty"`
	// Notch shows the quick player around the notch: the listener turns
	// it on.
	Notch bool `json:"notch"`
	// NotchActivity shows the cover and the music's levels beside the
	// notch while music plays, which hides the menu bar there.
	NotchActivity bool `json:"notchActivity"`
	// NotchVirtual keeps a notch of the app's own showing at the top of a
	// display without one; else it shows only while the pointer asks.
	NotchVirtual bool `json:"notchVirtual"`
	// NotchGreeted says the notch showed itself, once, as the first song
	// played (greet).
	NotchGreeted bool `json:"notchGreeted"`
	// Quality is what's asked of sources: standard, high or lossless. A source
	// may ignore it.
	Quality string `json:"quality"`
	// 空值优先原平台，其他值为 quality、stable 或 source:<音源 ID>。
	SourcePreference string `json:"sourcePreference,omitempty"`
	// PlaybackSpeed 是内容时间倍率（0.5–3），0 表示旧配置，按原速处理。
	PlaybackSpeed float64                    `json:"playbackSpeed"`
	BookSpeeds    map[string]listening.Speed `json:"bookSpeeds,omitempty"`
	SplitSpeed    bool                       `json:"splitSpeed,omitempty"`
	// 空值表示沿用播放音质（Quality），显式设置时作为下载的默认请求音质。
	DownloadQuality string `json:"downloadQuality,omitempty"`
	// DownloadDirectory 为默认下载文件夹；空值表示使用系统默认下载目录。
	DownloadDirectory string `json:"downloadDirectory,omitempty"`
	// 空值沿用「歌手 - 歌名」，兼容还没有命名偏好的旧配置。
	DownloadName   string `json:"downloadName,omitempty"`
	DownloadLyrics bool   `json:"downloadLyrics,omitempty"`
	// DownloadCoverOff 关闭随下载保存封面。反向存储：旧配置没有这项时默认开启，
	// 听众明确关闭后才跨重启保留。
	DownloadCoverOff bool `json:"downloadCoverOff,omitempty"`
	// PromptDownload 控制下载前是否弹出确认窗口；正值不省略以兼容缺省配置默认开启。
	PromptDownload bool `json:"promptDownload"`
	// Appearance is light, dark, or system to follow the system.
	Appearance string `json:"appearance"`
	Accent     string `json:"accent,omitempty"`
	// AccentFollowsCover 让全局强调色跟随在播封面；关闭后始终用所选主题色。
	AccentFollowsCover bool `json:"accentFollowsCover"`
	// Glass 是液态玻璃的模式：on 不看系统的透明开关，system 跟随系统，off 画实底。
	Glass string `json:"glass,omitempty"`
	// ReduceMotion 让界面少动：不做跨区移动、弹跳和持续律动。系统要求减少动效时
	// 始终生效，这里只是多给一个开关；默认关闭，沿用系统的设置。
	ReduceMotion bool   `json:"reduceMotion,omitempty"`
	HintDensity  string `json:"hintDensity,omitempty"` // 空值沿用标准预览。
	HintTiming   string `json:"hintTiming,omitempty"`
	// 保存显式关闭的值，旧配置缺少此项时仍采用默认开启。
	CoverBackdrop      bool               `json:"coverBackdrop"`
	CoverBackdropStyle coverBackdropStyle `json:"coverBackdropStyle"`
	// GrowFromCover opens Now Playing out of the player bar's cover, and
	// closes it back into it: an experiment the listener turns on. Off, it
	// slides up from the bottom of the window.
	GrowFromCover bool `json:"growFromCover"`
	// Smoke makes the progress bars comets trailing smoke as music plays,
	// for a few percent of a core: the listener turns it on.
	Smoke bool `json:"smoke"`
	// LyricsStage shows lyrics on the stage, Folia's style, in Now
	// Playing, rather than scrolling.
	LyricsStage bool `json:"lyricsStage"`
	// 反向字段让旧配置缺失时保持显示译文，用户明确关闭后可跨重启保留。
	HidePlaybackTranslation bool                   `json:"hidePlaybackTranslation,omitempty"`
	HideRomanization        bool                   `json:"hideRomanization,omitempty"`
	PlaybackLayers          lyricLayers            `json:"playbackLayers,omitzero"`
	SongLyricLayers         map[string]lyricLayers `json:"songLyricLayers,omitempty"`
	LyricBindings           map[string]string      `json:"lyricBindings,omitempty"`
	HideCardTranslation     bool                   `json:"hideCardTranslation,omitempty"`
	LyricsScript            string                 `json:"lyricsScript,omitempty"`
	ChineseLyrics           map[string]bool        `json:"chineseLyrics,omitempty"`
	CardTemplate            string                 `json:"cardTemplate,omitempty"`
	CardSquare              bool                   `json:"cardSquare,omitempty"`
	// 四个外观开关全局一套：零值即默认（跟随封面、黑体、居中、中号），换模板不改变它们。
	CardPalette   string `json:"cardPalette,omitempty"`
	CardFont      string `json:"cardFont,omitempty"`
	CardAlignment string `json:"cardAlignment,omitempty"`
	CardTextSize  string `json:"cardTextSize,omitempty"`
	CardDirectory string `json:"cardDirectory,omitempty"`
	// 旧版平台与免确认设置仅保留兼容，不能授权公开投稿。
	UploadTargets           string `json:"uploadTargets,omitempty"`
	UploadSkipPublicConfirm bool   `json:"uploadSkipPublicConfirm,omitempty"`
	UploadShowWindow        bool   `json:"uploadShowWindow,omitempty"`
	// UploadPresets 是各平台的投稿预设，按平台 id 存。
	UploadPresets map[string]*uploadPreset `json:"uploadPresets,omitempty"`
	// UploadSignedIn 记录上次检查到的平台登录态，只用于设置页显示。
	UploadSignedIn      map[string]bool `json:"uploadSignedIn,omitempty"`
	StageVideoDirectory string          `json:"stageVideoDirectory,omitempty"`
	StageVideoLanguage  string          `json:"stageVideoLanguage,omitempty"`
	// ShareServerURL is the user's own HTTPS service; its token is stored in the OS credential store.
	ShareServerURL string            `json:"shareServerUrl,omitempty"`
	Listening      *listening.Config `json:"listeningWebDAV,omitempty"`
	// StageStyle is how the stage sets its lyrics (stageStyles): empty for
	// Folia's classic, or the id of another of its visualizers.
	StageStyle         string                      `json:"stageStyle,omitempty"`
	StageBackground    string                      `json:"stageBackground,omitempty"`
	StageBackgroundURL string                      `json:"stageBackgroundURL,omitempty"`
	StageBeatMode      string                      `json:"stageBeatMode,omitempty"`
	StageTunings       map[string]json.RawMessage  `json:"stageTunings,omitempty"`
	StageFavorites     map[string]bool             `json:"stageFavorites,omitempty"`
	StageLooks         []stageLook                 `json:"stageLooks,omitempty"`
	StageAssignments   map[string]string           `json:"stageAssignments,omitempty"`
	StageIntensity     string                      `json:"stageIntensity,omitempty"`
	SongStagePalettes  map[string]songStagePalette `json:"songStagePalettes,omitempty"`
	// 保留旧版开关键名，已手动指定的歌曲始终优先于自动分配。
	StageRandom bool `json:"stageRandom,omitempty"`
	// 律动独立选择原文、译文或双语；空值保留原有双语呈现。
	StageLanguage string `json:"stageLanguage,omitempty"`
	// PlayerStyle is how Now Playing shows the song playing
	// (playerStyles): empty for its cover, or a retro player's id.
	PlayerStyle string `json:"playerStyle,omitempty"`
	// StageSparks throws sparks off each word on the stage as it is sung,
	// whatever its style.
	StageSparks bool `json:"stageSparks,omitempty"`
	// Volume is where the volume was left, from 0 to 1.
	Volume float64 `json:"volume"`
	// 静音退出后仍恢复原来的非零音量；零值表示尚无有效历史。
	MutedFrom float64         `json:"mutedFrom,omitempty"`
	Shortcuts *shortcutConfig `json:"globalShortcuts,omitempty"`
	// Normalize evens out the loudness of tracks, by what their source
	// measured of each.
	Normalize           bool              `json:"normalize"`
	Equalizer           equalizerSettings `json:"equalizer"`
	CrossfadeEnabled    bool              `json:"crossfadeEnabled"`
	CrossfadeDurationMs int               `json:"crossfadeDurationMs"`
	// AutoMixEnabled 按节拍决定淡化长度；节奏不清楚时仍用 CrossfadeDurationMs。
	AutoMixEnabled bool `json:"autoMixEnabled"`
	// 开启默认项不能省略 false，否则重启会丢失用户关闭的选择。
	PlaybackFadeEnabled bool `json:"playbackFadeEnabled"`
	PauseFadeOutMs      int  `json:"pauseFadeOutMs"`
	PlayFadeInMs        int  `json:"playFadeInMs"`
	// HotComments shows a song's top comments in its quiet parts, in place of
	// the lyrics (quietComment), for a source with comments: the listener
	// turns it on.
	HotComments         bool `json:"hotComments"`
	ClearLyricNeighbors bool `json:"clearLyricNeighbors,omitempty"`
	// BetterLyricsIntegration shares playback and source lyrics over loopback when enabled.
	BetterLyricsIntegration bool `json:"betterLyricsIntegration"`
	// 独立授权默认关闭，旧版本只读联动不能在升级后自动获得写权限。
	BetterLyricsLyricsWrite bool `json:"betterLyricsLyricsWrite"`
	// 缺省开启，必须写出显式 false，否则重启后会重新联网匹配。
	AutoMatchLyrics bool   `json:"autoMatchLyrics"`
	LyricSupplement string `json:"lyricSupplement,omitempty"`
	// 正值延后歌词；单曲值是完整覆盖，不与全局默认相加，显式 0 也要保留。
	LyricsOffsetMs    int            `json:"lyricsOffsetMs,omitempty"`
	SongLyricsOffsets map[string]int `json:"songLyricsOffsets,omitempty"`
	// Fog fills Now Playing's backdrop with fog of the cover's color,
	// rising and swelling with the bass: an experiment the listener turns
	// on.
	Fog bool `json:"fog"`
	// MVBackground shows a song's online MV quietly behind the lyrics
	// (在线 MV 背景)：默认开启，绑定过的歌才有画面。
	MVBackground bool    `json:"mvBackground"`
	MVScale      float64 `json:"mvScale"`
	MVBlur       float64 `json:"mvBlur"`
	MVBrightness float64 `json:"mvBrightness"`
	MVOverlay    float64 `json:"mvOverlay"`
	MVPanX       float64 `json:"mvPanX"`
	MVPanY       float64 `json:"mvPanY"`
	MVHideLyrics bool    `json:"mvHideLyrics"`
	MVQuality    int     `json:"mvQuality"`
	MV60FPS      bool    `json:"mv60fps"`
	// MVAutoMatch 自动匹配 MV：MV 页签打开而当前歌还没有绑定时，后台搜一条
	// 结果足够确定的 MV 直接绑上（门槛见 mv.AutoMatch）。默认开启，
	// 只有真的在 MV 页签看的时候才联网。
	MVAutoMatch bool `json:"mvAutoMatch"`
	// MVSource 是首选的 MV 源：搜索、自动匹配和取流失败回退都先试它，
	// 另一个源作为兜底。空值和未知值按网易处理。
	MVSource string `json:"mvSource,omitempty"`
	// MVUsePluginLogin 记住听众选过「使用插件登录」：下次启动直接复用插件的
	// B 站登录，不用再点一次；插件自己退出登录后复用自然失效。
	MVUsePluginLogin bool `json:"mvUsePluginLogin"`
	// AppIcon is where the app's icon shows on macOS (appIcons); elsewhere
	// it is always in the notification area.
	AppIcon string `json:"appIcon"`
	// LaunchAtLoginBackground keeps login launches in the tray until the
	// listener asks to see the main window.
	LaunchAtLoginBackground bool `json:"launchAtLoginBackground"`
	// CacheMB is how many megabytes the songs kept on disk may take; 0
	// keeps none.
	CacheMB int `json:"cacheMB"`
	// Agents lets coding agents, as Claude Code, see and change what plays,
	// over MCP (agents.go).
	Agents bool `json:"agents"`
	// SearchHistory keeps submitted keywords, most recent first.
	SearchHistory []string `json:"searchHistory,omitempty"`
	// SearchAll 让搜索一次问遍每个能搜的来源；关闭时只搜当前来源。
	SearchAll bool `json:"searchAll,omitempty"`
	// 单项表示手动拆出，多项表示指定为同一录音。只保存来源和歌曲 ID。
	SearchRecordings [][]string `json:"searchRecordings,omitempty"`
	// PlaylistPins 是各音源置顶的自建歌单，按显示顺序；没列出的按音源给的顺序跟在后面。
	PlaylistPins map[string][]string `json:"playlistPins,omitempty"`
	// 只记成功加入过的三个目标，按音源和账号隔离。
	RecentPlaylistAdds map[string][]string `json:"recentPlaylistAdds,omitempty"`
	// 每个音源账号分别记住喜欢列表和歌单归属的手动暂停。
	PausedCollectionScans map[string]bool `json:"pausedCollectionScans,omitempty"`

	// 墙的显示设置，只存在本机，不写到音源。
	// WallScale 是墙的视角倍率：0.5 / 0.75 / 1 / 1.25，四档吸附；0 表示默认 1。
	WallScale float64 `json:"wallScale,omitempty"`
	// WallZoom 是旧版的视角字段（far / near），只用来迁移到 WallScale。
	WallZoom string `json:"wallZoom,omitempty"`
	// WallTintLevel 是普通封面叠的染色强度：off / weak / medium / strong。
	// 空值按 medium，旧配置里没有这项时也是中档。
	WallTintLevel string `json:"wallTintLevel,omitempty"`
	// WallLightsOut 关灯：除正在播放的大卡外，整面墙只剩隐约的轮廓。
	WallLightsOut bool `json:"wallLightsOut,omitempty"`
	// WallIndexOff 关掉封面左上角的序号。反向存储：默认显示。
	WallIndexOff bool `json:"wallIndexOff,omitempty"`
	// WallFollowOff 关掉切歌时镜头自动跟随。反向存储：旧配置没有这项时
	// 保持默认跟随，听众明确关掉后才跨重启保留。
	WallFollowOff bool `json:"wallFollowOff,omitempty"`
	// WallTranslationOff 关掉墙里大卡的歌词翻译。只影响墙，不动播放页的译文。
	WallTranslationOff bool `json:"wallTranslationOff,omitempty"`
	// WallMode 记住从待播右栏展开封面墙时使用沉浸墙还是网格。
	WallMode bool `json:"wallMode,omitempty"`
	// WallReshuffle 让墙模式下手动切歌时重排待播：当前和已播的次序不动，
	// 只换后面，墙不会一直是同一批封面。
	WallReshuffle bool `json:"wallReshuffle,omitempty"`

	Layout   desktopLayout `json:"layout,omitzero"`
	LastPage string        `json:"lastPage,omitempty"`
	// 0 表示没拖过，仍按原来的断点和窗口计算。
	SidebarWidth float64 `json:"sidebarWidth,omitempty"`
	RailWidth    float64 `json:"railWidth,omitempty"`

	path    string // where they were loaded from, and are saved to
	onSaved func()
	// WhatsNewOff 关闭升级后的「更新内容」弹窗。反向存储：旧配置没有这项时
	// 保持默认开启，听众明确关掉后才跨重启保留。
	WhatsNewOff bool `json:"whatsNewOff,omitempty"`
}

// roamPicks 是每个来源选中的站点。旧配置里一个来源只有一个站点（字符串），
// 读它时当成只选了这一个，省掉另存一份旧字段。
type roamPicks map[string][]string

func (p *roamPicks) UnmarshalJSON(b []byte) error {
	var multi map[string][]string
	if err := json.Unmarshal(b, &multi); err == nil {
		*p = multi
		return nil
	}
	var single map[string]string
	if err := json.Unmarshal(b, &single); err != nil {
		return err
	}
	out := make(roamPicks, len(single))
	for id, station := range single {
		if station != "" {
			out[id] = []string{station}
		}
	}
	*p = out
	return nil
}

func defaultSettings() settings {
	return settings{Language: i18n.System, NotchActivity: true, Quality: "high", PlaybackSpeed: 1, PromptDownload: true, Appearance: "dark", AccentFollowsCover: true, Glass: "on", CoverBackdrop: true, CoverBackdropStyle: defaultCoverBackdropStyle(), Volume: 0.8, Normalize: true, AppIcon: "dock-and-menubar", CacheMB: 2048, StageIntensity: "standard", CrossfadeEnabled: true, CrossfadeDurationMs: 5000, AutoMixEnabled: true, PlaybackFadeEnabled: true, PauseFadeOutMs: 180, PlayFadeInMs: 260, MVBackground: true, MVScale: 115, MVBrightness: 100, AIManualSamples: 100, MVQuality: 1080, MV60FPS: true, AutoMatchLyrics: true, MVAutoMatch: true, MVSource: string(mv.SourceNetease), Agents: true}
}

// glassMode 是液态玻璃的模式；旧配置里的空值按默认的「开」算。
func (s settings) glassMode() string {
	switch s.Glass {
	case "system", "off":
		return s.Glass
	}
	return "on"
}

// applyGlass 把模式写进玻璃插件：nil 跟随系统的透明开关，on 和 off 覆盖它。
func (s settings) applyGlass() {
	on, off := false, true
	switch s.glassMode() {
	case "on":
		glass.OverrideReduceTransparency = &on
	case "off":
		glass.OverrideReduceTransparency = &off
	default:
		glass.OverrideReduceTransparency = nil
	}
}

type coverBackdropStyle struct {
	Blur  float64 `json:"blur"`
	Shade float64 `json:"shade"`
}

func defaultCoverBackdropStyle() coverBackdropStyle {
	return coverBackdropStyle{Blur: 70, Shade: 50}
}

// 遮罩最低档仍留一点暗色护底，避免封面高光冲掉白字。
func (s coverBackdropStyle) shadeScale() float32 {
	return 0.45 + 1.1*clamp01(float32(s.Shade/100))
}

func (s settings) playbackTransitions() player.TransitionSettings {
	crossfade, pause, play := s.CrossfadeDurationMs, s.PauseFadeOutMs, s.PlayFadeInMs
	if crossfade < 1000 || crossfade > 12000 {
		crossfade = 5000
	}
	if pause < 50 || pause > 1000 {
		pause = 180
	}
	if play < 50 || play > 1000 {
		play = 260
	}
	return player.TransitionSettings{Crossfade: s.CrossfadeEnabled, CrossfadeDuration: time.Duration(crossfade) * time.Millisecond, AutoMix: s.AutoMixEnabled, PlaybackFade: s.PlaybackFadeEnabled, PauseFadeOut: time.Duration(pause) * time.Millisecond, PlayFadeIn: time.Duration(play) * time.Millisecond}
}

func settingsPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// loadSettings reads the settings, or returns the defaults.
func loadSettings() settings {
	s := defaultSettings()
	if path, err := settingsPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &s)
			s.Equalizer.Bands = s.Equalizer.Bands.Clamped()
			s.Equalizer.Custom = s.Equalizer.Custom.Clamped()
			// 早期用 classic 或空串保存流光；下架样式同样回到菜单里的流光。
			s.StageStyle = stageStyleChoice(s.StageStyle).id
			s.LyricsOffsetMs = min(lyricOffsetLimit, max(-lyricOffsetLimit, s.LyricsOffsetMs))
			// 旧配置没有倍率字段（0），按原速；超出范围的写回时收进 0.5–3。
			if s.PlaybackSpeed == 0 {
				s.PlaybackSpeed = 1
			}
			s.PlaybackSpeed = min(3, max(0.5, s.PlaybackSpeed))
			for key, value := range s.SongLyricsOffsets {
				clamped := min(lyricOffsetLimit, max(-lyricOffsetLimit, value))
				if clamped != value {
					s.SongLyricsOffsets[key] = clamped
				}
			}
			s.CoverBackdropStyle.Blur = min(100, max(0, s.CoverBackdropStyle.Blur))
			s.CoverBackdropStyle.Shade = min(100, max(0, s.CoverBackdropStyle.Shade))
			s.MVScale = min(220, max(100, s.MVScale))
			s.MVBlur = min(16, max(0, s.MVBlur))
			s.MVBrightness = min(140, max(60, s.MVBrightness))
			s.MVOverlay = min(60, max(0, s.MVOverlay))
			s.MVPanX = min(60, max(-60, s.MVPanX))
			s.MVPanY = min(60, max(-60, s.MVPanY))
			// 拖动宽度只认范围内的值：手改过的配置不会把面板挤没或撑满窗口。
			if s.SidebarWidth > 0 {
				s.SidebarWidth = min(sidebarMaxWidth, max(sidebarWidth, s.SidebarWidth))
			}
			if s.RailWidth > 0 {
				s.RailWidth = min(railMaxWidth, max(railMinWidth, s.RailWidth))
			}
			if s.MVQuality != 480 && s.MVQuality != 720 && s.MVQuality != 1080 {
				s.MVQuality = 1080
			}
			// 漫游批量只认 8 / 16 / 24 / 40，其他值回落到默认。
			switch s.RoamBatch {
			case 0, 8, 16, 24, 40:
			default:
				s.RoamBatch = 0
			}
			if s.MVSource != string(mv.SourceNetease) && s.MVSource != string(mv.SourceBilibili) {
				s.MVSource = string(mv.SourceNetease)
			}
			// 旧版布尔联网开关迁移：开过就当作原生的服务商联网增强；
			// 新字段已有值时以新字段为准，不再覆盖。
			if s.AIWebSearch && s.AIWebProvider == "" {
				s.AIWebProvider = "native"
			}
			// 旧版三档视角迁移到四档倍率；写回时只保留新字段。
			if s.WallScale <= 0 {
				switch s.WallZoom {
				case "far":
					s.WallScale = 0.75
				case "near":
					s.WallScale = 1.25
				default:
					s.WallScale = 1
				}
			}
			s.WallZoom = ""
		}
		s.path = path
	}
	return s
}

// wallScaleOf 是墙的视角倍率；没设过时是默认档 1。
func (s settings) wallScaleOf() float64 {
	if s.WallScale <= 0 {
		return 1
	}
	return min(1.25, max(0.5, s.WallScale))
}

// tintLevelOrMedium 是设置里存的染色档位，空值按中档。
func (s settings) tintLevelOrMedium() string {
	if s.WallTintLevel == "" {
		return "medium"
	}
	return s.WallTintLevel
}

// roamBatchOptions 是每次刷新可选的首数；默认 8 首，歌多时墙更满。
var roamBatchOptions = []int{8, 16, 24, 40}

// roamBatchOf 是聚合漫游每次取几首；没设过或存了别的值时按默认 8。
func (s settings) roamBatchOf() int {
	for _, n := range roamBatchOptions {
		if s.RoamBatch == n {
			return n
		}
	}
	return 8
}

// wallTintAlphaOf 是普通封面叠的染色强度；空值按中档，和 MyMusic 的默认一致。
func (s settings) wallTintAlphaOf() float32 {
	switch s.WallTintLevel {
	case "off":
		return 0
	case "weak":
		return 0.32
	case "strong":
		return 0.70
	default:
		return 0.52
	}
}

// save keeps the settings where they were loaded from; defaults that were
// never loaded, as in tests, are not saved.
func (s settings) save() error {
	path := s.path
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(path, b); err != nil {
		return err
	}
	if s.onSaved != nil {
		s.onSaved()
	}
	return nil
}

func atomicWrite(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// 同目录替换，写入失败时不截断用户原来的设置。
	return os.Rename(f.Name(), path)
}

// applyAppearance makes the windows light, dark, or follow the system. Only
// a new one: it repaints every window, waiting for the main thread, and any
// setting changed applies it.
func (s settings) applyAppearance() {
	src := mygo.ThemeSystem
	switch s.Appearance {
	case "light":
		src = mygo.ThemeLight
	case "dark":
		src = mygo.ThemeDark
	}
	if src != mygo.Theme.Source() {
		mygo.Theme.SetSource(src)
	}
}

// qualityLevels are what can be asked of sources, by what they sound like.
var qualityLevels = []struct{ level, label string }{
	{"standard", N("Standard")},
	{"high", N("High")},
	{"lossless", N("Lossless")},
}

// downloadQualityLevels 为默认下载音质的可选项；空值表示沿用当前播放音质。
var downloadQualityLevels = []struct{ level, label string }{
	{"", N("Follow Playback")},
	{"standard", N("Standard")},
	{"high", N("High")},
	{"lossless", N("Lossless")},
}

// defaultSystemDownloadDir 返回系统默认下载目录，测试可替换。
var defaultSystemDownloadDir = func() string {
	dir, _ := mygo.App.Path(mygo.PathDownloads)
	return dir
}

// downloadFolder 返回当前默认下载文件夹，未自定义时沿用系统下载目录。
func (a *app) downloadFolder() string {
	if dir := strings.TrimSpace(a.settings.DownloadDirectory); dir != "" {
		return dir
	}
	return defaultSystemDownloadDir()
}

// downloadQualitySelection 返回配置中有效的下载音质档位（空字符串表示跟随播放音质）。
func (a *app) downloadQualitySelection() string {
	for _, q := range qualityLevels {
		if q.level == a.settings.DownloadQuality {
			return q.level
		}
	}
	return ""
}

// resolveDownloadQuality 把配置或弹窗中的音质选择解析为真正请求音源的音质标识。
func (a *app) resolveDownloadQuality(selection string) string {
	for _, q := range qualityLevels {
		if q.level == selection {
			return q.level
		}
	}
	for _, q := range qualityLevels {
		if q.level == a.settings.Quality {
			return q.level
		}
	}
	return "high"
}

// downloadQuality 返回有效的默认下载音质，未指定或配置非法时回退到有效播放音质。
func (a *app) downloadQuality() string {
	return a.resolveDownloadQuality(a.settings.DownloadQuality)
}

// cacheLimits are the sizes the song cache may take, in megabytes.
var cacheLimits = []struct {
	mb    int
	label string
}{
	{0, N("Off")},
	{1024, N("1 GB")},
	{2048, N("2 GB")},
	{5120, N("5 GB")},
	{10240, N("10 GB")},
}
