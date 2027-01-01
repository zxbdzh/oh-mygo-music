package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/websearch"
)

const aiSecretKey = "ai-api-key"

var (
	getAISecret = func(key string) ([]byte, error) { return mygo.Secrets.Get(key) }
	setAISecret = func(key string, value []byte) error { return mygo.Secrets.Set(key, value) }
	newAIClient = ai.NewClient
	// newWebProvider 让无头测试换成桩搜索，不需要真实 API Key。
	newWebProvider = websearch.For
)

type aiSuggestionState struct {
	open    *ui.Signal[bool]
	busy    bool
	failed  bool
	track   music.Track
	lib     *library
	pick    ai.Suggestion
	name    string
	offer   *collectionOffer
	account string
	// 手动入口也把联网进度、实际搜索词和来源留在弹窗里，折叠后由任务卡接管。
	stage        aiBarStage
	query        string
	sources      []websearch.Result
	evidenceOpen bool
	task         *backgroundTask
	cancel       context.CancelFunc
	request      context.Context
}

// aiBarStage is where the auto suggestion is: searching the web, asking the
// model, or done. 阶段单独存，界面才能显示进度而不是只给一个结论。
type aiBarStage int

const (
	aiBarIdle aiBarStage = iota
	aiBarSearching
	aiBarThinking
	aiBarDone
)

// aiBarState is the suggestion after a like, which stays until the listener
// adds it, adjusts it, or closes it.
type aiBarState struct {
	row    *collectionRow
	open   *ui.Signal[bool]
	busy   bool
	failed bool
	track  music.Track
	lib    *library
	pick   ai.Suggestion
	name   string
	offer  *collectionOffer
	// stage 是联网与判断的进度；sources 是搜到的网页，供"依据"面板核实。
	stage        aiBarStage
	sources      []websearch.Result
	evidenceOpen bool
	query        string
}

// aiRefineState is the conversation that talks a suggestion into another
// playlist: the turns so far, and the pick they arrive at.
type aiRefineState struct {
	open       *ui.Signal[bool]
	busy       bool
	failed     bool
	track      music.Track
	lib        *library
	candidates []ai.Candidate
	history    []ai.Message
	draft      *ui.Signal[string]
	pick       ai.Suggestion
	name       string
	prefs      []string
	// learned is the listener's reason for changing the playlist.
	learned string
	offer   *collectionOffer
	account string
}

func aiStageStatus(stage aiBarStage) string {
	switch stage {
	case aiBarSearching:
		return T("Searching the web…")
	case aiBarThinking:
		return T("Thinking…")
	default:
		return T("Completed")
	}
}

// openAISuggestion asks the configured model which own playlist fits tr.
func (a *app) openAISuggestion(tr *music.Track) { a.startAISuggestion(tr, true) }

// startAISuggestion asks the configured model which own playlist fits tr, showing its own dialog or leaving the result for the caller to show. The request it returns belongs to the caller until it finishes.
func (a *app) startAISuggestion(tr *music.Track, show bool) context.Context {
	lib := a.trackLib(tr)
	if lib == nil || !lib.can("addToPlaylist") {
		return nil
	}
	if d := &a.aiSuggestion; d.request != nil {
		d.cancel()
		a.dropAIBackgroundTask(d.task)
	}
	req := a.newSuggestionRequest(lib, *tr, false)
	ctx, cancel := context.WithCancel(context.Background())
	a.aiSuggestion = aiSuggestionState{
		open: ensureSignal(&a.aiSuggestion.open), busy: true, track: *tr, lib: lib, account: req.account, request: ctx,
		stage: req.stage, query: req.query, cancel: cancel,
	}
	if show {
		a.aiSuggestion.open.Set(true)
	}
	bump(a.aiRev)
	go func() {
		defer cancel()
		result, err := req.ask(ctx, func(results []websearch.Result) {
			a.post(func() {
				d := &a.aiSuggestion
				if d.request != ctx || (!ensureSignal(&d.open).Peek() && d.task == nil) {
					return
				}
				d.stage, d.sources = aiBarThinking, results
				bump(a.aiRev)
				if d.task != nil && d.task.state == backgroundTaskRunning {
					d.task.status = aiStageStatus(aiBarThinking)
				}
				a.redraw()
			})
		})
		a.post(func() {
			d := &a.aiSuggestion
			if d.request != ctx || d.task != nil && d.task.state == backgroundTaskCanceled {
				return
			}
			if req.account != lib.listener() {
				a.dropAISuggestion()
				return
			}
			d.offer = a.collectionOffer(lib, req, result)
			pick, name := result.pick, result.name
			if pick.NewName != "" && lib == a.library && lib.can("createPlaylist") {
				name = pick.NewName
			}
			a.finishAISuggestion(ctx, pick, name, err == nil && name != "")
		})
	}()
	return ctx
}

// finishAISuggestion settles the manual dialog, and the folded task if the
// listener put it in the background while the model was working.
func (a *app) finishAISuggestion(request context.Context, pick ai.Suggestion, name string, ok bool) {
	d := &a.aiSuggestion
	if d.request != request {
		return
	}
	defer bump(a.aiRev)
	d.busy = false
	d.stage = aiBarDone
	if ok {
		d.pick, d.name, d.failed = pick, name, false
	} else {
		d.pick, d.failed = ai.Suggestion{}, true
	}
	if task := d.task; task != nil {
		defer bump(a.tasksRev)
		task.cancel = nil
		if ok {
			task.state, task.status = backgroundTaskSucceeded, Tf("Suggests %s", name)
			account, tr, lib, offer := d.account, d.track, d.lib, d.offer
			task.actions = []backgroundTaskAction{{label: T("Add"), accent: true, run: func() {
				if account != lib.listener() {
					return
				}
				if offer != nil {
					if pick.PlaylistID != "" && len(pick.Alternatives) == 0 {
						a.addChoice(offer, pick.PlaylistID)
					} else if d.request == request {
						ensureSignal(&d.open).Set(true)
					}
					return
				}
				a.addSuggestedTrack(lib, tr, pick.PlaylistID, name)
				a.removeBackgroundTask(task)
				if d.task == task {
					ensureSignal(&d.open).Set(false)
					d.task = nil
				}
				a.redraw()
			}}}
		} else {
			task.state, task.status = backgroundTaskFailed, T("Couldn't guess a playlist. Choose one yourself.")
		}
	}
	a.redraw()
}

// foldAISuggestion closes the dialog but keeps the work going in the task
// center, so a slow search does not block the rest of the app.
func (a *app) foldAISuggestion() {
	d := &a.aiSuggestion
	if d.stage == aiBarIdle {
		return
	}
	ensureSignal(&d.open).Set(false)
	d.evidenceOpen = false
	// 已折叠过：再次收起只是关掉重新打开的弹窗，任务卡继续留着。
	if d.task != nil {
		a.redraw()
		return
	}
	summary := T("AI Playlist Suggestion")
	if artists := d.track.ArtistNames(); artists != "" {
		summary += " · " + artists
	}
	task := a.newQuietBackgroundTask(d.track.Name, summary)
	task.kind = backgroundTaskAI
	task.status = aiStageStatus(d.stage)
	request := d.request
	task.open = func() {
		if a.aiSuggestion.request != request {
			return
		}
		ensureSignal(&d.open).Set(true)
		a.redraw()
	}
	task.cancel = func() {
		if d.request != request {
			return
		}
		if d.cancel != nil {
			d.cancel()
		}
		task.state, task.status = backgroundTaskCanceled, T("Canceled")
		task.cancel, task.retry = nil, nil
		a.redraw()
	}
	d.task = task
	a.redraw()
}

