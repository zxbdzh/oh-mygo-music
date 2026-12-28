package app

import (
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func (a *app) assistantSettings() {
	a.settingsPage, a.settingsQuery = "ai", ""
	a.stagePanelOpen.Set(false)
	a.openSettings()
}

func (a *app) assistantPane(tr *music.Track) {
	state := &a.assistant
	p := a.readingPal()
	ui.DynamicOn(func() assistantSong {
		// 登录结果和连接设置都能改变历史归属；只在实际归属变化时重建输入框。
		a.pageRev.Get()
		a.settingsRev.Get()
		a.settingEditsRev.Get()
		return a.assistantSong(tr)
	}, func(song assistantSong) {
		if song.Source == "" {
			ui.Text(T("This song’s source is no longer available.")).Style(s.FontSize(13), s.TextColor(p.muted))
			return
		}
		if prev := state.active; prev != nil && prev.Song != song {
			a.stopAssistant(prev)
		}
		c := state.chat(song)
		history := ui.NewSignal(false)
		ui.Show(a.djOpen.Get, func() { a.djPane(p) })
		ui.Show(history.Get, func() { a.assistantHistory(c, p, history) })
		ui.Show(func() bool { return !history.Get() && !a.djOpen.Get() }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
				model := a.settings.aiModel(a.settings.AIChatModel)
				if model == "" {
					model = T("Music assistant")
				}
				ui.Icon(iconSparkles).Style(s.Width(15), s.Height(15), s.TextColor(p.accent))
				ui.Text(model).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				pillButton(nil, T("Personal DJ"), p.hover, p.text).Key("dj").Style(s.Height(28), s.PaddingX(10), s.NoShrink(true)).OnClick(a.openDJ)
				iconButton(iconHistory, 15, p.muted, T("Chat history")).Key("past").Tooltip(T("Chat history")).OnClick(func() { history.Set(true) })
				iconButton(iconSettings, 15, p.muted, T("AI settings")).Key("config").Tooltip(T("AI settings")).OnClick(a.assistantSettings)
			})
			if !a.settings.aiReady(a.settings.AIChatModel) {
				ui.Text(T("Connect a model to chat about the playing song.")).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.5))
				pillButton(nil, T("Configure AI Connection"), p.accent, p.onAccent).Style(s.AlignSelf(s.Start)).OnClick(a.assistantSettings)
				a.assistantActions(c, tr, p)
				return
			}
			a.assistantConversation(c, tr, p)
		})
	})
}

func (a *app) assistantConversation(c *assistantChat, tr *music.Track, p palette) {
	draft := ensureSignal(&c.draft)
	scroll := ui.NewScrollState()
	ui.ScrollView().Key("dialogue").TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0), s.Padding(2, 8, 4, 2)).Children(func() {
		ui.DynamicOn(a.assistant.rev.Get, func(int) {
			small := func(line string) {
				ui.Text(line).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.45), s.MarginY(5))
			}
			if len(c.Turns) == 0 && c.request == nil {
				ui.Text(T("About this song")).Style(s.FontSize(17), s.FontWeight(650), s.TextColor(p.text), s.MarginY(4))
				for _, prompt := range []string{T("What should I listen for in the arrangement?"), T("Suggest a few songs with a similar mood.")} {
					ui.ButtonBase().Key(prompt).Label(prompt).Style(s.Align(s.Center), s.Gap(6), s.MinHeight(33), s.Padding(5, 6), s.Radius(7), s.TextColor(p.accent), s.Hover(s.Background(p.hover))).OnClick(func() {
						draft.Set(prompt)
					}).Children(func() {
						ui.Text(prompt).Style(s.FontSize(13), s.LineHeight(1.4), s.Grow(1), s.MinWidth(0))
						ui.Icon(iconForward).Style(s.Width(13), s.Height(13))
					})
				}
				small(T("Send includes title, artists, album and up to four previous exchanges for this song. Chats are saved locally."))
			}
			a.assistantTurns(c, p)
			if c.request != nil {
				assistantQuestion(c.pending, p)
				small(T("Thinking…"))
			}
			if c.notice != "" {
				small(c.notice)
			}
			if a.assistant.unreadable || a.assistant.saveFailed {
				small(T("Could not save chats. New replies are available in this session only."))
			}
		})
	})
	// 空白页从第一条建议开始。保存回执不应把正在回看的对话重新拉到底部。
	if len(c.Turns) != 0 || c.request != nil {
		scroll.ScrollTo(0, math.MaxFloat32)
	}
	busy := func() bool { a.assistant.rev.Get(); return c.request != nil }
	ui.Watch(busy, func(_, _ bool) { scroll.ScrollTo(0, math.MaxFloat32) })
	a.assistantActions(c, tr, p)
	ui.Row().Key("ask").Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		in := ui.TextInput(draft).MaxLength(1200).OnSubmit(func() { a.askAssistant(c) })
		in.Placeholder(T("Ask about this song…")).Key("question").Label(T("Ask about this song…")).Disabled(busy).
			Style(s.Height(36), s.Grow(1), s.MinWidth(0), s.FontSize(13.5), s.Radius(9), s.Background(p.bg), s.TextColor(p.text),
				s.PlaceholderColor(p.muted), s.CaretColor(p.text), s.BorderColor(p.hairline), s.Focused(s.BorderColor(p.accent)))
		ui.DynamicOn(busy, func(waiting bool) {
			if waiting {
				pillButton(nil, T("Stop"), p.hover, p.text).Key("stop").Label(T("Stop reply")).Style(s.PaddingX(11)).OnClick(func() { a.stopAssistant(c) })
			} else {
				pillButton(nil, T("Send"), p.accent, p.onAccent).Key("send").Style(s.PaddingX(11)).Disabled(func() bool {
					return strings.TrimSpace(draft.Get()) == ""
				}).OnClick(func() { a.askAssistant(c) })
			}
		})
	})
}

