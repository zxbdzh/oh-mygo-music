package app

import "testing"

// 微信分享页只在已发布快照上可用，并把卡片链接目标带给服务端。
func TestWeChatSharePageCarriesCardTarget(t *testing.T) {
	a := newTestApp()
	draft := &shareDraft{
		onlineURL: "https://share.example/s/track", onlineWeChatURL: "https://share.example/s/track/wechat?from=card",
		onlineRevision: 2, onlinePublishedRevision: 2, cardOnline: true,
	}
	if got, want := a.wechatSharePage(draft), "https://share.example/s/track/wechat?from=card&target=online"; got != want {
		t.Fatalf("wechat page = %q, want %q", got, want)
	}
	draft.cardOnline = false
	if got, want := a.wechatSharePage(draft), "https://share.example/s/track/wechat?from=card&target=source"; got != want {
		t.Fatalf("wechat page = %q, want %q", got, want)
	}
	// 编辑后旧页面属于上一份快照，不能再发送。
	draft.onlineRevision++
	if got := a.wechatSharePage(draft); got != "" {
		t.Fatalf("stale snapshot exposed %q", got)
	}
	// 服务端配置错误时不能把非 HTTPS 地址交给系统打开。
	draft.onlineRevision = draft.onlinePublishedRevision
	draft.onlineWeChatURL = "file:///tmp/share.html"
	if got := a.wechatSharePage(draft); got != "" {
		t.Fatalf("unsafe page exposed %q", got)
	}
}

// 已发布分享的微信入口打开服务端页面，而不是复制普通听歌链接。
func TestShareTaskOpensWeChatPage(t *testing.T) {
	a, tester, posted, _ := onlineCardOutputApp(t)
	previous := openSharePage
	var opened string
	openSharePage = func(page string) { opened = page }
	defer func() { openSharePage = previous }()
	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	clickTaskMenu(t, tester, "Online card", T("Share to WeChat"))
	until(t, posted, func() bool { tester.Frame(); return opened != "" })
	if want := "https://share.example/s/listening-1/wechat?target=online"; opened != want {
		t.Fatalf("opened %q, want %q", opened, want)
	}
}
