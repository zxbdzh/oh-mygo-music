package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/credential"
	ds "mygo-music/internal/devicesync"
	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
	"mygo-music/internal/plugin"
)

type deviceCloud struct {
	b       []byte
	tag     string
	writes  int
	offline bool
}

func (c *deviceCloud) Read(context.Context) ([]byte, string, error) {
	if c.offline {
		return nil, "", context.DeadlineExceeded
	}
	if c.b == nil {
		return nil, "", ds.ErrMissing
	}
	return c.b, c.tag, nil
}
func (c *deviceCloud) Write(_ context.Context, tag string, b []byte) error {
	if c.tag != tag {
		return ds.ErrChanged
	}
	c.writes++
	c.tag = fmt.Sprint(c.writes)
	c.b = b
	return nil
}
func deviceFixture(t *testing.T) (*app, *app, *deviceCloud) {
	t.Helper()
	old, store := connectDevice, credential.System
	cloud := &deviceCloud{}
	connectDevice = func(listening.Config, string) (syncRemote, error) { return cloud, nil }
	credential.System = &memoryCredentialStore{values: map[string]string{}}
	t.Cleanup(func() { connectDevice, credential.System = old, store })
	a, b := newTestApp(), newTestApp()
	for _, x := range []*app{a, b} {
		x.settings.path = filepath.Join(t.TempDir(), "settings.json")
		x.device.cfg = listening.Config{Server: "https://sync.example.test/", Username: "test"}
		x.device.pass, x.device.secret = "dav-pass", "long-sync-pass"
		t.Cleanup(x.device.stop)
	}
	return a, b, cloud
}

func deviceRun(t *testing.T, a *app, fn func()) {
	t.Helper()
	ch := posts(a)
	fn()
	until(t, ch, func() bool { return !a.device.busy })
	if a.device.message != "" {
		t.Fatal(a.device.message)
	}
}

// 两台电脑解锁、合并、换密钥、关闭时均不能静默替换账号或使旧设备覆盖网盘。
func TestDeviceSyncDesktop(t *testing.T) {
	a, b, cloud := deviceFixture(t)
	a.settings.Appearance = "light"
	a.library.account = &music.Account{ID: "A", Name: "private-account"}
	b.library.account = &music.Account{ID: "B", Name: "local-user"}
	run := func(x *app, m syncMode) { deviceRun(t, x, func() { x.beginDevice(m) }) }
	run(a, syncCreate)
	code := a.device.plan.code
	if code == "" || cloud.writes != 0 {
		t.Fatal("create before consent")
	}
	deviceRun(t, a, a.confirmDevice)
	if bytes.Contains(cloud.b, []byte("private-account")) || bytes.Contains(cloud.b, []byte("appearance")) {
		t.Fatal("plaintext")
	}
	raw, err := os.ReadFile(a.devicePath())
	if err != nil || bytes.Contains(raw, []byte("private-account")) || bytes.Contains(raw, []byte("dav-pass")) {
		t.Fatal("local secret leak", err)
	}
	b.device.secret = code
	run(b, syncJoin)
	b.cancelDevice()
	if b.settings.Appearance != "dark" || cloud.writes != 1 || b.device.enabled() {
		t.Fatal("preview changed state")
	}
	b.device.secret, b.device.pass = code, "dav-pass"
	run(b, syncJoin)
	deviceRun(t, b, b.confirmDevice)
	if b.settings.Appearance != "light" || b.library.account.ID != "B" || cloud.writes != 1 {
		t.Fatal("join overwrote identity or cloud")
	}
	a.settings.LyricsOffsetMs = 200
	b.settings.LyricsOffsetMs = 300
	b.settings.ReduceMotion = true
	run(a, syncAuto)
	run(b, syncAuto)
	run(a, syncAuto)
	if b.device.conflicts != 1 || b.settings.LyricsOffsetMs != 300 || !a.settings.ReduceMotion || a.settings.LyricsOffsetMs != 200 {
		t.Fatal("conflict consumed an unrelated change")
	}
	run(b, syncReview)
	writes := cloud.writes
	p := b.device.plan
	p.reviewPrefer(ds.Remote, true)
	p.reviewUndo()
	if _, _, pending := p.reviewCounts(); pending != 1 || b.settings.LyricsOffsetMs != 300 || cloud.writes != writes {
		t.Fatal("preview changed either device before confirmation")
	}
	p.reviewPrefer(ds.Remote, true)
	deviceRun(t, b, b.confirmDevice)
	if b.settings.LyricsOffsetMs != 200 {
		t.Fatal("resolution failed")
	}
	a.device.secret = "next-secret"
	run(a, syncRotate)
	newCode := a.device.plan.code
	deviceRun(t, a, a.confirmDevice)
	if _, _, err := ds.Open(cloud.b, nil, code, 0); err != ds.ErrUnlock {
		t.Fatal("old recovery code worked")
	}
	ch := posts(b)
	b.beginDevice(syncAuto)
	until(t, ch, func() bool { return !b.device.busy })
	if b.device.message == "" {
		t.Fatal("obsolete key accepted")
	}
	oldTarget := b.device.record.target()
	b.device.secret = newCode
	run(b, syncJoin)
	if b.device.record.target() != oldTarget || b.device.plan == nil {
		t.Fatal("changed remembered key before approval")
	}
	deviceRun(t, b, b.confirmDevice)
	if _, ok, _ := credential.Get(oldTarget); ok {
		t.Fatal("obsolete key retained")
	}
	run(b, syncAuto)
	target := b.device.record.target()
	b.disableDevice()
	if _, ok, _ := credential.Get(target); ok || b.device.enabled() || b.settings.Appearance != "light" {
		t.Fatal("disable changed local preferences or kept key")
	}
}

