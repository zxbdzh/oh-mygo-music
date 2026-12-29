package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"time"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

type sourceRequest struct {
	operation string
	at        time.Time
	category  string
	detail    string
}

type sourceHealth struct {
	last      sourceRequest
	failure   sourceRequest
	accountAt time.Time
}

func (h *sourceHealth) record(operation string, err error, at time.Time) {
	r := sourceRequest{operation: operation, at: at}
	if err != nil {
		switch {
		case errors.Is(err, music.ErrSignIn):
			r.category = "sign-in"
		case errors.Is(err, music.ErrSetup):
			r.category = "setup"
		case errors.Is(err, music.ErrUnsupported):
			r.category = "unsupported"
		default:
			r.category = "request"
		}
		r.detail = sourceDiagnosticDetail(err, r.category)
		h.failure = r
	} else if h.failure.operation == operation || h.failure.operation == "Account" && (operation == "Sign In" || operation == "Sign Out") {
		// 登录或退出成功也能确认账号状态，其他操作的故障仍需各自重试。
		h.failure = sourceRequest{}
	}
	if err == nil && (operation == "Account" || operation == "Sign In" || operation == "Sign Out") {
		h.accountAt = at
	}
	h.last = r
}

func (a *app) sourceResult(lib *library, operation string, err error) {
	lib.health.record(operation, err, a.currentTime())
	if err == nil && operation != "Sign Out" && operation != "Account" {
		a.resumeCollectionScans(lib)
	}
}

// sourceOperation 让旧的三参数调用仍能编译，诊断里统一显示为一次请求。
func sourceOperation(operations []string) string {
	if len(operations) > 0 && operations[0] != "" {
		return operations[0]
	}
	return "Request"
}

func (a *app) sourcePlaybackSucceeded() {
	if !a.pl.Ready() || a.pl.Loading() || a.pl.Err() != "" {
		return
	}
	id := a.pl.StagePlaybackID()
	if id == a.sourcePlaybackID {
		return
	}
	// 同一播放实例会多次触发 Changed，不能让暂停或音量变化改写最近请求。
	a.sourcePlaybackID = id
	if lib := a.libOf(a.pl.Feedback().Source); lib != nil {
		a.sourceResult(lib, "Play", nil)
	}
}

func sourceDiagnosticDetail(err error, category string) string {
	var detail string
	switch category {
	case "sign-in":
		detail = T("Sign in required")
	case "setup":
		detail = T("Setup required")
	case "unsupported":
		detail = T("Unsupported operation")
	default:
		detail = T("Error details withheld for privacy")
	}
	// 任意错误原文可能包含无标记的凭据或请求头，只提取结构化地址的主机名。
	var request *url.Error
	if errors.As(err, &request) && request != nil {
		if host := sourceDiagnosticHost(request.URL); host != "" {
			detail += " · " + host
		}
	}
	return detail
}

var diagnosticHost = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

func sourceDiagnosticHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if diagnosticHost.MatchString(host) || net.ParseIP(host) != nil {
		return host
	}
	return ""
}

func sourceFailureSummary(r sourceRequest, now time.Time) string {
	if r.operation == "Account" {
		return T("Account check failed") + " · " + i18n.Ago(r.at, now)
	}
	return fmt.Sprintf("%s · %s · %s", T("Failed"), T(r.operation), i18n.Ago(r.at, now))
}

func sourceRequestText(r sourceRequest, now time.Time) string {
	if r.at.IsZero() {
		return T("No requests yet")
	}
	if r.category != "" {
		return sourceFailureSummary(r, now) + " · " + r.detail
	}
	return fmt.Sprintf("%s · %s · %s", T(r.operation), i18n.Ago(r.at, now), T("Succeeded"))
}
