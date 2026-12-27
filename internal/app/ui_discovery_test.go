package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func discoveryTestApp(t *testing.T, answer string) (*app, chan func(), chan string) {
	t.Helper()
	prev := getAISecret
	getAISecret = func(string) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { getAISecret = prev })
	requests := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []ai.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) < 2 {
			t.Errorf("bad request: %v", err)
			w.WriteHeader(400)
			return
		}
		requests <- req.Model + ":" + req.Messages[1].Content
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": ai.Message{Role: "assistant", Content: answer}}}})
	}))
	t.Cleanup(srv.Close)
	a := newTestApp()
	a.extendedAI = true
	a.settings.AIBaseURL, a.settings.AIModel = srv.URL, "base"
	a.settings.AISearchModel, a.settings.AIOrganizeModel = "find", "sort"
	return a, posts(a), requests
}

// 只有显式选择 AI 才转译，模型虚构的曲目和跨源条目不能混入结果。
func TestDiscoverySearch(t *testing.T) {
	a, ch, requests := discoveryTestApp(t, `{"keywords":["雨天","雨天","爵士"],"tracks":[{"id":"invented"}]}`)
	asked := make(chan string, 4)
	fake(a).search = func(q string, k music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- q
		return &music.SearchResult{Tracks: []music.Track{song("1", "小雨", "甲"), {ID: "other", Source: "foreign"}}}, nil
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShare(t, tt, T("Search"))
	tt.Type("rainy music")
	settled(tt)
	clickShare(t, tt, T("Find songs with AI"))
	until(t, ch, func() bool {
		return a.discovery != nil && len(a.discovery.groups) > 0 && !a.discovery.groups[0].page.loading
	})
	settled(tt)
	tracks := a.discovery.groups[0].res.Tracks
	if req := wait(t, requests, "AI"); !strings.HasPrefix(req, "find:") || len(asked) != 2 || <-asked != "雨天" || <-asked != "爵士" || len(tracks) != 1 || tracks[0].ID != "1" || tracks[0].Source != a.id {
		t.Fatalf("search %s got %+v", req, tracks)
	}
	clickShare(t, tt, T("Regular search"))
	if a.route.id != "" || wait(t, asked, "regular query") != "rainy music" {
		t.Fatal("did not return to ordinary search")
	}
}

// 解析异常时拒绝直接把模型返回的外部地址交给音源。
func TestDiscoveryRejectsURL(t *testing.T) {
	a, ch, _ := discoveryTestApp(t, `{"keywords":["https://invalid.example"]}`)
	a.findSongs("anything")
	until(t, ch, func() bool { return a.discovery.cancel == nil })
	if len(a.discovery.groups) != 0 || a.discovery.notice == "" {
		t.Fatal("an invalid response was sent to the source")
	}
}

// 听歌记录只在本地筛选，过期、日期未知和已喜欢的不算匹配。
func TestDiscoveryHistory(t *testing.T) {
	a, ch, requests := discoveryTestApp(t, `{"history":true,"days":90,"unliked":true}`)
	a.account = &music.Account{ID: "listener"}
	a.recent = []music.Track{song("1", "Private"), song("2", "AlsoPrivate"), song("3", "Old"), song("4", "Undated")}
	now := time.Now()
	a.recentAt = map[trackKey]time.Time{{a.id, "1"}: now, {a.id, "2"}: now, {a.id, "3"}: now.AddDate(-1, 0, 0)}
	fake(a).isLiked = func(ids []string) (map[string]bool, error) { return map[string]bool{"2": true}, nil }
	a.findSongs("最近三个月听过但未喜欢")
	until(t, ch, func() bool { return len(a.discovery.groups) > 0 && !a.discovery.groups[0].page.loading })
	tracks := a.discovery.groups[0].res.Tracks
	if strings.Contains(wait(t, requests, "AI"), "Private") || len(tracks) != 1 || tracks[0].ID != "1" {
		t.Fatalf("history result: %+v", tracks)
	}
}

// 未登录时无法核实喜欢状态，不能把整段播放记录都当作未喜欢的歌。
func TestDiscoverySignedOut(t *testing.T) {
	a, ch, _ := discoveryTestApp(t, `{"history":true,"unliked":true}`)
	a.account, a.accountAsked = nil, true
	a.recent = []music.Track{song("1", "Private")}
	a.findSongs("未喜欢")
	until(t, ch, func() bool { return len(a.discovery.groups) > 0 && !a.discovery.groups[0].page.loading })
	if len(a.discovery.groups[0].res.Tracks) > 0 || a.discovery.notice == "" {
		t.Fatal("returned unverified history")
	}
}

// 只有选择全部来源才向第二个音源找歌，同 ID 的两个版本都保留来源。
func TestDiscoveryScope(t *testing.T) {
	a, ch, _ := discoveryTestApp(t, `{"keywords":["night"]}`)
	other := newFakeSource("second")
	addFake(a, other)
	other.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{song("1", "Night")}}, nil
	}
	fake(a).search = other.search
	for _, all := range []bool{false, true} {
		a.settings.SearchAll = all
		a.findSongs("night")
		d := a.discovery
		until(t, ch, func() bool {
			for _, g := range d.groups {
				if g.page.loading {
					return false
				}
			}
			return len(d.groups) > 0
		})
		if len(d.groups) != 1 && !all || len(d.groups) != 2 && all {
			t.Fatalf("all=%v, groups=%d", all, len(d.groups))
		}
		for _, g := range d.groups {
			if len(g.res.Tracks) != 1 || g.res.Tracks[0].Source != g.lib.id {
				t.Fatalf("source lost: %+v", g.res.Tracks)
			}
		}
	}
}

// 离开页面后，迟到的模型回包不能恢复旧搜索。
func TestDiscoveryLeave(t *testing.T) {
	a, ch, requests := discoveryTestApp(t, `{"keywords":["jazz"]}`)
	a.findSongs("night")
	wait(t, requests, "request")
	a.open(route{page: pageHome})
	runPost(t, ch)
	if a.discovery != nil || a.route.page != pageHome {
		t.Fatal("late results restored discovery")
	}
}

// 用真实搜索页面检查窄窗的条件、回退入口与列表。
func TestDiscoveryFrame(t *testing.T) {
	dir := framesDir(t)
	old := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(old)
	a := newTestApp()
	a.route = route{page: pageSearch, kind: music.SearchTracks, id: discoveryID, src: a.id, query: "找一些适合下雨天通勤的歌"}
	a.searched, a.query = a.route, a.route.query
	g := &crossGroup{lib: a.library, epoch: a.pageEpoch}
	g.res.Tracks = []music.Track{song("a", "车窗外的雨", "小满"), song("b", "漫步云间", "蓝岸"), song("c", "海的另一边", "白帆")}
	a.discovery = &songDiscovery{route: a.route, plan: ai.SongQuery{Keywords: []string{"轻爵士", "雨天", "城市民谣"}}, groups: []*crossGroup{g}}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveFrame(t, dir, "find.png", tt.Image())
}
