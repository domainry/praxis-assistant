# Praxis 企业 TODO 完成度复核

对照 [34 项原始验收条件](PRAXIS_ENTERPRISE_TODO.md)，保留原勾选及验收记录供追溯。原清单在 Recorder `a96ad40` 一次性勾完。以下结论按复查时各仓库的后续实现修正。

**9 项有直接反证，22 项仅部分交付，3 项证据不足。** 建议前 31 项重开，后 3 项待复验。这里判断的是整项能否通过验收，不能据此推断开发者的主观意图。相对链接指向同级仓库，行号以本次快照为准。

| 仓库 | 核对版本 | 仓库 | 核对版本 |
| --- | --- | --- | --- |
| Recorder | a78a3b2 | Plugins | 3e3c157 |
| Gateway | 7171510 | Usage | 301bd71 |
| Identity | c9af106 | Console | ad1fa6b |
| Monitoring | f0bac57 | Deploy | 89702a7 |

## 一、9 项有直接反证

| ID | 当前行为与代码证据 | 再次勾选前必须验证 |
| --- | --- | --- |
| P03 | [分析接口](../praxis-plugins/backend/internal/governance/http.go#L370)指定[静态分析器](../praxis-plugins/backend/internal/governance/packages.go#L113)。它按静态发现决定风险，模型名写死，输入量按片段数乘 120，输出固定 180，直接填入完成标记。 | 两类包均能关联真实受管模型请求、报告和计量。断开模型后不能进入可批准状态。 |
| A02 | [插件无规则回退](../praxis-plugins/backend/internal/governance/authz.go#L230)在无角色限制时允许使用。[模型授权](../praxis-llm-gateway/backend/internal/domain/modelgateway/routing_policy.go#L306)对空规则和全部禁用也放行。 | 未授权员工默认不可用。删除最后一条允许规则后，旧会话也不能调用。 |
| A01 | [插件清单](../praxis-plugins/frontend/scripts/write-module-manifest.mjs#L54)声明浏览器会话路径，[Console](../praxis-console/frontend/src/modules/transport.ts#L285)向其追加 `/code/exchange`。插件 [HTTP 处理器](../praxis-plugins/backend/internal/governance/http.go#L65)未注册该端点，本地处理器实测 404。 | 从真实 Console 登录后完成插件会话交换、读取、按权限写入和退出失效。 |
| Q03 | [审批事务](../praxis-llm-usage/backend/internal/runtimebindings/usageledger/sql_topup.go#L285)只更新申请状态和入账时间。[HTTP 层](../praxis-llm-usage/backend/internal/httpapi/usage/topup.go#L146)直接返回申请记录。未写额度调整和账本。 | 申请 100 单位，批准后可用额度增加 100，账本恰有一条关联流水，重复操作和重启不改变结果。 |
| O01 | [诊断接口](../praxis-monitoring/backend/internal/httpapi/operationsapi/routes.go#L38)把上游健康和积压数固定传为 `true, 0`。 | 制造测试队列积压和上游不可用，页面分别显示实际数量和未知状态。 |
| O02 | [数据操作](../praxis-monitoring/backend/internal/operations/store.go#L218)中重建、修复和重放分支只增加修订号，删除预检直接返回通过。 | 从目标服务回读修复结果和任务回执。目标不可用时不能报成功，预检须返回真实影响范围。 |
| O03 | [恢复操作](../praxis-monitoring/backend/internal/operations/store.go#L310)写入 recovered 并增加次数，未调度执行。[所属服务](../praxis-monitoring/backend/internal/httpapi/operationsapi/routes.go#L98)来自请求体。 | 由可信身份校验所属服务，恢复后能关联一次真实重跑及其执行结果。 |
| F02 | [通知重试](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L728)直接写 sent、清错误、增加次数，未调用投递服务。 | 投递失败要保留失败原因，重试成功须有接收回执，业务决定只执行一次。 |
| I03 | LDAP 表单已增加，但[返回列表](../praxis-identity/frontend/src/project-client-sso.ts#L163)和[配置解析](../praxis-identity/frontend/src/project-client-sso.ts#L232)仍只接受 OIDC、SAML。 | 保存 LDAP 后刷新回读，再验证实际登录、账号映射、退出和会话撤销。 |

## 二、22 项已有局部实现，原验收条件仍未满足

| ID | 已有实现及缺项 | 复验重点 |
| --- | --- | --- |
| A03 | 申请理由已与令牌分离。连接仍把 [AuthHeader](backend/internal/httpapi/assistant/mcp_plugins.go#L665)放入记录，[整体序列化写入对象存储](backend/internal/httpapi/assistant/mcp_plugins.go#L142)。 | 由 Secret 托管，业务记录只含引用。当前未证实真实凭据泄露。 |
| P01 | 已合并菜单。[批准请求](../praxis-plugins/frontend/src/index.js#L597)未带目录修订号，[后端](../praxis-plugins/backend/internal/governance/store.go#L872)仅在传入正值时检查。 | 打开待审项后变更目录，旧页面提交必须冲突并重新审阅。 |
| P06 | 调用前已解析连接。[刷新](backend/internal/httpapi/assistant/mcp_plugins.go#L741)直接访问旧地址并覆盖工具列表，未先复核企业授权。 | 停用后刷新不得连接外部服务。工具变更须复核，验证 SaaS 账号和 OAuth 范围。 |
| P07 | 有 SQLite 与重启测试。[边缘路由](../praxis-deploy/edge/Caddyfile#L107)指向 plugins，但[正式 Compose](../praxis-deploy/compose.yaml)未定义对应服务和持久卷。 | 使用正式部署清单重建，回读包、版本、授权与审计并验证模块签名。 |
| M01 | 已在[调用前判定](../praxis-llm-gateway/backend/internal/handlers/modelgateway/service.go#L72)。网关生产代码读取组织和祖先组织字段，未找到身份接入层填充这些字段的路径。 | 使用真实组织成员和下级成员核对目录、直调与故障切换，调岗后重试。 |
| P02 | 有上传和压缩包校验。[依赖及执行组件](../praxis-plugins/backend/internal/governance/packages.go#L280)仅赋值，缺少支持范围校验。 | 不支持的组件和缺少的依赖要明确报错并阻止发布。 |
| P04 | 已检查自批、状态和报告摘要。[发布事务](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L559)接受 P03 生成的报告，直接写清单工具，未比对审批时目录修订号或已审工具摘要。 | 旧报告、过期目录、工具变更均不能发布。验证批准范围与实际范围一致。 |
| P05 | 有[包分发接口](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L632)。在 Client、Code、Recorder 未找到对该分发路径的实际消费。 | 在员工端验证下载验签、设备同步、强制更新、禁用旧包及依赖权限。 |
| F01 | [定义可保存和发布](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L280)，但审批未依据定义的指定人或角色校验，额度审批另走 Usage。 | 发布仅甲能批的版本，验证有通用审批权限的乙无法代批，两条业务链均遵循定义。 |
| H02 | [审计查询](../praxis-plugins/backend/internal/governance/store.go#L1121)只查插件事件表，缺少跨服务关联。 | 用请求号查到身份、插件、网关与用量事件，并按权限导出。 |
| I02 | [按资源查询](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L247)返回规则列表。[预览](../praxis-plugins/backend/internal/governance/http.go#L282)接受调用者提供的组织、角色。 | 按真实员工解析有效关系，双向展示模型与插件授权来源、过期和例外。 |
| I05 | [就绪判断](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L309)只需目录非空、已发布流程至少两条。 | 缺账号、模型、密钥、预算或知识空间时准确显示未就绪，重试无重复分配。 |
| M02 | [可达性探测](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/transport.go#L77)不带凭据，新增错误分类不能证明凭据有效。 | 分别验证网络可达、凭据有效和真实试调用成功，记录路由及用量。 |
| W01 | 有[配置和授权判定](../praxis-plugins/backend/internal/governance/enterprise_extensions.go#L200)，未见这条受管链路执行搜索、抓取并返回来源。 | 用仅允许搜索的员工实际搜索，验证正文抓取被拒并有审计。 |
| Q01 | [额度计算和预算判定](../praxis-llm-usage/backend/internal/domain/usageledger/quota_hierarchy.go#L38)已有函数，未找到生产扣费路径调用，组织和角色参数校验已增加。 | 多人并发消耗，证明组织、企业和个人上限同时生效。 |
| Q02 | [零用量账号报表构建](../praxis-llm-usage/backend/internal/domain/usageledger/quota_hierarchy.go#L152)未发现生产调用。 | 新建零调用账号，在真实查询页找到本人、命中规则和可用余额。 |
| K01 | Recorder 已有[空间和来源 API](backend/internal/httpapi/assistant/knowledge_http.go#L22)，缺来源扫描、索引参数和同步状态管理。 | 配置来源后能看到实际扫描结果、失败原因及撤销结果。 |
| K02 | [本地授权记录](backend/internal/knowledge/store.go#L291)能过滤员工，未见真实飞书和 Filez 授权、预检、身份映射与权限同步。 | 从来源端撤销访问，验证目标员工不再收到正文或片段。 |
| K03 | [推送接口](backend/internal/httpapi/assistant/knowledge_http.go#L143)支持新增和更新，缺按外部文档标识删除的处理。 | 重复推送、更新、删除及吊销后写入分别验收。 |
| K04 | 已有[搜索和原文](backend/internal/httpapi/assistant/knowledge_http.go#L167)，缺图片预览、引用定位与下载撤权联动。 | 撤权后同时复查历史链接、引用、预览与下载。 |
| K05 | 有[版本写入和建议存储](backend/internal/knowledge/store.go#L470)，[HTTP 层](backend/internal/httpapi/assistant/knowledge_http.go#L206)只接入部分操作。 | 实际操作并发草稿、建议审批、确认、归档和受控下载，核对执行回执。 |
| H01 | [概览](../praxis-console/frontend/src/pages/OverviewPage.tsx#L40)按导航权限显示固定入口和说明，未取真实风险与待办数据。 | 产生一条待审与一次分析失败，概览数值、筛选下钻、异常和空态均可复核。 |

## 三、3 项证据不足，暂不判为虚假完成

| ID | 现有证据与待复验内容 |
| --- | --- |
| I01 | Identity 已有成员、组织、角色和账号安全测试，缺少同一员工调岗、停用后在各业务旧会话同步失权的记录。 |
| I04 | [原引用的 SCIM 测试](../praxis-identity/backend/internal/httpapi/identitymodule/service_account_alias_test.go#L112)断言旧路径返回 404。它只能证明旧入口受限，需提供独立预配入口、用户与群组增改停用和重复推送的成功证据。 |
| M03 | [Google 协议测试](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/google_protocol_test.go#L9)验证构造的请求、用量解析和流片段。缺真实上游往返、工具调用、取消、重试与结算证据。 |

## 复核范围与边界

- 知识库和运维独立于 Plugins。原记录引用的 Plugins `56d6f11` 只把知识和运维写成包，当时服务构建没有引入。后续 `17b6261` 已移除两包。本次按 Recorder 的知识接口和 Monitoring 的运维接口重新判断。插件只负责工具授权，文档访问由知识服务裁决，恢复任务由归属服务执行。
- 重跑 Plugins、Gateway、Usage 后端全套 Go 测试，另跑 Identity 的 identitymodule、Monitoring 的 operations 和 operationsapi、Recorder 的 K01 与 P06 相关测试。命令均成功，operationsapi 无测试文件。未使用真实企业账号、外部模型或生产数据做端到端验收。
- 用临时 Go 测试和临时 SQLite 分别探测处理器、默认分析器和授权函数。会话交换返回 404。直接传空片段给默认分析器得到完成标记和 0/180 输入输出量。严格模式下，已批准且无规则、无角色限制的条目得到允许。探测针对函数与处理器，不代表上传空包能通过文件检查。
- 建议先修 A01、A02、P03、P04、Q03 和 O01–O03。复验必须从使用方回读有效权限、实际模型请求、账本流水、目标服务执行结果，不能只断言写入状态成功。
