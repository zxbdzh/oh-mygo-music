package plugin

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"mygo-music/internal/ghmirror"
)

type pluginTransport func(*http.Request) (*http.Response, error)

func (f pluginTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mockRoutes(t *testing.T, token string, serve func(*http.Request) (int, string)) {
	t.Helper()
	client, getToken := installClient, githubToken
	repos, catalog := publicRepos, loadCatalog
	publicRepos, loadCatalog = new(sync.Map), sync.OnceFunc(loadPublicRepos)
	search, releases, files := searchRoutes, releaseRoutes, ghmirror.Downloads
	searchRoutes, releaseRoutes, ghmirror.Downloads = new(ghmirror.Pool), new(ghmirror.Pool), new(ghmirror.Pool)
	refused := tokenRefused.Swap(false)
	t.Cleanup(func() {
		installClient, githubToken = client, getToken
		publicRepos, loadCatalog = repos, catalog
		searchRoutes, releaseRoutes, ghmirror.Downloads = search, releases, files
		tokenRefused.Store(refused)
	})
	githubToken = func() string { return token }
	installClient = &http.Client{Transport: pluginTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" && r.Header.Get("Authorization") != "" {
			t.Errorf("token sent to %s", r.URL.Host)
		}
		code, body := serve(r)
		return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

// 直连受限时，市场仍能经镜像带上搜索词和页码，令牌只给官方。
func TestPluginMirrorCommunity(t *testing.T) {
	mockRoutes(t, "test-token", func(r *http.Request) (int, string) {
		if r.URL.Host == "api.github.com" {
			return 403, ""
		}
		if !strings.HasPrefix(r.URL.String(), ghmirror.API[0]+githubAPI+"/search/repositories?") ||
			r.URL.Query().Get("page") != "2" || !strings.HasPrefix(r.URL.Query().Get("q"), "radio topic:") {
			return 400, ""
		}
		return 200, `{"items":[{"full_name":"owner/radio","name":"radio","html_url":"https://github.com/owner/radio"}]}`
	})
	page, err := Community("radio", 2)
	if err != nil || len(page.Listings) != 1 || page.Listings[0].Repo != "owner/radio" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
}

// 查询和下载都无法直连时，更新只接受符合发布摘要的镜像文件。
func TestPluginMirrorRelease(t *testing.T) {
	archive := goodArchive(t, "")
	const asset = "https://github.com/owner/repo/releases/download/v2/plugin.zip"
	release := fmt.Sprintf(`{"tag_name":"v2","assets":[{"name":"plugin.zip","browser_download_url":%q,"digest":"sha256:%x"}]}`, asset, sha256.Sum256(archive))
	mockRoutes(t, "test-token", func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/search/repositories") && r.URL.Host != "api.github.com" {
			return 200, `{"items":[{"full_name":"owner/repo","name":"repo","html_url":"https://github.com/owner/repo","private":false}]}`
		}
		switch r.URL.String() {
		case ghmirror.API[0] + githubAPI + "/repos/owner/repo/releases/latest":
			return 200, release
		case ghmirror.Files[0] + asset:
			return 200, "invalid zip"
		case ghmirror.Files[1] + asset:
			return 200, string(archive)
		}
		return 502, ""
	})
	rel, err := Latest("owner/repo")
	if err != nil || rel.Version != "v2" {
		t.Fatalf("latest = %+v, err = %v", rel, err)
	}
	p, err := FetchRelease(rel, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.Discard()
	rel.digest = fmt.Sprintf("sha256:%x", sha256.Sum256(nil))
	if _, err := FetchRelease(rel, t.TempDir()); err == nil {
		t.Fatal("accepted a valid zip with the wrong digest")
	}
}

// 镜像的错误页和指向其他仓库的下载地址都不能当作有效发布。
func TestPluginMirrorInvalidRelease(t *testing.T) {
	for name, body := range map[string]string{
		"html":  "<html>error</html>",
		"other": `{"tag_name":"v2","zipball_url":"https://api.github.com/repos/other/repo/zipball/v2"}`,
	} {
		t.Run(name, func(t *testing.T) {
			mockRoutes(t, "", func(r *http.Request) (int, string) {
				if r.URL.Host == "api.github.com" {
					return 502, ""
				}
				return 200, body
			})
			if _, err := Latest("owner/repo"); err == nil {
				t.Fatal("accepted invalid release")
			}
		})
	}
}

// 无发布版且直连不通时，从镜像找最新提交，源码包没有摘要，单一镜像不能擅自替换。
func TestPluginMirrorCommit(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	const raw = "https://github.com/owner/repo/archive/" + sha + ".zip"
	archive := string(goodArchive(t, "owner-repo-0123/"))
	for _, agree := range []bool{true, false} {
		t.Run(fmt.Sprintf("agree=%t", agree), func(t *testing.T) {
			mockRoutes(t, "", func(r *http.Request) (int, string) {
				switch r.URL.String() {
				case ghmirror.API[0] + githubAPI + "/repos/owner/repo/releases/latest":
					return 404, `{"message":"Not Found"}`
				case ghmirror.API[0] + githubAPI + "/repos/owner/repo/commits/HEAD":
					return 200, `{"sha":"` + sha + `"}`
				case ghmirror.Files[0] + raw:
					return 200, archive
				case ghmirror.Files[1] + raw:
					if agree {
						return 200, archive
					}
				}
				return 502, ""
			})
			p, err := Fetch("owner/repo", t.TempDir())
			if !agree {
				if err == nil {
					t.Fatal("accepted unverified archive")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer p.Discard()
			if p.Version != sha[:12] {
				t.Fatal(p.Version)
			}
		})
	}
}

// 未确认公开的仓库在有凭据时只向 GitHub 查询，避免把私有仓库名传给代理。
func TestPluginMirrorPrivate(t *testing.T) {
	mockRoutes(t, "test-token", func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/search/repositories") && !strings.Contains(r.URL.RawQuery, "private") {
			return 200, `{"items":[]}`
		}
		if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("unexpected route for private plugin")
		}
		return 403, ""
	})
	if _, err := Latest("private/repo"); err == nil {
		t.Fatal("expected authorization error")
	}
}

// 曾经只对文件头计时，断流后会耗尽全部线路的十分钟预算。
func TestPluginMirrorStallAfterHeader(t *testing.T) {
	archive := goodArchive(t, "")
	path := t.TempDir() + "/plugin.zip"
	synctest.Test(t, func(t *testing.T) {
		mockRoutes(t, "", nil)
		const asset = "https://github.com/owner/repo/releases/download/v2/plugin.zip"
		ghmirror.Downloads.Success(asset)
		installClient.Transport = pluginTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != asset {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(archive)))}, nil
			}
			reader, writer := io.Pipe()
			go func() {
				writer.Write(archive[:8])
				<-r.Context().Done()
				writer.CloseWithError(r.Context().Err())
			}()
			return &http.Response{StatusCode: 200, Body: reader}, nil
		})
		start := time.Now()
		err := download(&Release{url: asset, digest: fmt.Sprintf("sha256:%x", sha256.Sum256(archive))}, path)
		if err != nil || time.Since(start) != downloadIdle {
			t.Fatalf("fallback after %v: %v", time.Since(start), err)
		}
	})
}
