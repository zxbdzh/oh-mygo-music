package plugin

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

const nasPass = " synthetic-test-only "

// Invalid NAS URLs retain validation and return translated messages in the selected language.
func TestSubsonicServerURLValidationMessages(t *testing.T) {
	previous := i18n.Language()
	defer i18n.SetLanguage(previous)
	for _, tc := range []struct{ input, english, chinese string }{
		{"http://nas.invalid", "Enter an HTTPS server address without credentials, query parameters, or fragment", "请填写 HTTPS 服务器地址，不含账号、密码、查询参数或片段"},
		{"https://nas.invalid:0", "Enter a valid HTTPS port", "请填写有效的 HTTPS 端口"},
	} {
		i18n.SetLanguage(i18n.English)
		_, err := serverURL(tc.input)
		if err == nil || err.Error() != tc.english {
			t.Fatalf("English validation for %q = %v", tc.input, err)
		}
		i18n.SetLanguage(i18n.Chinese)
		_, err = serverURL(tc.input)
		if err == nil || err.Error() != tc.chinese {
			t.Fatalf("Chinese validation for %q = %v", tc.input, err)
		}
	}
}

// 测试只信任本轮回环服务器的证书，替换系统凭据边界，保留真实 JS 宿主和网络权限校验。
func nasPlugin(t *testing.T, handler http.HandlerFunc) (*Plugin, *memoryCredentials, string) {
	t.Helper()
	var salts sync.Map
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if !strings.HasPrefix(r.URL.Path, "/music/rest/") || q.Get("p") != "" || strings.Contains(r.RequestURI, "synthetic") || q.Get("u") != "listener" || q.Get("f") != "json" || q.Get("v") != "1.13.0" || q.Get("c") == "" {
			t.Error("invalid NAS request or exposed input")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		salt := q.Get("s")
		if _, used := salts.LoadOrStore(salt, true); used || len(salt) < 6 {
			t.Error("missing or reused salt")
		}
		if q.Get("t") != fmt.Sprintf("%x", md5.Sum([]byte(nasPass+salt))) {
			fmt.Fprint(w, `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"private diagnostic"}}}`)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	old, transport := systemCredentials, http.DefaultTransport
	store := &memoryCredentials{values: map[string]string{}}
	systemCredentials, http.DefaultTransport = store, server.Client().Transport
	t.Cleanup(func() { systemCredentials, http.DefaultTransport = old, transport })
	p, err := Load(filepath.Join("..", "..", "examples", "subsonic"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	base := server.URL + "/music/"
	for key, value := range map[string]string{"server": base, "username": "listener"} {
		if err := p.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	return p, store, base
}

func nasOK(w http.ResponseWriter, fields string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"subsonic-response":{"status":"ok"`+fields+`}}`)
}

// 真实插件在反向代理子路径上浏览、搜索、修改收藏、读歌词，签名仅在本机请求音频时可见。
func TestSubsonicLibrary(t *testing.T) {
	const song = `{"id":"s &/1","title":"Test","album":"A","albumId":"a","artist":"B","duration":3.25,"suffix":"wav"}`
	const album = `{"id":"a","name":"A","starred":"yes","song":[` + song + `]}`
	const list = `{"id":"p","name":"Queue","owner":"listener","songCount":1,"entry":[` + song + `]}`
	var star, albumStar atomic.Bool
	p, _, _ := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		method := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/music/rest/"), ".view")
		switch method {
		case "ping":
			nasOK(w, "")
		case "getAlbumList2":
			nasOK(w, `,"albumList2":{"album":[`+album+`]}`)
		case "getPlaylists":
			nasOK(w, `,"playlists":{"playlist":[`+list+`]}`)
		case "getPlaylist":
			if q.Get("id") != "p" {
				t.Error("wrong playlist")
			}
			nasOK(w, `,"playlist":`+list)
		case "getAlbum":
			if q.Get("id") != "a" {
				t.Error("wrong album")
			}
			nasOK(w, `,"album":`+album)
		case "search3":
			if q.Get("query") != "space & 音乐" || q.Get("songOffset") != "7" || q.Get("albumCount") != "0" {
				t.Error("search parameters lost")
			}
			nasOK(w, `,"searchResult3":{"song":[`+song+`]}`)
		case "getSong":
			nasOK(w, `,"song":`+song)
		case "stream":
			if q.Get("format") != "raw" || q.Get("id") != "s &/1" {
				t.Error("wrong stream selection")
			}
			w.Header().Set("Content-Type", "audio/wav")
			io.WriteString(w, "RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
		case "getLyricsBySongId":
			nasOK(w, `,"lyricsList":{"structuredLyrics":[{"synced":true,"line":[{"start":250,"value":"line"}]}]}`)
		case "star", "unstar":
			if q.Get("albumId") == "a" {
				albumStar.Store(method == "star")
			} else if q.Get("id") == "s &/1" {
				star.Store(method == "star")
			} else {
				t.Error("wrong favorite target")
			}
			nasOK(w, "")
		case "getStarred2":
			nasOK(w, `,"starred2":{"album":[`+album+`],"song":[`+song+`]}`)
		default:
			t.Error("unexpected NAS method")
			w.WriteHeader(404)
		}
	})
	if err := p.SetSetting("passphrase", nasPass); err != nil {
		t.Fatal(err)
	}
	a, err := p.Account()
	if err != nil || a == nil || a.ID == "" {
		t.Fatal("account not connected", err)
	}
	home, err := p.Home()
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].Albums) != 1 {
		t.Fatal("album list", err)
	}
	page, err := p.Album(home.Sections[0].Albums[0].ID)
	if err != nil || len(page.Tracks) != 1 {
		t.Fatal("album", err)
	}
	id := page.Tracks[0].ID
	result, err := p.Search("space & 音乐", music.SearchTracks, 7)
	if err != nil || len(result.Tracks) != 1 || result.Tracks[0].ID != id || result.Tracks[0].Duration != 3250 || result.Tracks[0].Source != "subsonic" {
		t.Fatal("search result", err)
	}
	lists, err := p.Playlists()
	if err != nil || len(lists) != 1 || !lists[0].Mine {
		t.Fatal("playlists", err)
	}
	pl, err := p.Playlist(lists[0].ID)
	if err != nil || len(pl.Tracks) != 1 || pl.Tracks[0].ID != id {
		t.Fatal("playlist", err)
	}
	for _, on := range []bool{true, false} {
		if p.Like(id, on) != nil || star.Load() != on || p.SaveAlbum(page.Album.ID, on) != nil || albumStar.Load() != on {
			t.Fatal("favorite state")
		}
	}
	liked, err := p.IsLiked([]string{id})
	if err != nil || !liked[id] {
		t.Fatal("favorites", err)
	}
	albums, err := p.SavedAlbums(0)
	if err != nil || len(albums.Albums) != 1 || !albums.Albums[0].Saved {
		t.Fatal("saved albums", err)
	}
	l, err := p.Lyrics(id)
	if err != nil || len(l.Lines) != 1 || l.Lines[0].Start != 250 {
		t.Fatal("timed lyrics", err)
	}
	st, err := p.Stream(id, "")
	if err != nil || st.Type != "wav" || st.PrivateQuery == "" {
		t.Fatal("stream resolution", err)
	}
	encoded, err := json.Marshal(st)
	if err != nil || strings.Contains(string(encoded), "listener") || strings.Contains(st.URL, "&t=") || strings.Contains(st.URL, "&s=") {
		t.Fatal("authentication leaked into public stream")
	}
	res, err := st.OpenAudio(context.Background())
	if err != nil {
		t.Fatal("audio request failed")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || len(body) != 46 || string(body[8:12]) != "WAVE" {
		t.Fatal("audio bytes")
	}
}

// 首页只展示一页专辑，下一页从尚未显示的那一张继续，歌单入口与搜索使用相同的远端身份。
func TestSubsonicBrowsePages(t *testing.T) {
	p, _, _ := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case "ping.view":
			nasOK(w, "")
		case "getAlbumList2.view":
			q := r.URL.Query()
			if q.Get("size") != "51" || q.Get("type") != "alphabeticalByName" {
				t.Error("invalid page request")
			}
			var rows []string
			for i := range 51 {
				if q.Get("offset") == "0" || (q.Get("offset") == "50" && i == 50) {
					rows = append(rows, fmt.Sprintf(`{"id":"a%d","name":"A"}`, i))
				}
			}
			nasOK(w, `,"albumList2":{"album":[`+strings.Join(rows, ",")+`]}`)
		case "getPlaylists.view":
			nasOK(w, `,"playlists":{"playlist":[{"id":"1","name":"A"},{"id":"2","name":"Mix"}]}`)
		default:
			t.Error("unexpected browse method")
		}
	})
	if err := p.SetSetting("passphrase", nasPass); err != nil {
		t.Fatal(err)
	}
	first, err := p.Home()
	if err != nil || len(first.Sections) != 2 || len(first.Sections[0].Albums) != 50 || len(first.Sections[1].Links) != 1 {
		t.Fatal("missing first page or continuation", err)
	}
	last, err := p.Browse(first.Sections[1].Links[0].Page)
	if err != nil || len(last.Sections) != 1 || len(last.Sections[0].Albums) != 1 || !strings.HasSuffix(last.Sections[0].Albums[0].ID, ":a50") {
		t.Fatal("wrong continuation", err)
	}
	page, err := p.Browse("playlists")
	if err != nil || len(page.Sections) != 1 || len(page.Sections[0].Playlists) != 2 {
		t.Fatal("playlist navigation", err)
	}
	result, err := p.Search("mix", music.SearchPlaylists, 0)
	if err != nil || len(result.Playlists) != 1 || result.Playlists[0].ID != page.Sections[0].Playlists[1].ID {
		t.Fatal("playlist search", err)
	}
}

// 无效地址在写盘前被拒绝，错误密码不能覆盖原凭据，换服务器或账号不能带走登录态。
func TestSubsonicCredentials(t *testing.T) {
	p, store, base := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) { nasOK(w, "") })
	for _, bad := range []string{"http://nas.invalid", "https://name:private@nas.invalid", base + "?token=private", base + "#private"} {
		if p.SetSetting("server", bad) == nil || p.Setting("server") != base {
			t.Error("invalid configuration persisted")
		}
	}
	if err := p.SetSetting("passphrase", nasPass); err != nil {
		t.Fatal(err)
	}
	if err := p.SetSetting("passphrase", "rejected-input"); !errors.Is(err, music.ErrSetup) || strings.Contains(err.Error(), "private diagnostic") || strings.Contains(err.Error(), "rejected-input") {
		t.Error("invalid authentication handling")
	}
	if a, err := p.SignIn(); err != nil || a.ID == "" {
		t.Fatal("lost valid credential", err)
	}
	if p.Setting("passphrase") != "" || len(store.values) != 1 {
		t.Error("credential exposure")
	}
	for _, file := range []string{"settings.json", "storage.json"} {
		b, err := os.ReadFile(filepath.Join(p.data, file))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "synthetic") || strings.Contains(string(b), "private") || strings.Contains(string(b), "rejected-input") {
			t.Error("sensitive data persisted")
		}
	}
	if err := p.SetSetting("server", base+"different"); err != nil {
		t.Fatal(err)
	}
	if a, err := p.Account(); err != nil || a != nil {
		t.Error("reused login for different path")
	}
	if err := p.SetSetting("server", base); err != nil {
		t.Fatal(err)
	}
	if err := p.SetSetting("username", "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Home(); !errors.Is(err, music.ErrSetup) {
		t.Error("reused login for different user")
	}
	if err := p.SignOut(); err != nil || len(store.values) != 0 {
		t.Error("credential survived sign out")
	}
	store.writeErr = errors.New("private diagnostic")
	if err := p.SetSetting("username", "listener"); err != nil {
		t.Fatal(err)
	}
	if err := p.SetSetting("passphrase", nasPass); err == nil || strings.Contains(err.Error(), "private diagnostic") || p.Setting("passphrase") != "" {
		t.Error("credential failure was not isolated")
	}
}

// 空库与认证失败要能区分，缺少扩展时按曲名和歌手回退传统歌词。
func TestSubsonicEmptyAndLegacy(t *testing.T) {
	p, _, _ := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case "getLyricsBySongId.view":
			w.WriteHeader(404)
		case "getSong.view":
			nasOK(w, `,"song":{"title":"Test","artist":"B"}`)
		case "getLyrics.view":
			if r.URL.Query().Get("artist") != "B" || r.URL.Query().Get("title") != "Test" {
				t.Error("wrong lyric lookup")
			}
			nasOK(w, `,"lyrics":{"value":"[00:01]text"}`)
		case "star.view":
			w.WriteHeader(403)
		default:
			nasOK(w, "")
		}
	})
	if err := p.SetSetting("passphrase", nasPass); err != nil {
		t.Fatal(err)
	}
	a, err := p.Account()
	if err != nil || a == nil {
		t.Fatal("no account")
	}
	id := a.ID + ":song"
	r, err := p.Search("nothing", music.SearchTracks, 0)
	if err != nil || r.More || len(r.Tracks) != 0 {
		t.Error("empty search")
	}
	if pl, err := p.Playlists(); err != nil || len(pl) != 0 {
		t.Error("empty playlists")
	}
	if l, err := p.Liked(0); err != nil || len(l.Tracks) != 0 {
		t.Error("empty favorites")
	}
	if l, err := p.Lyrics(id); err != nil || l.LRC != "[00:01]text" {
		t.Error("legacy lyrics", err)
	}
	if err := p.Like(id, true); !errors.Is(err, music.ErrUnsupported) {
		t.Error("favorite permission was ignored")
	}
	if _, err := p.Stream("another:song", ""); !errors.Is(err, music.ErrUnavailable) {
		t.Error("foreign track ID played")
	}
}

// fetch 会去掉显式的 443，权限检查仍须限制主机、端口以及脚本覆盖的 Host。
func TestSubsonicServerOrigin(t *testing.T) {
	p, _, _ := nasPlugin(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected network call") })
	for _, port := range []string{"", "0", "65536"} {
		if p.SetSetting("server", "https://nas.invalid:"+port) == nil {
			t.Error("invalid server port accepted")
		}
	}
	if err := p.SetSetting("server", "https://nas.invalid:443/music"); err != nil {
		t.Fatal(err)
	}
	allow := p.webOptions().Allow
	req := httptest.NewRequest(http.MethodGet, "https://nas.invalid/music/rest/ping.view", nil)
	if allow == nil || allow(req) != nil {
		t.Fatal("default HTTPS port rejected")
	}
	req.Host = "other.invalid"
	if allow(req) == nil {
		t.Error("accepted a different Host header")
	}
	for _, target := range []string{"https://nas.invalid:8443", "https://other.invalid", "http://nas.invalid"} {
		if allow(httptest.NewRequest(http.MethodGet, target, nil)) == nil {
			t.Error("server permission exceeded")
		}
	}
}

// 模拟服务一直不回包，插件自身的超时必须中止请求并且不能保存密码。
func TestSubsonicTimeout(t *testing.T) {
	stop := make(chan struct{})
	defer close(stop)
	p, store, _ := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	})
	err := p.SetSetting("passphrase", nasPass)
	if err == nil || !strings.Contains(err.Error(), "超时") || len(store.values) != 0 {
		t.Error("timeout did not abort verification")
	}
}

// 服务重定向时 API 和取流都不能跟随，证书不受信任时不能写入凭据或回显签名。
func TestSubsonicTransport(t *testing.T) {
	var calls atomic.Int32
	p, store, base := nasPlugin(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Location", "/music/redirect")
		w.WriteHeader(http.StatusFound)
	})
	if err := p.SetSetting("passphrase", nasPass); err == nil || calls.Load() != 1 || len(store.values) != 0 {
		t.Fatal("followed authentication redirect")
	}
	st := music.Stream{URL: base + "rest/stream.view?c=test&v=1.13.0&f=json", PrivateQuery: fmt.Sprintf("u=listener&s=testnonce&t=%x", md5.Sum([]byte(nasPass+"testnonce")))}
	if _, err := st.OpenAudio(t.Context()); err == nil || calls.Load() != 2 {
		t.Fatal("followed audio redirect")
	}
	trusted := http.DefaultTransport
	http.DefaultTransport = &http.Transport{}
	defer func() { http.DefaultTransport = trusted }()
	if _, err := st.OpenAudio(t.Context()); err == nil || strings.Contains(err.Error(), "testnonce") || calls.Load() != 2 {
		t.Error("untrusted stream certificate accepted or request leaked")
	}
	if err := p.SetSetting("passphrase", nasPass); err == nil || len(store.values) != 0 || calls.Load() != 2 {
		t.Error("untrusted account certificate accepted")
	}
}
