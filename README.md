<div align="center">

<img src=".github/assets/readme/banner.png" width="100%" alt="Oh MyGo Music：让音乐，回到主角。" />

# Oh MyGo Music

**让音乐，回到主角。**

把本地音乐文件夹加进来，选一首歌，打开同步歌词。<br />
想听播客、电台或在线歌单？装上对应插件，再切换音源。

**简体中文** · [English](README.en.md)

[下载最新版本](https://github.com/zxbdzh/oh-mygo-music/releases/latest) · [当前体验](#当前体验) · [快速开始](#快速开始) · [更新记录](FORK_CHANGELOG.md) · [常见问题](#常见问题)

[![Release](https://img.shields.io/github/v/release/zxbdzh/oh-mygo-music?style=flat-square&color=ef4452&label=release)](https://github.com/zxbdzh/oh-mygo-music/releases/latest)
[![Windows](https://img.shields.io/badge/Windows-x64%20%7C%20ARM64-242428?style=flat-square)](#下载)
[![Go](https://img.shields.io/badge/Go-native%20UI-242428?style=flat-square&logo=go&logoColor=white)](https://github.com/egoist/mygo)
[![License](https://img.shields.io/badge/license-AGPL--3.0-242428?style=flat-square)](LICENSE)
[![GitHub stars](https://img.shields.io/github/stars/zxbdzh/oh-mygo-music?style=flat-square&color=ef4452)](https://github.com/zxbdzh/oh-mygo-music/stargazers)

</div>

> 项目源自 [egoist / MyGo Music](https://github.com/egoist/mygo-music)，在原生桌面体验的基础上持续改进与扩展。感谢原项目与贡献者。

<img src=".github/assets/readme/now-playing.png" width="100%" alt="正在播放界面：左侧专辑封面和播放控制，右侧同步高亮歌词。" />

<p align="center"><sub>界面示例；歌曲、歌手与封面均为演示数据。</sub></p>

## 当前体验

近期变化见[更新记录](FORK_CHANGELOG.md)和[发行说明](https://github.com/zxbdzh/oh-mygo-music/releases)。

- **把听歌变成一种享受。** 同步歌词、歌词舞台、封面墙，以及封面、黑胶与磁带三种播放器样式。
- **做其他事，也能随手控歌。** Windows 全局快捷键支持播放／暂停、前后切歌、音量、静音、收藏和窗口显隐，可录制、自定义，并提示冲突。
- **把熟悉的音乐收藏留在手边。** 播放本地音频，读取标签、封面与 `.lrc` 歌词，按歌曲、专辑、歌手浏览，也能管理歌单和收藏。
- **按你的需要扩展。** 通过插件接入更多音乐来源、播客、电台与页面；支持从 GitHub、本地目录或 ZIP 安装。
- **照顾每一次播放。** 音频缓存、暂停与跳转时的淡化、响度归一化，以及播放状态恢复。
- **保留原生桌面体验。** 主界面由 Go 与 [MyGo](https://github.com/egoist/mygo) 渲染，提供托盘与中英文界面。

## 下载

**[前往 GitHub Releases 下载最新版本 →](https://github.com/zxbdzh/oh-mygo-music/releases/latest)**

目前提供 **macOS Apple 芯片与 Intel `.dmg`**，以及 **Windows x64 与 ARM64** 安装包。macOS 包未经 Apple 公证，首次打开可能需要在系统设置中确认。平台、架构和版本以最新发行页为准。

| 你的设备 | 在发行页中选择 |
| --- | --- |
| Apple 芯片 Mac | 名称含 `arm64` 的 `.dmg` |
| Intel Mac | 名称含 `amd64` 的 `.dmg` |
| 大多数 Intel / AMD Windows 电脑 | 名称含 `amd64` 的 `.exe` 安装包，或对应的 `.tar.gz` 压缩包 |
| Windows ARM 设备 | 名称含 `arm64` 的 `.exe` 安装包，或对应的 `.tar.gz` 压缩包 |

首次从原项目切换，请手动安装 Oh MyGo Music；后续更新从本仓库获取。

## 快速开始

1. **装好播放器。** 从上方选择对应设备的安装包。
2. **添加音乐。** 在侧边栏「插件」的「本地文件」卡片点击「添加文件夹…」，选中存放音乐的目录，扫描后回到主界面选歌播放。使用其他音乐来源时，先在「插件」页安装并启用对应插件，按提示完成登录或配置，再回到主界面切换到对应来源。
3. **让它更顺手。** 在「设置 → 快捷键」开启全局快捷键，再按自己的习惯修改键位。

全局快捷键默认关闭，开启后在播放器运行期间生效；窗口隐藏时仍可控歌，退出程序后失效。

<details>
<summary><strong>查看默认快捷键</strong></summary>

| 操作 | 默认快捷键 |
| --- | --- |
| 播放 / 暂停 | `Ctrl + Alt + P` |
| 上一首 / 下一首 | `Ctrl + Alt + ←` / `Ctrl + Alt + →` |
| 增大 / 减小音量 | `Ctrl + Alt + ↑` / `Ctrl + Alt + ↓` |
| 静音 / 恢复音量 | `Ctrl + Alt + M` |
| 收藏 / 取消收藏 | `Ctrl + Alt + L` |
| 显示 / 隐藏主窗口 | `Ctrl + Alt + H` |

每项都可以单独停用；也可以录制新键位或恢复默认设置。

</details>

## 换一种方式，听同一首歌

<img src=".github/assets/readme/player-styles.png" width="100%" alt="播放器样式对比：封面、黑胶唱机与磁带。" />

从沉浸歌词到复古播放器，让熟悉的歌多一点现场感。

<details>
<summary><strong>看看歌单界面</strong></summary>

<img src=".github/assets/readme/playlist.png" width="100%" alt="浅色歌单界面：侧边导航、歌单封面、歌曲列表与底部播放栏。" />

</details>

## 编程助手

在「设置 → 编程智能体」里开启「允许编程智能体控制音乐」，选择要接入的 [MCP](https://modelcontextprotocol.io) 客户端。打开新会话，先问一句「现在放的是什么？」。助手还可以搜索、点歌、读歌词、收藏和建歌单，请只接入可信的客户端。关闭开关即可停用。

**手动接入**：在「其他智能体」下点「复制 JSON」，合并到客户端的 MCP 配置，或直接使用该处显示的命令。它会用当前安装的播放器路径和 `mcp` 参数启动服务，不用猜安装目录。第一次调用会在后台打开程序，通过本机套接字通信。

助手拿到的都是 `track:local:42`、`playlist:netease:123` 这样的引用，可以直接传给其它工具；内置的提示词在 Claude Code 里以 `/mcp__mygo-music__vibe` 这类命令出现。

<a id="plugins"></a>

## 插件

打开侧边栏的「插件」，在「已安装」页签点击 **+**，可以从 GitHub 仓库、本地目录或 ZIP 安装插件；「社区」页签列出 GitHub 上公开的插件，可以直接搜索并一键安装。插件可以提供账号、搜索、歌单、歌词、播客、电台等能力，具体以插件实现为准。

可从[原项目的插件目录](https://mygo-music.egoist.dev/plugins)找起，该目录由原项目维护。安装前请核对插件要求，具体兼容性以当前版本的[发行说明](https://github.com/zxbdzh/oh-mygo-music/releases/latest)为准。

想开发插件？从[示例插件](examples/demo-plugin)开始，完整的接口、设置控件、国际化、权限和发布说明见[插件开发文档](PLUGIN_DEVELOPMENT.md)。

<details>
<summary><strong>支持的音频格式</strong></summary>

MP3、FLAC、Ogg Vorbis、WAV，以及 `.m4a` / `.aac` 中受支持的 ALAC、FLAC 或 AAC 音频。支持读取本地标签、专辑封面和 `.lrc` 歌词。

</details>

<a id="build"></a>

<details>
<summary><strong>从源码构建</strong></summary>

项目的 Go 版本要求见 [go.mod](go.mod)。

```bash
git clone https://github.com/zxbdzh/oh-mygo-music.git
cd oh-mygo-music
go tool mygo dev       # 开发运行
go tool mygo build     # 构建发行包
go test ./internal/... # 运行测试
```

更多构建与播客转写运行库维护说明见[开发文档](DEVELOPMENT.md)。

</details>

## 常见问题

<details>
<summary>只听硬盘里的歌，需要登录吗？</summary>

不用。打开「插件 → 本地文件」，添加音乐文件夹，等扫描完成即可。在线音源是否需要登录由插件决定。

</details>

<details>
<summary>装了插件，为什么还找不到歌？</summary>

先核对插件是否已启用、是否需要登录或配置，再回到主界面切到对应音源。搜索、歌词和歌单能力以这个插件的支持情况为准。

</details>

<details>
<summary>下载页有好几种文件，第一次安装选哪个？</summary>

按设备架构选 Windows 的 `.exe` 或 Mac 的 `.dmg`。`.delta` 是从特定旧版本升级用的差分文件，不能当安装器。

</details>

## 一起把它做得更好

本仓库未开放 Issues。想修复问题、改文档或完善插件示例，请先看[贡献指南](CONTRIBUTING.md)和[已有 PR](https://github.com/zxbdzh/oh-mygo-music/pulls)。请勿附带登录信息、私人歌单或音乐文件。

如果它让你的日常听歌更舒服，欢迎点个 **Star**，也分享给同样喜欢音乐的朋友。

## 致谢与许可

- 歌词舞台的流光、云阶、倾诉、心象和浮名参考了 chthollyphile 与 Folia 贡献者的作品。[Folia v0.8.2](https://github.com/chthollyphile/folia-major/tree/v0.8.2)

- [egoist / MyGo Music](https://github.com/egoist/mygo-music) — 上游播放器、界面与插件生态。
- [MyGo](https://github.com/egoist/mygo) — 原生桌面界面框架。
- [folia-major](https://github.com/chthollyphile/folia-major) — 歌词舞台动画的参考来源。
- [mytv-android / myMusic](https://github.com/mytv-android/myMusic)（AGPL-3.0，与本项目相同）— 封面墙和部分交互的参考来源。以下参考与移植部分按同一许可证使用：
  - 封面墙：模板拼贴版式、192 种放大重排表（原样照抄）、镜头与卡片弹簧参数、大卡布局与按钮反馈、四档封面染色（默认中档）、关灯、换歌配色过渡和两层光晕背景；
  - 封面墙信息与操作：队列位置与来源胶囊、下一首播放提示、底部设置抽屉、回到正在播放、Ctrl+滚轮按鼠标位置缩放；
  - 聚合漫游：权重档位文案（普通/较多/更多）与「来源：错误」的提示格式；
  - 更新：多源更新镜像与卡顿换源的判定；
  - 历史版本：歌词律动样式曾移植自 myMusic，后续已回退并从当前代码移除。
- [NeteaseCloudMusic-Audio-Recognize-Reverse](https://github.com/XiaoMengXinX/NeteaseCloudMusic-Audio-Recognize-Reverse) — 纯 Go 的网易云识曲指纹兼容实现（GPL-3.0），听歌识曲在本机用它计算指纹；不包含 NetEase 插件的 JS/WASM 资产。

本项目基于 **AGPL-3.0** 开源，详见 [LICENSE](LICENSE)。第三方组件与许可说明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
