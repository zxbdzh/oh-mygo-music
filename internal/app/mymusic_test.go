package app

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

const mmTime = "2026-12-30T10:00:00Z"
const mmLater = "2026-12-31T10:00:00Z"
const mmAndroidFile = `{"type":"mymusic.playlists","version":1,"exportedAt":"2026-12-30T10:00:00Z","app":"myMusic 1.0","playlists":[
{"name":"夜行列车","kind":"playlist","createdAt":"2026-12-30T10:00:00Z","source":{"provider":"netease","id":"9"},"tracks":[
{"provider":"fake","id":"42","title":"沿途","artist":"北岸","album":"小城","durationSec":185,"link":"https://music.example/song/42","albumId":"A","extra":{"audio_id":"81","token":"PRIVATE","path":"file:///secret"}},
{"provider":"missing","id":"42","title":"海边","artist":"晚风","cover":"https://img.example/42?token=PRIVATE"},
{"provider":"fake","id":"42"},{"provider":"local","id":"sha256:45","local":{"device":"PRIVATE"}},{"provider":"fake"},false]},
{"name":"我的收藏","kind":"favorites","tracks":[{"provider":"fake","id":"55","title":"晴天"}]}]}`
const mmAndroidCloud = `{"schema":"mymusic.library","version":3,"deviceId":"","updatedAt":"2026-12-30T10:00:00Z","playlists":[{"id":"p","name":"夜行列车","createdAt":"2026-12-30T10:00:00Z","updatedAt":"2026-12-30T10:00:00Z","deletedAt":null,"link":null,"tracks":[{"key":"fake:42","provider":"fake","id":"42","title":"沿途","artist":"北岸","album":"小城","durationSec":185,"cover":""}]}],"favorites":[{"key":"fake:55","addedAt":"2026-12-30T10:00:00Z","deletedAt":null,"track":{"key":"fake:55","provider":"fake","id":"55","title":"晴天"}}],"cookies":[],"lxSources":[],"sodaIdentity":null,"neteaseIdentity":null}`

// 模拟 Android 文件在两台电脑间往返，按来源去重，保留曲序、未知平台和有效附加 ID。
func TestMyMusicFile(t *testing.T) {
	lists, n, err := mmDecode([]byte(mmAndroidFile))
	if err != nil || n != 4 || len(lists) != 2 || len(lists[0].Tracks) != 2 {
		t.Fatal(n, err, lists)
	}
	var m mmLibrary
	for _, l := range lists {
		m.add(l, false, mmTime)
	}
	if !newTestApp().mmPlayable(lists[0].Tracks[1]).Unavailable {
		t.Fatal("unknown source used current plugin")
	}
	out, err := mmEncode(m.visible())
	if err != nil || bytes.Contains(out, []byte("PRIVATE")) || bytes.Contains(out, []byte("secret")) {
		t.Fatal(err, string(out))
	}
	// 按 Kotlin 字段的精确拼写读取，避免 Go 编解码同时改错标签仍能往返。
	var android map[string]any
	if err := json.Unmarshal(out, &android); err != nil || android["type"] != "mymusic.playlists" || android["version"] != float64(1) {
		t.Fatal(err, string(out))
	}
	rows := android["playlists"].([]any)
	pl := rows[1].(map[string]any)
	track := pl["tracks"].([]any)[0].(map[string]any)
	if rows[0].(map[string]any)["kind"] != "favorites" || pl["kind"] != "playlist" || pl["createdAt"] != mmTime || track["provider"] != "fake" || track["id"] != "42" || track["durationSec"] != float64(185) || track["albumId"] != "A" {
		t.Fatal(string(out))
	}
	got, n, err := mmDecode(out)
	if err != nil || n != 0 || got[0].Kind != mmFavorites || got[1].Source.ID != "9" || got[1].Tracks[0].Extra["audio_id"] != "81" || !reflect.DeepEqual(got[1].Tracks, lists[0].Tracks) {
		t.Fatal(err, string(out))
	}
	l := lists[0]
	l.Tracks = append(l.Tracks, mmTrack{Provider: "fake", ID: "7"})
	m.add(l, false, mmLater)
	m.add(l, true, mmLater)
	if len(m.Lists) != 2 || m.Lists[0].Name == m.Lists[1].Name || len(m.Lists[0].Tracks) != 3 || m.Lists[0].Tracks[2].ID != "7" {
		t.Fatal(m)
	}
	for _, bad := range []string{mmAndroidCloud, mmAndroidFile + "{}", strings.Replace(mmAndroidFile, `"version":1`, `"version":2`, 1)} {
		if _, _, err := mmDecode([]byte(bad)); err == nil {
			t.Fatal("accepted bad file")
		}
	}
}

