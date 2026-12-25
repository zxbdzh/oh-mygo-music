# mygo screencast 补丁

律动视频导出需要 mygo 的 WebView 帧流，而 `v0.9.0` 只暴露了逐张 `CapturePage`
（1080p 约 20fps，达不到 30fps）。这里给 mygo 加一个 CDP `Page.startScreencast`
包装：`Window.StartScreencast` / `Window.StopScreencast`，Windows 实现，
其他平台编译时通过可选接口返回不支持。

## 使用

在构建、测试和 `go tool mygo` 之前运行：

```bash
bash tools/mygo-screencast/patch.sh
```

脚本会：

1. 按 `go.mod` 里的版本复制一份 mygo 模块到 `.cache/mygo-<version>`；
2. 应用本目录下的全部补丁（`screencast`、`ui-row-height`、`glass-force`、`menu-material`、`reduce-motion`、`updater-launch`、`updater-window`）；
3. 生成 `go.work` 指向这份副本。

`ui-row-height.patch` 修的是虚拟列表的行高：`full` 原先按行自己的
max-content 宽度量高，`Fr(1)` 分列的网格行因此量得过矮（1240 宽下实测少 60 余像素），
下一段标题和上一行的卡片说明叠在一起。行本来总是按视图宽度排布，所以改成按
`rowWidth()` 量高。

`updater-window.patch` 让原生更新窗口与播放器共用唱片封套，更新说明独立滚动，下载时显示百分比。

`updater-launch.patch` 为自动更新增加启动提示选项：应用就绪后立即检查，有新版才显示窗口。
已开启自动下载安装时显示进度，跳过版本和关闭自动检查的选择仍然有效。后续检查仍在后台进行。

`reduce-motion.patch` 加了 `Context.SetReduceMotion`：应用自己要求少动时，窗口把它和
系统的「减少动效」合在一起判断，任一开启就少动，设置里的「精简动效」开关靠它。
升级 mygo 时确认 `ui/material.go` 的 `setPreferences` 仍是唯一写「少动」的地方。

`go.work`、`go.work.sum` 和 `.cache/` 都是本机构建产物，不提交。
GitHub Actions 的 test/release 工作流已经在前一步调用同一个脚本。

## 升级 mygo 时

1. 更新 `go.mod` 的 mygo 版本；
2. 重新生成补丁：以新版本模块为 `a/`、应用改动后的模块为 `b/` 做 diff；
3. 重点复查四处：公共 `window.go`、`internal/windows/window.go` 的 screencast
   字段、`internal/windows/webview.go` 的实现、`webview_keys.go` 的事件 token；
   再确认 `ui/virtual.go` 的 `full` 仍是按 `rowWidth()` 量高（上游若已修，
   删掉 `ui-row-height.patch`）；
4. 运行 `bash tools/mygo-screencast/patch.sh`，再跑
   `go test ./internal/stagevideo` 和 `go build .`。

上游如果合并了 screencast API，删除本目录、脚本调用和 `go.work`，直接使用
上游版本。
