# asx

[English](README.md) | 简体中文

不管之前在哪个编程 agent 里做的，都能找回并接着做。

asx 把 Codex、Claude Code、OpenCode、Grok Build（原 Cursor）、Kimi、DeepSeek Harness 的本地会话采集进 Mac 上的一个 SQLite 库。你可以在桌面应用里翻看和搜索；任何 agent 都能用 `asx read` 读另一个 agent 的旧会话，换 agent、换电脑都不用从头来。

## 能做什么

- **所有 agent 一份历史**：按你选的项目文件夹归类各 agent 的会话。
- **在 agent 之间交接**：装上 skill 后，agent 知道何时调用 `asx read`，拿到的是“之前要做什么、得出了什么”，不是整份记录。
- **桌面应用加命令行**：应用里阅读、搜索、导出；命令行有 `list`、`search`、`read`、`stats`、`export`。
- **自己的其他 Mac**：经 Tailscale 查询另一台电脑上的会话，不同步任何数据。

## 隐私

- **agent 数据只读**：不写、不移动、不删除 agent 的文件和设置，不运行 agent，不装 hook。唯一会加进 agent 目录的是 asx 自己的 skill，且只在你要求时。
- **默认不出本机**：无遥测、无更新检查、不开端口。只有你开启远程查询时才联网，且只放行你自己 Tailscale 账号的设备。
- **只采你选的**：没选项目文件夹就什么都不采。
- **输出默认脱敏**：`asx read` 和搜索摘要默认隐藏凭据（[说明](docs/privacy.md)）。

库在 `~/.asx`，只存派生数据；删掉它不会丢失 agent 那边还在的任何东西。

## 安装

暂无预编译版本，需要从源码构建。需要 macOS 12+、Xcode 命令行工具、Go 1.26、Node 22.18+。

```bash
make install-app   # 构建 asx.app 并装到 ~/Applications
```

从 `~/Applications` 打开 asx。首次启动时它会把 `asx` 命令链接到 `~/.local/bin`（那里还没有时），在设置里可以给 agent 装上 asx skill。`make uninstall-app` 卸载。

这个应用只做了本机签名、没有公证，请在要运行它的那台 Mac 上构建。只要命令行的话，`make install` 把 `asx` 装到 `~/.local/bin` 并装上 skill，`make uninstall` 撤销。

## 使用

在应用里选好项目文件夹，就可以翻看和搜索。命令行：

```bash
asx projects add ~/code/my-project   # 选要采集的项目
asx capture                          # 采集一次（应用运行时会持续采集）
asx list --here                      # 本目录的会话，最新在前
asx read latest~1 --here             # 上一个会话要做什么、得出了什么
asx search "migration"
```

全部命令见 `asx --help`。远程查询：在一台 Mac 的应用设置里打开“允许访问”（或运行 `asx remote serve`），然后在另一台上 `asx remote add <名称>`、`asx list --machine <名称>`。

## 开发

开发命令用独立的库 `~/.asx-dev/`，读同一份 agent 数据，只读：

```bash
make dev          # 用开发库启动应用
make dev-shell    # 进入一个 asx 用开发库的 shell
make all          # 前端检查、vet、race 测试与构建
make stack-test   # 用假数据跑端到端测试
```

更多命令见 [docs/dev.md](docs/dev.md)，文档索引见 [docs/README.md](docs/README.md)，改代码的规则见 [AGENTS.md](AGENTS.md)。

## 许可证

[MIT](LICENSE)。移植的代码与内置的 agent 图标列在 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。asx 与它读取的各 agent 的厂商无关，也未获其认可；名称与图标归各自所有者。

安全问题请按 [SECURITY.md](SECURITY.md) 报告。
