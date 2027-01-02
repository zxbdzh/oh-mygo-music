package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
)

// releaseNotesFile 是发行说明的唯一来源：仓库根目录的 FORK_CHANGELOG.md。
// mygo.config.ts 把它作为资源装进安装包，所以全部更新历史离线也能看，
// 不用向 GitHub 要列表。
const releaseNotesFile = "FORK_CHANGELOG.md"

// changelogVersion 是更新日志的一个版本：日期和它带来的变化。
type changelogVersion struct {
	Version string
	Date    string
	Summary string
	Lines   []string
	Groups  []releaseGroup
}

type releaseGroup struct {
	Title string
	Lines []string
}

// releaseNotesRead 先读随应用发布的资源，再读仓库里那份：从源码运行和
// 测试时没有打包，直接读仓库根目录，不必另存一份。
func releaseNotesRead() string {
	dirs := []string{".", "../.."}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		dirs = append([]string{dir}, dirs...)
	}
	for _, dir := range dirs {
		if b, err := os.ReadFile(filepath.Join(dir, releaseNotesFile)); err == nil {
			return string(b)
		}
	}
	return ""
}

// oldInstall 判断是不是带「更新内容」之前就在用的安装：用户数据目录里除了
// 这次启动写下的日志，已有应用放的设置、曲库或播放统计。测试替换它。
var oldInstall = func() bool {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Name() != "logs" {
			return true
		}
	}
	return false
}

// 保留旧版扁平条目，同时从版本开头提取摘要。正文中的粗体提醒不是版本摘要。
func parseReleaseNotes(text string) []changelogVersion {
	var versions []changelogVersion
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if rest, ok := strings.CutPrefix(line, "## ["); ok {
			version, after, _ := strings.Cut(rest, "]")
			date := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(after), "-"))
			versions = append(versions, changelogVersion{Version: version, Date: date})
			continue
		}
		if len(versions) == 0 {
			continue
		}
		v := &versions[len(versions)-1]
		line = strings.TrimSpace(line)
		if title, ok := strings.CutPrefix(line, "### "); ok {
			v.Groups = append(v.Groups, releaseGroup{Title: strings.TrimSpace(title)})
		} else if item, ok := strings.CutPrefix(line, "- "); ok {
			v.Lines = append(v.Lines, item)
			if len(v.Groups) == 0 {
				v.Groups = append(v.Groups, releaseGroup{})
			}
			g := &v.Groups[len(v.Groups)-1]
			g.Lines = append(g.Lines, item)
		} else if v.Summary == "" && len(v.Groups) == 0 && len(line) > 4 && strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**") {
			v.Summary = strings.TrimSpace(line[2 : len(line)-2])
		}
	}
	return versions
}

// releaseNotesSince 返回 current 和它之前到 last（不含）之间的版本，新的在前：
// 从上次运行的版本跨好几个版本升级时，一次看完中间所有变化。current 不在
// 日志里（开发版）时没有可显示的；last 不在时只给当前版本，免得把整份历史
// 砸到用户面前。
func releaseNotesSince(versions []changelogVersion, current, last string) []changelogVersion {
	// 新版本在前：current 是这次运行的版本，last 比它旧，位置更靠后。
	currentAt := slices.IndexFunc(versions, func(v changelogVersion) bool { return v.Version == current })
	if currentAt < 0 {
		return nil
	}
	lastAt := slices.IndexFunc(versions, func(v changelogVersion) bool { return v.Version == last })
	switch {
	case lastAt == currentAt:
		return nil // 已经是这个版本了
	case lastAt < 0:
		return versions[currentAt : currentAt+1]
	case lastAt < currentAt:
		return nil // 日志里 last 反而更新：不猜，什么都不显示
	}
	return versions[currentAt:lastAt]
}
