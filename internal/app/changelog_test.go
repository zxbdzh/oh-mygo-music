package app

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// testReleaseNotes 是更新日志的片段，形如仓库里的 FORK_CHANGELOG.md。
const testReleaseNotes = `# 更新日志

## [1.0.2] - 2026-12-15

- 第二个版本改了什么。
- 又一条变化。

## [1.0.1] - 2026-12-14

- 第一个版本改了什么。

## [1.0.0] - 2026-12-13

- 首发。
`

// fakeVersion 替换这次运行的版本，测试结束时还原。
func fakeVersion(t *testing.T, version string) {
	t.Helper()
	old := whatsNewVersion
	whatsNewVersion = func() string { return version }
	t.Cleanup(func() { whatsNewVersion = old })
}

// oldInstallIs 替换老安装判断：数据目录里有没有旧数据，由测试说了算。
func oldInstallIs(t *testing.T, old bool) {
	t.Helper()
	previous := oldInstall
	oldInstall = func() bool { return old }
	t.Cleanup(func() { oldInstall = previous })
}

// 更新日志按版本拆开，新的在前，日期和条目都留在各自的版本里。
func TestParseReleaseNotes(t *testing.T) {
	versions := parseReleaseNotes(testReleaseNotes)
	if len(versions) != 3 {
		t.Fatalf("解析出 %d 个版本：%+v", len(versions), versions)
	}
	if versions[0].Version != "1.0.2" || versions[0].Date != "2026-12-15" {
		t.Fatalf("最新版本是 %+v", versions[0])
	}
	if got := strings.Join(versions[0].Lines, "|"); got != "第二个版本改了什么。|又一条变化。" {
		t.Fatalf("条目是 %q", got)
	}
	if versions[2].Version != "1.0.0" || len(versions[2].Lines) != 1 {
		t.Fatalf("最早版本是 %+v", versions[2])
	}
}

// 跨版本升级时列出中间的每个版本；上次的版本不在日志里时只给当前版本，
// 当前版本不在日志里（开发版）时什么也不给。
func TestReleaseNotesSince(t *testing.T) {
	versions := parseReleaseNotes(testReleaseNotes)
	cases := []struct {
		name     string
		current  string
		last     string
		expected []string
	}{
		{"跨两个版本", "1.0.2", "1.0.0", []string{"1.0.2", "1.0.1"}},
		{"已经是这个版本", "1.0.2", "1.0.2", nil},
		{"上次的版本不在日志里", "1.0.2", "0.9.0", []string{"1.0.2"}},
		{"当前版本不在日志里", "dev", "1.0.0", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, v := range releaseNotesSince(versions, c.current, c.last) {
				got = append(got, v.Version)
			}
			if strings.Join(got, ",") != strings.Join(c.expected, ",") {
				t.Fatalf("得到 %v，应为 %v", got, c.expected)
			}
		})
	}
}

// 升级后第一次打开弹出跨过的所有版本，看过之后（换了版本再打开）不再弹；
// 全新安装不弹，只记下版本。
func TestWhatsNewAfterUpgrade(t *testing.T) {
	fakeVersion(t, "1.0.2")
	a := newTestApp()
	a.releaseNotes = parseReleaseNotes(testReleaseNotes)
	a.settings.LastRunVersion = "1.0.0"
	a.checkWhatsNew()
	if a.whatsNew.open == nil || !a.whatsNew.open.Peek() {
		t.Fatal("升级后没有弹更新内容")
	}
	if len(a.whatsNew.entries) != 2 || a.whatsNew.entries[1].Version != "1.0.1" {
		t.Fatalf("弹出的版本是 %+v", a.whatsNew.entries)
	}
	if a.settings.LastRunVersion != "1.0.2" {
		t.Fatalf("记下的版本是 %q", a.settings.LastRunVersion)
	}
	// 下次打开还是这个版本：不弹。
	a.whatsNew = whatsNewDialog{}
	a.checkWhatsNew()
	if a.whatsNew.open != nil && a.whatsNew.open.Peek() {
		t.Fatal("同一个版本又弹了一次")
	}
	// 全新安装：没有上次的版本，数据目录里也没有别的东西，不弹，但记下版本。
	oldInstallIs(t, false)
	fresh := newTestApp()
	fresh.releaseNotes = parseReleaseNotes(testReleaseNotes)
	fresh.checkWhatsNew()
	if fresh.whatsNew.open != nil && fresh.whatsNew.open.Peek() {
		t.Fatal("全新安装弹了更新内容")
	}
	if fresh.settings.LastRunVersion != "1.0.2" {
		t.Fatalf("全新安装记下的版本是 %q", fresh.settings.LastRunVersion)
	}
	// 这个功能出现前就在用的安装：同样没有上次的版本，但补弹一次当前版本的变化。
	old := newTestApp()
	oldInstallIs(t, true)
	old.releaseNotes = parseReleaseNotes(testReleaseNotes)
	old.checkWhatsNew()
	if old.whatsNew.open == nil || !old.whatsNew.open.Peek() {
		t.Fatal("老安装没有补弹更新内容")
	}
	if len(old.whatsNew.entries) != 1 || old.whatsNew.entries[0].Version != "1.0.2" {
		t.Fatalf("补弹的版本是 %+v", old.whatsNew.entries)
	}
}

