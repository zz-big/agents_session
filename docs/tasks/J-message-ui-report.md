# assistant-ui 消息展示接入报告

2026-11-29。用户要求使用开源 agent 消息展示库，比较后明确要求接入 assistant-ui。本轮替换消息详情展示，没有修改 Go、service/store/provider 接口、wire、schema 或 golden。

## 实际复用与职责

- Conversation 使用官方 ExternalStoreRuntime、AssistantRuntimeProvider、ThreadPrimitive.Messages、MessagePrimitive.Root/Parts 与 MessagePartPrimitive.Text；复制使用官方 core 的 useActionBarCopy 和 ActionBarPrimitive.Root。只读 runtime 禁止发送、编辑及重新生成；不注册执行工具、模型或云端适配器。
- MessageContent 使用官方 MarkdownTextPrimitive 和 memoizeMarkdownComponents；Markdown 组合及代码头适配自官方 element，保留上游许可与精确 commit。GFM 和本地代码高亮分别由 remark-gfm、rehype-highlight 提供，没有手写 Markdown 解析器。
- 工具及过程折叠使用 Radix Collapsible，按 assistant-ui 的 parts 插槽接入。适配代码负责已有历史的“未加载/缺失/未知”文案、明确 OK 状态、结果加载动作和原始位置；没有把无结果解释为执行成功，也没有调用 addResult/resume 等执行接口。
- history/timeline 继续拥有各类型 cursor、加载覆盖和显式工具关联。assistant-message 逐条投影，身份包含 provider、原生会话、原始 turn/item；不使用合并相邻消息的转换器。Reader 继续拥有 turn 导航、阅读容器和搜索定位；通过 DOM 变化观察处理 runtime 在提交后更新的节点，目标工具/过程内容自动展开。
- 本轮仍有项目专用 CSS、组件组合及数据适配；没有把整个应用替换为上游聊天应用，也不声称所有 JSX 都来自开源。旧自写 Entry/Text 展示已移除。

用户消息保持字面文本，助手消息支持标题、列表、引用、表格、代码块、高亮与复制。代码/工具内容只展示，禁止原始 HTML，图片仅显示占位和可选择地址，不自动加载远程或本地图片；危险及本地文件链接不成为可导航链接。正文使用独立段落间距，不再对 Markdown 整体应用 pre-wrap。

## 依赖与代价

精确版本由 package.json/package-lock.json 拥有；理由见 architecture.md。新增直接依赖为 assistant-ui React/core/Markdown、Radix、remark-gfm 和 rehype-highlight。锁文件依赖许可证检查仅出现 MIT、Apache-2.0、ISC、BSD-3-Clause、0BSD，没有新增非宽松许可证。代码头移植路径、commit 与完整 MIT notice 见 THIRD_PARTY_NOTICES.md。

本地打包 JS 约 980 KB，gzip 约 298 KB；此前约 261 KB / gzip 83 KB。Vite 提示单 chunk 超过 500 KB，并提示忽略第三方组件中的 use client 指令；构建成功。当前仍本地内嵌加载，不提高告警阈值来隐藏体积变化。未测量真实长会话首屏耗时或峰值内存；本轮没有增加虚拟列表、替换分页或引入第二套历史状态管理。

## 自动验证

执行 PATH 选择已有 Homebrew Node 后的 make all：类型检查、46 项前端测试（35 行为 + 11 组件）、前端构建、Go vet、全库 race 测试与二进制构建通过。git diff --check 与文档本地链接检查通过。

新增回归通过公开转换函数及真实库的组件渲染验证，不 mock Markdown/runtime：

| 行为 | 测试名称 |
|---|---|
| 原始零位置及连续回复保持独立 | assistant-ui conversion preserves zero positions and separate adjacent replies |
| reasoning、null、空文本及未知状态 | assistant-ui conversion distinguishes reasoning, missing text, empty text and unknown execution |
| 只交付明确关联且已加载的结果 | assistant-ui conversion uses only linked loaded results and explicit success |
| Markdown、GFM、代码高亮 | assistant-ui renders committed Markdown, GFM and syntax highlighting |
| 用户纯文本及相邻回复定位 | assistant-ui keeps user text literal and does not merge adjacent reply positions |
| 原始 HTML、危险链接与图片 | assistant-ui Markdown never mounts raw HTML, local images or remote trackers |
| 目标结果展开及位置不丢失 | targeted tool result opens an accessible library disclosure without losing its original position |
| 过程与未关联结果保留 | reasoning and unlinked results remain distinct and searchable through expanded library disclosures |
| 未知代码语言保留原文 | unknown fenced languages keep code text and a copy action |

原有 history 公开行为测试继续覆盖各类型分页、跨页工具关联、迟到响应、取消、失败重试及刷新丢弃 cursor。没有削弱、跳过或删除失败测试。

## 重启与人工检查

步骤：make all 完成后，对旧真实数据开发 App 发 SIGINT → 等待进程正常退出 → 通过 make -o app dev-real-app 启动已验证构建（移除继承的 ASX_AGENT_HOME 覆盖）。数据目录仍为工程内 .local/dev/data-real，未代替用户修改项目选择，未切回假主目录。

结果：旧进程正常 Quitting，新进程持续运行，日志确认最新 JS/CSS 资源加载。没有运行 agent 程序或修改 agent 文件。

未完成 GUI 点击与视觉验收；真实窗口的复制权限/失败反馈、搜索后的滚动位置、折叠键盘交互及长会话表现需实际桌面检查。SSR 验证了真实库生成的可访问折叠状态及渲染内容，不代表浏览器事件和像素布局已经人工通过。独立 DesktopRead facade、精确目录内分页及其他 J1/J2 页面仍为后续工作。
