package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/websearch"
)

// The song menu offers the AI playlist suggestion when the listener turned it
// on, beside the plain add-to-playlist items.
func TestSongMenuOffersAIPlaylistSuggestion(t *testing.T) {
	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = "https://example.com/v1"
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{song("1", "夜曲", "周杰伦")}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.RightClick("夜曲"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(menuItems(tt), "\n"), T("AI Add to Playlist…")) {
		t.Fatalf("menu = %q", menuItems(tt))
	}
}

// Choosing the AI item shows the model's pick and writes nothing until the
// listener confirms it.
func TestAISuggestionConfirmsBeforeWriting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.account = &music.Account{ID: "listener"}
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{song("1", "夜曲", "周杰伦")}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}

	var added []string
	f := fake(a)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Name: "通勤", Tracks: []music.Track{song("2", "稻香", "周杰伦")}}, nil
	}
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id+":"+strings.Join(tracks, ","))
		return nil
	}

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("夜曲"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("AI Add to Playlist…")); err != nil {
		t.Fatalf("%v; menu = %q", err, menuItems(tt))
	}
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	tt.Frame()

	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "通勤") || !strings.Contains(texts, "适合通勤") {
		t.Fatalf("dialog texts = %q", texts)
	}
	if len(added) != 0 {
		t.Fatalf("wrote before confirming: %v", added)
	}
	if err := tt.Click(T("Add")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(added) == 1 })
	if added[0] != "10:1" {
		t.Errorf("added = %v, want 10:1", added)
	}
}

// A confirmed like asks for a suggestion and shows it until the listener
// answers the bar, instead of letting it expire as a toast.
func TestLikingSuggestsPlaylistAfterSourceConfirms(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}

	liked := false
	f := fake(a)
	f.like = func(id string, on bool) error {
		liked = on
		return nil
	}
	ch := posts(a)
	a.likeCurrent()
	until(t, ch, func() bool { return ensureSignal(&a.aiBar.open).Peek() })
	if !liked {
		t.Fatal("the source was not asked to like the song")
	}
	until(t, ch, func() bool { return a.aiBar.stage == aiBarDone })

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "通勤") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if a.aiToast != nil {
		t.Fatal("the suggestion still moved as a toast")
	}

	var added []string
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id)
		return nil
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(added) == 1 })
	if added[0] != "10" {
		t.Errorf("added = %v, want 10", added)
	}
}

// 从设置侧栏进入 AI 页后，按辅助名称操作开关应更新对应的推荐选项。
func TestAISettingsPageExists(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.settingsView, 780, 900)
	tt.Frame()
	if err := tt.Click(T("AI and Online Sharing")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.settingsPage != "ai" {
		t.Fatalf("settings page = %q, want ai; texts = %q", a.settingsPage, tt.Texts())
	}
	for _, option := range []struct {
		label string
		value *bool
	}{
		{"Enable AI Suggestions", &a.settings.AIEnabled},
		{"Suggest After Like", &a.settings.AIAutoSuggestDisabled},
		{"Add When Confident", &a.settings.AIAutoAdd},
	} {
		before := *option.value
		clickSettingRole(t, tt, ui.RoleSwitch, T(option.label))
		tt.Frame()
		if *option.value == before {
			t.Fatalf("%s did not change", option.label)
		}
	}
}

// 旧配置只需要默认模型；修改收藏模型不应影响创作工具或清空已隐藏的助理配置。
func TestAITaskModelSettings(t *testing.T) {
	models := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		models <- req.Model
		io.WriteString(w, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	defer srv.Close()
	a := newTestApp()
	ch := posts(a)
	a.settingsPage = "ai"
	a.settings.AIChatModel = "saved-chat"
	a.settings.AIBaseURL, a.settings.AIModel = srv.URL, "base"
	if !a.settings.aiReady(" ") || a.settings.aiModel(" ") != "base" {
		t.Fatal("missing default fallback")
	}
	tt := ui.NewTester(a.settingsView, 1040, 960)
	settled(tt)
	if err := tt.Click(T("Customize")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	collection, ok := tt.AccessByRole(ui.RoleTextField, T("Playlist suggestions and adjustments"))
	if !ok {
		t.Fatal("missing task input")
	}
	r := collection.Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type("collect")
	if err := tt.Click(Tf("Test %s", T("Playlist suggestions and adjustments"))); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !a.aiTesting })
	if got := wait(t, models, "test connection"); got != "collect" {
		t.Fatalf("tested model = %q", got)
	}
	var restored settings
	data, err := json.Marshal(a.settings)
	if err != nil || json.Unmarshal(data, &restored) != nil || restored.AIChatModel != "saved-chat" || restored.AICollectionModel != "collect" || restored.aiModel(restored.AICardModel) != "base" {
		t.Fatal("task override did not survive settings round-trip")
	}
}

