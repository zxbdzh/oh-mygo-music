package app

import (
	"errors"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/upload"
)

// 录制有确定帧数，网页投稿只有阶段。这里始终保留每个平台最后一次的结果。
func (a *app) uploadCard(u *videoUpload) {
	task := u.task
	committed := false
	for _, platform := range uploadPlatforms {
		r := u.results[platform.id]
		if r == nil {
			continue
		}
		if r.State == uploadActive && (r.Step == upload.Submitting || r.Step == upload.Verifying) {
			committed = true
		}
		a.uploadPlatformRow(u, platform, r)
	}
	ui.Row().Style(s.Height(28), s.PaddingStart(38), s.Gap(6), s.Align(s.Center)).Children(func() {
		actionButton(T("Open")).Key("open-video").Style(s.FontSize(12), s.Padding(4, 10)).OnClick(func() {
			if err := mygo.Shell.OpenPath(u.video); err != nil {
				a.say(T("Could not open the video"))
			}
		})
		ui.Box().Style(s.Grow(1))
		if task.state == backgroundTaskRunning {
			label := T("Stop upload")
			if task.waiting {
				label = T("Cancel")
			}
			if committed {
				label = T("Stop waiting")
			}
			if u.stopping {
				label = T("Stopping upload…")
			}
			actionButton(label).Key("cancel-upload").Style(s.FontSize(12), s.Padding(4, 10)).Disabled(u.stopping).OnClick(task.cancel)
		} else if u.canUpload() {
			label := T("Upload")
			if task.retry != nil {
				label = T("Retry upload")
			}
			actionButton(label).Key("choose-upload").Style(s.FontSize(12), s.Padding(4, 10)).OnClick(func() {
				a.requestStageVideoUpload(u)
			})
		}
		a.backgroundTaskMore(task, []backgroundTaskAction{
			{label: T("Show in Folder"), run: task.open},
			{label: T("Publishing Settings"), run: a.openUploadSettings},
		})
	})
}

func (a *app) uploadPlatformRow(u *videoUpload, p uploadPlatform, r *uploadResult) {
	pal := a.pal
	label, color := T("Queued for upload"), pal.muted

	switch r.State {
	case uploadActive:
		label, color = uploadStepText(r.Step), pal.text

	case uploadConfirmed:
		label, color = T("Submitted"), pal.text
		if r.DefaultCover {
			label += " · " + T("Using default cover")
		}
	case uploadFailed:
		label, color = uploadResultText(r), pal.accent
	case uploadUncertain:
		label, color = T("Submission unconfirmed"), pal.accent
	case uploadCanceled:
		label = T("Canceled")
	}
	ui.Row().Key(p.id).Style(s.Height(25), s.Gap(7), s.PaddingStart(38), s.Align(s.Center)).Children(func() {
		ui.Text(T(p.name)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.text), s.Shrink(0))
		ui.Text(label).Style(s.FontSize(11.5), s.TextColor(color), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).Tooltip(label)
		switch {
		case r.canReview() && u.task.state != backgroundTaskRunning && (u.work == nil || u.work.Results[p.id] == r):
			actionButton(T("Review")).Key("review-"+p.id).Style(s.FontSize(12), s.Padding(3, 9)).Label(Tf("Review %s submission", T(p.name))).OnClick(func() {
				a.uploadAsk = &uploadAsk{track: u.track, upload: u, review: &p}
				bump(a.exportRev)
			})
		case errors.Is(r.problem, upload.ErrSignInRequired), errors.Is(r.problem, upload.ErrBilibiliSignInRequired):
			actionButton(T("Sign In")).Key("signin-"+p.id).Style(s.FontSize(12), s.Padding(3, 9)).OnClick(func() {
				a.openUploadSignIn(p)
			})
		case errors.Is(r.problem, upload.ErrPendingVideos), errors.Is(r.problem, upload.ErrVerification):
			actionButton(T("Creator Center")).Key("creator-"+p.id).Style(s.FontSize(12), s.Padding(3, 9)).OnClick(func() {
				url := p.manageURL
				if errors.Is(r.problem, upload.ErrPendingVideos) {
					// 本地未提交视频的提示只出现在投稿页，留给用户自行处理。
					url = upload.BilibiliUploadURL
					// 用户已经去过创作者中心，重开页面时不该再看到同一句催办。
					r.handled = true
					bump(a.exportRev)
				}
				a.openCreatorPage(p, url)
			})
		case errors.Is(r.problem, upload.ErrForm) && u.work != nil && u.work.Results[p.id] == r:
			actionButton(T("Edit")).Key("fix-"+p.id).Style(s.FontSize(12), s.Padding(3, 9)).Label(Tf("Edit %s post", T(p.name))).OnClick(func() {
				a.openVideoPost(u.work, p.id)
			})
		case errors.Is(r.problem, upload.ErrForm) && u.work == nil:
			actionButton(T("Settings")).Key("fix-"+p.id).Style(s.FontSize(12), s.Padding(3, 9)).OnClick(func() {
				a.openUploadSettings()
			})
		case r.State == uploadActive:
			// 只让耗时文本每秒更新，避免重建正在操作的任务卡。
			tick := watchTimer(func() bool { return true }, func(bool) time.Duration { return time.Second })
			ui.Text(func() string { tick.Get(); return clock(time.Since(r.started)) }).Style(s.FontSize(11.5), s.TextColor(pal.muted), s.Shrink(0))
		case r.elapsed > 0:
			ui.Text(clock(r.elapsed)).Style(s.FontSize(11.5), s.TextColor(pal.muted), s.Shrink(0))
		}
	})
}