func (a *app) assistantActions(c *assistantChat, tr *music.Track, p palette) {
	lib := a.trackLib(tr)
	if a.settings.AIEnabled {
		ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			if lib.can("addToPlaylist") && !lib.signedOut() && a.settings.aiReady(a.settings.AICollectionModel) {
				pillButton(iconPlaylist, T("Suggest playlist"), p.hover, p.text).Key("collect").Style(s.Height(30), s.PaddingX(9)).OnClick(func() {
					if c.Song == a.assistantSong(a.pl.Current()) {
						a.openAISuggestion(tr)
					}
				})
			}
			if a.settings.aiReady(a.settings.AICardModel) {
				pillButton(iconEditCard, T("Design card"), p.hover, p.text).Key("design").Style(s.Height(30), s.PaddingX(9)).OnClick(func() {
					if c.Song != a.assistantSong(a.pl.Current()) {
						return
					}
					a.openShare(*tr)
					if d := a.sharing; d != nil && d.track.Source == lib.id && d.track.ID == tr.ID && d.open.Peek() {
						d.openAdvisor = true
					}
				})
			}
		})
	}
}

func assistantQuestion(question string, p palette) {
	ui.Text(question).Style(s.AlignSelf(s.End), s.MaxWidth(s.Percent(94)), s.FontSize(13), s.LineHeight(1.4), s.TextColor(p.text),
		s.Background(p.accent.Alpha(0.13)), s.Padding(6, 10), s.Radius(12), s.MarginY(4))
}

func (a *app) assistantTurns(c *assistantChat, p palette) {
	for i, turn := range c.Turns {
		ui.Column().Key(i).Style(s.Gap(2), s.MarginBottom(3)).Children(func() {
			assistantQuestion(turn.Question, p)
			ui.Text(turn.Answer).Style(s.FontSize(14), s.LineHeight(1.45), s.TextColor(p.text))
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(turn.Model).Style(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(p.muted))
				iconButton(iconCopy, 13, p.muted, T("Copy reply")).Style(s.Height(24)).Tooltip(T("Copy reply")).OnClick(func() {
					if err := copyText(turn.Answer); err != nil {
						a.say(T("Could not copy reply"))
					} else {
						a.say(T("Reply copied"))
					}
				})
			})
		})
	}
}

func (a *app) assistantHistory(current *assistantChat, p palette, history *ui.Signal[bool]) {
	state := &a.assistant
	selected := ui.NewSignal[*assistantChat](nil)
	ui.DynamicOn(selected.Get, func(chat *assistantChat) {
		title := T("Chat history")
		if chat != nil {
			title = chat.Song.Name
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
			iconButton(iconBack, 15, p.muted, T("Back")).OnClick(func() {
				if chat == nil {
					history.Set(false)
				} else {
					selected.Set(nil)
				}
			})
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			if chat != nil {
				confirm := ui.NewSignal(false)
				ui.DynamicOn(confirm.Get, func(ready bool) {
					if !ready {
						iconButton(iconTrash, 15, p.muted, T("Delete conversation")).Tooltip(T("Delete conversation")).Disabled(chat.request != nil).OnClick(func() { confirm.Set(true) })
						return
					}
					pillButton(nil, T("Confirm delete"), p.hover, p.text).Style(s.Height(30), s.PaddingX(10)).OnClick(func() {
						if chat.request != nil || current.Song != a.assistantSong(a.pl.Current()) {
							return
						}
						state.history = slices.DeleteFunc(state.history, func(item *assistantChat) bool { return item == chat })
						chat.Turns = nil
						a.saveAssistantHistory()
						selected.Set(nil)
						bump(state.rev)
					})
				})
			}
		})
		ui.ScrollView().Key("history").Style(s.Grow(1), s.MinHeight(0), s.PaddingRight(10)).Children(func() {
			ui.DynamicOn(state.rev.Get, func(int) {
				if chat != nil {
					a.assistantTurns(chat, p)
					return
				}
				if state.saveFailed || state.unreadable {
					ui.Text(T("Local chat history was not updated.")).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				count := 0
				for _, item := range state.history {
					if item.Song.assistantScope != current.Song.assistantScope {
						continue
					}
					count++
					last := item.Turns[len(item.Turns)-1]
					name := item.Song.Name
					if item.Song.Artists != "" {
						name += " · " + item.Song.Artists
					}
					ui.ButtonBase().Key(count).Label(Tf("Open chat for %s", name)).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(4), s.Padding(10, 8), s.Radius(8), s.Hover(s.Background(p.hover))).OnClick(func() { selected.Set(item) }).Children(func() {
						ui.Text(name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true)).TooltipTruncated()
						ui.Text(last.Question).Style(s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))
					})
				}
				if count == 0 {
					ui.Text(T("No chats for this account yet.")).Style(s.FontSize(13), s.TextColor(p.muted))
				}
			})
		})
		if chat != nil {
			pillButton(nil, T("Back to current song"), p.hover, p.text).Style(s.AlignSelf(s.Start)).OnClick(func() { history.Set(false) })
		}
	})
}