// The API key goes to the credential store, never into settings.json.
func TestAISettingsSavesKeyOutsideSettings(t *testing.T) {
	a := newTestApp()
	var saved []byte
	real := setAISecret
	setAISecret = func(key string, value []byte) error {
		saved = value
		return nil
	}
	defer func() { setAISecret = real }()

	tt := ui.NewTester(a.settingsView, 780, 1000)
	tt.Frame()
	if err := tt.Click(T("AI and Online Sharing")); err != nil {
		t.Fatal(err)
	}
	settled(tt)

	n, ok := tt.AccessByRole(ui.RoleTextField, T("API Key"))
	if !ok {
		t.Fatalf("no key field; texts = %q", tt.Texts())
	}
	r := n.Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type("sk-secret")
	if err := tt.Click(T("Save Key")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if string(saved) != "sk-secret" {
		t.Fatalf("saved key %q", saved)
	}
	b, _ := json.Marshal(a.settings)
	if strings.Contains(string(b), "sk-secret") {
		t.Fatal("the API key leaked into settings.json")
	}
}

// With auto-add on, a confident suggestion is written and a toast can undo it.
func TestAutoAddCanBeUndone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIAutoAdd = true
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}

	var added []string
	removed := make(chan string, 1)
	f := fake(a)
	f.like = func(id string, on bool) error { return nil }
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id)
		return nil
	}
	f.removeFrom = func(id string, tracks []string) error {
		removed <- id + ":" + tracks[0]
		return nil
	}

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.likeCurrent()
	until(t, ch, func() bool { return a.aiBar.busy })
	a.aiBar = aiBarState{open: ui.NewSignal(true), lib: a.library, track: song("2", "下一首"), name: "旅行"}
	until(t, ch, func() bool { tt.Frame(); _, ok := tt.Find(T("Undo")); return ok })
	if len(added) != 1 || added[0] != "10" || !tt.HasText(suggestionSong(tr)) {
		t.Fatal("receipt does not describe the saved song")
	}

	if !a.aiBarMatches("2") {
		t.Fatal("late automatic add hid the next suggestion")
	}
	settled(tt)
	if err := tt.Click(T("Undo")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, removed, "undo add"); got != "10:1" {
		t.Errorf("undo removed %s, want 10:1", got)
	}
}

// Candidates are the listener's own playlists, without fixed or saved ones,
// and each is cut to the requested samples.
func TestAICandidatesOnlyOwnPlaylists(t *testing.T) {
	a := newTestApp()
	a.mine = []music.Playlist{
		{ID: "1", Name: "通勤", Mine: true},
		{ID: "2", Name: "喜欢", Mine: true, Fixed: true},
		{ID: "3", Name: "收藏", Mine: false},
	}
	f := fake(a)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("1", "a", "b"), song("2", "c", "d")}}, nil
	}

	got := a.aiCandidates(a.library, &music.Track{ID: "x"}, 1)
	if len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("candidates = %+v", got)
	}
	if len(got[0].Samples) != 1 || got[0].Samples[0] != "a - b" {
		t.Errorf("samples = %v", got[0].Samples)
	}
}

// A listener with many playlists has at most twenty sent to the model.
func TestAICandidatesCapAtTwenty(t *testing.T) {
	a := newTestApp()
	for i := range 25 {
		a.mine = append(a.mine, music.Playlist{ID: string(rune('a' + i)), Name: "list", Mine: true})
	}
	if got := a.aiCandidates(a.library, &music.Track{}, 0); len(got) != 20 {
		t.Errorf("candidates = %d, want 20", len(got))
	}
}

