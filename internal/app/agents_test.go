package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/mcp"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
)

// agentApp is a test app for agents' calls, which answer without waiting for
// songs to load, and what it posts to the main thread.
func agentTestApp(t *testing.T) (*app, chan func()) {
	t.Helper()
	settle := agentSettle
	agentSettle = 0
	t.Cleanup(func() { agentSettle = settle })
	a := newTestApp()
	a.libs[0].account = &music.Account{ID: "me", Name: "Me"}
	return a, posts(a)
}

// agentTool calls a tool as Claude Code would, serving the main thread
// meanwhile, and returns what it answered, and whether as an error.
func agentTool(t *testing.T, a *app, ch chan func(), name, args string) (string, bool) {
	t.Helper()
	done := make(chan *mcp.ToolResult, 1)
	go func() {
		s := &mcp.Session{Client: mcp.Implementation{Name: "claude-code"}}
		r, err := a.agentCall(context.Background(), s, name, json.RawMessage(args))
		if err != nil {
			r = &mcp.ToolResult{Content: []mcp.Content{mcp.Text(err.Error())}, IsError: true}
		}
		done <- r
	}()
	for {
		select {
		case r := <-done:
			return r.Content[0].Text, r.IsError
		case fn := <-ch:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never answered", name)
		}
	}
}

// refsIn finds the refs an answer gives, in order.
func refsIn(t *testing.T, answer string) []string {
	t.Helper()
	var refs []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if r, ok := v["ref"].(string); ok {
				refs = append(refs, r)
			}
			for _, k := range []string{"sources", "results", "songs", "items"} {
				walk(v[k])
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	var v any
	if err := json.Unmarshal([]byte(answer), &v); err != nil {
		t.Fatalf("not JSON: %s", answer)
	}
	walk(v)
	return refs
}

// queued returns the IDs of the queue, in play order.
func queued(a *app) []string {
	order, _ := a.pl.PlayOrder()
	var ids []string
	for _, i := range order {
		ids = append(ids, a.pl.Queue()[i].ID)
	}
	return ids
}

// searching makes the fake source find songs for any query.
func searching(a *app, tracks ...music.Track) {
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		if offset > 0 {
			return &music.SearchResult{}, nil
		}
		return &music.SearchResult{Tracks: slices.Clone(tracks)}, nil
	}
}

// Playing by a query plays the song the search finds first, and the toast says
// which agent did it.
func TestAgentPlaysQuery(t *testing.T) {
	a, ch := agentTestApp(t)
	searching(a, song("1", "Bohemian Rhapsody", "Queen"), song("2", "Under Pressure", "Queen"))
	out, isErr := agentTool(t, a, ch, "play", `{"query":"bohemian rhapsody"}`)
	if isErr {
		t.Fatal(out)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" {
		t.Fatalf("playing %v", cur)
	}
	if got := queued(a); !slices.Equal(got, []string{"1"}) {
		t.Errorf("queued %v", got)
	}
	if toast := a.toast; !strings.HasPrefix(toast, "Claude Code: ") || !strings.Contains(toast, "Bohemian Rhapsody") {
		t.Errorf("the toast said %q", toast)
	}
}

// Songs found by search play by their refs: next, after the song playing, or
// last, at the end of the queue.
func TestAgentQueuesByRef(t *testing.T) {
	a, ch := agentTestApp(t)
	searching(a, song("1", "One"), song("2", "Two"), song("3", "Three"))
	out, _ := agentTool(t, a, ch, "search", `{"query":"x"}`)
	refs := refsIn(t, out)
	if len(refs) != 3 || refs[0] != "track:fake:1" {
		t.Fatalf("search gave refs %v", refs)
	}
	agentTool(t, a, ch, "play", `{"refs":["`+refs[0]+`"]}`)
	agentTool(t, a, ch, "play", `{"refs":["`+refs[2]+`"],"mode":"last"}`)
	if out, isErr := agentTool(t, a, ch, "play", `{"refs":["`+refs[1]+`"],"mode":"next"}`); isErr {
		t.Fatal(out)
	}
	if got := queued(a); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Errorf("queue is %v", got)
	}
	if a.pl.Current().ID != "1" {
		t.Errorf("the song playing changed to %s", a.pl.Current().ID)
	}
	if out, isErr := agentTool(t, a, ch, "play", `{"refs":["track:fake:nope"]}`); !isErr {
		t.Errorf("a song nobody found played: %s", out)
	}
}

// A ref finds its source when the source's ID has colons of its own, as does
// the song's.
func TestAgentRefWithColons(t *testing.T) {
	a := newTestApp()
	addFake(a, newFakeSource("my:src"))
	r, lib, err := a.parseRef("track:my:src:a:1")
	if err != nil || lib.id != "my:src" || r.id != "a:1" {
		t.Fatalf("parsed %+v of %v: %v", r, lib, err)
	}
	if _, _, err := a.parseRef("track:gone:1"); err == nil {
		t.Error("a ref of no source parsed")
	}
}

