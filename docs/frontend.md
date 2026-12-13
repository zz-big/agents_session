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
| `app` | 应用壳、当前会话与定位意图、主题、通知 | 协调 search → sessions 导航，不处理 cursor 或工具关联 |
| `features/projects` | 项目文件夹的选择与移除 | 范围语义归后端 |
| `features/sessions` | 每个项目的会话分页、历史读取、时间线、阅读位置 | 接受会话身份与可选原始条目定位；隐藏分页、加载顺序与重试 |
| `features/search` | 查询、命中分页与返回位置 | 输出有类型的定位意图，不访问 sessions 的缓存 |
| `bridge` | Wails 调用、传输值校验与转换、可替换的假边界 | 不拥有 feature 缓存，不改原始 Seq 或归属 |
| `components/ui` | 无业务依赖的基础控件 | 不调用 bridge，不认识会话数据 |

依赖方向：app → feature 公开入口 → 读取边界与基础控件；Wails 适配由 app 注入。feature 之间不循环导入，不用全局事件总线绕过组合边界。

## 数据所有权（sessions）

- **历史读取**拥有查询代次、cursor、条目与工具元数据合并、重试与失效；同一条目只存一份，组件不复制正文、不自行顺序读页。
- 每页先原子校验（会话、类型、范围都符合请求）才进入所有者；新页对同一身份 `(TurnSeq, Seq)` 完整替换，不按文本去重。
- 刷新丢弃所有 cursor 与覆盖事实；被取代的响应即使无法中止也被忽略。调用外部边界前先登记在途所有权，边界同步抛错时也要释放。
- 失败保留已成功内容与原 cursor，重试不跳页；取消不显示为空结果；读取失败变成可见错误，不作为未处理 Promise 逃逸。
- **时间线**是纯转换，不做 I/O：只按同轮显式结果身份关联，未到的结果与未加载的类型分别保留未知，未关联结果不丢弃。条目逐条交给 assistant-ui，相邻回复与跨轮结果不由 UI runtime 合并。
- 历史是已提交文本：关闭流式动画。assistant-ui 在提交后才发布外部快照，所以阅读器观察渲染后的位置，不假设数据到达与 DOM 到达同时发生。
- 换会话时丢弃全部已读内容。每个项目只拥有自己已读的会话页及其不透明 cursor，不扫描全库。

## 外部边界（bridge）

- 外部值在 bridge 校验成有类型的领域输入：SessionKey 为 `{agent, nativeId}`；原始 Seq 与字节数必须是非负安全整数，超出 JS 安全整数的值不得静默舍入；nil 保持 `null`；时间以 RFC 3339 字符串传入，无效即报错；Go 枚举按已知集合校验。
- 运行时从 Wails 自带的虚拟资源端点动态导入（不是网络服务），因此带 `/* @vite-ignore */`。假边界必须显式选择，生产代码失败时从不回退到它。
- 搜索高亮返回文本节点而不是 HTML，搜索词从不插入标记或正则。
- 消息里只有 http(s) 与页内 `#` 链接可点击，不加载图片、不跳转本地文件。附件只经 `AttachmentAccess` 读取，`blob:` URL 在卸载或换内容时撤销。

## 构建与生成产物

- 命令与 Node 版本见 [dev.md](dev.md#desktop-前端工程)。构建顺序为前端 typecheck/test → 重建 `frontend/dist` → Go vet/race/build；`dist` 只由构建生成、不进版本控制，由 `frontend` Go 包内嵌。
- `i18n/` 是 UI 文案的唯一来源。源码语言检查只豁免仓库根下精确的 `frontend/dist/`，由 `TestCJKGeneratedFrontendBoundary` 验证。
- 前端依赖许可证只允许 MIT、Apache-2.0、ISC、BSD-3-Clause（因此不用 Vite 8 的 MPL-2.0 必需依赖与带 CC-BY 数据包的构建插件）；provider 图标为打包的官方 SVG。
