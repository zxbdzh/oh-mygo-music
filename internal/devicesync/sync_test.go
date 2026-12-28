package devicesync

import (
	"bytes"
	"fmt"
	"maps"
	"mygo-music/internal/listening"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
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
