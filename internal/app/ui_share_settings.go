package app

import (
	"context"
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) onlineShareSettings(p palette, row settingsRow, block settingsBlock) {
	row(T("Share Service Address"), T("Your self-hosted HTTPS address. Local HTTP is allowed for localhost."), func() {
		ui.Column().Style(s.Width(320), s.MaxWidth(s.Percent(100)), s.Gap(6)).Children(func() {
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.settings.ShareServerURL in a *ui.Signal and pass it
			ui.TextInput(&a.settings.ShareServerURL).
				Placeholder("https://share.example.com").Key("share-server-url").
				Label(T("Share Service Address")).Style(s.FontSize(13))
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Button(T("Save Address")).Key("save-share-server").Clicked() {
				normalized, err := normalizeShareServerURL(a.settings.ShareServerURL)
				if err != nil {
					a.shareSettingsStatus = T("Enter a valid HTTPS share address")
					return
				}
				a.settings.ShareServerURL = normalized
				a.changed()
				a.shareSettingsStatus = T("Share address saved")
			}
		})
	})
	row(T("Share Service Token"), T("Stored in the operating system credential store, not settings.json."), func() {
		ui.Column().Style(s.Width(320), s.MaxWidth(s.Percent(100)), s.Gap(6)).Children(func() {
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.shareTokenDraft in a *ui.Signal and pass it
			ui.TextInput(&a.shareTokenDraft).
				Password(true).Key("share-service-token").
				Label(T("Share Service Token")).Style(s.FontSize(13)).Disabled(a.shareTokenSaving)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button(T("Save Token Securely")).Key("save-share-token").
					Disabled(a.shareTokenSaving || strings.TrimSpace(a.shareTokenDraft) == "" ||
						strings.TrimSpace(a.settings.ShareServerURL) == "").
					OnClick(func() {
						a.saveShareServiceToken()
					})
				ui.Button(T("Remove Saved Token")).Key("remove-share-token").
					Disabled(a.shareTokenSaving || strings.TrimSpace(a.settings.ShareServerURL) == "").
					OnClick(func() {
						a.removeShareServiceToken()
					})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.shareSettingsStatus != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.shareSettingsStatus).Style(s.FontSize(11.5), s.TextColor(p.muted), s.LineHeight(1.4))
			}
		})
	})
	block(T("My Shares"), func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Row().Style(s.MinHeight(36), s.Gap(8), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Shares on the configured service")).Style(s.FontSize(12.5), s.TextColor(p.muted))
				ui.Spacer()
				ui.Button(T("Refresh")).Key("refresh-shares").Disabled(a.shareListLoading).OnClick(func() {
					a.loadShareList()
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.shareListLoading {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Loading shares…")).Style(s.FontSize(12), s.TextColor(p.muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.shareListError != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.shareListError).Style(s.FontSize(12), s.TextColor(p.muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !a.shareListLoading && a.shareListError == "" && len(a.shareList) == 0 {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("No online shares yet")).Style(s.FontSize(12), s.TextColor(p.muted))
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, share := range a.shareList {
				item := share
				ui.Row().Key(item.ID).Style(s.MinHeight(42), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(item.Title).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
						detail := item.Artists
						if detail != "" {
							detail += " · "
						}
						detail += shareStatusLabel(item.Status)
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
					})
					// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
					if item.URL != "" && ui.Button(T("Copy Link")).Key("copy").Clicked() {
						if err := copyText(item.URL); err != nil {
							a.toast = T("Could not copy link")
						} else {
							a.toast = T("Link copied")
						}
					}
					// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
					if item.Status != "revoked" && item.Status != "expired" && ui.Button(T("Revoke")).Key("revoke").Clicked() {
						a.revokeShare(item.ID)
					}
				})
			}
		})
	})
}

func (a *app) saveShareServiceToken() {
	serverURL, token := a.settings.ShareServerURL, strings.TrimSpace(a.shareTokenDraft)
	key := shareTokenKey(serverURL)
	if key == "" || token == "" {
		a.shareSettingsStatus = T("Enter a valid share address and token")
		return
	}
	a.shareTokenSaving = true
	a.shareSettingsStatus = T("Saving token…")
	go func() {
		err := saveShareServiceToken(serverURL, token)
		a.post(func() {
			a.shareTokenSaving = false
			if err == nil {
				a.shareTokenTemp, a.shareTokenTempKey = "", ""
				a.shareTokenDraft = ""
				a.shareSettingsStatus = T("Token saved securely")
				return
			}
			if errors.Is(err, errors.ErrUnsupported) {
				a.shareTokenTemp, a.shareTokenTempKey = token, key
				a.shareTokenDraft = ""
				a.shareSettingsStatus = T("Credential store unavailable; token is kept for this session only")
				return
			}
			a.shareSettingsStatus = Tf("Could not save token: %s", err)
		})
	}()
}

func (a *app) removeShareServiceToken() {
	key := shareTokenKey(a.settings.ShareServerURL)
	if key == "" {
		a.shareSettingsStatus = T("Enter a valid share address")
		return
	}
	a.shareTokenSaving = true
	go func() {
		err := deleteShareServiceSecret(key)
		a.post(func() {
			a.shareTokenSaving = false
			if err != nil {
				a.shareSettingsStatus = Tf("Could not remove token: %s", err)
				return
			}
			if a.shareTokenTempKey == key {
				a.shareTokenTemp, a.shareTokenTempKey = "", ""
			}
			a.shareSettingsStatus = T("Saved token removed")
		})
	}()
}

func (a *app) loadShareList() {
	if a.shareListLoading {
		return
	}
	a.shareListLoading, a.shareListError = true, ""
	serverURL := a.settings.ShareServerURL
	client, clientErr := a.shareClientForSettings()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := clientErr
		var shares []shareListItem
		if err == nil {
			shares, err = client.list(ctx)
		}
		a.post(func() {
			a.shareListLoading = false
			if a.settings.ShareServerURL != serverURL {
				return
			}
			if err != nil {
				a.shareListError = T("Could not load shares") + ": " + err.Error()
				return
			}
			if normalize, normalizeErr := normalizeShareServerURL(serverURL); normalizeErr != nil || normalize != a.settings.ShareServerURL {
				return
			}
			a.shareList = shares
		})
	}()
}

func (a *app) revokeShare(id string) {
	if id == "" {
		return
	}
	client, clientErr := a.shareClientForSettings()
	serverURL := a.settings.ShareServerURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := clientErr
		if err == nil {
			err = client.revoke(ctx, id)
		}
		a.post(func() {
			if a.settings.ShareServerURL != serverURL {
				return
			}
			if err != nil {
				a.shareListError = T("Could not revoke share") + ": " + err.Error()
				return
			}
			a.loadShareList()
		})
	}()
}

func shareStatusLabel(status string) string {
	switch status {
	case "awaiting_upload":
		return T("Waiting for audio")
	case "uploading":
		return T("Uploading")
	case "processing":
		return T("Preparing")
	case "ready":
		return T("Available")
	case "failed":
		return T("Failed")
	case "expired":
		return T("Expired")
	case "revoked":
		return T("Revoked")
	default:
		return status
	}
}