// Liking without a ref likes the song playing, at its source, and its heart
// shows it.
func TestAgentLikesSongPlaying(t *testing.T) {
	a, ch := agentTestApp(t)
	var liked []string
	fake(a).like = func(id string, on bool) error {
		if on {
			liked = append(liked, id)
		}
		return nil
	}
	a.pl.Cue([]music.Track{{ID: "7", Source: "fake", Name: "Seven"}})
	if out, isErr := agentTool(t, a, ch, "like", `{}`); isErr {
		t.Fatal(out)
	}
	if !slices.Equal(liked, []string{"7"}) || !a.libs[0].liked["7"] {
		t.Errorf("liked %v, the heart shows %v", liked, a.libs[0].liked["7"])
	}
}

// The line being sung is one of the song's words, never who wrote them: at a
// song's start, Claude Code was told its lyric was "作词 : ryo".
func TestAgentHearsSungLine(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake", Name: "One"}})
	a.pl.SetLyrics([]lyrics.Line{{At: 0, Text: "作词 : ryo"}, {At: time.Second, Text: "作曲 : ryo"}, {At: 20 * time.Second, Text: "First words"}})
	a.pl.Hold(2 * time.Second)
	out, _ := agentTool(t, a, ch, "get_now_playing", `{}`)
	var now nowOut
	json.Unmarshal([]byte(out), &now)
	if now.Lyric != "" || now.NextLyric != "First words" {
		t.Errorf("sung %q, next %q", now.Lyric, now.NextLyric)
	}
}

// Volume, shuffle and repeat change as asked, and the answer says so.
func TestAgentControlsPlayback(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake"}, {ID: "2", Source: "fake"}})
	out, isErr := agentTool(t, a, ch, "control_playback", `{"volume":30,"repeat":"one","shuffle":true}`)
	if isErr {
		t.Fatal(out)
	}
	var now nowOut
	json.Unmarshal([]byte(out), &now)
	if a.volume != 0.3 || now.Volume != 30 || now.Repeat != "one" || !now.Shuffle || !a.pl.Shuffle() {
		t.Errorf("volume %v, answered %+v", a.volume, now)
	}
	if _, isErr := agentTool(t, a, ch, "control_playback", `{"repeat":"sometimes"}`); !isErr {
		t.Error("an unknown repeat was taken")
	}
}

// A playlist made of songs found is made at their source, with them in it; songs
// of two sources can't make one.
func TestAgentCreatesPlaylist(t *testing.T) {
	a, ch := agentTestApp(t)
	searching(a, song("1", "One"), song("2", "Two"))
	var made string
	var added []string
	fake(a).create = func(name string) (*music.Playlist, error) {
		made = name
		return &music.Playlist{ID: "p1", Name: name, Mine: true}, nil
	}
	fake(a).addTo = func(id string, tracks []string) error {
		added = append(added, tracks...)
		return nil
	}
	out, _ := agentTool(t, a, ch, "search", `{"query":"x"}`)
	refs := refsIn(t, out)
	args, _ := json.Marshal(map[string]any{"name": "Focus", "tracks": refs})
	out, isErr := agentTool(t, a, ch, "create_playlist", string(args))
	if isErr {
		t.Fatal(out)
	}
	if made != "Focus" || !slices.Equal(added, []string{"1", "2"}) {
		t.Errorf("made %q with %v", made, added)
	}
	if !strings.Contains(out, "playlist:fake:p1") {
		t.Errorf("the answer has no ref of the playlist: %s", out)
	}

	other := newFakeSource("other")
	other.search = fake(a).search
	addFake(a, other)
	out, _ = agentTool(t, a, ch, "search", `{"query":"x","source":"other"}`)
	mixed := append(refsIn(t, out)[:1], refs[0])
	args, _ = json.Marshal(map[string]any{"name": "Both", "tracks": mixed})
	if _, isErr := agentTool(t, a, ch, "create_playlist", string(args)); !isErr || made == "Both" {
		t.Error("made a playlist of two sources' songs")
	}
}

// Taken out of the queue, songs go, but the one playing stays.
func TestAgentEditsQueue(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake"}, {ID: "2", Source: "fake"}, {ID: "3", Source: "fake"}})
	out, isErr := agentTool(t, a, ch, "edit_queue", `{"action":"remove","positions":[1,2]}`)
	if isErr {
		t.Fatal(out)
	}
	if got := queued(a); !slices.Equal(got, []string{"1", "3"}) || a.pl.Current().ID != "1" {
		t.Errorf("queue is %v, playing %s", got, a.pl.Current().ID)
	}
}

// Turned off in the settings, agents can do nothing, and hear where to turn
// them on.
func TestAgentsTurnedOff(t *testing.T) {
	a, ch := agentTestApp(t)
	a.settingsPage = "agents"
	tt := ui.NewTester(a.settingsView, 760, 1600)
	tt.Frame()
	// The row's title is labelled as its switch is: click the switch, at the
	// row's end.
	top, ok1 := tt.Find("Let Coding Agents Play Music")
	bottom, ok2 := tt.Find("Agents such as Claude Code, Codex and Cursor can see what's playing, play and queue songs, like them and make playlists, through MCP on this computer")
	if !ok1 || !ok2 {
		t.Fatal("no switch for agents")
	}
	tt.ClickAt(ui.Point{X: 760 - 28 - 16 - 12, Y: (top.Y + bottom.Y + bottom.H) / 2})
	tt.Frame()
	if a.settings.Agents {
		t.Fatal("the switch left agents on")
	}
	out, isErr := agentTool(t, a, ch, "get_now_playing", `{}`)
	if !isErr || !strings.Contains(out, "Settings") {
		t.Errorf("turned off, an agent heard %q", out)
	}
}

