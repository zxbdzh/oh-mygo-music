package app

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo"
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

// uploadPreset 取出一个平台的投稿预设，第一次用时建一份空的。
func (a *app) uploadPreset(platform string) *uploadPreset {
	if a.settings.UploadPresets == nil {
		a.settings.UploadPresets = map[string]*uploadPreset{}
	}
	preset := a.settings.UploadPresets[platform]
	if preset == nil {
		preset = &uploadPreset{}
		a.settings.UploadPresets[platform] = preset
	}
	return preset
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
func (a *app) uploadSettings(c *ui.Context, p palette, row settingsRow, block settingsBlock) {
	settingsHeading(c, block, T("Upload Accounts"), iconSettings)
	block(T("Upload Accounts"), func() {
		for _, platform := range uploadPlatforms {
			platform := platform
			acc := a.uploadAccount(platform.id)
			row(T(platform.name), a.uploadAccountStatus(platform.id, acc), func() {
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key("upload-check-"+platform.id), T("Check")).Disabled(acc.checking).Clicked() {
						a.checkUploadAccount(platform.id)
					}
					if ui.Button(c.Key("upload-signin-"+platform.id), T("Open Sign-in Page")).Clicked() {
						a.openUploadSignIn(platform)
					}
				})
			})
		}
	})
	for _, platform := range uploadPlatforms {
		platform := platform
		preset := a.uploadPreset(platform.id)
		settingsHeading(c, block, Tf("%s Post", T(platform.name)), iconSparkles)
		block(Tf("%s Post", T(platform.name)), func() {
			row(T("Title"), T("Empty means \"artist - song\". {song} and {artist} are filled in."), func() {
				in := ui.TextInput(c.Key("upload-title-"+platform.id), &preset.Title).Label(T("Title")).FontSize(13)
				if in.Changed() {
					a.changed()
				}
			})
			row(T("Description"), T("What the post says. {song} and {artist} are filled in."), func() {
				in := ui.TextInput(c.Key("upload-desc-"+platform.id), &preset.Description).Label(T("Description")).FontSize(13)
				if in.Changed() {
					a.changed()
				}
			})
			row(T("Tags"), T("Separate tags with commas. Douyin writes them as #topics."), func() {
				in := ui.TextInput(c.Key("upload-tags-"+platform.id), &preset.Tags).Label(T("Tags")).FontSize(13)
				if in.Changed() {
					a.changed()
				}
			})
		})
	}
	row(T("Ask Before Publishing Publicly"),
		T("Uploads are public by default. With this on, ask once before the first public upload."),
		func() {
			ask := !a.settings.UploadSkipPublicConfirm
			if ui.Switch(c.Key("upload-ask-public"), &ask).Label(T("Ask Before Publishing Publicly")).Changed() {
				a.settings.UploadSkipPublicConfirm = !ask
				a.changed()
			}
		})
}
