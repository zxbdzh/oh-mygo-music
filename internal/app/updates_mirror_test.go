package app

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/ghmirror"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 回归：直连被之前的失败暂时排除后，最后一个镜像 DNS 失败曾让安装包无路可下。
func TestMirrorDownloadFallback(t *testing.T) {
	const repo = "zxbdzh/oh-mygo-music"
	const direct = "https://github.com/" + repo + "/releases/download/v1.5.1/mygo-music-1.5.1-windows-amd64.tar.gz"
	const prefix = "https://ghfast.top/"
	const mirror = prefix + direct
	const cdn = "https://release-assets.githubusercontent.com/example?signature=temporary"
	dns := &net.DNSError{Name: "ghfast.top", Err: "no such host", IsNotFound: true}
	cert := &tls.CertificateVerificationError{Err: errors.New("untrusted certificate")}
	for _, tc := range []struct {
		name                 string
		mirrorErr, directErr error
		want                 []string
		wantErr              error
	}{
		{"dns", dns, nil, []string{mirror, direct}, nil},
		{"release-cdn", dns, nil, []string{mirror, direct, cdn}, nil},
		{"foreign-redirect", dns, nil, []string{mirror, direct}, errUpdateRedirect},
		{"healthy", nil, nil, []string{mirror}, nil},
		{"offline", dns, net.ErrClosed, []string{mirror, direct}, net.ErrClosed},
		{"direct-first", dns, net.ErrClosed, []string{direct, mirror}, net.ErrClosed},
		{"cancel", context.Canceled, nil, []string{mirror}, context.Canceled},
		{"limited", dns, nil, []string{mirror}, dns},
		{"certificate", cert, nil, []string{mirror}, cert},
		{"downgrade", errUpdateRedirect, nil, []string{mirror}, errUpdateRedirect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, prefixes, pool := updateHTTP, updateMirrorPrefixes, ghmirror.Downloads
			t.Cleanup(func() { updateHTTP, updateMirrorPrefixes, ghmirror.Downloads = client, prefixes, pool })
			updateMirrorPrefixes = ghmirror.Prefixes{prefix}
			ghmirror.Downloads = new(ghmirror.Pool)
			switch tc.name {
			case "direct-first":
				ghmirror.Downloads.Success(direct)
			case "limited":
				ghmirror.Downloads.Observe(direct, &http.Response{StatusCode: http.StatusTooManyRequests})
			default:
				ghmirror.Downloads.Failure(direct)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var got []string
			redirect := func(to string) *http.Response {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {to}}, Body: http.NoBody}
			}
			updateHTTP = &http.Client{CheckRedirect: client.CheckRedirect, Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
				got = append(got, r.URL.String())
				err := tc.directErr
				switch r.URL.String() {
				case mirror:
					err = tc.mirrorErr
				case direct:
					if tc.name == "release-cdn" {
						return redirect(cdn), nil
					}
					if tc.name == "foreign-redirect" {
						return redirect("https://example.com/file"), nil
					}
				}
				switch err {
				case context.Canceled:
					cancel()
				case errUpdateRedirect:
					return redirect("http://github.com/file"), nil
				}
				if err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("archive"))}, nil
			})}
			body, err := (mirrorSource{repo: repo}).Open(ctx, direct)
			if body != nil {
				defer body.Close()
				data, readErr := io.ReadAll(body)
				if readErr != nil || string(data) != "archive" {
					t.Fatalf("archive: %q, %v", data, readErr)
				}
			}
			if !errors.Is(err, tc.wantErr) || (body == nil) != (tc.wantErr != nil) || !slices.Equal(got, tc.want) {
				t.Fatalf("requests %v, err %v; want %v, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// 镜像前缀按原地址整段挂在后面，非 https 的地址不加。
func TestMirrorURLs(t *testing.T) {
	saved := updateMirrorPrefixes
	updateMirrorPrefixes = []string{"https://a.example/", "https://b.example/"}
	defer func() { updateMirrorPrefixes = saved }()

	got := mirrorURLs("https://github.com/x/y/releases/download/v1/f.tar.gz")
	want := []string{
		"https://a.example/https://github.com/x/y/releases/download/v1/f.tar.gz",
		"https://b.example/https://github.com/x/y/releases/download/v1/f.tar.gz",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d mirrors, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("mirror %d = %q, want %q", i, got[i], want[i])
		}
	}
	if len(mirrorURLs("http://plain.example/f")) != 0 {
		t.Fatal("plain http should not be mirrored")
	}
}

// 直连失败时按顺序换镜像，取到第一个能用的。
func TestMirrorSourceFallsBack(t *testing.T) {
	saved := updateMirrorPrefixes
	defer func() { updateMirrorPrefixes = saved }()

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "from-mirror")
	}))
	defer good.Close()

	updateMirrorPrefixes = []string{bad.URL + "/", good.URL + "/"}
	body, err := mirrorSource{repo: "o/n"}.get(context.Background(), "https://127.0.0.1:1/file", orderByThroughput)
	if err != nil {
		t.Fatalf("expected a mirror to answer: %v", err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "from-mirror" {
		t.Fatalf("got %q, want the working mirror's body", data)
	}
}

// 多路都可用时先取测速最快的那一路，而不是死按声明顺序。
func TestMirrorSourcePrefersFastest(t *testing.T) {
	saved := updateMirrorPrefixes
	defer func() { updateMirrorPrefixes = saved }()

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		io.WriteString(w, "slow")
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "fast")
	}))
	defer fast.Close()

	updateMirrorPrefixes = []string{slow.URL + "/", fast.URL + "/"}
	body, err := mirrorSource{repo: "o/n"}.get(context.Background(), "https://127.0.0.1:1/file", orderByThroughput)
	if err != nil {
		t.Fatalf("expected a mirror to answer: %v", err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "fast" {
		t.Fatalf("got %q, want the fastest mirror's body", data)
	}
}

// HEAD 应答快、实际下载慢的线路不能排在最前，安装包按吞吐实测选路。
func TestMirrorSourcePrefersThroughput(t *testing.T) {
	saved := updateMirrorPrefixes
	defer func() { updateMirrorPrefixes = saved }()

	// 只对 HEAD 立即回应：按响应延迟排序会把它当成最快的一路。
	slowGet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			return
		}
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, "slow-get")
	}))
	defer slowGet.Close()
	fastGet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "fast-get")
	}))
	defer fastGet.Close()

	updateMirrorPrefixes = []string{slowGet.URL + "/", fastGet.URL + "/"}
	body, err := mirrorSource{repo: "o/n"}.get(context.Background(), "https://127.0.0.1:1/file", orderByThroughput)
	if err != nil {
		t.Fatalf("expected a mirror to answer: %v", err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "fast-get" {
		t.Fatalf("got %q, want the mirror that actually downloads faster", data)
	}
}

// 一条线路过了速度门槛还没给够字节就自动换下一路，并从已读位置续传。
func TestMirrorBodySwitchesWhenStalled(t *testing.T) {
	savedWindow, savedBytes := updateGateWindow, updateGateBytes
	updateGateWindow, updateGateBytes = 100*time.Millisecond, 1<<20
	defer func() { updateGateWindow, updateGateBytes = savedWindow, savedBytes }()

	// 实际下载发 10 个字节后卡住；测速用的 Range 请求正常返回。
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			io.WriteString(w, "AAAAAAAAAABBBBBBBBBB")
			return
		}
		io.WriteString(w, "AAAAAAAAAA")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer stalled.Close()
	// 忽略 Range 的线路：openBody 丢弃已经下载过的前 10 个字节。
	complete := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "AAAAAAAAAABBBBBBBBBB")
	}))
	defer complete.Close()

	ctx := context.Background()
	first, err := openBody(ctx, stalled.URL+"/https://127.0.0.1:1/file", 0)
	if err != nil {
		t.Fatal(err)
	}
	mb := &mirrorBody{ctx: ctx, candidates: []string{complete.URL + "/https://127.0.0.1:1/file"}, body: first}
	mb.armGate()
	defer mb.Close()
	data, err := io.ReadAll(mb)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "AAAAAAAAAABBBBBBBBBB" {
		t.Fatalf("got %q, want the stalled mirror's bytes continued by the next", data)
	}
}

