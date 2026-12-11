package app

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"mygo-music/internal/credential"
	"mygo-music/internal/mv"
)

type mvLoginState struct {
	open    bool
	inline  bool // 设置页内联展开，不再占用主窗口的弹窗
	busy    bool
	status  string
	err     string
	cookie  string
	account string
	qrCode  *qr.Code
	epoch   uint64
	cancel  context.CancelFunc
}

func (a *app) openMVLogin() {
	a.mvLogin.inline = false
	a.beginMVLogin()
}

// openMVLoginInline 在设置页展开登录内容；设置是独立窗口，主窗口的弹窗在那里看不到。
func (a *app) openMVLoginInline() {
	a.mvLogin.inline = true
	a.beginMVLogin()
}

func (a *app) beginMVLogin() {
	d := &a.mvLogin
	d.open, d.busy, d.err, d.cookie = true, false, "", ""
	if a.mvCredential != "" {
		d.account = a.mvAccount
		if d.account == "" {
			a.refreshMVAccount()
		}
		return
	}
	a.startMVQR()
}

// mvLoginQRCode 是二维码生成的测试替换点。
var mvLoginQRCode = func(ctx context.Context) (*mv.LoginQR, error) {
	return mv.NewClient().LoginQRCode(ctx)
}

// refreshMVAccount 只用来把已保存的 Cookie 换成显示名；失败不影响播放。
func (a *app) refreshMVAccount() {
	cookie := a.mvCredential
	if cookie == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		client := mv.NewClient()
		client.Cookie = cookie
		account, err := client.Account(ctx)
		if err != nil {
			return
		}
		a.post(func() {
			if a.mvCredential == cookie {
				a.mvAccount = account.Name
				a.mvLogin.account = account.Name
			}
		})
	}()
}

func (a *app) startMVQR() {
	d := &a.mvLogin
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.epoch++
	epoch := d.epoch
	d.qrCode, d.status, d.err, d.busy = nil, T("Getting a QR code…"), "", true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		login, err := mvLoginQRCode(ctx)
		a.post(func() {
			if epoch != d.epoch || !d.open {
				return
			}
			d.busy = false
			if err != nil {
				d.err = T("Couldn't get a QR code.")
				return
			}
			code, err := qr.Encode(login.URL, qr.M)
			if err != nil {
				d.err = T("Couldn't get a QR code.")
				return
			}
			d.qrCode = code
			d.status = T("Scan with Bilibili.")
			a.pollMVQR(epoch, login.Key)
		})
	}()
}

