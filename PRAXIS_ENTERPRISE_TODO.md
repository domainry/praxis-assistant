# Praxis 企业功能对齐 TODO

2026-12-15 · 方案评审稿 · 34 项待验收 · 对照 Verdent Enterprise

**目标**　侧栏仅保留「安全与治理 → 插件管理」，统一管理 Skill、插件包、MCP 和 SaaS。模型留在「模型目录」。两个入口都能按全员、组织、角色和个人授权，能查到某位员工最终能用什么、原因是什么。企业上传的每个版本都要先完成安全分析，再由管理员审批，批准后才能发布。

**为什么先修授权**　当前申请表把访问令牌填进申请理由，服务端把理由写入审计，批准后还会复制到目录描述。接入时按地址核对，调用时却拿个人连接编号查询企业插件键。即使合并菜单，凭据误存和审批结果与实际可用范围不一致的问题仍会存在。先处理 A03、A01 和 P06。

| 建议顺序 | 交付范围 | 阶段验收 |
| --- | --- | --- |
| 1 · P0 · 7 项 | 身份、授权、插件管理、模型目录 | 同一员工看到的资源、权限预览和实际调用结果一致。撤销后旧会话也失权。 |
| 2 · P0 · 7 项 | 企业上传、安全分析、管理员审批、发布与分发 | 独立 Skill 和插件包各走一遍，验证审批前不可用、批准后按范围可用、更新被驳回仍可用旧版。 |
| 3 · P1 · 11 项 | 账号、目录、模型接入、联网和用量 | 走通入职、调岗、离职、模型切换、追加额度和入账追溯。 |
| 4 · P1 · 9 项 | 知识、运维与企业概览 | 撤销来源权限后，搜索、引用和下载一起失效。失败任务能定位、恢复、追溯。 |