// retryAISuggestion asks again for the same song after a failed manual
// request, dropping the failed card if the dialog was folded meanwhile.
func (a *app) retryAISuggestion() {
	d := &a.aiSuggestion
	if d.track.ID == "" {
		return
	}
	tr := d.track
	if d.cancel != nil {
		d.cancel()
	}
	if task := d.task; task != nil {
		a.removeBackgroundTask(task)
	}
	a.openAISuggestion(&tr)
}

// dropAISuggestion cancels the manual request and forgets a folded task.
func (a *app) dropAISuggestion() {
	d := &a.aiSuggestion
	if d.cancel != nil {
		d.cancel()
	}
	if task := d.task; task != nil {
		if task.state == backgroundTaskRunning {
			task.state, task.status = backgroundTaskCanceled, T("Canceled")
			task.cancel = nil
		}
		a.removeBackgroundTask(task)
	}
	a.aiSuggestion = aiSuggestionState{open: d.open}
	ensureSignal(&a.aiRefine.open).Set(false)
	a.aiRefine = aiRefineState{open: a.aiRefine.open}
	ensureSignal(&a.aiSuggestion.open).Set(false)
	a.redraw()
}

func (s *settings) aiModel(override string) string {
	if model := strings.TrimSpace(override); model != "" {
		return model
	}
	return strings.TrimSpace(s.AIModel)
}

func (s *settings) aiReady(override string) bool {
	return strings.TrimSpace(s.AIBaseURL) != "" && s.aiModel(override) != ""
}

func (a *app) aiConfig(override string, web bool) ai.Config {
	key := ""
	if b, err := getAISecret(aiSecretKey); err == nil {
		key = string(b)
	}
	tool := "web_search"
	if strings.Contains(strings.ToLower(a.settings.AIBaseURL), "api.deepseek.com") {
		tool = "deepseek_web_search"
	}
	return ai.Config{
		BaseURL: strings.TrimSpace(a.settings.AIBaseURL), APIKey: key, Model: a.settings.aiModel(override),
		// 仅 native 模式由服务商在服务端联网；其他模式不带工具字段。
		WebSearch: web && a.settings.AIWebProvider == "native", WebSearchTool: tool,
	}
}

// aiWebProvider returns the configured search provider, or nil when the
// listener picked none or a native one.
func (a *app) aiWebProvider() websearch.Provider {
	name := a.settings.AIWebProvider
	if name == "" || name == "off" || name == "native" {
		return nil
	}
	key := ""
	if b, err := getAISecret("ai-web-key-" + name); err == nil {
		key = string(b)
	}
	return newWebProvider(name, key)
}

// aiSearchQuery 只含歌曲信息，不含用户的歌单名；界面也用它展示实际搜了什么。
func aiSearchQuery(song ai.Song) string {
	query := song.Name
	if song.Artists != "" {
		query += " " + song.Artists
	}
	if song.Album != "" {
		query += " " + song.Album
	}
	return query
}

// toWebResults caps the search hits at five and trims each snippet, so the
// search content never crowds out the candidate playlists.
func toWebResults(results []websearch.Result) []ai.WebResult {
	out := make([]ai.WebResult, 0, min(len(results), 5))
	for _, r := range results[:min(len(results), 5)] {
		snippet := r.Snippet
		if runes := []rune(snippet); len(runes) > 400 {
			snippet = string(runes[:400]) + "…"
		}
		out = append(out, ai.WebResult{Title: r.Title, URL: r.URL, Snippet: snippet})
	}
	return out
}

