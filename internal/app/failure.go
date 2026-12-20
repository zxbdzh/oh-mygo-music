package app

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appFailure 是一次视图构建 panic 的现场：兜底页和复制诊断都要能拿到原因与调用栈。
type appFailure struct {
	message string
	stack   string
	at      time.Time
}

func (f *appFailure) details(logPath string) string {
	return fmt.Sprintf("Oh MyGo Music %s\n%s\n%s\n\n%s\n\nLog: %s", mygo.App.Version(), f.at.Format(time.RFC3339), f.message, f.stack, logPath)
}

// setupLogs 把日志落到用户数据目录：界面崩了以后，现场还能找回来。
// 只保留一份旧日志，避免长期使用把磁盘写满。
func setupLogs() (path string, stop func()) {
	dir := userDataDir("logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", func() {}
	}
	path = filepath.Join(dir, "app.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 2<<20 {
		_ = os.Rename(path, filepath.Join(dir, "app.1.log"))
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", func() {}
	}
	log.SetOutput(io.MultiWriter(os.Stderr, file))
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	return path, func() { file.Close() }
}

// safeView 包住整棵视图：某一帧构建崩了就用兜底页顶替这一帧，
// 让听众还能复制现场、打开日志，而不是播放器直接消失。
func (a *app) safeView() {
	a.guardedView(a.view)
}

func (a *app) guardedView(build func()) {
	if a.failure != nil {
		a.failureView()
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			a.failure = &appFailure{message: fmt.Sprint(recovered), stack: string(debug.Stack()), at: time.Now()}
			log.Printf("view panic: %v\n%s", recovered, a.failure.stack)
			a.failureView()
		}
	}()
	build()
}

func (a *app) failureView() {
	// 崩溃可能发生在 a.view 设置调色板之前，兜底页自带一份可读的颜色。
	c := ui.Current()
	theme := *c.Theme()
	p := paletteFor(&theme)
	f := a.failure
	ui.Column().Key("failure").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(40), s.Gap(12)).Children(func() {
		ui.Box().Style(s.Width(64), s.Height(64), s.Radius(18), s.Align(s.Center), s.Justify(s.Center), s.Background(p.hover)).Children(func() {
			ui.Icon(iconTerminal).Style(s.Width(28), s.Height(28), s.TextColor(p.accent))
		})
		ui.Text(T("Something went wrong")).Style(s.FontSize(22), s.FontWeight(700), s.LetterSpacing(-0.3))
		message := ""
		if f != nil {
			message = f.message
		}
		ui.Text(message).Style(s.FontSize(13), s.TextColor(p.muted), s.TextAlign(s.Center), s.MaxWidth(560), s.LineHeight(1.45))
		ui.Row().Style(s.Gap(10), s.Margin(8, 0, 0, 0)).Children(func() {
			ui.PrimaryButton(T("Reload")).Key("failure-reload").OnClick(func() {
				a.failure = nil
				a.redraw()
			})
			a.doneButton("failure-copy", T("Copy Details")).OnClick(func() {
				details := ""
				if f != nil {
					details = f.details(a.logPath)
				}
				if err := copyText(details); err != nil {
					a.toast = T("Could not copy details")
				} else {
					a.markDone("failure-copy")
				}
			})
			ui.Button(T("Open Logs")).Key("failure-logs").OnClick(func() {
				if a.logPath != "" {
					_ = mygo.Shell.OpenPath(filepath.Dir(a.logPath))
				}
			})
		})
		if a.logPath != "" {
			ui.Text(a.logPath).Style(s.FontSize(11.5), s.TextColor(p.faint), s.TextAlign(s.Center), s.MaxWidth(560))
		}
		ui.Text(T("The log has the full details. Reloading starts from here; the music keeps playing.")).Style(s.FontSize(11.5), s.TextColor(p.faint), s.TextAlign(s.Center), s.MaxWidth(560))
	})
}