// 导入按 Android 规则忽略歌单名和酷狗 hash 的大小写，原始同步键仍可用于取消及恢复收藏。
func TestMyMusicImportKeys(t *testing.T) {
	lists, skipped, err := mmDecode([]byte(`{"type":"mymusic.playlists","version":1,"playlists":[{"name":" Mix ","tracks":[{"provider":"kugou","id":"AbC"},{"provider":"kugou","id":"abc"},{"provider":"qq","id":"abc"}]}]}`))
	if err != nil || skipped != 1 || len(lists) != 1 || len(lists[0].Tracks) != 2 {
		t.Fatal(err, skipped, lists)
	}
	var m mmLibrary
	l := lists[0]
	m.add(l, false, mmTime)
	l.Name = " MIX "
	l.Tracks[0].ID = "abc"
	m.add(l, false, mmLater)
	m.add(l, true, mmLater)
	m.add(l, true, mmLater)
	if len(m.Lists) != 3 || m.Lists[2].Name != "MIX（3）" || len(m.Lists[0].Tracks) != 2 || m.Lists[0].Tracks[0].ID != "AbC" {
		t.Fatal(m)
	}
	l.Kind = mmFavorites
	m.add(l, false, mmTime)
	m.remove(l, 0, mmTime)
	l.Tracks[0].ID = "ABC"
	m.add(l, false, mmLater)
	if len(m.Favorites) != 2 || m.Favorites[0].Key != "kugou:abc" || m.Favorites[0].Deleted != "" || !m.wire().valid() {
		t.Fatal(m.Favorites)
	}
}

// 仅完整且来源可确认的在线歌单和喜欢列表可被复制，不夹带文件与部分分页结果。
func TestMyMusicPlatform(t *testing.T) {
	a := newTestApp()
	lib := a.library
	delete(lib.caps, "account")
	delete(lib.caps, "signIn")
	lib.mine = []music.Playlist{{ID: "mine", Mine: true, Name: "自建", TrackCount: 2}, {ID: "partial", Mine: true, TrackCount: 9}}
	lib.playlists = map[string]*music.Playlist{"mine": {Tracks: []music.Track{song("1", "one"), {ID: "2", Name: "two", Unavailable: true}}}, "partial": {Tracks: []music.Track{song("3", "three")}}}
	lib.likedCache.ready = true
	lib.likedPaged.loaded = true
	lib.likedList = []music.Track{song("4", "four")}
	lists, n := a.mmPlatform()
	if n != 1 || len(lists) != 2 || lists[0].Kind != mmFavorites || !lists[1].Tracks[1].Unavailable || lists[1].Source.Provider != "fake" {
		t.Fatal(n, lists)
	}
	// 刷新尚未完成时，数量吻合的旧详情也不能作为完整歌单导出。
	lib.locations = &playlistIndex{listener: lib.listener(), rows: map[string]*playlistMembership{
		"mine": {Tracks: lib.playlists["mine"].Tracks, Offset: 2, Total: 2, Pending: &playlistMembership{Offset: 1, Total: 2}},
	}}
	lists, n = a.mmPlatform()
	if n != 2 || len(lists) != 1 || lists[0].Kind != mmFavorites {
		t.Fatal("exported stale playlist", n, lists)
	}
	lib.locations = nil
	lib.playlists["mine"].Tracks[1].Source = "local"
	lists, n = a.mmPlatform()
	if n != 2 || len(lists) != 1 {
		t.Fatal(n, lists)
	}
}