func (a *app) aiSettings(p palette, s *settings, row settingsRow, block settingsBlock) {
	settingsHeading(block, T("AI Connection"), iconSparkles)
	block(T("AI Connection"), func() {
		row(T("Base URL"), T("Any endpoint that answers the OpenAI chat completions protocol."), func() {
			in := draftInput(&s.AIBaseURL)
			in.Key("ai-base-url").Label(T("Base URL")).Style(style.Width(320), style.MaxWidth(style.Percent(60)), style.FontSize(13))
			in.OnChange(func() {
				a.settings.save()
				bump(a.settingEditsRev)
			})
		})
		row(T("Model"), T("Default for all tasks."), func() {
			in := draftInput(&s.AIModel)
			in.Key("ai-model").Label(T("Model")).Style(style.Width(320), style.MaxWidth(style.Percent(60)), style.FontSize(13))
			in.OnChange(func() {
				a.settings.save()
				bump(a.settingEditsRev)
			})
		})
		row(T("API Key"), T("Stored in the operating system credential store, not settings.json."), func() {
			ui.Column().Style(style.Width(320), style.MaxWidth(style.Percent(60)), style.Gap(6)).Children(func() {
				draft := ensureSignal(&a.aiKeyDraft)
				ui.TextInput(draft).Password(true).Key("ai-key").Label(T("API Key")).Style(style.FontSize(13))
				actionButton(T("Save Key")).Key("ai-save-key").Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(func() {
					a.saveAIKey()
				})
				if a.aiStatus != "" {
					ui.Text(a.aiStatus).Style(style.FontSize(11.5), style.TextColor(p.muted))
				}
			})
		})
		row(T("Test Connection"), "", func() {
			actionButton(T("Test Connection")).Key("ai-test").
				Disabled(func() bool {
					a.settingEditsRev.Get()
					return a.aiTesting || !s.aiReady("")
				}).OnClick(func() {
				a.testAIConnection("")
			})
		})
	})
	a.aiModelSettings(row)
	settingsHeading(block, T("AI Playlist Suggestions"), iconSparkles)
	block(T("AI Playlist Suggestions"), func() {
		row(T("Enable AI Suggestions"), T("Let a chat completion service choose one of your own playlists for a song."), func() {
			switchSetting(&s.AIEnabled, "", a.changed).Label(T("Enable AI Suggestions")).Key("ai-enabled")
		})
		// 联网方式：off 关闭；native 让服务商在服务端联网；tavily /
		// anysearch 由应用先搜一次再拼进提示词。
		row(T("Web Search"), T("How the suggestion may look the song up: the service's own search, or an app-side search API. Searching sends the song's name, artists and album only."), func() {
			names := []string{T("Off"), T("Service's own"), "Tavily", "AnySearch"}
			values := []string{"off", "native", "tavily", "anysearch"}
			selected := names[0]
			for index, value := range values {
				if value == s.AIWebProvider || (s.AIWebProvider == "" && value == "off") {
					selected = names[index]
					break
				}
			}
			chosen := ui.NewSignal(selected)
			glassSelect(chosen, names).Key("ai-web-provider").Label(T("Web Search")).Style(style.Width(170)).OnChange(func() {
				for index, name := range names {
					if name == chosen.Peek() {
						if s.AIWebProvider != values[index] {
							// 切换检索服务时清空尚未保存的密钥，避免带给另一家服务。
							a.aiWebKeyDraft, a.aiWebStatus = nil, ""
							s.AIWebProvider = values[index]
						}
						break
					}
				}
				a.changed()
			})
		})
		// 应用侧搜索需要独立的搜索服务密钥；native 模式不需要。
		if s.AIWebProvider == "tavily" || s.AIWebProvider == "anysearch" {
			row(T("Search API Key"), T("Stored in the operating system credential store, not settings.json."), func() {
				ui.Column().Style(style.Width(320), style.MaxWidth(style.Percent(60)), style.Gap(6)).Children(func() {
					draft := ensureSignal(&a.aiWebKeyDraft)
					ui.TextInput(draft).Password(true).Key("ai-web-key").Label(T("Search API Key")).Style(style.FontSize(13))
					actionButton(T("Save Key")).Key("ai-web-save-key").
						Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(func() {
						a.saveAIWebKey()
					})
					if a.aiWebStatus != "" {
						ui.Text(a.aiWebStatus).Style(style.FontSize(11.5), style.TextColor(p.muted))
					}
				})
			})
		}
		row(T("Suggest After Like"), T("After a like, ask for a playlist in the background and show it only when the model is confident."), func() {
			autoSuggest := ui.NewSignal(!s.AIAutoSuggestDisabled)
			glassSwitch(autoSuggest, "").Label(T("Suggest After Like")).Key("ai-auto-suggest").OnChange(func() {
				s.AIAutoSuggestDisabled = !autoSuggest.Peek()
				a.changed()
			})
		})
		autoHelp := T("Add the song to the suggested playlist at once when the model is at least 85 percent sure. You can undo for 10 seconds.")
		if s.AISmartCollection {
			autoHelp = T("Only add a single confident pick that matches local evidence. Undo for 10 seconds.")
		}
		row(T("Add When Confident"), autoHelp, func() {
			switchSetting(&s.AIAutoAdd, "", a.changed).Label(T("Add When Confident")).Key("ai-auto-add")
		})
		if s.AISmartCollection {
			row(T("Sample Songs"), T("Include up to three sample songs per candidate for manual suggestions."), func() {
				a.intSettingSlider("smart-manual-samples", T("Sample Songs"), &s.AIManualSamples, 0, 3, 1)
			})
			row(T("Sample Songs After Like"), T("Include up to three samples per candidate after a like."), func() {
				a.intSettingSlider("smart-auto-samples", T("Sample Songs After Like"), &s.AIAutoSamples, 0, 3, 1)
			})
			return
		}
		// 手动和自动分开设置：手动请求值得多带样本，喜欢后的后台判断默认轻量。
		row(T("Sample Songs"), T("How many songs of each playlist the model may see when you ask for a suggestion. More songs give better picks and use more tokens."), func() {
			a.intSettingSlider("ai-manual-samples", T("Sample Songs"), &s.AIManualSamples, 0, 100, 10)
		})
		row(T("Sample Songs After Like"), T("How many songs of each playlist the automatic suggestion may see after a like. Keeping it low keeps likes fast and cheap."), func() {
			a.intSettingSlider("ai-auto-samples", T("Sample Songs After Like"), &s.AIAutoSamples, 0, 100, 10)
		})
	})
	// 直接注册到设置索引，让搜索“智能收藏”与“歌单画像”也能找到入口。
	a.collectionSettings(row)
	a.aiPreferencesSettings(p, block)
}

// aiPreferencesSettings shows what the AI has learned, one row per preference,
// each removable by hand, and a way to add one without adopting a suggestion.
// 偏好跟随当前激活音源与账号，切换来源后这里看到的是另一份列表。
func (a *app) aiPreferencesSettings(p palette, block settingsBlock) {
	if a.aiPrefs == nil || a.library == nil {
		return
	}
	settingsHeading(block, T("AI Learned Preferences"), iconSparkles)
	block(T("AI Learned Preferences"), func() {
		prefs := a.aiPrefs.forListener(a.library.id, a.library.listener())
		ui.Text(Tf("Keep up to %d preferences per source and account. When full, new entries replace the oldest.", preferenceLimit)).Key("ai-prefs-limit").
			Style(style.FontSize(11.5), style.TextColor(p.muted), style.LineHeight(1.4), style.Margin(8, 16, 8, 16))
		if len(prefs) == 0 {
			// 空态说明偏好从哪来，避免用户以为要在这里凭空配置。
			ui.Text(T("Preferences the AI learns when you adopt an adjusted suggestion show here. Add one to start.")).Key("ai-prefs-empty").
				Style(style.FontSize(12), style.TextColor(p.muted), style.LineHeight(1.4), style.Margin(8, 16, 8, 16))
		}
		for i, pref := range prefs {
			ui.Row().Key(fmt.Sprintf("ai-pref-%d", i)).Style(style.Padding(10, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
				if pref.CoverURL != "" {
					a.cover(pref.CoverURL, 96, 40, 6).Style(style.NoShrink(true))
				}
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
					title := pref.TrackName
					if title == "" {
						title = pref.Text
					}
					if title == "" {
						title = Tf("Preference %d", i+1)
					}
					ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					details := pref.Artists
					if pref.Album != "" {
						if details != "" {
							details += " · "
						}
						details += pref.Album
					}
					if details != "" {
						ui.Text(details).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					}
					if pref.TrackName != "" && pref.Text != "" {
						ui.Text(Tf("You asked: %s", pref.Text)).Style(style.FontSize(12), style.LineHeight(1.35))
					}
					if pref.PlaylistName != "" || !pref.UpdatedAt.IsZero() {
						by := i18n.Ago(pref.UpdatedAt, time.Now())
						if pref.PlaylistName != "" {
							by = Tf("→ %s · %s", pref.PlaylistName, by)
						}
						ui.Text(by).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true))
					}
				})
				iconButton(iconTrash, 15, p.muted, T("Remove")).Key("ai-pref-remove").
					Style(style.Width(28), style.Height(28), style.Radius(7)).OnClick(func() {
					if !a.aiPrefs.remove(a.library.id, a.library.listener(), i) {
						a.say(T("Could not save AI preferences"))
						return
					}
					bump(a.settingsRev)
				})
			})
		}
		// 手动添加默认收起，点开才占一行的位置。
		if !a.aiPrefOpen {
			ui.Row().Key("ai-pref-add-row").Style(style.Padding(8, 16, 12, 16)).Children(func() {
				actionButton(T("Add a Preference")).Key("ai-pref-add").OnClick(func() {
					a.aiPrefOpen = true
					bump(a.settingsRev)
				})
			})
			return
		}
		ui.Row().Key("ai-pref-new").Style(style.Padding(8, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			draft := ensureSignal(&a.aiPrefDraft)
			in := ui.TextInput(draft)
			in.
				Placeholder(T("How should the AI pick playlists?")).Key("ai-pref-draft").
				Label(T("Add a Preference")).
				Style(style.FontSize(13), style.Grow(1), style.MinWidth(0))
			in.OnSubmit(func() {
				a.addAIPreference()
			})
			actionButton(T("Save")).Key("ai-pref-save").
				Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(func() {
				a.addAIPreference()
			})
			actionButton(T("Cancel")).Key("ai-pref-cancel").OnClick(func() {
				a.aiPrefDraft.Set("")
				a.aiPrefOpen = false
				bump(a.settingsRev)
			})
		})
	})
}

