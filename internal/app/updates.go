package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"mygo-music/internal/buildinfo"
	"mygo-music/internal/i18n"
	"mygo-music/resources"
)

// The update plugin's check and preferences, which tests swap: they don't
// use the plugin, whose functions panic without it.
var (
	checkForUpdates    = updater.CheckForUpdates
	updateChecks       = updater.AutomaticChecks
	setUpdateChecks    = updater.SetAutomaticChecks
	updateDownloads    = updater.AutomaticDownloads
	setUpdateDownloads = updater.SetAutomaticDownloads
	lastUpdateCheck    = updater.LastCheck
	availableUpdate    = updater.AvailableVersion
)

// useUpdater checks GitHub's releases for a new version at launch
// and then once a day, and offers it in an update window of native UI, in the
// listener's language as the app starts: the plugin takes it once. It must run
// before App.Run.
func (a *app) useUpdater() {
	tag := "en"
	if i18n.Language() == i18n.Chinese {
		tag = "zh-Hans"
	}
	words := updater.Strings{
		Available:          T("A new version of %[1]s is available"),
		AvailableMessage:   T("Current version %[3]s    →    New version %[2]s"),
		ReleaseNotes:       T("What's New"),
		AutomaticDownloads: T("Automatically download and install future updates"),
		Skip:               T("Skip this version"),
		RemindLater:        T("Remind me later"),
		Install:            T("Update now"),
		UpToDate:           T("You’re up to date"),
		UpToDateMessage:    "%[1]s %[2]s",
		Ready:              T("Update installed"),
		ReadyMessage:       T("%[1]s %[2]s will run the next time you open the app."),
		Relaunch:           T("Restart now"),
		Error:              T("Update failed"),
	}
	mygo.Use(updater.New(updater.Options{
		Language: tag, PromptAtLaunch: true, Icon: resources.SmallIcon,
		Strings: map[string]updater.Strings{tag: words},
	}))
	a.updates = true
	// 直连 GitHub 之外再接两路镜像：国内直连常常超时或极慢，
	// 换源只影响"从哪取字节"，签名校验仍按构建时的公钥做。
	if repo := strings.TrimSpace(buildinfo.Repository()); repo != "" {
		mygo.Updater.SetSource(mirrorSource{repo: repo})
	}
	// A check or an answer in the update window changes what the settings
	// show.
	updater.OnChange(func() {
		bump(a.updaterRev)
	})
}