// 双端改名、曲序冲突和编辑与删除竞争都要等待选择，收藏采用较新的删除记录。
func TestMyMusicConflict(t *testing.T) {
	base, err := mmSnapshotRead([]byte(mmAndroidCloud))
	if err != nil {
		t.Fatal(err)
	}
	l, r := base.copy(), base.copy()
	l.Lists[0].Name = "本机"
	r.Lists[0].Name = "网盘"
	r.Lists[0].Tracks = append(r.Lists[0].Tracks, mmTrack{Provider: "other", ID: "42", Key: "other:42"})
	l.Favorites[0].Added = "2026-12-30T11:00:00Z"
	r.Favorites[0].Track = nil
	r.Favorites[0].Deleted = mmLater
	p, err := mmMerge(base, l, r, nil, mmLater)
	if err != nil || len(p.Conflicts) != 1 || p.Result.Favorites[0].Deleted != mmLater {
		t.Fatal(err, p)
	}
	for _, choice := range []string{"merge", "local", "remote"} {
		p, err = mmMerge(base, l, r, map[string]string{"p": choice}, mmLater)
		if err != nil {
			t.Fatal(err)
		}
		got := p.Result.Lists[0]
		if (got.Name == "网盘") != (choice == "remote") || (len(got.Tracks) == 1) != (choice == "local") {
			t.Fatal(choice, got)
		}
	}
	r.remove(r.Lists[0], -1, mmLater)
	p, err = mmMerge(base, l, r, map[string]string{"p": "remote"}, mmLater)
	if err != nil || len(p.Deletes) != 2 || len(p.Result.Lists[0].Tracks) != 0 {
		t.Fatal(err, p)
	}
	if _, err = mmMerge(base, l, mmLibrary{}, nil, mmLater); err == nil {
		t.Fatal("silently deleted missing records")
	}
	r = base.copy()
	r.Lists[0].Tracks = []mmTrack{{Provider: "fake", ID: "99", Key: "fake:99"}}
	p, err = mmMerge(base, base, r, nil, mmLater)
	if err != nil || len(p.Deletes) != 1 || p.needsWrite() {
		t.Fatal("track replacement not previewed", err, p)
	}
	r = base.copy()
	r.Lists[0].Tracks = append([]mmTrack(nil), base.Lists[0].Tracks...)
	r.Lists[0].Tracks[0].Extra = map[string]string{"isrc": "SAMPLE"}
	p, err = mmMerge(base, l, r, nil, mmLater)
	if err != nil || !p.needsWrite() || p.Result.Lists[0].Tracks[0].Extra["isrc"] != "SAMPLE" || l.Lists[0].Tracks[0].Extra != nil {
		t.Fatal("local edit lost remote metadata or mutated the preview", err, p)
	}
}

