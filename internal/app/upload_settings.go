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
	id        string
	name      string
	loginURL  string
	manageURL string
}

var uploadPlatforms = []uploadPlatform{
	{id: "bilibili", name: "Bilibili", loginURL: "https://passport.bilibili.com/login", manageURL: upload.BilibiliManageURL},
	{id: "douyin", name: "Douyin", loginURL: "https://creator.douyin.com/", manageURL: upload.DouyinManageURL},
}

// uploadAccount 是一个平台的检查状态，只在主线程读写。
type uploadAccount struct {
	checking bool
	message  string
}

// uploadSignedInFunc 可被 UI 测试替换，避免无窗口的测试里去开 WebView。
var uploadSignedInFunc = checkUploadSignedIn

// checkUploadSignedIn 用一个隐藏窗口读一次平台登录态；不显示、不抢焦点。
// MYGO_UPLOAD_HEADFUL 打开时窗口可见，方便排查登录态判断为什么不对。
func checkUploadSignedIn(platform string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{
		Hidden: !uploadHeadful(), Width: 1180, Height: 900, UseContentSize: true,
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff, Untrusted: true},
	})
	if w == nil {
		return false, upload.ErrWindowClosed
	}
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
	bump(a.settingsRev)
	go func() {
		signedIn, err := uploadSignedInFunc(platform)
		a.post(func() {
			defer bump(a.settingsRev)
			acc.checking = false
			if err != nil {
				log.Printf("upload: checking %s sign-in: %v", platform, err)
				acc.message = T("Could not check. Try again later.")
				return
			}
			a.setUploadSignedIn(platform, signedIn)
		})
	}()
}

func (a *app) setUploadSignedIn(platform string, signedIn bool) {
	a.uploadAccount(platform).message = ""
	if previous, known := a.settings.UploadSignedIn[platform]; known && previous == signedIn {
		return
	}
	if a.settings.UploadSignedIn == nil {
		a.settings.UploadSignedIn = map[string]bool{}
	}
	a.settings.UploadSignedIn[platform] = signedIn
	a.changed()
}

// openUploadSignIn 打开可见的登录取码页；投稿窗口与它共用同一份浏览器配置，
// 所以扫码完成后隐藏窗口也能直接用这份登录态。
func (a *app) openUploadSignIn(p uploadPlatform) {
	defer bump(a.settingsRev)
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:  Tf("Sign in to %s", T(p.name)),
		Page:   mygo.PageOptions{Untrusted: true, BackgroundThrottling: webViewThrottling()},
		URL:    p.loginURL,
		Width:  480,
		Height: 680,
		Parent: a.win,
	})
	if win == nil {
		a.uploadAccount(p.id).message = T("Could not open the sign-in page")
		return
	}
	// 关掉登录页后再检查一次，省得用户回到设置里手动点。
	win.OnClosed(func() {
		a.post(func() { a.checkUploadAccount(p.id) })
	})
	a.uploadAccount(p.id).message = T("Sign in, then close the window")
}

func (a *app) openUploadSettings() {
	a.endShortcutRecording()
	a.shortcutEdit.confirm = false
	a.settingsPage, a.settingsQuery = "upload", ""
	a.openSettings()
}

// 和投稿窗口共用账号，避免系统浏览器打开另一个账号导致用户核对错稿件。
func (a *app) openCreatorPage(p uploadPlatform, url string) {
	if mygo.NewWindow(mygo.WindowOptions{
		Title: Tf("%s Creator Center", T(p.name)), URL: url, Width: 1180, Height: 900,
		Page: mygo.PageOptions{Untrusted: true, BackgroundThrottling: webViewThrottling()},
	}) == nil {
		a.say(T("Could not open Creator Center"))
	}
}

func (a *app) uploadSettings(p palette, row settingsRow, block settingsBlock) {
	settingsHeading(block, T("Upload Accounts"), iconSettings)
	for _, platform := range uploadPlatforms {
		acc := a.uploadAccount(platform.id)
		row(Tf("%s publishing account", T(platform.name)), a.uploadAccountStatus(platform.id, acc), func() {
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				actionButton(T("Check")).Key("upload-check-" + platform.id).Disabled(acc.checking).OnClick(func() {
					a.checkUploadAccount(platform.id)
				})
				actionButton(T("Open Sign-in Page")).Key("upload-signin-" + platform.id).OnClick(func() {
					a.openUploadSignIn(platform)
				})
				actionButton(T("Creator Center")).Key("upload-creator-" + platform.id).OnClick(func() {
					a.openCreatorPage(platform, platform.manageURL)
				})
			})
		})
	}
	settingsHeading(block, T("Publishing"), iconQueue)
	row(T("Show upload window"), T("Watch the platform page during submission. It closes when the attempt ends."), func() {
		switchSetting(&a.settings.UploadShowWindow, "", a.changed).Label(T("Show upload window")).Key("upload-visible")
	})
	for _, platform := range uploadPlatforms {
		title := Tf("%s Post", T(platform.name))
		settingsHeading(block, title, iconSparkles)
		block(title+" "+T("Title")+" "+T("Description")+" "+T("Tags"), func() {
			preset := a.uploadPreset(platform.id)
			ui.Column().Key("preset-"+platform.id).Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Stretch)).Children(func() {
				ui.Text(T("Use {song} and {artist} for the current song and artist.")).Style(s.FontSize(12), s.TextColor(p.muted))
				for _, field := range []struct {
					key, label, hint string
					value            *string
				}{
					{"title", T("Title"), "{artist} - {song}", &preset.Title},
					{"desc", T("Description"), T("Optional · supports multiple lines"), &preset.Description},
					{"tags", T("Tags"), T("Separate tags with commas. Douyin writes them as #topics."), &preset.Tags},
				} {
					ui.Row().Style(s.Align(s.Start), s.Gap(8)).Children(func() {
						ui.Text(field.label).Style(s.Width(76), s.FontSize(13), s.Margin(6, 0, 0, 0))
						key := "upload-" + field.key + "-" + platform.id
						value := ui.NewSignal(*field.value)
						// 输入过程中保留焦点和光标，预览独立刷新，避免每个字都重建设置页。
						save := func() {
							*field.value = value.Peek()
							if err := a.settings.save(); err != nil {
								a.say(T("Could not save display preferences"))
							}
							bump(a.exportRev)
						}
						if field.key == "desc" {
							ui.TextArea(value).Placeholder(field.hint).Key(key).Label(field.label).Style(s.FontSize(13), s.MinWidth(0), s.Grow(1), s.Height(74)).OnChange(save)
						} else {
							ui.TextInput(value).Placeholder(field.hint).Key(key).Label(field.label).Style(s.FontSize(13), s.MinWidth(0), s.Grow(1)).OnChange(save)
						}
					})
				}
			})
		})
	}
}
