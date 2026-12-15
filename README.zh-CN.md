<p align="center"><img src="docs/images/icon.png" width="128" alt="asx 图标"></p>

<h1 align="center">asx</h1>

<p align="center"><a href="README.md">English</a> | 简体中文</p>

asx 为 macOS 上的编程 agent 本地会话建立索引，方便搜索，并在另一个 agent 或另一台电脑上接着做。

支持的 agent：Codex、Claude Code、OpenCode、Grok Build、Kimi、DeepSeek Harness、Antigravity。

![asx](docs/images/screenshot.png)

## 功能

- 跨 agent 的统一历史，按项目归类，可搜索。
- `asx read` 把旧会话的提问与结论交给 agent；内置 skill 告诉 agent 何时使用。
- 经 Tailscale 查询你的其他 Mac，不同步数据。
- 只读：从不修改 agent 文件。无遥测；不开启远程访问就不联网。

## 安装

需要 macOS 12+、Xcode 命令行工具、Go 1.26、Node 22.18+。

```bash
make install-app
```

从 `~/Applications` 打开 asx，选择项目文件夹，在设置中安装 skill。

## 使用

```bash
asx list
asx read latest
asx search "migration"
```

详见 `asx --help`。

## 开发

```bash
make dev        # 用独立的开发库运行应用
make dev-shell  # 打开一个带 asx-dev（连开发库的开发版 CLI）的 shell；exit 退出
make dev-check  # agent 更新后运行：报告 asx 还不认识的格式
make all        # 检查、测试与构建
```

见 [docs/dev.md](docs/dev.md) 与 [AGENTS.md](AGENTS.md)。

## 许可证

[MIT](LICENSE)。第三方声明：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。与所支持 agent 的厂商无关。安全问题：[SECURITY.md](SECURITY.md)。
