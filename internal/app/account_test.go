package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// Clicking the account row drops its menu, which takes the focus so the
// arrows walk its items, and Escape or a second click puts it away.
func TestAccountMenu(t *testing.T) {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "小明"}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if err := tt.Click("小明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.accountOpen.Peek() || !tt.HasText("Sign Out") {
		t.Fatalf("menu not open: %v", a.accountOpen.Peek())
	}
	if !tt.Focused("Settings…") {
		t.Fatal("the first item has no focus")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("Sign Out") {
		t.Fatal("Down did not move to signing out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.accountOpen.Peek() {
		t.Fatal("Escape left the menu open")
	}

	tt.Click("小明")
	tt.Frame()
	tt.Click("小明")
	tt.Frame()
	if a.accountOpen.Peek() {
		t.Fatal("a second click left the menu open")
	}
}

// 启动时账号请求失败、歌单却能加载时，不能误报退出；两处重试入口都应重新查询并恢复账号。
func TestAccountCheckRetry(t *testing.T) {
	for _, button := range []string{"Retry", "Recheck account"} {
		t.Run(button, func(t *testing.T) {
			a := newTestApp()
			ch := posts(a)
			a.accountAsked = false
			f := fake(a)
			f.account = func() (*music.Account, error) { return nil, os.ErrDeadlineExceeded }
			f.playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "saved", Name: "通勤"}}, nil }
			tt := pluginsView(a, 760)
			tt.Frame()
			runPost(t, ch)
			settled(tt)
			if a.signedOut() || !a.accountUnknown() || a.signIn.open.Peek() || a.accountBusy {
				t.Fatal("failed account lookup was treated as sign-out or retried during rendering")
			}
			a.loadMine(a.library)
			until(t, ch, func() bool { return len(a.saved) == 1 })
			settled(tt)
			if a.signedOut() || a.health.failure.operation != "Account" {
				t.Fatal("playlist success changed the unresolved account state")
			}
			if dir := os.Getenv("MM_FRAMES"); dir != "" && button == "Retry" {
				saveFrame(t, dir, "account-retry.png", tt.Image())
			}
			f.account = func() (*music.Account, error) { return &music.Account{ID: "1", Name: "小明"}, nil }
			if button == "Recheck account" {
				a.open(route{page: pageHome})
				settled(tt)
			}
			if err := tt.Click(button); err != nil {
				t.Fatal(err)
			}
			until(t, ch, func() bool { return a.account != nil })
			settled(tt)
			if a.account.ID != "1" || a.accountUnknown() || !a.health.failure.at.IsZero() || !tt.HasText("小明") {
				t.Fatal("retry did not restore the account and clear its failure")
			}
		})
	}
}

// 暂时查不到账号要保留已知身份；插件明确返回空账号后才切换到未登录。
func TestAccountCheckKeepsKnownListener(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	known := &music.Account{ID: "known"}
	a.account = known
	fake(a).account = func() (*music.Account, error) { return nil, os.ErrDeadlineExceeded }
	a.loadAccount(a.library)
	runPost(t, ch)
	if a.account != known || a.signedOut() || a.signIn.open.Peek() {
		t.Fatal("lookup failure discarded the known account")
	}
	fake(a).account = func() (*music.Account, error) { return nil, nil }
	a.loadAccount(a.library)
	runPost(t, ch)
	if !a.signedOut() || a.account != nil || !a.health.failure.at.IsZero() {
		t.Fatal("confirmed sign-out was ignored")
	}
}

// 插件可能把登录过期报为普通错误，手动登录仍应可用，并清除上次账号查询失败的提示。
func TestAccountCheckManualSignIn(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.accountAsked = false
	fake(a).account = func() (*music.Account, error) { return nil, os.ErrDeadlineExceeded }
	fake(a).signIn = func() (*music.Account, error) { return &music.Account{ID: "new", Name: "小明"}, nil }
	tt := pluginsView(a, 760)
	tt.Frame()
	runPost(t, ch)
	settled(tt)
	clickShortcut(t, tt, "Manage fake")
	if err := tt.Click("Sign in manually"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("Sign In"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.account != nil })
	if a.account.ID != "new" || a.accountUnknown() || !a.health.failure.at.IsZero() {
		t.Fatal("manual sign-in left a stale failure")
	}
}

// My Page in the account menu opens the listener's own page at the source,
// and loads it anew each time, as what they follow changes on other pages.
func TestAccountMyPage(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1", Name: "小明", Page: "user:1"}
	asked := make(chan string, 4)
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Title: "小明", ImageURL: "https://example.com/a.jpg", Description: "3 关注 · 5 粉丝\n你好",
			Sections: []music.Section{{Title: "创建的歌单", Empty: "暂无公开歌单"}}}, nil
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	tt.Click("小明")
	tt.Frame()
	if !tt.Focused("My Page") {
		t.Fatal("My Page isn't first in the menu")
	}
	if err := tt.Click("My Page"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if want := (route{page: pageBrowse, id: "user:1", src: "fake"}); a.route != want || a.accountOpen.Peek() {
		t.Fatalf("route %+v, menu open %v", a.route, a.accountOpen.Peek())
	}
	if got := wait(t, asked, "the page"); got != "user:1" {
		t.Fatalf("asked for %q", got)
	}
	runPost(t, ch)
	tt.Frame()

	a.open(route{page: pageHome})
	tt.Frame()
	tt.Click("小明")
	tt.Frame()
	tt.Click("My Page")
	wait(t, asked, "the page again")
}

// 账号菜单已迁到顶栏，截全窗才能检查浮层与下方内容的对比。
func TestAccountMenuFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		a.account = &music.Account{ID: "1", Name: "小明"}
		tt := ui.NewTester(a.view, 1000, 600)
		tt.SetDark(dark)
		settled(tt)
		if err := tt.Click("小明"); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		name := "account-light.png"
		if dark {
			name = "account-dark.png"
		}
		saveFrame(t, dir, name, tt.Image())
	}
}
