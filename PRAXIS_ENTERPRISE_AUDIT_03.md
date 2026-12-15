# Praxis 企业 TODO 第三轮审计

对照 [34 项原始验收条件](PRAXIS_ENTERPRISE_TODO.md) 与 [第二轮报告](PRAXIS_ENTERPRISE_REAUDIT.md)。本轮建议重开 **25 项**，其中 6 项有隔离测试反例，19 项有实现缺口。其余 9 项需要补验。计数按任务编号，一个任务可能同时修好了旧问题并暴露新问题。保留原始勾选供比对。

| 仓库 | 提交 | 仓库 | 提交 |
| --- | --- | --- | --- |
| Recorder | 665ad2c | Plugins | 6b893b2 |
| Gateway | 64ef76b | Usage | 89e1161 |
| Identity | 917a203 | Console | 860af00 |
| Monitoring | 6458af3 | Deploy | 5ca0a0a |

## 一、6 项有反例

| 编号 | 本轮实测 | 根因及验收条件 |
| --- | --- | --- |
| K02 | 同一来源两份文档各自授权的正常检索已通过。但在模拟权限写入失败时，同步返回 succeeded，有来源读权却无该文档权限的员工搜到 1 条受限内容。另一次全量快照不再包含原文档，原读者仍命中它。 | [同步](backend/internal/knowledge/sync.go#L145)先删旧权限，忽略后续写入错误。[读权限](backend/internal/knowledge/store.go#L434)缺失时回退到来源授权。正文和文档权限应一起提交，失败应回滚并报错。全量快照要处理消失的文档，未知权限不得放行。 |
| K05 | 员工乙具有来源写权，文档只授权甲。乙读取返回 forbidden，更新却成功，甲回读确认正文已改变。乙还可成功归档。 | [更新](backend/internal/knowledge/store.go#L534)与[归档](backend/internal/knowledge/store.go#L571)只验证来源权限。接收建议已改为写入正文，但也要校验草稿版本。重测时无权员工的读、写、归档都应失败，正文和版本保持不变。 |
| P04 | 两类包分别发布 v1、分析 v2、调用 RevokePluginPackage 紧急停用。员工下载被拒，随后批准已有的 v2，两个目录都从 blocked 变为 approved，原员工重新下载成功。 | [发布事务](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L646)覆盖停用状态。审批必须核对送审时目录版本，紧急停用要独立生效。只有明确解除停用后才允许恢复。 |
| F01 | 指定另一名用户时两类包都拒绝了当前审批人。只将定义限定为其他角色时，未携带该角色的审批操作仍使两类包发布成功。 | [审批函数](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L541)读了角色字段，但只执行用户与节点名单限制。应按固定版本定义、可信角色与审批权限共同判断，读不到定义时阻止批准。 |
| P03 | 只返回风险等级的模拟报告已被两类包拒绝。但按当前请求字段构造最小样例，网关 Meter.Inspect 返回 invalid model invocation，仅补 max_tokens 后通过。 | [分析客户端](../praxis-plugins/backend/internal/governance/packages.go#L173)缺[网关要求的输出上限](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/meter.go#L64)。此外 [Compose](../praxis-deploy/compose.yaml#L676) 只配置主机，客户端追加 /v1/chat/completions，实际[数据面路由](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L91)还需要路由键。应通过真实服务身份和路由完成分析、计量、失败重试。 |
| P01 | 上轮未定义变量已修复。临时库中先修改已有目录修订号，再提交预期版本 0，审批仍成功。 | [前端](../praxis-plugins/frontend/src/index.js#L568)只取目录前 100 项，失败或未找到时传 0。[后端](../praxis-plugins/backend/internal/governance/store.go#L872)对 0 跳过版本校验。应以申请关联的目录快照判断，复测第 101 项、读取失败和并发变更。 |

**优先顺序**　先处理 K02、K05、P04 和 F01，避免文档权限与紧急停用失效。随后打通 P03、P01。知识库权限由知识模块执行，运维恢复由 Monitoring 和任务所属服务执行，二者不放入插件管理。

## 二、19 项仍有实现缺口

以下为代码核对，未作为线上事故计数。未变化的项目沿用第二轮定位。

| 编号 | 已有进展和剩余问题 |
| --- | --- |
| A03 | [令牌引用](backend/internal/httpapi/assistant/mcp_plugins.go#L147)仍指向进程内 map。需在重启后通过 Secret 恢复授权。 |
| P02 | [包校验](../praxis-plugins/backend/internal/governance/packages.go#L439)检测组件和依赖名称，仍缺依赖是否存在、是否适用的判断。 |
| P05 | [验签](backend/internal/httpapi/assistant/package_distribution.go#L103)重测正确签名通过，缺摘要和签名拒绝。分发列表已移到插件路径，但未发现下载验签的生产调用。[列表客户端](backend/internal/httpapi/assistant/package_distribution.go#L49)发送 Bearer 服务令牌，[服务端委托入口](../praxis-plugins/backend/internal/governance/auth.go#L105)要求专用服务及主体请求头。待验真实员工安装、强制更新与撤销。 |
| P06 | [刷新前](backend/internal/httpapi/assistant/mcp_plugins.go#L744)已有校验，未见完整 SaaS 账号和 OAuth 授权范围验证。 |
| F02 | 两类包发布后通知实测都是 pending，修正了提前标记成功。未找到[投递函数](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L870)在生产中的调度入口，需证明自动首发、失败和去重重试。 |
| M01 | [目录](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/management.go#L499)带角色，[运行时](../praxis-llm-gateway/backend/internal/composition/runtimeprincipal/authenticator.go#L124)仍未填 Roles，按角色选择与调用可能不一致。 |
| M02 | [带凭据探测](../praxis-llm-gateway/backend/internal/handlers/modelgateway/probe.go#L17)仍只有可选接口和调用处，未找到生产实现。 |
| Q01 | [准入请求](../praxis-llm-gateway/backend/internal/handlers/modelgateway/service.go#L105)已转发组织和角色字段，角色仍受 M01 影响。需验证真实角色预算、组织共享上限与并发消费。 |
| Q02 | [查零用量账号](../praxis-llm-usage/backend/internal/httpapi/usage/topup.go#L245)仍只传登录者本人，缺企业账号全集。 |
| I02 | [权限预览](../praxis-plugins/backend/internal/governance/http.go#L296)身份查询失败时使用表单输入，模型列表仍未计算目标员工的实际授权。 |
| I05 | [就绪探测](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L410)跳过缺配置的依赖，缺租户账号、预算、模型与知识空间就绪判断。 |
| W01 | [联网执行](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L268)未使用受管凭据引用连接提供商。 |
| H01 | [版本路径](../praxis-console/frontend/src/pages/OverviewPage.tsx#L65)已改对。当前主要为三项计数，缺调用趋势、失效连接和风险筛选下钻。 |
| H02 | [关联查询](../praxis-plugins/backend/internal/governance/cross_service.go#L134)尚未覆盖知识、运维事件和统一受控导出。 |
| K01 | [扫描](backend/internal/knowledge/sync.go#L109)存储分块参数，未见其驱动分块、索引构建和查询。 |
| K04 | [搜索与原文](backend/internal/knowledge/store.go#L482)已按文档过滤，仍受 K02 影响，缺图片、引用定位及旧引用撤权联动。 |
| O01 | [采集](../praxis-monitoring/backend/internal/composition/runtime.go#L330)已读取实时数据，但通用健康状态不足以证明权限同步健康，缺容量和同步专项指标。 |
| O02 | [数据控制](../praxis-monitoring/backend/internal/operations/store.go#L244)暂停、恢复和并发调整仍只改本地状态，部署未配置远端控制目标。 |
| O03 | [重跑客户端](../praxis-monitoring/backend/internal/operations/executors.go#L114)缺部署映射及所属服务接收端，待验证真实执行回执。 |

## 三、9 项待联调或补证

| 编号 | 尚需证明 |
| --- | --- |
| A01 | 真实 Console 登录、插件会话交换、读取与退出失效。 |
| A02 | 空规则默认拒绝已有验证，仍需从真实员工身份比较目录、预览、直接调用与撤销。 |
| P07 | Compose 已改用 PRAXIS_PLUGINS_DATA，需按正式部署重建后回读包和记录。 |
| Q03 | 真实账本调整已有测试。需覆盖入账与申请状态分步提交的中断恢复、并发驳回及跨期。 |
| K03 | 补验来源端推送、更新、删除、吊销与个人空间隔离。 |
| M03 | 本轮实测 Usage 已接受 google_generate_content。需验证真实上下游流式、非流式、工具调用和结算。 |
| I01 | 调岗、停用后的跨业务旧会话撤权。 |
| I03 | 真实 LDAP 登录、账号映射与退出。 |
| I04 | 提供独立目录预配路径，验证用户和外部群组增改停用以及重复推送。旧接口的拒绝用例不能证明预配成功。 |

## 证据范围

本轮对照 8 个仓库的提交差异。重新执行 Plugins、Gateway、Usage、Monitoring 的全部 Go 测试，及 Recorder 的 knowledge、assistant 和 Identity 的 identitymodule 测试，共 53 个有测试的包通过。另用临时 Go 测试覆盖层、SQLite 测试库和模拟 HTTP 响应复核。审批角色和目录版本通过临时库设置，紧急停用、审批和员工下载调用实际业务函数。K02 写入异常使用临时库故障注入。测试未连接生产数据和真实外部服务，不能据此推断已发生数据泄露。未改业务代码或原 TODO。