// 回归：所有候选都在中途断掉时，只剩原始 http2/断线错误直接抛给用户
// （报错是 "installing the update: downloading: http2: response body closed"）。
// 候选用完后要重探一轮，能续上就继续下。
func TestMirrorBodyRefreshesWhenCandidatesRunOut(t *testing.T) {
	// 第一轮：连接给 10 个字节就断。
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "AAAAAAAAAA")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer first.Close()
	// 重探拿到的线路：从 Range 位置续上余下部分。
	rest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=10-" {
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, "BBBBBBBBBB")
			return
		}
		io.WriteString(w, "AAAAAAAAAABBBBBBBBBB")
	}))
	defer rest.Close()

	ctx := context.Background()
	body, err := openBody(ctx, first.URL+"/https://127.0.0.1:1/file", 0)
	if err != nil {
		t.Fatal(err)
	}
	mb := &mirrorBody{
		ctx: ctx, body: body,
		refresh: func() []string { return []string{rest.URL + "/https://127.0.0.1:1/file"} },
	}
	mb.armGate()
	defer mb.Close()
	data, err := io.ReadAll(mb)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "AAAAAAAAAABBBBBBBBBB" {
		t.Fatalf("got %q, want the refreshed mirror to continue from the byte it stopped at", data)
	}
}

