# J 第一批实现报告

日期：2026-11-29。J0-A 已实现；J0-B 工程与假数据读取页面已实现一部分，真实 Wails 绑定未开始；J1/J2 未完成。

## 行为与职责

- 模块划分与分阶段接入顺序先更新到 [设计第 12 节](../desktop-ui.md#12-前端模块与数据所有权) 和 [J 规范](J-desktop-ui.md)，然后实现第一批。
- `frontend/src/features/sessions/history.ts` 独立拥有当前会话事实、每种条目的 cursor/覆盖/错误、请求代次和取消；调用方不处理翻页重试或迟到响应。按原始位置完整覆盖，接受零起始 Seq，失败原 cursor 重试，刷新使全部类型失效，dispose 释放持有数据。
- `timeline.ts` 纯转换组织连续时间线；工具结果仅按同轮显式位置关联。调用未覆盖完时保留关联待确认的结果，覆盖完成仍无关联时也保留正文；未知结果不变成成功或正在执行。
- React `useHistory` 拥有启动/销毁、主正文与过程加载策略，组件只观察不可变快照。纯读取投影统一派生可见 turn 与所有已请求类型的错误反馈；Reader 负责滚动、工具展开、右侧信息及展示；app 只保存一次选择与定位意图，从它派生选中会话，不复制会话事实。
- 项目浏览只对假边界的完整小集合按精确 Cwd 分组，混合 provider；不是全库遍历或对不完整后端页伪造项目索引。搜索保留原始 0/nullable 位置，高亮返回字面文本节点，不生成不可信 HTML。
- `bridge/demo` 是明确的假外部边界，无真实接口失败时的自动降级。中文界面和示例内容在根 `i18n`；官方标识本地打包。读取正文先安全显示原文，Markdown、高亮库与其余原型交互没有在这批全部迁入。
- 工程精确锁定 React/ReactDOM、TypeScript、Vite 与 React 类型。最终许可证只有 MIT、Apache-2.0、ISC、BSD-3-Clause。用户批准最小依赖与精确生成目录检查，并批准因许可证换用 Vite 7.3.1；移除非必要 React 构建插件，未引入 UI/AI 组件体系或全局状态库。
- 统一构建按 typecheck → 前端测试 → 清理重建 dist → Go vet/race/build；并行 make 不提前嵌入旧前端。已跟踪的占位 dist 文件移出索引，生成目录忽略，Go embed 只消费本次源码生成的产物。

## 已执行验收

| 验收项 | 实际测试或步骤 | 结果 |
|---|---|---|
| 原始 0、空文本和相同正文不同身份 | `history.test.mjs`: `zero-based positions, null text and identical text keep distinct identities` | 通过 |
| 独立类型 cursor 与覆盖 | `each kind owns its cursor and completion; complete streams do not read again` | 通过 |
| 完整覆盖更新与清除旧工具关联 | `overlapping identities are replaced as complete records without text deduplication`；`replacement without tool metadata removes a stale association` | 通过 |
| 失败保留正文和原 cursor、同步边界异常可重试 | `load failure retains content and retries the failed cursor`；`synchronously thrown boundary errors release the request slot for retry` | 通过 |
| 并发同查询不重复请求 | `concurrent loads of the same stream share one request` | 通过 |
| 刷新失效、迟到成功和失败不覆盖新查询 | 两个 `refresh aborts old requests and ignores late ...`；`superseded request completion cannot release a newer in-flight request`；`refresh invalidates every stream, tool link and previously complete coverage` | 通过 |
| 取消销毁与边界所有权 | `disposed readers abort in-flight work, release records and reject new loads`；`reader copies boundary records and exposes immutable snapshots` | 通过 |
| 非法页原子拒绝与 cursor 循环 | `malformed pages do not partially commit records or advance the cursor`；`invalid kinds, unsafe or negative positions and foreign metadata fail at the boundary`；`cursor loops fail with context while preserving the last successful page` | 通过 |
| 工具乱序、未知结果、跨轮不得关联 | `tool results use explicit same-turn links, including reverse completion order`；`unmatched results survive; incomplete call coverage does not claim no association`；`equal item numbers in different turns never cross-link; absent complete results stay missing` | 通过 |
| 单独展开结果的失败可见、隐藏推理无空 turn | `reading projection exposes individually requested result failures with full process hidden`；`hidden reasoning does not leave phantom turn anchors or hide the empty view` | 通过；读取投影由纯时间线模块统一派生 |
| 精确假目录与身份、搜索位置和字面高亮 | `navigation.test.mjs` 的三项行为测试 | 通过 |
| 假边界跨页到时间线、命中到原始消息、失败不回落默认数据 | `demo.test.mjs` 的三项公开入口集成测试 | 通过 |
| 标题/元数据注入不执行、不产生远程图片元素 | `components/render.test.mjs`: `untrusted session titles are text, with only bundled provider images rendered`；`reader header escapes untrusted metadata before any message request` | 通过；为 SSR 检查，不代替浏览器网络与事件检查 |
| 中文生成目录例外不放宽源码检查 | `TestCJKGeneratedFrontendBoundary`；在隔离副本去掉例外，确认该测试失败，再恢复实现 | 通过；原始扫描行为被反例拒绝 |
| 干净及已有产物连续构建 | 两个完整临时 Git 工作副本各执行两次 `make -j4 all`；每次后检查预先放入的旧资产已删除、页面不含旧占位 | 四次通过 |
| 假主目录采集链路 | 在隔离工作副本执行 `make stack-test`：种子、采集、标题/正文搜索、拒绝第二写进程 | 通过；没有清理项目现有 `.local/dev` |
| 完整项目检查 | `make all`，包含前端 typecheck、29 项前端检查（27 行为/集成 + 2 组件）、Go vet/race/build | 通过 |
| 补丁空白 | `git diff --check` | 通过 |

实际命令通过 PATH 选择已安装的 Homebrew Node 22.23.1；应用内置签名 Node 24 无法加载 Rollup 原生模块，未修改其签名或系统安全设置。构建支持 Node >=22.18。Node 类型擦除不代替 tsc；完整 `make all` 同时执行二者。许可证通过 lockfile 和安装包元数据核查；被移除的 MPL/CC-BY 依赖不在最终依赖图中。

临时工作副本中的第一次验收因测试夹具只创建了 `.git/info`、不是完整 Git 仓库，导致 Go VCS 版本戳失败；已改为完整临时仓库并重跑四次。没有为此修改产品的 Go 构建标志或关闭版本戳。

## 人工检查与未交付边界

| 人工项 | 后续步骤 | 本次结果 |
|---|---|---|
| 真实 Wails 调用 | 获批读取边界后，隔离假主目录启动 App，实际 List → Get → Items → Search | 未验证；没有接口接线 |
| 宽窄窗口、浅深色、长消息、滚动与 turn、工具展开、焦点/IME | 在真实 WebView 逐项操作并记录 | 未验证；SSR 和核心测试不能替代 |
| 浏览器内容安全、离线、远程资源阻断 | 恶意正文与 URL 输入后观察实际请求/事件 | 未验证；当前正文为 React 字面文本，没有 HTML/Markdown 执行入口 |
| 大库/超长单条性能与有界缓存 | 注入明确规模假库，测时延、内存与离开后释放 | 未测量，不承诺指标 |

这批尚未实现：真实 List/Get/Items/Search 绑定、后端项目索引、全局搜索异步分页、搜索返回位置缓存、完整阅读位置恢复、所有独立原型交互迁移、Markdown、统计/采集/诊断/配置/导出页面。没有发布空壳入口，不把 J0 结构化读取核心或假数据页面称为 J1 完成。

共享 Go 接口、schema、provider、CLI、golden 均未改变；没有新增 Go 包。唯一架构检查变动是已经批准的精确生成目录语言检查及反例测试。读取 facade、DTO 和新的 app → model 依赖只写在 [待审提案](J-read-boundary-review.md)，尚未实现，待用户审核后继续。没有读取真实 agent 数据，没有运行 agent 程序，没有提交。

## 侧边栏修订追加（2026-11-29）

本轮移除独立图标轨道和 provider 筛选排，项目树直接放入约 260px 侧边栏；侧栏收起/恢复位于窗口左上角，移除阅读头部重复开关。设置移入底部原生 popover，提供跟随系统/浅色/深色；不显示虚构账号。应用壳 Sidebar 拥有顶栏与设置，SessionBrowser 不再拥有壳层标题；app、SSR 测试的组件参数一并更新。所有 UI 文案继续放 i18n，未增加依赖。

「＋」现在打开 ProjectPicker，默认不勾选，只有选中后可查看相应示例项目；说明明确它不连接真实数据、不启动采集。窗口仍使用原生系统按钮和全尺寸内容，局部避让，不恢复整条顶部空白。侧栏开关只改变布局，不卸载阅读器；搜索与项目树在切换时保留组件状态。

新增三个公开组件检查：`application shell exposes sidebar controls and settings without a separate icon rail`、`closed sidebar hides its contents and keeps an explicit expand control`、`project picker starts unselected and identifies its action as a preview`。前端检查共 32 项（27 行为/集成 + 5 组件）。类型检查、前端测试、make all、git diff --check 通过；重启隔离假数据 App 以供用户查看。SSR 不执行原生弹窗事件，实际浮层焦点、宽窄窗口、菜单点击与颜色显示未完成人工视觉验收。真实项目发现、持久化和采集范围限制未实现，Go 共享接口与数据契约未修改。

## 窄栏保留修正追加（2026-11-29）

根据用户补充截图，修复此前误删应用窄栏的问题：恢复 52px 窄栏，保留已实现首页及底部设置；中间项目列表独立收起，窄栏和设置不随之隐藏。App 组合根拥有首页导航，Sidebar 拥有窄栏与项目栏外壳；没有 Go 接口、依赖或采集语义变更。

将旧的“两栏无窄栏”验收改为用户确认的三栏行为；`application shell keeps the navigation rail separate from the collapsible project sidebar` 与 `closing the project sidebar keeps the navigation rail and expand control` 在修复前均失败，修复后通过。类型检查、32 项前端检查、make all 与 git diff --check 通过；重启隔离假数据窗口供用户查看。像素布局和实际点击未另做人工视觉验收。

## 项目采集与读取接线（2026-11-29）

此前“仅示例选择、没有 Wails 读取”的描述属于历史阶段。当前已接真实项目选择、保存、范围采集与现有阅读服务，详细行为、命名测试、端到端结果和人工未验证项见 [J-P-report.md](J-P-report.md)。独立读取 facade 与精确目录内分页仍未实施。

## 开源消息展示接入（2026-11-29）

已按用户要求接入 assistant-ui，替换消息详情的旧自写 Entry/Text，并补充 Markdown、GFM、代码高亮及 Radix 折叠。命名回归、实际复用边界、依赖体积与真实数据窗口重启结果见 [J-message-ui-report.md](J-message-ui-report.md)。