// Android gzip 头可以往返，混入身份、未知字段、绑定、本地引用、旧版本或坏包时不准回写。
func TestMyMusicSafety(t *testing.T) {
	m, err := mmSnapshotRead([]byte(mmAndroidCloud))
	if err != nil {
		t.Fatal(err)
	}
	m.Lists[0].Tracks[0].Title = strings.Repeat("a", 1<<20)
	b, err := mmPack(m)
	if err != nil || !bytes.HasPrefix(b, []byte{31, 139}) {
		t.Fatal(err)
	}
	plain, err := mmUnpack(b)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := mmSnapshotRead(plain); err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal(err)
	}
	if _, err := mmUnpack(b[:len(b)-3]); err == nil {
		t.Fatal("truncated gzip")
	}
	for _, bad := range []string{
		strings.Replace(mmAndroidCloud, `"deletedAt":null`, `"deletedAt":""`, 1),
		strings.Replace(mmAndroidCloud, `"durationSec":185`, `"durationSec":null`, 1),
		strings.Replace(mmAndroidCloud, `"deviceId":""`, `"DeviceId":""`, 1),
	} {
		if _, err := mmSnapshotRead([]byte(bad)); err == nil {
			t.Fatal("ambiguous Android field allowed")
		}
	}
	for _, pair := range [][2]string{{`"version":3`, `"version":2`}, {`"version":3`, `"version":4`}, {`"deviceId":""`, `"deviceId":"x"`}, {`"cookies":[]`, `"cookies":[{"value":"PRIVATE"}]`}, {`"lxSources":[]`, `"lxSources":[{}]`}, {`"sodaIdentity":null`, `"sodaIdentity":{}`}, {`"neteaseIdentity":null`, `"neteaseIdentity":{}`}, {`"link":null`, `"link":{"provider":"qq","id":"123"}`}, {`"album":"小城"`, `"local":{}`}, {`"album":"小城"`, `"future":true`}, {`"album":"小城"`, `"id":"42"`}, {`"fake:42"`, `"local:42"`}} {
		if _, err := mmSnapshotRead([]byte(strings.Replace(mmAndroidCloud, pair[0], pair[1], 1))); err == nil {
			t.Fatal("unsafe", pair)
		}
	}
}