// Add to Claude Code runs its command, adding the server for every project;
// without the command here, it copies it to run in a terminal.
func TestAddToClaudeCode(t *testing.T) {
	home := t.TempDir()
	realHome, realRun, realCopy := configHome, runCLI, copyText
	defer func() { configHome, runCLI, copyText = realHome, realRun, realCopy }()
	configHome = func() (string, error) { return home, nil }
	var ran [][]string
	runCLI = func(name string, args ...string) (string, error) {
		ran = append(ran, append([]string{name}, args...))
		return "", nil
	}
	var copied string
	copyText = func(s string) error { copied = s; return nil }

	a, ch := agentTestApp(t)
	a.settingsPage = "agents"
	tt := ui.NewTester(a.settingsView, 760, 1600)
	tt.Frame()
	until(t, ch, func() bool { return a.agentSetups.byID["claude-code"].known })
	if err := tt.Click("Add to Claude Code"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return len(ran) > 0 && !a.agentSetups.byID["claude-code"].working })
	exe, _ := agentCommand()
	want := []string{"claude", "mcp", "add", "--scope", "user", "mygo-music", "--", exe, "mcp"}
	if !slices.Equal(ran[0], want) {
		t.Errorf("ran %q, want %q", ran[0], want)
	}

	runCLI = func(string, ...string) (string, error) { return "", errNoCLI }
	tt.Frame()
	if err := tt.Click("Add to Codex"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return copied != "" })
	if !strings.HasPrefix(copied, "codex mcp add mygo-music -- ") {
		t.Errorf("copied %q", copied)
	}
}

