# 参与 Oh MyGo Music / Contributing

[README.en.md](README.en.md) · [README.md](README.md) · [Pull Requests](https://github.com/zxbdzh/oh-mygo-music/pulls)

这是 Oh MyGo Music 的自用增强版。改动请针对本仓库的 `main`，不要把本分支特有问题提到上游。先看[开发说明](DEVELOPMENT.md)、[测试约定](AGENTS.md)和[插件接口](PLUGIN_DEVELOPMENT.md)。

- 播放问题：说明系统、架构、版本、音源是本地还是插件，以及播放、暂停、跳转后的区别。用公开样例或模拟数据，不上传歌曲、账号、Cookie 或私人列表。
- 改行为要验证用户能观察到的结果。提交前运行 `go test ./internal/...`，新增 UI 用例按约定加 `-count=5`。截图请用演示内容。文档改动核对两种语言的下载和操作说明。
- 引用外部作品请保留出处、许可和必要的[第三方声明](THIRD_PARTY_NOTICES.md)。

**English** · Target this fork’s `main`, not upstream. Identify the OS, architecture, version and source. Use mock data or a public sample, not private libraries or credentials. See [Development](DEVELOPMENT.md) and [test conventions](AGENTS.md) for checks. Preserve attribution and keep the two READMEs aligned.
