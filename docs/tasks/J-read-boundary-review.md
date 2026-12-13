# J0：桌面读取边界审核提案

状态：待用户审核，尚未实现。本提案只覆盖 List/Get/Items/Search，不含项目索引、采集状态投影、统计、配置和导出。

## 问题与取舍

当前 cmd/asx-app 直接注册完整 service.Sessions，包含不适合 Web 的 Sources/Export，且 int64/Go int、duration 与 time 的直接传输可能在 JS 中失真。建议增加 app.DesktopRead，只转换输入输出并委托现有 service。代价是维护一层明确的传输 DTO；收益是避免泄漏内部来源 cursor、writer 和 Go 类型，不要求修改 CLI、统一模型或存储契约。

CLI readview 的预算窗口与流式 writer 不是结构化桌面读取接口，不复用它生成正文，也不由前端调用 CLI。

## 拟增加的方法

以下是审核草案；获批后的代码成为唯一接口来源，本文件改为链接代码与行为测试。

```go
func NewDesktopRead(sessions *service.Sessions) *DesktopRead
func (*DesktopRead) List(context.Context, DesktopListRequest) (DesktopSessionPage, error)
func (*DesktopRead) Get(context.Context, DesktopSessionKey) (DesktopSessionDetail, error)
func (*DesktopRead) Items(context.Context, DesktopItemsRequest) (DesktopItemPage, error)
func (*DesktopRead) Search(context.Context, DesktopSearchRequest) (DesktopSearchPage, error)
```

只允许这四个操作通过新服务进入 Web。context 原样传给 service，不由 facade 管理采集、数据库或查询缓存。前端适配以会话与请求代次拒绝迟到结果；底层 Wails 的取消传递需实际验证，不能仅因 Promise 可取消就宣称 Go 已停止。

## 传输值规则

- 字段 JSON 名固定 lowerCamelCase；所有数组返回空数组而非 null。
- 所有原始 Seq、数量、Bytes、token 与 duration 都用十进制字符串。Seq 非负，保留 0；duration 使用纳秒且不改单位；前端需要数值索引时先校验 JS 安全整数范围，不舍入。
- 时间使用 nullable UTC RFC3339Nano 字符串；输入 since/until 接受有时区的 RFC3339Nano 并规范为 UTC，过滤边界沿用 store 的 Since 包含/Until 不包含。
- nil 保留为 JSON null，空字符串与 0 不代替未知。费用使用 nullable 有限 JSON number，不做价格估算。
- agent、kind、search field、sort 使用现有值；未知 kind/field/sort 在适配边界拒绝。未知 agent 可合法查询，不能把前端支持图标列表变成后端白名单。
- limit 是 JSON 整数 number，沿用 store.PageSize 的默认与上限；cursor 是 store 不透明文本，原样转交，不在前端解码或改写。

## 输入 DTO

| 类型 | 字段 |
|---|---|
| DesktopSessionKey | agent: string；nativeId: string |
| DesktopReadFilter | agents: string[]；repoId/cwdUnder/branch: string 或 null；models: string[]；subagent: bool 或 null；since/until: 时间或 null |
| DesktopListRequest | filter；limit；cursor |
| DesktopItemsRequest | session；fromTurn: 非负 Seq 字符串；kinds: string[]；limit；cursor |
| DesktopSearchRequest | text；fields: string[]；filter；sort；limit；cursor |

空 fields/kinds 沿用后端默认语义，不改变全文搜索规则。cwdUnder 仍为包含后代的现有过滤，不冒充精确目录。没有新增 owners/teams/scope 的本地权限语义。

## 输出 DTO

| 类型 | 字段 |
|---|---|
| DesktopSession | key；parentId/cwd/repo/repoId/branch/agentVersion: nullable string；startedAt/lastActiveAt: nullable 时间 |
| DesktopSessionSummary | session；title: nullable string；turnCount: 数量字符串 |
| DesktopSessionPage | sessions: summary[]；next: string |
| DesktopTurn | seq；nativeId/model: nullable string；startedAt/endedAt: nullable 时间；end: 原 TurnEnd |
| DesktopUsage | turnSeq；key: string；inputTokens/outputTokens/cacheRead/cacheWrite: nullable 数量字符串；costUsd: nullable number |
| DesktopSessionDetail | session；title；turns: turn[]；usage: usage[] |
| DesktopItem | turnSeq；seq；kind；text: nullable string；bytes: 数量字符串；at: nullable 时间 |
| DesktopToolCall | turnSeq；itemSeq；nativeId: nullable string；name: string；argSummary: nullable string；resultItemSeq: nullable Seq；ok: nullable bool；durationNs: nullable 纳秒字符串 |
| DesktopItemPage | items: item[]；toolCalls: tool[]；next: string |
| DesktopSearchHit | session: key；field；turnSeq/itemSeq: nullable Seq；snippet: string |
| DesktopSearchPage | hits: hit[]；next: string |

单会话响应中的 turn/item/tool/usage 不重复传 session key；前端 bridge 根据已验证的请求身份补进领域值。搜索命中仍保留各自身份。工具关联只使用原始 TurnSeq/ItemSeq/ResultItemSeq；不从相邻记录、正文或时间推断。

## 错误与注册

方法保留 `(value, error)`，不返回伪成功 envelope。为新服务配置 Wails ServiceOptions.MarshalError，输出 `{code, message}`：not_found、invalid_cursor、invalid_argument、cancelled、timeout、internal。message 保留操作上下文；前端不记录正文、搜索词和路径到日志。该错误转换只作用于新服务，不更改 CLI 错误、其他 Wails 服务或全局 handler。

cmd/asx-app 改为注册 app.NewDesktopRead(core.Sessions)，替代直接注册 core.Sessions；Control 的注册保持不变。前端 Wails 适配使用当前 Wails 内置 runtime，具体导入及取消机制在接线验收中验证；若必须新增 npm runtime 依赖，另行审核版本与许可证。

## 影响范围与验证

- internal/app：新增只读 facade、DTO、转换及测试；不打开数据库。archtest 中增加现有 app 包到 model 的显式依赖，仅限这个装配边界；不允许 app 直接解析 provider。
- cmd/asx-app：仅替换会话服务注册及服务局部错误序列化；生命周期和 Control 不变。
- frontend/bridge：消费新 DTO，校验时间、nullable、原始位置和十进制值；组件不直接调用 Wails。
- frontend/features：只通过已有领域输入消费；此前 J0 的假边界继续独立存在，生产错误不会回退假数据。
- 不改 model/store/service/SQLite/memstore/storetest/provider/CLI 签名或 schema，不改 golden。现有 Web 页面仅占位/假边界，没有旧正式绑定调用者；后续接口变更须重新审核。

验收需覆盖：四个方法经真实 service 和 fake store 的读路径；0 与大于 JS 安全整数的原始整数准确传输；nil/空/0；时间偏移和未知值；工具显式关联；字段校验、错误分类、取消与迟到响应；薄适配不变更数据。另以隔离假主目录实际完成 Wails List → Get → Items → Search，不用浏览器 mock 替代。Get 的元数据量仍随轮次数增长，跨页仍不是事务快照，不扩展后端保证。

## J-P 接线边界

项目选择实施新增独立 ProjectService，未实现本提案的 DesktopRead facade。现有已注册 Get/Items/Search 由 frontend/bridge 解析后仅向功能模块交付身份、正文、安全整数位置和显式工具关联；不显示原始用量/字节/时长。候选目录来自元数据索引，Sessions 投影仍是有界全局分页，不代表精确目录内分页。后续 DTO 改造仍需独立审核。
