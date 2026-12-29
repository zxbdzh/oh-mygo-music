package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/websearch"
)

func smartApp(t *testing.T, reply string) (*app, chan func()) {
	saved := getAISecret
	getAISecret = func(string) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { getAISecret = saved })
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}}}})
	}))
	t.Cleanup(srv.Close)
	a := newTestApp()
	a.settings.AIEnabled, a.settings.AISmartCollection = true, true
	a.settings.AIBaseURL, a.settings.AIModel = srv.URL, "test"
	a.settings.AIManualSamples = 0
	a.account = &music.Account{ID: "one"}
	a.mine = []music.Playlist{{ID: "a", Name: "Road", Mine: true}, {ID: "b", Name: "Night", Mine: true}, {ID: "c", Name: "Other", Mine: true}}
	without(a, "playlists")
	return a, posts(a)
}

// 即使模型给了高分，多选也须逐个确认。切歌和关闭记忆不能改变本次写入目标。
func TestSmartMultiAdd(t *testing.T) {
	t.Run("other playlist", testOtherPlaylist)
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.98,"reason":"Fits road"},{"playlist_id":"b","confidence":0.9}]}`)
	a.settings.AIAutoAdd = true
	tr := song("song", "River", "Echo")
	added := make(chan string, 3)
	fake(a).addTo = func(id string, tracks []string) error { added <- id + tracks[0]; return nil }
	a.autoSuggestPlaylist(a.library, tr)
	until(t, ch, func() bool { return a.aiBar.offer != nil })
	o := a.aiBar.offer
	if a.aiBar.busy {
		t.Fatal("ambiguous pick was added automatically")
	}
	a.pl.Cue([]music.Track{song("next", "New")})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		settled(tt)
	}
	before := find(t, tt, Tf("Add to %s", "Road"))
	click(T("Why these?"))
	if after := find(t, tt, Tf("Add to %s", "Road")); before != after {
		t.Fatalf("reasons moved the add button: %v -> %v", before, after)
	}
	click(Tf("Add to %s", "Road"))
	a.addChoice(o, "a")
	until(t, ch, func() bool { return o.added["a"] })
	settled(tt)
	if !a.aiBar.open.Peek() || len(a.aiPrefs.choicesFor(a.library)) != 1 {
		t.Fatal("lost second choice or missing learning")
	}
	click(T("Remember this choice"))
	click(Tf("Add to %s", "Night"))
	until(t, ch, func() bool { return o.added["b"] })
	if a.aiBar.open.Peek() || len(a.aiPrefs.choicesFor(a.library)) != 1 || len(added) != 2 || <-added != "asong" || <-added != "bsong" {
		t.Fatal("duplicate write, wrong song or unrequested learning")
	}
}

// 模型建议新建时预填名字，必须等用户确认才会向音源写入。
func TestSmartNewPlaylistConfirmation(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[],"new_name":"New Roads"}`)
	tr := song("song", "River")
	created := make(chan string, 1)
	fake(a).create = func(name string) (*music.Playlist, error) {
		created <- name
		return &music.Playlist{ID: "new", Name: name}, nil
	}
	a.openAISuggestion(&tr)
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(Tf("Add to %s", Tf("New playlist: %s", "New Roads"))); err != nil {
		t.Fatalf("%v %q", err, tt.Texts())
	}
	settled(tt)
	if !ensureSignal(&a.naming.open).Peek() || a.naming.name != "New Roads" || len(created) > 0 || a.naming.add.ID != "song" {
		t.Fatalf("creation did not wait for confirmation: %+v", a.naming)
	}
	if err := tt.Click(T("Cancel")); err != nil {
		t.Fatal(err)
	}
	if len(created) > 0 {
		t.Fatal("canceling created a playlist")
	}
}

// 对同一首歌模拟一次高分误判，旧模式服从置信度，智能模式应保留人工确认。
func TestSmartAutoAddComparison(t *testing.T) {
	for _, smart := range []bool{false, true} {
		a, ch := smartApp(t, `{"playlist_id":"b","confidence":0.99}`)
		a.settings.AISmartCollection = smart
		a.settings.AIAutoAdd = true
		tr := song("song", "River", "Echo")
		a.playlists["a"] = &music.Playlist{Tracks: []music.Track{song("x", "A", "Echo"), song("y", "B", "Echo")}}
		writes := make(chan string, 1)
		fake(a).addTo = func(id string, _ []string) error { writes <- id; return nil }
		a.autoSuggestPlaylist(a.library, tr)
		until(t, ch, func() bool { return len(a.backgroundTasks) == 0 })
		if smart {
			if a.aiBar.offer == nil || a.aiBar.busy || len(writes) > 0 {
				t.Fatal("high-confidence mismatch must wait for a click")
			}
		} else {
			until(t, ch, func() bool { return a.aiToast != nil })
			if len(writes) != 1 || <-writes != "b" {
				t.Fatal("legacy auto-add changed")
			}
		}
		t.Logf("smart=%t unconfirmed wrong addition=%t", smart, a.aiToast != nil)
	}
}

