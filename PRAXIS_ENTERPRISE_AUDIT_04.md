# Praxis 企业 TODO 第四轮审计

[原 34 项清单](PRAXIS_ENTERPRISE_TODO.md)仍全部勾选。对照[第三轮报告](PRAXIS_ENTERPRISE_AUDIT_03.md)，本轮按任务编号归类，**7 项有测试反例，19 项仍有实现缺口，8 项待补证**。建议重开前 26 项。此前修复的场景继续保留为回归用例。

优先保护知识数据与发布版本。连接器响应异常可能导致整批文档被删除，个人来源权限可能被远端名单替换。过时的审批也能恢复已删除条目或将员工正在使用的版本降级。以下结果来自临时测试数据，未证实生产环境发生数据损失或泄露。

## 一、上轮 6 个问题的复测

| 场景 | 本轮观察 |
| --- | --- |
| 文档权限写入失败 | 临时库模拟权限插入失败，扫描状态为 failed，未授权查询命中 0 条。正常完整快照已能清除消失的文档。 |
| 无权更新与归档 | 原有的来源写权限无法再修改、归档仅允许其他员工阅读的文档。 |
| 停用后批准待审版本 | Skill 和插件包均拒绝批准，下载继续受阻。 |
| 角色审批 | 缺少指定角色时拒绝，匹配的角色可通过。 |
| 模型请求缺输出上限 | 已补 max_tokens。真实网关处理器仍无法接受当前客户端发出的请求，详见下表。 |
| 目录修订号为 0 | 已有条目会拒绝 0，传入准确修订号可批准。条目删除和目录分页仍需处理。 |

## 二、7 项直接反例

