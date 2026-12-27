package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 用同一首曲目核对窄窗的操作区、长回复、历史和任务模型配置。
func TestMusicAssistantFrames(t *testing.T) {
	dir := framesDir(t)
	old := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(old) })
	a, _ := stagePreviewSong()
	a.extendedAI = true
	a.npPane.Set(paneLyrics)
	a.pl.Seek(15900 * time.Millisecond)
	a.account = &music.Account{ID: "preview"}
	a.settings.AIEnabled = true
	a.settings.AIBaseURL, a.settings.AIModel, a.settings.AIChatModel = "https://example.invalid/v1", "general", "music-chat"
	view := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{Dark: true})
	view.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(view)
	clickShare(t, view, T("Music assistant"))
	settled(view)
	saveFrame(t, dir, "assistant-start.png", view.Image())
	c := a.assistant.active
	if c == nil {
		t.Fatal("drawer did not open")
	}
	c.Turns = []assistantTurn{
		{"我想更仔细地听这首歌，先从哪里开始？", "可以先跟着低音走。每当人声停下来，留意接上来的是鼓、吉他，还是一小段留白。", "music-chat"},
		{"再具体一点呢？", "试着跟着鼓点轻拍四下。等到副歌，再听拍子之间有没有新的声音。\n\n第二遍只听人声后面的和声，比较两段副歌有哪些不同。", "music-chat"},
	}
	a.assistant.remember(c)
	bump(a.assistant.rev)
	settled(view)
	saveFrame(t, dir, "assistant-reply.png", view.Image())
	view.Resize(880, 580)
	view.SetDark(false)
	settled(view)
	saveFrame(t, dir, "assistant-small.png", view.Image())
	clickShare(t, view, T("Chat history"))
	settled(view)
	saveFrame(t, dir, "assistant-history.png", view.Image())
	clickShare(t, view, Tf("Open chat for %s", "潮汐来信 · 北岸"))
	settled(view)
	saveFrame(t, dir, "assistant-detail.png", view.Image())
	a.nowPlaying.Set(false)
	a.route = route{page: pageSettings, id: "ai", src: a.id}
	a.settingsPage, a.aiModelsOpen = "ai", true
	settings := ui.NewTester(a.view, 900, 970)
	settled(settings)
	saveFrame(t, dir, "assistant-settings.png", settings.Image())
	settings = ui.NewTesterWith(a.view, 760, 930, ui.TesterOptions{Dark: true})
	settled(settings)
	saveFrame(t, dir, "assistant-settings-small.png", settings.Image())

	i18n.SetLanguage(i18n.English)
	b, _ := stagePreviewSong()
	b.extendedAI = true
	b.npPane.Set(paneLyrics)
	b.account = &music.Account{ID: "preview"}
	b.settings.AIEnabled, b.settings.RailWidth = true, 320
	b.settings.AIBaseURL, b.settings.AIModel = "https://example.invalid/v1", "custom-music-assistant"
	en := ui.NewTesterWith(b.view, 760, 580, ui.TesterOptions{Dark: true})
	settled(en)
	clickShare(t, en, T("Music assistant"))
	settled(en)
	saveFrame(t, dir, "assistant-compact-en.png", en.Image())
}
