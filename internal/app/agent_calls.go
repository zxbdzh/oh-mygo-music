package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/mcp"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/player"
)

// What coding agents' tools do. A call runs on a goroutine of its own: it asks
// sources there, and touches the app on the main thread, through main.

// agentCall is a tool's call, by an agent.
type agentCall struct {
	a   *app
	ctx context.Context
	who string // the agent, as the listener knows it
	// wait is how long to wait for a source to answer, sourceWait if 0.
	wait time.Duration
}

// agentCalls are the tools' calls, by name.
var agentCalls map[string]func(c *agentCall, args json.RawMessage) (any, error)

func init() {
	agentCalls = map[string]func(c *agentCall, args json.RawMessage) (any, error){
		"get_now_playing":  (*agentCall).getNowPlaying,
		"control_playback": (*agentCall).controlPlayback,
		"search":           (*agentCall).search,
		"play":             (*agentCall).play,
		"get_queue":        (*agentCall).getQueue,
		"edit_queue":       (*agentCall).editQueue,
		"get_lyrics":       (*agentCall).getLyrics,
		"like":             (*agentCall).like,
		"get_library":      (*agentCall).getLibrary,
		"get_details":      (*agentCall).getDetails,
		"download":         (*agentCall).download,
		"get_downloads":    (*agentCall).getDownloads,
		"sleep_timer":      (*agentCall).sleepTimer,
		"get_stats":        (*agentCall).getStats,
		"get_home":         (*agentCall).getHome,
		"roam":             (*agentCall).roam,
		"get_related":      (*agentCall).getRelated,
		"get_comments":     (*agentCall).getComments,
		"plugins":          (*agentCall).plugins,
		"settings":         (*agentCall).settings,
		"share_card":       (*agentCall).shareCard,
		"stage_video":      (*agentCall).stageVideo,
		"upload":           (*agentCall).upload,
		"captions":         (*agentCall).captions,
		"mv":               (*agentCall).mv,
		"suggest_playlist": (*agentCall).suggestPlaylist,
		"create_playlist":  (*agentCall).createPlaylist,
		"edit_playlist":    (*agentCall).editPlaylist,
		"list_sources":     (*agentCall).listSources,
		"show_app":         (*agentCall).showApp,
	}
}

// agentSettle is how long a call that starts a song waits for it to load, to
// say whether it plays.
var agentSettle = 8 * time.Second

// sourceWait is how long a call waits for a source to answer, and
// searchAllWait for each of all those searched at once, for one stuck not to
// keep the others' results.
const (
	sourceWait    = 30 * time.Second
	searchAllWait = 12 * time.Second
)