func (a *app) pollMVQR(epoch uint64, key string) {
	d := &a.mvLogin
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			pollCtx, pollCancel := context.WithTimeout(ctx, 20*time.Second)
			result, err := mv.NewClient().PollLoginQRCode(pollCtx, key)
			pollCancel()
			if err != nil {
				a.post(func() {
					if epoch == d.epoch && d.open {
						d.status = T("Couldn't check the QR code.")
					}
				})
				return
			}
			done := result.State == mv.QRExpired || result.State == mv.QRDone
			a.post(func() {
				if epoch != d.epoch || !d.open {
					return
				}
				switch result.State {
				case mv.QRWaiting:
					d.status = T("Waiting for you to scan…")
				case mv.QRScanned:
					d.status = T("Scanned. Confirm in Bilibili.")
				case mv.QRExpired:
					d.status = T("QR code expired.")
				case mv.QRDone:
					a.finishMVLogin(result.Cookie)
				}
			})
			if done {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (a *app) finishMVLogin(cookie string) {
	d := &a.mvLogin
	cookie = mv.NormalizeCookie(cookie)
	if cookie == "" {
		d.err = T("Enter a Bilibili cookie.")
		return
	}
	d.busy, d.err, d.status = true, "", T("Checking the account…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client := mv.NewClient()
		client.Cookie = cookie
		account, err := client.Account(ctx)
		a.post(func() {
			if !d.open {
				return
			}
			d.busy = false
			if err != nil {
				d.err = T("That Bilibili cookie is not signed in.")
				return
			}
			a.saveMVLogin(cookie, account)
		})
	}()
}

func (a *app) saveMVLogin(cookie string, account mv.Account) {
	a.mvCredential = cookie
	a.mvAccount = account.Name
	a.mvFromPlugin = false
	a.mvLogin.open = false
	// 自己登录过一次，就不再记住「使用插件登录」。
	if a.settings.MVUsePluginLogin {
		a.settings.MVUsePluginLogin = false
		a.settings.save()
	}
	if err := credential.Set(mv.CookieTarget, cookie); err != nil {
		a.toast = T("Signed in for this session only.")
	} else if account.Name != "" {
		a.toast = Tf("Signed in as %s", account.Name)
	}
	a.closeMV()
}

func (a *app) signOutMV() {
	if a.mvLogin.cancel != nil {
		a.mvLogin.cancel()
	}
	a.mvLogin = mvLoginState{}
	if a.mvFromPlugin {
		// 插件的数据不归 MV 管，只停止复用；记得的选择也一并清掉，
		// 否则下次启动又会自动读回来。
		a.mvCredential, a.mvAccount, a.mvFromPlugin = "", "", false
		a.settings.MVUsePluginLogin = false
		a.settings.save()
		a.closeMV()
		a.toast = T("Stopped using the plugin's Bilibili sign-in.")
		return
	}
	a.mvCredential, a.mvAccount = "", ""
	err := credential.Remove(mv.CookieTarget)
	a.closeMV()
	if err != nil {
		a.toast = T("Signed out for this session; the saved login could not be removed.")
	} else {
		a.toast = T("Signed out of Bilibili.")
	}
}

func (a *app) mvLoginDialog() {
	// 内联模式由设置页绘制，主窗口不再弹一份。
	if a.mvLogin.inline {
		return
	}
	p := a.pal
	d := &a.mvLogin
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(s.Width(420)).Padding(20).Radius(18).Gap(12).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		panel.Children(func() {
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Text(T("Bilibili Account")).Style(s.FontSize(17), s.FontWeight(700))
				a.mvLoginBody(p, T("Close"), func() { d.open = false })
			})
		})
	}).Key("mv-login")

}

// mvLoginBody 是登录内容，主窗口弹窗和设置页内联共用同一份状态。
func (a *app) mvLoginBody(p palette, closeLabel string, close func()) {
	c := ui.Current()
	d := &a.mvLogin
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.mvCredential != "" {
		if a.mvAccount != "" {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Signed in as %s", a.mvAccount)).Style(s.FontSize(13), s.TextColor(p.muted))
		} else {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Bilibili signed in.")).Style(s.FontSize(13), s.TextColor(p.muted))
		}
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Sign Out"), p.hover.Over(p.bg), p.text).Key("mv-login-out").OnClick(func() {
				a.signOutMV()
			})
			pillButton(nil, closeLabel, p.hover.Over(p.bg), p.text).Key("mv-login-close").OnClick(func() {
				close()
			})
		})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d.err != "" {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(d.err).Style(s.FontSize(12), s.TextColor(p.muted))
	} else if d.status != "" {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(d.status).Style(s.FontSize(12), s.TextColor(p.muted))
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if code := d.qrCode; code != nil {
		ui.Row().Style(s.Justify(s.Center)).Children(func() {
			ui.Box().Style(s.Width(192), s.Height(192), s.Radius(12), s.Background(s.Hex("#ffffff"))).
				Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 12) })
		})
	}
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		pillButton(nil, T("Refresh QR"), p.hover.Over(p.bg), p.text).Key("mv-login-refresh").OnClick(func() {
			a.startMVQR()
		})
	})
	// TODO(mygo 1.0): .Background(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(1), s.Background(p.hairline))
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.cookie in a *ui.Signal and pass it
	input := ui.TextInput(&d.cookie).
		Password(true).Placeholder(T("SESSDATA=...")).Key("mv-login-cookie").
		Label(T("Bilibili Cookie")).Style(s.FontSize(12))
	input.OnSubmit(func() {
		a.finishMVLogin(d.cookie)
	})
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		pillButton(nil, T("Use Cookie"), p.accent, p.onAccent).Key("mv-login-cookie-ok").OnClick(func() {
			a.finishMVLogin(d.cookie)
		})
		pillButton(nil, closeLabel, p.hover.Over(p.bg), p.text).Key("mv-login-cancel").OnClick(func() {
			if d.cancel != nil {
				d.cancel()
			}
			close()
		})
	})
}
