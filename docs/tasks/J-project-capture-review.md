# J-P：先选择项目再采集

状态：用户要求“加下，然后重启”后实施。2026-11-29。验收结果见 [J-P-report.md](J-P-report.md)。

## 产品规则

项目选择是采集范围，不是浏览权限，也不启用云端同步。首次启动、缺失设置及明确清空选择都不采集正文；配置损坏直接报错，归属未知不纳入。项目以规范化绝对目录精确匹配，子目录与 worktree 分别选择，新发现目录不自动加入。

确认后补采所选项目历史，随后增量采集；取消选择停止未来采集，保留已有历史与续读位置。范围确认会等待正在解析或提交的批次退出；确认返回后旧授权不能继续提交。重启恢复实际 DataDir 下的 projects.json，不写 agent 文件，不修改会话 schema。

发现会读取归属判定所需的来源字节，但不调用完整 Parse；有记录数、读取量与取消边界。缺少 Cwd 时只按明确的同 provider 父会话身份继承；无法确认、超限或冲突明确报告，不通过文件夹编码或相邻来源猜测。

## 接口及职责

签名与不变量以代码为准，本表记录此次获准范围及调用者。

| 所有者 | 边界与影响 |
|---|---|
| [provider/projects.go](../../internal/provider/projects.go) | 可选 ProjectProvider 元数据探测接口、来源类别、未知归属错误与受限探测；Codex、Claude 实现，providertest 冻结检查覆盖它；原 Provider 签名不变 |
| [projects](../../internal/projects/projects.go) | 候选目录、明确父子归属、原子设置、授权代次与解析/写入栅栏；不依赖 store，不解释 provider 原始格式 |
| [capture](../../internal/capture/engine.go) | 生产装配使用 NewScoped；对账、事件、续批、reset 和错误写入都受授权约束；共享标题按选中会话过滤，范围变化重放索引但不删除旧标题 |
| [app/projects.go](../../internal/app/projects.go) | ProjectService 提供 List/Select/Sessions；Select 确认保存及请求采集，不表示回填已完成；桌面注册与开发工具使用同一服务 |
| [frontend/bridge](../../frontend/src/bridge/desktop.ts) | Wails 调用与输入校验；项目页面负责候选、勾选、保存中与明确失败，不回落示例成功 |

全局索引的解析诊断属于共享来源，不含未选会话正文；会话型来源的诊断及 cursor 仅在已授权时写入。发现错误只留在候选快照，不写入未选来源的派生库。

## 阅读接线边界

候选目录来自元数据目录索引，不从不完整数据库页推导。ProjectService.Sessions 只对现有全局有界分页做已选目录投影，UI 保留全局续页入口；可能出现当前页没有匹配会话但还有下一页。它不等于精确目录内分页，范围变化时前端清空 cursor 重新读取。取消项目后旧历史仍可通过全局搜索读取。

当前桥接复用已注册的 Sessions.Get/Items/Search，只消费安全位置、文本和显式工具关联；不显示用量与时长。独立 [DesktopRead 提案](J-read-boundary-review.md) 仍未实现，不因本次获准而扩展其 DTO、store 或 CLI。

## 回归所有者

- [projects_test.go](../../internal/projects/projects_test.go)：发现不 Parse、空范围、精确目录、保存失败、损坏、重启、提交栅栏、过期授权、共享标题与归属冲突。
- [app/projects_test.go](../../internal/app/projects_test.go)：实际引擎默认无采集、选择后回填、清空保留历史、共享标题补采、重启设置、未知来源和损坏设置启动失败。
- [provider/projects_test.go](../../internal/provider/projects_test.go)、各 provider 的 projects_test.go：有界探测、压缩、自身头部、可信记录与子会话父身份。
- [desktop.test.mjs](../../frontend/tests/desktop.test.mjs)：真实调用边界、保存失败、nullable/零位置、非法 DTO 与分页 cursor；原有历史控制器回归继续运行。

没有新增依赖、修改 schema 或重写 golden。性能和桌面人工操作的实际验证范围见验收报告，不将自动化边界测试等同于 GUI 点击验收。