// agentCall runs a tool for the agent of session s.
func (a *app) agentCall(ctx context.Context, s *mcp.Session, name string, args json.RawMessage) (*mcp.ToolResult, error) {
	c := &agentCall{a: a, ctx: ctx, who: agentName(s.Client)}
	on := false
	if err := c.main(func() { on = a.settings.Agents }); err != nil {
		return nil, err
	}
	if !on {
		return nil, errors.New("Coding agents are turned off in MyGo Music. The user can turn them on in its Settings, under Coding Agents.")
	}
	call := agentCalls[name]
	if call == nil {
		return nil, fmt.Errorf("unknown tool %s", name)
	}
	out, err := call(c, args)
	if err != nil {
		return nil, err
	}
	if text, ok := out.(string); ok {
		return &mcp.ToolResult{Content: []mcp.Content{mcp.Text(text)}}, nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return &mcp.ToolResult{Content: []mcp.Content{mcp.Text(strings.TrimSpace(b.String()))}}, nil
}

// main runs fn on the main thread, and waits for it.
func (c *agentCall) main(fn func()) error {
	done := make(chan struct{})
	c.a.post(func() {
		defer close(done)
		fn()
	})
	select {
	case <-done:
		return nil
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

// ask waits for a source's answer, or for the call to end, whichever comes
// first: a plugin may take long, and has no way to be stopped.
func ask[T any](c *agentCall, lib *library, fn func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		v, err := fn()
		ch <- answer{v, err}
	}()
	wait := c.wait
	if wait == 0 {
		wait = sourceWait
	}
	ctx, cancel := context.WithTimeout(c.ctx, wait)
	defer cancel()
	select {
	case r := <-ch:
		return r.v, sourceError(lib, r.err)
	case <-ctx.Done():
		var zero T
		if c.ctx.Err() != nil {
			return zero, c.ctx.Err()
		}
		return zero, fmt.Errorf("%s didn't answer in time", lib.name())
	}
}

// do waits for a source to do something.
func do(c *agentCall, lib *library, fn func() error) error {
	_, err := ask(c, lib, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// sourceError says what went wrong at a source, and what the user can do.
func sourceError(lib *library, err error) error {
	if err == nil {
		return nil
	}
	name := lib.name()
	reason := music.Reason(err)
	switch {
	case errors.Is(err, music.ErrSignIn):
		return fmt.Errorf("%s needs the user to sign in first, from the account menu at the top of MyGo Music's sidebar", name)
	case errors.Is(err, music.ErrSetup):
		if reason != "" {
			return fmt.Errorf("%s needs setting up first, on MyGo Music's Plugins page: %s", name, reason)
		}
		return fmt.Errorf("%s needs setting up first, on MyGo Music's Plugins page", name)
	case errors.Is(err, music.ErrUnsupported):
		return fmt.Errorf("%s can't do that", name)
	case errors.Is(err, music.ErrUnavailable):
		return fmt.Errorf("that isn't available at %s", name)
	case errors.Is(err, errNoAnswer):
		return fmt.Errorf("%s gave no answer", name)
	}
	return fmt.Errorf("%s: %v", name, err)
}

func decode(args json.RawMessage, v any) error {
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	return nil
}

// did tells the listener what the agent did: in a toast, and among what agents
// did lately, in the settings. Main thread.
func (c *agentCall) did(what string) {
	c.a.agentDid(c.who, what)
}

// Refs

// ref names something of a source: kind:source:id.
type ref struct {
	kind, source, id string
}

func (r ref) String() string { return r.kind + ":" + r.source + ":" + r.id }

func trackRef(t *music.Track) string { return ref{"track", t.Source, t.ID}.String() }

// parseRef takes a ref apart, finding its source among those on. Main thread.
func (a *app) parseRef(s string) (ref, *library, error) {
	kind, rest, ok := strings.Cut(strings.TrimSpace(s), ":")
	switch kind {
	case "track", "album", "artist", "playlist", "show", "station":
	default:
		ok = false
	}
	if !ok {
		return ref{}, nil, fmt.Errorf("%q isn't a ref: refs look like track:local:42, and come from search and the other tools", s)
	}
	// Source IDs may have colons of their own: the longest that fits.
	var lib *library
	for _, l := range a.allLibs {
		if strings.HasPrefix(rest, l.id+":") && (lib == nil || len(l.id) > len(lib.id)) {
			lib = l
		}
	}
	if lib == nil {
		src, _, _ := strings.Cut(rest, ":")
		return ref{}, nil, fmt.Errorf("no source %q in MyGo Music: list_sources lists them", src)
	}
	if !slices.Contains(a.libs, lib) {
		return ref{}, nil, fmt.Errorf("%s is turned off in MyGo Music", lib.name())
	}
	return ref{kind, lib.id, rest[len(lib.id)+1:]}, lib, nil
}

// ref takes a ref apart, on the main thread.
func (c *agentCall) ref(s string) (r ref, lib *library, err error) {
	if e := c.main(func() { r, lib, err = c.a.parseRef(s) }); e != nil {
		return ref{}, nil, e
	}
	return r, lib, err
}

// remember keeps the songs an agent is told of, for it to play them by ref.
// Main thread.
func (a *app) remember(tracks []music.Track) {
	if a.agents.tracks == nil {
		a.agents.tracks = map[string]music.Track{}
	}
	for _, t := range tracks {
		a.agents.tracks[t.Source+"\x00"+t.ID] = t
	}
	// 只留最近的记录，避免长期运行后无上限增长。
	for k := range a.agents.tracks {
		if len(a.agents.tracks) <= 5000 {
			break
		}
		delete(a.agents.tracks, k)
	}
}

// knownTrack finds a song by its source and ID: among those agents were told
// of, the queue, and what the pages loaded. Main thread.
func (a *app) knownTrack(source, id string) (music.Track, bool) {
	if t, ok := a.agents.tracks[source+"\x00"+id]; ok {
		return t, true
	}
	is := func(t music.Track) bool { return t.ID == id && (t.Source == source || t.Source == "") }
	if t := a.pl.Current(); t != nil && is(*t) {
		return *t, true
	}
	if i := slices.IndexFunc(a.pl.Queue(), is); i >= 0 {
		return a.pl.Queue()[i], true
	}
	if lib := a.libOf(source); lib != nil {
		lists := [][]music.Track{lib.likedList, lib.recent}
		for _, pl := range lib.playlists {
			lists = append(lists, pl.Tracks)
		}
		for _, d := range lib.albums {
			if d.album != nil {
				lists = append(lists, d.album.Tracks)
			}
		}
		for _, list := range lists {
			if i := slices.IndexFunc(list, is); i >= 0 {
				t := list[i]
				t.Source = source
				return t, true
			}
		}
	}
	return music.Track{}, false
}

// track finds the song of a ref, or the one playing for none.
func (c *agentCall) track(s string) (tr music.Track, lib *library, err error) {
	e := c.main(func() {
		if strings.TrimSpace(s) == "" {
			cur := c.a.pl.Current()
			if cur == nil {
				err = errors.New("nothing is playing: give a song's ref")
				return
			}
			tr, lib = *cur, c.a.trackLib(cur)
			return
		}
		var r ref
		if r, lib, err = c.a.parseRef(s); err != nil {
			return
		}
		if r.kind != "track" {
			err = fmt.Errorf("%s is a %s, not a song", s, r.kind)
			return
		}
		var ok bool
		if tr, ok = c.a.knownTrack(r.source, r.id); !ok {
			err = fmt.Errorf("no song %s known: refs come from search, get_details, get_library and get_queue", s)
		}
	})
	if e != nil {
		return tr, lib, e
	}
	return tr, lib, err
}

// maxTracks is the most songs a call plays or adds at once.
const maxTracks = 1000

// tracks finds the songs of refs, those of albums, playlists, artists and shows
// with them, in order, and the source they're all of, if they are.
func (c *agentCall) tracks(refs []string) ([]music.Track, *library, error) {
	var out []music.Track
	var one *library
	mixed := false
	for _, s := range refs {
		r, lib, err := c.ref(s)
		if err != nil {
			return nil, nil, err
		}
		var got []music.Track
		switch r.kind {
		case "track":
			t, _, err := c.track(s)
			if err != nil {
				return nil, nil, err
			}
			got = []music.Track{t}
		case "album":
			page, err := ask(c, lib, func() (*music.AlbumPage, error) { return answered(lib.src.Album(r.id)) })
			if err != nil {
				return nil, nil, err
			}
			got = page.Tracks
		case "playlist":
			pl, err := ask(c, lib, func() (*music.Playlist, error) { return answered(lib.src.Playlist(r.id)) })
			if err != nil {
				return nil, nil, err
			}
			got = pl.Tracks
		case "artist":
			page, err := ask(c, lib, func() (*music.ArtistPage, error) { return answered(lib.src.Artist(r.id)) })
			if err != nil {
				return nil, nil, err
			}
			got = page.Tracks
		case "show":
			page, err := ask(c, lib, func() (*music.ShowPage, error) { return answered(lib.src.Show(r.id, 0)) })
			if err != nil {
				return nil, nil, err
			}
			got = page.Episodes
		case "station":
			return nil, nil, errors.New("a station plays by itself: give play its ref alone")
		}
		for i := range got {
			if got[i].Source == "" {
				got[i].Source = lib.id
			}
		}
		if one != nil && one != lib {
			mixed = true
		}
		one = lib
		out = append(out, got...)
		if len(out) >= maxTracks {
			out = out[:maxTracks]
			break
		}
	}
	c.main(func() { c.a.remember(out) })
	if mixed {
		one = nil
	}
	return out, one, nil
}

// lib finds a source by its ID or name, or the one open for "". Main thread.
func (a *app) agentLib(id string) (*library, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return a.library, nil
	}
	for _, lib := range a.libs {
		if lib.id == id || strings.EqualFold(lib.id, id) || strings.EqualFold(lib.name(), id) || strings.EqualFold(lib.src.Info().Name, id) {
			return lib, nil
		}
	}
	var ids []string
	for _, lib := range a.libs {
		ids = append(ids, lib.id)
	}
	return nil, fmt.Errorf("no source %q is on in MyGo Music; there are: %s", id, strings.Join(ids, ", "))
}

func (c *agentCall) lib(id string) (lib *library, err error) {
	if e := c.main(func() { lib, err = c.a.agentLib(id) }); e != nil {
		return nil, e
	}
	return lib, err
}

// able checks that a source does what, and has whom it needs signed in.
func (c *agentCall) able(lib *library, what, does string) error {
	var err error
	c.main(func() {
		switch {
		case !lib.can(what):
			err = fmt.Errorf("%s can't %s", lib.name(), does)
		case lib.signedOut():
			err = sourceError(lib, music.ErrSignIn)
		}
	})
	return err
}

// searchable are the sources to search: the one named, or all that can, the
// one open first.
func (c *agentCall) searchable(source string) ([]*library, error) {
	var libs []*library
	var err error
	c.main(func() {
		if strings.TrimSpace(source) != "" {
			var lib *library
			if lib, err = c.a.agentLib(source); err != nil {
				return
			}
			if !lib.can("search") {
				err = fmt.Errorf("%s can't search", lib.name())
				return
			}
			libs = []*library{lib}
			return
		}
		if c.a.library.can("search") {
			libs = append(libs, c.a.library)
		}
		for _, lib := range c.a.libs {
			if lib != c.a.library && lib.can("search") {
				libs = append(libs, lib)
			}
		}
		if len(libs) == 0 {
			err = errors.New("no source in MyGo Music can search")
		}
	})
	return libs, err
}

// What tools answer

type trackOut struct {
	Ref         string `json:"ref"`
	Title       string `json:"title"`
	Artists     string `json:"artists,omitempty"`
	Album       string `json:"album,omitempty"`
	Duration    string `json:"duration,omitempty"`
	Published   string `json:"published,omitempty"`
	Episode     bool   `json:"episode,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

func trackInfo(t music.Track) trackOut {
	out := trackOut{
		Ref: trackRef(&t), Title: t.Name, Artists: t.ArtistNames(), Album: t.Album.Name,
		Published: t.Published, Episode: t.ShowID != "", Unavailable: t.Unavailable,
	}
	if t.Duration > 0 {
		out.Duration = clock(t.Length())
	}
	return out
}

func trackInfos(tracks []music.Track, limit int) []trackOut {
	out := make([]trackOut, 0, min(len(tracks), limit))
	for _, t := range tracks[:min(len(tracks), limit)] {
		out = append(out, trackInfo(t))
	}
	return out
}

type albumOut struct {
	Ref      string `json:"ref"`
	Name     string `json:"name"`
	Artists  string `json:"artists,omitempty"`
	Released string `json:"released,omitempty"`
}

func albumInfo(source string, al music.Album) albumOut {
	names := make([]string, len(al.Artists))
	for i, ar := range al.Artists {
		names[i] = ar.Name
	}
	return albumOut{Ref: ref{"album", source, al.ID}.String(), Name: al.Name, Artists: strings.Join(names, ", "), Released: al.Released}
}

type artistOut struct {
	Ref       string `json:"ref"`
	Name      string `json:"name"`
	Following bool   `json:"following,omitempty"`
}

func artistInfo(source string, ar music.Artist) artistOut {
	return artistOut{Ref: ref{"artist", source, ar.ID}.String(), Name: ar.Name, Following: ar.Following}
}

type playlistOut struct {
	Ref         string `json:"ref"`
	Name        string `json:"name"`
	Owner       string `json:"owner,omitempty"`
	Songs       int    `json:"songs,omitempty"`
	Description string `json:"description,omitempty"`
	// Yours says it's the user's own, to edit; Fixed that its source keeps it,
	// as their liked songs.
	Yours bool `json:"yours,omitempty"`
	Fixed bool `json:"fixed,omitempty"`
}

func playlistInfo(source string, pl music.Playlist) playlistOut {
	n := max(pl.TrackCount, len(pl.Tracks))
	return playlistOut{
		Ref: ref{"playlist", source, pl.ID}.String(), Name: pl.Name, Owner: pl.Owner, Songs: n,
		Description: brief(pl.Description), Yours: pl.Mine, Fixed: pl.Fixed,
	}
}

type showOut struct {
	Ref         string `json:"ref"`
	Name        string `json:"name"`
	Publisher   string `json:"publisher,omitempty"`
	Episodes    int    `json:"episodes,omitempty"`
	Description string `json:"description,omitempty"`
	Subscribed  bool   `json:"subscribed,omitempty"`
}

func showInfo(source string, sh music.Show) showOut {
	return showOut{
		Ref: ref{"show", source, sh.ID}.String(), Name: sh.Name, Publisher: sh.Publisher,
		Episodes: sh.EpisodeCount, Description: brief(sh.Description), Subscribed: sh.Subscribed,
	}
}

type stationOut struct {
	Ref         string `json:"ref"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func stationInfo(source string, st music.Station) stationOut {
	return stationOut{Ref: ref{"station", source, st.ID}.String(), Name: st.Name, Description: brief(st.Description)}
}

// doneOut is what a call did, and what plays after.
type doneOut struct {
	Done       string `json:"done"`
	NowPlaying nowOut `json:"nowPlaying"`
}

// brief cuts a description to a line or two.
func brief(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		return string(r[:159]) + "…"
	}
	return s
}

// get_now_playing

type nowOut struct {
	State           string     `json:"state"` // playing, paused, loading or stopped
	Track           *trackOut  `json:"track,omitempty"`
	Source          string     `json:"source,omitempty"`
	Progress        string     `json:"progress,omitempty"`
	PositionSeconds *int       `json:"positionSeconds,omitempty"`
	DurationSeconds int        `json:"durationSeconds,omitempty"`
	Liked           *bool      `json:"liked,omitempty"`
	Lyric           string     `json:"lyric,omitempty"`
	NextLyric       string     `json:"nextLyric,omitempty"`
	Station         string     `json:"station,omitempty"`
	Problem         string     `json:"problem,omitempty"`
	Volume          int        `json:"volume"`
	Shuffle         bool       `json:"shuffle"`
	Repeat          string     `json:"repeat"`
	Speed           float64    `json:"speed"`
	SleepTimer      string     `json:"sleepTimer,omitempty"`
	UpNext          []trackOut `json:"upNext,omitempty"`
}

var repeatNames = map[player.RepeatMode]string{player.RepeatOff: "off", player.RepeatAll: "all", player.RepeatOne: "one"}

// agentNow is what plays, as an agent hears it. Main thread.
func (a *app) agentNow() nowOut {
	pl := a.pl
	out := nowOut{Volume: int(math.Round(a.volume * 100)), Shuffle: pl.Shuffle(), Repeat: repeatNames[pl.Repeat()], Speed: a.currentSpeed()}
	switch {
	case a.sleep.waitingForEnd:
		out.SleepTimer = "at the end of this track"
	case a.sleep.active:
		out.SleepTimer = clock(a.sleepRemaining())
	}
	tr := pl.Current()
	if tr == nil {
		out.State = "stopped"
		return out
	}
	switch {
	case pl.Loading():
		out.State = "loading"
	case pl.Playing():
		out.State = "playing"
	default:
		out.State = "paused"
	}
	info := trackInfo(*tr)
	out.Track = &info
	lib := a.trackLib(tr)
	out.Source = lib.name()
	if liked, ok := lib.liked[tr.ID]; ok && lib.canLike(tr) {
		out.Liked = &liked
	}
	pos, dur := pl.Position(), pl.Duration()
	secs := int(pos / time.Second)
	out.PositionSeconds, out.DurationSeconds = &secs, int(dur/time.Second)
	out.Progress = clock(pos) + " / " + clock(dur)
	if lines, _ := pl.Lyrics(); len(lines) > 0 {
		// Who wrote the words isn't what's sung.
		sung := func(i int) bool { return strings.TrimSpace(lines[i].Text) != "" && !lyrics.IsCredit(lines[i].Text) }
		i := lyrics.Index(lines, pos)
		if i >= 0 && sung(i) {
			out.Lyric = lines[i].Text
		}
		for k := max(i+1, 0); k < len(lines); k++ {
			if sung(k) {
				out.NextLyric = lines[k].Text
				break
			}
		}
	}
	if r := pl.Radio(); r != "" {
		out.Station = radioLabel(r)
	}
	out.Problem = pl.Err()
	up := a.upcoming(3)
	a.remember(append(up, *tr))
	out.UpNext = trackInfos(up, 3)
	return out
}

// upcoming are the next n songs of the queue. Main thread.
func (a *app) upcoming(n int) []music.Track {
	order, at := a.pl.PlayOrder()
	q := a.pl.Queue()
	var out []music.Track
	for k := at + 1; k < len(order) && len(out) < n; k++ {
		out = append(out, q[order[k]])
	}
	return out
}

func (c *agentCall) now() (out nowOut, err error) {
	err = c.main(func() { out = c.a.agentNow() })
	return out, err
}

// settled is what plays once what's on its way loaded, or after a while.
func (c *agentCall) settled() (nowOut, error) {
	deadline := time.Now().Add(agentSettle)
	for {
		var out nowOut
		busy := false
		if err := c.main(func() {
			out = c.a.agentNow()
			busy = c.a.pl.Loading() || c.a.radioStarting != ""
		}); err != nil {
			return out, err
		}
		if !busy || !time.Now().Before(deadline) {
			return out, nil
		}
		select {
		case <-c.ctx.Done():
			return out, c.ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (c *agentCall) getNowPlaying(json.RawMessage) (any, error) {
	out, err := c.now()
	if err != nil {
		return nil, err
	}
	if out.State == "stopped" {
		return struct {
			State  string `json:"state"`
			Note   string `json:"note"`
			Volume int    `json:"volume"`
		}{"stopped", "Nothing is playing. Use search and play to put something on.", out.Volume}, nil
	}
	return out, nil
}

// control_playback

func (c *agentCall) controlPlayback(args json.RawMessage) (any, error) {
	var p struct {
		Action  string   `json:"action"`
		Seek    *float64 `json:"seek"`
		Volume  *float64 `json:"volume"`
		Speed   *float64 `json:"speed"`
		Shuffle *bool    `json:"shuffle"`
		Repeat  string   `json:"repeat"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	want := player.RepeatOff
	switch p.Repeat {
	case "", "off":
	case "all":
		want = player.RepeatAll
	case "one":
		want = player.RepeatOne
	default:
		return nil, fmt.Errorf("repeat is off, all or one, not %q", p.Repeat)
	}
	if p.Action == "" && p.Seek == nil && p.Volume == nil && p.Speed == nil && p.Shuffle == nil && p.Repeat == "" {
		return nil, errors.New("give an action, seek, volume, speed, shuffle or repeat")
	}
	var err error
	var did []string
	skipped := false
	e := c.main(func() {
		a, pl := c.a, c.a.pl
		order, _ := pl.PlayOrder()
		empty := pl.Current() == nil && len(order) == 0
		tr := pl.Current()
		switch p.Action {
		case "":
		case "play", "pause", "toggle":
			if empty {
				err = errors.New("nothing is queued: use play to put something on")
				return
			}
			if p.Action == "toggle" || pl.Playing() != (p.Action == "play") {
				pl.TogglePlay()
			}
			if pl.Playing() {
				did = append(did, T("Played"))
			} else {
				did = append(did, T("Paused"))
			}
		case "next", "previous":
			if len(order) == 0 {
				err = errors.New("nothing is queued")
				return
			}
			if p.Action == "next" {
				pl.Next()
				did = append(did, T("Skipped to the next song"))
			} else {
				pl.Prev()
				did = append(did, T("Went back a song"))
			}
			skipped = true
		default:
			err = fmt.Errorf("action is play, pause, toggle, next or previous, not %q", p.Action)
			return
		}
		if p.Seek != nil {
			if tr == nil {
				err = errors.New("nothing is playing to seek in")
				return
			}
			to := time.Duration(max(*p.Seek, 0) * float64(time.Second))
			if d := pl.Duration(); d > 0 {
				to = min(to, d-time.Second)
			}
			pl.Seek(to)
			did = append(did, Tf("Went to %s", clock(to)))
		}
		if p.Volume != nil {
			v := min(max(*p.Volume, 0), 100) / 100
			a.setPlayerVolume(v)
			did = append(did, Tf("Set the volume to %d%%", int(math.Round(v*100))))
		}
		if p.Speed != nil {
			v := math.Round(min(max(*p.Speed, 0.5), 3)*100) / 100
			a.setPlaybackSpeed(v)
			did = append(did, Tf("Set the playback speed to %gx", v))
		}
		if p.Shuffle != nil && pl.Shuffle() != *p.Shuffle {
			pl.ToggleShuffle()
			if *p.Shuffle {
				did = append(did, T("Turned shuffle on"))
			} else {
				did = append(did, T("Turned shuffle off"))
			}
		}
		if p.Repeat != "" && pl.Repeat() != want {
			for pl.Repeat() != want {
				pl.CycleRepeat()
			}
			did = append(did, T("Changed repeat"))
		}
		if len(did) > 0 {
			c.did(strings.Join(did, T(", ")))
		}
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	if skipped {
		return c.settled()
	}
	return c.now()
}

// search

func (c *agentCall) search(args json.RawMessage) (any, error) {
	var p struct {
		Query  string `json:"query"`
		Type   string `json:"type"`
		Source string `json:"source"`
		Limit  int    `json:"limit"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	p.Query = strings.TrimSpace(p.Query)
	if p.Query == "" {
		return nil, errors.New("query is empty")
	}
	kind := music.SearchKind(p.Type)
	switch kind {
	case "":
		kind = music.SearchTracks
	case music.SearchTracks, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists, music.SearchShows:
	default:
		return nil, fmt.Errorf("type is tracks, albums, artists, playlists or shows, not %q", p.Type)
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 50)
	libs, err := c.searchable(p.Source)
	if err != nil {
		return nil, err
	}
	type found struct {
		Source  string `json:"source"`
		Name    string `json:"name"`
		Results []any  `json:"results"`
		More    bool   `json:"more,omitempty"`
		Error   string `json:"error,omitempty"`
	}
	sc := c
	if len(libs) > 1 {
		sc = &agentCall{a: c.a, ctx: c.ctx, who: c.who, wait: searchAllWait}
	}
	all := make([]found, len(libs))
	var tracks [][]music.Track
	tracks = make([][]music.Track, len(libs))
	done := make(chan struct{}, len(libs))
	for i, lib := range libs {
		all[i] = found{Source: lib.id, Name: lib.name(), Results: []any{}}
		go func() {
			defer func() { done <- struct{}{} }()
			res, err := sc.searchAt(lib, p.Query, kind, limit)
			if err != nil {
				all[i].Error = err.Error()
				return
			}
			all[i].More = res.More
			tracks[i] = res.Tracks
			for _, t := range res.Tracks {
				all[i].Results = append(all[i].Results, trackInfo(t))
			}
			for _, al := range res.Albums {
				all[i].Results = append(all[i].Results, albumInfo(lib.id, al))
			}
			for _, ar := range res.Artists {
				all[i].Results = append(all[i].Results, artistInfo(lib.id, ar))
			}
			for _, pl := range res.Playlists {
				// Whose a playlist found is, its source may not say right.
				info := playlistInfo(lib.id, pl)
				info.Yours, info.Fixed = false, false
				all[i].Results = append(all[i].Results, info)
			}
			for _, sh := range res.Shows {
				all[i].Results = append(all[i].Results, showInfo(lib.id, sh))
			}
		}()
	}
	for range libs {
		<-done
	}
	c.main(func() {
		for _, list := range tracks {
			c.a.remember(list)
		}
	})
	if len(all) == 1 && all[0].Error != "" {
		return nil, errors.New(all[0].Error)
	}
	// Sources that found nothing are only named.
	var some []found
	var none []string
	for _, f := range all {
		if len(f.Results) > 0 || f.Error != "" {
			some = append(some, f)
		} else {
			none = append(none, f.Name)
		}
	}
	if len(some) == 0 {
		return fmt.Sprintf("Nothing found for %q in %s.", p.Query, strings.Join(none, ", ")), nil
	}
	return struct {
		Query        string           `json:"query"`
		Type         music.SearchKind `json:"type"`
		Sources      []found          `json:"sources"`
		NothingFound []string         `json:"nothingFoundIn,omitempty"`
	}{p.Query, kind, some, none}, nil
}

// searchAt searches a source for up to limit results, a few pages at most.
func (c *agentCall) searchAt(lib *library, query string, kind music.SearchKind, limit int) (*music.SearchResult, error) {
	var all music.SearchResult
	for page := 0; page < 3 && all.Len() < limit; page++ {
		offset := all.Len()
		res, err := ask(c, lib, func() (*music.SearchResult, error) { return answered(lib.src.Search(query, kind, offset)) })
		if err != nil {
			if page > 0 {
				break
			}
			return nil, err
		}
		for i := range res.Tracks {
			if res.Tracks[i].Source == "" {
				res.Tracks[i].Source = lib.id
			}
		}
		all.Tracks = append(all.Tracks, res.Tracks...)
		all.Albums = append(all.Albums, res.Albums...)
		all.Artists = append(all.Artists, res.Artists...)
		all.Playlists = append(all.Playlists, res.Playlists...)
		all.Shows = append(all.Shows, res.Shows...)
		all.More = res.More
		if !res.More || res.Len() == 0 {
			break
		}
	}
	cut := func(n int) int { return min(n, limit) }
	if all.Len() > limit {
		all.More = true
	}
	all.Tracks = all.Tracks[:cut(len(all.Tracks))]
	all.Albums = all.Albums[:cut(len(all.Albums))]
	all.Artists = all.Artists[:cut(len(all.Artists))]
	all.Playlists = all.Playlists[:cut(len(all.Playlists))]
	all.Shows = all.Shows[:cut(len(all.Shows))]
	return &all, nil
}

// play

func (c *agentCall) play(args json.RawMessage) (any, error) {
	var p struct {
		Refs    []string `json:"refs"`
		Query   string   `json:"query"`
		Source  string   `json:"source"`
		Mode    string   `json:"mode"`
		Shuffle bool     `json:"shuffle"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	switch p.Mode {
	case "":
		p.Mode = "now"
	case "now", "next", "last":
	default:
		return nil, fmt.Errorf("mode is now, next or last, not %q", p.Mode)
	}
	p.Query = strings.TrimSpace(p.Query)
	if len(p.Refs) == 0 && p.Query == "" {
		return nil, errors.New("give refs to play, or a query")
	}

	var tracks []music.Track
	picked := false // one song the agent chose, which stays if it can't play
	if len(p.Refs) == 0 {
		t, err := c.topTrack(p.Query, p.Source)
		if err != nil {
			return nil, err
		}
		tracks, picked = []music.Track{t}, true
	} else {
		if len(p.Refs) == 1 {
			if r, lib, err := c.ref(p.Refs[0]); err == nil && r.kind == "station" {
				if p.Mode != "now" {
					return nil, errors.New("a station plays by itself, now: its mode can only be now")
				}
				return c.playStation(lib, r.id)
			}
		}
		var err error
		if tracks, _, err = c.tracks(p.Refs); err != nil {
			return nil, err
		}
		picked = len(tracks) == 1 && len(p.Refs) == 1 && strings.HasPrefix(strings.TrimSpace(p.Refs[0]), "track:")
	}
	if !picked {
		tracks = playable(tracks)
	}
	if len(tracks) == 0 {
		return nil, errors.New("there's nothing there that can be played")
	}

	first := tracks[0]
	var done string
	err := c.main(func() {
		pl := c.a.pl
		order, _ := pl.PlayOrder()
		mode := p.Mode
		if mode != "now" && len(order) == 0 {
			mode = "now"
		}
		switch mode {
		case "now":
			switch {
			case p.Shuffle:
				pl.PlayShuffled(tracks)
			case picked:
				pl.PlayTrack(tracks, 0)
			default:
				pl.PlayQueue(tracks, 0)
			}
			if cur := pl.Current(); cur != nil {
				first = *cur
			}
			c.did(Tf("Played “%s”", first.Name))
			done = fmt.Sprintf("Playing %q", first.Name)
			if len(tracks) > 1 {
				done += fmt.Sprintf(", then %d more", len(tracks)-1)
			}
		case "next":
			pl.PlayNextAll(tracks)
			c.did(Tf("Put “%s” next", first.Name))
			done = fmt.Sprintf("Put %s after the song playing", songCount(tracks))
		case "last":
			pl.EnqueueAll(tracks)
			c.did(Tf("Queued “%s”", first.Name))
			done = fmt.Sprintf("Added %s to the end of the queue", songCount(tracks))
		}
	})
	if err != nil {
		return nil, err
	}
	now, err := c.settled()
	if err != nil {
		return nil, err
	}
	return doneOut{done, now}, nil
}

// songCount says how many songs, or which one for one.
func songCount(tracks []music.Track) string {
	if len(tracks) == 1 {
		return fmt.Sprintf("%q", tracks[0].Name)
	}
	return fmt.Sprintf("%d songs", len(tracks))
}

// topTrack is the song a search finds first, the source named or the one open
// first, then the others.
func (c *agentCall) topTrack(query, source string) (music.Track, error) {
	libs, err := c.searchable(source)
	if err != nil {
		return music.Track{}, err
	}
	var errs []string
	for _, lib := range libs {
		res, err := ask(c, lib, func() (*music.SearchResult, error) { return answered(lib.src.Search(query, music.SearchTracks, 0)) })
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if ok := playable(res.Tracks); len(ok) > 0 {
			t := ok[0]
			if t.Source == "" {
				t.Source = lib.id
			}
			c.main(func() { c.a.remember([]music.Track{t}) })
			return t, nil
		}
	}
	if len(errs) > 0 {
		return music.Track{}, fmt.Errorf("found no song for %q (%s)", query, strings.Join(errs, "; "))
	}
	return music.Track{}, fmt.Errorf("found no song for %q", query)
}

// playStation starts a station of lib's.
func (c *agentCall) playStation(lib *library, id string) (any, error) {
	if err := c.able(lib, "stationNext", "play stations"); err != nil {
		return nil, err
	}
	var st *music.Station
	c.main(func() {
		if i := slices.IndexFunc(lib.stations, func(s music.Station) bool { return s.ID == id }); i >= 0 {
			s := lib.stations[i]
			st = &s
		}
	})
	if st == nil {
		list, err := ask(c, lib, lib.src.Stations)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(list, func(s music.Station) bool { return s.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("%s has no station %s", lib.name(), id)
		}
		st = &list[i]
	}
	c.main(func() {
		c.a.playStation(lib, st)
		c.did(Tf("Played %s", st.Name))
	})
	now, err := c.settled()
	if err != nil {
		return nil, err
	}
	return doneOut{fmt.Sprintf("Playing the station %q", st.Name), now}, nil
}

// get_queue and edit_queue

type queuedOut struct {
	Position int `json:"position"`
	trackOut
	Playing bool `json:"playing,omitempty"`
}

type queueOut struct {
	Total   int         `json:"total"`
	Playing int         `json:"playing,omitempty"` // the position of the song playing
	Station string      `json:"station,omitempty"`
	Songs   []queuedOut `json:"songs"`
	More    int         `json:"more,omitempty"` // songs after those listed
	Note    string      `json:"note,omitempty"`
}

// agentQueue is the queue around the song playing. Main thread.
func (a *app) agentQueue(limit int) queueOut {
	pl := a.pl
	order, at := pl.PlayOrder()
	q := pl.Queue()
	if at < 0 || len(order) == 0 {
		return queueOut{Songs: []queuedOut{}, Note: "The queue is empty."}
	}
	from, to := max(0, at-2), min(len(order), at+1+limit)
	songs := make([]queuedOut, 0, to-from)
	var seen []music.Track
	for k := from; k < to; k++ {
		t := q[order[k]]
		seen = append(seen, t)
		songs = append(songs, queuedOut{Position: k + 1, trackOut: trackInfo(t), Playing: k == at})
	}
	a.remember(seen)
	out := queueOut{Total: len(order), Playing: at + 1, Songs: songs, More: len(order) - to}
	if r := pl.Radio(); r != "" {
		out.Station = radioLabel(r)
	}
	return out
}

func (c *agentCall) getQueue(args json.RawMessage) (any, error) {
	var p struct {
		Limit int `json:"limit"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	if p.Limit <= 0 {
		p.Limit = 20
	}
	var out queueOut
	err := c.main(func() { out = c.a.agentQueue(min(p.Limit, 200)) })
	return out, err
}

func (c *agentCall) editQueue(args json.RawMessage) (any, error) {
	var p struct {
		Action    string `json:"action"`
		Positions []int  `json:"positions"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	var err error
	var done string
	jumped := false
	e := c.main(func() {
		pl := c.a.pl
		order, at := pl.PlayOrder()
		if len(order) == 0 {
			err = errors.New("the queue is empty")
			return
		}
		switch p.Action {
		case "jump":
			if len(p.Positions) != 1 {
				err = errors.New("jump takes one position")
				return
			}
			k := p.Positions[0] - 1
			if k < 0 || k >= len(order) {
				err = fmt.Errorf("the queue has positions 1 to %d", len(order))
				return
			}
			t := pl.Queue()[order[k]]
			pl.Jump(order[k])
			jumped = true
			done = fmt.Sprintf("Jumped to %q", t.Name)
			c.did(Tf("Played “%s”", t.Name))
		case "remove":
			var places []int
			kept := false
			for _, pos := range p.Positions {
				switch k := pos - 1; {
				case k == at:
					kept = true
				case k >= 0 && k < len(order):
					places = append(places, k)
				}
			}
			if len(places) == 0 {
				err = errors.New("no song to remove at those positions; the song playing stays")
				return
			}
			pl.RemovePlaced(places)
			done = fmt.Sprintf("Removed %d songs from the queue", len(places))
			if kept {
				done += "; the song playing stays"
			}
			c.did(T("Changed the queue"))
		case "clear":
			n := len(order) - at - 1
			pl.ClearUpcoming()
			done = fmt.Sprintf("Cleared %d songs after the one playing", n)
			c.did(T("Cleared the queue"))
		default:
			err = fmt.Errorf("action is jump, remove or clear, not %q", p.Action)
		}
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	if jumped {
		now, err := c.settled()
		if err != nil {
			return nil, err
		}
		return doneOut{done, now}, nil
	}
	var queue queueOut
	if err := c.main(func() { queue = c.a.agentQueue(10) }); err != nil {
		return nil, err
	}
	return struct {
		Done  string   `json:"done"`
		Queue queueOut `json:"queue"`
	}{done, queue}, nil
}

// get_lyrics

func (c *agentCall) getLyrics(args json.RawMessage) (any, error) {
	var p struct {
		Ref string `json:"ref"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	tr, lib, err := c.track(p.Ref)
	if err != nil {
		return nil, err
	}
	var lines []lyrics.Line
	loaded, current := false, false
	pos := time.Duration(-1)
	c.main(func() {
		if cur := c.a.pl.Current(); cur != nil && sameTrack(cur, &tr) {
			current = true
			lines, loaded = c.a.pl.Lyrics()
			pos = c.a.pl.Position()
		}
	})
	if !loaded {
		if !lib.can("lyrics") {
			return fmt.Sprintf("%s has no lyrics for songs.", lib.name()), nil
		}
		l, err := ask(c, lib, func() (*music.Lyrics, error) { return lib.src.Lyrics(tr.ID) })
		if err != nil {
			return nil, err
		}
		if l != nil {
			lines = lyrics.FromSource(l)
		}
	}
	title := fmt.Sprintf("%q", tr.Name)
	if by := tr.ArtistNames(); by != "" {
		title += " by " + by
	}
	if len(lines) == 0 {
		return "No lyrics for " + title + ".", nil
	}
	at := -1
	if current {
		at = lyrics.Index(lines, pos)
	}
	var b strings.Builder
	b.WriteString("Lyrics of " + title + ":\n")
	for i, l := range lines {
		text := strings.TrimSpace(l.Text)
		if text == "" {
			continue
		}
		mark := "  "
		if i == at {
			mark = "▶ "
		}
		fmt.Fprintf(&b, "%s[%s] %s", mark, clock(l.At), text)
		if tl := strings.TrimSpace(l.Translation); tl != "" {
			b.WriteString(" / " + tl)
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// like

func (c *agentCall) like(args json.RawMessage) (any, error) {
	var p struct {
		Ref   string `json:"ref"`
		Liked *bool  `json:"liked"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	on := p.Liked == nil || *p.Liked
	tr, lib, err := c.track(p.Ref)
	if err != nil {
		return nil, err
	}
	var can, out bool
	var epoch, version uint64
	var listener string
	if err := c.main(func() {
		can, out = lib.canLike(&tr), lib.signedOut()
		epoch, version, listener = lib.likeEpoch, lib.likeVersions[tr.ID], lib.listener()
	}); err != nil {
		return nil, err
	}
	switch {
	case !can:
		return nil, fmt.Errorf("%s can't like that", lib.name())
	case out:
		return nil, sourceError(lib, music.ErrSignIn)
	}
	send := lib.src.Like
	if tr.ShowID != "" {
		send = lib.src.LikeEpisode
	}
	if err := do(c, lib, func() error { return send(tr.ID, on) }); err != nil {
		return nil, err
	}
	c.main(func() {
		// 外部控制也要尊重换号和更晚的手动点击，不能把旧回执写给新账号。
		if lib.likeEpoch != epoch || lib.listener() != listener || lib.likeVersions[tr.ID] != version || lib.likeWrites[tr.ID] != nil {
			return
		}
		lib.likeVersions[tr.ID]++
		delete(lib.likesPending, tr.ID)
		delete(lib.likesFailed, tr.ID)
		c.a.resolveShortcutLike(lib, tr.ID, false)
		if lib.liked == nil {
			lib.liked = map[string]bool{}
		}
		lib.liked[tr.ID] = on
		bump(c.a.likesRev)
		c.a.likedChanged(lib, tr, on)
		if on {
			c.did(Tf("Liked “%s”", tr.Name))
		} else {
			c.did(Tf("Unliked “%s”", tr.Name))
		}
	})
	if on {
		return fmt.Sprintf("Liked %q.", tr.Name), nil
	}
	return fmt.Sprintf("Unliked %q.", tr.Name), nil
}

// get_library

func (c *agentCall) getLibrary(args json.RawMessage) (any, error) {
	var p struct {
		Section string `json:"section"`
		Source  string `json:"source"`
		Offset  int    `json:"offset"`
		Limit   int    `json:"limit"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	if p.Limit <= 0 {
		p.Limit = 50
	}
	limit, offset := min(p.Limit, 200), max(p.Offset, 0)
	need := map[string]string{"playlists": "playlists", "liked": "liked", "albums": "savedAlbums", "stations": "stations", "shows": "shows", "recent": "recent"}[p.Section]
	lib, err := c.lib(p.Source)
	if err != nil {
		return nil, err
	}
	// The others that have the section, and without a source named, the
	// first of them, if the one open has none.
	var others []string
	c.main(func() {
		for _, l := range c.a.libs {
			if l != lib && l.can(need) {
				others = append(others, l.id)
			}
		}
		if strings.TrimSpace(p.Source) == "" && !lib.can(need) && len(others) > 0 {
			lib, _ = c.a.agentLib(others[0])
			others = others[1:]
		}
	})
	var items []any
	more := false
	switch p.Section {
	case "playlists":
		if err := c.able(lib, "playlists", "list playlists"); err != nil {
			return nil, err
		}
		lists, err := ask(c, lib, lib.src.Playlists)
		if err != nil {
			return nil, err
		}
		for _, pl := range lists[:min(len(lists), limit)] {
			items = append(items, playlistInfo(lib.id, pl))
		}
		more = len(lists) > limit
	case "liked":
		if err := c.able(lib, "liked", "list liked songs"); err != nil {
			return nil, err
		}
		tracks, more1, err := window(c, lib, offset, limit, func(at int) ([]music.Track, bool, error) {
			page, err := answered(lib.src.Liked(at))
			if err != nil {
				return nil, false, err
			}
			return page.Tracks, page.More, nil
		})
		if err != nil {
			return nil, err
		}
		more = more1
		for i := range tracks {
			if tracks[i].Source == "" {
				tracks[i].Source = lib.id
			}
		}
		c.main(func() { c.a.remember(tracks) })
		for _, t := range tracks {
			items = append(items, trackInfo(t))
		}
	case "albums":
		if err := c.able(lib, "savedAlbums", "list saved albums"); err != nil {
			return nil, err
		}
		albums, more2, err := window(c, lib, offset, limit, func(at int) ([]music.Album, bool, error) {
			list, err := answered(lib.src.SavedAlbums(at))
			if err != nil {
				return nil, false, err
			}
			return list.Albums, list.More, nil
		})
		if err != nil {
			return nil, err
		}
		for _, al := range albums {
			items = append(items, albumInfo(lib.id, al))
		}
		more = more2
	case "stations":
		if err := c.able(lib, "stations", "list stations"); err != nil {
			return nil, err
		}
		list, err := ask(c, lib, lib.src.Stations)
		if err != nil {
			return nil, err
		}
		for _, st := range list[:min(len(list), limit)] {
			items = append(items, stationInfo(lib.id, st))
		}
		more = len(list) > limit
	case "shows":
		if err := c.able(lib, "shows", "list podcasts"); err != nil {
			return nil, err
		}
		list, err := ask(c, lib, lib.src.Shows)
		if err != nil {
			return nil, err
		}
		for _, sh := range list[:min(len(list), limit)] {
			items = append(items, showInfo(lib.id, sh))
		}
		more = len(list) > limit
	case "recent":
		if err := c.able(lib, "recent", "list songs played lately"); err != nil {
			return nil, err
		}
		list, err := ask(c, lib, lib.src.Recent)
		if err != nil {
			return nil, err
		}
		for i := range list {
			if list[i].Source == "" {
				list[i].Source = lib.id
			}
		}
		list = list[:min(len(list), limit)]
		c.main(func() { c.a.remember(list) })
		for _, t := range list {
			items = append(items, trackInfo(t))
		}
	default:
		return nil, fmt.Errorf("section is playlists, liked, albums, stations, shows or recent, not %q", p.Section)
	}
	out := struct {
		Source  string `json:"source"`
		Section string `json:"section"`
		Items   []any  `json:"items"`
		More    bool   `json:"more,omitempty"`
		Note    string `json:"note,omitempty"`
	}{lib.id, p.Section, items, more, ""}
	if items == nil {
		out.Items = []any{}
		if len(others) > 0 {
			out.Note = "Nothing here at " + lib.id + "; other sources have " + p.Section + ": " + strings.Join(others, ", ")
		}
	}
	return out, nil
}

// maxPages is how many pages window reads at most.
const maxPages = 100

// window is what a source lists from offset, limit of it, and whether there's
// more after: read a page at a time from the start, as a source may answer
// all it has at once, ignoring offset, and say no more after it.
func window[T any](c *agentCall, lib *library, offset, limit int, page func(at int) ([]T, bool, error)) ([]T, bool, error) {
	var all []T
	more := false
	for n := 0; n < maxPages && len(all) < offset+limit; n++ {
		at := len(all)
		type got struct {
			items []T
			more  bool
		}
		g, err := ask(c, lib, func() (got, error) {
			items, more, err := page(at)
			return got{items, more}, err
		})
		if err != nil {
			return nil, false, err
		}
		all = append(all, g.items...)
		if more = g.more && len(g.items) > 0; !more {
			break
		}
	}
	from, to := min(offset, len(all)), min(offset+limit, len(all))
	return all[from:to], more || len(all) > to, nil
}

// get_details

func (c *agentCall) getDetails(args json.RawMessage) (any, error) {
	var p struct {
		Ref   string `json:"ref"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	if p.Limit <= 0 {
		p.Limit = 100
	}
	limit := min(p.Limit, 500)
	r, lib, err := c.ref(p.Ref)
	if err != nil {
		return nil, err
	}
	stamp := func(tracks []music.Track) []music.Track {
		for i := range tracks {
			if tracks[i].Source == "" {
				tracks[i].Source = lib.id
			}
		}
		c.main(func() { c.a.remember(tracks) })
		return tracks
	}
	switch r.kind {
	case "track":
		tr, _, err := c.track(p.Ref)
		if err != nil {
			return nil, err
		}
		out := struct {
			Track       trackOut    `json:"track"`
			Album       *albumOut   `json:"album,omitempty"`
			Artists     []artistOut `json:"artists,omitempty"`
			Description string      `json:"description,omitempty"`
		}{Track: trackInfo(tr), Description: tr.Description}
		if tr.Album.ID != "" {
			al := albumInfo(lib.id, tr.Album)
			out.Album = &al
		}
		for _, ar := range tr.Artists {
			if ar.ID != "" {
				out.Artists = append(out.Artists, artistInfo(lib.id, ar))
			}
		}
		return out, nil
	case "album":
		page, err := ask(c, lib, func() (*music.AlbumPage, error) { return answered(lib.src.Album(r.id)) })
		if err != nil {
			return nil, err
		}
		tracks := stamp(page.Tracks)
		return struct {
			Album albumOut   `json:"album"`
			Total int        `json:"total"`
			Songs []trackOut `json:"songs"`
		}{albumInfo(lib.id, page.Album), len(tracks), trackInfos(tracks, limit)}, nil
	case "playlist":
		pl, err := ask(c, lib, func() (*music.Playlist, error) { return answered(lib.src.Playlist(r.id)) })
		if err != nil {
			return nil, err
		}
		tracks := stamp(pl.Tracks)
		info := playlistInfo(lib.id, *pl)
		return struct {
			Playlist playlistOut `json:"playlist"`
			Total    int         `json:"total"`
			Loaded   int         `json:"loaded"`
			Songs    []trackOut  `json:"songs"`
		}{info, info.Songs, len(tracks), trackInfos(tracks, limit)}, nil
	case "artist":
		page, err := ask(c, lib, func() (*music.ArtistPage, error) { return answered(lib.src.Artist(r.id)) })
		if err != nil {
			return nil, err
		}
		tracks := stamp(page.Tracks)
		albums := make([]albumOut, 0, len(page.Albums))
		for _, al := range page.Albums[:min(len(page.Albums), limit)] {
			albums = append(albums, albumInfo(lib.id, al))
		}
		return struct {
			Artist   artistOut  `json:"artist"`
			TopSongs []trackOut `json:"topSongs"`
			Albums   []albumOut `json:"albums"`
		}{artistInfo(lib.id, page.Artist), trackInfos(tracks, limit), albums}, nil
	case "show":
		page, err := ask(c, lib, func() (*music.ShowPage, error) { return answered(lib.src.Show(r.id, 0)) })
		if err != nil {
			return nil, err
		}
		eps := stamp(page.Episodes)
		return struct {
			Show     showOut    `json:"show"`
			Episodes []trackOut `json:"episodes"`
			More     bool       `json:"more,omitempty"`
		}{showInfo(lib.id, page.Show), trackInfos(eps, limit), page.More || len(eps) > limit}, nil
	}
	return nil, fmt.Errorf("a %s has no details: play it instead", r.kind)
}

// create_playlist and edit_playlist

func (c *agentCall) createPlaylist(args json.RawMessage) (any, error) {
	var p struct {
		Name   string   `json:"name"`
		Tracks []string `json:"tracks"`
		Source string   `json:"source"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, errors.New("name is empty")
	}
	var tracks []music.Track
	var lib *library
	if len(p.Tracks) > 0 {
		var err error
		if tracks, lib, err = c.tracks(p.Tracks); err != nil {
			return nil, err
		}
		if lib == nil {
			return nil, errors.New("those songs are of several sources: a playlist holds the songs of one")
		}
		if p.Source != "" {
			named, err := c.lib(p.Source)
			if err != nil {
				return nil, err
			}
			if named != lib {
				return nil, fmt.Errorf("those songs are of %s, not %s: a playlist holds its own source's songs", lib.id, named.id)
			}
		}
	} else {
		var err error
		if lib, err = c.lib(p.Source); err != nil {
			return nil, err
		}
	}
	if err := c.able(lib, "createPlaylist", "make playlists"); err != nil {
		return nil, err
	}
	if len(tracks) > 0 {
		if err := c.able(lib, "addToPlaylist", "add songs to playlists"); err != nil {
			return nil, err
		}
	}
	pl, err := ask(c, lib, func() (*music.Playlist, error) { return answered(lib.src.CreatePlaylist(name)) })
	if err != nil {
		return nil, err
	}
	info := playlistInfo(lib.id, *pl)
	added := 0
	var addErr error
	if len(tracks) > 0 {
		ids := make([]string, len(tracks))
		for i, t := range tracks {
			ids[i] = t.ID
		}
		if addErr = do(c, lib, func() error { return lib.src.AddToPlaylist(pl.ID, ids) }); addErr == nil {
			added = len(ids)
		}
	}
	c.main(func() {
		c.a.loadMine(lib)
		c.did(Tf("Made the playlist “%s”", pl.Name))
	})
	info.Songs, info.Yours = added, true
	done := fmt.Sprintf("Made the playlist %q with %d songs", pl.Name, added)
	if addErr != nil {
		done = fmt.Sprintf("Made the playlist %q, but couldn't add its songs: %v", pl.Name, addErr)
	}
	return struct {
		Done     string      `json:"done"`
		Playlist playlistOut `json:"playlist"`
	}{done, info}, nil
}

func (c *agentCall) editPlaylist(args json.RawMessage) (any, error) {
	var p struct {
		Playlist string   `json:"playlist"`
		Add      []string `json:"add"`
		Remove   []string `json:"remove"`
		Name     string   `json:"name"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(p.Name)
	if len(p.Add) == 0 && len(p.Remove) == 0 && name == "" {
		return nil, errors.New("give songs to add or remove, or a name")
	}
	r, lib, err := c.ref(p.Playlist)
	if err != nil {
		return nil, err
	}
	if r.kind != "playlist" {
		return nil, fmt.Errorf("%s is a %s, not a playlist", p.Playlist, r.kind)
	}
	var fixed bool
	c.main(func() {
		i := slices.IndexFunc(lib.mine, func(pl music.Playlist) bool { return pl.ID == r.id })
		fixed = i >= 0 && lib.mine[i].Fixed
	})
	if fixed {
		return nil, fmt.Errorf("%s keeps that playlist itself, as the user's liked songs: use like instead", lib.name())
	}
	var did []string
	var errs []string
	if len(p.Add) > 0 {
		tracks, from, err := c.tracks(p.Add)
		switch {
		case err != nil:
			return nil, err
		case from != lib:
			return nil, fmt.Errorf("songs to add have to be of %s, the playlist's source", lib.id)
		}
		if err := c.able(lib, "addToPlaylist", "add songs to playlists"); err != nil {
			return nil, err
		}
		ids := make([]string, len(tracks))
		for i, t := range tracks {
			ids[i] = t.ID
		}
		if err := do(c, lib, func() error { return lib.src.AddToPlaylist(r.id, ids) }); err != nil {
			errs = append(errs, "adding: "+err.Error())
		} else {
			did = append(did, fmt.Sprintf("added %s", songCount(tracks)))
		}
	}
	if len(p.Remove) > 0 {
		if err := c.able(lib, "removeFromPlaylist", "remove songs from playlists"); err != nil {
			return nil, err
		}
		var ids []string
		for _, s := range p.Remove {
			tr, tlib, err := c.ref(s)
			if err != nil {
				return nil, err
			}
			if tr.kind != "track" || tlib != lib {
				return nil, fmt.Errorf("%s isn't a song of %s", s, lib.id)
			}
			ids = append(ids, tr.id)
		}
		if err := do(c, lib, func() error { return lib.src.RemoveFromPlaylist(r.id, ids) }); err != nil {
			errs = append(errs, "removing: "+err.Error())
		} else {
			did = append(did, fmt.Sprintf("removed %d songs", len(ids)))
		}
	}
	if name != "" {
		if err := c.able(lib, "renamePlaylist", "rename playlists"); err != nil {
			return nil, err
		}
		if err := do(c, lib, func() error { return lib.src.RenamePlaylist(r.id, name) }); err != nil {
			errs = append(errs, "renaming: "+err.Error())
		} else {
			did = append(did, fmt.Sprintf("renamed it %q", name))
		}
	}
	c.main(func() {
		if name != "" {
			lib.setPlaylistName(r.id, name)
		}
		c.a.playlistChanged(lib, r.id)
		if len(did) > 0 {
			c.did(T("Changed a playlist"))
		}
	})
	if len(did) == 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	done := "Done: " + strings.Join(did, ", ")
	if len(errs) > 0 {
		done += ". But " + strings.Join(errs, "; ")
	}
	return done + ".", nil
}

// list_sources

func (c *agentCall) listSources(json.RawMessage) (any, error) {
	type sourceOut struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Open     bool     `json:"open,omitempty"`
		Plays    string   `json:"plays"`
		Account  string   `json:"account,omitempty"`
		SignedIn *bool    `json:"signedIn,omitempty"`
		Can      []string `json:"can"`
	}
	abilities := []struct{ cap, say string }{
		{"search", "search"}, {"playlists", "playlists"}, {"liked", "liked songs"}, {"like", "like"},
		{"savedAlbums", "saved albums"}, {"stations", "stations"}, {"shows", "podcasts"},
		{"recent", "recently played"}, {"lyrics", "lyrics"}, {"createPlaylist", "make playlists"},
		{"addToPlaylist", "edit playlists"},
	}
	var out []sourceOut
	err := c.main(func() {
		for _, lib := range c.a.libs {
			s := sourceOut{ID: lib.id, Name: lib.name(), Open: lib == c.a.library, Plays: "in the app", Can: []string{}}
			if lib.src.Info().Playback == music.PlaybackRemote {
				s.Plays = "elsewhere, in its own app"
			}
			if lib.account != nil {
				s.Account = lib.account.Name
			}
			if lib.can("signIn") && lib.accountAsked {
				in := lib.account != nil
				s.SignedIn = &in
			}
			for _, ab := range abilities {
				if lib.can(ab.cap) {
					s.Can = append(s.Can, ab.say)
				}
			}
			out = append(out, s)
		}
	})
	return struct {
		Sources []sourceOut `json:"sources"`
	}{out}, err
}

// show_app

func (c *agentCall) showApp(args json.RawMessage) (any, error) {
	var p struct {
		View string `json:"view"`
	}
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	var err error
	e := c.main(func() {
		a := c.a
		switch p.View {
		case "", "main":
		case "now_playing", "lyrics", "queue":
			if a.pl.Current() == nil {
				err = errors.New("nothing is playing, so Now Playing has nothing to show")
				return
			}
			switch p.View {
			case "lyrics":
				a.npPane.Set(a.lyricsPaneChosen())
			case "queue":
				a.npPane.Set(paneQueue)
			}
			a.nowPlaying.Set(true)
		default:
			err = fmt.Errorf("view is main, now_playing, lyrics or queue, not %q", p.View)
			return
		}
		a.showMain()
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return "MyGo Music is in front.", nil
}

// downloadOut is what the download tool queued.
type downloadOut struct {
	Queued  int    `json:"queued"`
	Skipped int    `json:"skipped"`
	Folder  string `json:"folder,omitempty"`
}

// download keeps songs on this computer, as the app's Download buttons do, but
// without their prompt: an agent can't fill in a dialog.
func (c *agentCall) download(args json.RawMessage) (any, error) {
	var in struct {
		Refs   []string `json:"refs"`
		Query  string   `json:"query"`
		Source string   `json:"source"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	var tracks []music.Track
	switch {
	case len(in.Refs) > 0:
		got, _, err := c.tracks(in.Refs)
		if err != nil {
			return nil, err
		}
		tracks = got
	case strings.TrimSpace(in.Query) != "":
		tr, err := c.topTrack(in.Query, in.Source)
		if err != nil {
			return nil, err
		}
		tracks = []music.Track{tr}
	default:
		return nil, errors.New("give refs or a query")
	}
	tracks = tracks[:min(len(tracks), maxTracks)]
	var out downloadOut
	var failure error
	e := c.main(func() {
		items, skipped := c.a.collectDownloadPromptItems(tracks)
		out.Skipped = skipped
		if len(items) == 0 {
			failure = errors.New("that source can't keep songs on this computer: the user picks a downloadable source in the app")
			return
		}
		dir, err := c.a.resolveAndEnsureDownloadDir(c.a.downloadFolder(), strings.TrimSpace(c.a.settings.DownloadDirectory) == "")
		if err != nil {
			failure = errors.New("the download folder can't be used: the user sets one in MyGo Music's Settings, under Downloads")
			return
		}
		out.Folder = dir
		out.Queued = c.a.enqueuePromptItems(items, skipped, len(items) > 1, dir, c.a.downloadQuality(), c.a.settings.DownloadName, "", "")
		if out.Queued > 0 {
			c.did(Tf("Queued %d songs for download", out.Queued))
		}
	})
	if e != nil {
		return nil, e
	}
	if failure != nil {
		return nil, failure
	}
	if out.Queued == 0 {
		return nil, errors.New("nothing was queued: those songs are already downloading, or their source can't download them")
	}
	return out, nil
}

// downloadTaskOut is one download, as agents see it.
type downloadTaskOut struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Percent *int   `json:"percent,omitempty"`
	Status  string `json:"status,omitempty"`
	Path    string `json:"path,omitempty"`
}

// getDownloads says what's downloading, and how the recent ones went.
func (c *agentCall) getDownloads(args json.RawMessage) (any, error) {
	var in struct {
		Limit int `json:"limit"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	limit := 20
	if in.Limit > 0 {
		limit = min(in.Limit, 100)
	}
	out := struct {
		Downloads []downloadTaskOut `json:"downloads"`
		Running   int               `json:"running"`
		Done      int               `json:"done"`
		Failed    int               `json:"failed"`
	}{Downloads: []downloadTaskOut{}}
	e := c.main(func() {
		for _, d := range c.a.downloads.tasks {
			name := d.track.Name
			if name == "" {
				name = d.track.ID
			}
			state := "downloading"
			percent := 0
			status := ""
			if d.card != nil {
				if d.card.status != "" {
					status = d.card.status
				}
				if d.card.progress != nil {
					percent = int(math.Round(*d.card.progress * 100))
				}
				switch d.card.state {
				case backgroundTaskSucceeded:
					state, percent = "done", 100
				case backgroundTaskFailed:
					state = "failed"
				case backgroundTaskCanceled:
					state = "canceled"
				}
			}
			if d.paused && state == "downloading" {
				state = "paused"
			}
			switch state {
			case "downloading", "paused":
				out.Running++
			case "done":
				out.Done++
			case "failed":
				out.Failed++
			}
			t := downloadTaskOut{Name: name, State: state, Status: status, Path: d.path}
			if state == "downloading" {
				t.Percent = &percent
			}
			out.Downloads = append(out.Downloads, t)
		}
		slices.Reverse(out.Downloads)
		out.Downloads = out.Downloads[:min(len(out.Downloads), limit)]
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

// sleepOut says what the sleep timer is doing.
type sleepOut struct {
	Active           bool   `json:"active"`
	Mode             string `json:"mode"`
	WaitingForEnd    bool   `json:"waitingForEnd,omitempty"`
	RemainingSeconds *int   `json:"remainingSeconds,omitempty"`
}

// sleepState is the sleep timer, as agents see it. Main thread.
func sleepState(a *app) sleepOut {
	out := sleepOut{Active: a.sleep.active, Mode: "deadline", WaitingForEnd: a.sleep.waitingForEnd}
	if a.sleep.mode == sleepModeEndOfTrack {
		out.Mode = "end_of_track"
	}
	if rem := a.sleepRemaining(); rem > 0 {
		secs := int(rem / time.Second)
		out.RemainingSeconds = &secs
	}
	return out
}

// sleepTimer stops the music on a timer, as the app's sleep timer does.
func (c *agentCall) sleepTimer(args json.RawMessage) (any, error) {
	var in struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
		Mode    string `json:"mode"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	if in.Action == "" {
		in.Action = "status"
	}
	mode := sleepModeAtDeadline
	switch in.Mode {
	case "", "deadline":
	case "end_of_track":
		mode = sleepModeEndOfTrack
	default:
		return nil, fmt.Errorf("mode is deadline or end_of_track, not %q", in.Mode)
	}
	var out sleepOut
	var err error
	e := c.main(func() {
		switch in.Action {
		case "set":
			if in.Minutes < minSleepMinutes || in.Minutes > maxSleepMinutes {
				err = fmt.Errorf("minutes is from %d to %d", minSleepMinutes, maxSleepMinutes)
				return
			}
			if c.a.pl == nil || c.a.pl.Current() == nil {
				err = errors.New("nothing is playing: start something with play first")
				return
			}
			c.a.startSleepTimer(in.Minutes, mode)
			if mode == sleepModeEndOfTrack {
				c.did(T("Sleep at the end of this track"))
			} else {
				c.did(Tf("Set a sleep timer for %d minutes", in.Minutes))
			}
		case "cancel":
			if c.a.sleep.active {
				c.a.cancelSleepTimer()
				c.did(T("Canceled the sleep timer"))
			}
		case "status":
		default:
			err = fmt.Errorf("action is set, cancel or status, not %q", in.Action)
			return
		}
		out = sleepState(c.a)
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// statsTopOut is one of what the user played most.
type statsTopOut struct {
	Name    string `json:"name"`
	Artist  string `json:"artist,omitempty"`
	Plays   int    `json:"plays"`
	Minutes int    `json:"minutes"`
}

func statsTops(tops []playStatsTop, limit int) []statsTopOut {
	out := make([]statsTopOut, 0, min(len(tops), limit))
	for _, t := range tops[:min(len(tops), limit)] {
		out = append(out, statsTopOut{Name: t.Name, Artist: t.Artist, Plays: t.Plays, Minutes: int(math.Round(float64(t.Ms) / float64(time.Minute)))})
	}
	return out
}

// getStats is how much the user listened on this computer, from the same local
// log as the app's statistics page: nothing leaves the machine.
func (c *agentCall) getStats(args json.RawMessage) (any, error) {
	var in struct {
		Period string `json:"period"`
		Limit  int    `json:"limit"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	period := playStatsMonth
	switch in.Period {
	case "", "month":
	case "today":
		period = playStatsToday
	case "week":
		period = playStatsWeek
	case "year":
		period = playStatsYear
	case "all":
		period = playStatsAll
	default:
		return nil, fmt.Errorf("period is today, week, month, year or all, not %q", in.Period)
	}
	limit := 5
	if in.Limit > 0 {
		limit = min(in.Limit, 50)
	}
	events, err := readPlayStats()
	if err != nil {
		return nil, fmt.Errorf("the play history can't be read: %v", err)
	}
	from, to := playStatsRange(period, time.Now())
	sum := summarizePlayStats(filterPlayStats(events, from, to))
	out := struct {
		Period     string        `json:"period"`
		Minutes    int           `json:"minutes"`
		Plays      int           `json:"plays"`
		Songs      int           `json:"songs"`
		Artists    int           `json:"artists"`
		ActiveDays int           `json:"activeDays"`
		TopSongs   []statsTopOut `json:"topSongs"`
		TopArtists []statsTopOut `json:"topArtists"`
		TopAlbums  []statsTopOut `json:"topAlbums"`
		Sources    []statsTopOut `json:"sources"`
	}{
		Period: statisticsPeriodName(period), Minutes: int(math.Round(float64(sum.TotalMs) / float64(time.Minute))),
		Plays: sum.Plays, Songs: sum.Songs, Artists: sum.Artists, ActiveDays: sum.ActiveDays,
		TopSongs: statsTops(sum.TopSongs, limit), TopArtists: statsTops(sum.TopArtists, limit),
		TopAlbums: statsTops(sum.TopAlbums, limit), Sources: statsTops(sum.Sources, limit),
	}
	return out, nil
}

// homeItemOut is something a Home section offers.
type homeItemOut struct {
	Name string `json:"name"`
	Ref  string `json:"ref,omitempty"`
}

// homeSectionItems lists what a Home section holds, with refs to pass on.
func homeSectionItems(source string, sec music.Section, limit int) []homeItemOut {
	var out []homeItemOut
	take := func(name string, r ref) {
		if name == "" || len(out) >= limit {
			return
		}
		item := homeItemOut{Name: name}
		if r.id != "" {
			item.Ref = r.String()
		}
		out = append(out, item)
	}
	for _, tr := range sec.Tracks {
		src := tr.Source
		if src == "" {
			src = source
		}
		take(tr.Name, ref{"track", src, tr.ID})
	}
	for _, al := range sec.Albums {
		take(al.Name, ref{"album", source, al.ID})
	}
	for _, ar := range sec.Artists {
		take(ar.Name, ref{"artist", source, ar.ID})
	}
	for _, pl := range sec.Playlists {
		take(pl.Name, ref{"playlist", source, pl.ID})
	}
	for _, sh := range sec.Shows {
		take(sh.Name, ref{"show", source, sh.ID})
	}
	for _, st := range sec.Stations {
		take(st.Name, ref{"station", source, st.ID})
	}
	return out
}

// homeSectionOut is a Home section, as agents see it.
type homeSectionOut struct {
	Title string        `json:"title"`
	Items []homeItemOut `json:"items"`
}

// getHome is what the Home page recommends at a source: the daily mixes, and
// what the source makes up itself.
func (c *agentCall) getHome(args json.RawMessage) (any, error) {
	var in struct {
		Source string `json:"source"`
		Limit  int    `json:"limit"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	limit := 20
	if in.Limit > 0 {
		limit = min(in.Limit, 100)
	}
	lib, err := c.lib(in.Source)
	if err != nil {
		return nil, err
	}
	if err := c.able(lib, "home", "recommend anything of its own"); err != nil {
		return nil, err
	}
	browse, err := ask(c, lib, func() (*music.Browse, error) { return answered(lib.src.Home()) })
	if err != nil {
		return nil, err
	}
	out := struct {
		Source   string           `json:"source"`
		Title    string           `json:"title,omitempty"`
		Sections []homeSectionOut `json:"sections"`
	}{Source: lib.id, Title: browse.Title}
	for i, sec := range browse.Sections {
		if i >= 20 {
			break
		}
		items := homeSectionItems(lib.id, sec, limit)
		if len(items) == 0 {
			continue
		}
		out.Sections = append(out.Sections, homeSectionOut{Title: sec.Title, Items: items})
	}
	return out, nil
}

// roamSourceOut is one source of Mixed Radio, as agents see it.
type roamSourceOut struct {
	Source  string `json:"source"`
	Name    string `json:"name"`
	Station string `json:"station,omitempty"`
	Weight  int    `json:"weight"`
	Problem string `json:"problem,omitempty"`
}

// roamOut is Mixed Radio's state, as agents see it.
type roamOut struct {
	Live     bool            `json:"live"`
	Starting bool            `json:"starting"`
	Sources  []roamSourceOut `json:"sources"`
}

// roamState reads Mixed Radio. Main thread.
func (a *app) roamState() roamOut {
	a.ensureRoam()
	out := roamOut{Live: a.roamLive(), Starting: a.roam.starting}
	for _, pick := range a.roamPicks() {
		key := pick.key()
		out.Sources = append(out.Sources, roamSourceOut{
			Source: pick.lib.id, Name: pick.lib.name(), Station: a.roamPickName(pick),
			Weight: max(a.roam.weights[key], 1), Problem: a.roam.errs[key],
		})
	}
	return out
}

// roam drives Mixed Radio: the station that takes songs from several sources
// in turn, as the app's Mixed Radio page does.
func (c *agentCall) roam(args json.RawMessage) (any, error) {
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	if in.Action == "" {
		in.Action = "status"
	}
	var out roamOut
	var err error
	e := c.main(func() {
		a := c.a
		switch in.Action {
		case "start":
			a.ensureRoam()
			if len(a.roamSelected()) == 0 {
				err = errors.New("no source is on for Mixed Radio: the user turns one on in MyGo Music's Mixed Radio page, or plays a station instead")
				return
			}
			a.startRoam()
			c.did(T("Started Mixed Radio"))
		case "refresh":
			if !a.roamLive() {
				err = errors.New("Mixed Radio isn't on: start it to have something to refresh")
				return
			}
			if !a.refreshRoam() {
				err = errors.New("Mixed Radio is already being refreshed, or has nothing to refresh")
				return
			}
			c.did(T("Refreshed Mixed Radio"))
		case "stop":
			a.exitRadio()
			return
		case "status":
		default:
			err = fmt.Errorf("action is status, start, refresh or stop, not %q", in.Action)
			return
		}
		out = a.roamState()
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	if in.Action == "stop" {
		return "Left Mixed Radio; the song playing keeps playing.", nil
	}
	return out, nil
}

// relatedOut is what's like a song, and other versions of it.
type relatedOut struct {
	Similar      []trackOut `json:"similar,omitempty"`
	Alternatives []trackOut `json:"alternatives,omitempty"`
}

// getRelated finds songs like one, and other versions of it at its source.
func (c *agentCall) getRelated(args json.RawMessage) (any, error) {
	var in struct {
		Ref   string `json:"ref"`
		Which string `json:"which"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	switch in.Which {
	case "", "both", "similar", "alternatives":
	default:
		return nil, fmt.Errorf("which is similar, alternatives or both, not %q", in.Which)
	}
	limit := 20
	if in.Limit > 0 {
		limit = min(in.Limit, 100)
	}
	tr, lib, err := c.track(in.Ref)
	if err != nil {
		return nil, err
	}
	var out relatedOut
	if in.Which != "alternatives" {
		if e := c.able(lib, "similar", "find similar songs"); e != nil {
			if in.Which == "similar" {
				return nil, e
			}
		} else {
			tracks, err := ask(c, lib, func() ([]music.Track, error) {
				got, err := lib.src.Similar(tr.ID)
				if got == nil && err == nil {
					err = errNoAnswer
				}
				return got, err
			})
			if err != nil {
				return nil, err
			}
			for i := range tracks {
				if tracks[i].Source == "" {
					tracks[i].Source = lib.id
				}
			}
			out.Similar = trackInfos(playable(tracks), limit)
		}
	}
	if in.Which != "similar" {
		var finder music.AlternativeFinder
		c.main(func() { _, finder = c.a.alternativeSource(&tr) })
		if finder != nil {
			tracks, err := finder.Alternatives(tr.ID)
			if err != nil {
				return nil, sourceError(lib, err)
			}
			kept := make([]music.Track, 0, len(tracks))
			for _, t := range tracks {
				if t.ID == "" || t.Unavailable {
					continue
				}
				if t.Source == "" {
					t.Source = lib.id
				}
				kept = append(kept, t)
			}
			out.Alternatives = trackInfos(kept, limit)
		}
	}
	if len(out.Similar) == 0 && len(out.Alternatives) == 0 {
		return nil, errors.New("nothing like that song is available at its source")
	}
	return out, nil
}

// commentOut is what a listener said of a song.
type commentOut struct {
	Author string `json:"author"`
	Text   string `json:"text"`
	Likes  int    `json:"likes,omitempty"`
	Liked  bool   `json:"liked,omitempty"`
	At     string `json:"at,omitempty"`
}

// getComments reads what listeners said of a song.
func (c *agentCall) getComments(args json.RawMessage) (any, error) {
	var in struct {
		Ref    string `json:"ref"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	limit := 20
	if in.Limit > 0 {
		limit = min(in.Limit, 100)
	}
	tr, lib, err := c.track(in.Ref)
	if err != nil {
		return nil, err
	}
	if err := c.able(lib, "comments", "show comments"); err != nil {
		return nil, err
	}
	page, err := ask(c, lib, func() (*music.CommentPage, error) {
		return answered(lib.src.Comments(tr.ID, max(in.Offset, 0)))
	})
	if err != nil {
		return nil, err
	}
	out := struct {
		Track    trackOut     `json:"track"`
		Total    int          `json:"total,omitempty"`
		More     bool         `json:"more,omitempty"`
		Comments []commentOut `json:"comments"`
	}{Track: trackInfo(tr), Total: page.Total, More: page.More, Comments: []commentOut{}}
	for _, cm := range page.Comments[:min(len(page.Comments), limit)] {
		o := commentOut{Author: cm.Author, Text: cm.Text, Likes: cm.Likes, Liked: cm.Liked}
		if cm.Time > 0 {
			o.At = time.UnixMilli(cm.Time).Format("2006-01-02 15:04")
		}
		out.Comments = append(out.Comments, o)
	}
	return out, nil
}

// pluginSourceOut is a source plugin, as agents see it.
type pluginSourceOut struct {
	Source   string `json:"source"`
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Enabled  bool   `json:"enabled"`
	SignedIn bool   `json:"signedIn,omitempty"`
	BuiltIn  bool   `json:"builtIn,omitempty"`
}

// pluginSources lists every source plugin, on or off. Main thread.
func (a *app) pluginSources() []pluginSourceOut {
	out := make([]pluginSourceOut, 0, len(a.allLibs))
	for _, lib := range a.allLibs {
		info := lib.src.Info()
		out = append(out, pluginSourceOut{
			Source: lib.id, Name: lib.name(), Version: info.Version,
			Enabled: slices.Contains(a.libs, lib), SignedIn: !lib.signedOut(),
			BuiltIn: lib.id == local.ID,
		})
	}
	return out
}

// plugins lists the sources, and turns one on or off as the Plugins page does.
func (c *agentCall) plugins(args json.RawMessage) (any, error) {
	var in struct {
		Action string `json:"action"`
		Source string `json:"source"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	if in.Action == "" {
		in.Action = "list"
	}
	var out struct {
		Sources []pluginSourceOut `json:"sources"`
	}
	var err error
	e := c.main(func() {
		a := c.a
		switch in.Action {
		case "list":
		case "enable", "disable":
			lib, e := a.agentLib(in.Source)
			if e != nil {
				// 停用的来源不在侧栏里，按插件页的视角从全部来源里找。
				for _, l := range a.allLibs {
					if strings.EqualFold(l.id, strings.TrimSpace(in.Source)) || strings.EqualFold(l.name(), strings.TrimSpace(in.Source)) {
						lib, e = l, nil
						break
					}
				}
			}
			if e != nil {
				err = e
				return
			}
			on := in.Action == "enable"
			if slices.Contains(a.libs, lib) != on {
				a.setPluginEnabled(lib, on)
			}
			if !on && slices.Contains(a.libs, lib) {
				err = errors.New("the last source on can't be turned off: turn another on first")
				return
			}
			if on {
				c.did(Tf("Enabled %s", lib.name()))
			} else {
				c.did(Tf("Disabled %s", lib.name()))
			}
		default:
			err = fmt.Errorf("action is list, enable or disable, not %q", in.Action)
			return
		}
		out.Sources = a.pluginSources()
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// settingsOut is what agents see and change of the app's preferences.
type settingsOut struct {
	Quality          string  `json:"quality"`
	DownloadQuality  string  `json:"downloadQuality"`
	Appearance       string  `json:"appearance"`
	Normalize        bool    `json:"normalize"`
	Crossfade        bool    `json:"crossfade"`
	CrossfadeSeconds float64 `json:"crossfadeSeconds"`
	PlaybackFade     bool    `json:"playbackFade"`
}

// settingsState reads the preferences agents may change. Main thread.
func settingsState(a *app) settingsOut {
	s := a.settings
	return settingsOut{
		Quality: s.Quality, DownloadQuality: s.DownloadQuality, Appearance: s.Appearance,
		Normalize: s.Normalize, Crossfade: s.CrossfadeEnabled,
		CrossfadeSeconds: float64(s.CrossfadeDurationMs) / 1000, PlaybackFade: s.PlaybackFadeEnabled,
	}
}

// settings reads the app's sound and look preferences, and changes the ones
// agents may.
func (c *agentCall) settings(args json.RawMessage) (any, error) {
	var in struct {
		Quality          *string  `json:"quality"`
		DownloadQuality  *string  `json:"downloadQuality"`
		Appearance       *string  `json:"appearance"`
		Normalize        *bool    `json:"normalize"`
		Crossfade        *bool    `json:"crossfade"`
		CrossfadeSeconds *float64 `json:"crossfadeSeconds"`
		PlaybackFade     *bool    `json:"playbackFade"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	var out settingsOut
	var err error
	e := c.main(func() {
		a, s := c.a, &c.a.settings
		var did []string
		sound := false
		if in.Quality != nil {
			label, ok := qualityLabel(qualityLevels, *in.Quality)
			if !ok {
				err = fmt.Errorf("quality is standard, high or lossless, not %q", *in.Quality)
				return
			}
			s.Quality = *in.Quality
			did = append(did, Tf("Set the quality to %s", label))
			sound = true
		}
		if in.DownloadQuality != nil {
			label, ok := qualityLabel(downloadQualityLevels, *in.DownloadQuality)
			if !ok {
				err = fmt.Errorf("downloadQuality is follow, standard, high or lossless, not %q", *in.DownloadQuality)
				return
			}
			s.DownloadQuality = *in.DownloadQuality
			did = append(did, Tf("Set the download quality to %s", label))
			sound = true
		}
		if in.Appearance != nil {
			switch *in.Appearance {
			case "system", "light", "dark":
			default:
				err = fmt.Errorf("appearance is system, light or dark, not %q", *in.Appearance)
				return
			}
			s.Appearance = *in.Appearance
			did = append(did, T("Switched the theme"))
			a.changed()
		}
		if in.Normalize != nil && s.Normalize != *in.Normalize {
			s.Normalize = *in.Normalize
			a.setPlayerVolume(a.volume)
			sound = true
		}
		transitions := false
		if in.Crossfade != nil && s.CrossfadeEnabled != *in.Crossfade {
			s.CrossfadeEnabled = *in.Crossfade
			transitions = true
		}
		if in.CrossfadeSeconds != nil {
			seconds := min(max(*in.CrossfadeSeconds, 1), 12)
			ms := int(math.Round(seconds*10)) * 100
			if s.CrossfadeDurationMs != ms {
				s.CrossfadeDurationMs = ms
				transitions = true
			}
		}
		if in.PlaybackFade != nil && s.PlaybackFadeEnabled != *in.PlaybackFade {
			s.PlaybackFadeEnabled = *in.PlaybackFade
			transitions = true
		}
		switch {
		case transitions:
			did = append(did, T("Changed the sound settings"))
			a.savePlaybackTransitions()
		case sound:
			a.changed()
		}
		if len(did) > 0 {
			c.did(strings.Join(did, T(", ")))
		}
		out = settingsState(a)
	})
	if e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// qualityLabel is a level's label in the listener's language.
func qualityLabel(levels []struct{ level, label string }, level string) (string, bool) {
	for _, q := range levels {
		if q.level == level {
			if q.level == "" {
				return T("Follow Playback"), true
			}
			return T(q.label), true
		}
	}
	return "", false
}

// shareOut is a card made for a song.
type shareOut struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// shareCard renders a song's share card as a PNG, as the share sheet does,
// and saves it where images for sharing go, without the sheet's save dialog.
func (c *agentCall) shareCard(args json.RawMessage) (any, error) {
	var in struct {
		Ref string `json:"ref"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	tr, _, err := c.track(in.Ref)
	if err != nil {
		return nil, err
	}
	var draft *shareDraft
	var dir string
	e := c.main(func() {
		a := c.a
		a.openShare(tr)
		draft = a.sharing
		dir = strings.TrimSpace(a.settings.CardDirectory)
		if dir == "" {
			dir, _ = mygo.App.Path(mygo.PathDownloads)
		}
	})
	if e != nil {
		return nil, e
	}
	if draft == nil {
		return nil, errors.New("the share sheet didn't open")
	}
	// 渲染在后台完成，等到图片或错误落地再取；分享页本身不受影响。
	deadline := time.Now().Add(30 * time.Second)
	var png []byte
	for {
		var renderErr error
		var rendering bool
		if e := c.main(func() {
			png, renderErr, rendering = draft.png, draft.renderError, draft.rendering
		}); e != nil {
			return nil, e
		}
		if renderErr != nil {
			c.main(draft.closeSheet)
			return nil, fmt.Errorf("the card can't be made: %v", renderErr)
		}
		if len(png) > 0 && !rendering {
			break
		}
		if time.Now().After(deadline) {
			c.main(draft.closeSheet)
			return nil, errors.New("the card took too long to make")
		}
		select {
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	path := filepath.Join(dir, songFileName(&tr, "png"))
	for n := 2; ; n++ {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, strings.TrimSuffix(songFileName(&tr, "png"), ".png")+fmt.Sprintf(" (%d).png", n))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("the folder for cards can't be made: %v", err)
	}
	if err := writeCardPNG(path, png); err != nil {
		return nil, fmt.Errorf("the card can't be saved: %v", err)
	}
	c.main(func() {
		c.did(T("Saved a share card"))
		// 代理用完即收，不留一扇挡在窗口前的面板。
		draft.closeSheet()
	})
	return shareOut{Path: path, Title: tr.Name}, nil
}

// stageVideoOut is an export an agent started.
type stageVideoOut struct {
	Path           string `json:"path"`
	Portrait       bool   `json:"portrait"`
	EncoderPending bool   `json:"encoderPending,omitempty"`
}

// stageVideo exports the stage video of a song, as "Export Now" does, into the
// folder for stage videos rather than a save dialog, and answers the path while
// it renders in the background.
func (c *agentCall) stageVideo(args json.RawMessage) (any, error) {
	var in struct {
		Ref      string `json:"ref"`
		Path     string `json:"path"`
		Portrait bool   `json:"portrait"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	tr, _, err := c.track(in.Ref)
	if err != nil {
		return nil, err
	}
	var out stageVideoOut
	var bad error
	c.main(func() {
		a := c.a
		dir := strings.TrimSpace(a.settings.StageVideoDirectory)
		if dir == "" {
			dir, _ = mygo.App.Path(mygo.PathDownloads)
		}
		path := strings.TrimSpace(in.Path)
		if path == "" {
			path = filepath.Join(dir, songFileName(&tr, "mp4"))
			for n := 2; ; n++ {
				if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
					break
				}
				path = filepath.Join(dir, strings.TrimSuffix(songFileName(&tr, "mp4"), ".mp4")+fmt.Sprintf(" (%d).mp4", n))
			}
		} else if filepath.Ext(path) == "" {
			path += ".mp4"
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			bad = fmt.Errorf("the folder for the video can't be made: %v", err)
			return
		}
		if a.videoPathBusy(path) {
			bad = fmt.Errorf("%s is being made already; give another path", path)
			return
		}
		d := a.stageVideoDraftFor(tr, true)
		d.portrait = in.Portrait
		a.startStageVideoTask(d, path)
		out = stageVideoOut{Path: path, Portrait: in.Portrait, EncoderPending: !a.stageVideoFFmpegReady()}
	})
	if err != nil {
		return nil, err
	}
	if bad != nil {
		return nil, bad
	}
	if out.Path == "" {
		return nil, errors.New("the export didn't start; a stage video may be exporting already")
	}
	c.main(func() { c.did(T("Started a stage video export")) })
	return out, nil
}

// uploadOut is an upload put in front of the user.
type uploadOut struct {
	Platform string `json:"platform"`
	Title    string `json:"title"`
	File     string `json:"file"`
	Portrait bool   `json:"portrait"`
	Note     string `json:"note"`
}

// upload stages a video work's upload on a platform: the window's confirmation
// dialog opens with the post filled in, and the user publishes it, never an
// agent, because that puts the song in front of everyone.
func (c *agentCall) upload(args json.RawMessage) (any, error) {
	var in struct {
		Ref      string `json:"ref"`
		Platform string `json:"platform"`
		Path     string `json:"path"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	var p uploadPlatform
	found := false
	for _, q := range uploadPlatforms {
		if q.id == strings.TrimSpace(in.Platform) {
			p, found = q, true
		}
	}
	if !found {
		return nil, fmt.Errorf("platform is bilibili or douyin, not %q", in.Platform)
	}
	var out uploadOut
	var bad error
	e := c.main(func() {
		a := c.a
		refArg, path := strings.TrimSpace(in.Ref), strings.TrimSpace(in.Path)
		var r ref
		var refErr error
		if refArg != "" {
			r, _, refErr = a.parseRef(refArg)
		}
		var w *videoWork
		for _, cand := range a.videoWorks {
			if path != "" {
				if cand.Versions[0].Output == path || cand.Versions[1].Output == path {
					w = cand
					break
				}
				continue
			}
			if refArg == "" || refErr == nil && r.kind == "track" && r.source == cand.Track.Source && r.id == cand.Track.ID {
				w = cand
				break
			}
		}
		if w == nil {
			bad = errors.New("no video work matches: give the song's ref or the exported file's path, or export the video in Video Works first")
			return
		}
		post := *w.Posts[p.id]
		v := w.Versions[videoVersionIndex(post.Portrait)]
		result := w.Results[p.id]
		acc := a.uploadAccount(p.id)
		switch {
		case a.quitting || w.busy():
			bad = errors.New("a video of this song is exporting or uploading right now")
			return
		case result != nil && !result.retryable():
			bad = errors.New("this work's last upload to the platform hasn't finished or failed, so it can't be sent again yet")
			return
		case acc.checking:
			bad = errors.New("the platform's sign-in is still being checked")
			return
		case acc.message != "":
			bad = errors.New(acc.message)
			return
		case !a.settings.UploadSignedIn[p.id]:
			bad = fmt.Errorf("nobody's signed in to %s: sign in on the Upload page first", p.name)
			return
		case !v.fileReady():
			bad = errors.New("the video file isn't there: export it again in Video Works")
			return
		case post.fields().title == "":
			bad = errors.New("the post has no title yet: fill it in on the Video Works page")
			return
		}
		a.confirmVideoWorkUpload(w, p)
		if a.uploadAsk == nil {
			bad = errors.New("the publish dialog didn't open")
			return
		}
		out = uploadOut{Platform: p.id, Title: post.fields().title, File: v.Output, Portrait: post.Portrait,
			Note: T("The publish dialog is open: the user confirms it")}
	})
	if e != nil {
		return nil, e
	}
	if bad != nil {
		return nil, bad
	}
	c.main(func() { c.did(T("Filled in the publish dialog")) })
	return out, nil
}

// suggestionOut is an AI playlist suggestion, for the user to act on.
type suggestionOut struct {
	Song       string  `json:"song"`
	Playlist   string  `json:"playlist,omitempty"`
	PlaylistID string  `json:"playlistId,omitempty"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason,omitempty"`
	Note       string  `json:"note,omitempty"`
}

// suggestPlaylist asks the listener's own model which of their playlists fits
// a song. It only answers the suggestion: adding is the user's click, on the
// bar that shows it, even when auto-add is on in settings.
func (c *agentCall) suggestPlaylist(args json.RawMessage) (any, error) {
	var in struct {
		Ref string `json:"ref"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	tr, lib, err := c.track(in.Ref)
	if err != nil {
		return nil, err
	}
	var out suggestionOut
	var bad error
	var task *backgroundTask
	var savedAutoAdd bool
	var touchedAutoAdd bool
	e := c.main(func() {
		a := c.a
		if !a.settings.AIEnabled || a.settings.AIBaseURL == "" || a.settings.AIModel == "" {
			bad = errors.New("AI suggestions are off or not set up: the user turns them on in Settings, with their own model")
			return
		}
		if a.aiBar.track.ID == tr.ID && a.aiBar.stage == aiBarDone {
			out = suggestionOf(a, &tr)
			return
		}
		before := a.nextBackgroundTask
		// 关闭自动写入，等这次结果落地再恢复；只写内存，不落盘。
		savedAutoAdd, touchedAutoAdd = a.settings.AIAutoAdd, true
		a.settings.AIAutoAdd = false
		a.autoSuggestPlaylist(lib, tr)
		for _, t := range a.backgroundTasks {
			if t.kind == backgroundTaskAI && t.title == tr.Name && t.id > before {
				task = t
			}
		}
	})
	if e != nil {
		return nil, e
	}
	defer func() {
		if touchedAutoAdd {
			c.main(func() { c.a.settings.AIAutoAdd = savedAutoAdd })
		}
	}()
	if bad != nil {
		return nil, bad
	}
	if out.Playlist != "" || out.Reason != "" {
		return out, nil
	}
	if task == nil {
		return nil, errors.New("this song was asked about already: the suggestion on screen can be used, or another song asked about")
	}
	// 请求在后台跑，模型慢时要等；用户的会话可随时结束。
	deadline := time.Now().Add(60 * time.Second)
	for {
		var done, failed bool
		var toast string
		if e := c.main(func() {
			a := c.a
			done = task.removed || a.aiBar.track.ID == tr.ID && a.aiBar.stage == aiBarDone
			if a.aiToast != nil && strings.HasPrefix(a.aiToast.ID, "ai-suggest-failed-") {
				failed, toast = true, a.aiToast.Title
			}
		}); e != nil {
			return nil, e
		}
		if done || failed {
			var suggested bool
			c.main(func() {
				if a := c.a; a.aiBar.track.ID == tr.ID && a.aiBar.stage == aiBarDone {
					out = suggestionOf(a, &tr)
					suggested = true
				}
			})
			if suggested {
				return out, nil
			}
			if failed {
				return nil, fmt.Errorf("asking the model failed: %s", toast)
			}
			return nil, errors.New("no playlist fits well enough to suggest this song")
		}
		if time.Now().After(deadline) {
			c.main(func() {
				if task.removed {
					return
				}
				if task.cancel != nil {
					task.cancel()
				}
			})
			return nil, errors.New("the model took too long to answer")
		}
		select {
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// suggestionOf reads the bar's suggestion for a song. Main thread.
func suggestionOf(a *app, tr *music.Track) suggestionOut {
	pick := a.aiBar.pick
	return suggestionOut{Song: tr.Name, Playlist: a.aiBar.name, PlaylistID: pick.PlaylistID,
		Confidence: pick.Confidence, Reason: pick.Reason, Note: T("The suggestion is on screen: adding it is the user's click")}
}

// captionsOut is how captions stand, with what was said lately.
type captionsOut struct {
	Supported      bool     `json:"supported"`
	ModelInstalled bool     `json:"modelInstalled"`
	Downloading    bool     `json:"downloading,omitempty"`
	Downloaded     int64    `json:"downloaded,omitempty"`
	Total          int64    `json:"total,omitempty"`
	Enabled        bool     `json:"enabled"`
	Recognizing    bool     `json:"recognizing"`
	Episode        string   `json:"episode,omitempty"`
	Lines          []string `json:"lines,omitempty"`
	Note           string   `json:"note,omitempty"`
}

// captions reads how an episode's captions stand, and turns them on or off,
// and downloads the model that writes them down when asked to.
func (c *agentCall) captions(args json.RawMessage) (any, error) {
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	action := strings.TrimSpace(in.Action)
	if action == "" {
		action = "status"
	}
	var out captionsOut
	var bad error
	var did string
	e := c.main(func() {
		a := c.a
		model := &a.captions.model
		switch action {
		case "status":
		case "download":
			if !a.captionsShown() {
				bad = errors.New("captions aren't supported on this system")
				return
			}
			if a.modelReady() {
				did = T("The caption model is already there")
				break
			}
			if !model.downloading {
				a.startModelDownload()
			}
			did = T("Started the caption model download")
		case "on":
			if !a.captionsShown() {
				bad = errors.New("captions aren't supported on this system")
				return
			}
			if !a.modelReady() {
				bad = errors.New("captions need the model first: ask to download it, then turn them on")
				return
			}
			a.settings.Captions = true
			if err := a.settings.save(); err != nil {
				bad = errors.New("couldn't keep the captions setting")
				return
			}
			bump(a.settingsRev)
			a.syncCaptions()
			did = T("Turned captions on")
		case "off":
			a.settings.Captions = false
			if err := a.settings.save(); err != nil {
				bad = errors.New("couldn't keep the captions setting")
				return
			}
			a.stopCaptions()
			bump(a.settingsRev)
			did = T("Turned captions off")
		default:
			bad = fmt.Errorf("action is status, download, on or off, not %q", in.Action)
			return
		}
		out = captionsOf(a)
	})
	if e != nil {
		return nil, e
	}
	if bad != nil {
		return nil, bad
	}
	if did != "" {
		c.main(func() { c.did(did) })
	}
	return out, nil
}

// captionsOf reads the captions' state, with what the episode said lately.
// Main thread.
func captionsOf(a *app) captionsOut {
	model := &a.captions.model
	out := captionsOut{Supported: a.captionsShown(), ModelInstalled: a.modelReady(),
		Downloading: model.downloading, Downloaded: model.done, Total: model.total,
		Enabled: a.settings.Captions, Recognizing: a.captions.work != nil}
	cur := a.pl.Current()
	program := captionKey(cur)
	if cur != nil && program != "" && a.captions.program == program && len(a.captions.lines) > 0 {
		out.Episode = cur.Name
		at := a.lyricPosition()
		last := 0
		for i, line := range a.captions.lines {
			if line.At <= at {
				last = i
			}
		}
		for _, line := range a.captions.lines[max(0, last-7) : last+1] {
			if text := strings.TrimSpace(line.Text); text != "" {
				out.Lines = append(out.Lines, text)
			}
		}
	}
	if !out.ModelInstalled {
		out.Note = T("The model writes episodes down on this device; nothing is sent anywhere")
	}
	return out
}

// mvCandidateOut is one music video a search found.
type mvCandidateOut struct {
	Source   string `json:"source"`
	VideoID  string `json:"videoId"`
	Title    string `json:"title"`
	Uploader string `json:"uploader,omitempty"`
	Seconds  int    `json:"seconds,omitempty"`
}

// mvOut is how music videos stand for a song.
type mvOut struct {
	Pane       bool             `json:"pane"`
	AutoMatch  bool             `json:"autoMatch"`
	Bound      *mvCandidateOut  `json:"bound,omitempty"`
	Candidates []mvCandidateOut `json:"candidates,omitempty"`
	Note       string           `json:"note,omitempty"`
}

// mv finds the music videos of a song, shows them in Now Playing, or reports
// what's bound. Watching is still the listener's: the video needs a window.
func (c *agentCall) mv(args json.RawMessage) (any, error) {
	var in struct {
		Action string `json:"action"`
		Ref    string `json:"ref"`
		Query  string `json:"query"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	action := strings.TrimSpace(in.Action)
	if action == "" {
		action = "status"
	}
	var out mvOut
	var bad error
	var tr music.Track
	var cookie string
	var ranked []mv.Candidate
	query := strings.TrimSpace(in.Query)
	if action == "search" && query != "" {
		// 自由搜索不挂歌，按源原样列出。
	} else if action != "status" || strings.TrimSpace(in.Ref) != "" {
		var err error
		if tr, _, err = c.track(in.Ref); err != nil {
			return nil, err
		}
		if query == "" {
			query = strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
		}
	}
	var sources []mv.SourceID
	e := c.main(func() {
		a := c.a
		a.ensureMVStore()
		sources, cookie = a.mvSourceOrder(), a.mvCookie()
		switch action {
		case "status":
		case "open":
			if a.pl.Current() == nil {
				bad = errors.New("nothing is playing: give a song's ref")
				return
			}
			a.nowPlaying.Set(true)
			a.npPane.Set(paneMV)
		case "close":
			if a.npPane.Peek() == paneMV {
				a.npPane.Set(paneLyrics)
			}
		case "search":
		default:
			bad = fmt.Errorf("action is status, search, open or close, not %q", in.Action)
			return
		}
		out = mvStateOf(a, &tr)
	})
	if e != nil {
		return nil, e
	}
	if bad != nil {
		return nil, bad
	}
	if action != "search" {
		return out, nil
	}
	if query == "" {
		return nil, errors.New("nothing to search for: give a song's ref or a query")
	}
	// 两个源一起找，最坏 20 秒，用户的会话可随时结束。
	type found struct{ candidates []mv.Candidate }
	ch := make(chan found, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var all []mv.Candidate
		for _, source := range sources {
			if list, err := mvSearchSource(ctx, source, query, cookie); err == nil {
				for _, candidate := range list {
					candidate.Source = source
					all = append(all, candidate)
				}
			}
			if ctx.Err() != nil {
				break
			}
		}
		ch <- found{all}
	}()
	select {
	case got := <-ch:
		ranked = got.candidates
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	case <-time.After(25 * time.Second):
		return nil, errors.New("searching music videos took too long")
	}
	if tr.ID != "" && tr.Name != "" {
		ranked = mv.Rank(ranked, tr.Name, tr.ArtistNames(), time.Duration(tr.Duration)*time.Millisecond, 8)
	} else if len(ranked) > 8 {
		ranked = ranked[:8]
	}
	out.Candidates = mvCandidatesOf(ranked)
	return out, nil
}

// mvStateOf reads the pane, whether videos are matched by themselves, and
// what's bound to the song. Main thread.
func mvStateOf(a *app, tr *music.Track) mvOut {
	out := mvOut{Pane: a.npPane.Peek() == paneMV, AutoMatch: a.settings.MVAutoMatch,
		Note: T("One MV source needs the user signed in on the MV page for its streams")}
	if tr == nil || tr.ID == "" || a.mvStore == nil {
		return out
	}
	if b, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID); ok {
		out.Bound = &mvCandidateOut{Source: string(b.MVSource), VideoID: b.VideoID, Title: b.Title, Uploader: b.Uploader}
	}
	return out
}

// mvCandidatesOf lists the videos a search kept.
func mvCandidatesOf(list []mv.Candidate) []mvCandidateOut {
	out := make([]mvCandidateOut, 0, len(list))
	for _, candidate := range list {
		out = append(out, mvCandidateOut{Source: string(candidate.Source), VideoID: candidate.VideoID,
			Title: candidate.Title, Uploader: candidate.Uploader, Seconds: int(candidate.Duration / time.Second)})
	}
	return out
}