// Unliking a song never asks the model for a playlist.
func TestUnlikingDoesNotSuggestPlaylist(t *testing.T) {
	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = "http://127.0.0.1:1"
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}
	a.liked = map[string]bool{tr.ID: true}

	f := fake(a)
	f.like = func(id string, on bool) error { return nil }
	ch := posts(a)
	a.likeCurrent()
	runPost(t, ch)
	if a.aiToast != nil {
		t.Fatal("unliking suggested a playlist")
	}
}

// A suggestion the model is not sure of is not shown after a like.
func TestLowConfidenceLikeShowsNoToast(t *testing.T) {
	asked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(asked)
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.5,"reason":"也许"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}

	f := fake(a)
	f.like = func(id string, on bool) error { return nil }
	ch := posts(a)
	a.likeCurrent()
	runPost(t, ch)
	wait(t, asked, "the AI service")
	if a.aiToast != nil {
		t.Fatal("showed a suggestion below the confidence threshold")
	}
}

// Liking the same song again does not ask the model a second time.
func TestAutoSuggestAsksOncePerSong(t *testing.T) {
	asked := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")

	ch := posts(a)
	a.autoSuggestPlaylist(a.library, tr)
	a.autoSuggestPlaylist(a.library, tr)
	wait(t, asked, "the first AI call")
	runPost(t, ch)
	select {
	case <-asked:
		t.Fatal("asked the model twice for the same song")
	case <-time.After(100 * time.Millisecond):
	}
}

