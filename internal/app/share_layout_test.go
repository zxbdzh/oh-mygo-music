package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

func chorusDraft() *shareDraft {
	d := &shareDraft{
		track:        music.Track{Source: "fake", ID: "repeat", Name: "Example", Duration: 9000},
		presentation: &sharePresentation{template: "note:sticker"},
		onlineMode:   "clip", timingReliable: true, clipStart: 2 * time.Second, clipEnd: 6 * time.Second,
		selected: map[int]bool{2: true, 5: true},
		edits:    shareEdits{highlight: 6, breaks: map[int]string{5: "青🌊\n一刻"}, message: "PRIVATE_BODY", signature: "PRIVATE_NAME", date: "PRIVATE_DATE"},
	}
	for i, line := range []string{"1", "2", "青🌊一刻", "4", "5", "青🌊一刻"} {
		d.lines = append(d.lines, lyrics.Line{Text: line, At: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second, AtSource: true, EndSource: true})
	}
	return d
}

// 同文副歌按原行引用；只改寄语不换链接，断行、选句与音频改动必须换快照，复制不带换行。
func TestOnlineSharePublicLayoutIdentity(t *testing.T) {
	a, d := newTestApp(), chorusDraft()
	snapshot := func() (string, shareMetadata) {
		t.Helper()
		m, err := a.onlineShareMetadata(d)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(m)
		if err != nil || strings.Contains(string(b), "PRIVATE_") {
			t.Fatal("private card content in request", err)
		}
		key, err := shareRequestSnapshot(m, nil)
		if err != nil {
			t.Fatal(err)
		}
		return key, m
	}
	original, m := snapshot()
	p := m.CardLayout
	if m.Template != "note" || p == nil || p.Variant != "sticker" || p.Highlight == nil || *p.Highlight != 5 || len(p.Breaks) != 1 || p.Breaks[0].Line != 5 || !slices.Equal(p.Breaks[0].Positions, []int{2}) || m.Lyrics[5].Text != "青🌊一刻" {
		t.Fatalf("wrong public card: %+v", p)
	}
	if got := sharecard.Text(a.shareFragment(d)); got != "青🌊一刻\n…\n青🌊一刻" {
		t.Fatalf("edited copy: %q", got)
	}
	d.edits.message = "PRIVATE_NEXT"
	if k, _ := snapshot(); k != original {
		t.Fatal("message changed the link")
	}
	d.edits.breaks[5] = "青\n🌊一刻"
	changed, _ := snapshot()
	if changed == original {
		t.Fatal("public line break did not change identity")
	}
	d.clipStart = 2200 * time.Millisecond
	if k, _ := snapshot(); k == changed {
		t.Fatal("cut did not change identity")
	}
	for name, change := range map[string]func(*shareDraft){
		"focus": func(d *shareDraft) { d.edits.highlight = 3 }, "translation": func(d *shareDraft) { d.presentation.hideTranslation = true },
		"variant": func(d *shareDraft) { d.presentation.template = "note" }, "square": func(d *shareDraft) { d.presentation.square = true },
		"fade": func(d *shareDraft) { d.fadeOutMs = 100 }, "appearance": func(d *shareDraft) { d.presentation.font = "serif" },
	} {
		d = chorusDraft()
		change(d)
		if k, _ := snapshot(); k == original {
			t.Errorf("%s reused unchanged content", name)
		}
	}
	d = chorusDraft()
	d.clipEnd = 5 * time.Second
	if _, err := a.onlineShareMetadata(d); err == nil || !strings.Contains(err.Error(), "6") {
		t.Fatalf("missed exclusive end conflict: %v", err)
	}
	d.onlineMode = "full"
	d.edits.highlight = 1
	d.selected[0] = true
	d.fadeInMs = 300
	_, m = snapshot()
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "fadeInMs") || strings.Contains(string(b), "clipStartMs") || !strings.Contains(string(b), "\"highlight\":0") {
		t.Fatal("lost first line or leaked clip state to full share")
	}
}

// 选句的显示已经结束或选段内没有一个可听到的词时，不能等到发布才报冲突。
func TestOnlineShareClipVisibility(t *testing.T) {
	d := chorusDraft()
	d.selected = map[int]bool{5: true}
	d.lines[5].EndSource = false
	check := func(start, end int, visible bool) {
		t.Helper()
		d.clipStart, d.clipEnd = time.Duration(start)*time.Millisecond, time.Duration(end)*time.Millisecond
		err := d.checkShareClip(int64(start), int64(end))
		if (err == nil) != visible || d.allowCardLine(5) != visible || err != nil && !strings.Contains(err.Error(), "6") {
			t.Fatalf("visibility in [%d,%d) = %v, AI allowed=%v", start, end, err, d.allowCardLine(5))
		}
	}
	check(5999, 6500, true)
	check(6000, 6500, false)
	d.lines[5].Words = []lyrics.Word{{Text: "青🌊", Start: 5 * time.Second, End: 5200 * time.Millisecond},
		{Text: "一刻", Start: 5700 * time.Millisecond, End: 5900 * time.Millisecond}}
	check(5200, 5700, false)
	check(5200, 5701, true)
}

// 中文、表情和组合音标的断点只能落在完整字素间，拒绝前后空行和重复位置。
func TestShareCardLineBreaks(t *testing.T) {
	const raw = "A\u0301海👨‍👧B"
	if got, ok := applyShareBreaks(raw, []int{2, 3, 6}); !ok || got != "A\u0301\n海\n👨‍👧\nB" {
		t.Fatalf("wrong break: %q", got)
	}
	for _, p := range [][]int{{0}, {1}, {4}, {7}, {3, 2}, {2, 2}} {
		if _, ok := applyShareBreaks(raw, p); ok {
			t.Errorf("accepted %v", p)
		}
	}
}

// 旧服务即使返回可播放链接或 204，也不能据此宣称同款卡面可用。
func TestShareCardRequiresLayoutConfirmation(t *testing.T) {
	for _, code := range []int{200, 204, 404, 422} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			if code == 200 {
				json.NewEncoder(w).Encode(shareResult{ID: "old", Status: "ready", URL: "https://example.com/old"})
			}
		}))
		client, err := newShareClient(srv.URL, "fixture", srv.Client())
		if err != nil {
			t.Fatal(err)
		}
		m := shareMetadata{CardLayout: &shareCardLayout{Version: 1}}
		if _, err := client.reuse(context.Background(), m, nil); !errors.Is(err, errShareCardVersion) {
			t.Errorf("reuse %d: %v", code, err)
		}
		if _, err := client.create(context.Background(), "old", m, nil, "", nil, nil, nil); !errors.Is(err, errShareCardVersion) {
			t.Errorf("create %d: %v", code, err)
		}
		if _, err := client.status(context.Background(), "old", true); !errors.Is(err, errShareCardVersion) {
			t.Errorf("get %d: %v", code, err)
		}
		srv.Close()
	}
}
