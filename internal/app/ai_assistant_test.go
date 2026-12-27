package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
)

func assistantTestApp(t *testing.T, handler http.HandlerFunc) (*app, *ui.Tester, chan func()) {
	t.Helper()
	old := getAISecret
	getAISecret = func(string) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { getAISecret = old })
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	a := newTestApp()
	a.extendedAI = true
	a.settings.AIBaseURL, a.settings.AIModel, a.settings.AIChatModel = srv.URL, "base", "music-chat"
	a.settings.AIEnabled = true
	a.account = &music.Account{ID: "listener-A"}
	tr := song("1", "First", "Singer")
	tr.Source, tr.Album.Name, tr.URL = a.id, "Album", "https://private.invalid/token"
	a.pl.Cue([]music.Track{tr, song("2", "Second")})
	a.nowPlaying.Set(true)
	ch := posts(a)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	clickShare(t, tt, T("Music assistant"))
	settled(tt)
	if a.npDrawer.Peek() != paneAssistant || a.assistant.active == nil {
		t.Fatal("assistant did not open in the drawer")
	}
	return a, tt, ch
}

// 旧版的模型配置不能让助理重新占用待播栏，直接请求该页签也应保留原视图。
func TestMusicAssistantHiddenWithSavedModel(t *testing.T) {
	a := newTestApp()
	a.settings.AIEnabled, a.settings.AIChatModel = true, "saved-chat"
	a.pl.Cue([]music.Track{song("1", "First")})
	a.nowPlaying.Set(true)
	a.npDrawer.Set(paneQueue)
	a.choosePane(paneAssistant)
	if a.npDrawer.Peek() != paneQueue || a.assistant.active != nil {
		t.Fatal("hidden assistant replaced the queue")
	}
}

// 自动提示只填入输入框；追问按聊天专用模型请求，写入磁盘的仅是已完成的问答。
func TestMusicAssistantConversation(t *testing.T) {
	type request struct {
		Model    string
		Messages []ai.Message
	}
	reqs := make(chan request, 4)
	a, tt, ch := assistantTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		reqs <- req
		io.WriteString(w, `{"choices":[{"message":{"content":"Listen for the bass."}}]}`)
	})
	state := &a.assistant
	state.load(filepath.Join(t.TempDir(), "chats.json"))
	c := state.active
	clickShare(t, tt, T("What should I listen for in the arrangement?"))
	if len(reqs) != 0 || c.request != nil || c.draft.Peek() == "" {
		t.Fatal("prompt must only prepare an editable question")
	}
	clickShare(t, tt, T("Send"))
	until(t, ch, func() bool { return c.request == nil })
	settled(tt)
	req := wait(t, reqs, "first question")
	payload, _ := json.Marshal(req)
	if req.Model != "music-chat" || len(req.Messages) != 2 || len(c.Turns) != 1 || !strings.Contains(string(payload), "Singer") ||
		strings.Contains(string(payload), "private.invalid") || strings.Contains(string(payload), "listener-A") {
		t.Fatal("wrong model or song metadata")
	}
	clickShare(t, tt, T("Ask about this song…"))
	tt.Type("Explain further")
	tt.Key(0, ui.KeyEnter)
	until(t, ch, func() bool { return c.request == nil })
	req = wait(t, reqs, "follow-up")
	msg := req.Messages
	if len(c.Turns) != 2 || len(msg) != 4 || msg[len(msg)-2].Role != "assistant" ||
		msg[len(msg)-2].Content != c.Turns[0].Answer || msg[len(msg)-1].Content != "Explain further" {
		t.Fatalf("missing previous exchange or input: %+v", msg)
	}
	state.stop()
	var restored musicAssistant
	restored.load(state.path)
	if restored.unreadable || len(restored.chat(c.Song).Turns) != 2 {
		t.Fatal("missing conversation after restart")
	}
	settled(tt)
	clickShare(t, tt, T("Chat history"))
	clickShare(t, tt, Tf("Open chat for %s", "First · Singer"))
	clickShare(t, tt, T("Delete conversation"))
	if len(state.history) != 1 {
		t.Fatal("deleted without confirmation")
	}
	clickShare(t, tt, T("Confirm delete"))
	state.stop()
	restored.load(state.path)
	if restored.unreadable || len(restored.history) != 0 || len(c.Turns) != 0 {
		t.Fatal("deleted conversation survived")
	}
}