// With MM_FRAMES set, saves the AI settings, the suggestion dialog, the
// persistent bar after a like, and the adjustment dialog.
func TestAIFrames(t *testing.T) {
	dir := framesDir(t)

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = "https://api.example.com/v1"
	a.settings.AIModel = "example-model"
	prefs := ui.NewTester(a.settingsView, 780, 900)
	prefs.Frame()
	if err := prefs.Click(T("AI and Online Sharing")); err != nil {
		t.Fatal(err)
	}
	settled(prefs)
	saveFrame(t, dir, "ai-settings.png", prefs.Image())
	prefs.Resize(640, 900)
	prefs.SetDark(true)
	settled(prefs)
	saveFrame(t, dir, "ai-settings-compact-dark.png", prefs.Image())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	b := newTestApp()
	b.settings.AIEnabled = true
	b.settings.AIBaseURL = srv.URL
	b.settings.AIModel = "m"
	b.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	b.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{song("1", "夜曲", "周杰伦")}}
	b.route = route{page: pagePlaylist, src: "fake", id: "42"}
	f := fake(b)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("2", "稻香", "周杰伦")}}, nil
	}
	ch := posts(b)
	view := ui.NewTester(b.view, 1200, 800)
	view.Frame()
	if err := view.RightClick("夜曲"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(view, T("AI Add to Playlist…")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !b.aiSuggestion.busy })
	settled(view)
	saveFrame(t, dir, "ai-suggestion.png", view.Image())
	if err := view.Click("Adjust"); err != nil {
		t.Fatal(err)
	}
	settled(view)
	saveFrame(t, dir, "ai-suggestion-adjust.png", view.Image())

	// 手动入口搜索中：弹窗直接显示阶段和实际搜索词，不用等结果。
	busy := newTestApp()
	busy.aiSuggestion = aiSuggestionState{
		open: ui.NewSignal(true), busy: true, stage: aiBarSearching, query: "夜曲 周杰伦",
		track: song("1", "夜曲", "周杰伦"), lib: busy.library,
	}
	busyView := ui.NewTester(busy.view, 1200, 800)
	settled(busyView)
	saveFrame(t, dir, "ai-suggestion-searching.png", busyView.Image())

	// 手动入口出结果并展开依据：搜索词和来源都能在弹窗里核对。
	manual := newTestApp()
	manual.aiSuggestion = aiSuggestionState{
		open: ui.NewSignal(true), stage: aiBarDone, evidenceOpen: true,
		track: song("1", "夜曲", "周杰伦"), lib: manual.library,
		query: "夜曲 周杰伦",
		pick:  ai.Suggestion{PlaylistID: "10", Confidence: 0.9, Reason: "适合通勤"},
		name:  "通勤",
		sources: []websearch.Result{
			{Title: "夜曲 - 周杰伦", URL: "https://example.com/song"},
		},
	}
	manualView := ui.NewTester(manual.view, 1200, 800)
	settled(manualView)
	saveFrame(t, dir, "ai-suggestion-evidence.png", manualView.Image())

	// 折叠后由任务卡接管：完成状态给出建议，并保留添加动作。
	folded := newTestApp()
	folded.backgroundTasksOpen = true
	task := folded.newQuietBackgroundTask("夜曲", T("AI Playlist Suggestion")+" · 周杰伦")
	task.kind = backgroundTaskAI
	task.update(task.generation, backgroundTaskSucceeded, Tf("Suggests %s", "通勤"))
	task.actions = []backgroundTaskAction{{label: T("Add"), icon: iconPlus, run: func() {}}}
	foldedView := ui.NewTester(folded.view, 1200, 800)
	settled(foldedView)
	saveFrame(t, dir, "ai-task-card.png", foldedView.Image())

	// 手动入口失败：走真实的失败分支，拍下说明、搜索词和重试按钮。
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	useFakeSearch(t, fakeSearchProvider{results: []websearch.Result{{Title: "夜曲 - 周杰伦", URL: "https://example.com/song"}}})
	failed := newTestApp()
	failed.settings.AIEnabled = true
	failed.settings.AIBaseURL = failSrv.URL
	failed.settings.AIModel = "m"
	failed.settings.AIWebProvider = "tavily"
	failed.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	failed.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{song("1", "夜曲", "周杰伦")}}
	failed.route = route{page: pagePlaylist, src: "fake", id: "42"}
	failedTrack := song("1", "夜曲", "周杰伦")
	failedCh := posts(failed)
	failed.openAISuggestion(&failedTrack)
	until(t, failedCh, func() bool { return !failed.aiSuggestion.busy && failed.aiSuggestion.failed })
	failedView := ui.NewTester(failed.view, 1200, 800)
	settled(failedView)
	saveFrame(t, dir, "ai-suggestion-failed.png", failedView.Image())
	// 点重试后回到搜索阶段，说明重试确实重新发起了请求。
	if err := failedView.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	failedView.Frame()
	saveFrame(t, dir, "ai-suggestion-retrying.png", failedView.Image())

	bar := newTestApp()
	bar.aiBar = aiBarState{open: ui.NewSignal(true), stage: aiBarDone, lib: bar.library,
		track: song("1", "夜曲", "周杰伦"), pick: ai.Suggestion{
			PlaylistID: "10", Confidence: 0.9, Reason: "适合通勤",
		}, name: "通勤", query: "夜曲 周杰伦"}
	barView := ui.NewTester(bar.view, 1200, 800)
	settled(barView)
	saveFrame(t, dir, "ai-suggestion-bar.png", barView.Image())

	if err := barView.Click(T("Adjust")); err != nil {
		t.Fatal(err)
	}
	settled(barView)
	saveFrame(t, dir, "ai-adjust-dialog.png", barView.Image())

	// 依据面板：联网搜到的网页压在最前台，能逐个点开核对。
	ev := newTestApp()
	ev.aiBar = aiBarState{open: ui.NewSignal(true), stage: aiBarDone, evidenceOpen: true, lib: ev.library,
		track: song("1", "夜曲", "周杰伦"), pick: ai.Suggestion{
			PlaylistID: "10", Confidence: 0.9, Reason: "Eve 的日语流行，慢速抒情",
		}, name: "流行 日语歌",
		sources: []websearch.Result{
			{Title: "心予報 - Eve 歌曲介绍", URL: "https://example.com/1"},
			{Title: "Eve Smile 专辑曲目", URL: "https://example.com/2"},
		}}
	evView := ui.NewTester(ev.view, 1200, 800)
	settled(evView)
	saveFrame(t, dir, "ai-evidence.png", evView.Image())

	// 封面页打开时推荐条仍要可见：浏览页此时整个不绘制。
	np := newTestApp()
	np.pl.Cue([]music.Track{song("1", "夜曲", "周杰伦")})
	ensureSignal(&np.nowPlaying).Set(true)
	np.aiBar = aiBarState{open: ui.NewSignal(true), stage: aiBarDone, lib: np.library,
		track: song("1", "夜曲", "周杰伦"), pick: ai.Suggestion{
			PlaylistID: "10", Confidence: 0.9, Reason: "适合通勤",
		}, name: "通勤"}
	npView := ui.NewTester(np.view, 1200, 800)
	settled(npView)
	saveFrame(t, dir, "ai-bar-on-now-playing.png", npView.Image())
}