// addAIPreference keeps what the listener typed by hand, bound to the active
// source and account like a learned one.
func (a *app) addAIPreference() {
	text := strings.TrimSpace(ensureSignal(&a.aiPrefDraft).Peek())
	if text == "" || a.aiPrefs == nil {
		return
	}
	if !a.aiPrefs.add(Preference{Source: a.library.id, Account: a.library.listener(), Text: text}) {
		a.say(T("Could not save AI preferences"))
		return
	}
	a.aiPrefDraft.Set("")
	a.aiPrefOpen = false
	bump(a.settingsRev)
}

func (a *app) saveAIKey() {
	key := strings.TrimSpace(ensureSignal(&a.aiKeyDraft).Peek())
	if key == "" {
		return
	}
	if err := setAISecret(aiSecretKey, []byte(key)); err != nil {
		a.aiStatus = T("Couldn't save the API key")
		bump(a.settingsRev)
		return
	}
	a.aiKeyDraft.Set("")
	a.aiStatus = T("API key saved")
	bump(a.settingsRev)
}

// saveAIWebKey stores the app-side search provider's key under its own
// secret name, so the AI service key and the search key never mix.
func (a *app) saveAIWebKey() {
	key := strings.TrimSpace(ensureSignal(&a.aiWebKeyDraft).Peek())
	if key == "" {
		return
	}
	name := "ai-web-key-" + a.settings.AIWebProvider
	if err := setAISecret(name, []byte(key)); err != nil {
		a.aiWebStatus = T("Couldn't save the API key")
		bump(a.settingsRev)
		return
	}
	a.aiWebKeyDraft.Set("")
	a.aiWebStatus = T("API key saved")
	bump(a.settingsRev)
}

func (a *app) aiModelSettings(row settingsRow) {
	s := &a.settings
	row(T("Models by task"), T("All tasks share the same connection. Leave a model blank to use the default."), func() {
		label := T("Customize")
		if a.aiModelsOpen {
			label = T("Collapse")
		}
		actionButton(label).Key("ai-models").OnClick(func() {
			a.aiModelsOpen = !a.aiModelsOpen
			bump(a.settingsRev)
		})
	})
	if !a.aiModelsOpen {
		return
	}
	modelRow := func(label string, model *string) {
		row(label, "", func() {
			ui.Row().Key(label).Style(style.Width(320), style.MaxWidth(style.Percent(86)), style.Gap(6), style.Align(style.Center)).Children(func() {
				in := draftInput(model)
				in.Placeholder(T("Default model")).Label(label).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(13))
				in.OnChange(func() {
					a.settings.save()
					bump(a.settingEditsRev)
				})
				actionButton(T("Test")).Label(Tf("Test %s", label)).Disabled(func() bool {
					a.settingEditsRev.Get()
					return a.aiTesting || !s.aiReady(*model)
				}).OnClick(func() { a.testAIConnection(*model) })
			})
		})
	}
	modelRow(T("Playlist suggestions and adjustments"), &s.AICollectionModel)
	if a.extendedAI {
		modelRow(T("Music assistant"), &s.AIChatModel)
		modelRow(T("Personal DJ"), &s.AIDJModel)
		modelRow(T("AI song search"), &s.AISearchModel)
		modelRow(T("Playlist organization"), &s.AIOrganizeModel)
	}
	modelRow(T("Lyric card design"), &s.AICardModel)
	modelRow(T("Stage colors"), &s.AIPaletteModel)
}

func (a *app) testAIConnection(override string) {
	a.aiTesting = true
	a.aiStatus = T("Testing…")
	bump(a.settingsRev)
	cfg := a.aiConfig(override, false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := newAIClient(cfg).Complete(ctx, []ai.Message{{Role: "user", Content: "Reply with OK."}})
		a.post(func() {
			a.aiTesting = false
			if err != nil {
				a.aiStatus = cfg.Model + " · " + Tf("Connection failed: %s", err)
			} else {
				a.aiStatus = cfg.Model + " · " + T("Connection works")
			}
			bump(a.settingsRev)
		})
	}()
}

// settled reports whether the pick can be acted on: 进行中的搜索与判断不给
// 按钮，其余阶段（含未设阶段的旧状态）都算有结果。
func (b *aiBarState) settled() bool {
	return b.stage != aiBarSearching && b.stage != aiBarThinking
}

// aiBarMatches reports whether the bar still belongs to this song: a listener
// who closed it, or a newer like, must not be overwritten by a late result.
func (a *app) aiBarMatches(id string) bool {
	return ensureSignal(&a.aiBar.open).Get() && a.aiBar.track.ID == id
}

// closeAIBar hides the bar for this song, leaving a newer song's bar alone.
func (a *app) closeAIBar(id string) {
	if a.aiBarMatches(id) {
		if a.aiBar.row != nil {
			a.finishCollection(a.aiBar.row, false)
			return
		}
		a.aiBar.open.Set(false)
		a.aiBar = aiBarState{open: a.aiBar.open}
		a.advanceCollection()
		a.redraw()
	}
}

// autoSuggestPlaylist asks for a suggestion after the source confirmed a like.
// 搜索与判断只放在任务队列里，模型有把握才亮出推荐条，没把握就安静收走。
func (a *app) autoSuggestPlaylist(lib *library, tr music.Track) {
	a.requestCollection(lib, tr, a.settings.AIAutoAdd)
}

