<p align="center"><img src="docs/images/icon.png" width="128" alt="asx 图标"></p>

<h1 align="center">asx</h1>

<p align="center"><a href="README.md">English</a> | 简体中文</p>

asx 为 macOS 与 Windows 上的编程 agent 本地会话建立索引，方便搜索，并在另一个 agent 或另一台电脑上接着做。

支持的 agent：Codex、Claude Code、OpenCode、Grok Build、Kimi、DeepSeek Harness、Antigravity。

![asx](docs/images/screenshot.png)

## 功能

- 跨 agent 的统一历史，按项目归类，可搜索。
- `asx read` 把旧会话的提问与结论交给 agent；内置 skill 告诉 agent 何时使用。
- 经 Tailscale 查询你的其他电脑，不同步数据。
- 只读：从不修改 agent 文件。无遥测；不开启远程访问就不联网。

## 安装

### macOS

需要 macOS 12 或更高版本。

1. 在本仓库 GitHub 页面的 **Releases** 下载 `.dmg`，打开后把 asx 拖进“应用程序”。
2. 打开 asx。它没有经过苹果公证，首次打开会被 macOS 拦截：关掉警告，到“系统设置 → 隐私与安全性”点“仍要打开”。
3. 选择项目文件夹，在设置中安装 skill。

asx 会把命令链接到 `~/.local/bin/asx`；如果 `PATH` 里没有 `~/.local/bin`，需要自己加上。asx 不检查更新：更新时先从菜单栏退出，再用新下载的 App 替换。

卸载：在“设置 → 通用”点“卸载”，可选择同时删除数据；App 会被移到废纸篓。

也可以自己编译，需要 Xcode 命令行工具、Go 1.26、Node 22.18+：

```bash
make install-app  # 装到 ~/Applications
```

### Windows

需要 Windows 和 Microsoft Edge WebView2 Runtime。使用 Go 1.26、Node 22.18+ 与 Git Bash 或 Cygwin 下的 GNU Make 从源码构建。

```bash
make app
```

解压 `bin/release` 里的 ZIP，在同一目录保留 `asx-app.exe` 与 `asx.exe`。打开桌面应用，选择项目，在设置中安装 skill。应用在 `~/.local/bin` 生成命令启动脚本，该目录需加入 `PATH`。卸载时在“设置 → 通用”点击“卸载”，退出后移除便携应用目录。

## 使用

```bash
asx list
asx read latest
asx search "migration"
```

详见 `asx --help`。

## 开发

```bash
make dev        # 运行开发版应用 asx-dev，用独立的库
make dev-shell  # 打开一个带 asx-dev 命令的 shell；exit 退出
make dev-check  # agent 更新后运行：报告 asx 还不认识的格式
make all        # 检查、测试与构建
```

见 [docs/dev.md](docs/dev.md) 与 [AGENTS.md](AGENTS.md)。

## 许可证

[MIT](LICENSE)。第三方声明：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。与所支持 agent 的厂商无关。安全问题：[SECURITY.md](SECURITY.md)。
