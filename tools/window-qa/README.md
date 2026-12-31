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
pwsh -File tools/window-qa/qa.ps1 inspect                     # 摘要：节点数 / 正文行数 / 返回前进是否可用 / 侧栏入口
pwsh -File tools/window-qa/qa.ps1 click -Label '最近播放'     # 侧栏导航快捷语义
pwsh -File tools/window-qa/qa.ps1 click -Label '更多页面'     # 更多入口的收展
pwsh -File tools/window-qa/qa.ps1 click -Key play             # 任意可点控件：按 key 精确匹配
pwsh -File tools/window-qa/qa.ps1 click -Id 15956256791619451359   # 按 64 位十进制节点 ID（字符串）
pwsh -File tools/window-qa/qa.ps1 click -Label '喜欢' -Role button   # 组合按 AND 精确匹配
pwsh -File tools/window-qa/qa.ps1 click -Key play -Preview    # 只列候选 id / role / bounds 与数量，不发动作
pwsh -File tools/window-qa/qa.ps1 back                        # 顶部历史返回
pwsh -File tools/window-qa/qa.ps1 forward                     # 顶部历史前进
pwsh -File tools/window-qa/qa.ps1 page-down                   # 主列表向下滚一屏
pwsh -File tools/window-qa/qa.ps1 page-up -Pixels 400         # 向上滚，限一屏内
pwsh -File tools/window-qa/qa.ps1 type -Label '搜索' -Role comboBox -Preview   # 先只列候选，不写任何东西
pwsh -File tools/window-qa/qa.ps1 type -Label '搜索' -Role comboBox -Text '测试文字'   # 核对候选后只填空字段；非空要加 -Replace
pwsh -File tools/window-qa/qa.ps1 type -Label '搜索' -Role comboBox -Clear    # 核对候选后清空字段
pwsh -File tools/window-qa/qa.ps1 drag -Label '拖动排序：首页' -ToLabel '拖动排序：发现' -Preview  # 先只列两端候选
pwsh -File tools/window-qa/qa.ps1 drag -Label '拖动排序：首页' -ToLabel '拖动排序：发现'            # 核对候选后再真的拖
```

- **`click` 可以点任意可点控件**：`-Label` / `-Key` / `-Id` 都是字符串，至少给一个，
  组合按 AND 精确匹配；`-Role` 可选。`-Id` 全程按字符串比对，64 位十进制不会转成浮点。
  候选必须是唯一可见主窗口里、位于内容区内、未禁用、非 offscreen、有 `press`、宽高为正的
  控件。不接受坐标点击，也不发系统输入。
- **重名不猜**：命中 0 个或多于 1 个都报错，并列出可用来消歧的 `id / role`。
- **`-Preview`**：只返回 `count` 和候选的 `id` / `role` / `bounds`，不发动作，也不回
  label、key 等原文；没有匹配时返回 `count = 0`。
- **发送与核对**：普通控件按字符串 ID 发一次 `act press`；发送前重新取窗口与树确认目标
  还在且仍可按，变了就不发。发出后只报告 `sent = true`，不核对页面是否变化——打开菜单
  或弹窗不算失败，也不会重放。
- **旧快捷语义**：只给 `-Label` 且值是 `更多页面` / `More pages`（`disclosure`）或
  `最近播放` / `Recently Played`（`button`）时，仍按侧栏导航规则匹配：侧栏区域、
  `key` 与 `label` 相等，因此不会误点同名歌单；`更多页面` 点完必须真的翻转 `expanded`，
  `最近播放` 必须真的换了页。显式给了 `-Key` / `-Id` / `-Role` 就按普通控件处理。
- **⚠ 真实写入风险**：`click` 现在能按下的不只是导航按钮。喜欢、下载、订阅、投稿、
  删除、评论发送、设置开关等控件只要可点就可能被触发，点下去就是真实操作。**先跑
  `-Preview` 确认候选，再决定是否真的点**；不确定就不要点。
- **参数组合**：非 `click` / `type` / `drag` 动作给了 `-Label` / `-Key` / `-Id` / `-Role` / `-Preview` 直接拒绝；非滚动动作给了 `-Pixels` 也拒绝。
  `-Pixels` 缺省按可用高度的 55% 滚一屏，给了正整数就按它滚，超过一屏（内容高的 90%）
  按一屏封顶；显式 0 或负数在发送前就报错。
- **`type` 写可输入字段**：`-Label` / `-Key` / `-Id` 至少给一个，`-Role` 可选，组合按 AND 精确
  匹配。候选是 `textField` **或 `comboBox`**（Dev 的搜索框就是 `comboBox`），且必须带 `setValue`；
  只读、禁用、offscreen、越界、非文本控件一律拒绝。**敏感字段不写**：state 标了密码，或 key /
  label 含 password、密码、口令、secret、token、API Key、密钥、令牌、pin、验证码、
  verification、otp 的字段直接拒绝。默认只填空字段，字段已有内容必须显式加 `-Replace`；`-Clear`
  清空（与 `-Text` 互斥）。`-Text` 不能含回车或换行。
  只发一次 `act setValue`，不按回车、不发任何 key / text 输入事件；发后重新读树，**先核对还是
  同一个字段**（id / role / key / label）再比对值，不符就报错、不重试。输出只有 `id` / `role` /
  `cleared` / `sent` / `verified`，**不回显写入内容**，报错也不带原文。焦点就在本目标字段上可以
  写，焦点在别的输入字段上拒绝。
- **⚠ `-Text` 会出现在进程参数里**：`pwsh -File qa.ps1 type -Text '...'` 的命令行在任务管理器等
  地方是可见的。**不要往 `-Text` 里填密码、令牌、密钥、验证码或任何真实账号信息**，只填可公开的
  测试文字；敏感字段本来就会被拒绝。
- **`drag` 拖动**：起点 `-Label` / `-Key` / `-Id`（`-Role` 可选），终点 `-ToLabel` / `-ToKey` /
  `-ToId`（`-ToRole` 可选），两端都按 AND 精确匹配且必须各自唯一。两端只要求可见、在内容区内、
  未禁用、宽高为正，**不要求有 `press`**（可见手柄常没有）。同控件、越界、offscreen、歧义一律
  拒绝；**两端中心距离不足 5 DIP 也拒绝**——那会退化成一次误点击，按下去就是真实操作。从起点
  中心向终点中心插值 8 步，**一次 `input`** 里依次是 `pointerMove`、`pointerDown`、若干
  `pointerMove`、`pointerUp`；失败只报错、**不重放**，状态由人工核对。输出只报两端 `id` / `role`
  与 `steps`。
- **`sent = true` 只代表指针事件已发送**，不代表排序一定生效；中途失败也**不保证一定已经松手**，
  需要人工核对界面状态后再决定下一步。
- **拖动排序实例**：设置 →「界面布局 → 侧栏 → 常用入口」里的手柄标签形如 `拖动排序：首页`、
  `拖动排序：发现`。先跑
  `qa.ps1 drag -Label '拖动排序：首页' -ToLabel '拖动排序：发现' -Preview` 确认两端各命中 1 个、
  边界合理，再去掉 `-Preview` 真拖。松手即保存排序，属于真实写入。
- **`-Preview`（type / drag）**：不发任何动作，只回候选数量与 `id` / `role` / `bounds`，不回
  label、key 等原文；`type -Preview` 可以不带 `-Text`。
- **type / drag 同样先复读再发**：发送前重新取窗口与树，窗口、唯一命中与节点 `id` / `role` /
  `key` / `label` 都没变才发（type 还要加当前值）。drag 还要**窗口尺寸与两端坐标都没变**，
  变了就不发。
- **参数不混搭**：type 不接受 `-To*`，drag 不接受 `-Text` / `-Replace` / `-Clear`，其余动作
  不接受这些新参数，混搭在读树之前就拒绝。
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
- 常驻动作会**改变应用的界面状态**：`back` / `forward` 沿历史换页，`page-down` / `page-up`
  滚动主列表，`click` 会按下选中的控件，`type` 会写入文本字段，`drag` 会拖动控件。`click` 的
  可选范围是当前主窗口里任意可点控件，`type` 与 `drag` 同样会真实改变界面状态——先 `-Preview`
  因此它可能触发真实写入（喜欢、下载、订阅、删除、发送、设置开关等）——先 `-Preview`
  再点。`type` 写入的字段可能触发搜索、登录、提交等，`drag` 可能改动排序——同样先 `-Preview`。
  它们都不动系统鼠标键盘，也不改应用本身的代码与配置。
- 脚本链接的官方自动化插件本身还能做更多（按键、选菜单、执行脚本），本入口没有暴露
  这些能力：type 不发 key / text 事件、不按回车，drag 只发指针事件。只在可信的本地开发
  环境按需启用，用完正常退出专用 Dev。
- socket 在当前用户目录下，不用 TCP；不要在共享或多用户机器上开启。
- 截图与控件树可能包含个人信息（歌名、账号、界面内容），外发前自行核对。

## 与正式版隔离

`e2e_windows.go` 只在同时满足 `e2e` 标签且**没有** `mygo_noinspector` 时才导入自动化
插件。不带 `e2e` 的普通 `go tool mygo dev` / `go build` 不编译它；发行版带
`mygo_noinspector`，插件被换成空实现，不监听 socket。