// 多选后改点“其他歌单”，已加入的目标仍禁用，其他未被模型推荐的歌单仍可选。
func testOtherPlaylist(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.98},{"playlist_id":"b","confidence":0.9}]}`)
	a.autoSuggestPlaylist(a.library, song("song", "River", "Echo"))
	until(t, ch, func() bool { return a.aiBar.offer != nil })
	o := a.aiBar.offer
	o.added["a"], o.pending["b"] = true, true
	// 刚创建的歌单不在本轮候选内，只有用户主动打开选择器才可添加。
	a.mine = append(a.mine, music.Playlist{ID: "d", Name: "Later", Mine: true})
	if o.canChoose("a") || o.canChoose("b") || !o.canChoose("c") || o.canAdd("d") || !o.canChoose("d") {
		t.Fatal("the picker must exclude added and pending playlists but allow new destinations")
	}
	// 选择器会先核对目标歌单，未提供详情意味着查询失败，不能模拟成可写的空歌单。
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id}, nil
	}
	added := make(chan string, 1)
	fake(a).addTo = func(id string, ids []string) error { added <- id + ids[0]; return nil }
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Other playlists")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	for _, name := range []string{"Road", "Night"} {
		if row, ok := tt.AccessNamed(name); !ok || !row.Disabled {
			t.Fatalf("duplicate destination %s was selectable", name)
		}
	}
	if err := tt.Click("Later"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(a.aiPrefs.choices) > 0 })
	if a.aiPrefs.choices[0].PlaylistID != "d" || len(added) != 1 || <-added != "dsong" {
		t.Fatal("wrong correction saved")
	}
}

// 只有用户明确选择且写入成功，才记录其他歌单。关闭学习时也不能影响正常加歌。
func TestSmartManualLearning(t *testing.T) {
	a, ch := smartApp(t, "")
	tr := song("s", "Song", "Echo")
	fake(a).addTo = func(id string, _ []string) error {
		if id == "a" {
			return music.ErrUnsupported
		}
		return nil
	}
	a.addTo(a.library, "a", &tr)
	runPost(t, ch)
	if len(a.aiPrefs.choices) != 0 {
		t.Fatal("failed addition was remembered")
	}
	a.addTo(a.library, "b", &tr)
	runPost(t, ch)
	a.settings.AIStopLearning = true
	a.addTo(a.library, "c", &tr)
	runPost(t, ch)
	choices := a.aiPrefs.choicesFor(a.library)
	if len(choices) != 1 || choices[0].PlaylistID != "b" {
		t.Fatalf("unexpected learning: %+v", choices)
	}
}

// 自动加入需要本地与模型判断一致，向音源撤销成功后同曲不再推荐到原歌单。
func TestSmartUndoAfterSourceSuccess(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.99}]}`)
	a.settings.AIAutoAdd = true
	tr := song("song", "River", "Echo")
	a.rememberChoice(a.library, song("last", "Sky", "Echo"), "a", "Road", false)
	fake(a).addTo = func(id string, ids []string) error { return nil }
	fake(a).removeFrom = func(id string, ids []string) error { return nil }
	a.autoSuggestPlaylist(a.library, tr)
	until(t, ch, func() bool { return a.aiToast != nil })
	if a.aiToast.OnAction == nil {
		t.Fatal("cannot undo automatic add")
	}
	a.aiToast.OnAction()
	if len(a.aiPrefs.choicesFor(a.library)) != 1 {
		t.Fatal("learned before the source confirmed undo")
	}
	until(t, ch, func() bool { return len(a.aiPrefs.choicesFor(a.library)) == 2 })
	if !a.aiPrefs.choicesFor(a.library)[0].Rejected {
		t.Fatal("missing negative feedback")
	}
	for _, c := range a.aiCandidates(a.library, &tr, 0) {
		if c.ID == "a" {
			t.Fatal("suggested the undone playlist")
		}
	}
}

// 画像可在设置中保存；删除一条选择只清掉对应歌曲的本地记录。
func TestSmartProfileAndForget(t *testing.T) {
	a, _ := smartApp(t, "")
	a.settingsQuery = T("Playlist profiles")
	tt := ui.NewTester(a.settingsView, 900, 680)
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		settled(tt)
	}
	click(T("Edit profiles"))
	click("Night")
	field, ok := tt.AccessByRole(ui.RoleTextField, T("Mood"))
	if !ok {
		t.Fatal("missing mood input")
	}
	r := field.Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type("soft")
	click(T("Save"))
	if a.aiPrefs.profile(a.library, "b").Mood != "soft" {
		t.Fatal("profile not saved")
	}
	click(T("Close"))
	a.rememberChoice(a.library, song("1", "River"), "b", "Night", false)
	a.manageCollection(true)
	settled(tt)
	click(Tf("Forget %s", "River"))
	if len(a.aiPrefs.choicesFor(a.library)) != 0 || a.aiPrefs.profile(a.library, "b").Mood != "soft" {
		t.Fatal("forgetting a choice affected the profile")
	}
}

