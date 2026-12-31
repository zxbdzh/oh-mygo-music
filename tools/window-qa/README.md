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

常驻动作也是 `qa.ps1` 的动作（实现在 `actions.ps1`，纯函数库，只由 `qa.ps1` dot-source 后调用）：

```powershell
pwsh -File tools/window-qa/qa.ps1 inspect                  # 摘要：节点数 / 正文行数 / 返回前进是否可用 / 白名单入口
pwsh -File tools/window-qa/qa.ps1 click -Label '最近播放'  # 只点侧栏白名单里的只读导航
pwsh -File tools/window-qa/qa.ps1 click -Label '更多页面'  # 更多入口的收展
pwsh -File tools/window-qa/qa.ps1 back                     # 顶部历史返回
pwsh -File tools/window-qa/qa.ps1 forward                  # 顶部历史前进
pwsh -File tools/window-qa/qa.ps1 page-down                # 主列表向下滚一屏
pwsh -File tools/window-qa/qa.ps1 page-up -Pixels 400      # 向上滚，限一屏内
```

- **白名单**：`click` 只接受 `更多页面` / `More pages`（role 必须是 `disclosure`）和
  `最近播放` / `Recently Played`（role 必须是 `button`）；都要落在侧栏区域（`x < 160`）、
  支持 `press`、未禁用、宽高为正、命中唯一、不越出内容区。侧栏导航还要求 `key` 与 `label`
  相等，同名歌单（key 是歌单 ID）因此点不到。其它按钮一律拒绝。
- **参数组合**：`click` 必须给 `-Label`；其它动作给了 `-Label` 或 `-Pixels` 直接拒绝。
  `-Pixels` 缺省按可用高度的 55% 滚一屏，给了正整数就按它滚，超过一屏（内容高的 90%）
  按一屏封顶；显式 0 或负数在发送前就报错。
- **正文行**：只算主列表里 `bounds.y >= 145` 且底边不超过内容高减 90、并且带 `posInSet`
  的行，吸顶表头、底栏和不可见行都不算。
- **滚动核对**：动作后先 `idle` 再重新取窗口与树；窗口尺寸或主列表（key/ID）变了就报错。
  成功标准是第一行 `posInSet` 变化，或同一行的 y 位移朝正确方向——小像素滚动换不了
  第一行时按位移判定。输出 `rows = [before, after]` 和 `shift`。
- **每次都重新取窗口和树**：不复用上一帧的节点 ID；`act` 按节点 ID 字符串下发。
- **跳转要证实**：`click` 最近播放、`back`、`forward` 除了窗口未换，还比对主区结构签名
  （主区 `list`/`grid`/`table`/`scroll` 与可见标题的 role+key 组合，加正文行数，只输出哈希）。
  签名没变就报「未证实跳转，请 inspect，不重试」。已经在最近播放页（按钮标了 `current`
  或主区有同名标题）时不点，输出 `skipped`。
- **更多页面**：只认 `disclosure`，点完必须真的翻转 `expanded`，输出 `expanded` 布尔值。
- **拒绝的场景**：播放器在前台、窗口已最小化（`bounds.x/y <= -30000`）、符合条件的主窗口
  不唯一、有对话框 / 菜单 / 正在输入的字段、按钮禁用、重名、越界、目标错误。脚本只走
  自动化通道，不操作系统的鼠标键盘；不确定就报错，不重试。
- **输出**：一行精简 JSON，不含歌名、账号等私有内容；没有歌也能跑。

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

- `prepare` / `start` / `serve` / `windows` / `tree` / `capture` / `compare` 只查看：
  列窗口、读控件树、截图、起停专用 Dev。
- 常驻动作（`inspect` / `click` / `back` / `forward` / `page-down` / `page-up`）会**改变
  应用的界面状态**：切到「最近播放」页、展开或收起「更多页面」、沿历史前进返回、滚动
  主列表。它们不点歌曲、不点播放、不输入文字、不改设置、不动系统鼠标键盘，也不改
  应用本身的代码与配置；改的只是这一轮验收窗口里看到的页面和滚动位置。
- 脚本链接的官方自动化插件本身还能做更多（按元素、输入、选菜单、执行脚本），本入口
  没有暴露这些能力。只在可信的本地开发环境按需启用，用完正常退出专用 Dev。
- socket 在当前用户目录下，不用 TCP；不要在共享或多用户机器上开启。
- 截图与控件树可能包含个人信息（歌名、账号、界面内容），外发前自行核对。

## 与正式版隔离

`e2e_windows.go` 只在同时满足 `e2e` 标签且**没有** `mygo_noinspector` 时才导入自动化
插件。不带 `e2e` 的普通 `go tool mygo dev` / `go build` 不编译它；发行版带
`mygo_noinspector`，插件被换成空实现，不监听 socket。