// 关掉「升级后显示更新内容」时不弹，但仍记下版本：重新打开只对以后的升级生效。
func TestWhatsNewOff(t *testing.T) {
	fakeVersion(t, "1.0.2")
	a := newTestApp()
	a.releaseNotes = parseReleaseNotes(testReleaseNotes)
	a.settings.LastRunVersion = "1.0.0"
	a.settings.WhatsNewOff = true
	a.checkWhatsNew()
	if a.whatsNew.open != nil && a.whatsNew.open.Peek() {
		t.Fatal("关掉开关后还弹了更新内容")
	}
	if a.settings.LastRunVersion != "1.0.2" {
		t.Fatalf("关掉时记下的版本是 %q", a.settings.LastRunVersion)
	}
}

// 设置里的更新日志默认只展开最新版本，点开旧版本才显示它的变化。
func TestReleaseNotesPageExpands(t *testing.T) {
	fakeVersion(t, "1.0.2")
	a := newTestApp()
	a.settingsPage = "changelog"
	a.releaseNotes = parseReleaseNotes(testReleaseNotes)
	a.releaseNotesOpen = map[string]bool{"1.0.2": true}
	tt := ui.NewTester(a.settingsView, 900, 700)
	settled(tt)
	if err := tt.Click("v1.0.1"); err != nil {
		t.Fatalf("点不开旧版本：%v", err)
	}
	settled(tt)
	if !a.releaseNotesOpen["1.0.1"] {
		t.Fatal("旧版本没有展开")
	}
}

// A long changelog must not push either action below the compact window.
func TestWhatsNewActions(t *testing.T) {
	for _, all := range []bool{false, true} {
		a := newTestApp()
		a.releaseNotes = parseReleaseNotes(testReleaseNotes)
		a.releaseNotesOpen = map[string]bool{}
		a.whatsNew.entries = a.releaseNotes
		a.whatsNew.entries[0].Lines = strings.Split(strings.Repeat("An update to the player.\n", 45), "\n")
		ensureSignal(&a.whatsNew.open).Set(true)
		a.settingsQuery = "old filter"
		tt := ui.NewTester(a.view, 880, 580)
		settled(tt)
		action := T("Got it")
		if all {
			action = T("All Release Notes")
		}
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if a.whatsNew.open.Peek() || a.inSettings() != all || all && (a.settingsPage != "changelog" || a.settingsQuery != "") {
			t.Fatalf("%q: open=%v page=%s query=%s", action, a.whatsNew.open.Peek(), a.settingsPage, a.settingsQuery)
		}
	}
}

// 旧段落没有标题，混排时也不能把组前条目、正文强调和下一版本串进摘要。
func TestParseReleaseNotesSections(t *testing.T) {
	vs := parseReleaseNotes("## [2] - today\r\n**intro**\r\n- first\n### Audio\n- next\n**ignored**\n## [1]\n- old\n**late**")
	if len(vs) != 2 || vs[0].Summary != "intro" || vs[1].Summary != "" || len(vs[0].Groups) != 2 || vs[0].Groups[0].Title != "" || vs[0].Groups[1].Title != "Audio" || strings.Join(vs[0].Groups[1].Lines, ",") != "next" || strings.Join(vs[0].Lines, ",") != "first,next" {
		t.Fatalf("sections: %+v", vs)
	}
}

// 重点功能和其他更新独立展开，关掉说明后仍可查看跨版本升级漏过的条目。
func TestWhatsNewDisclosures(t *testing.T) {
	a := newTestApp()
	a.whatsNew.entries = parseReleaseNotes("## [2]\n### Feature\n- Intro\n- Instructions\n### Share\n- Sharing\n### List\n- Lists\n### Fix\n- Patched\n## [1]\n- Legacy")
	ensureSignal(&a.whatsNew.open).Set(true)
	tt := ui.NewTester(a.view, 1024, 800)
	settled(tt)
	for _, step := range []struct {
		action, detail string
		visible        bool
	}{{T("See how it works"), "Instructions", true}, {T("Collapse"), "Instructions", false}, {T("Other improvements and fixes"), "Patched", true}, {T("Other improvements and fixes"), "Patched", false}, {"v1", "Legacy", true}} {
		if err := tt.Click(step.action); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if tt.HasText(step.detail) != step.visible {
			t.Fatalf("after %s: expected %s visible=%v", step.action, step.detail, step.visible)
		}
	}
}

