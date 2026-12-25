package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"mygo-music/internal/credential"
	"mygo-music/internal/listening"
)

type davPasswords map[string]string

func (p davPasswords) Get(k string) (string, bool, error) { v, ok := p[k]; return v, ok, nil }
func (p davPasswords) Set(k, v string) error              { p[k] = v; return nil }
func (p davPasswords) Remove(k string) error              { delete(p, k); return nil }

// 用真实插件虚拟机与本地 HTTPS 服务来回续听，禁止把平台历史和凭据写进文件。
func TestListeningDAV(t *testing.T) {
	dir := os.Getenv("FANQIE_PLUGIN")
	if dir == "" {
		t.Skip("set FANQIE_PLUGIN to the built plugin")
	}
	p, err := Load(dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !p.Can("listening") {
		t.Fatal("插件缺少同步入口")
	}
	const book = "7143038691944959011"
	const id = book + "-7281195245084691518"
	const phone = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const prefix = "/dav/我的资料/fanqie/v1/guest/"
	files := map[string]string{phone: `{"device":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","books":{"7143038691944959011":{"chapter":"7281195245084691518","positionMs":63817,"durationMs":112000,"tone":"4","updated":100,"device":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","clock":{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa":1}}}}`}
	ready := false
	fail := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, pw, _ := r.BasicAuth()
		if fail || u != "alice" || pw != "test-secret" {
			w.WriteHeader(401)
			return
		}
		if r.Method == "MKCOL" {
			if r.URL.Path == prefix {
				ready = true
			}
			w.WriteHeader(201)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix) {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(403)
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix), ".json")
		switch r.Method {
		case "PROPFIND":
			if !ready {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(207)
			fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:">`)
			for k := range files {
				fmt.Fprintf(w, "<d:response><d:href>%s%s.json</d:href></d:response>", prefix, k)
			}
			fmt.Fprint(w, "</d:multistatus>")
		case "GET":
			fmt.Fprint(w, files[name])
		case "PUT":
			body, _ := io.ReadAll(r.Body)
			if name == phone || strings.Contains(string(body), "secret") || strings.Contains(string(body), "private-title") {
				t.Error("overwrote phone or sent private data")
			}
			files[name] = string(body)
			w.WriteHeader(201)
		default:
			t.Error(r.Method)
		}
	}))
	defer server.Close()
	store, transport := credential.System, http.DefaultTransport
	defer func() { credential.System, http.DefaultTransport = store, transport }()
	credential.System = davPasswords{}
	http.DefaultTransport = server.Client().Transport
	c, err := (listening.Config{Server: server.URL + "/dav", Directory: "我的资料", Username: "alice"}).Normalize()
	if err != nil || c.Store("test-secret") != nil {
		t.Fatal("configuration")
	}
	state := p.Listening(context.Background(), listening.Request{"op": "enable", "user": "guest", "binding": c.Binding()})
	if state.Err != nil {
		t.Fatal(state.Err)
	}
	s := listening.New(p, c, state)
	defer s.Close()
	manual := listening.Speed{Value: 1.5, Updated: 120}
	if res := s.SyncWithSpeed(manual); res.Err != nil || files[state.Device+".speed"] == "" {
		t.Fatalf("missing separate speed: %+v", res)
	}
	files[phone+".speed"] = fmt.Sprintf(`{"value":1.75,"updated":150,"device":%q}`, phone)
	if res := s.SyncWithSpeed(manual); res.Err != nil || res.Speed.Value != 1.75 {
		t.Fatalf("remote speed: %+v", res)
	}
	// 损坏的倍速文件不能使严格解析的旧进度读取失败。
	files[phone+".speed"] = "bad json"
	at := s.Resume(id)
	if p.Can("audiobook") && (at.Latest == nil || at.Latest.ID != id || at.Latest.StartAt != 63817) {
		t.Fatal("未从同步进度选出听书目标")
	}
	if at.Err != nil || len(at.Queue) != 1 || at.Queue[0].StartAt != 63817 || at.Tone != "4" {
		t.Fatalf("resume: %+v", at)
	}
	next := book + "-7281195245084691519"
	start := s.Local(listening.Request{"op": "checkpoint", "id": next, "reason": "start", "position": 0})
	stop := s.Local(listening.Request{"op": "checkpoint", "id": next, "reason": "pause", "position": 23123, "duration": 109000, "name": "private-title"})
	if (<-start).Err != nil || (<-stop).Err != nil {
		t.Fatal("save")
	}
	fail = true
	if s.Sync().Err == nil || s.Resume(id).Queue[0].StartAt != 23123 {
		t.Fatal("offline position lost")
	}
	fail = false
	if res := s.Sync(); res.Err != nil {
		t.Fatal(res.Err)
	}
	var out listening.File
	if json.Unmarshal([]byte(files[state.Device]), &out) != nil || out.Books[book].Clock[phone] != 1 || out.Books[book].Position != 23123 || out.Books[book].Chapter != "7281195245084691519" {
		t.Fatalf("upload: %s", files[state.Device])
	}
}
