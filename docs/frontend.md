# 前端工程

桌面 WebView 前端（`frontend/`）的模块、数据所有权、外部边界与构建。页面约束见 [desktop-ui.md](desktop-ui.md)，依赖理由见 [architecture.md](architecture.md#依赖)；实现细节以 `frontend/src`、`frontend/tests` 为准。

## 关键决定

- React + TypeScript + Vite，消息自己渲染（react-markdown + GFM + 本地高亮）：历史只读，不需要聊天 runtime。不用 Tailwind、shadcn/ui 或组件库，有具体缺口再议。
- 轮次、归属、未知状态、工具关联、搜索定位的语义归 asx，不用库的消息合并或状态推断。
- 只经 bridge 调用 `service.Desktop`；不读 SQLite、agent 文件，不调 CLI。
- 不用全局状态库或查询缓存库；未实现的功能不建目录或空壳。

## 模块

| 模块 | 拥有 |
|---|---|
| `app` | 只做组合：布局、导航意图、偏好、快捷键、通知；不碰 cursor 或工具关联 |
| `features/projects` | 项目增删、每个项目的会话分页列表、设置页文件夹列表；范围语义归后端 |
| `features/reader` | 单会话阅读：历史读取与时间线（`model/`）、阅读位置、消息与附件渲染 |
| `features/search` | 查询、命中分页；输出有类型的定位意图，不碰 reader 缓存 |
| `features/integrations`、`features/remote` | 设置页的 Agent 集成与远程访问；状态以后端回执为准，同一时间只跑一个操作 |
| `features/about` | 设置页“关于”：版本、项目链接与更新命令 |
| `features/uninstall` | 卸载入口与确认框；保留项取自集成状态，注销失败由用户决定是否跳过 |
| `bridge` | Wails 调用与传输值校验；调用函数可注入供测试替换 |
| `domain` | 后端数据类型、身份与构造校验；纯类型与函数，不依赖其他模块 |
| `lib` | 与业务无关的通用件：错误归一、异步与取消、剪贴板、分页游标、格式化、文案 |
| `components/ui` | 无业务依赖的基础控件与样式变量 |

- 依赖方向：app → feature 的 `index.ts` → `lib`、`components/ui` → `domain`；`bridge` 只依赖 `domain` 与 `lib`。feature 之间不互相导入，跨 feature 数据只经 app 传递。由 `TestFrontendLayering` 检查。
- 文案只经 `lib/i18n.ts`，占位符缺值即报错；各语言文件键与占位符一致（`TestEveryCatalogHasTheSameKeysAndPlaceholders`）。
- 失败统一经 `toError`；一次性读取用 `useAsync`（可带刷新间隔，刷新不回到加载中），被取代或卸载即中止且不写回；带操作的资源（加载、操作时标忙、失败保留原值）用 `useActionResource`。加载与失败提示用 `PhaseStatus`，行内按钮用 `RowButton`，错误文字用 `AlertText`（`components/ui/Status.tsx`）。后端游标原样返回即报错，不循环请求。

## 样式

- 颜色、阴影、遮罩、字体栈只在 `components/ui/tokens.css` 定义（`TestFrontendColorsComeFromTokens`），值用 `light-dark()`，外观写在 `<html>` 的 `color-scheme`。
- 通用类在 `components/ui/base.css`，其余样式跟随拥有它的组件；响应式规则紧跟基础规则写在同一文件，不靠加载顺序覆盖。
- 已知限制：窗口材质随系统外观而非应用内外观，两者相反时侧边栏靠半透明底色保证可读。修法是外观变化时由后端设置窗口外观，等偏好改由后端保存时一起做。

## 数据所有权（reader）

- 历史读取拥有查询代次、cursor、条目合并、重试与失效；条目只存一份，组件不复制正文、不自行读页。
- 主时间线、推理、工具结果是独立查询流，各分向前、向后两个方向，cursor 不混用。
- 每页先校验会话、类型、范围后才收下；同一 `(TurnSeq, Seq)` 整体替换，不按文本去重。
- 一条流读到更远轮次或 Next 为空才算覆盖完一轮；零条但 Next 非空不算。
- 刷新或跳转递增代次，丢弃 cursor 与覆盖事实；旧响应即使无法中止也忽略。换会话丢弃全部已读内容。
- 失败保留已成功内容与原 cursor，重试不跳页；取消不显示为空结果。
- 时间线是纯转换，不做 I/O。阅读位置由 `useReadingPosition` 独占，其他组件只渲染传入值。
- 滚动由 `follow.ts` 维护并关闭浏览器滚动锚定，避免两套机制互相抵消。DOM 约定只在 `dom.ts` 定义。

## 外部边界（bridge）

- 外部值校验成领域类型：Seq 与字节数须为非负安全整数，不静默舍入；nil 保持 `null`；时间为 RFC 3339；枚举按已知集合校验，`domain/` 里的集合与对应 Go 类型或列表的取值相同（`TestFrontendEnumsListTheGoValues`，对照表在该测试里）。
- 字段名靠同一份样例对齐：`TestEveryDesktopReplyIsInTheFrontendFixture` 把 `Desktop` 每个方法的返回值填满写成 `frontend/tests/fixtures/desktop-replies.json`（`-update` 重写），`replies.test.mjs` 用真实解码器读它，任何字段解成 `null` 或方法对不上就失败。改了 Go 的返回类型就重写样例再跑前端测试。
- 运行时从 Wails 本地资源端点动态导入；生产代码失败时不回退到替身。
- 搜索高亮返回文本节点，搜索词不进 HTML 或正则。附件 `blob:` URL 在卸载或换内容时撤销。

## 构建

- 命令与 Node 版本见 [dev.md](dev.md#desktop-前端工程)。`frontend/dist` 只由构建生成、不进版本控制，由 `frontend` Go 包内嵌。
- chunk 提醒阈值 1000 kB：本地加载无下载开销，超了说明依赖明显变大。
- 依赖许可证只允许 MIT、Apache-2.0、ISC、BSD-2/3-Clause（[依赖表](architecture.md#依赖)）。