// 对照切歌后的推荐、展开理由和窄窗曲库，确认推荐仍指向刚喜欢的那首。
func TestSuggestionBarFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a := newTestApp()
	tracks := framesTracks(a)
	tracks[0].Name = "看得见的风"
	tracks[1].Name = "纸船"
	a.pl.Cue(tracks[1:])
	a.pl.SetLyrics(lyrics.Build("[00:00]纸船摇过了河湾\n[00:04]沿着晚风去看海\n[00:09]星光落在船沿", ""))
	a.nowPlaying.Set(true)
	a.aiBar = aiBarState{open: ui.NewSignal(true), lib: a.library, stage: aiBarDone,
		track: tracks[0], pick: ai.Suggestion{PlaylistID: "10", Reason: "木吉他和轻快的鼓点，和歌单里常听的独立流行很搭。"},
		name: "下班路上", sources: []websearch.Result{{Title: "看得见的风 · 专辑介绍", URL: "https://example.com/song"}},
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "ai-liked.png", tt.Image())
	if err := tt.Click(Tf("Searched %s", i18n.Pages(1))); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "ai-reason.png", tt.Image())
	a.aiBar.open.Set(false)
	a.showAddedSuggestion(tracks[0], "下班路上", func() {})
	settled(tt)
	saveFrame(t, dir, "ai-saved-dark.png", tt.Image())
	a.winCtx.CloseToast("")
	a.aiBar.open.Set(true)
	a.aiBar.evidenceOpen = false
	a.aiBar.name = "回家路上的木吉他和独立流行精选"
	a.nowPlaying.Set(false)
	a.settings.Appearance = "light"
	bump(a.settingsRev)
	tt.Resize(760, 580)
	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "ai-light.png", tt.Image())
	a.aiBar.open.Set(false)
	a.showAddedSuggestion(tracks[0], "下班路上", func() {})
	settled(tt)
	saveFrame(t, dir, "ai-saved.png", tt.Image())
}

// With a suggestion showing over Now Playing, the suggestion stays above the
// player bar: its buttons never reach the play button.
func TestSuggestionBarStaysAbovePlayerBar(t *testing.T) {
	np := newTestApp()
	np.pl.Cue([]music.Track{song("1", "夜曲", "Artist")})
	ensureSignal(&np.nowPlaying).Set(true)
	np.aiBar = aiBarState{open: ui.NewSignal(true), stage: aiBarDone, lib: np.library,
		track: song("1", "夜曲", "Artist"), pick: ai.Suggestion{
			PlaylistID: "10", Confidence: 0.9, Reason: "适合通勤",
		}, name: "通勤"}
	tt := ui.NewTester(np.view, 1200, 800)
	settled(tt)
	adjust, ok := tt.Find(T("Adjust"))
	if !ok {
		t.Fatal("no Adjust button on the suggestion bar")
	}
	play, ok := tt.Find(T("Play/Pause"))
	if !ok {
		t.Fatal("no play button on the player bar")
	}
	if bottom := adjust.Y + adjust.H; bottom > play.Y {
		t.Errorf("the suggestion reaches y=%v, the play button starts at y=%v", bottom, play.Y)
	}
}

// Manual suggestions show the search stage, the actual query and the pages
// behind the pick, before the listener confirms it.
func TestManualSuggestionShowsStageQueryAndEvidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	queried := make(chan string, 1)
	useFakeSearch(t, fakeSearchProvider{
		results: []websearch.Result{{Title: "夜曲 - 周杰伦", URL: "https://example.com/song"}},
		queried: queried,
	})

	a := newTestApp()
	a.account = &music.Account{ID: "listener"}
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIWebProvider = "tavily"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{tr}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	var added []string
	f := fake(a)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("2", "稻香", "周杰伦")}}, nil
	}
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id)
		return nil
	}

	ch := posts(a)
	a.openAISuggestion(&tr)
	if a.aiSuggestion.stage != aiBarSearching {
		t.Fatalf("stage = %v, want searching", a.aiSuggestion.stage)
	}
	if !strings.Contains(a.aiSuggestion.query, "夜曲") {
		t.Fatalf("query = %q", a.aiSuggestion.query)
	}
	if q := <-queried; !strings.Contains(q, "夜曲") || strings.Contains(q, "通勤") {
		t.Fatalf("query = %q, want the song only", q)
	}
	until(t, ch, func() bool { return a.aiSuggestion.stage == aiBarThinking })
	until(t, ch, func() bool { return !a.aiSuggestion.busy })

	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "通勤") || !strings.Contains(texts, "适合通勤") {
		t.Fatalf("dialog texts = %q", texts)
	}
	if err := tt.Click(Tf("Evidence · %s", i18n.Pages(1))); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	evidence := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(evidence, "Search: 夜曲 周杰伦") {
		t.Fatalf("query %q missing from evidence: %q", a.aiSuggestion.query, evidence)
	}
	if !strings.Contains(evidence, "夜曲 - 周杰伦") {
		t.Fatalf("evidence texts = %q", tt.Texts())
	}
	if err := tt.Click(T("Add")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(added) == 1 })
	if added[0] != "10" {
		t.Errorf("added = %v, want 10", added)
	}
}

