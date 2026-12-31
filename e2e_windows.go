//go:build e2e && !mygo_noinspector && windows

package main

// 仅供窗口验收的专用 Dev 构建链接官方自动化插件：
//   GOFLAGS=-tags=e2e pwsh -File tools/window-qa/qa.ps1 start
//
// 插件只在本文件参与构建时存在，所以普通 `go tool mygo dev` 与 `mygo build`
// 发行版（带 mygo_noinspector）完全不链接它。插件的 init 早于 main，
// 因此窗口一打开就能被 socket 接上；是否监听仍只看 MYGO_AUTOMATION，
// 由 qa.ps1 固定成用户私有短路径，不继承外部值、不用 TCP。
import _ "github.com/egoist/mygo/plugins/automation"