// 结果未知时必须先由用户核对。即使确认平台没有收到，也只解锁重试，不在这里投稿。
func (a *app) resolveUpload(u *videoUpload, id string, found bool) {
	task, r := u.task, u.results[id]
	if task.removed || task.state == backgroundTaskRunning || r == nil || !r.canReview() || u.work != nil && u.work.Results[id] != r {
		return
	}
	r.Step, r.Problem = "", ""
	if found {
		r.State, r.problem = uploadConfirmed, nil
	} else {
		r.State, r.problem = uploadFailed, errUploadNotSubmitted
	}
	task.state = backgroundTaskRunning
	a.setUploadOutcome(u)
	if !a.saveUploadState(u) {
		a.say(T("Cannot save progress · check disk space"))
	}
}

func (a *app) uploadReviewDialog(ask *uploadAsk, open *ui.Signal[bool]) {
	p, platform := a.pal, *ask.review
	size := ui.Current().Size()
	a.dialog(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.45)))
		panel.Style(s.Width(func() float32 { return min(size.Get().Width-32, 460) }), s.Padding(20), s.Gap(12), s.Radius(16), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.TextColor(p.text))
		ui.Text(Tf("Review %s submission", T(platform.name))).Style(s.FontSize(17), s.FontWeight(700))
		title := ask.upload.results[platform.id].Title
		if title == "" {
			title = stageVideoUploadTitle(ask.track)
		}
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(3)).TooltipTruncated()
		ui.Text(T("Check published and pending posts before retrying. Stopping the wait cannot withdraw a submission.")).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(p.muted))
		actionButton(T("Open Creator Center")).Key("creator").OnClick(func() {
			a.openCreatorPage(platform, platform.manageURL)
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(func() {
			actionButton(T("Cancel")).Key("cancel").OnClick(func() {
				open.Set(false)
			})
			actionButton(T("Confirmed not submitted")).Key("missing").OnClick(func() {
				a.resolveUpload(ask.upload, platform.id, false)
				open.Set(false)
			})
			actionButton(T("I found the post")).Key("found").OnClick(func() {
				a.resolveUpload(ask.upload, platform.id, true)
				open.Set(false)
			})
		})
	})
}