// The settings know an agent has MyGo Music by its configuration, and that it
// needs adding again when it starts the server from elsewhere.
func TestAgentSetupsRead(t *testing.T) {
	home := t.TempDir()
	real := configHome
	defer func() { configHome = real }()
	configHome = func() (string, error) { return home, nil }
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"projects":{},"mcpServers":{"mygo-music":{"type":"stdio","command":"/Apps/MyGo Music","args":["mcp"]}}}`), 0o600)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"o3\"\n\n[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.\"mygo-music\"]\nargs = [\"mcp\"]\ncommand = \"/old/MyGo Music\"\n"), 0o600)
	t.Setenv("CODEX_HOME", "")
	got := readAgentSetups("/Apps/MyGo Music")
	if s := got["claude-code"]; !s.added || s.stale {
		t.Errorf("Claude Code: %+v", s)
	}
	if s := got["codex"]; !s.added || !s.stale {
		t.Errorf("Codex: %+v", s)
	}
	if s := got["cursor"]; s.added || !s.known {
		t.Errorf("Cursor: %+v", s)
	}
}

// An agent's bridge reaches the app on its socket: the app knows who's
// connected, and answers its calls.
func TestAgentConnectsOverSocket(t *testing.T) {
	a, ch := agentTestApp(t)
	a.startAgents()
	defer a.stopAgents()
	conn, err := net.Dial("unix", agentSocket())
	if err != nil {
		t.Fatal(err)
	}
	connected := make(chan *mcp.Client, 1)
	go func() {
		c, err := mcp.Connect(context.Background(), conn, mcp.Implementation{Name: "codex-mcp-client"})
		if err != nil {
			t.Error(err)
		}
		connected <- c
	}()
	c := wait(t, connected, "a session")
	defer c.Close()
	until(t, ch, func() bool { return len(a.agents.sessions) == 1 })
	if names := connectedAgents(a.agents.sessions); !slices.Equal(names, []string{"Codex"}) {
		t.Errorf("connected: %v", names)
	}
	answered := make(chan *mcp.ToolResult, 1)
	go func() {
		r, _ := c.CallTool(context.Background(), "get_now_playing", json.RawMessage(`{}`))
		answered <- r
	}()
	for r := (*mcp.ToolResult)(nil); r == nil; {
		select {
		case r = <-answered:
			if r == nil || r.IsError || !strings.Contains(r.Content[0].Text, `"stopped"`) {
				t.Errorf("answered %+v", r)
			}
		case fn := <-ch:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
	}
	c.Close()
	until(t, ch, func() bool { return len(a.agents.sessions) == 0 })
}

// With MM_FRAMES set, saves the Coding Agents page of the settings, with an
// agent connected and what it did.
func TestAgentsSettingsFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.agents.sessions = []*mcp.Session{{Client: mcp.Implementation{Name: "claude-code"}}}
	a.agentDid("Claude Code", T("Played “Bohemian Rhapsody”"))
	a.agentDid("Claude Code", T("Turned shuffle on"))
	a.agentSetups.byID = map[string]agentSetup{
		"claude-code": {known: true, added: true},
		"codex":       {known: true},
		"cursor":      {known: true},
		"vscode":      {known: true, added: true, stale: true},
	}
	a.settingsPage = "agents"
	tt := ui.NewTester(a.settingsView, 780, 640)
	settled(tt)
	saveFrame(t, dir, "settings-agents.png", tt.Image())
}

// 长歌单只载入一批，返回条数还受 limit 限制，两者都不能代替总数。
func TestAgentPlaylistCount(t *testing.T) {
	a, ch := agentTestApp(t)
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, TrackCount: 5, Tracks: []music.Track{song("1", "A"), song("2", "B")}}, nil
	}
	out, failed := agentTool(t, a, ch, "get_details", `{"ref":"playlist:fake:10","limit":1}`)
	if failed || !strings.Contains(out, `"total":5`) || !strings.Contains(out, `"loaded":2`) || !slices.Equal(refsIn(t, out), []string{"track:fake:1"}) {
		t.Fatal(out)
	}
}

// Without a source named, the library is the open source's if it has the
// section asked for, else another's; and an empty one says where else to look.
func TestAgentLibraryFindsSource(t *testing.T) {
	a, ch := agentTestApp(t)
	without(a, "stations")
	other := newFakeSource("other")
	other.stations = func() ([]music.Station, error) { return []music.Station{{ID: "s1", Name: "Daily"}}, nil }
	addFake(a, other).account = &music.Account{ID: "me", Name: "Me"}
	out, isErr := agentTool(t, a, ch, "get_library", `{"section":"stations"}`)
	if isErr || !strings.Contains(out, "station:other:s1") {
		t.Errorf("stations: %s", out)
	}
	out, _ = agentTool(t, a, ch, "get_library", `{"section":"playlists"}`)
	if !strings.Contains(out, "other sources have playlists: other") {
		t.Errorf("an empty library said %s", out)
	}
}

// With MM_AGENT_CLIS set, adds MyGo Music to the real Claude Code and Codex,
// each with a configuration of the test's own, and reads that they have it,
// then that a server added from another place is put right.
func TestAddToRealAgents(t *testing.T) {
	if os.Getenv("MM_AGENT_CLIS") == "" {
		t.Skip()
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	real := configHome
	defer func() { configHome = real }()
	configHome = func() (string, error) { return t.TempDir(), nil }
	exe, _ := agentCommand()
	for _, ag := range agentApps[:2] {
		if err := addToAgent(ag, false); err != nil {
			t.Fatalf("%s: %v", ag.name, err)
		}
		if s := readAgentSetups(exe)[ag.id]; !s.added || s.stale {
			t.Errorf("%s added: %+v", ag.name, s)
		}
		// As if the app had moved since.
		if out, err := runCLI(ag.cli, ag.removeArgs...); err != nil {
			t.Fatalf("%s: %v: %s", ag.name, err, out)
		}
		if out, err := runCLI(ag.cli, ag.addArgs("/elsewhere/MyGo Music", []string{"mcp"})...); err != nil {
			t.Fatalf("%s: %v: %s", ag.name, err, out)
		}
		if s := readAgentSetups(exe)[ag.id]; !s.stale {
			t.Errorf("%s from elsewhere: %+v", ag.name, s)
		}
		if err := addToAgent(ag, true); err != nil {
			t.Fatalf("%s again: %v", ag.name, err)
		}
		if s := readAgentSetups(exe)[ag.id]; !s.added || s.stale {
			t.Errorf("%s added again: %+v", ag.name, s)
		}
	}
}

// Liked songs page by offset and limit, also from a source that answers them
// all at once and nothing after: NetEase's did, so an agent told there was
// more, asking from 2 on, got nothing.
func TestAgentLibraryPages(t *testing.T) {
	a, ch := agentTestApp(t)
	all := []music.Track{song("1", "One"), song("2", "Two"), song("3", "Three")}
	fake(a).liked = func(offset int) (*music.Page, error) {
		if offset > 0 {
			return &music.Page{}, nil
		}
		return &music.Page{Tracks: slices.Clone(all)}, nil
	}
	read := func(args string) ([]string, bool) {
		out, isErr := agentTool(t, a, ch, "get_library", args)
		if isErr {
			t.Fatal(out)
		}
		var got struct{ More bool }
		json.Unmarshal([]byte(out), &got)
		return refsIn(t, out), got.More
	}
	refs, more := read(`{"section":"liked","limit":2}`)
	if !slices.Equal(refs, []string{"track:fake:1", "track:fake:2"}) || !more {
		t.Errorf("first page %v, more %v", refs, more)
	}
	refs, more = read(`{"section":"liked","limit":2,"offset":2}`)
	if !slices.Equal(refs, []string{"track:fake:3"}) || more {
		t.Errorf("second page %v, more %v", refs, more)
	}

	// A source that pages, two at a time.
	fake(a).liked = func(offset int) (*music.Page, error) {
		end := min(offset+2, len(all))
		return &music.Page{Tracks: slices.Clone(all[min(offset, end):end]), More: end < len(all)}, nil
	}
	refs, more = read(`{"section":"liked","limit":2,"offset":1}`)
	if !slices.Equal(refs, []string{"track:fake:2", "track:fake:3"}) || more {
		t.Errorf("paged source: %v, more %v", refs, more)
	}
}

// 代理下载按设置里的目录直接入队，不弹确认框；问它下载结果时能看到进度和失败。
func TestAgentDownloads(t *testing.T) {
	a, ch := agentTestApp(t)
	a.settings.DownloadDirectory = t.TempDir()
	a.settings.PromptDownload = true
	searching(a, song("1", "One"))
	out, _ := agentTool(t, a, ch, "search", `{"query":"x"}`)
	refs := refsIn(t, out)
	answer, isErr := agentTool(t, a, ch, "download", `{"refs":["`+refs[0]+`"]}`)
	if isErr {
		t.Fatal(answer)
	}
	if !strings.Contains(answer, `"queued":1`) {
		t.Fatalf("download answered %s", answer)
	}
	if len(a.downloads.tasks) != 1 || a.downloads.tasks[0].track.ID != "1" {
		t.Fatalf("downloads are %v", a.downloads.tasks)
	}
	if a.downloadPrompt.open != nil && a.downloadPrompt.open.Peek() {
		t.Fatal("the download prompt opened for an agent")
	}

	prog := 0.42
	running := &downloadTask{track: song("2", "Two")}
	a.attachDownload(running)
	running.card.state = backgroundTaskRunning
	running.card.progress = &prog
	failed := &downloadTask{track: song("3", "Three")}
	a.attachDownload(failed)
	failed.card.state = backgroundTaskFailed
	state, isErr := agentTool(t, a, ch, "get_downloads", `{}`)
	if isErr {
		t.Fatal(state)
	}
	// 队列自己会推进 queued→running，别卡死条数，只看这两条各自的状态。
	for _, want := range []string{`"failed"`, `"percent":42`, `"name":"Three"`, `"name":"Two"`} {
		if !strings.Contains(state, want) {
			t.Errorf("get_downloads answered %s, without %s", state, want)
		}
	}
}

// 代理能改倍速、设睡眠定时，并在播放状态里读回来。
func TestAgentSpeedAndSleepTimer(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake", Name: "One"}})
	if out, isErr := agentTool(t, a, ch, "control_playback", `{"speed":1.5}`); isErr {
		t.Fatal(out)
	}
	if a.settings.PlaybackSpeed != 1.5 {
		t.Fatalf("speed is %v", a.settings.PlaybackSpeed)
	}
	if out, isErr := agentTool(t, a, ch, "control_playback", `{"speed":9}`); isErr || a.settings.PlaybackSpeed != 3 {
		t.Fatalf("speed above the range: %v %s", a.settings.PlaybackSpeed, out)
	}
	out, isErr := agentTool(t, a, ch, "sleep_timer", `{"action":"set","minutes":30}`)
	if isErr {
		t.Fatal(out)
	}
	if !a.sleep.active || a.sleep.mode != sleepModeAtDeadline {
		t.Fatalf("sleep timer %+v", a.sleep)
	}
	// 读的时候秒针可能已经走过去了，按分钟比。
	if left := sleepSecondsIn(out); left < 29*60 || left > 30*60 {
		t.Errorf("sleep_timer answered %s", out)
	}
	if now, _ := agentTool(t, a, ch, "get_now_playing", `{}`); !strings.Contains(now, `"sleepTimer":`) {
		t.Errorf("now playing says %s", now)
	}
	if out, isErr := agentTool(t, a, ch, "sleep_timer", `{"action":"cancel"}`); isErr || a.sleep.active {
		t.Fatalf("cancel left %+v: %s", a.sleep, out)
	}
}

// sleepSecondsIn reads the remaining seconds a sleep_timer answer gives.
func sleepSecondsIn(answer string) int {
	i := strings.Index(answer, `"remainingSeconds":`)
	if i < 0 {
		return 0
	}
	rest := answer[i+len(`"remainingSeconds":`):]
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// 代理读本机听歌统计：只汇总所选周期内的播放，并给出最常听的歌。
func TestAgentGetsStats(t *testing.T) {
	a, ch := agentTestApp(t)
	file := filepath.Join(t.TempDir(), "play-stats.jsonl")
	old := playStatsFile
	playStatsFile = func() string { return file }
	t.Cleanup(func() { playStatsFile = old })
	now := time.Now()
	for _, ev := range []playStatsEvent{
		// 今天这条不能往回挪一小时：刚过零点的运行会把它算到昨天，周期性失败。
		{At: now, Source: "fake", TrackID: "1", Title: "One", Heard: 180000},
		{At: now.Add(-48 * time.Hour), Source: "fake", TrackID: "2", Title: "Two", Heard: 300000},
		{At: now.AddDate(0, -2, 0), Source: "fake", TrackID: "3", Title: "Three", Heard: 420000},
	} {
		if err := appendPlayStats(ev); err != nil {
			t.Fatal(err)
		}
	}
	out, isErr := agentTool(t, a, ch, "get_stats", `{"period":"today"}`)
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"plays":1`) || !strings.Contains(out, `"topSongs":[{"name":"One"`) {
		t.Errorf("today is %s", out)
	}
	all, isErr := agentTool(t, a, ch, "get_stats", `{"period":"all","limit":2}`)
	if isErr {
		t.Fatal(all)
	}
	if !strings.Contains(all, `"plays":3`) || !strings.Contains(all, `"period":"all"`) {
		t.Errorf("all is %s", all)
	}
	if out, isErr := agentTool(t, a, ch, "get_stats", `{"period":"fortnight"}`); !isErr {
		t.Errorf("a period that doesn't exist answered %s", out)
	}
}