// 取消、切歌和切换账号都必须让在途请求失效，失败后可直接编辑原问题。
func TestMusicAssistantInterruptions(t *testing.T) {
	started := make(chan struct{}, 4)
	a, tt, ch := assistantTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		http.Error(w, "secret feedback", http.StatusUnauthorized)
	})
	c := a.assistant.active
	clickShare(t, tt, T("Ask about this song…"))
	tt.Type("What next?")
	clickShare(t, tt, T("Send"))
	wait(t, started, "first request")
	until(t, ch, func() bool { return c.request == nil })
	settled(tt)
	if c.draft.Peek() != "What next?" || c.notice == "" || strings.Contains(c.notice, "secret feedback") {
		t.Fatal("unsafe failure or lost draft")
	}
	clickShare(t, tt, T("Send"))
	wait(t, started, "retry")
	clickShare(t, tt, T("Stop reply"))
	if c.request != nil || c.draft.Peek() != "What next?" {
		t.Fatal("stopping lost the question")
	}
	clickShare(t, tt, T("Send"))
	wait(t, started, "resend")
	a.account = &music.Account{ID: "listener-B"}
	bump(a.pageRev)
	settled(tt)
	other := a.assistant.active
	if other == c || other.draft.Peek() != "" || c.request != nil {
		t.Fatal("old listener is still active")
	}
	clickShare(t, tt, T("Ask about this song…"))
	tt.Type("Other topic")
	clickShare(t, tt, T("Send"))
	wait(t, started, "other listener")
	a.pl.Next()
	settled(tt)
	if other.request != nil || a.assistant.active.Song.ID != "2" || a.assistant.active.draft.Peek() != "" {
		t.Fatal("new song inherited a pending request")
	}
}

// 从助理启动收藏沿用收藏模型和原来的确认步骤，不能直接写入歌单。
func TestMusicAssistantCollectionShortcut(t *testing.T) {
	models := make(chan string, 1)
	a, tt, ch := assistantTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		models <- req.Model
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"playlist_id\":\"10\",\"confidence\":0.9,\"reason\":\"Rhythm\"}"}}]}`)
	})
	a.settings.AICollectionModel = "playlist"
	a.mine = []music.Playlist{{ID: "10", Name: "Walk", Mine: true}}
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{song("3", "Sample")}}, nil
	}
	fake(a).addTo = func(string, []string) error {
		t.Error("wrote a playlist without confirmation")
		return nil
	}
	clickShare(t, tt, T("Suggest playlist"))
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	d := &a.aiSuggestion
	if !d.open.Peek() || d.failed || d.pick.PlaylistID != "10" || !sameTrack(&d.track, a.pl.Current()) ||
		wait(t, models, "collection") != "playlist" {
		t.Fatal("wrong model or suggestion")
	}
}

// 入口复用既有编辑流程，不发制卡请求，也不会切换播放。
func TestMusicAssistantDesignShortcut(t *testing.T) {
	a, tt, _ := assistantTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("shortcut sent a model request")
	})
	clickShare(t, tt, T("Design card"))
	settled(tt)
	d := a.sharing
	if d == nil || !d.open.Peek() || d.advisor == nil || d.advisor.request != nil || !sameTrack(&d.track, a.pl.Current()) {
		t.Fatal("did not open AI picks for the playing song")
	}
}

// 未配置时直达 AI 设置，不能在没有地址的情况下发起请求。
func TestMusicAssistantSetup(t *testing.T) {
	a, _ := stagePreviewSong()
	a.extendedAI = true
	a.npPane.Set(paneLyrics)
	a.settings.AIBaseURL = ""
	tt := ui.NewTester(a.view, 760, 580)
	settled(tt)
	clickShare(t, tt, T("Music assistant"))
	settled(tt)
	clickShare(t, tt, T("Configure AI Connection"))
	settled(tt)
	if a.nowPlaying.Peek() || a.route.page != pageSettings || a.settingsPage != "ai" {
		t.Fatalf("wrong settings destination: %v", a.route)
	}
}

// 更换服务或账号不得读到旧对话，损坏的本地历史不能被新提问覆盖。
func TestMusicAssistantPrivateHistory(t *testing.T) {
	a, _ := stagePreviewSong()
	s := &a.assistant
	a.settings.AIBaseURL = "https://example.invalid/one"
	tr := a.pl.Current()
	first := s.chat(a.assistantSong(tr))
	first.Turns = []assistantTurn{{"question", "answer", "model"}}
	for i := 0; i < 4; i++ {
		first.Turns = append(first.Turns, assistantTurn{"new question", "new answer", "model"})
	}
	messages := first.messages("follow-up")
	if len(messages) != 10 || strings.Contains(messages[1].Content, "\n\nquestion") || messages[2].Content != "new answer" {
		t.Fatal("wrong context window")
	}
	s.remember(first)
	a.settings.AIBaseURL = "https://example.invalid/two"
	if c := s.chat(a.assistantSong(tr)); c == first || len(c.Turns) != 0 {
		t.Fatal("changed connection reused the old chat")
	}
	a.settings.AIBaseURL = "https://example.invalid/one"
	a.account = &music.Account{ID: "different"}
	if c := s.chat(a.assistantSong(tr)); c == first || len(c.Turns) != 0 {
		t.Fatal("changed account reused the old chat")
	}
	path := filepath.Join(t.TempDir(), "chats.json")
	if err := os.WriteFile(path, []byte("[null]"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.load(path)
	a.saveAssistantHistory()
	s.stop()
	if data, err := os.ReadFile(path); err != nil || string(data) != "[null]" || !s.unreadable {
		t.Fatal("damaged history was replaced")
	}
}