func (a *app) requestCollection(lib *library, tr music.Track, autoAdd bool) {
	target := a.favoriteTarget(lib, &tr)
	if target.AppOnly || !a.settings.AIEnabled || a.settings.AIAutoSuggestDisabled ||
		!a.settings.aiReady(a.settings.AICollectionModel) {
		return
	}
	if a.aiAsked == nil {
		a.aiAsked = map[string]bool{}
	}
	key := lib.id + "\x00" + lib.listener() + "\x00" + tr.ID
	if a.aiAsked[key] {
		return
	}
	a.aiAsked[key] = true
	req := a.newSuggestionRequest(lib, tr, true)
	ctx, cancel := context.WithCancel(context.Background())
	summary := T("AI Playlist Suggestion")
	if artists := tr.ArtistNames(); artists != "" {
		summary += " · " + artists
	}
	task := a.newQuietBackgroundTask(tr.Name, summary)
	task.kind, task.status = backgroundTaskAI, aiStageStatus(req.stage)
	r := a.collectionRow(lib, tr, music.Playlist{})
	r.task, r.askFailed = task, false
	if a.collections.slots == nil {
		a.collections.slots = make(chan struct{}, 2)
	}
	slots := a.collections.slots
	bump(a.aiRev)
	task.cancel = func() {
		cancel()
		task.state, task.status = backgroundTaskCanceled, T("Canceled")
		task.cancel = nil
		delete(a.aiAsked, key)
		r.task = nil
		a.advanceCollection()
		bump(a.aiRev)
		a.redraw()
	}
	a.redraw()
	go func() {
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return
		}
		if ctx.Err() != nil {
			return
		}
		result, err := req.ask(ctx, func(_ []websearch.Result) {
			a.post(func() {
				if !task.removed && task.state == backgroundTaskRunning {
					task.status = aiStageStatus(aiBarThinking)
					bump(a.aiRev)
					a.redraw()
				}
			})
		})
		a.post(func() {
			if r.task != task {
				return
			}
			r.task = nil
			defer bump(a.aiRev)
			defer a.advanceCollection()
			if task.removed || task.state != backgroundTaskRunning {
				return
			}
			a.dropAIBackgroundTask(task)
			a.redraw()
			if !r.valid(a) || a.favoriteTarget(lib, &tr) != target || !a.settings.AIEnabled || a.settings.AIAutoSuggestDisabled || req.pool.smart != a.settings.AISmartCollection {
				delete(a.aiAsked, key)
				return
			}
			if err != nil {
				delete(a.aiAsked, key)
				r.askFailed = true
				a.aiToast = &ui.Toast{
					ID: "ai-suggest-failed-" + key, Title: T("Couldn't suggest a playlist"), Action: T("Retry"),
					OnAction: func() {
						if r.valid(a) && r.askFailed {
							a.autoSuggestPlaylist(lib, tr)
						}
					}, Timeout: 10 * time.Second,
				}
				bump(a.toastRev)
				return
			}
			pick, name := result.pick, result.name
			if pick.PlaylistID == "" && (pick.NewName == "" || !lib.can("createPlaylist") || a.library != lib) {
				delete(a.aiAsked, key)
				return
			}
			if pick.PlaylistID != "" && (pick.PlaylistID == target.Playlist || pick.Confidence < 0.85 || !writableTarget(lib, pick.PlaylistID)) {
				return
			}
			// 分析期间另一个入口可能已写入。保留普通推荐的调整入口，不对旧收藏提供自动撤销。
			if id := pick.PlaylistID; id != "" {
				job := a.collectionJob(lib, tr.ID, id)
				if job != nil && job.state != collectDone || playlistHasTracks(lib, music.Playlist{ID: id}, []music.Track{tr}) {
					autoAdd = false
				}
			}
			offer := a.collectionOffer(lib, req, result)
			if offer != nil && pick.PlaylistID != "" && !offer.canAdd(pick.PlaylistID) {
				return
			}
			r.bar = &aiBarState{row: r, track: tr, lib: lib, pick: pick, name: name, offer: offer, stage: aiBarDone, sources: result.sources, query: req.query}
			if !autoAdd || !a.settings.AIAutoAdd || !lib.can("removeFromPlaylist") || pick.PlaylistID == "" ||
				offer != nil && (result.supported != pick.PlaylistID || len(pick.Alternatives) > 0) {
				return
			}
			r.bar.busy = true
			a.addToThen(lib, pick.PlaylistID, &tr, func(err error) {
				if !r.valid(a) {
					return
				}
				if err == nil {
					a.finishCollection(r, false)
				} else if r.bar != nil {
					r.bar.busy = false
					if a.aiBar.row == r {
						a.aiBar.busy = false
					}
					bump(a.aiRev)
				}
				if err == nil {
					job := a.collectionJob(lib, tr.ID, pick.PlaylistID)
					if job == nil || job.check {
						a.showAddedSuggestion(tr, name, nil)
						return
					}
					a.showAddedSuggestion(tr, name, func() {
						if !r.valid(a) || a.collectionJob(lib, tr.ID, pick.PlaylistID) != job {
							return
						}
						a.removeFromThen(lib, pick.PlaylistID, &tr, func() {
							if offer != nil && lib.listener() == req.account {
								a.rememberChoice(lib, tr, pick.PlaylistID, name, true)
							}
						})
					})
				}
			})
		})
	}()
}

// dropAIBackgroundTask removes a quiet AI record even while it is still the
// running task; the caller has already stopped its work.
func (a *app) dropAIBackgroundTask(task *backgroundTask) {
	if task == nil || task.removed {
		return
	}
	if task.state == backgroundTaskRunning {
		task.state, task.status = backgroundTaskCanceled, T("Canceled")
		task.cancel = nil
	}
	a.removeBackgroundTask(task)
}

// addSuggested adds what the bar or the dialog suggests, and lets the
// suggestion go, including any record it left in the task center.
func (a *app) addSuggested(lib *library, tr music.Track, pick ai.Suggestion, name string) {
	if task := a.aiSuggestion.task; task != nil {
		a.dropAIBackgroundTask(task)
	}
	if a.aiBar.lib == lib && a.aiBarMatches(tr.ID) {
		a.closeAIBar(tr.ID)
	}
	ensureSignal(&a.aiSuggestion.open).Set(false)
	ensureSignal(&a.aiRefine.open).Set(false)
	a.addSuggestedTrack(lib, tr, pick.PlaylistID, name)
}

func (a *app) addSuggestedTrack(lib *library, tr music.Track, id, name string) {
	a.addToThen(lib, id, &tr, func(err error) {
		if err == nil {
			a.showAddedSuggestion(tr, name, nil)
		}
	})
}

// 回执沿用提交时的歌曲和歌单，切歌、调整下一条推荐都不影响这次结果。
func (a *app) showAddedSuggestion(tr music.Track, name string, undo func()) {
	a.showCollectionReceipt(tr, Tf("Added to %s", name), undo, "ai-added")
}

func (a *app) showCollectionReceipt(tr music.Track, title string, undo func(), kind string) {
	a.aiToast = &ui.Toast{
		ID:          "ai-added-" + tr.Source + "-" + tr.ID,
		Type:        kind,
		Title:       title,
		Description: suggestionSong(tr),
	}
	if undo != nil {
		a.aiToast.Action, a.aiToast.OnAction, a.aiToast.Timeout = T("Undo"), undo, 10*time.Second
	}
	bump(a.toastRev)
}

func suggestionSong(tr music.Track) string {
	if artists := tr.ArtistNames(); artists != "" {
		return tr.Name + "  ·  " + artists
	}
	return tr.Name
}

// closeSuggestion hides the suggestion for this song for the rest of the
// session, as aiAsked already keeps it from being asked again.
func (a *app) closeSuggestion() {
	a.closeAIBar(a.aiBar.track.ID)
}