// 代理看得到首页推荐和聚合漫游，并能在漫游里留歌。
func TestAgentRecommends(t *testing.T) {
	a, ch := agentTestApp(t)
	fake(a).home = func() (*music.Browse, error) {
		return &music.Browse{Sections: []music.Section{
			{Title: "Daily Mix", Tracks: []music.Track{song("1", "One"), song("2", "Two")}},
			{Title: "Playlists", Playlists: []music.Playlist{{ID: "pl1", Name: "Night"}}},
			{Title: "Nothing"},
		}}, nil
	}
	out, isErr := agentTool(t, a, ch, "get_home", `{"limit":1}`)
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"title":"Daily Mix"`, `"ref":"track:fake:1"`, `"ref":"playlist:fake:pl1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("get_home answered %s, without %s", out, want)
		}
	}
	if strings.Contains(out, `"Two"`) || strings.Contains(out, `"Nothing"`) {
		t.Errorf("get_home answered more than it was asked for: %s", out)
	}

	a.libs[0].stations = []music.Station{{ID: "s1", Name: "Mine"}}
	a.settings.RoamPicks = roamPicks{"fake": {"s1"}}
	a.settings.RoamWeights = map[string]int{"fake": 2}
	state, isErr := agentTool(t, a, ch, "roam", `{}`)
	if isErr {
		t.Fatal(state)
	}
	for _, want := range []string{`"live":false`, `"station":"Mine"`, `"weight":2`} {
		if !strings.Contains(state, want) {
			t.Errorf("roam answered %s, without %s", state, want)
		}
	}
	fake(a).stationNext = func(string) ([]music.Track, error) {
		return []music.Track{song("1", "One")}, nil
	}
	if out, isErr := agentTool(t, a, ch, "roam", `{"action":"start"}`); isErr {
		t.Fatal(out)
	}
	until(t, ch, a.roamLive)
	if out, isErr := agentTool(t, a, ch, "roam", `{"action":"stop"}`); isErr || !strings.Contains(out, "keeps playing") {
		t.Fatalf("stop answered %s", out)
	}
}

