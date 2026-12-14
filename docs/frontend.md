# 前端工程

桌面 WebView 前端（`frontend/`）的模块划分、数据所有权、外部边界与构建。页面约束见 [desktop-ui.md](desktop-ui.md)，依赖及理由见 [architecture.md](architecture.md#依赖)；具体实现以 `frontend/src` 与 `frontend/tests` 为准。

## 关键决定

- **React + TypeScript + Vite，消息展示用 assistant-ui**（Thread/Message primitives、ExternalStoreRuntime、Markdown primitive、复制 hook），折叠用 Radix Collapsible。Markdown 组合与代码头改编自 assistant-ui 官方 element，来源见 `THIRD_PARTY_NOTICES.md`。同类基础组件只选一个来源（因此不引入 Tailwind 或 shadcn/ui）；库满足不了时先记下具体缺口，再决定封装或替换。
- **业务语义归 asx**：轮次、归属、未知状态、工具关联、搜索定位由 history/timeline 拥有，不用库的相邻消息合并或默认聊天状态推断。
- **只走一个后端入口**：所有调用经 bridge 到 `service.Desktop`；前端不读 SQLite、不调用 CLI、不读 agent 文件。CLI 的 readview 是预算窗口，不是桌面全文接口。
- **不引入全局状态库或查询缓存库**：查询状态用模块内互斥状态与 React 组合。未实现的功能不建目录、空壳或伪服务。

## 模块

| 模块 | 拥有 | 边界 |
|---|---|---|
| `app` | 只做组合：布局、当前会话与定位意图（`useNavigation`）、外观与语言偏好（`preferences.ts`）、快捷键、通知 | 协调 search → reader 导航，不处理 cursor 或工具关联 |
| `features/projects` | 项目文件夹的发现、选择与移除（`useProjects`），每个项目的会话分页列表（`SessionList` 管分页、重读与取消，`useSessionList` 只接到 React；`sessionRows` 决定收起时显示哪些行），设置页的文件夹列表（`ProjectFolders`） | 范围语义归后端 |
| `features/reader` | 单个会话的阅读：历史读取与时间线（`model/`）、阅读位置、消息与附件渲染（`conversation/`） | 接受会话身份与可选原始条目定位；隐藏分页、加载顺序与重试 |
| `features/integrations` | 设置页“Agent 集成”：读取 `asx` 命令与各 agent skill 的状态，按状态执行 skill 的安装、更新、移除，同一时间只跑一个操作；命令只读不改 | 状态与路径都以后端回执为准，不在前端推断目录 |
| `features/search` | 查询、命中分页与返回位置 | 输出有类型的定位意图，不访问 reader 的缓存 |
| `bridge` | Wails 调用、传输值校验与转换、可替换的假边界 | 只依赖 `domain`；不拥有 feature 缓存，不改原始 Seq 或归属 |
| `domain` | 后端交来的数据类型（会话、历史条目、附件、搜索命中、项目、agent 名）及其身份与构造校验 | 只有类型与纯函数，不依赖任何其他模块 |
| `lib` | 与业务无关的通用件：错误归一、一次性异步读取的三态、取消信号的归属（`useLatestSignal` 新操作取消上一个，`useLifetimeSignal` 随一次挂载）、剪贴板复制状态、翻页游标检查与合并、时间/字节/token/路径格式化、文案入口与占位符填充 | 不认识 feature，不调用 bridge |
| `components/ui` | 无业务依赖的基础控件 | 不调用 bridge，不认识会话数据 |

依赖方向：app → feature 公开入口（各自的 `index.ts`）→ `lib`、`components/ui` → `domain`；`bridge` 只依赖 `domain`，Wails 适配由 app 注入。feature 之间不互相导入，跨 feature 的数据（如搜索命中跳到阅读器）只经 app 传递；不用全局事件总线绕过组合边界。

- 文案只经 `lib/i18n.ts` 读取，占位符用 `format` 填充，缺值即报错，不留原样 `{name}`。`lib/i18n.ts` 在加载时按保存的语言选定文案（跟随系统时，首选语言是中文用 `desktop.zh-CN.json`，否则用 `desktop.en.json`）；`main.tsx` 再按选定的语言给 `<html>` 设 `lang`。各语言文件的键与占位符必须一致，由 `TestEveryCatalogHasTheSameKeysAndPlaceholders` 检查。
- 失败统一经 `toError` 变成 `Error`；一次性读取用 `useAsync`，换依赖或卸载即中止，被取代的结果不写回。
- 后端分页游标若原样返回即报错，不循环请求。

依赖方向与 feature 只经 `index.ts` 引用由 `TestFrontendLayering` 检查。

## 样式

- 颜色、阴影、遮罩与字体栈只在 `components/ui/tokens.css` 定义为 `:root` 变量，其余样式只引用变量，由 `TestFrontendColorsComeFromTokens` 检查。调整配色只改这一个文件。表面层级：`--bg` 阅读区，`--side` 侧边栏（半透明，透出窗口材质），`--surface` 代码块与信息面板等嵌入块，`--panel` 弹层；`--soft` 悬停、`--selected` 选中。
- 变量值用 `light-dark()`，按使用处元素的 `color-scheme` 取值。外观偏好写在根元素 `<html>` 的 `color-scheme` 上，通知、崩溃页与弹层都随它。
- 已知限制：系统半透明材质随系统外观，不随应用内选择的外观；系统为浅色而应用选深色（或反之）时，侧边栏靠 `--side` 的半透明底色保证可读，材质色调与正文不一致。修它要让后端在外观偏好变化时设置窗口外观（`MacWindow.Appearance` 目前只在创建时生效），等偏好改由后端保存时一起做。
- 元素与通用类（按钮、`.muted`、`.empty`、`.primary-button`、`.load-more`，设置页列表共用的 `.list-card`、`.list-row`、`.list-text`、`.row-button`）在 `components/ui/base.css`；其余样式跟随拥有它的组件：`app/shell.css`（两栏布局、侧边栏、阅读区栏位、空状态、通知）、`features/projects/projects.css`、`features/search/search.css`、`features/reader/reader.css` 与 `features/reader/conversation/conversation.css`。
- 响应式规则写在拥有该元素基础规则的文件里、基础规则之后，不靠跨文件的加载顺序覆盖。

## 数据所有权（reader）

- **历史读取**拥有查询代次、cursor、条目与工具元数据合并、重试与失效；同一条目只存一份，组件不复制正文、不自行顺序读页。
- 每页先原子校验（会话、类型、范围都符合请求）才进入所有者；新页对同一身份 `(TurnSeq, Seq)` 完整替换，不按文本去重。
- 刷新丢弃所有 cursor 与覆盖事实；被取代的响应即使无法中止也被忽略。调用外部边界前先登记在途所有权，边界同步抛错时也要释放。
- 失败保留已成功内容与原 cursor，重试不跳页；取消不显示为空结果；读取失败变成可见错误，不作为未处理 Promise 逃逸。
- **时间线**是纯转换，不做 I/O：只按同轮显式结果身份关联，未到的结果与未加载的类型分别保留未知，未关联结果不丢弃。条目逐条交给 assistant-ui，相邻回复与跨轮结果不由 UI runtime 合并。
- 历史是已提交文本：关闭流式动画。assistant-ui 在提交后才发布外部快照，所以阅读器观察渲染后的位置，不假设数据到达与 DOM 到达同时发生。
- 换会话时丢弃全部已读内容。每个项目只拥有自己已读的会话页及其不透明 cursor，不扫描全库。
- **阅读位置**由 `useReadingPosition` 独占：历史窗口锚点、跟随目标、搜索定位、当前轮次与边缘预加载都在这里，`Reader` 只做布局，`SessionInfo`、`TurnNav` 只渲染传入的值。跳转期间是否保留原时间线、该向哪端预加载由 `model/jump.ts` 的纯函数决定；预加载在滚动、历史状态变化与内容 DOM 变化三处检查，因为 assistant-ui 在提交后才渲染消息，状态变化时 DOM 可能尚未到达，而读完一页也可能不改 DOM。
- 消息 DOM 与阅读位置之间的约定（轮次头、`data-turn`、`data-position`）只在 `dom.ts` 定义，`Conversation` 写、`useReadingPosition` 读，两边都不另写选择器。

## 外部边界（bridge）

- 外部值在 bridge 校验成有类型的领域输入：SessionKey 为 `{agent, nativeId}`；原始 Seq 与字节数必须是非负安全整数，超出 JS 安全整数的值不得静默舍入；nil 保持 `null`；时间以 RFC 3339 字符串传入，无效即报错；Go 枚举按已知集合校验。
- 运行时从 Wails 自带的虚拟资源端点动态导入（不是网络服务），因此带 `/* @vite-ignore */`。假边界必须显式选择，生产代码失败时从不回退到它。
- 搜索高亮返回文本节点而不是 HTML，搜索词从不插入标记或正则。
- 消息里只有 http(s) 与页内 `#` 链接可点击，不加载图片、不跳转本地文件。附件只经 `AttachmentAccess` 读取，`blob:` URL 在卸载或换内容时撤销。

## 构建与生成产物

- 命令与 Node 版本见 [dev.md](dev.md#desktop-前端工程)。构建顺序为前端 typecheck/test → 重建 `frontend/dist` → Go vet/race/build；`dist` 只由构建生成、不进版本控制，由 `frontend` Go 包内嵌。
- `vite.config.ts` 只丢弃 `MODULE_LEVEL_DIRECTIVE` 警告：assistant-ui 每个模块带 `"use client"`，它只对服务端渲染有意义，纯客户端打包忽略它是正确行为；其余警告照常输出。单个 chunk 的提醒阈值设为 1500 kB，因为前端嵌入应用从本地加载，没有下载开销；超过它说明依赖明显变大，要先看是谁带来的。
- `i18n/` 是 UI 文案的唯一来源。源码语言检查只豁免仓库根下精确的 `frontend/dist/`，由 `TestCJKGeneratedFrontendBoundary` 验证。
- 前端依赖许可证只允许 MIT、Apache-2.0、ISC、BSD-3-Clause、BSD-2-Clause、0BSD（BSD-2-Clause 只因测试用的 happy-dom 带入 `entities`，0BSD 是 `tslib`；名单外的不用，例如 Vite 8 的 MPL-2.0 必需依赖与带 CC-BY 数据包的构建插件）；provider 图标为打包的官方 SVG。