// 建议跟随点喜欢的那首歌。切到下一首后仍要看得出正要添加哪首。
func (a *app) aiSuggestOverlay(onNowPlaying bool) {
	a.aiRev.Get()
	b := &a.aiBar
	a.pageRev.Get()
	if ensureSignal(&a.collections.open).Get() || onNowPlaying && a.npDrawer.Get() == paneCollections || b.row != nil && !b.row.valid(a) {
		return
	}
	if !ensureSignal(&b.open).Get() {
		return
	}
	size := ui.Current().Size().Get()
	left, bottom := float32(18), float32(playerBarHeight+14)
	if !onNowPlaying {
		left = min(a.sidebarWidth(size.Width)+18, max(18, size.Width-450))
	} else if !a.usesPlayerBar() {
		bottom = 20
	}
	p := a.pal
	if a.npDarkSurface() {
		p = darkPalette
	}
	// 展开后文字覆盖的区域更大，压低底下专辑和歌名的透出。
	opacity := float32(0.82)
	if b.evidenceOpen {
		opacity = 0.96
	}
	g := shellGlass(p.dark, opacity, opacity)
	if b.row != nil {
		for layer := min(2, len(a.readyCollections())-1); layer > 0; layer-- {
			d := float32(layer)
			ui.Box().Key(layer).PassThrough(true).Style(style.Position(style.Absolute), style.Left(left+10*d), style.Bottom(bottom-5*d), style.Width(min(458, size.Width-left-18)-20*d), style.Height(30), style.Radius(14), style.Background(p.sidebar), style.BorderWidth(1), style.BorderColor(p.hairline))
		}
	}
	card := ui.Column().Key("ai-suggestion-bar").Style(style.Position(style.Absolute), style.Left(left), style.Bottom(bottom),
		style.Width(min(458, size.Width-left-18)), style.Radius(18), style.BorderWidth(1), style.BorderColor(g.border), style.TextColor(p.text),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -6, Color: g.shade}))
	a.aiGlass(card, g.tint)
	card.Children(func() {
		if b.row != nil {
			a.collectionStack(p, card, b.row)
		}
		if b.offer != nil && !b.busy {
			ui.Column().Style(style.Padding(12), style.Align(style.Stretch)).Children(func() {
				a.collectionActions(p, b.offer, &b.evidenceOpen, false)
			})
			return
		}
		// 理由向上展开，让添加、调整和关闭的位置保持不动。
		if b.evidenceOpen && b.settled() {
			a.evidencePanel(p, min(208, max(52, size.Height-bottom-148)))
		}
		ui.Row().Style(style.Height(64), style.PaddingX(10), style.Gap(6), style.Align(style.Center)).Children(func() {
			if b.track.Album.ImageURL != "" {
				a.cover(b.track.Album.ImageURL, 96, 42, 10).Style(style.NoShrink(true))
			} else {
				ui.Box().Style(style.Width(42), style.Height(42), style.Radius(10), style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Icon(iconNote).Style(style.Width(18), style.Height(18), style.TextColor(p.muted))
				})
			}
			a.suggestionInfo(p)
			if b.settled() && !b.busy && !b.failed {
				capsuleButton(nil, T("Adjust"), style.Transparent, p.muted).Key("ai-bar-adjust").
					Style(style.PaddingX(8), style.Height(32), style.Hover(style.Background(p.hover))).OnClick(a.openAIRefine)
				capsuleButton(iconPlus, T("Add"), p.accent, p.onAccent).Key("ai-bar-add").
					Style(style.PaddingX(12), style.Gap(4), style.Height(32)).OnClick(func() {
					a.addSuggested(b.lib, b.track, b.pick, b.name)
				})
			}
			iconButton(iconX, 14, p.muted, T("Close")).Key("ai-bar-close").Tooltip(T("Close")).OnClick(a.closeSuggestion)
		})
	})
}

func (a *app) suggestionInfo(p palette) {
	b := &a.aiBar
	title := Tf("AI suggests %s", b.name)
	switch {
	case b.busy:
		title = T("Adding…")
	case b.failed:
		title = T("Couldn't guess a playlist. Choose one yourself.")
	case !b.settled():
		title = aiStageStatus(b.stage)
	}
	hasDetail := b.settled() && (len(b.sources) > 0 || b.pick.Reason != "" || b.query != "")
	var info ui.Element
	if hasDetail {
		detail := T("Evidence")
		if len(b.sources) > 0 {
			detail = Tf("Searched %s", i18n.Pages(len(b.sources)))
		}
		info = ui.ButtonBase().Key("ai-bar-evidence").Label(detail).Description(detail).Checked(b.evidenceOpen).
			Style(style.Radius(8), style.Hover(style.Background(p.hover))).OnClick(func() {
			b.evidenceOpen = !b.evidenceOpen
			bump(a.aiRev)
		})
	} else {
		info = ui.Column()
	}
	info.Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Center), style.PaddingX(5),
		style.Height(46), style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
			ui.Icon(iconSparkles).Style(style.Width(13), style.Height(13), style.TextColor(p.accent), style.NoShrink(true))
			ui.Text(title).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
			if hasDetail {
				arrow := ui.Icon(iconDown).Style(style.Width(12), style.Height(12), style.TextColor(p.muted), style.NoShrink(true))
				if !b.evidenceOpen {
					arrow.Style(style.Rotate(180))
				}
			}
		})
		ui.Text(suggestionSong(b.track)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0)).TooltipTruncated()
	})
}

func (a *app) evidencePanel(p palette, height float32) {
	b := &a.aiBar
	ui.ScrollView().Key("ai-evidence").Style(style.MaxHeight(height), style.Padding(15, 17, 11, 15), style.Gap(12), style.Align(style.Stretch)).Children(func() {
		if b.pick.Reason != "" {
			a.collectionReason(p, b.lib, b.pick, b.name, false)
		}
		if b.query != "" || len(b.sources) > 0 {
			suggestionSources(p, b.query, b.sources)
		}
	})
	ui.Box().Style(style.Height(1), style.Background(p.hairline))
}

// 搜索词和网页单独排在理由末尾，长标题悬停看全。
func suggestionSources(p palette, query string, sources []websearch.Result) {
	ui.Column().Key("sources").Style(style.Gap(3), style.Align(style.Stretch)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			summary := T("No web results")
			if len(sources) > 0 {
				summary = Tf("Searched %s", i18n.Pages(len(sources)))
			}
			ui.Text(summary).Style(style.FontSize(12), style.TextColor(p.muted), style.NoShrink(true))
			if query != "" {
				ui.Text(Tf("Search: %s", query)).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
			}
		})
		for i, src := range sources {
			if src.Title == "" || src.URL == "" {
				continue
			}
			ui.ButtonBase().Key(i).Role(ui.RoleLink).Label(src.Title).
				Style(style.Height(25), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Radius(6), style.Hover(style.Background(p.hover))).
				OnClick(func() { mygo.Shell.OpenExternal(src.URL) }).Children(func() {
				ui.Icon(iconLink).Style(style.Width(13), style.Height(13), style.TextColor(p.accent), style.NoShrink(true))
				ui.Text(src.Title).Style(style.FontSize(12.5), style.TextColor(p.accent), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
			})
		}
	})
}

// aiGlass 给建议条和依据面板上材质：压在深色播放页上时用深色玻璃，
// 否则沿用与播放胶囊同款的玻璃。
func (a *app) aiGlass(e ui.Element, tint style.Color) {
	if a.npDarkSurface() {
		// 深色玻璃配浅色主题时继承来的字色是深色的，标题会看不见。
		e.Style(style.Background(style.RGBA(18, 18, 22, 0.92)), style.TextColor(darkPalette.text))
		a.npDarkGlass(e)
		return
	}
	e.Material(glass.Glass{Style: glass.Regular, Clarity: 0.88, Tint: tint})
}

