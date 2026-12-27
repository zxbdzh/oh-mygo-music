package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/ai"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/sharecard"
)

// 摘录的授权按次消费，行数和字数必须同时合规，锁定后连同文副歌也按时间排除。
func TestShareCardExcerptLimits(t *testing.T) {
	a, d := newTestApp(), chorusDraft()
	d.clipStart = 3 * time.Second
	if _, err := a.cardPrompt(d, "", map[int]bool{2: true}); err == nil {
		t.Fatal("accepted the other chorus outside the clip")
	}
	d.clipStart, d.clipEnd = 0, 0
	for _, tc := range []struct {
		n, total int
		allowed  bool
	}{{8, 300, true}, {8, 301, false}, {9, 9, false}, {0, 0, false}} {
		d.lines = make([]lyrics.Line, tc.n)
		excerpt := map[int]bool{}
		for i := range d.lines {
			excerpt[i] = true
			d.lines[i].Text = "甲"
		}
		if tc.n != 0 {
			d.lines[0].Text += strings.Repeat("海", tc.total-tc.n)
		}
		input, err := a.cardPrompt(d, "", excerpt)
		if (err == nil) != tc.allowed || tc.allowed && len(input.Excerpt) != tc.n {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

// 两句同文且切点落在词间时，只能送出后半句；建议断点要映射回第二句的原位置。
func TestShareCardClippedExcerpt(t *testing.T) {
	a, d := newTestApp(), chorusDraft()
	d.selected = map[int]bool{5: true}
	d.lines[5].Words = []lyrics.Word{
		{Text: "青🌊", Start: 5 * time.Second, End: 5500 * time.Millisecond},
		{Text: "一刻", Start: 5500 * time.Millisecond, End: 6 * time.Second},
	}
	d.clipStart = 5500 * time.Millisecond
	input, err := a.cardPrompt(d, "", d.selected)
	if err != nil || len(input.Excerpt) != 1 || input.Excerpt[0] != (cardQuote{5, "一刻"}) || input.Lengths[0] != 2 {
		t.Fatalf("wrong excerpt: %+v, %v", input, err)
	}
	p := cardProposal{Breaks: []shareLineBreak{{5, []int{1}}}}
	trial, err := a.composeCard(d, p, cardParts{breaks: true})
	if err != nil || trial.edits.breaks[5] != "青🌊一\n刻" || p.Breaks[0].Positions[0] != 1 {
		t.Fatalf("break did not map back to the original line: %+v, %v", trial, err)
	}
}

// 模型只能引用本次允许的行，不能换字、越权或用同一构图凑数。
func TestShareCardSuggestionBounds(t *testing.T) {
	in := cardPrompt{Templates: []string{"chat", "chat:mint", "book", "minimal"}, Excerpt: []cardQuote{{5, "青🌊一刻"}}}
	const reply = `[{"template":"book","lines":[2],"reason":"outside"},
 {"template":"chat:bad","reason":"bad variant"},{"template":"book","reason":"rewrite","text":"new"},
 {"template":"book","reason":"bad break","breaks":[{"line":5,"positions":[4]}]},
 {"template":"chat:mint","reason":"one","lines":[5],"highlight":5,"breaks":[{"line":5,"positions":[2]}]},
 {"template":"chat","reason":"duplicate"},{"template":"minimal","reason":"two"}]`
	if got := cardSuggestions(in, reply); len(got) != 2 || got[0].Template != "chat:mint" || got[1].Template != "" {
		t.Fatalf("bad suggestions: %+v", got)
	}
	in.Excerpt = nil
	if got := cardSuggestions(in, reply); len(got) != 2 || got[0].Template != "chat" || len(got[0].Lines) > 0 {
		t.Fatalf("accepted an unapproved quote: %+v", got)
	}
}

// 真正通过本机 HTTP 发起推荐；只送本次摘录和想法，换次及旧响应都不能覆盖新编辑。
func TestShareCardRequestPrivacy(t *testing.T) {
	a, d := newTestApp(), chorusDraft()
	a.sharing = d
	d.open = ui.NewSignal(true)
	defer d.closeSheet()
	posted := posts(a)
	s := &cardAdvisor{idea: ui.NewSignal("IDEA_ONCE"), excerpt: map[int]bool{5: true}}
	d.advisor = s
	saved := getAISecret
	getAISecret = func(string) ([]byte, error) { return nil, nil }
	defer func() { getAISecret = saved }()
	calls := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string       `json:"model"`
			Messages []ai.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 || body.Model != "designer" {
			t.Error("unexpected request", err)
			w.WriteHeader(400)
			return
		}
		calls <- body.Messages[1].Content
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `[{"template":"minimal","reason":"calm"}]`}}}})
	}))
	defer server.Close()
	a.settings.AIBaseURL, a.settings.AIModel = server.URL, "test"
	a.settings.AICardModel = "designer"
	a.settings.AIEnabled = false
	a.requestCardIdeas(d)
	if s.request != nil || len(calls) != 0 {
		t.Fatal("disabled request")
	}
	a.settings.AIEnabled = true
	a.requestCardIdeas(d)
	first := wait(t, calls, "first request")
	until(t, posted, func() bool { return s.request == nil })
	if strings.Contains(first, "PRIVATE_") || !strings.Contains(first, "IDEA_ONCE") || strings.Count(first, "青🌊一刻") != 1 || !strings.Contains(first, `"line":5`) || len(s.options) != 1 || s.options[0].thumb == nil || d.inShareTrial() {
		t.Fatalf("wrong first request or preview: %s", s.notice)
	}
	a.requestCardIdeas(d)
	second := wait(t, calls, "next request")
	d.edits.message = "CHANGED"
	d.renderSerial++
	until(t, posted, func() bool { return s.request == nil })
	if strings.Contains(second, "PRIVATE_") || strings.Contains(second, "IDEA_ONCE") || strings.Contains(second, "青🌊一刻") || strings.Contains(second, "excerpt") || len(s.options) != 0 || d.edits.message != "CHANGED" {
		t.Fatal("stale suggestion or reused permission")
	}
}