| 编号 | 隔离测试结果 | 根因和重新验收条件 |
| --- | --- | --- |
| K01 | 已有 1 份文档。模拟连接器以 HTTP 200 返回只有状态的 JSON，缺少 documents。同步报告 succeeded，剩余文档数为 0。 | [响应解析](backend/internal/knowledge/sync.go#L71)未区分缺少列表与明确的空列表，[全量清理](backend/internal/knowledge/sync.go#L213)删除未出现的全部文档。应先验证响应完整性。字段缺失、null 或未完成的分页都要保留上次成功数据并报告失败。 |
| K02 | 模拟文档读者列表只有空白字符串。有来源读取权但未获文档授权的员工搜索命中 1 条。 | [同步](backend/internal/knowledge/sync.go#L191)在清理空白前判断人数，最终未写入任何权限行。[查询](backend/internal/knowledge/store.go#L434)据此回退到来源权限。应先规范化名单，明确禁止空名单访问，权限读取失败时也应拒绝。 |
| K03 | 个人来源原本仅甲可读。在临时库给该来源同步一份同标识、内容已替换、只列乙的模拟快照。同步成功，乙能读取同步后的文档，甲被拒绝。 | [同步入口](backend/internal/knowledge/sync.go#L109)未限制来源类型。[文档权限判定](backend/internal/knowledge/store.go#L434)先查文档名单，跳过个人所有者限制。个人来源应拒绝不适用的企业同步，文档名单不能扩大个人来源范围。这次没有证明乙能读取同步前的原文。 |
| K05 | 基于 v2 提交建议，编辑者另存为 v3。接受旧建议后，正文变为建议文本，版本为 v4，v3 后续编辑被覆盖。 | [建议结构](backend/internal/knowledge/store.go#L95)未固定基准版本，[接受建议](backend/internal/knowledge/store.go#L627)直接替换全文。接受时应校验基准版本，冲突时保留新正文并要求重新审阅。 |
| P01 | 对一个非内置条目提交申请，记录当时修订号，再通过删除函数删除该条目。随后按旧修订号批准，返回成功，目录项被重新创建。 | [审批逻辑](../praxis-plugins/backend/internal/governance/store.go#L849)查不到目录就走新增分支。须区分首次申请和旧条目已删除，后者应冲突。[前端](../praxis-plugins/frontend/src/index.js#L569)只取前 100 项，未命中时不应推断条目不存在。 |
| P04 | 独立 Skill、插件包各有 v2、v3 两个已分析候选。先批准 v3，实际下载 3.0.0。再批准旧 v2，两类包的目录和下载都回到 2.0.0。 | [发布事务](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L657)核对了停用状态，未校验送审时的目录修订号。[写入](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L685)直接替换当前版本。过时审批应返回冲突，降级需明确发起回退。 |
| P03 | 使用网关真实 HTTP 处理器和测试身份桩。按分析客户端的默认路径、配置路由键后的路径请求均为 404。仅改成网关实际路径，沿用客户端 Bearer 请求头，得到 401。未到达模型调用。 | [分析客户端](../praxis-plugins/backend/internal/governance/packages.go#L194)发送 /v1/chat/completions 或 /v1/routes/{key}/v1/chat/completions。[网关](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L91)接收 /api/llm/routes/{routeKey}/v1/chat/completions，还要求[运行时身份和请求上下文](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L119)。应通过受限服务任务获得合法调用身份，保留网关校验。用真实调用编号、计量和报告验证两类包。 |

## 三、19 项仍有实现缺口

本节为增量源码核对，未逐项做生产环境复现。未变化部分的代码定位见第三轮报告。

| 编号 | 当前缺项 |
| --- | --- |
| A03 | [凭据引用](backend/internal/httpapi/assistant/mcp_plugins.go#L147)仅指向内存表，重启后无法从 Secret 恢复。 |
| P02 | 依赖名和组件类型已校验，缺少依赖存在性、版本和授权检查。 |
| P05 | 包验签函数已修，未见员工安装路径实际调用该函数。分发客户端和服务端使用的委托身份请求头未统一。 |
| P06 | 仍需验证 SaaS 账号、OAuth 授权范围与工具定义变化后重新审批。 |
| F01 | 插件发布已核对角色。额度审批仍按 [Usage 通用能力](../praxis-llm-usage/backend/internal/httpapi/usage/topup.go#L147)执行，未见使用固定版本工作流中指定的审批人和角色。 |
| F02 | 发布通知写 pending，未找到生产投递和重试调度入口。 |
| M01 | [运行时主体](../praxis-llm-gateway/backend/internal/composition/runtimeprincipal/authenticator.go#L124)没有填入目录判定使用的角色。 |
| M02 | 带凭据试调用只有可选接口和调用点，未找到生产实现。 |
| Q01 | 已转发组织和角色字段，角色值仍依赖 M01。需验证实际调用的共享预算并发约束。 |
| Q02 | 零用量账号查询仍只传登录者，不能列出企业其他零调用成员。 |
| I02 | 身份查询失败时权限预览仍会采信表单输入。模型列表未按目标员工计算有效授权。 |
| I05 | 就绪检测跳过未配置的依赖，缺少当前租户初始化结果校验。 |
| W01 | 受管联网调用未使用配置中的 Secret 引用连接提供商。 |
| H01 | 概览部分待办已接入，缺业务趋势、失效连接和风险下钻。 |
| H02 | 关联审计未覆盖知识、运维及其受控导出。 |
| K04 | 检索、下载仍受权限边界问题影响，图片预览和引用定位待补。 |
| O01 | 通用健康与队列数据不能证明知识权限同步正常，缺专项诊断。 |
| O02 | 暂停、恢复和并发调整仍只改本地状态，远端执行目标未配置。 |
| O03 | 重跑客户端缺部署映射和任务所属服务的接收端。 |

## 四、8 项需补充验收证据

| 编号 | 待验证 |
| --- | --- |
| A01 | Console 到真实 Identity 的插件会话交换、读写和退出失效。 |
| A02 | 空规则拒绝已验证，真实员工的预览、目录、调用和撤权仍需联调。 |
| P07 | 按正式部署清单重建，回读模块签名、已发布包、审批、授权与审计。 |
| Q03 | 已有真实账本调整测试，仍需覆盖审批与入账之间中断、并发驳回和跨期。 |
| M03 | 协议枚举已通过，需验证真实流式、非流式、取消与结算。 |
| I01 | 调岗和停用后的跨业务旧会话撤权。 |
| I03 | 真实 LDAP 登录、账号映射和退出。 |
| I04 | 独立目录预配入口及用户、群组增改停用与重复推送。 |

## 核对范围

- 本轮快照为 Recorder 12ac740、Plugins 90f258d、Gateway 64ef76b、Usage 89e1161、Identity 917a203、Console 860af00、Deploy 5ca0a0a、Monitoring 6458af3。相对第三轮只有 Recorder 与 Plugins 的提交变化。知识库和运维分别核查 Recorder 与 Monitoring，插件只管理工具授权。
- 重跑 Plugins、Gateway、Usage、Monitoring 全部 Go 测试及 Recorder 的 knowledge、assistant 和 Identity 的 identitymodule，53 个有测试的包均通过。补充用例采用 Go 临时测试覆盖层、临时 SQLite、模拟 HTTP 连接器和网关处理器。测试日志记录实际返回值、正文、目录和下载版本。未向真实员工发通知，未改生产数据、业务代码或原清单。
- 下一轮建议将上述 7 个反例固定为回归测试，先断言权限、文档内容和下载版本，再验证界面提示与审计记录。