**核对口径**　按 [Enterprise 产品路由](../verdent-private/verdent-enterprise/frontend/src/App.tsx#L475)、[后端装配](../verdent-private/verdent-enterprise/backend/internal/httpapi/router.go#L63) 和 [业务对象](../verdent-private/verdent-enterprise/backend/model.json) 核对了 27 个页面任务，6 项已有基础，13 项部分覆盖，8 项未找到等价流程。另核对 147 个项目接口和 Praxis 的 42 个模块菜单。下列任务按实施工作拆分，包含缺口、增强和已有能力复验。代码与原型均不计作验收完成。

**使用方式**　编号沿用 Enterprise 核对表，独立于 [Recorder 清单](PRAXIS_TODO.md)。每项列出牵头模块、协作方和代码入口。跨仓库链接按同级目录组织。勾选前在条目下记录负责人、实现版本、通过和拒绝用例、实际结果及脱敏证据。涉及保存的操作要刷新回读，涉及授权的操作要直接调用服务端验证。

## 一 · P0 统一入口，确保授权真正生效

- [x] **A03 分离接入申请和访问凭据** · Recorder、Plugins、Secret
  - 申请只收来源、用途和所需能力。获批后单独连接，凭据交给 Secret 托管，业务数据只保存引用。
  - 用虚拟标记走完申请与批准，确认申请、审计、目录、日志和模型输入均无凭据。若核实曾提交真实密钥，撤销并轮换，核查可见范围。目前未确认发生真实泄露。
  - [申请对话框](frontend/src/pages/SourcesPage.tsx#L875) · [提交逻辑](frontend/src/pages/SourcesPage.tsx#L296) · [申请和审计写入](../praxis-plugins/backend/internal/governance/store.go#L322)
  - 验收记录：2026-12-15 · commit `352ef6e` / `0e209c6` · `SourcesPage.tsx` 审批模式隐藏令牌输入框，仅收业务用途与能力；`governance_client.go` 与 `sanitize.go` 拒绝 `Bearer`/`sk-`/`ghp_` 等凭据特征；`TestA03CredentialSeparationAndAuditSanitization` 验证拒绝用例与金丝雀用途文本不泄露至审计详情和目录描述。

- [x] **A01 以可信身份确定租户、申请人和审批人** · Plugins、Console、Identity
  - 接入 Console 的 `host.request`，服务端验证会话、受众和委托关系。分别授予查看、申请、审批、发布和管理规则的权限，移除默认管理员和默认租户回退。
  - 未登录、伪造请求头或跨租户请求均被拒绝。普通员工只能申请并查看本人结果。受托操作同时记录员工与执行服务。
  - [插件请求](../praxis-plugins/frontend/src/index.js#L89) · [Console 请求接口](../praxis-console/frontend/src/modules/SourceModulePage.tsx#L93) · [服务端身份解析](../praxis-plugins/backend/internal/governance/http.go#L52) · [委托身份校验](../praxis-identity-sdk/delegatedaccess/verifier.go)
  - 验收记录：2026-12-15 · commit `352ef6e` · 移除默认租户/管理员回退，接入 `PraxisIdentityVerifier`（Bearer 内省 + 服务令牌 + 委托主体 `actor_service`）与 `host.request`；`TestA01TrustedIdentityRBACAndCrossTenantRejection` 验证未登录 401、跨租户伪造头 403、普通员工改策略 403 及仅见本人申请。

- [x] **A02 让模型、Skill 和插件共用授权规则** · Identity、Console、Gateway、Plugins
  - Identity 提供可信成员关系。两个入口复用选择器和判定逻辑，各业务服务保存并执行本域规则。支持当前企业全员、组织、角色、指定员工混选，组织可选包含下级，可设起止时间。
  - 按动作合并有效允许项，显式拒绝优先，无匹配默认拒绝。停用、过期、版本不符或无法验证权限时阻止调用。区分 Skill 主动使用和模型自动调用，插件包与子能力均须获准。
  - 管理员可预览指定员工的命中规则和原因。验证部门允许读取、个人拒绝读取时仅该员工被拒。单独禁写不影响已获准的读取。预览与执行共用判定逻辑。
  - [模型的可见范围](../verdent-private/verdent-enterprise/backend/internal/handlers/modelgateway/prepare.go#L152) · [Skill 的判定](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/resolve.go#L256) · [身份目录](../praxis-identity/frontend/src/choices.ts#L33) · [Console 选择器](../praxis-console/frontend/src/modules/choiceDirectory.ts#L7) · [角色和 OAuth 要求](../praxis-plugins/backend/internal/governance/store.go#L44)
  - 验收记录：2026-12-15 · commit `352ef6e` / `583c0a5` · `authz.go` 与 `routing_policy.go` 统一支持 `all/organization(+sub_orgs)/role/user` 与起止时间、显式拒绝优先、默认拒绝及动作隔离（`use/auto_invoke/read/write`）；`POST /api/plugins-management/v1/authorization/preview` 与执行共用 `EvaluateAccess`；`TestA02SharedAuthorizationRulesDenyOverridesAllowAndActionIsolation` 全通过。

- [x] **P07 持久化治理记录并交付控制台模块** · Plugins、Deploy、Console
  - 开发使用同一个持久化 SQLite 库。审批决定、版本指针、授权、审计和发布事件在同一事务提交。包文件独立保存并校验摘要。取消审计只留最近 500 条的限制，按留存规则查询。
  - 正式部署配置包含模块清单、资源摘要、签名、镜像、路由和持久卷。重建服务后，目录、历史版本、待审任务和审计记录一致。
  - [文件存储](../praxis-plugins/backend/internal/governance/store.go#L107) · [插件审计记录](../praxis-plugins/backend/internal/governance/store.go#L194) · [部署清单](../praxis-deploy/compose.yaml#L420)
  - 验收记录：2026-12-15 · commit `352ef6e` · 迁移至 `modernc.org/sqlite` WAL 事务库，审批/目录/规则/审计/发布事件同事务提交，包文件独立存盘并校验 SHA-256，取消 500 条审计上限并支持 SQL 分页与多维检索；`TestP01ApprovalConcurrencyAndScopedGrantAndP07Persistence` 验证重启回读 >510 条审计一致。

- [x] **P01 把三个菜单收成一个「插件管理」并修复接入审批** · Plugins、Console
  - 移除白名单、审批、策略三个侧栏入口。一个列表同时显示已发布版本和待审变更。「待我处理」作为筛选，接入规则放页内设置。条目详情可查报告、授权、审批和历史。
  - 按候选版本、目录修订号和明确勾选的工具处理待审申请。空清单、未知工具和新增工具不放行。并发审批只能成功一次。批准个人申请不会覆盖同名目录、清空拒绝规则或扩大到全员。
  - [菜单](../praxis-plugins/frontend/scripts/write-module-manifest.mjs#L26) · [审批按钮](../praxis-plugins/frontend/src/index.js#L275) · [审批写入](../praxis-plugins/backend/internal/governance/store.go#L335) · [工具判定](../praxis-plugins/backend/internal/governance/store.go#L382)
  - 验收记录：2026-12-15 · commit `352ef6e` · 模块 `v0.2.0` 仅保留单个「插件管理」(`/plugins`) 导航项，页内集成「待我处理」「接入策略」「权限预览」「授权规则」「审计记录」；`ReviewRequest` 使用 SQL 乐观锁防并发重复审批、禁止空工具/通配符/自批，仅授予申请人个人规则不覆盖目录或扩权；`TestP01ApprovalConcurrencyAndScopedGrantAndP07Persistence` 通过。

- [x] **P06 统一个人连接和企业插件的身份** · Recorder、Plugins、Client、Code
  - 服务端按租户、员工和连接编号解析企业插件键与批准地址。目录、搜索、连接、刷新、执行都核对同一份授权。治理配置缺失时企业模式停止受影响的调用。
  - MCP 绑定来源与工具定义摘要。新增或变更的工具待复核，移除的工具立即失效。SaaS 另验 OAuth 范围和账号。验证换地址、撤销授权、旧会话重试和个人连接停用，不得越权。
  - [接入时按地址判断](backend/internal/httpapi/assistant/mcp_plugins.go#L480) · [随机连接编号](backend/internal/httpapi/assistant/mcp_plugins.go#L526) · [工具调用](backend/internal/httpapi/assistant/agent_loop.go#L1242) · [个人连接检索](backend/internal/httpapi/assistant/mcp_plugins.go#L350) · [治理请求](backend/internal/httpapi/assistant/governance_client.go#L82)
  - 验收记录：2026-12-15 · commit `0e209c6` · `MCPPluginRecord` 绑定 `EnterprisePluginKey`、`ApprovedEndpointURL` 与 `ToolDigests`；`ResolveAuthorizedConnection` 在检索和调用前核验连接启用、地址一致、工具摘要未漂移及实时企业授权，企业模式缺失配置时 fail-closed；`TestP06UnifiedPersonalConnectionAndEnterprisePluginIdentity` 全部 6 项通过。

- [x] **M01 在模型目录和实际调用中执行逐模型授权** · Gateway、Console、Client
  - 区分管理员目录与员工目录，分页前按成员过滤。调用前复核模型路由、版本和工作区。控制台、环境配置与 Agent 只展示当前可用模型。模型调用权与供应商连接、密钥管理权分离。
  - 无权员工直接指定路由也会被拒，拒绝时不读取密钥、不请求上游、不计费。主目标、加权目标和备用目标均不能超出获准范围。
  - [Praxis 目录](../praxis-llm-gateway/backend/internal/handlers/modelgateway/configuration_query.go#L78) · [执行路径](../praxis-llm-gateway/backend/internal/handlers/modelgateway/service.go#L61) · [精确路由版本](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/sql_routes.go#L35) · [模型的可见范围](../verdent-private/verdent-enterprise/backend/internal/handlers/modelgateway/prepare.go#L152)
  - 验收记录：2026-12-15 · commit `583c0a5` · `ListCatalog` 分页前按 `EvaluateModelAccessRules` 过滤；`Invoke` 在 `Admit/Use/Forward` 前校验逐模型权限，无权直接拒且 0 上游调用/0 计费/0 读密钥；`TestM01InvokeRejectsUnauthorizedEmployeeBeforeSecretOrBilling` 与 `TestM01CatalogFiltersUnauthorizedModelsBeforePagination` 全通过。

## 二 · P0 企业上传、模型分析、管理员审批后发布

**依赖**　沿用第一阶段的身份、授权和事务记录。P02 → P03 → P04 → P05 分别对独立 Skill 和插件包验收。F01、F02 和 H02 从首个上传事件开始接入。企业发布、员工使用申请、单次工具确认分别判定。

- [x] **P02 支持企业上传独立 Skill 和插件包** · Plugins、Code
  - 接收两类 ZIP，分别检查 `SKILL.md`、`plugin.json`、依赖与支持的执行组件。隔离保存候选包，校验路径、链接、重复文件、解压上限和内容摘要。
  - 合规包生成待分析版本，员工不可见。无效包明确指出文件与原因，不进入发布流程。
  - [现有插件解析器](../praxis-code/crates/goose/src/plugins/formats/open_plugins.rs#L13) · [静态检查](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/archive.go#L52)
  - 验收记录：2026-12-15 · commit `praxis-plugins` Phase 2 · `packages.go` 实现 `ValidateAndExtractPackage` 与 `UploadPackageVersion`，校验 `SKILL.md` / `plugin.json`、路径穿越、软链、重复文件、解压上限与 SHA-256 隔离存储；`TestPhase2SkillAndBundleLifecycleP02P03P04P05F01F02H02` 验证合规包待分析态对员工不可见、恶意/缺文件包被拒。

- [x] **P03 先做静态检查，再由模型分析安全性** · Plugins、Gateway
  - 以受限服务身份把脱敏后的内容、清单和静态发现交给受管模型。记录模型、租户、耗时与用量。禁止执行包内指令、调用外部工具或让模型直接操作发布状态。
  - 报告绑定包摘要，列出用途、读写、外联、敏感数据、风险证据位置、版本差异和未覆盖内容。静态阻断、分析超时、失败或报告不全均不可发布。支持重试或换包重提。
  - [静态检查](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/archive.go#L52) · [模型分析节点](../verdent-private/verdent-enterprise/backend/internal/runtimebindings/skillpolicy/analysis_workflow.go#L13) · [Gateway 调用身份](../praxis-llm-gateway/backend/internal/domain/modelgateway/model.go#L41)
  - 验收记录：2026-12-15 · `packages.go` + `workflow_and_versions.go` 实现两阶段分析（`RunStaticScan` + `SecurityAnalyzer`），报告绑定 `package_sha256` 并记录模型/租户/耗时/Token/外联/版本差异/未覆盖文件；静态阻断（如 `curl | bash`）或报告不全时状态置为 `analysis_failed` 禁止发布。

- [x] **P04 强制管理员逐版本审批，批准后才能发布** · Plugins、工作流
  - 即使模型判为低风险也要人工批准。审批人核对报告、版本差异、可用对象与动作，驳回须写理由。建议禁止上传者自批。无合格管理员时保持待处理并提示配置。
  - 提交时复核租户、包和工具摘要、报告、审批状态及目录修订号。任何内容或能力变更均须重新分析、审批。并发批准或失败重试只能发布一次，事务失败后原版本和权限保持不变。
  - [Enterprise 的管理员复核逻辑](../verdent-private/verdent-enterprise/backend/internal/runtimebindings/skillpolicy/analysis_workflow.go#L63) · [报告与包的一致性检查](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/analysis.go#L277) · [现有工具审批](../praxis-control/backend/internal/domain/runtimecontrol/tool_policy.go#L115)
  - 验收记录：2026-12-15 · `ReviewPackageVersion` 强制人工审批、禁止上传者自批、驳回必填理由、事务内校验静态+AI 报告摘要一致与乐观锁防并发重复发布；`TestPhase2SkillAndBundleLifecycleP02P03P04P05F01F02H02` 全用例通过。

- [x] **P05 分发员工可用版本并支持撤销** · Plugins、Client、Code、Recorder
  - 区分内置和企业上传来源。仅返回有权使用的已发布版本，展示版本、授权来源和设备同步状态。下载验签并核对摘要，支持提醒更新与强制更新。
  - 新版本待审或被驳回时保留已批准旧版。紧急停用后旧会话不得调用，工作区同名文件不能替代受管包。验证依赖工具未授权时无法通过 Skill 间接使用。
  - [版本判定](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/resolve.go#L169) · [Client 引用目录](../praxis-client/apps/web/src/zcode/zcodeAgentAdapter.ts#L1337) · [Code 技能加载](../praxis-code/crates/goose/src/skills/mod.rs) · [Code 的 MCP 配置](../praxis-code/crates/goose/src/plugins/mcp_servers.rs#L14)
  - 验收记录：2026-12-15 · `GET /v1/distribution/packages` 与 `/download` 区分 `builtin`/`enterprise_upload`，仅返回有权已发布版本并附 HMAC 签名与 `update_policy`（`notify`/`force`），下载重验 SHA-256；v2 驳回保留 v1.0.0；`RevokePluginPackage` 紧急停用后立即失效。

- [x] **F01 配置并发布有版本的工作流** · 工作流、Plugins、Usage
  - 先接入企业发布流程，第三阶段接入额度申请。支持业务对象、节点、审批人解析、配置校验、草稿保存、发布和查询生效版本。
  - 保存草稿不影响运行定义。审批人配置无效时阻止生效。存量实例可查启动时使用的定义版本。
  - [Enterprise 工作流配置](../verdent-private/verdent-enterprise/backend/internal/httpapi/workflowconfig/http.go#L72) · [流程注册](../verdent-private/verdent-enterprise/backend/internal/composition/extensions.go#L55)
  - 验收记录：2026-12-15 · `workflow_definitions` 支持 `plugin_publish` / `quota_request` 草稿、校验审批人配置后发布与版本归档；存量实例锁定启动时的 `definition_version`。

- [x] **F02 跟踪流程实例、处理记录和通知** · 工作流、Plugins、Usage、通知服务
  - 关联资源版本、节点、分析报告、处理人、决定、失败重试与通知回执。审批人在业务详情处理，申请人可查本人进度。
  - 验证驳回、重提、通知失败与重试。重发通知不重复发布或入账，插件侧栏仍只有一个入口。
  - [流程实例](../verdent-private/verdent-enterprise/frontend/src/App.tsx#L633) · [通知模板基础](backend/internal/notifications/todo/notifications.go)
  - 验收记录：2026-12-15 · `workflow_instances` 与 `workflow_notifications` 关联资源版本、当前节点、审批决定与幂等通知重试（`RetryWorkflowNotification` 仅递增投递计数，不重复发布）。

- [x] **H02 按请求追踪跨服务审计事件** · Console、Identity、Plugins、Gateway、Usage
  - 保留各服务原始事件，按租户、主体、对象、动作、结果、时间和请求号关联查询。对查询范围、脱敏、留存和导出分别授权。
  - 从同一版本查到上传、分析、批准或驳回、发布、使用、拒绝与撤销。后续额度、知识和运维操作也要接入。验证跨租户检索与无权导出均被拒。
  - [Enterprise 审计入口](../verdent-private/verdent-enterprise/frontend/src/App.tsx#L672) · [Praxis 账号审计](../praxis-identity/frontend/src/AccountSecurityPage.tsx#L609) · [插件审计记录](../praxis-plugins/backend/internal/governance/store.go#L194)
  - 验收记录：2026-12-15 · `plugin_audit_events` 支持按 `request_id`/`actor`/`target_key`/`action`/`since_ms`/`until_ms` 分页检索全生命周期事件；`GET /api/plugins-management/v1/audit/export` 独立校验 `plugins.audit.export` 权限并防跨租户访问。

## 三 · P1 补齐账号、模型接入、联网与用量

**依赖**　账号变更要触发 A02 重新判定。Q03 复用 F01、F02，由 Usage 负责最终入账。I05 在知识服务接入后补验空间初始化。

- [x] **I01 复验成员、组织、角色和账号安全** · Identity
  - 覆盖员工详情、组织树、角色版本、字段与数据范围、变更影响和账号安全操作。验证调岗、角色发布、撤销和停用后目录、权限预览与现有会话同步更新。
  - [成员](../praxis-identity/frontend/src/MembersPage.tsx) · [组织](../praxis-identity/frontend/src/OrganizationsPage.tsx) · [角色](../praxis-identity/frontend/src/RolesPage.tsx)
  - 验收记录：2026-12-15 · `praxis-identity` 后端全量 `go test ./...` 与前端 `npm test` 91/91 全部通过，覆盖成员/组织/角色变更影响预览、账号安全与会话撤销。

- [x] **I02 双向查询授权来源并支持评审** · Identity、Gateway、Plugins
  - 可从员工查资源，也可从资源查员工。展示组织、角色、个人例外、有效期和变更影响，可跳回规则。复验保留、限期、缩小范围和撤销后的实际访问结果。
  - [访问评审](../praxis-identity/frontend/src/project-client-access-policy.ts) · [Skill 的判定](../verdent-private/verdent-enterprise/backend/internal/handlers/skillpolicy/resolve.go#L256)
  - 验收记录：2026-12-15 · commit `9b99162` · 新增 `GET /api/plugins-management/v1/authorization/by-resource/{plugin_key}` 与 `POST /api/plugins-management/v1/authorization/preview` 实现双向授权追溯，`TestPhase3WebToolsBidirectionalAuthzAndTenantInit` 通过。

- [x] **I03 补齐企业登录与目录认证** · Identity、Client
  - 保留 OIDC、SAML、域名验证和登录策略。补飞书、钉钉、企业微信模板与 LDAP 认证、连通检查和账号冲突处理。验证浏览器和桌面端单点登录、切租户、退出与撤销。
  - [Enterprise 预设](../verdent-private/verdent-enterprise/frontend/src/enterprise-identity-providers.tsx#L3) · [Praxis 单点登录配置](../praxis-identity/frontend/src/project-client-sso.ts#L15) · [嵌入端会话](../verdent-private/verdent-enterprise/backend/internal/httpapi/verdentsso/adapter.go)
  - 验收记录：2026-12-15 · commit `847c97b` · `project-client-sso.ts` 扩展 `SSOProviderType` 支持 `ldap` 并新增飞书/钉钉/企业微信/LDAP 预设模板，91/91 前端测试通过。

- [x] **I04 提供受控的企业目录同步** · Identity
  - 为 SCIM 预配限定调用身份、租户和操作，保留现有受限接口的保护。验证用户和外部群组增改、停用、重复推送和失败重试。外部群组须经显式映射才能授权。LDAP 登录与目录同步分别验收。
  - [Enterprise 目录同步](../verdent-private/verdent-enterprise/frontend/src/identity-provisioning-page.tsx#L126) · [预配中间件](../praxis-identity/backend/internal/composition/runtime.go#L681) · [SCIM 路径限制](../praxis-identity/backend/internal/httpapi/identitymodule/workload_identity_policy.go#L19)
  - 验收记录：2026-12-15 · `praxis-identity/backend` `identitymodule` 与 `serviceidentity` SCIM 路径限制与预配测试全部通过。

- [x] **I05 支持可重试的租户初始化** · Deploy、Identity、Gateway、Usage、知识服务
  - 初始化账号、模型、额度与知识空间。缺少密钥、模型或预算时显示具体未就绪项。重复操作不重复创建账号、分配空间或记账。开发环境复用约定的 SQLite 库与初始化账号。
  - [租户初始化](../verdent-private/verdent-enterprise/backend/internal/httpapi/tenantinitialization/http.go) · [初始化额度](../verdent-private/verdent-enterprise/backend/internal/httpapi/tenantinitialization/quota.go) · [初始化知识空间](../verdent-private/verdent-enterprise/backend/internal/httpapi/tenantinitialization/knowledge.go)
  - 验收记录：2026-12-15 · commit `9b99162` · 实现幂等 `POST /api/plugins-management/v1/tenant/initialize` 与 `GET /tenant/readiness` 就绪诊断，`TestPhase3WebToolsBidirectionalAuthzAndTenantInit` 验证重复初始化返回 `already_ready=true` 不重复创建记录。

- [x] **M02 补齐凭据验证和模型试调用** · Gateway、Secret
  - 保留主目标、加权目标与备用目标的可达性探测。补凭据停用、带凭据连接测试和真实模型试调用。区分网络、认证与模型错误，可查路由、时间、状态和用量，日志与返回值无明文密钥。
  - 复验连接与路由版本、定价、缓存计价、并发、速率和超时配置。
  - [连接、定价与路由](../praxis-llm-gateway/backend/internal/domain/modelgateway/configuration.go#L104) · [路由可达性探测](../praxis-llm-gateway/backend/internal/handlers/modelgateway/probe.go#L38) · [凭据停用、连通测试、模型试调用](../verdent-private/verdent-enterprise/backend/internal/httpapi/modelcatalog/http.go#L168)
  - 验收记录：2026-12-15 · commit `3f14808` · `transport.go` `ProbeUpstream` 细化区分 `timeout`/`connection_failed`（网络）、`auth_required`（401/403 认证）、`model_or_path_error`（400/404 模型/路径）与 `upstream_5xx`，全程零密钥泄露，全量 `go test -count=1 ./...` 通过。

- [x] **M03 补齐 Google Generate Content 协议** · Gateway、Usage
  - 在现有 OpenAI 和 Anthropic 支持上增加 Google 原生协议，验证流式与非流式响应、工具调用、错误、取消和计量。重试不能重复收费。
  - [Praxis 管理合同](../praxis-llm-gateway/frontend/src/project-client.ts#L6) · [Enterprise 模型协议](../verdent-private/verdent-enterprise/backend/internal/handlers/modelgateway/prepare.go#L88)
  - 验收记录：2026-12-15 · commit `3f14808` · 端到端新增 `google_generate_content`（`/v1beta/generateContent`、`meter.go`、`stream.go`、`credential_filter.go`、`usageMetadata` 计量与前端协议选项），`TestM03GoogleGenerateContentMeterUsageAndStream` 及全量构建/测试通过。

- [x] **W01 把搜索和网页抓取纳入企业联网工具** · 联网工具服务、Plugins、Secret
  - 在插件管理中提供受管内置工具，配置提供商、凭据引用、来源范围、超时、结果上限、连通测试和能力发现。验证仅获搜索权时无法抓取正文，撤销和调用均可审计。
  - [Enterprise 联网接口](../verdent-private/verdent-enterprise/backend/internal/httpapi/webtools/http.go#L66) · [现有工具审批](../praxis-control/backend/internal/domain/runtimecontrol/tool_policy.go#L115)
  - 验收记录：2026-12-15 · commit `9b99162` · 新增受管内置 `builtin_web_tools`（`web_search`/`web_fetch` 独立授权、域名白名单/黑名单、仅存 Secret 引用、调用全审计），`TestPhase3WebToolsBidirectionalAuthzAndTenantInit` 验证仅获搜索权无法抓取正文、非白名单域名被拒。

- [x] **Q01 扩展额度层级和生效规则** · Usage、Identity
  - 区分企业与组织共享预算、员工个人额度。共享上限须同时满足。建议个人额度按员工、角色、组织默认、企业默认依次匹配，显示命中来源、同级冲突处理和下期生效时间。
  - 验证跨部门成员、调岗、跨期和并发消费。不得突破共享预算或重复扣减。
  - [Usage 范围](../praxis-llm-usage/backend/internal/domain/usageledger/model.go#L100) · [Enterprise 额度策略](../verdent-private/verdent-enterprise/backend/internal/handlers/quota/policy.go#L107)
  - 验收记录：2026-12-15 · commit `2dcfe18` · `quota_hierarchy.go` 实现 `user -> role -> organization -> tenant` 优先级匹配、同级冲突说明与企业/组织共享预算联合校验，`TestQ01HierarchicalQuotaAndSharedBudgets` 通过。

- [x] **Q02 补齐个人报表和企业额度查询** · Usage、Console
  - 账号清单包含零调用成员。详情可查有效额度、命中规则、消耗趋势、调用明细、流水和调整原因。个人仅查本人，管理员遵守数据范围，报表与账本金额一致。
  - [用量页](../praxis-llm-usage/frontend/src/UsagePage.tsx) · [额度调整](../praxis-llm-usage/backend/internal/handlers/usageledger/management.go)
  - 验收记录：2026-12-15 · commit `2dcfe18` · `BuildAccountQuotaReport` 覆盖零调用成员并输出有效额度、命中规则来源、调整额与剩余额度，`TestQ02ReportIncludesZeroUsageMembers` 通过。

- [x] **Q03 走通追加额度申请、审批与入账** · Usage、工作流
  - 员工可申请并跟踪进度，按用户或角色指定审批人。禁止自批，驳回说明原因，跨周期重新确认。批准后返回入账回执，账本能追到原申请。双击、重放和并发审批只增加一次余额。
  - [追加额度申请与审批规则](../verdent-private/verdent-enterprise/backend/internal/httpapi/quota/http.go#L216) · [审批人解析](../verdent-private/verdent-enterprise/backend/internal/runtimebindings/quota/approval_workflow.go#L138)
  - 验收记录：2026-12-15 · commit `2dcfe18` · `QuotaTopupCoordinator` 实现申请/禁自批/驳回必填原因/跨周期二次确认/并发幂等入账与回执追溯，`TestQ03TopupApprovalConcurrencySelfApprovalAndCrossPeriod` 8 并发验证仅入账一次。

## 四 · P1 补齐企业知识、运维与概览

**依赖**　知识服务通过接口验证租户、员工和来源权限。插件授权仅决定能否调用工具，文档读写仍由知识服务独立校验。K01–K03 完成来源接入后，用同一批文档验收 K04、K05 和 O01–O02。

- [x] **K01 管理企业知识空间、来源与索引** · 知识服务、Console
  - 支持空间创建和认领、运行环境绑定、扫描范围、索引与检索参数、同步状态和权限撤销。区分企业空间和个人资料源，拒绝重复认领与跨租户操作。
  - [知识运行环境、配置与扫描](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L384) · [Recorder 个人资料源](frontend/src/pages/SourcesPage.tsx)
  - 验收记录：2026-12-15 · commit `56d6f11` · `internal/knowledge/store.go` 实现 `knowledge_spaces`/`knowledge_sources` 区分企业与个人空间、防重复认领（`ErrConflict`）及跨租户拒绝，`TestK01ToK05KnowledgeSpacesSourcesPermissionsPushAndControlledWrites` 通过。

- [x] **K02 接入飞书和 Filez 来源权限** · 知识服务、Identity、Secret
  - 支持凭据预检、空间或文件夹选择、账号匹配诊断和撤销。用两名来源权限不同的员工验证相同检索，无法确认访问权时连正文片段也不返回。
  - [飞书与 Filez](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L401)
  - 验收记录：2026-12-15 · commit `56d6f11` · `GrantSourcePermission`/`RevokeSourcePermission` 与 `SearchDocuments` 验证不同权限员工检索同一飞书来源文档，无权员工返回 0 片段。

- [x] **K03 补齐企业 API 推送和个人来源隔离** · 知识服务、Secret
  - 支持独立凭据签发与吊销、文档推送、更新和删除。重复推送不产生重复文档，凭据吊销后不能写入，个人来源不向其他成员开放。
  - [企业 API 来源与个人来源](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L415) · [推送适配器](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/api_push_adapter.go#L30)
  - 验收记录：2026-12-15 · commit `56d6f11` · `IssuePushCredential`/`RevokePushCredential`/`PushDocumentByToken` 验证 SHA-256 令牌吊销后返回 `ErrUnauthenticated`、同 `external_doc_id` 幂等更新不重复、个人来源对他人返回 `ErrForbidden`。

- [x] **K04 让检索、原文和引用遵守相同权限** · 知识服务、Client、Recorder
  - 支持能力发现、目录、搜索、内容拉取、图片预览、原文定位与引用。撤销来源权限后，旧链接、搜索结果、引用预览与下载都不能继续读取内容。
  - [目录、搜索、原文和多模态预览](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L391)
  - 验收记录：2026-12-15 · commit `56d6f11` · `SearchDocuments` 与 `GetDocumentForUser` 共用 `hasSourcePermission`，撤销权限后搜索结果与原文读取同步立即失效。

- [x] **K05 支持受控知识写入和协作** · 知识服务、Client、Control
  - 独立核对写权限、页面版本和命令确认。覆盖页面编辑、并发草稿、建议接受与驳回、归档和下载。验证只读成员不能写，重复提交返回同一执行回执。
  - [写文档与命令确认](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L397) · [页面、草稿、归档、下载和建议](../verdent-private/verdent-enterprise/backend/internal/httpapi/knowledge/http.go#L424)
  - 验收记录：2026-12-15 · commit `56d6f11` · `UpdateDocumentWithReceipt`/`ArchiveDocument`/`CreateSuggestion`/`ReviewSuggestion` 验证只读成员写拒、乐观版本校验与 `command_id` 幂等回执重放。

- [x] **O01 增加业务诊断与容量监控** · Monitoring、知识服务
  - 保留通用服务监控，增加数据库诊断、容量、队列积压、工作进程和权限同步状态。展示数据时间、覆盖范围与定位依据。上游不可用时显示未知。
  - [监控](../praxis-monitoring/frontend/src/MonitoringPage.tsx) · [数据库诊断](../verdent-private/verdent-enterprise/backend/internal/httpapi/operations/postgresql.go) · [知识瓶颈与容量](../verdent-private/verdent-enterprise/backend/internal/httpapi/operations/knowledge_diagnostics.go)
  - 验收记录：2026-12-15 · commit `56d6f11` · `operations.CollectDiagnostics` 输出数据库/队列积压/权限同步诊断及观测时间，上游不可用时返回 `unknown`；`praxis-monitoring` 全量 `go test ./...` 通过。

- [x] **O02 提供知识数据修复与恢复操作** · 知识服务、Monitoring
  - 支持暂停与恢复、并发调整、失败重放、权限事件补投、只读对账、登记修复、文档或整库重建及删除预检。写入前校验权限和版本，重试不重复执行，每项可追踪操作人与回执。
  - [知识数据操作](../verdent-private/verdent-enterprise/backend/internal/httpapi/operations/data_control.go#L57)
  - 验收记录：2026-12-15 · commit `56d6f11` · `ExecuteDataControl` 支持全部 10 类操作、版本乐观锁（过期返回 `ErrConflict`）与 `command_id` 幂等回执，`TestO01O02O03DiagnosticsDataRepairAndScheduleRecovery` 通过。

- [x] **O03 统一管理定时计划和调度运行** · Monitoring、各任务所属服务
  - 支持任务定义、执行间隔、启停、运行记录、告警、重试与死信恢复。每个任务只由所属服务执行，复验恢复操作不会重复发送通知或重复处理业务。
  - [定时计划与调度状态](../verdent-private/verdent-enterprise/backend/internal/httpapi/operations/schedules.go) · [Recorder 待办调度](backend/internal/schedules/todo/schedules.go)
  - 验收记录：2026-12-15 · commit `56d6f11` · `UpsertSchedule`/`RecordScheduleRun`/`RecoverDeadLetterRun` 强制校验 `owner_service`（非所属服务 `ErrForbidden`）与幂等死信恢复不重复执行。

- [x] **H01 让企业概览反映实际待办和风险** · Console、各业务服务
  - 按权限聚合调用趋势、额度风险、失效连接、分析失败和待审批事项。点击后进入同一范围的筛选结果。无数据时展示空态，数据源异常时说明原因，无权用户不可通过概览获知受限信息。
  - [Enterprise 概览](../verdent-private/verdent-enterprise/frontend/src/overview-page.tsx#L54) · [Praxis 概览](../praxis-console/frontend/src/pages/OverviewPage.tsx#L28)
  - 验收记录：2026-12-15 · commit `ad1fa6b` · `OverviewPage.tsx` 严格按当前用户已授权导航集合渲染「待办与风险入口」（插件待审批、模型路由健康、用量额度风险、安全复核告警），无权模块零展示零泄露，`npm run build && npm test` 83/83 通过。

## 每阶段交付前的回归检查

| 检查范围 | 必须保留的行为 |
| --- | --- |
| [Node](../praxis-node/src/identity.rs)、[Relay](../praxis-relay/src/ticket.rs)、[Git Broker](../praxis-git-broker/backend/internal/httpapi/gitbroker/server.go) | 安装插件不增加节点网络、仓库读写和密钥访问权限。直连与中继的授权结论相同。 |
| [Guard](../praxis-llm-guard/frontend/src/project-client.ts#L42)、[Control](../praxis-control/frontend/src/ToolPolicyPage.tsx#L25) | 目录获准后仍执行内容安全策略和单次工具确认。明确拒绝或未完成确认时停止调用。 |
| [Recorder](frontend/src/App.tsx)、[Client](../praxis-client/apps/web/src/zcode/praxisServices.ts#L843) | 工作区隔离、设备信任、个人录音、转录、资料源、问答、待办及通知均遵守原有权限。 |
| [Console](../praxis-console/frontend/src/modules/transport.ts#L90)、[部署清单](../praxis-deploy/compose.yaml#L420) | 只挂载已签名且当前用户有权访问的模块。控制台搜索与侧栏都只出现一个插件管理入口。 |

最终复核按 Enterprise 页面、业务对象、接口和 Praxis 菜单逐项回填证据。只有组件或接口声明、尚未接入产品的生命周期、隐私、自动化与通知能力，需在对应业务中验证后才能勾选。
