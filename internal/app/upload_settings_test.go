package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 点「检查」后设置页把该平台的登录状态记下来，用户不用猜自己是否还登着。
func TestUploadAccountCheckShowsState(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "upload"
	uploadSignedInFunc = func(platform string) (bool, error) { return false, nil }
	t.Cleanup(func() { uploadSignedInFunc = checkUploadSignedIn })
	tt := ui.NewTester(a.settingsView, 780, 1100)
	settled(tt)
	ch := posts(a)
	clickSettingRole(t, tt, ui.RoleButton, T("Check"))
	until(t, ch, func() bool {
		_, known := a.settings.UploadSignedIn["bilibili"]
		return known
	})
	settled(tt)
	if a.settings.UploadSignedIn["bilibili"] {
		t.Fatal("未登录被记成已登录")
	}
	if a.uploadAccountStatus("bilibili", a.uploadAccount("bilibili")) != T("Not signed in") {
		t.Fatal("检查后仍显示未检查")
	}
}

// 关掉公开确认后要跨重启保留，否则每次导出都会被问一遍。
func TestUploadAskPublicSwitchPersists(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "upload"
	tt := ui.NewTester(a.settingsView, 780, 1100)
	settled(tt)
	clickSettingRole(t, tt, ui.RoleSwitch, T("Ask Before Publishing Publicly"))
	settled(tt)
	if !a.settings.UploadSkipPublicConfirm {
		t.Fatal("关掉公开确认没有写进设置")
	}
}