// 代理能找相似歌曲，和同一来源里的其他版本。
func TestAgentFindsRelatedSongs(t *testing.T) {
	a, ch := agentTestApp(t)
	src := fake(a)
	src.similar = func(string) ([]music.Track, error) {
		return []music.Track{song("2", "Two")}, nil
	}
	src.alternativesFn = func(string) ([]music.Track, error) {
		return []music.Track{song("live", "One (Live)")}, nil
	}
	searching(a, song("1", "One"))
	a.libs[0].src = alternativesFake{src}
	out, _ := agentTool(t, a, ch, "search", `{"query":"x"}`)
	refs := refsIn(t, out)
	got, isErr := agentTool(t, a, ch, "get_related", `{"ref":"`+refs[0]+`"}`)
	if isErr {
		t.Fatal(got)
	}
	for _, want := range []string{`"ref":"track:fake:2"`, `"ref":"track:fake:live"`} {
		if !strings.Contains(got, want) {
			t.Errorf("get_related answered %s, without %s", got, want)
		}
	}
}

// 代理能读一首歌的评论，作者、内容和时间都带上。
func TestAgentReadsComments(t *testing.T) {
	a, ch := agentTestApp(t)
	fake(a).comments = func(track string, offset int) (*music.CommentPage, error) {
		if track != "1" || offset != 1 {
			return &music.CommentPage{}, nil
		}
		return &music.CommentPage{Total: 12, More: true, Comments: []music.Comment{
			{Author: "Ann", Text: "Lovely", Likes: 3, Liked: true, Time: 1700000000000},
		}}, nil
	}
	searching(a, song("1", "One"))
	out, _ := agentTool(t, a, ch, "search", `{"query":"x"}`)
	refs := refsIn(t, out)
	got, isErr := agentTool(t, a, ch, "get_comments", `{"ref":"`+refs[0]+`","offset":1}`)
	if isErr {
		t.Fatal(got)
	}
	for _, want := range []string{`"author":"Ann"`, `"text":"Lovely"`, `"total":12`, `"more":true`, `"at":"2023-11-1`} {
		if !strings.Contains(got, want) {
			t.Errorf("get_comments answered %s, without %s", got, want)
		}
	}
}

