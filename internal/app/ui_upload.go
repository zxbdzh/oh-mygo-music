package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/upload"
)

// 导出前确认和导出后补投共用预览。重试只预选失败项，成功和未核对的目标不能再选。
func (a *app) uploadAskDialog() {
	ask := a.uploadAsk
	if ask == nil {
		return
	}
	if ask.upload != nil && (ask.upload.task.removed || ask.upload.task.state == backgroundTaskRunning) {
		a.uploadAsk = nil
		return
	}
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown && a.uploadAsk == ask {
			a.uploadAsk = nil
		}
	})
	if ask.review != nil {
		a.uploadReviewDialog(ask, open)
		return
	}
	p := a.pal
	changed := ui.NewSignal(0)
	agree := ui.NewSignal(false)
	scroll := ui.NewScrollState()
	c := ui.Current()
	a.dialog(open, func(backdrop, panel ui.Element) {
		ui.Dynamic(func() {
			changed.Get()
			agreed := agree.Get()
			a.settingsRev.Get()
			sz := c.Size().Get()
			width, height := sz.Width, sz.Height
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.45)))
			panel.Style(s.Width(min(510, width-32)), s.Padding(18, 20), s.Gap(12), s.Radius(16), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.TextColor(p.text))
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(T("Review public posts")).Style(s.FontSize(18), s.FontWeight(700), s.Grow(1))
				actionButton(T("Publishing Settings")).Key("presets").Style(s.FontSize(12)).OnClick(func() {
					// 设置现已在主窗口内，离开预览即撤销本次公开确认。
					open.Set(false)
					a.uploadAsk = nil
					a.openUploadSettings()
				})
			})
			ui.Text(stageVideoUploadTitle(ask.track)).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			if ask.upload != nil {
				ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
					ui.Text(T("Upload to")).Style(s.FontSize(12.5), s.TextColor(p.muted))
					for _, p := range uploadPlatforms {
						if r := ask.upload.results[p.id]; r != nil && !r.retryable() {
							continue
						}
						checked := ui.NewSignal(uploadTargetChosen(ask.targets, p.id))
						glassCheckbox(checked, T(p.name)).Key("ask-" + p.id).OnChange(func() {
							ask.targets = toggleUploadTarget(ask.targets, p.id)
							bump(changed)
						})
					}
				})
			}
			valid := len(ask.targets) > 0
			if !valid {
				ui.Text(T("Choose where to publish")).Style(s.FontSize(13), s.TextColor(p.muted))
			} else {
				posts := a.uploadPostsFor(ask.track, ask.targets)
				if ask.post != nil {
					posts[ask.targets[0]] = ask.post.fields()
					ui.Text(ask.version).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
				}
				// 预设可能有多行简介，固定底部操作并让正文单独滚动。
				ui.ScrollView().Key("preview").TrackScroll(scroll).Style(s.MaxHeight(max(86, height-330))).Children(func() {
					ui.Column().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
						for _, id := range ask.targets {
							fields := posts[id]
							tooLong := id == "douyin" && upload.DouyinTitleLength(fields.title) > upload.DouyinTitleLimit
							if tooLong || strings.TrimSpace(fields.title) == "" {
								valid = false
							}
							ui.Column().Key(id).Style(s.Gap(5), s.Padding(12, 14), s.Radius(10), s.Background(p.sidebar)).Children(func() {
								ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
									ui.Text(T(platformName(id))).Style(s.FontSize(13), s.FontWeight(600))
									ui.Text(a.uploadAccountStatus(id, a.uploadAccount(id))).Style(s.FontSize(11.5), s.TextColor(p.muted))
									if ask.post != nil {
										ui.Spacer()
										for _, platform := range uploadPlatforms {
											if platform.id == id {
												actionButton(T("Creator Center")).Style(s.FontSize(12)).OnClick(func() { a.openCreatorPage(platform, platform.manageURL) })
											}
										}
									}
								})
								if strings.TrimSpace(fields.title) == "" {
									ui.Text(T("Set a title in Video Publishing")).Style(s.FontSize(13), s.TextColor(p.accent))
								} else {
									ui.Text(fields.title).Style(s.FontSize(14), s.FontWeight(600), s.LineHeight(1.4))
									if tooLong {
										ui.Text(uploadProblem(upload.FormDouyinTitleLimit, "")).Style(s.FontSize(13), s.TextColor(p.accent))
									}
								}
								if fields.description != "" {
									ui.Text(fields.description).Style(s.FontSize(12.5), s.TextColor(p.muted), s.LineHeight(1.45))
								}
								if len(fields.tags) > 0 {
									ui.Text("#"+strings.Join(fields.tags, "  #")).Style(s.FontSize(12), s.TextColor(p.muted))
								}
							})
						}
					})
				})
			}
			if ask.post != nil {
				glassCheckbox(agree, T("I checked the account, video, cover and attribution")).Key("upload-agree")
				valid = valid && agreed
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				actionButton(T("Cancel")).Key("upload-ask-cancel").OnClick(func() {
					open.Set(false)
				})
				ui.Box().Style(s.Grow(1))
				label := T("Publish publicly")
				if ask.upload == nil && ask.post == nil {
					label = T("Export and publish")
					actionButton(T("Export only")).Key("export-only").OnClick(func() {
						ask.run(nil)
						open.Set(false)
					})
				}
				pillButton(nil, label, p.accent, p.onAccent).Key("upload-ask-go").Disabled(!valid).OnClick(func() {
					// 只接受当前预览的确认，关闭后迟到的点击不能重复提交。
					if !valid || a.uploadAsk != ask || !open.Peek() {
						return
					}
					open.Set(false)
					ask.run(ask.targets)
				})
			})
		})
	})
}