// Folding the manual dialog leaves the work in the task center, where its
// result can be added without reopening the dialog.
func TestFoldingManualSuggestionRunsInTaskCenter(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	useFakeSearch(t, fakeSearchProvider{
		results: []websearch.Result{{Title: "夜曲 - 周杰伦", URL: "https://example.com/song"}},
	})

	a := newTestApp()
	a.account = &music.Account{ID: "listener"}
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIWebProvider = "tavily"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{tr}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	var added []string
	f := fake(a)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("2", "稻香", "周杰伦")}}, nil
	}
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id)
		return nil
	}

	ch := posts(a)
	a.openAISuggestion(&tr)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	until(t, ch, func() bool { return a.aiSuggestion.stage == aiBarThinking })
	tt.Frame()
	if err := tt.Click(T("Fold")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ensureSignal(&a.aiSuggestion.open).Peek() {
		t.Fatal("the dialog stayed open after folding")
	}
	if len(a.backgroundTasks) != 1 || a.backgroundTasks[0].kind != backgroundTaskAI {
		t.Fatalf("tasks = %+v", a.backgroundTasks)
	}
	task := a.backgroundTasks[0]
	if task.title != tr.Name || !strings.Contains(task.summary, T("AI Playlist Suggestion")) {
		t.Fatalf("task = %q / %q", task.title, task.summary)
	}

	unblock()
	until(t, ch, func() bool { return task.state == backgroundTaskSucceeded })
	tt.Frame()
	if task.status != Tf("Suggests %s", "通勤") {
		t.Fatalf("status = %q", task.status)
	}
	if err := tt.Click("Background Tasks (1)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(T("Add")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(added) == 1 })
	if added[0] != "10" || len(a.backgroundTasks) != 0 {
		t.Fatalf("added = %v, tasks = %d", added, len(a.backgroundTasks))
	}
}

// A failed manual suggestion can be retried in place, and the retry clears
// the failure once the model answers.
func TestManualSuggestionRetriesAfterFailure(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{tr}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}

	ch := posts(a)
	a.openAISuggestion(&tr)
	until(t, ch, func() bool { return !a.aiSuggestion.busy && a.aiSuggestion.failed })
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !a.aiSuggestion.busy && a.aiSuggestion.stage == aiBarDone })
	if a.aiSuggestion.failed || a.aiSuggestion.name != "通勤" {
		t.Fatalf("retry kept the failure: failed=%v name=%q", a.aiSuggestion.failed, a.aiSuggestion.name)
	}
}

// A failed auto suggestion says so once and lets a later like ask again.
func TestLikeSuggestionFailureShowsToastAndRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}
	f := fake(a)
	f.like = func(id string, on bool) error { return nil }

	ch := posts(a)
	a.likeCurrent()
	until(t, ch, func() bool { return a.aiToast != nil })
	if a.aiToast.Title != T("Couldn't suggest a playlist") || a.aiToast.Action != T("Retry") {
		t.Fatalf("toast = %+v", a.aiToast)
	}
	if ensureSignal(&a.aiBar.open).Peek() || len(a.backgroundTasks) != 0 {
		t.Fatalf("a failed suggestion left UI behind: bar=%v tasks=%d", a.aiBar.open, len(a.backgroundTasks))
	}
	if len(a.aiAsked) != 0 {
		t.Fatal("a failed suggestion blocked the next attempt")
	}
	// 提示里的重试直接重新发起，不用先取消喜欢再点一次。
	a.aiToast.OnAction()
	if len(a.backgroundTasks) != 1 {
		t.Fatalf("retry did not start a new task: %d", len(a.backgroundTasks))
	}
}

