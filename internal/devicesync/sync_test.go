package devicesync

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"golang.org/x/net/webdav"
	"mygo-music/internal/listening"
)

// Two desktops can unlock the same snapshot, but old keys and corrupted data cannot restore it.
func TestSyncVault(t *testing.T) {
	v, code, err := New("first-long-pass")
	if err != nil {
		t.Fatal(err)
	}
	s := Snapshot{3, Values{"appearance": "private-theme"}}
	b, err := v.Seal(s)
	if err != nil || bytes.Contains(b, []byte("private-theme")) || bytes.Contains(b, []byte(code)) {
		t.Fatal("not sealed", err)
	}
	for _, secret := range []string{code, "first-long-pass"} {
		_, got, err := Open(b, nil, secret, 3)
		if err != nil || !maps.Equal(got.Items, s.Items) {
			t.Fatal(err)
		}
	}
	if _, _, err := Open(b, nil, "incorrect", 0); err != ErrUnlock {
		t.Fatal(err)
	}
	if _, _, err := Open(b, v.Key, "", 4); err != ErrVersion {
		t.Fatal(err)
	}
	next, _, _ := New("second-long-pass")
	changed, _ := next.Seal(s)
	if _, _, err := Open(changed, v.Key, "", 0); err != ErrUnlock {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 1
	if _, _, err := Open(b, v.Key, "", 0); err == nil {
		t.Fatal("tampered snapshot")
	}
}

// Only divergent edits stay unresolved, including delete against edit.
func TestSyncMerge(t *testing.T) {
	base := Values{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"}
	l := Values{"a": "2", "b": "2", "c": "4", "e": "6"}
	r := Values{"a": "1", "b": "3", "c": "5", "d": "6", "e": "6"}
	here, there, common := Resolve(base, l, r, Compare(base, l, r, nil, false))
	if here["b"] != "3" || there["a"] != "2" || common["c"] != "3" || common["d"] != "4" || len(Compare(common, here, there, nil, false)) != 2 {
		t.Fatal(here, there, common)
	}
}

// A stale writer and a server ignoring preconditions must never overwrite the first write.
func TestSyncConditional(t *testing.T) {
	var mu sync.Mutex
	data := map[string][]byte{}
	tags := map[string]string{}
	unsafe := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.Path
		if r.Method == "MKCOL" {
			w.WriteHeader(201)
			return
		}
		if r.Method == "GET" {
			if data[p] == nil {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("ETag", tags[p])
			w.Write(data[p])
			return
		}
		if !unsafe && (r.Header.Get("If-None-Match") == "*" && data[p] != nil || r.Header.Get("If-Match") != "" && r.Header.Get("If-Match") != tags[p]) {
			w.WriteHeader(412)
			return
		}
		var b bytes.Buffer
		b.ReadFrom(r.Body)
		data[p] = b.Bytes()
		tags[p] = fmt.Sprintf("%q", data[p])
		w.WriteHeader(201)
	}))
	defer srv.Close()
	d, err := Connect(listening.Config{Server: srv.URL, Username: "user"}, "pass")
	if err != nil {
		t.Fatal(err)
	}
	d.client.Transport = srv.Client().Transport
	ctx := t.Context()
	if _, _, err := d.Read(ctx); err != ErrMissing {
		t.Fatal(err)
	}
	if err := d.Write(ctx, "", []byte("one")); err != nil {
		t.Fatal(err)
	}
	_, tag, _ := d.Read(ctx)
	if err := d.Write(ctx, tag, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, tag, []byte("three")); err != ErrChanged {
		t.Fatal(err)
	}
	mu.Lock()
	unsafe = true
	mu.Unlock()
	if err := d.Write(ctx, tag, []byte("four")); err != ErrUnsafe {
		t.Fatal(err)
	}
	if got, _, _ := d.Read(ctx); string(got) != "two" {
		t.Fatal("overwrite")
	}
}

// Go WebDAV 接受 PUT 却忽略 HTTP 条件头；独占锁应保护创建和更新，不能让旧预览覆盖新版本。
func TestSyncDAVLockedWrites(t *testing.T) {
	for _, mode := range []string{"strong", "weak", "missing"} {
		t.Run(mode, func(t *testing.T) {
			h := &webdav.Handler{FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode != "strong" && r.Method == "GET" {
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, r)
					if mode == "weak" {
						w.Header().Set("ETag", `W/"same"`)
					}
					w.WriteHeader(rec.Code)
					w.Write(rec.Body.Bytes())
					return
				}
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()
			d, err := Connect(listening.Config{Server: srv.URL, Username: "user"}, "pass")
			if err != nil {
				t.Fatal(err)
			}
			d.client.Transport = srv.Client().Transport
			ctx := t.Context()
			if err := d.Write(ctx, "", []byte("first")); err != nil {
				t.Fatal("create:", err)
			}
			if err := d.Write(ctx, "", []byte("duplicate")); err != ErrChanged {
				t.Fatal("second create:", err)
			}
			_, base, err := d.Read(ctx)
			if err != nil || base == "" {
				t.Fatal("missing version", err)
			}
			if err := d.Write(ctx, base, []byte("second")); err != nil {
				t.Fatal("update:", err)
			}
			if err := d.Write(ctx, base, []byte("stale")); err != ErrChanged {
				t.Fatal("stale preview:", err)
			}
			if got, _, err := d.Read(ctx); err != nil || string(got) != "second" {
				t.Fatal("lost winning version", err)
			}
		})
	}
}

// 有的网盘表面上给出锁令牌，却仍允许无锁 PUT；此时只能操作探测文件，不能提交配置。
func TestSyncDAVIgnoredLock(t *testing.T) {
	var writes, unlocks int
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "LOCK":
			w.Header().Set("Lock-Token", "<urn:test>")
			w.WriteHeader(200)
		case "UNLOCK":
			unlocks++
			w.WriteHeader(204)
		case "PUT":
			if r.URL.Path == "/myMusic/"+object {
				writes++
			}
			w.WriteHeader(201)
		default:
			w.WriteHeader(201)
		}
	}))
	defer srv.Close()
	d, err := Connect(listening.Config{Server: srv.URL, Username: "user"}, "pass")
	if err != nil {
		t.Fatal(err)
	}
	d.client.Transport = srv.Client().Transport
	if err := d.Write(t.Context(), "", []byte("new")); err != ErrUnsafe {
		t.Fatal("accepted ineffective lock", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if writes != 0 || unlocks != 1 {
		t.Fatal("unexpected publish or missing cleanup", writes, unlocks)
	}
}