// aiSampleCount 把设置里的样本数限制在滑块范围内，手改设置文件也不会失控。
func aiSampleCount(value int) int { return min(max(value, 0), 100) }

func (a *app) aiSuggestionDialog() {
	p := a.pal
	d := &a.aiSuggestion
	// 背景点击或 Esc 关闭时，进行中的工作折叠进任务中心，而不是白跑一趟。
	open := ensureSignal(&d.open)
	ui.Watch(open.Get, func(shown, was bool) {
		if was && !shown && d.busy && d.task == nil && d.stage != aiBarIdle {
			a.foldAISuggestion()
		}
	})
	a.dialog(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(420), style.MinHeight(240), style.MaxHeight(560), style.Padding(24), style.Radius(18), style.Gap(14),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		panel.Children(func() {
			ui.DynamicOn(a.aiRev.Get, func(int) {
				ui.Column().Style(style.Gap(12)).Children(func() {
					if offer := d.offer; offer != nil && !d.busy && !d.failed {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							ui.Text(T("AI Playlist Suggestion")).Style(style.Grow(1), style.FontSize(17), style.FontWeight(700))
							iconButton(iconX, 15, p.muted, T("Close")).Key("close").OnClick(func() { a.dismissOffer(offer) })
						})
						a.collectionActions(p, offer, &d.evidenceOpen, true)
						return
					}
					ui.Text(T("AI Playlist Suggestion")).Style(style.FontSize(17), style.FontWeight(700))
					switch {
					case d.busy:
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Spinner().Style(style.FontSize(14), style.TextColor(p.accent)).Label(aiStageStatus(d.stage))
							ui.Text(aiStageStatus(d.stage)).Style(style.FontSize(13), style.TextColor(p.muted))
						})
						if d.query != "" {
							ui.Text(Tf("Search: %s", d.query)).Style(style.FontSize(12), style.TextColor(p.faint))
						}
					case d.failed:
						ui.Text(T("Couldn't guess a playlist. Choose one yourself.")).Style(style.FontSize(13), style.TextColor(p.muted))
						if d.query != "" {
							ui.Text(Tf("Search: %s", d.query)).Style(style.FontSize(12), style.TextColor(p.faint))
						}
					default:
						ui.ScrollView().Key("reason").Style(style.MaxHeight(132), style.Padding(0, 14, 0, 0)).Children(func() {
							a.collectionReason(p, d.lib, d.pick, d.name, false)
						})
						ui.Text(Tf("%d percent confident", int(d.pick.Confidence*100))).Style(style.FontSize(11), style.TextColor(p.faint))
						if d.query != "" || len(d.sources) > 0 {
							pillButton(nil,
								Tf("Evidence · %s", i18n.Pages(len(d.sources))), p.hover.Over(p.bg), p.text).Key("ai-dialog-evidence").OnClick(func() {
								d.evidenceOpen = !d.evidenceOpen
								bump(a.aiRev)
							})
							if d.evidenceOpen {
								ui.ScrollView().Key("evidence").Style(style.MaxHeight(148), style.Padding(0, 14, 0, 0)).Children(func() {
									suggestionSources(p, d.query, d.sources)
								})
							}
						}
					}
					ui.Row().Style(style.Width(372), style.Height(36), style.Gap(10), style.Justify(style.End)).Children(func() {
						pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("ai-cancel").OnClick(func() {
							a.dropAISuggestion()
						})
						if d.busy {
							pillButton(nil, T("Fold"), p.hover.Over(p.bg), p.text).Key("ai-fold").OnClick(func() {
								a.foldAISuggestion()
							})
						} else if d.failed {
							if d.offer != nil {
								capsuleButton(nil, T("Other playlists"), p.hover, p.text).Key("other").OnClick(func() { a.chooseOtherPlaylist(d.offer) })
							}
							// 失败不必关掉弹窗再从头点一遍，原地再问一次。
							pillButton(nil, T("Retry"), p.accent, p.onAccent).Key("ai-suggestion-retry").OnClick(func() {
								a.retryAISuggestion()
							})
						} else {
							pillButton(nil, T("Adjust"), p.hover.Over(p.bg), p.text).Key("ai-suggestion-adjust").OnClick(func() {
								a.openAIRefineFromSuggestion()
							})
							pillButton(nil, T("Add"), p.accent, p.onAccent).Key("ai-add").OnClick(func() {
								if d.account == d.lib.listener() {
									a.addSuggested(d.lib, d.track, d.pick, d.name)
								}
							})
						}
					})
				})
			})
		})
	})

}

// openAIRefine starts the conversation about the suggestion on screen.
func (a *app) openAIRefine() {
	if ensureSignal(&a.aiBar.open).Get() {
		a.openAIRefineFrom(a.aiBar.track, a.aiBar.lib, a.aiBar.pick, a.aiBar.name, a.aiBar.offer)
	}
}

// openAIRefineFromSuggestion starts the same conversation from the manual
// dialog: 手动入口和喜欢后的推荐条用同一套调整流程。
func (a *app) openAIRefineFromSuggestion() {
	d := a.aiSuggestion
	if ensureSignal(&d.open).Get() {
		a.openAIRefineFrom(d.track, d.lib, d.pick, d.name, d.offer)
	}
}

func (a *app) openAIRefineFrom(tr music.Track, lib *library, pick ai.Suggestion, name string, offer *collectionOffer) {
	if lib == nil || offer != nil && !offer.valid() {
		return
	}
	prefs, _ := a.aiPreferenceTexts(lib, tr.ID)
	a.aiRefine = aiRefineState{
		open:  ensureSignal(&a.aiRefine.open),
		offer: offer, account: lib.listener(),
		draft:   ui.NewSignal(""),
		track:   tr,
		lib:     lib,
		history: []ai.Message{{Role: "assistant", Content: suggestionJSON(pick)}},
		pick:    pick,
		name:    name,
		prefs:   prefs,
	}
	a.aiRefine.open.Set(true)
	if offer != nil {
		// 调整沿用最初的候选，避免切歌、重新排序或采样导致上下文变化。
		a.aiRefine.candidates = offer.result.candidates
		return
	}
	draft := a.aiRefine.draft
	pool, samples := a.candidatePool(lib, tr), aiSampleCount(a.settings.AIManualSamples)
	go func() {
		candidates, _ := pool.selectLists(context.Background(), tr, samples)
		a.post(func() {
			if a.aiRefine.draft == draft {
				a.aiRefine.candidates = candidates
				bump(a.aiRev)
			}
		})
	}()
}