// 代理能列出来源插件，并在不止一个时停用、再启用其中一个。
func TestAgentListsPlugins(t *testing.T) {
	a, ch := agentTestApp(t)
	addFake(a, newFakeSource("two"))
	out, isErr := agentTool(t, a, ch, "plugins", `{}`)
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"source":"fake"`, `"source":"two"`, `"enabled":true`} {
		if !strings.Contains(out, want) {
			t.Errorf("plugins answered %s, without %s", out, want)
		}
	}
	off, isErr := agentTool(t, a, ch, "plugins", `{"action":"disable","source":"fake"}`)
	if isErr {
		t.Fatal(off)
	}
	if !strings.Contains(off, `"source":"fake","name":"fake","enabled":false`) {
		t.Errorf("after disable: %s", off)
	}
	if out, isErr := agentTool(t, a, ch, "plugins", `{"action":"disable","source":"two"}`); !isErr {
		t.Errorf("the last source on was turned off: %s", out)
	}
	if out, isErr := agentTool(t, a, ch, "plugins", `{"action":"enable","source":"fake"}`); isErr {
		t.Fatalf("enable answered %s", out)
	}
	if !slices.Contains(a.libs, a.libOf("fake")) {
		t.Error("fake is still off after enable")
	}
}

// 代理能读改音质、主题、归一化和交叉淡化，非法值不落地。
func TestAgentChangesSettings(t *testing.T) {
	a, ch := agentTestApp(t)
	out, isErr := agentTool(t, a, ch, "settings", `{}`)
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"quality":"high"`, `"appearance":"dark"`, `"crossfadeSeconds":5`} {
		if !strings.Contains(out, want) {
			t.Errorf("settings answered %s, without %s", out, want)
		}
	}
	got, isErr := agentTool(t, a, ch, "settings", `{"quality":"lossless","appearance":"light","crossfadeSeconds":2,"crossfade":false}`)
	if isErr {
		t.Fatal(got)
	}
	if a.settings.Quality != "lossless" || a.settings.Appearance != "light" {
		t.Errorf("settings are %q %q", a.settings.Quality, a.settings.Appearance)
	}
	if a.settings.CrossfadeDurationMs != 2000 || a.settings.CrossfadeEnabled {
		t.Errorf("crossfade is %dms on=%v", a.settings.CrossfadeDurationMs, a.settings.CrossfadeEnabled)
	}
	if !strings.Contains(got, `"crossfadeSeconds":2`) {
		t.Errorf("settings answered %s", got)
	}
	if out, isErr := agentTool(t, a, ch, "settings", `{"quality":"ultra"}`); !isErr {
		t.Errorf("an unknown quality was taken: %s", out)
	}
	if a.settings.Quality != "lossless" {
		t.Errorf("a refused change still landed: %q", a.settings.Quality)
	}
}

// 代理能给一首歌生成分享卡 PNG，落在分享图片目录并返回路径。
func TestAgentSharesCard(t *testing.T) {
	a, ch := agentTestApp(t)
	dir := t.TempDir()
	a.settings.CardDirectory = dir
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake", Name: "One"}})
	out, isErr := agentTool(t, a, ch, "share_card", `{}`)
	if isErr {
		t.Fatal(out)
	}
	var got shareOut
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("share_card answered %s: %v", out, err)
	}
	if filepath.Dir(got.Path) != dir || filepath.Ext(got.Path) != ".png" {
		t.Errorf("saved to %s, not a PNG in %s", got.Path, dir)
	}
	if info, err := os.Stat(got.Path); err != nil || info.Size() == 0 {
		t.Errorf("no card at %s: %v", got.Path, err)
	}
	// 用完即收：面板收起时缩略图填充也停下，不留后台渲染。
	if a.sharing == nil || a.sharing.thumbFill != nil {
		t.Error("the share sheet was closed with its thumbnails still filling")
	}
}

// 代理能按舞台当前外观导出视频，直接定好路径，不用文件对话框。
func TestAgentExportsStageVideo(t *testing.T) {
	a, ch := agentTestApp(t)
	dir := t.TempDir()
	a.settings.StageVideoDirectory = dir
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake", Name: "One"}})
	previousFind := findStageVideoFFmpeg
	findStageVideoFFmpeg = func(string) (string, bool) { return "ffmpeg", true }
	defer func() { findStageVideoFFmpeg = previousFind }()
	var output string
	var portrait bool
	previousStart := startStageVideoFunc
	startStageVideoFunc = func(a *app, tr music.Track, out string, options stageVideoOptions) (*stageVideoJob, error) {
		output, portrait = out, options.portrait
		return &stageVideoJob{track: tr, options: options, status: "Preparing…"}, nil
	}
	defer func() { startStageVideoFunc = previousStart }()
	out, isErr := agentTool(t, a, ch, "stage_video", `{"portrait":true}`)
	if isErr {
		t.Fatal(out)
	}
	if filepath.Dir(output) != dir || filepath.Ext(output) != ".mp4" || !portrait {
		t.Fatalf("exported %s portrait=%v, want an .mp4 in %s, portrait", output, portrait, dir)
	}
	var got stageVideoOut
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Path != output || !got.Portrait {
		t.Fatalf("stage_video answered %s", out)
	}
}

