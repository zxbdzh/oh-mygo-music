package app

import (
	"testing"

	"mygo-music/internal/music"
)

// 综合分区的补查迟到落地时，登录与配置错误只留在该分类里：按发起时判定，
// 不弹登录框、不打开插件页，也不带走已经离开综合的当前页。
func TestSearchOverviewLateSignInAndSetupStayLocal(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		want     string
		category string
	}{
		{"sign in", music.ErrSignIn, T("Sign in required"), "sign-in"},
		{"setup", music.ErrSetup, T("Setup required"), "setup"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			ch := posts(a)
			fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
				return nil, tc.err
			}

			// 在综合页按真实分类发起补查。
			overview := route{page: pageSearch, src: "fake", query: "夜航", kind: music.SearchTracks, id: searchOverviewID}
			a.route = overview
			r := overview
			r.id = ""
			a.loadSearch(r, false)
			d := a.library.searches[r]
			if d == nil {
				t.Fatal("综合分区没有发起补查")
			}

			// 答案回来之前已经离开综合页，回到真实分类。
			a.route = r
			runPost(t, ch)

			if d.page.err != tc.want {
				t.Fatalf("该分类的错误是 %q，应是 %q", d.page.err, tc.want)
			}
			if a.library.askedSignIn || a.library.askedSetup {
				t.Fatalf("迟到的错误标记了 asked：signIn=%v setup=%v", a.library.askedSignIn, a.library.askedSetup)
			}
			if ensureSignal(&a.signIn.open).Peek() {
				t.Fatal("迟到的错误弹出了登录框")
			}
			if a.route != r {
				t.Fatalf("当前页被带到了 %+v，应留在 %+v", a.route, r)
			}
			if got := a.library.health.failure.category; got != tc.category {
				t.Fatalf("健康记录是 %q，应记下 %q", got, tc.category)
			}
		})
	}
}
