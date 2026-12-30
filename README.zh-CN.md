<p align="center"><img src="docs/images/icon.png" width="128" alt="asx 图标"></p>

<h1 align="center">asx</h1>

<p align="center"><a href="README.md">English</a> | 简体中文</p>

asx 为本机编程 agent 的会话建立索引，方便搜索，并在另一个 agent 或另一台电脑上接着做。

支持的 agent：Codex、Claude Code、OpenCode、Grok Build、Kimi、DeepSeek Harness、Antigravity、Pi。

![asx](docs/images/screenshot.png)

## 功能

- 跨 agent 的统一历史，按项目归类，可搜索。
- `asx read` 把旧会话的提问与结论交给 agent；内置 skill 告诉 agent 何时使用。
- 经 Tailscale 查询你的其他电脑，不同步数据。
- 只读：从不修改 agent 文件。无遥测；不开启远程访问就不联网。

## 平台

| 平台 | 内容 | 下载文件 |
|---|---|---|
| macOS 12+（Apple 芯片、Intel） | 菜单栏应用与 `asx` 命令 | `asx-<版本>.dmg` |
| Windows 10/11（x64） | 托盘应用与 `asx` 命令 | `asx-<版本>-windows-amd64.zip` |
| Linux（amd64、arm64） | 仅 `asx` 命令 | `asx-<版本>-linux-<架构>.tar.gz` |

## 安装

macOS 与 Linux：

```bash
curl -fsSL https://github.com/zz-big/agents_session/releases/latest/download/install.sh | sh
```

Windows，在 PowerShell 中：

```powershell
irm https://github.com/zz-big/agents_session/releases/latest/download/install.ps1 | iex
```

脚本下载适合本机的最新版本，校验 SHA-256 后安装：

- **macOS**：App 装到 `~/Applications`；如果只在 `/Applications` 里有旧版，就更新那一份。同时建好 `asx` 命令的链接。
- **Windows**：App 装到 `%LOCALAPPDATA%\Programs\asx`，并加入开始菜单。打开 App 时会装好 `asx` 命令。
- **Linux**：安装 `asx` 命令与 skill。

`asx` 命令放在 `~/.local/bin`。如果终端找不到它，把这个目录加入 `PATH`。

### 开始使用

- **macOS 与 Windows**：打开 asx，选择项目文件夹，在设置中安装 skill。Windows 需要 Microsoft Edge WebView2 Runtime，Windows 11 与大多数 Windows 10 已自带。
- **Linux**：没有桌面应用。选择项目并持续更新索引：

  ```bash
  asx projects add ~/code/my-project
  asx capture --watch
  ```

### 更新

asx 不会自动检查更新。“设置 → 关于”显示当前版本，并有[最新版本](https://github.com/zz-big/agents_session/releases/latest)的链接；在终端用 `asx --version` 查看。

更新时先退出 asx（Linux 上停掉 `asx capture --watch`），再运行一次安装命令，然后重新打开。`~/.asx` 里的设置会保留。个别版本会从 agent 自己的文件重建索引；agent 已删掉原始文件的会话无法重建。

### 卸载

- **macOS 与 Windows**：在“设置 → 通用”点“卸载”，可选择同时删除数据。macOS 的 App 会把自己移到废纸篓；Windows 上之后要手动删除应用文件夹和开始菜单里的 asx。
- **Linux**：删除 `~/.local/bin/asx`、`~/.agents/skills/asx` 和 `~/.claude/skills/asx` 链接；不要数据时再删 `~/.asx`。

<details>
<summary>手动安装</summary>

在本仓库 GitHub 页面的 **Releases** 里，从最新发布下载对应平台的文件；每个文件旁有 `.sha256` 可校验。

- **macOS**：打开 `.dmg`，把 asx 拖进“应用程序”。App 没有经过苹果公证，下载来的副本首次打开会被拦截：关掉警告，到“系统设置 → 隐私与安全性”点“仍要打开”。
- **Windows**：把 ZIP 解压到任意文件夹，打开 `asx-app.exe`；`asx.exe` 要留在同一文件夹。应用没有签名，SmartScreen 可能拦截：点“更多信息 → 仍要运行”。
- **Linux**：

  ```bash
  tar xzf asx-<版本>-linux-<架构>.tar.gz
  cd asx-<版本>-linux-<架构>
  install -Dm755 asx ~/.local/bin/asx
  install -Dm644 SKILL.md ~/.agents/skills/asx/SKILL.md
  mkdir -p ~/.claude/skills && ln -sfn ~/.agents/skills/asx ~/.claude/skills/asx
  ```

</details>

## 使用

```bash
asx list
asx read latest
asx search "migration"
```

详见 `asx --help`。

## 从源码构建

需要 Go 1.26、Node 22.18+ 与 GNU Make，另外：

| 平台 | 还需要 | 构建与安装 |
|---|---|---|
| macOS | Xcode 命令行工具 | `make install-app` 把 `asx.app` 装到 `~/Applications` |
| Windows | 提供 Make 的 Git Bash 或 Cygwin；竞态测试需要 MinGW-w64 GCC | `make app` 把 ZIP 写到 `bin/release` |
| Linux | 竞态测试需要 GCC | `make install` 把 `asx` 装到 `~/.local/bin` 并安装 skill |

在 macOS 上也可以只用 `make install` 安装命令与 skill。

## 开发

开发版叫 `asx-dev`，使用独立的库 `~/.asx-dev`；它和 asx 读同一份 agent 文件，从不写入。

```bash
make dev         # 运行开发版应用 asx-dev（macOS、Windows）
make dev-shell   # 打开一个带 asx-dev 命令的 shell；exit 退出
make dev-check   # agent 更新后运行：报告 asx 还不认识的格式
make all         # 前端检查、vet、竞态测试与构建
make stack-test  # 在假的 agent 目录上端到端测试
```

全部命令、CI 与发布见 [docs/dev.md](docs/dev.md)，代码规则见 [AGENTS.md](AGENTS.md)。

## 许可证

[MIT](LICENSE)。第三方声明：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。与所支持 agent 的厂商无关。安全问题：[SECURITY.md](SECURITY.md)。
