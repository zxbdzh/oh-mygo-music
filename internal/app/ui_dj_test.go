package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func djTestApp(t *testing.T) (*app, *ui.Tester, chan func(), chan string) {
	t.Helper()
	requests := make(chan string, 12)
	a, tt, ch := assistantTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []ai.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 {
			t.Error("invalid DJ request")
			w.WriteHeader(400)
			return
		}
		payload := req.Messages[1].Content
		requests <- req.Model + ":" + payload
		answer := `{"keywords":["test"]}`
		if strings.Contains(payload, "Candidates") {
			answer = `{"order":[2,1]}`
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": ai.Message{Role: "assistant", Content: answer}}}})
	})
	a.settings.AIDJModel = "dj-only"
	a.likedList = []music.Track{song("like", "Favorite"), song("skipped", "Brief listen")}
	a.recentTracks = []music.Track{{ID: "old", Name: "Recent", Source: a.id}}
	a.djSkipped = []music.Track{song("skipped", "Brief listen")}
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{song("1", "In queue"), {ID: "other", Source: "foreign", Name: "Foreign"}, {ID: "hidden", Name: "Unavailable", Unavailable: true}, song("s", "Sea"), song("s", "Duplicate"), song("r", "River"), song("t", "Tree")}}, nil
	}
	clickShare(t, tt, T("Personal DJ"))
	settled(tt)
	return a, tt, ch, requests
}

// 点场景只填入文本。预览不改队列，确认后保留旧队列，调整时也不能误删用户手动插入的同一首歌。
func TestDJPreviewAndRefine(t *testing.T) {
	a, tt, ch, req := djTestApp(t)
	d := a.dj
	clickShare(t, tt, T("Commute"))
	if len(req) > 0 || d.draft.Peek() != T("Commute") {
		t.Fatal("preset sent a request before preview")
	}
	clickShare(t, tt, T("Preview mix"))
	until(t, ch, func() bool { return d.request == nil })
	settled(tt)
	if len(d.preview) != 2 || d.preview[0].ID != "old" || d.preview[1].ID != "like" || len(a.pl.Queue()) != 2 {
		t.Fatalf("preview=%v notice=%s", d.preview, d.notice)
	}
	query, payload := wait(t, req, "queries"), wait(t, req, "ranking")
	if !strings.HasPrefix(query, "dj-only:") || !strings.HasPrefix(payload, "dj-only:") || !strings.Contains(payload, "Sea") || !strings.Contains(payload, "Brief listen") {
		t.Fatalf("incorrect routing or sources: %s", payload)
	}
	for _, private := range []string{"listener-A", "private.invalid", "Foreign", "Unavailable", "Duplicate", "In queue"} {
		if strings.Contains(query+payload, private) {
			t.Fatalf("sent %q", private)
		}
	}
	clickShare(t, tt, Tf("Remove %s", "Favorite"))
	clickShare(t, tt, T("Queue at end"))
	if q := a.pl.Queue(); len(q) != 3 || q[1].ID != "2" || q[2].ID != "old" || d.refills != 0 {
		t.Fatalf("wrong queue: %v", q)
	}
	manual := a.pl.Queue()[2]
	a.pl.PlayNext(manual)
	manualID := a.pl.QueueEntryID(1)
	settled(tt)
	clickShare(t, tt, T("Describe or adjust the mix…"))
	tt.Type("quieter")
	tt.Key(0, ui.KeyEnter)
	until(t, ch, func() bool { return d.request == nil })
	settled(tt)
	if len(d.requests) != 2 || d.requests[1] != "quieter" || len(a.pl.Queue()) != 4 {
		t.Fatalf("not a refinement: %v", d.requests)
	}
	clickShare(t, tt, T("Replace upcoming DJ picks"))
	if q := a.pl.Queue(); len(q) != 5 || a.pl.Current().ID != "1" || a.pl.QueueEntryID(1) != manualID || q[2].ID != "2" || q[3].ID != "s" || q[4].ID != "like" {
		t.Fatalf("manual insertion lost: %v", q)
	}
}