// 时间线切换两张配图时只保留当前说明，再次点击可收起。
func TestReleaseNotesTiles(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "changelog"
	a.releaseNotes = parseReleaseNotes("## [2]\n### 合作星图\n- Stars\n### 专辑分享\n- Album")
	a.releaseNotesOpen = map[string]bool{"2": true}
	tt := ui.NewTester(a.settingsView, 1000, 780)
	settled(tt)
	for _, step := range []struct {
		button       string
		stars, album bool
	}{{"合作星图", true, false}, {"专辑分享", false, true}, {"专辑分享", false, false}} {
		if err := tt.Click(step.button); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if tt.HasText("Stars") != step.stars || tt.HasText("Album") != step.album {
			t.Fatalf("wrong detail after %s", step.button)
		}
	}
}

// With MM_FRAMES set, saves the update dialog and the Release Notes page.
func TestReleaseNotesFrames(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.releaseNotes = parseReleaseNotes(readReleaseNotesForFrame(t))
	fakeVersion(t, a.releaseNotes[0].Version)
	a.releaseNotesOpen = map[string]bool{a.releaseNotes[0].Version: true}
	// 截图用在中文界面下，和更新日志正文一致。
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	entries := a.releaseNotes
	if len(entries) > 3 {
		entries = entries[:3]
	}
	a.whatsNew.entries = entries
	ensureSignal(&a.whatsNew.open).Set(true)
	whatsNew := ui.NewTester(a.view, 900, 700)
	settled(whatsNew)
	saveFrame(t, dir, "whats-new.png", whatsNew.Image())
	whatsNew.SetDark(true)
	whatsNew.Resize(880, 580)
	settled(whatsNew)
	saveFrame(t, dir, "whats-new-dark.png", whatsNew.Image())
	a.whatsNew.open.Set(false)
	a.whatsNew.entries = entries[:1]
	a.whatsNew.open.Set(true)
	single := ui.NewTester(a.view, 880, 580)
	settled(single)
	saveFrame(t, dir, "single.png", single.Image())
	a.whatsNew.open.Set(false)
	a.open(route{page: pageSettings, id: "changelog"})
	tt := ui.NewTester(a.view, 900, 700)
	settled(tt)
	saveFrame(t, dir, "release-notes.png", tt.Image())
	// 用真实多分组版本覆盖主推图和双图时间线，不依赖当前发行版是否只有修复。
	for _, v := range a.releaseNotes {
		if len(v.Groups) < 2 || releaseArt()[v.Groups[0].Title] == nil {
			continue
		}
		demo := newTestApp()
		demo.releaseNotes = a.releaseNotes
		demo.releaseNotesOpen = map[string]bool{v.Version: true}
		demo.whatsNew.entries = []changelogVersion{v}
		ensureSignal(&demo.whatsNew.open).Set(true)
		view := ui.NewTester(demo.view, 1100, 760)
		settled(view)
		saveFrame(t, dir, "highlights-light.png", view.Image())
		view.SetDark(true)
		settled(view)
		saveFrame(t, dir, "highlights.png", view.Image())
		view.Resize(880, 580)
		settled(view)
		saveFrame(t, dir, "highlights-compact.png", view.Image())
		demo.whatsNew.open.Set(false)
		demo.open(route{page: pageSettings, id: "changelog"})
		view.Resize(1100, 780)
		settled(view)
		saveFrame(t, dir, "timeline.png", view.Image())
		view.SetDark(false)
		view.Resize(880, 580)
		settled(view)
		saveFrame(t, dir, "timeline-compact.png", view.Image())
		break
	}
	checks, downloads, checked := true, false, 0
	defer fakeUpdater(&checks, &downloads, &checked)()
	a.open(route{page: pageSettings, id: "updates"})
	a.updates = true
	updates := ui.NewTester(a.view, 900, 760)
	settled(updates)
	saveFrame(t, dir, "updates.png", updates.Image())
	updates.SetDark(true)
	updates.Resize(880, 580)
	settled(updates)
	saveFrame(t, dir, "updates-dark.png", updates.Image())
}

// readReleaseNotesForFrame 读仓库里的更新日志，截图里才有真实的条目。
func readReleaseNotesForFrame(t *testing.T) string {
	t.Helper()
	for _, path := range []string{"../../" + releaseNotesFile, releaseNotesFile} {
		if b, err := os.ReadFile(path); err == nil {
			return string(b)
		}
	}
	t.Skip("没有找到 " + releaseNotesFile)
	return ""
}
