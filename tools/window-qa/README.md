# 窗口验收操作手册（qa.ps1）

本机人工验收用。先装 Windows x64、VS C++ Build Tools 与 Windows SDK，并确认
`agent-guard`、`hc`、`pwsh`（PowerShell 7）可用。在仓库根目录执行：

```powershell
pwsh -File tools/window-qa/qa.ps1 prepare   # agent-guard status 后串行构建 capture.exe
pwsh -File tools/window-qa/qa.ps1 capture   # 已有普通 Dev 时直接截 WGC 图，不碰 socket
pwsh -File tools/window-qa/qa.ps1 start     # 退出旧 Dev 后启动专用验证 Dev
pwsh -File tools/window-qa/qa.ps1 windows   # 列窗口：id / title / kind / visible / bounds
pwsh -File tools/window-qa/qa.ps1 tree      # 主窗口控件树
pwsh -File tools/window-qa/qa.ps1 compare   # 同轮两张图：框架 capture + WGC
```

- **专用 Dev 与 socket**：`start` 后台起 `mygo-music-qa` 终端，socket 固定在
  `%LOCALAPPDATA%\mygo-music-qa\<根路径哈希8位>\sock\q.sock`，按项目隔离，不用 TCP。
  每次手动启动；旧 Dev 在跑（socket 仍被监听、`Oh MyGo Music Dev` 进程仍在、验收终端
  未结束）时 `start` 直接报错，不杀进程、不双开。
- **退出旧 Dev**：用应用自己的退出方式。只关窗口不算（可能最小化到托盘），看不到
  窗口时从托盘图标退出，等后台终端自己结束。
- **主窗口**：`tree` / `compare` 只认可见、`kind=content`、标题精确为 `Oh MyGo Music Dev`
  的窗口；`-Window <id>` 也要满足同样条件。`capture` 不接受 `-Window`。
- **两帧不是同一帧**：`compare` 的框架图走 socket、WGC 图走 `capture.exe`，先后抓取，
  内容不同属正常。截图落在 `F:/tmp/ego/shots/mygo-music/window-qa/<时间>-<随机后缀>/`。
- **出错就停**：socket 没人听、窗口不是主窗口、截图路径已存在、`hc` 探测失败都会报错
  退出，不猜、不回退默认窗口。

## 使用范围与隐私

- 脚本只做查看类动作（列窗口、读控件树、截图），但它链接的官方自动化插件本身还能
  控制应用（按元素、输入、选菜单、执行脚本）。只在可信的本地开发环境按需启用，用完
  正常退出专用 Dev。
- socket 在当前用户目录下，不用 TCP；不要在共享或多用户机器上开启。
- 截图与控件树可能包含个人信息（歌名、账号、界面内容），外发前自行核对。

## 与正式版隔离

`e2e_windows.go` 只在同时满足 `e2e` 标签且**没有** `mygo_noinspector` 时才导入自动化
插件。不带 `e2e` 的普通 `go tool mygo dev` / `go build` 不编译它；发行版带
`mygo_noinspector`，插件被换成空实现，不监听 socket。