// 代理能把投稿对话框填好交给用户确认，始终不会自己发布。
func TestAgentStagesUpload(t *testing.T) {
	a, ch := agentTestApp(t)
	file := filepath.Join(t.TempDir(), "one.mp4")
	if err := os.WriteFile(file, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	w := &videoWork{ID: 1, Track: music.Track{ID: "1", Source: "fake", Name: "One"},
		Posts: map[string]*videoWorkPost{"douyin": {Title: "One"}}, Results: map[string]*uploadResult{}}
	w.Versions[0] = videoWorkVersion{Output: file, State: videoReady, Size: info.Size(), Modified: info.ModTime().UnixNano()}
	a.videoWorks = append(a.videoWorks, w)
	a.settings.UploadSignedIn = map[string]bool{"douyin": true}
	out, isErr := agentTool(t, a, ch, "upload", `{"platform":"douyin"}`)
	if isErr {
		t.Fatal(out)
	}
	if a.uploadAsk == nil || a.uploadAsk.track.ID != "1" {
		t.Fatal("the publish dialog didn't open")
	}
	for _, task := range a.backgroundTasks {
		if task.upload != nil {
			t.Fatal("the agent published without the user")
		}
	}
	if !strings.Contains(out, `"platform":"douyin"`) || !strings.Contains(out, `"title":"One"`) {
		t.Errorf("upload answered %s", out)
	}
}

// 代理能问出 AI 歌单建议，只返回推荐；即使设置里自动加入已开，也不写歌单。
func TestAgentSuggestsPlaylist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"10","confidence":0.9,"reason":"适合通勤"}`,
			}}},
		})
	}))
	defer srv.Close()
	a, ch := agentTestApp(t)
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.settings.AIAutoAdd = true
	a.mine = []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}
	a.account = &music.Account{ID: "1"}
	a.pl.Cue([]music.Track{song("1", "夜曲", "周杰伦")})
	var added []string
	f := fake(a)
	f.addTo = func(id string, tracks []string) error {
		added = append(added, id)
		return nil
	}
	out, isErr := agentTool(t, a, ch, "suggest_playlist", `{}`)
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"playlist":"通勤"`, `"playlistId":"10"`, `"confidence":0.9`, "适合通勤"} {
		if !strings.Contains(out, want) {
			t.Errorf("suggest_playlist answered %s, without %s", out, want)
		}
	}
	if len(added) > 0 {
		t.Errorf("the suggestion was added by itself: %v", added)
	}
	if !a.settings.AIAutoAdd {
		t.Error("the user's auto-add setting didn't come back")
	}
}

// 代理能看字幕状态、在模型就绪后开关字幕，缺模型时先去下载。
func TestAgentCaptions(t *testing.T) {
	a, ch := agentTestApp(t)
	previousAvailable, previousInstalled := captionsAvailable, modelInstalled
	captionsAvailable = func() bool { return true }
	modelInstalled = func(string) bool { return false }
	defer func() { captionsAvailable, modelInstalled = previousAvailable, previousInstalled }()
	a.captions.model.checked, a.captions.model.installed = true, false
	if out, isErr := agentTool(t, a, ch, "captions", `{"action":"on"}`); !isErr {
		t.Errorf("captions turned on without the model: %s", out)
	}
	out, isErr := agentTool(t, a, ch, "captions", `{}`)
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"supported":true`, `"modelInstalled":false`, `"enabled":false`} {
		if !strings.Contains(out, want) {
			t.Errorf("captions answered %s, without %s", out, want)
		}
	}
	modelInstalled = func(string) bool { return true }
	a.captions.model.installed = true
	on, isErr := agentTool(t, a, ch, "captions", `{"action":"on"}`)
	if isErr {
		t.Fatal(on)
	}
	if !a.settings.Captions || !strings.Contains(on, `"enabled":true`) {
		t.Errorf("captions are %v after on: %s", a.settings.Captions, on)
	}
	off, isErr := agentTool(t, a, ch, "captions", `{"action":"off"}`)
	if isErr {
		t.Fatal(off)
	}
	if a.settings.Captions {
		t.Error("captions stayed on after off")
	}
}

// 代理能搜出歌曲的 MV、读出绑定，并把正在播放切到 MV 页。
func TestAgentMusicVideos(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "1", Source: "fake", Name: "One"}})
	previous := mvSearchSource
	var asked []string
	mvSearchSource = func(ctx context.Context, source mv.SourceID, query, cookie string) ([]mv.Candidate, error) {
		asked = append(asked, string(source))
		return []mv.Candidate{{VideoID: string(source) + "-1", Title: "One · " + query, Uploader: "u", Duration: 200 * time.Second}}, nil
	}
	defer func() { mvSearchSource = previous }()
	out, isErr := agentTool(t, a, ch, "mv", `{"action":"search","query":"one"}`)
	if isErr {
		t.Fatal(out)
	}
	if len(asked) < 2 || !strings.Contains(out, `"videoId":"`) || !strings.Contains(out, `"seconds":200`) {
		t.Errorf("mv answered %s from %v", out, asked)
	}
	status, isErr := agentTool(t, a, ch, "mv", `{}`)
	if isErr {
		t.Fatal(status)
	}
	if !strings.Contains(status, `"pane":false`) {
		t.Errorf("mv status answered %s", status)
	}
	if opened, isErr := agentTool(t, a, ch, "mv", `{"action":"open"}`); isErr {
		t.Fatal(opened)
	}
	if a.npPane.Peek() != paneMV {
		t.Error("Now Playing didn't switch to the MV pane")
	}
}

// 客户端（pi 的要求之一）拒收没有 version 的 serverInfo：开发构建里框架给不出
// 版本，得用 release.json 的。
func TestAgentServerInfoHasVersion(t *testing.T) {
	if v := agentServerDesc().Info.Version; v == "" {
		t.Error("the MCP server info has no version")
	}
}