// 本机 TLS 替身验证 GET、条件创建、双向同步、并发拒写、读回失败、回滚和凭据隔离。
func TestMyMusicDAV(t *testing.T) {
	var mu sync.Mutex
	var data []byte
	tag := `"v1"`
	puts := 0
	corrupt := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		user, pass, ok := r.BasicAuth()
		if !ok || user != "sample" || pass != "PRIVATE" || r.URL.Path != "/myMusic/mymusic-library.json" {
			t.Error("wrong endpoint")
			w.WriteHeader(400)
			return
		}
		if r.Method == "GET" {
			if data == nil {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("ETag", tag)
			w.Write(data)
			return
		}
		if r.Method != "PUT" {
			t.Error(r.Method)
			w.WriteHeader(405)
			return
		}
		puts++
		if data == nil && r.Header.Get("If-None-Match") != "*" || data != nil && r.Header.Get("If-Match") != tag {
			w.WriteHeader(412)
			return
		}
		data, _ = io.ReadAll(r.Body)
		if corrupt {
			data = []byte("bad")
		}
		tag = fmt.Sprintf(`"r%d"`, puts)
		w.WriteHeader(201)
	}))
	defer server.Close()
	cfg, err := (listening.Config{Server: server.URL, Username: "sample"}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	c := mmDAV{cfg, "PRIVATE", server.Client().Transport}
	path := filepath.Join(t.TempDir(), "online.json")
	var s mmStore
	lists, _, _ := mmDecode([]byte(mmAndroidFile))
	for _, l := range lists {
		s.Current.add(l, false, mmTime)
	}
	preview := func() mmPlan {
		t.Helper()
		p, err := c.preview(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	apply := func(p mmPlan) {
		t.Helper()
		v, err := c.apply(t.Context(), s, p, nil, path)
		if err != nil {
			t.Fatal(err)
		}
		s = v
	}
	p := preview()
	if !p.Create {
		t.Fatal("missing creation preview")
	}
	apply(p)
	if puts != 1 || s.Current.Lists[0].Source.ID != "9" {
		t.Fatal("initial upload")
	}
	for _, b := range [][]byte{data, func() []byte { b, _ := os.ReadFile(path); return b }()} {
		if bytes.Contains(b, []byte("PRIVATE")) || bytes.Contains(b, []byte(server.URL)) {
			t.Fatal("credentials escaped")
		}
	}
	// 手机首次加入已有目录，用合成的 Android 快照触发下载。
	s = mmStore{}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write([]byte(strings.ReplaceAll(mmAndroidCloud, `"provider":`, `"extra":{},"provider":`)))
	z.Close()
	mu.Lock()
	data = buf.Bytes()
	tag = `""`
	mu.Unlock()
	apply(preview())
	if puts != 1 || len(s.Current.Lists) != 1 || len(s.Current.Favorites) != 1 {
		t.Fatal("download")
	}
	// 空引号是强 ETag。改名上传时，空 extra 被省略曾导致读回校验失败。
	s.Current.Lists[0].Name = "renamed"
	s.Current.Lists[0].Updated = mmLater
	p = preview()
	if p.Revision != `""` || mmStrong("") || mmStrong(`W/""`) {
		t.Fatal("invalid ETag handling", p.Revision)
	}
	apply(p)
	reloaded := newTestApp()
	reloaded.loadMobileLists(path)
	store := reloaded.mobileLists.store
	if puts != 2 || reloaded.mobileLists.broken || store.Base == nil || store.Base.Lists[0].Name != "renamed" || store.Current.Lists[0].Name != "renamed" {
		t.Fatal("rename did not survive sync and restart")
	}
	old, _ := os.ReadFile(path)
	s.Current.remove(s.Current.Lists[0], -1, mmLater)
	p = preview()
	mu.Lock()
	tag = `"changed"`
	mu.Unlock()
	if _, err = c.apply(t.Context(), s, p, nil, path); err != errMMChanged {
		t.Fatal(err)
	}
	mu.Lock()
	tag = `W/"weak"`
	mu.Unlock()
	if _, err = c.apply(t.Context(), s, preview(), nil, path); err == nil || puts != 3 {
		t.Fatal("weak tag allowed")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(old, after) {
		t.Fatal("failed writes changed baseline")
	}
	mu.Lock()
	tag = `"strong"`
	mu.Unlock()
	apply(preview())
	if puts != 4 || s.Base.Lists[0].Deleted == "" {
		t.Fatal("tombstone missing")
	}
	a := newTestApp()
	a.loadMobileLists(path)
	if a.mobileLists.broken || a.mobileLists.store.Base == nil || a.mobileLists.store.Base.Lists[0].Deleted == "" || len(a.mobileLists.store.Current.visible()) != 1 {
		t.Fatal("reload")
	}
	s.Current.add(lists[0], false, mmLater)
	mu.Lock()
	corrupt = true
	mu.Unlock()
	before, _ := os.ReadFile(path)
	if _, err := c.apply(t.Context(), s, preview(), nil, path); err == nil {
		t.Fatal("ignored readback failure")
	}
	after, _ = os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("lost baseline")
	}
	mu.Lock()
	data = nil
	mu.Unlock()
	if _, err = c.preview(t.Context(), s); err == nil {
		t.Fatal("recreated missing file")
	}

	// 两个冲突只选一个时，既不能上传部分结果，也不能推进本机基线。
	s.Current.Lists[0].Deleted = ""
	base := s.Current.wire()
	s.Base = &base
	remote := base.copy()
	for i := range remote.Lists {
		s.Current.Lists[i].Name += "-local"
		remote.Lists[i].Name += "-remote"
	}
	body, err := mmPack(remote)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	data, corrupt, tag = body, false, `"new"`
	mu.Unlock()
	p = preview()
	if len(p.Conflicts) != 2 {
		t.Fatal("expected two playlist conflicts", p.Conflicts)
	}
	choices := map[string]string{p.Conflicts[0].Here.ID: "local"}
	start := puts
	if got, err := c.apply(t.Context(), s, p, choices, path); err == nil || puts != start || !reflect.DeepEqual(got, s) {
		t.Fatal("applied partial conflict resolution", err)
	}
	// 已有文件不能充当目录，借此在成功 PUT 和读回之后稳定触发本机落盘失败。
	choices[p.Conflicts[1].Here.ID] = "local"
	if got, err := c.apply(t.Context(), s, p, choices, filepath.Join(path, "blocked")); err == nil || puts != start+1 || !reflect.DeepEqual(got, s) {
		t.Fatal("local failure advanced the sync state", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("local failure replaced the saved library", err)
	}
	// 网盘已经写入，重新预览应能核对并恢复基线，无须再次上传。
	apply(preview())
	if puts != start+1 || s.Base == nil || !reflect.DeepEqual(*s.Base, s.Current.wire()) {
		t.Fatal("failed to recover from a local save error")
	}
}

// Android 的默认设备号和凭据不进入本机或上传正文，回退下载后不能用相同快照覆盖网盘。
func TestMyMusicReadOnly(t *testing.T) {
	body := strings.Replace(mmAndroidCloud, `"deviceId":""`, `"deviceId":"phone-private"`, 1)
	body = strings.Replace(body, `"cookies":[]`, `"cookies":[{"provider":"fake","value":"private-cookie"}]`, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unsafe write")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("ETag", `"v2"`)
		io.WriteString(w, body)
	}))
	defer server.Close()
	cfg, err := (listening.Config{Server: server.URL, Username: "sample"}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	c := mmDAV{cfg, "PRIVATE", server.Client().Transport}
	path := filepath.Join(t.TempDir(), "lists.json")
	var s mmStore
	p, err := c.preview(t.Context(), s)
	if err != nil || !p.ReadOnly || p.needsWrite() {
		t.Fatal(err, p)
	}
	s, err = c.apply(t.Context(), s, p, nil, path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("private")) || len(s.Current.Lists) != 1 || len(s.Current.Favorites) != 1 {
		t.Fatal("unsafe local snapshot", err)
	}
	s = s.changed(s.rollback(mmLater))
	p, err = c.preview(t.Context(), s)
	if err != nil || len(p.Deletes) != 2 || !p.needsWrite() {
		t.Fatal(err, p)
	}
	if _, err = c.apply(t.Context(), s, p, nil, path); err != errMMReadOnly {
		t.Fatal("unsafe remote write", err)
	}
	c.cfg.Username = "other"
	if _, err = c.preview(t.Context(), s); err == nil {
		t.Fatal("account switch reused baseline")
	}
}

// 不跟随 WebDAV 重定向，未知字段和损坏快照不触发远端覆盖；下载确认前再次核对。
func TestMyMusicDAVRejected(t *testing.T) {
	type response struct {
		code int
		body string
	}
	next := make(chan response, 6)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/myMusic/mymusic-library.json" {
			t.Error("unexpected request", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		select {
		case reply := <-next:
			w.Header().Set("Location", "/redirect")
			w.WriteHeader(reply.code)
			io.WriteString(w, reply.body)
		default:
			t.Error("unexpected extra request")
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	cfg, err := (listening.Config{Server: server.URL, Username: "sample"}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	c := mmDAV{cfg, "PRIVATE", server.Client().Transport}
	var s mmStore
	for _, status := range []int{302, 401, 500, 200} {
		next <- response{status, strings.Replace(mmAndroidCloud, `"cover":""`, `"unknown":1`, 1)}
		if _, err := c.preview(t.Context(), s); err == nil {
			t.Fatal("accepted invalid response", status)
		}
	}
	next <- response{200, mmAndroidCloud}
	p, err := c.preview(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	next <- response{200, strings.Replace(mmAndroidCloud, "夜行列车", "另一台已修改", 1)}
	path := filepath.Join(t.TempDir(), "online.json")
	if _, err = c.apply(t.Context(), s, p, nil, path); err == nil {
		t.Fatal("accepted stale preview")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale download modified local data")
	}
}

// 交换盘不支持硬链接，导出应直接移动完整文件，遇到同名文件时保留两份内容。
func TestMyMusicMoveNew(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "pending.tmp"), filepath.Join(dir, "playlist.mymusic.json")
	if err := os.WriteFile(src, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mmMoveNew(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("temporary file still present", err)
	}
	if err := os.WriteFile(src, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mmMoveNew(src, dst); !os.IsExist(err) {
		t.Fatal("expected a name collision", err)
	}
	for path, want := range map[string]string{src: "second", dst: "first"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatal("unexpected file after collision", path, err)
		}
	}
}

// 通过真实按钮取消和选择导入，重启后导出，再回退到上一步。
func TestMyMusicControls(t *testing.T) {
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	dir := t.TempDir()
	path := filepath.Join(dir, "in.mymusic.json")
	var out string
	if err := os.WriteFile(path, []byte(mmAndroidFile), 0600); err != nil {
		t.Fatal(err)
	}
	old := mmChooseFile
	mmChooseFile = func(_ *app, save bool) (string, error) {
		if save {
			return out, nil
		}
		return path, nil
	}
	defer func() { mmChooseFile = old }()
	a := newTestApp()
	a.loadMobileLists(filepath.Join(dir, "online.json"))
	a.settingsPage = "mobile-playlists"
	a.openSettings()
	tt := ui.NewTester(a.view, 1000, 700)
	settled(tt)
	ch := posts(a)
	click := func(label string) {
		t.Helper()
		clickShortcut(t, tt, label)
		until(t, ch, func() bool { return !a.mobileLists.busy })
		settled(tt)
	}
	click("导入文件")
	click("取消")
	if _, err := os.Stat(a.mobileLists.path); !os.IsNotExist(err) {
		t.Fatal("cancel wrote file")
	}
	click("导入文件")
	click("选择 2 我的收藏")
	click("导入所选")
	if len(a.mobileLists.store.Current.Lists) != 1 || len(a.mobileLists.store.Current.Favorites) != 0 {
		t.Fatal(a.mobileLists.message)
	}
	b := newTestApp()
	b.loadMobileLists(a.mobileLists.path)
	if b.mobileLists.broken || len(b.mobileLists.store.Current.Lists) != 1 {
		t.Fatal("restart")
	}
	click("导出文件")
	// 取消或选中原导入文件（包括自动补后缀）都不能覆盖它，仍应允许另选新文件。
	for _, target := range []string{"", path, filepath.Join(dir, "in.json")} {
		out = target
		click("导出所选")
		original, err := os.ReadFile(path)
		if err != nil || string(original) != mmAndroidFile || a.mobileLists.mode != "export" || (target != "") != (a.mobileLists.message != "") {
			t.Fatal("export did not preserve the original file and selection", target, err)
		}
	}
	out = filepath.Join(dir, "out.mymusic.json")
	click("导出所选")
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var f mmFile
	if json.Unmarshal(data, &f) != nil || len(f.Lists) != 1 || len(f.Lists[0].Tracks) != 2 {
		t.Fatal(string(data))
	}
	click("回退上一步")
	click("确认本机回退")
	if len(a.mobileLists.store.Current.Lists) != 0 {
		t.Fatal("rollback failed")
	}
}

// 输出紧凑窗口的导入选择、不可用曲目与同步冲突，用于人工检查布局。
func TestMyMusicFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settingsPage = "mobile-playlists"
	a.openSettings()
	lists, _, _ := mmDecode([]byte(mmAndroidFile))
	d := &a.mobileLists
	d.preview("import", lists)
	d.message = "示例.mymusic.json · 跳过本地、重复或无效条目 4 首"
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "mymusic-import.png", tt.Image())
	d.focus = &lists[0]
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "mymusic-tracks.png", tt.Image())
	m, _ := mmSnapshotRead([]byte(mmAndroidCloud))
	d.reset("")
	d.mode = "dav"
	d.store.Current = m.copy()
	d.store.Current.Lists[0].Name = "夜行列车 · 电脑"
	p, _ := d.store.compare(m, nil)
	p.Revision = `"revision"`
	d.plan = &p
	d.choices = map[string]string{}
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "mymusic-conflict.png", tt.Image())
}