// 只采用版式保留手写寄语；试排、按住对照和缺失行依赖都不允许发布，撤销恢复整份原稿。
func TestShareCardTrialActions(t *testing.T) {
	a, d := newTestApp(), chorusDraft()
	a.sharing = d
	d.open = ui.NewSignal(true)
	defer d.closeSheet()
	a.settings.path = filepath.Join(t.TempDir(), "prefs.json")
	posted := posts(a)
	d.thumbOrder = []string{""}
	s := &cardAdvisor{idea: ui.NewSignal(""), options: []cardProposal{{Template: "", Reason: "quiet", Message: "suggested", Lines: []int{3, 5}, Breaks: []shareLineBreak{{Line: 3, Positions: []int{1}}}}}}
	d.advisor = s
	d.lines[3].Text = "乙丙"
	original := sharecard.Text(a.shareFragment(d))
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(320), style.Gap(8)).Children(func() { ui.Dynamic(func() { a.shareRev.Get(); a.shareAIPanel(d, 300) }) })
	}, 360, 800)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(Tf("Try %s", T("Minimal")))
	until(t, posted, func() bool { return s.trial != nil && !s.trial.rendering })
	tt.Frame()
	if s.trial.preview == nil || s.trial.edits.message != "PRIVATE_BODY" || s.trial.clipStart != 2*time.Second || s.trial.clipEnd != 6*time.Second || s.trial.selected[3] || !s.trial.selected[2] {
		t.Fatalf("changed saved selection: %v", s.trial.renderError)
	}
	r, ok := tt.Find(T("Hold for original"))
	if !ok {
		t.Fatal("no compare action")
	}
	tt.Press(r.Center(), 0)
	tt.Frame()
	if a.sharePreviewDraft(d) != d || !a.prepareOnlineCardOutput(d, shareOutputSaveImage) || !a.prepareOnlineCardOutput(d, shareOutputCopyLink) || d.onlinePublishing || sharecard.Text(a.shareFragment(d)) != original {
		t.Fatal("comparison bypassed the trial")
	}
	tt.Release(r.Center())
	tt.Frame()
	if a.sharePreviewDraft(d) == d {
		t.Fatal("did not leave comparison")
	}
	click(T("Line Breaks"))
	if s.trial.renderError == nil || d.selected[3] {
		t.Fatal("dependency silently selected another line")
	}
	click(T("Suggested lines"))
	until(t, posted, func() bool { return !s.trial.rendering })
	tt.Frame()
	if s.trial.edits.breaks[3] != "乙\n丙" || d.edits.breaks[3] != "" {
		t.Fatal("trial modified original")
	}
	click(T("Cancel"))
	if d.inShareTrial() || d.selected[3] || d.onlineRevision != 0 {
		t.Fatal("cancel applied a suggestion")
	}
	click(Tf("Try %s", T("Minimal")))
	until(t, posted, func() bool { return !s.trial.rendering })
	tt.Frame()
	click(T("Apply"))
	if d.inShareTrial() || d.presentation.template != "" || d.edits.message != "PRIVATE_BODY" || d.edits.signature != "PRIVATE_NAME" || !d.selected[2] || d.clipEnd != 6*time.Second {
		t.Fatal("layout changed private content or clip")
	}
	click(T("Undo suggestion"))
	if d.presentation.template != "note:sticker" || d.edits.breaks[5] != "青🌊\n一刻" || s.undo != nil {
		t.Fatal("undo did not restore original")
	}
	until(t, posted, func() bool { return !d.rendering })
}