// 对照播放页、窄窗、手动推荐与画像编辑，检查长歌单名和理由展开后的布局。
func TestSmartFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a := newTestApp()
	a.settings.AISmartCollection = true
	a.settings.AIEnabled = true
	a.account = &music.Account{ID: "one"}
	tracks := framesTracks(a)
	tracks[0].Name = "看得见的风"
	a.pl.Cue(tracks[1:])
	a.nowPlaying.Set(true)
	a.mine = []music.Playlist{
		{ID: "a", Name: "下班路上", ImageURL: tracks[1].Album.ImageURL, Mine: true, Tracks: tracks[1:]},
		{ID: "b", Name: "独立流行", ImageURL: tracks[2].Album.ImageURL, Mine: true},
		{ID: "c", Name: "木吉他与城市民谣精选", Mine: true},
	}
	result := suggestionResult{pick: ai.Suggestion{PlaylistID: "a", Reason: "鼓点轻快，和你最近加进来的几首歌节奏很接近。", Alternatives: []ai.Suggestion{
		{PlaylistID: "b", Reason: "主歌里清亮的电吉他和副歌叠起的和声，和这张歌单里的几首独立流行很搭。"},
		{PlaylistID: "c", Reason: "前奏用木吉他托着人声，听起来很柔和。"},
	}}, name: "下班路上"}
	for _, pl := range a.mine {
		result.candidates = append(result.candidates, ai.Candidate{ID: pl.ID, Name: pl.Name})
	}
	o := a.collectionOffer(a.library, suggestionRequest{track: tracks[0], pool: a.candidatePool(a.library, tracks[0]), account: a.listener()}, result)
	a.aiBar = aiBarState{open: ui.NewSignal(true), offer: o, track: o.track, lib: a.library, pick: result.pick, name: result.name, stage: aiBarDone}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "smart-player.png", tt.Image())
	if err := tt.Click(T("Why these?")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "smart-reasons.png", tt.Image())
	a.nowPlaying.Set(false)
	a.settings.Appearance = "light"
	tt.SetDark(false)
	tt.Resize(760, 580)
	o.added["a"] = true
	bump(a.aiRev)
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "smart-light.png", tt.Image())
	a.aiBar.open.Set(false)
	a.aiSuggestion = aiSuggestionState{open: ensureSignal(&a.aiSuggestion.open), offer: o, lib: a.library, account: o.account, track: o.track, pick: result.pick, name: result.name}
	a.aiSuggestion.open.Set(true)
	bump(a.aiRev)
	settled(tt)
	saveFrame(t, dir, "smart-manual.png", tt.Image())
	o.result.sources = []websearch.Result{{Title: "看得见的风 · 专辑介绍", URL: "https://example.com/album"}}
	a.aiSuggestion.query = "看得见的风"
	bump(a.aiRev)
	settled(tt)
	if err := tt.Click(T("Why these?")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "smart-manual-reasons.png", tt.Image())
	tt.Resize(760, 460)
	settled(tt)
	saveFrame(t, dir, "smart-manual-short.png", tt.Image())
	a.aiSuggestion.open.Set(false)
	profile := a.aiPrefs.profile(a.library, "a")
	profile.Genre, profile.Mood, profile.Notes = "独立流行、摇滚", "轻快", "只收录录音室版本"
	a.aiPrefs.setProfile(profile)
	a.manageCollection(false)
	prefs := ui.NewTester(a.settingsView, 880, 620)
	settled(prefs)
	if err := prefs.Click("下班路上"); err != nil {
		t.Fatal(err)
	}
	settled(prefs)
	saveFrame(t, dir, "smart-profile.png", prefs.Image())
	a.aiProfiles.open.Set(false)
	a.settingsPage, a.aiModelsOpen = "ai", true
	a.settings.AIChatModel = "saved-chat"
	models := ui.NewTester(a.settingsView, 880, 940)
	settled(models)
	saveFrame(t, dir, "smart-models.png", models.Image())
	a.settingsQuery = T("Smart collection")
	bump(a.settingsRev)
	settled(prefs)
	saveFrame(t, dir, "smart-entry.png", prefs.Image())
	i18n.SetLanguage(i18n.English)
	a.manageCollection(false)
	a.aiProfiles.name, a.aiProfiles.editing = "Road", &profile
	prefs.Resize(720, 580)
	bump(a.settingsRev)
	settled(prefs)
	saveFrame(t, dir, "smart-profile-en.png", prefs.Image())
}