// fakeSearchProvider 是无头测试里的联网桩，只返回预设结果或错误。
type fakeSearchProvider struct {
	results []websearch.Result
	err     error
	queried chan string
}

func (f fakeSearchProvider) Search(ctx context.Context, query string) ([]websearch.Result, error) {
	if f.queried != nil {
		f.queried <- query
	}
	return f.results, f.err
}

// useFakeSearch 把 provider 换成桩，并还原真实实现。
func useFakeSearch(t *testing.T, p websearch.Provider) {
	t.Helper()
	real := newWebProvider
	newWebProvider = func(name, key string) websearch.Provider { return p }
	t.Cleanup(func() { newWebProvider = real })
}

// likingShowsSearchThenEvidence checks that an auto suggestion shows the
// search stage first, then the model's pick with pages the listener can open.
func TestLikingShowsSearchThenEvidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	queried := make(chan string, 1)
	useFakeSearch(t, fakeSearchProvider{
		results: []websearch.Result{{Title: "夜曲 - 周杰伦", URL: "https://example.com/song", Snippet: "一首慢歌"}},
		queried: queried,
	})

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIWebProvider = "tavily"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}

	ch := posts(a)
	f := fake(a)
	f.like = func(id string, on bool) error { return nil }
	a.likeCurrent()

	// 搜索阶段只进任务队列，不弹推荐条挡路。
	until(t, ch, func() bool { return len(a.backgroundTasks) == 1 })
	if ensureSignal(&a.aiBar.open).Peek() {
		t.Fatal("the bar opened before the model answered")
	}
	if a.backgroundTasks[0].kind != backgroundTaskAI ||
		a.backgroundTasks[0].status != T("Searching the web…") {
		t.Fatalf("task = %+v", a.backgroundTasks[0])
	}
	if q := <-queried; !strings.Contains(q, "夜曲") || strings.Contains(q, "通勤") {
		t.Fatalf("query = %q, want the song only", q)
	}
	until(t, ch, func() bool { return a.backgroundTasks[0].status == T("Thinking…") })
	until(t, ch, func() bool { return a.aiBar.stage == aiBarDone })
	if len(a.backgroundTasks) != 0 {
		t.Fatal("the search task stayed after the bar took over")
	}
	if len(a.aiBar.sources) != 1 || a.aiBar.sources[0].URL != "https://example.com/song" {
		t.Fatalf("sources = %+v", a.aiBar.sources)
	}
	if !strings.Contains(a.aiBar.query, "夜曲") {
		t.Fatalf("query = %q", a.aiBar.query)
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	before := find(t, tt, T("Add"))
	if err := tt.Click(Tf("Searched %s", i18n.Pages(1))); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := find(t, tt, T("Add")); before != after {
		t.Fatalf("evidence displaced the Add control: %v -> %v", before, after)
	}
	if !a.aiBar.evidenceOpen {
		t.Fatal("evidence panel did not open")
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "夜曲 - 周杰伦") {
		t.Fatalf("evidence texts = %q", tt.Texts())
	}
}

