# Praxis 企业 TODO 第二轮复核

对照 [原始 34 项](PRAXIS_ENTERPRISE_TODO.md) 和 [首次审计](PRAXIS_ENTERPRISE_TODO_AUDIT.md)。本次按修复后的代码重新判定，未改原始记录。**8 项复现反例，18 项仍有实现缺口，8 项待联调或补证。** 建议重开前 26 项。8 个编号中有的来自同一条业务流程，不能按 8 起独立事故理解。

| 核对仓库 | 版本 | 核对仓库 | 版本 |
| --- | --- | --- | --- |
| Recorder | f9ddb2b | Plugins | c6b2ec2 |
| Gateway | 51a17bb | Usage | 28d1b13 |
| Identity | 917a203 | Console | 562b827 |
| Monitoring | 6458af3 | Deploy | 0b9fb74 |

最先处理知识权限、版本审批、签名和通知。知识数据与权限由知识模块负责，运行监控负责运维。当前两块代码分别在 Recorder 和 Monitoring。Recorder 将插件分发列表挂在知识 API 下，建议移回插件分发入口，保持职责独立。

## 一、隔离测试复现的 8 项

| 编号 | 观察结果 | 再次验收条件 |
| --- | --- | --- |
| K02 | [同步逻辑](backend/internal/knowledge/sync.go#L145)把各文档读者合并成来源级权限。模拟同一来源下两份文档，甲乙各有一份。乙搜索只存在于甲文档的词，实际命中 1 条，应为 0。 | 每份文档各自同步、撤销权限。搜索、正文、引用和下载都要验证。来源整体授权不能代替文档权限。 |
| P03 | [模型报告](../praxis-plugins/backend/internal/governance/packages.go#L265)有真实 HTTP 客户端，但模拟模型只返回风险等级，附请求号和用量后，报告仍为 complete，证据数为 0。另有[请求路径](../praxis-plugins/backend/internal/governance/packages.go#L194)与[网关路由](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L91)不一致，正式 Compose 未传分析模型配置。 | 真实网关能处理请求。缺少必填分析内容时拒绝发布，验证超时、脱敏和重试。 |
| P04 | 上述残缺报告下，独立 Skill 和插件包均进入 published。[批准检查](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L594)比对的范围由[清单直接赋值](../praxis-plugins/backend/internal/governance/packages.go#L145)，缺独立审定的工具定义与目录修订号校验。 | 对报告不完整、工具变更和审批期间目录变化分别测试。失败后旧版本保持可用。 |
| F01 | 临时库将流程定义的 approver_users_json 设为仅允许另一人，清空角色名单，原管理员仍能批准两类包。[执行代码](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L535)只看节点 Approvers，未执行定义级人员和角色限制。 | 用配置页发布限制，非指定管理员应被拒。旧实例使用启动时定义。 |
| F02 | 发布后、调用任何通知投递前，查询两类包的通知行均已是 sent。[发布分支](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L647)直接写成功。重试函数增加了 Webhook，首次投递仍缺失。 | 首次写待发送，收到回执才标成功。关闭接收端验证失败、重试和去重。 |
| P05 | 按[服务端格式](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L664)签名的测试包被[客户端](backend/internal/httpapi/assistant/package_distribution.go#L103)拒绝。去掉摘要和签名后反而返回成功。另有 package_sha256 和 sha256 字段不一致，未找到下载验签的生产调用。 | 统一签名内容和字段，缺少签名、摘要或验签配置必须拒绝。用真实分发接口测试下载、撤销和更新。 |
| P01 | [审批按钮](../praxis-plugins/frontend/src/index.js#L595)读取未声明的 catalog。对构建产物中该表达式做独立求值，得到 ReferenceError。修订号逻辑在发请求前就会失败。 | 在控制台实际点击批准，核对请求及目录版本。刷新目录后旧页面提交应冲突。 |
| M03 | Gateway 有 Google 协议，但 [Usage 校验器](../praxis-llm-usage/backend/internal/domain/usageledger/model.go#L1076)对 google_generate_content 实测返回 false。准入与结算都使用该校验。 | 从客户端经网关真实调用，验证流式、非流式、取消与结算流水。 |

## 二、源码仍有缺口的 18 项

| 编号 | 当前进展与未满足条件 |
| --- | --- |
| A03 | [连接保存](backend/internal/httpapi/assistant/mcp_plugins.go#L147)已去除持久化令牌原文，但 secretVault 是进程内 map，重启后引用无法恢复凭据。需接入 Secret 并验证重启重连。 |
| P02 | [包校验](../praxis-plugins/backend/internal/governance/packages.go#L439)已检查组件类型和依赖名格式，未核实依赖是否存在、版本是否匹配及是否可用。 |
| P06 | [刷新前校验](backend/internal/httpapi/assistant/mcp_plugins.go#L744)已增加。仍需补 SaaS 外部账号和 OAuth 范围复核，以及同名工具定义变化后的重新批准。 |
| M01 | [目录主体](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/management.go#L499)带角色，[调用主体](../praxis-llm-gateway/backend/internal/composition/runtimeprincipal/authenticator.go#L124)未赋 Roles。只按角色授权时两端可能得出不同结果。 |
| M02 | [带凭据探测](../praxis-llm-gateway/backend/internal/handlers/modelgateway/probe.go#L17)仅有可选接口与类型断言，未找到 ProbeTargetWithCredential 的生产实现。 |
| Q01 | Usage 已接收组织与角色，但[网关准入请求](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/usage_client.go#L249)没有 org_ids 和 role_ids。必须从可信调用主体传递并在账本验证共享预算。 |
| Q02 | [零用量查询](../praxis-llm-usage/backend/internal/httpapi/usage/topup.go#L245)只用登录者构造一人成员列表。新增面板仍不能查询企业里从未调用过的其他员工。 |
| I02 | [预览](../praxis-plugins/backend/internal/governance/http.go#L296)查询身份失败时仍回退到表单角色和组织。[模型预览](../praxis-plugins/backend/internal/governance/cross_service.go#L88)取前 50 条路由状态，未按目标员工计算访问结论。 |
| I05 | [依赖检测](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L410)只探测服务 ready，未配置的依赖直接跳过。不能证明当前租户已具备模型、密钥、预算和知识空间。 |
| W01 | [联网执行](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L268)已发 HTTP 请求，未使用配置中的 Secret 授权取凭据，搜索依赖另配的环境变量。需验证真实提供商与来源策略。 |
| H01 | [概览](../praxis-console/frontend/src/pages/OverviewPage.tsx#L65)请求 packages，插件注册的是 [packages/versions](../praxis-plugins/backend/internal/governance/http.go#L358)。待办计数已接入部分接口，调用趋势和风险下钻仍缺。 |
| H02 | [跨服务检索](../praxis-plugins/backend/internal/governance/cross_service.go#L134)已增加，未见覆盖知识与运维的事件关联及统一权限过滤导出。 |
| K01 | [扫描状态](backend/internal/knowledge/sync.go#L109)已写入，分块参数只记入扫描记录，未驱动文档分块和索引构建。 |
| K04 | [下载](backend/internal/httpapi/assistant/knowledge_http.go#L271)已接入，图片预览、引用定位和撤权联动仍缺，且受 K02 影响。 |
| K05 | [接受建议](backend/internal/knowledge/store.go#L565)只改建议状态，未应用补丁或更新正文版本。需验证正文变化、并发冲突和重复提交。 |
| O01 | [实时探测](../praxis-monitoring/backend/internal/composition/runtime.go#L330)已使用采集数据，仍以通用服务健康推断权限同步状态，缺少专项同步与容量证据。 |
| O02 | [远端执行器](../praxis-monitoring/backend/internal/operations/executors.go#L53)已接入部分动作，但正式部署未配置目标映射。暂停、恢复和并发调整仍[只改本地状态](../praxis-monitoring/backend/internal/operations/store.go#L244)。 |
| O03 | [重跑客户端](../praxis-monitoring/backend/internal/operations/executors.go#L114)已增加，部署未配置所属服务端点，在各 Praxis 后端未找到相应重跑接收路由。需验证一次真实恢复和执行回执。 |

## 三、8 项暂不作虚假完成判断

| 编号 | 已核实的改进和剩余证据 |
| --- | --- |
| A01 | [会话交换路由](../praxis-plugins/backend/internal/governance/browser_auth.go#L32)已注册，上轮的本地 404 原因已修。测试模拟 Identity，需真实 Console 登录、交换、读取和退出。 |
| A02 | 插件和模型空规则隔离测试均返回拒绝，上轮默认放行已修。完整权限一致性依赖 M01、I02。 |
| P07 | [正式部署](../praxis-deploy/compose.yaml)已定义服务和卷。环境变量 PRAXIS_PLUGINS_DB 与[启动代码](../praxis-plugins/backend/cmd/praxis-plugins/main.go#L17)读取的 PRAXIS_PLUGINS_DATA 不一致。Docker 工作目录位于挂载卷内，不能据此判定丢数据。待重建回读。 |
| Q03 | [测试](../praxis-llm-usage/backend/internal/runtimebindings/usageledger/sql_topup_test.go#L76)已执行真实 AdjustCredits 并回查 SQLite 余额与流水。入账和审批状态分两步，需验证并发驳回、故障恢复和跨期入账。 |
| K03 | [按外部 ID 删除](backend/internal/knowledge/store.go#L368)已实现，待验证真实推送端增改删、吊销与个人空间隔离。 |
| I03 | LDAP 表单、解析和服务端投影已增加支持。未在真实 LDAP 目录完成登录、回读和撤销。 |
| I01 | 缺同一员工调岗、账号停用后各业务旧会话失权的验收记录。 |
| I04 | [旧 SCIM 接口测试](../praxis-identity/backend/internal/httpapi/identitymodule/service_account_alias_test.go#L112)仍只证明旧入口关闭。未提供独立预配成功和同步重试证据。 |

## 核验方法

重跑 Plugins、Gateway、Usage、Monitoring 的 Go 测试，以及 Recorder 的 knowledge、assistant 和 Identity 的 identitymodule 测试，均通过。另用临时 Go 测试覆盖层、临时 SQLite 和本地模拟响应核对边界。审批用例沿用测试夹具，临时指定另一名审批人并令模型仅返回风险等级，检查发布结果和首次投递前的通知行。P01 单独执行构建产物中的表达式，未操作真实管理员页面。未连接真实企业目录、生产模型、外部文档或生产账本。未发现或验证真实数据泄露。
