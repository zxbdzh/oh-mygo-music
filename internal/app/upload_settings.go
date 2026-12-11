package app

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/upload"
)

// uploadPlatform 是导出面板能勾选的投稿平台，顺序即界面顺序。
type uploadPlatform struct {
	id       string
	name     string
	loginURL string
}

var uploadPlatforms = []uploadPlatform{
	{id: "bilibili", name: "Bilibili", loginURL: "https://passport.bilibili.com/login"},
	{id: "douyin", name: "Douyin", loginURL: "https://creator.douyin.com/"},
}

// uploadAccount 是一个平台的检查状态，只在主线程读写。
type uploadAccount struct {
	checking bool
	message  string
}

// uploadSignedInFunc 可被 UI 测试替换，避免无窗口的测试里去开 WebView。
var uploadSignedInFunc = checkUploadSignedIn

// checkUploadSignedIn 用一个隐藏窗口读一次平台登录态；不显示、不抢焦点。
func checkUploadSignedIn(platform string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{
		Hidden: true, Width: 1180, Height: 900, UseContentSize: true,
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
	defer w.Destroy()
	if platform == "douyin" {
		return upload.DouyinSignedIn(ctx, w)
	}
	return upload.BilibiliSignedIn(ctx, w)
}

func (a *app) uploadAccount(platform string) *uploadAccount {
	if a.uploadAccounts == nil {
		a.uploadAccounts = map[string]*uploadAccount{}
	}
	acc := a.uploadAccounts[platform]
	if acc == nil {
		acc = &uploadAccount{}
		a.uploadAccounts[platform] = acc
	}
	return acc
}

// uploadAccountStatus 是设置页那行说明：检查中、已登录、未登录，或还没检查过。
func (a *app) uploadAccountStatus(platform string, acc *uploadAccount) string {
	if acc.checking {
		return T("Checking whether you are signed in…")
	}
	if acc.message != "" {
		return acc.message
	}
	if a.settings.UploadSignedIn[platform] {
		return T("Signed in")
	}
	if _, ok := a.settings.UploadSignedIn[platform]; ok {
		return T("Not signed in")
	}
	return T("Not checked yet")
}

// checkUploadAccount 在后台确认一次登录态，结果写回设置页和 settings.json。
func (a *app) checkUploadAccount(platform string) {
	acc := a.uploadAccount(platform)
	if acc.checking {
		return
	}
	acc.checking, acc.message = true, ""
	go func() {
		signedIn, err := uploadSignedInFunc(platform)
		a.post(func() {
			acc.checking = false
			if err != nil {
				log.Printf("upload: checking %s sign-in: %v", platform, err)
				acc.message = T("Could not check. Try again later.")
				return
			}
			if a.settings.UploadSignedIn == nil {
				a.settings.UploadSignedIn = map[string]bool{}
			}
			a.settings.UploadSignedIn[platform] = signedIn
			acc.message = ""
			a.changed()
		})
	}()
}

// openUploadSignIn 打开可见的登录取码页；投稿窗口与它共用同一份浏览器配置，
// 所以扫码完成后隐藏窗口也能直接用这份登录态。
func (a *app) openUploadSignIn(p uploadPlatform) {
	over := a.win
	if a.settingsWin != nil {
		over = a.settingsWin
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:  Tf("Sign in to %s", p.name),
		URL:    p.loginURL,
		Width:  480,
		Height: 680,
		Parent: over,
	})
	// 关掉登录页后再检查一次，省得用户回到设置里手动点。
	win.OnClosed(func() {
		a.post(func() { a.checkUploadAccount(p.id) })
	})
	a.uploadAccount(p.id).message = T("Sign in, then close the window")
}

// uploadSettings 是设置页的「账号与上传」：两个平台的登录状态、登录入口，
// 以及公开投稿前是否还要确认一次。
func (a *app) uploadSettings(p palette, row settingsRow, block settingsBlock) {
	block(T("Upload Accounts"), func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, platform := range uploadPlatforms {
			platform := platform
			acc := a.uploadAccount(platform.id)
			row(T(platform.name), a.uploadAccountStatus(platform.id, acc), func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Button(T("Check")).Key("upload-check-" + platform.id).Disabled(acc.checking).OnClick(func() {
						a.checkUploadAccount(platform.id)
					})
					ui.Button(T("Open Sign-in Page")).Key("upload-signin-" + platform.id).OnClick(func() {
						a.openUploadSignIn(platform)
					})
				})
			})
		}
	})
	row(T("Ask Before Publishing Publicly"),
		T("Uploads are public by default. With this on, ask once before the first public upload."),
		func() {
			ask := !a.settings.UploadSkipPublicConfirm
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep ask in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&ask).Key("upload-ask-public").Label(T("Ask Before Publishing Publicly")).Changed() {
				a.settings.UploadSkipPublicConfirm = !ask
				a.changed()
			}
		})
}