// 暂停布局后重启仍保留两边的值，重新开启须先预览，不得把离线修改当作删除。
func TestDeviceSyncPausedLayout(t *testing.T) {
	a, b, cloud := deviceFixture(t)
	a.settings.Layout.Start = "wall"
	deviceRun(t, a, func() { a.beginDevice(syncCreate) })
	deviceRun(t, a, a.confirmDevice)
	b.device.groups.SkipLayout = true
	deviceRun(t, b, func() { b.beginDevice(syncJoin) })
	deviceRun(t, b, b.confirmDevice)
	b.device.stop()
	b.device = deviceSync{}
	deviceRun(t, b, b.startDeviceSync)
	if !b.device.groups.SkipLayout || b.settings.Layout.Start != "" || cloud.writes != 1 {
		t.Fatal("paused layout was applied or deleted")
	}
	b.device.groups.SkipLayout = false
	deviceRun(t, b, func() { b.beginDevice(syncReview) })
	if b.device.plan == nil || b.settings.Layout.Start != "" {
		t.Fatal("applied without consent")
	}
	deviceRun(t, b, b.confirmDevice)
	if b.settings.Layout.Start != "wall" || cloud.writes != 1 {
		t.Fatal("remote layout lost")
	}
}

// 断网时未能预览的移除操作，重连后不能随其他偏好一起自动提交。
func TestDeviceSyncOfflineRemoval(t *testing.T) {
	a, _, cloud := deviceFixture(t)
	a.library.account = &music.Account{ID: "A", Name: "listener"}
	deviceRun(t, a, func() { a.beginDevice(syncCreate) })
	deviceRun(t, a, a.confirmDevice)
	key := "account/music/" + a.library.id
	profile := a.device.base.Common[key]
	cloud.offline = true
	a.device.editKey, a.device.editValue = key, "null"
	ch := posts(a)
	a.beginDevice(syncReview)
	until(t, ch, func() bool { return !a.device.busy })
	if a.device.message == "" || cloud.writes != 1 || profile == "" {
		t.Fatal("unexpected offline result")
	}
	cloud.offline = false
	a.settings.ReduceMotion = true
	deviceRun(t, a, func() { a.beginDevice(syncAuto) })
	if a.device.base.Common[key] != profile || cloud.writes != 2 {
		t.Fatal("unconfirmed removal sent")
	}
}

