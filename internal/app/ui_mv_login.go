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
	open    *ui.Signal[bool]
	rev     *ui.Signal[int]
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

// 登录表单在当前设置分类内展开，避免同时出现弹窗。
func (a *app) openMVLoginInline() {
	a.mvLogin.inline = true
	a.beginMVLogin()
}

func (a *app) beginMVLogin() {
	d := &a.mvLogin
	ensureSignal(&d.open).Set(true)
	d.busy, d.err, d.cookie = false, "", ""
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
				a.mvID = account.MID
				a.deviceChanged()
				a.mvLogin.account = account.Name
				bump(a.settingsRev)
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
	defer bump(d.rev)
	d.qrCode, d.status, d.err, d.busy = nil, T("Getting a QR code…"), "", true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		login, err := mvLoginQRCode(ctx)
		a.post(func() {
			a.endRefresh("mv-qr")
			if epoch != d.epoch || !ensureSignal(&d.open).Get() {
				return
			}
			defer bump(d.rev)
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
					if epoch == d.epoch && ensureSignal(&d.open).Get() {
						d.status = T("Couldn't check the QR code.")
						bump(d.rev)
					}
				})
				return
			}
			done := result.State == mv.QRExpired || result.State == mv.QRDone
			a.post(func() {
				if epoch != d.epoch || !ensureSignal(&d.open).Get() {
					return
				}
				defer bump(d.rev)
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
	defer bump(d.rev)
	cookie = mv.NormalizeCookie(cookie)
	if cookie == "" {
		d.err = T("Enter a Bilibili cookie.")
		return
	}
	// 关闭后重新登录时，较早发出的校验不能覆盖新账号。
	d.epoch++
	epoch := d.epoch
	if d.cancel != nil {
		d.cancel()
	}
	d.busy, d.err, d.status = true, "", T("Checking the account…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client := mv.NewClient()
		client.Cookie = cookie
		account, err := client.Account(ctx)
		a.post(func() {
			if epoch != d.epoch || !ensureSignal(&d.open).Peek() {
				return
			}
			d.busy = false
			if err != nil {
				d.err = T("That Bilibili cookie is not signed in.")
				bump(d.rev)
				return
			}
			a.saveMVLogin(cookie, account)
		})
	}()
}

func (a *app) saveMVLogin(cookie string, account mv.Account) {
	a.mvCredential = cookie
	a.mvAccount = account.Name
	a.mvID = account.MID
	a.deviceChanged()
	if a.settings.MVSyncSignedOut {
		a.settings.MVSyncSignedOut = false
		a.settings.save()
	}
	a.mvFromPlugin = false
	ensureSignal(&a.mvLogin.open).Set(false)
	bump(a.settingsRev)
	// 自己登录过一次，就不再记住「使用插件登录」。
	if a.settings.MVUsePluginLogin {
		a.settings.MVUsePluginLogin = false
		a.settings.save()
	}
	if err := credential.Set(mv.CookieTarget, cookie); err != nil {
		a.say(T("Signed in for this session only."))
	} else if account.Name != "" {
		a.say(Tf("Signed in as %s", account.Name))
	}
	a.closeMV()
}

func (a *app) mvSignOutLabel() string {
	if a.mvFromPlugin {
		return T("Stop using plugin login")
	}
	return T("Sign Out")
}

func (a *app) signOutMV() {
	a.mvID = 0
	a.settings.MVSyncSignedOut = true
	a.settings.save()
	if a.mvLogin.cancel != nil {
		a.mvLogin.cancel()
	}
	open := ensureSignal(&a.mvLogin.open)
	open.Set(false)
	a.mvLogin = mvLoginState{open: open, epoch: a.mvLogin.epoch + 1}
	defer bump(a.settingsRev)
	if a.mvFromPlugin {
		// 插件的数据不归 MV 管，只停止复用；记得的选择也一并清掉，
		// 否则下次启动又会自动读回来。
		a.mvCredential, a.mvAccount, a.mvFromPlugin = "", "", false
		a.mvPluginAvailable = true // 再次选择时会重新核对插件的登录状态。
		a.settings.MVUsePluginLogin = false
		a.settings.save()
		a.closeMV()
		a.say(T("Stopped using the plugin's Bilibili sign-in."))
		return
	}
	a.mvCredential, a.mvAccount = "", ""
	err := credential.Remove(mv.CookieTarget)
	a.closeMV()
	if err != nil {
		a.say(T("Signed out for this session; the saved login could not be removed."))
	} else {
		a.say(T("Signed out of Bilibili."))
	}
}

func (a *app) mvLoginDialog() {
	// 内联模式由设置页绘制，主窗口不再弹一份。
	if a.mvLogin.inline {
		return
	}
	p := a.pal
	d := &a.mvLogin
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(420), s.Padding(20), s.Radius(18), s.Gap(12),
			s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)})).Style(s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		panel.Children(func() {
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Text(T("Bilibili Account")).Style(s.FontSize(17), s.FontWeight(700))
				a.mvLoginBody(p, T("Close"), func() { ensureSignal(&d.open).Set(false) })
			})
		})
	})

}

// mvLoginBody 是登录内容，主窗口弹窗和设置页内联共用同一份状态。
func (a *app) mvLoginBody(p palette, closeLabel string, close func()) {
	d := &a.mvLogin
	if a.mvCredential != "" {
		if a.mvAccount != "" {
			ui.Text(Tf("Signed in as %s", a.mvAccount)).Style(s.FontSize(13), s.TextColor(p.muted))
		} else {
			ui.Text(T("Bilibili signed in.")).Style(s.FontSize(13), s.TextColor(p.muted))
		}
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			pillButton(nil, a.mvSignOutLabel(), p.hover.Over(p.bg), p.text).Key("mv-login-out").OnClick(func() {
				a.signOutMV()
			})
			pillButton(nil, closeLabel, p.hover.Over(p.bg), p.text).Key("mv-login-close").OnClick(func() {
				close()
			})
		})
		return
	}
	ui.DynamicOn(ensureSignal(&d.rev).Get, func(int) {
		if d.err != "" {
			ui.Text(d.err).Style(s.FontSize(12), s.TextColor(p.muted))
		} else if d.status != "" {
			ui.Text(d.status).Style(s.FontSize(12), s.TextColor(p.muted))
		}
		if code := d.qrCode; code != nil {
			ui.Row().Style(s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Width(192), s.Height(192), s.Radius(12), s.Background(s.Hex("#ffffff"))).
					Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 12) })
			})
		}
	})
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		pillButtonWith(7, func() { refreshIcon(14, a.refreshing("mv-qr")) }, T("Refresh QR"), p.hover.Over(p.bg), p.text).Key("mv-login-refresh").Disabled(a.refreshing("mv-qr")).OnClick(func() {
			if a.beginRefresh("mv-qr") {
				a.startMVQR()
			}
		})
	})
	ui.Box().Style(s.Height(1), s.Background(p.hairline))
	input := draftInput(&d.cookie)
	input.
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