// lowConfidenceHidesBarWithEvidence checks that a shy suggestion still closes
// its bar even when web search returned pages.
func TestLowConfidenceHidesBarWithEvidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.5,"reason":"也许"}`,
			}}},
		})
	}))
	defer srv.Close()

	useFakeSearch(t, fakeSearchProvider{results: []websearch.Result{{Title: "A", URL: "https://example.com"}}})

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIWebProvider = "tavily"
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}

	ch := posts(a)
	f := fake(a)
	f.like = func(id string, on bool) error { return nil }
	a.likeCurrent()
	// 低置信度：搜索与判断都留在任务队列里，结束后整条安静收走。
	until(t, ch, func() bool { return len(a.backgroundTasks) == 1 })
	until(t, ch, func() bool { return len(a.backgroundTasks) == 0 })
	if ensureSignal(&a.aiBar.open).Peek() {
		t.Fatal("low-confidence bar stayed open")
	}
}

// 手动与自动建议各用各的样本数，并在重启后保留；显式设成 0 不能退回默认值。
func TestAISamplePreferences(t *testing.T) {
	userDataPath, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, userDataPath) })
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}

	loaded := loadSettings()
	if loaded.AIManualSamples != 100 || loaded.AIAutoSamples != 0 {
		t.Fatalf("defaults = %d / %d", loaded.AIManualSamples, loaded.AIAutoSamples)
	}
	preferences := defaultSettings()
	preferences.AIManualSamples, preferences.AIAutoSamples, preferences.path = 0, 30, path
	if err := preferences.save(); err != nil {
		t.Fatal(err)
	}
	loaded = loadSettings()
	if loaded.AIManualSamples != 0 || loaded.AIAutoSamples != 30 {
		t.Fatalf("restored samples %d / %d", loaded.AIManualSamples, loaded.AIAutoSamples)
	}
	// 旧配置没有这两个字段，应拿到默认值而不是 0。
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded = loadSettings()
	if loaded.AIManualSamples != 100 || loaded.AIAutoSamples != 0 {
		t.Fatalf("legacy settings lost the sample defaults: %d / %d", loaded.AIManualSamples, loaded.AIAutoSamples)
	}
}

// 手动建议按手动样本数给模型看歌，喜欢后的建议按自动样本数。
func TestAISampleCountsReachTheModel(t *testing.T) {
	bodies := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies <- string(body)
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AICollectionModel = "sort"
	a.settings.AIManualSamples, a.settings.AIAutoSamples = 2, 1
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	tr := song("1", "夜曲", "周杰伦")
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "List", Tracks: []music.Track{tr}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	f := fake(a)
	f.playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{
			song("s1", "第一首"), song("s2", "第二首"), song("s3", "第三首"),
		}}, nil
	}

	ch := posts(a)
	a.openAISuggestion(&tr)
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	manual := <-bodies
	if !strings.Contains(manual, `"model":"sort"`) || !strings.Contains(manual, "第一首") || !strings.Contains(manual, "第二首") || strings.Contains(manual, "第三首") {
		t.Fatalf("manual samples = %q", manual)
	}

	a.pl.Cue([]music.Track{tr})
	a.account = &music.Account{ID: "1"}
	f.like = func(id string, on bool) error { return nil }
	a.likeCurrent()
	until(t, ch, func() bool { return ensureSignal(&a.aiBar.open).Peek() })
	auto := <-bodies
	if !strings.Contains(auto, `"model":"sort"`) || !strings.Contains(auto, "第一首") || strings.Contains(auto, "第二首") {
		t.Fatalf("auto samples = %q", auto)
	}
}

// TestAICandidatesLoadsPlaylistsWhenTheSourceNeverStarted 检查从非活动源播放的歌
// 也能拿到候选：这类库没打开过侧栏，lib.mine 一直是空的，界面只会显示"没猜出来"。
func TestAICandidatesLoadsPlaylistsWhenTheSourceNeverStarted(t *testing.T) {
	a := newTestApp()
	f := fake(a)
	f.playlists = func() ([]music.Playlist, error) {
		return []music.Playlist{
			{ID: "10", Name: "通勤", Mine: true},
			{ID: "11", Name: "收藏的", Mine: false},
			{ID: "12", Name: "我喜欢听的音乐", Mine: true, Fixed: true},
		}, nil
	}

	got := a.aiCandidates(a.library, &music.Track{Name: "夜曲"}, 0)
	if len(got) != 1 || got[0].ID != "10" {
		t.Fatalf("candidates = %+v, want only the listener's own playlist", got)
	}
}

// TestAICandidatesKeepsTheLoadedLists 检查已加载的歌单列表不再多拉一次，
// 建议请求不该每次都问来源要一遍歌单。
func TestAICandidatesKeepsTheLoadedLists(t *testing.T) {
	a := newTestApp()
	f := fake(a)
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	asked := false
	f.playlists = func() ([]music.Playlist, error) {
		asked = true
		return nil, nil
	}

	if got := a.aiCandidates(a.library, &music.Track{Name: "夜曲"}, 0); len(got) != 1 || asked {
		t.Fatalf("candidates = %+v, asked = %v", got, asked)
	}
}