// refineSuggestion sends what the listener said, and shows the pick it led
// to.
func (a *app) refineSuggestion() {
	d := &a.aiRefine
	draft := ensureSignal(&d.draft)
	text := strings.TrimSpace(draft.Peek())
	if text == "" || d.busy || len(d.candidates) == 0 || d.lib == nil || d.lib.listener() != d.account {
		return
	}
	d.busy = true
	d.failed = false
	d.history = append(d.history, ai.Message{Role: "user", Content: text})
	draft.Set("")
	bump(a.aiRev)
	cfg := a.aiConfig(a.settings.AICollectionModel, false)
	prefs := d.prefs
	history := slices.Clone(d.history)
	track, candidates := d.track, d.candidates
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		pick, err := ai.Refine(ctx, newAIClient(cfg), ai.RefineInput{
			SuggestInput: ai.SuggestInput{
				Song:        ai.Song{Name: track.Name, Artists: track.ArtistNames(), Album: track.Album.Name},
				Candidates:  candidates,
				Preferences: prefs,
			},
			History: history,
		})
		a.post(func() {
			if d.draft != draft {
				return
			}
			defer bump(a.aiRev)
			d.busy = false
			if err != nil || pick.PlaylistID == "" {
				d.failed = true
				return
			}
			d.history = append(d.history, ai.Message{Role: "assistant", Content: suggestionJSON(pick)})
			d.pick = pick
			d.name = pick.PlaylistID
			for _, c := range d.candidates {
				if c.ID == pick.PlaylistID {
					d.name = c.Name
					break
				}
			}
			var adjustments []string
			for _, message := range d.history {
				if message.Role == "user" {
					adjustments = append(adjustments, message.Content)
				}
			}
			d.learned = strings.Join(adjustments, "\n")
			a.redraw()
		})
	}()
}

// adoptRefined adds the refined pick and learns the listener's words, only
// when they adopt it.
func (a *app) adoptRefined() {
	d := &a.aiRefine
	if d.pick.PlaylistID == "" || d.lib == nil || d.account != d.lib.listener() || d.offer != nil && !d.offer.canAdd(d.pick.PlaylistID) {
		return
	}
	lib, tr, pick := d.lib, d.track, d.pick
	preference := Preference{
		Source:       lib.id,
		Account:      lib.listener(),
		Text:         d.learned,
		TrackID:      tr.ID,
		TrackName:    tr.Name,
		Artists:      tr.ArtistNames(),
		Album:        tr.Album.Name,
		CoverURL:     tr.Album.ImageURL,
		PlaylistID:   pick.PlaylistID,
		PlaylistName: d.name,
	}
	if d.offer != nil {
		a.dismissOffer(d.offer)
	} else {
		if a.aiBar.lib == lib && a.aiBarMatches(tr.ID) {
			a.closeAIBar(tr.ID)
		}
		ensureSignal(&a.aiSuggestion.open).Set(false)
	}
	ensureSignal(&a.aiRefine.open).Set(false)
	remember := d.offer == nil || d.offer.remember
	a.addToThen(lib, pick.PlaylistID, &tr, func(err error) {
		if err != nil || lib.listener() != preference.Account {
			return
		}
		// 歌单确实加入成功才记录采纳，避免失败后把错误结果当作偏好。
		if remember && !a.settings.AIStopLearning && a.aiPrefs != nil && preference.Text != "" && !a.aiPrefs.add(preference) {
			a.say(T("Could not save AI preferences"))
		}
		a.showAddedSuggestion(tr, preference.PlaylistName, nil)
	})
}

// aiPreferenceTexts returns the prompt notes and whether they cover this song.
func (a *app) aiPreferenceTexts(lib *library, trackID string) ([]string, bool) {
	if a.aiPrefs == nil {
		return nil, false
	}
	var out []string
	learned := false
	for _, p := range a.aiPrefs.forListener(lib.id, lib.listener()) {
		learned = learned || (trackID != "" && p.TrackID == trackID)
		var note strings.Builder
		if p.TrackName != "" {
			fmt.Fprintf(&note, "%q", p.TrackName)
			if p.Artists != "" {
				fmt.Fprintf(&note, " by %s", p.Artists)
			}
			if p.Album != "" {
				fmt.Fprintf(&note, " (album: %s)", p.Album)
			}
			note.WriteString(". ")
		}
		fmt.Fprintf(&note, "The listener asked for: %s.", p.Text)
		if p.PlaylistName != "" {
			fmt.Fprintf(&note, " They chose the %q playlist.", p.PlaylistName)
		}
		out = append(out, note.String())
	}
	return out, learned
}

func suggestionJSON(s ai.Suggestion) string {
	name := s.PlaylistID
	return `{"playlist_id":"` + name + `","confidence":` + strconv.FormatFloat(s.Confidence, 'f', 2, 64) + `,"reason":"` + s.Reason + `"}`
}

func (a *app) aiRefineDialog() {
	p := a.pal
	d := &a.aiRefine
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(460), style.Padding(24), style.Radius(18), style.Gap(14),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		panel.Children(func() {
			ui.Column().Style(style.Gap(14)).Children(func() {
				ui.Text(T("Adjust the Suggestion")).Style(style.FontSize(17), style.FontWeight(700))
				ui.DynamicOn(a.aiRev.Get, func(int) {
					// 当前建议收进一张浅底卡片：歌曲、歌单与理由聚在一起，先看清再改。
					ui.Column().Key("ai-refine-now").Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(4), style.Radius(12), style.Background(p.hover.Over(p.bg))).Children(func() {
						ui.Text(d.track.Name).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						ui.ScrollView().Key("reason").Style(style.MaxHeight(138), style.Padding(0, 14, 0, 0)).Children(func() {
							a.collectionReason(p, d.lib, d.pick, d.name, false)
						})
					})
					if d.failed {
						// 失败不清对话，用户可以直接换种说法重试。
						ui.Text(T("Couldn't adjust it. Try saying it another way.")).Key("ai-refine-failed").
							Role(ui.RoleAlert).Style(style.FontSize(12), style.TextColor(style.RGB(184, 54, 54)), style.LineHeight(1.4))
					}
				})
				draft := ensureSignal(&d.draft)
				in := ui.TextInput(draft)
				in.Placeholder(T("Quieter, for the evening")).Key("ai-refine-text").Label(T("How should it change?")).Style(style.FontSize(13)).AutoFocus()
				in.OnSubmit(func() {
					a.refineSuggestion()
				})
				ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
					pillButton(nil, T("Close"), p.hover.Over(p.bg), p.text).Key("ai-refine-cancel").OnClick(func() {
						ensureSignal(&d.open).Set(false)
					})
					ui.Dynamic(func() {
						a.aiRev.Get()
						action := T("Send")
						if d.busy {
							action = T("Thinking…")
						}
						disabled := d.busy || len(d.candidates) == 0 || strings.TrimSpace(draft.Get()) == ""
						fill, ink := p.accent, p.onAccent
						if disabled {
							// 禁用态不能比旁边可点的次操作更抢眼。
							fill, ink = p.hover.Over(p.bg), p.muted
						}
						pillButton(nil, action, fill, ink).Key("ai-refine-send").Disabled(disabled).OnClick(func() {
							a.refineSuggestion()
						})
						// 采用是新建议明确后才出现的主操作，按钮比 Send 更醒目。
						if !d.busy && d.learned != "" {
							pillButton(nil, T("Use This"), p.accent, p.onAccent).Key("ai-refine-adopt").OnClick(func() {
								a.adoptRefined()
							})
						}
					})
				})
			})
		})
	})

}