// 手动移除账号后，离线设备即使仍登录也不应重新发布。
func TestDeviceSyncRemovedProfile(t *testing.T) {
	k := "account/music/fake"
	p := devicePlan{base: deviceBase{Revision: 1, Common: ds.Values{k: "old"}}, original: ds.Values{k: "old"}}
	p.cloud.Items = ds.Values{k: "null"}
	p.compare()
	_, remote, _ := p.resolve()
	if remote[k] != "null" {
		t.Fatal("re-uploaded")
	}
}

// 从设置页点击预览和取消不创建网盘数据或本机解锁记录。
func TestDeviceSyncControls(t *testing.T) {
	a, _, cloud := deviceFixture(t)
	a.settingsPage = "device-sync"
	a.openSettings()
	ch := posts(a)
	tt := ui.NewTester(a.view, 1152, 768)
	settled(tt)
	clickShortcut(t, tt, T("Create new space"))
	until(t, ch, func() bool { return !a.device.busy })
	settled(tt)
	if a.device.plan == nil {
		t.Fatal("missing preview", a.device.message)
	}
	clickShortcut(t, tt, T("Save recovery code"))
	settled(tt)
	if !a.device.plan.savingCode || cloud.writes != 0 {
		t.Fatal("saving recovery code published settings")
	}
	clickShortcut(t, tt, T("Back to preview"))
	settled(tt)
	clickShortcut(t, tt, T("Cancel"))
	settled(tt)
	if a.device.plan != nil || a.device.enabled() || cloud.writes != 0 {
		t.Fatal("cancel wrote data")
	}
}

// 网盘只提供来源线索，下载内容与清单身份不同就不能进入安装授权。
func TestDeviceSyncPluginIdentity(t *testing.T) {
	old := fetchPlugin
	defer func() { fetchPlugin = old }()
	fetchPlugin = func(repo, dir string) (*plugin.Pending, error) {
		p := &plugin.Pending{}
		p.Repo, p.Manifest.ID = repo, "unrelated"
		return p, nil
	}
	a := newTestApp()
	ch := posts(a)
	ensureSignal(&a.installer.open).Set(true)
	a.installer.repo = "owner/repo"
	a.fetchInstall("wanted")
	runPost(t, ch)
	if a.installer.pending != nil || a.installer.err == "" {
		t.Fatal("unexpected plugin offered for installation")
	}
}

// 目视核对小窗连接页、冲突选择和已连接页面。
func TestDeviceSyncFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settingsPage = "device-sync"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "connect.png", tt.Image())
	v := a.deviceValues(syncGroups{})
	a.device.cfg = listening.Config{Server: "https://sync.example.com/", Directory: "myMusic/"}
	a.device.record.Slot = "example"
	a.device.base = deviceBase{Common: v, Revision: 3}
	a.device.plan = &devicePlan{cfg: a.device.cfg, mode: syncReview, original: v, diffs: []ds.Difference{
		{Name: "pref/appearance", Here: "\"light\"", There: "\"dark\"", Conflict: true},
		{Name: "pref/lyricsOffsetMs", Here: "100", There: "200", Choice: ds.Remote},
		{Name: "layout/sidebarWidth", Here: "260", There: "230", Choice: ds.Local},
	}}
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "preview.png", tt.Image())
	// 截图只使用不可解锁的占位文字，绝不保存运行时生成的恢复码。
	a.device.plan.code, a.device.plan.savingCode = "DEMO-0000000000000000000000000000000000000000000", true
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "recovery-demo.png", tt.Image())
	a.device.plan = nil
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "connected.png", tt.Image())
}