// 只有在明确开启后进入 DJ 曲目才补歌，同一条目多次同步不能重复请求。
func TestDJRefill(t *testing.T) {
	a, tt, ch, requests := djTestApp(t)
	d := a.dj
	clickShare(t, tt, T("Deep focus"))
	clickShare(t, tt, T("Preview mix"))
	until(t, ch, func() bool { return d.request == nil })
	settled(tt)
	clickSettingRole(t, tt, ui.RoleSwitch, T("Auto-fill up to 3 more mixes"))
	settled(tt)
	clickShare(t, tt, T("Play mix next"))
	order, at := a.pl.PlayOrder()
	if at != 0 || len(order) != 4 || order[1] != 2 || order[2] != 3 || order[3] != 1 {
		t.Fatalf("mix did not follow current song: %v", order)
	}
	if d.refills != 3 || len(requests) != 2 {
		t.Fatalf("refills=%d requests=%d", d.refills, len(requests))
	}
	a.pl.JumpQueued(a.pl.QueueEntryID(2))
	a.syncPlayer()
	until(t, ch, func() bool { return d.request == nil })
	settled(tt)
	if q := a.pl.Queue(); len(q) != 6 || q[4].ID != "r" || q[5].ID != "s" || d.refills != 2 || len(requests) != 4 {
		t.Fatalf("refill: %v, %d, %d", q, d.refills, len(requests))
	}
	clickShare(t, tt, Tf("Stop auto-fill (%d left)", 2))
	if d.refills != 0 || len(a.pl.Queue()) != 6 {
		t.Fatal("stop should only stop further requests")
	}
}

// 开启补歌后清空待播，应取消已发出的请求，不在空队列中重新插歌。
func TestDJClearUpcoming(t *testing.T) {
	a, _, ch, _ := djTestApp(t)
	d := a.dj
	d.draft.Set("Focus")
	a.askDJ(d, false)
	until(t, ch, func() bool { return d.request == nil })
	d.autoFill = true
	a.queueDJ(d, d.preview, true)
	a.pl.JumpQueued(a.pl.QueueEntryID(2))
	fn := wait(t, ch, "auto-fill")
	a.pl.ClearUpcoming()
	fn()
	order, at := a.pl.PlayOrder()
	if at != len(order)-1 || d.refills != 0 || d.request != nil {
		t.Fatal("late auto-fill overwrote a cleared queue")
	}
}

// 请求返回前换账号、手动停止或替换队列，迟到结果都不得进入预览或待播。
func TestDJStale(t *testing.T) {
	for _, action := range []string{"account", "cancel", "queue"} {
		t.Run(action, func(t *testing.T) {
			a, tt, ch, _ := djTestApp(t)
			d := a.dj
			d.draft.Set("Focus")
			a.askDJ(d, false)
			fn := wait(t, ch, "DJ preview")
			switch action {
			case "account":
				a.account = &music.Account{ID: "another"}
			case "cancel":
				settled(tt)
				clickShare(t, tt, T("Stop"))
			case "queue":
				a.pl.Cue(slices.Clone(a.pl.Queue()))
			}
			fn()
			if len(d.preview) != 0 || len(a.pl.Queue()) != 2 {
				t.Fatal("obsolete request accepted")
			}
		})
	}
}

// 在真实播放页核对入口、场景、长歌名、窄窗操作区和中英文。
func TestDJFrames(t *testing.T) {
	dir := framesDir(t)
	old := i18n.Language()
	defer i18n.SetLanguage(old)
	i18n.SetLanguage(i18n.Chinese)
	a, _ := stagePreviewSong()
	a.extendedAI = true
	a.npPane.Set(paneLyrics)
	a.settings.AIEnabled = true
	a.settings.AIBaseURL, a.settings.AIModel = "https://example.invalid", "music-assistant"
	tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{Dark: true})
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	clickShare(t, tt, T("Music assistant"))
	settled(tt)
	saveFrame(t, dir, "dj-entry.png", tt.Image())
	clickShare(t, tt, T("Personal DJ"))
	settled(tt)
	saveFrame(t, dir, "dj-moods.png", tt.Image())
	d := a.dj
	d.requests = []string{"下班路上，想听轻快的吉他"}
	d.preview = []music.Track{song("a", "沿海公路", "北岸"), song("b", "等到最后一趟列车驶进开满花的山谷", "纸船与风"), song("c", "晚风", "静海"), song("d", "路灯下", "匿名信"), song("e", "明天见", "河流")}
	bump(a.assistant.rev)
	settled(tt)
	saveFrame(t, dir, "dj-preview.png", tt.Image())
	tt.Resize(760, 580)
	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "dj-small.png", tt.Image())
	i18n.SetLanguage(i18n.English)
	en := ui.NewTester(a.view, 880, 580)
	settled(en)
	saveFrame(t, dir, "dj-en.png", en.Image())
}