const testUpdateManifest = `{"version":"1.2.3","url":"https://github.com/o/n/releases/download/v1.2.3/app","signature":"test"}`

// A stalled route must not hold up startup, and a proxy error page isn't an update.
func TestMirrorManifestRace(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			close(started)
			<-r.Context().Done()
			close(canceled)
		case "/fast":
			select {
			case <-started:
				io.WriteString(w, testUpdateManifest)
			case <-r.Context().Done():
			}
		default:
			io.WriteString(w, "<html>proxy error</html>")
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if body, err := fetchManifest(ctx, []string{server.URL}); err == nil {
		body.Close()
		t.Fatal("accepted proxy error page")
	}
	body, err := fetchManifest(ctx, []string{server.URL + "/slow", server.URL + "/fast"})
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("slow request was not canceled")
	}
	if b, err := io.ReadAll(body); err != nil || string(b) != testUpdateManifest {
		t.Fatalf("manifest after cancellation: %q, %v", b, err)
	}
}

// 清单直接取 latest 资产的本平台文件名。
func TestMirrorSourceManifestUsesPlatformAsset(t *testing.T) {
	wantPath := "/o/n/releases/latest/download/update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wantPath {
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
			return
		}
		io.WriteString(w, testUpdateManifest)
	}))
	defer server.Close()

	saved := updateMirrorPrefixes
	updateMirrorPrefixes = nil
	defer func() { updateMirrorPrefixes = saved }()

	body, err := mirrorSource{repo: "o/n", base: server.URL}.Manifest(context.Background(), false)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != testUpdateManifest {
		t.Fatalf("got %q, want the platform manifest", data)
	}
}

// 清单可能被镜像篡改，非本仓库的发布资产必须在发出请求前拒绝。
func TestMirrorSourceOpenRejectsForeignHost(t *testing.T) {
	client := updateHTTP
	defer func() { updateHTTP = client }()
	updateHTTP = &http.Client{Transport: updateTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected request to %s", r.URL)
		return nil, net.ErrClosed
	})}
	for _, u := range []string{
		"http://github.com/o/n/releases/download/v1/f",
		"https://github.com/x/y/releases/download/v1/f",
		"https://github.com/o/n/releases/download/../f",
		"https://github.com/o/n/releases/download/v1/%2fother",
		"https://ghfast.top/https://github.com/o/n/releases/download/v1/f",
		"https://github.com/o/n/archive/v1/f",
		"https://127.0.0.1/file",
		"https://example.com/file",
	} {
		if _, err := (mirrorSource{repo: "o/n"}).Open(context.Background(), u); err == nil {
			t.Fatalf("expected %q to be refused", u)
		}
	}
}

// 最新的 release 没有本平台清单时报错。
func TestMirrorSourceManifestMissingPlatform(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()

	saved := updateMirrorPrefixes
	updateMirrorPrefixes = nil
	defer func() { updateMirrorPrefixes = saved }()

	if _, err := (mirrorSource{repo: "o/n", base: server.URL}).Manifest(context.Background(), false); err == nil {
		t.Fatal("expected an error when the platform's manifest is missing")
	}
}
