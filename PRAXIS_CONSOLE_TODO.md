# Praxis 企业控制台 TODO

新增 [企业跨模块流程盘点与 16 项待办](PRAXIS_CONSOLE_WORKFLOWS.md)，按项目交付、人员变动和资源回收验收。

先了解功能用途，可看 [管理员使用指南](PRAXIS_CONSOLE_GUIDE.md) 或 [按问题查找页面](PRAXIS_CONSOLE_GUIDE.html)。

2026-12-16 · 8 个业务模块、40 条模块路由，另含 Console 概览 · 11 个功能方向

本轮测试使用 PostgreSQL，累计通过 39/39 项本地测试。OAuth 和企业登录采用测试提供方，插件与监控采用临时身份、测试网关及本地真实模型。未验证外部账号或生产路由。当前联调结果以 [PG 验收记录](PRAXIS_CONSOLE_PG_ACCEPTANCE.md) 为准。下文尚未复验的 SQLite 记录仅保留为历史开发证据。

**初始问题。** Git 和模型快速接入曾共用错误的密钥接口路径，签发授权时使用的连接标识与实际消费时的仓库绑定或模型路由不一致。Git、模型和 OIDC 发现由浏览器跨源请求，又受到控制台同源策略限制。这些问题会直接影响首次接入。

**本地开发完成 39/39 项。** 四个阶段均已勾选，具体验证范围和依赖见各条记录。本地已部署，逐项联调结果见 [PostgreSQL 验收记录](PRAXIS_CONSOLE_PG_ACCEPTANCE.md)。开发测试中的外部服务使用本地替代接口验证。链接按各仓库位于同一父目录编写。

| 顺序 | 优先级 | 交付目标 | 验收重点 |
| --- | --- | --- | --- |
| 1 | P0 | 修复现有功能 | 凭据能按范围使用，外部发现可执行，演练结果可信 |
| 2 | P0 | 完成首次接入 | 管理员从空配置走到仓库可用、模型有回复、员工可登录 |
| 3 | P1 | 完善日常管理 | 批量操作可追溯，报表覆盖完整周期，插件实际可用 |
| 4 | P2 | 完善概览和智能运维 | 引导、待办和调度依据真实业务数据 |

## 第一阶段 · P0 · 修复现有功能

### 密钥托管与授权范围 · Console、Secret、Control、Git Broker、Gateway

- [x] A01 修正创建密钥和签发授权的请求路径。统一使用 `/api/secret-management/v1/tenant-secrets` 及其 `/{secretID}/use-grants` 子路径。分别用 Git PAT 和模型 API Key 创建连接，验证有权限的管理员无需手填 ID，无权限时明确提示。已通过 [构建模块弹窗和请求契约测试](../praxis-console/frontend/src/modules/quickConnections.test.ts) 与 [Secret HTTP 测试](../praxis-secret/backend/internal/httpapi/secretvault/management_test.go)。弹窗用测试请求适配器，未连接外部供应商。实际取用授权分别见 A02、A03。
- [x] A02 按实际仓库绑定 ID、绑定版本和连接版本签发并查找 Git 授权。同一连接绑定两个私有仓库后均可读取，撤销其中一个授权不影响另一个。已通过 [Control PostgreSQL 解析](../praxis-control/backend/internal/runtimebindings/runtimecontrol/repository_grant_test.go)及 [Secret 取用与撤销隔离](../praxis-secret/backend/internal/runtimebindings/secretvault/scoped_grants_test.go)，并通过 [两个本地受认证 Git 仓库的真实克隆测试](../praxis-secret/backend/internal/runtimebindings/secretvault/private_git_test.go)。测试使用隔离的 Smart HTTP 服务和 PostgreSQL Secret，未连接外部 Git 托管平台。
- [x] A03 按实际模型路由、连接及各自版本校验授权。验证路由与连接名称不同、同一连接服务多个路由、路由重新发布三种情况。已通过 [前端签发测试](../praxis-llm-gateway/frontend/tests/project-client.test.ts)与 [Gateway PostgreSQL 路由解析测试](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/sql_configuration_test.go)，覆盖主路由、加权、备用和覆盖目标。
- [x] A04 处理自动授权默认 24 小时到期问题。明确续期条件和失败通知，验证正常连接跨过期时间仍可按策略使用，已撤销授权不会被自动恢复。控制台为仓库绑定和模型路由签发的组织授权，在下一次通过权限校验的实际调用时续期 24 小时。手动授权不续期，续期失败在组织密钥详情内提示。参见 [PostgreSQL 跨期测试](../praxis-secret/backend/internal/runtimebindings/secretvault/scoped_grants_test.go) 和 [失败提示测试](../praxis-secret/frontend/src/SecretPage.test.tsx)。
- [x] A05 为创建密钥、签发授权、保存连接、批量绑定增加失败恢复。中途失败能看到已完成项和失败原因，重试不重复创建，清理时保留其他连接仍在使用的密钥。已通过 [密钥、授权及连接重试测试](../praxis-console/frontend/src/modules/quickConnections.test.ts) 和 [部分仓库失败测试](../praxis-control/frontend/src/RepositoryManagementPage.test.tsx)。在同一弹窗内续试，关闭时清空本地状态，不自动删除服务端密钥。刷新页面后不能续试。

依据见 [Console 自动托管](../praxis-console/frontend/src/project-client.ts#L36)、[Secret 路由](../praxis-secret/backend/internal/httpapi/secretvault/policy.go#L35)、[授权匹配](../praxis-secret/backend/internal/domain/secretvault/model.go#L594)、[Git Broker 使用凭据](../praxis-git-broker/backend/internal/runtimebindings/gitbroker/secret_client.go#L68)、[Gateway 使用凭据](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/secret_client.go#L139)。

### 外部平台发现 · Control、Git Broker、Gateway、Identity

保留 [Console 同源策略](../praxis-console/frontend/index.html)。三个入口统一通过各自服务的同源管理接口访问上游，限制目标地址和重定向，错误信息及日志不回显凭据。

- [x] A06 将仓库发现移至服务端。分别验证 GitHub、GitLab、Gitea 能列出有权访问的仓库及默认分支，超过 100 个仓库仍可翻页搜索。已通过 [Control 三平台各 101 个模拟仓库及出站限制测试](../praxis-control/backend/internal/httpapi/runtimecontrol/git_discovery_test.go) 和 [前端跨页搜索与绑定测试](../praxis-control/frontend/src/RepositoryManagementPage.test.tsx)。搜索范围为已加载页，仅允许公网 HTTPS 443，未用真实托管账号联调。
- [x] A07 将模型发现移至 Gateway。按 OpenAI、Anthropic、Gemini 和兼容端点适配认证、路径、分页和响应格式。取消前 12 项展示限制，区分凭据无效、无可用模型及上游异常。已通过 [Gateway 六种模拟上游与分页测试](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/discovery_test.go)、[管理权限与错误处理](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/management_test.go) 和 [构建模块跨页展示测试](../praxis-console/frontend/src/modules/quickConnections.test.ts)。未使用真实 API Key，不代表已试跑推理。
- [x] A08 将 OIDC Discovery 移至 Identity。校验返回的 Issuer，回填授权、令牌和用户信息端点，失败保留手工配置。已通过 [Identity 文档验证及拒绝重定向测试](../praxis-identity/backend/internal/httpapi/identitymodule/oidc_discovery_test.go) 与 [弹窗回填、手动值保留及取消旧请求测试](../praxis-identity/frontend/src/SSOPage.test.tsx)。使用模拟 IdP，未执行真实登录。

依据见 [Git 发现](../praxis-control/frontend/src/RepositoryManagementPage.tsx#L259)、[模型测活](../praxis-llm-gateway/frontend/src/ModelManagementPage.tsx#L479)、[OIDC 发现](../praxis-identity/frontend/src/SSOPage.tsx#L255)。

### 护栏演练与概览 · Guard、Console

- [x] A09 将演练沙箱接入后端 `/conversation-messages/simulate`。展示真实命中规则、策略及处置动作。用相同策略和样本核对结果，接口失败时停止给出本地推算结论。已通过 [Rust 服务演练及无生产写入验证](../praxis-llm-guard/crates/praxis-llm-guard/src/service/tests.rs) 和 [构建模块演练测试](../praxis-console/frontend/src/modules/guardSimulation.test.ts)。同一注入样本命中 instruction_override，风险分 100，策略处置 quarantine。弹窗测试使用请求适配器，服务层单独运行。
- [x] A10 修复概览安全复核和告警入口。按清单 `guard-reviews`、`monitoring-alerts` 对应的实际路由 `guard/reviews`、`monitoring/alerts` 分别跳转，分别验证仅有单项权限、两项都有和均无权限的可见性及跳转。已通过 [导航合并与按钮点击测试](../praxis-console/frontend/src/pages/OverviewPage.test.tsx)。

依据见 [前端演练](../praxis-llm-guard/frontend/src/GuardManagementPage.tsx#L322)、[Guard 模拟接口](../praxis-llm-guard/crates/praxis-llm-guard/src/management.rs#L39)、[概览导航](../praxis-console/frontend/src/pages/OverviewPage.tsx#L127)。

## 第二阶段 · P0 · 完成首次接入

### 代码仓库 · Control、Git Broker

已有 [PAT 弹窗、搜索和逐条绑定](../praxis-control/frontend/src/RepositoryManagementPage.tsx#L363)。依赖 A01、A02、A04–A06。

- [x] B01 串通 PAT 验证、仓库发现、多选绑定和实际拉取。已有连接可重新同步，已绑定仓库不重复创建，失败项可单独重试。已通过 [弹窗拒绝无效 PAT、重查去重与按项重试](../praxis-control/frontend/src/RepositoryManagementPage.test.tsx)、[Control 同步与固定目标](../praxis-control/backend/internal/httpapi/runtimecontrol/git_discovery_test.go)、[发现授权隔离](../praxis-secret/backend/internal/runtimebindings/secretvault/scoped_grants_test.go) 及 [双私有仓库 clone 和更新后 fetch](../praxis-git-broker/backend/internal/runtimebindings/gitbroker/private_fetch_test.go)。Git 测试走 Broker 代理和本地 Smart HTTP，身份与授权接口分别验证，未部署多服务联调。同步需为 Control 配置 Secret 服务地址及工作负载权限，见 [Control 配置](../praxis-control/README.md)。
- [x] B02 补齐连接编辑、重新测连、启停和删除。停用后阻止新访问，删除前列出受影响的绑定及环境。已通过 [PostgreSQL 生命周期测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/repository_grant_test.go)、[HTTP 测连测试](../praxis-control/backend/internal/httpapi/runtimecontrol/git_discovery_test.go)和[管理弹窗测试](../praxis-control/frontend/src/RepositoryManagementPage.test.tsx)。私有连接编辑需重新提供 PAT，逐绑定签发授权。公开连接仅探测站点可达性。删除时保留 ID、历史环境和密钥，停用绑定并隐藏连接。
- [x] B03 在支持的平台提供 OAuth 授权入口，验证授权回调、取消、撤销和重新授权。支持 GitHub.com，GitLab 和 Gitea 仍用 PAT。[Console 回调测试](../praxis-console/frontend/src/modules/github.test.ts)覆盖 state、PKCE、取消和授权码转交，[Secret 测试](../praxis-secret/backend/internal/httpapi/secretvault/management_test.go)覆盖兑换及失效授权码，[Control 测试](../praxis-control/frontend/src/RepositoryManagementPage.test.tsx)覆盖撤销入口、模拟撤销后测连失败、重新授权并为两个绑定更新授权。撤销在 GitHub 完成，影响该账户对应用的全部授权。[本地联测](scripts/test-oauth-local.sh)用临时授权服务验证两轮换码、重放拒绝和撤销。
  - 部署时配置 GitHub OAuth App，回调为控制台根地址（含末尾 `/`），申请 `repo` 范围。Compose 设置 `PRAXIS_GITHUB_CLIENT_ID` 和 `PRAXIS_GITHUB_CLIENT_SECRET`，Helm 通过 `secret.githubOAuthSecretName` 引用含 `client-id`、`client-secret` 的 Secret。未配置时隐藏入口。

### 模型供应商、定价与路由 · Gateway

已有 [供应商预设](../praxis-llm-gateway/frontend/src/ModelManagementPage.tsx#L473)、[价格预设](../praxis-llm-gateway/frontend/src/pricing.tsx)及[路由探测](../praxis-llm-gateway/frontend/src/project-client.ts#L278)。依赖 A01、A03–A05、A07。

- [x] B04 在接入流程中勾选多个上游模型，逐项确认定价并批量发布路由，显示每项发布结果，支持重新同步。[批量发布集成测试](../praxis-console/frontend/src/modules/modelBatch.test.ts)覆盖双模型选择、定价后单项失败、幂等重试与同步跳过已发布模型。[Gateway 测试](../praxis-llm-gateway/backend/internal/composition/model_discovery_test.go)和[Secret PostgreSQL 测试](../praxis-secret/backend/internal/runtimebindings/secretvault/scoped_grants_test.go)覆盖按连接版本和上游地址签发的发现授权，禁用及撤销后拒绝同步。重试进度仅在弹窗内保留。
- [x] B05 为价格预设标注官方来源、币种、适用模型及核验日期。界面按每百万 Token 的货币金额输入，保存时转换为 micros，验证输入、输出和缓存价格往返一致。无价格时要求明确确认。[八组价格预设](../praxis-llm-gateway/frontend/src/pricing.tsx)已核对 [OpenAI](https://developers.openai.com/api/docs/models/gpt-5.4)、[Anthropic](https://platform.claude.com/docs/en/about-claude/pricing)、[Google](https://ai.google.dev/gemini-api/docs/pricing#gemini-3.5-flash-lite) 和 [DeepSeek](https://api-docs.deepseek.com/quick_start/pricing) 的价格表。2026-12-16 快照，按所选固定费率计价，不自动切换峰谷或缓存时长，不含按小时计费的缓存存储。[构建模块测试](../praxis-console/frontend/src/modules/modelPricing.test.ts)验证未确认不提交、拒绝七位小数以及四项价格回读。
- [x] B06 路由页增加 Playground。通过已发布路由发送 Prompt，展示回复、耗时、Token 用量和错误原因，核对权限、护栏及用量记录。[构建模块测试](../praxis-console/frontend/src/modules/playground.test.ts)验证本人就绪工作区、拦截和回复。[Gateway HTTP](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/playground_test.go)要求路由管理与模型调用双权限，支持四种协议。[Guard](../praxis-llm-guard/crates/praxis-llm-guard/src/service/tests.rs)检查提示词，[PostgreSQL 结算测试](../praxis-llm-gateway/backend/internal/runtimebindings/modelgateway/playground_test.go)验证访问规则和单次结算入队。批量新建路由默认仅发布者可用。试跑按真实路由计费，最多输出 512 Token。未连接外部模型，未核验部署后的 Usage 到账。

### 研发环境与资源 · Control

已有 [仓库创建蓝图和环境](../praxis-control/frontend/src/RepositoryManagementPage.tsx#L67)、[四种表单预设](../praxis-control/frontend/src/EnvironmentManagementPage.tsx#L210)及[工作台跳转](../praxis-control/frontend/src/ControlResourcesPage.tsx#L142)。

- [x] B07 根据仓库文件推荐 Node.js、Python、Go 或全栈蓝图，允许手动改选。为每种蓝图配置实际镜像和工具链，进入工作区后能运行对应项目。[目录识别测试](../praxis-control/backend/internal/httpapi/runtimecontrol/git_stack_test.go)覆盖 GitHub、GitLab 分页、Gitea 和匿名公开仓库。[选择测试](../praxis-control/frontend/src/BlueprintPicker.test.tsx)覆盖自动推荐、手动覆盖和失败降级。[四种预设](../praxis-control/frontend/src/BlueprintPicker.tsx)按项目分配 20、40、20、50 GiB 的工作区额度。因 [Control 按租户和用户复用实例](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_repository.go)，共用 [standard 运行配置](../praxis-deploy/helm/praxis-code/values.yaml)和含 Node、npm、Python、Go 的镜像。[离线示例](../praxis-code/deploy/runtime/verify-toolchains.sh)已在本地现有 Runtime 加装新工具链层后，以非 root、只读根目录执行，普通环境和代理清空环境变量两种模式均通过。未发布镜像或联调远端 Git。
- [x] B08 从仓库页和环境页完成创建、启动、等待就绪和打开目标工作台。失败时标明停在哪一步，并能从已创建资源继续。[仓库入口测试](../praxis-control/frontend/src/BlueprintPicker.test.tsx)模拟受理、启动和就绪，[环境入口测试](../praxis-control/frontend/src/EnvironmentManagementPage.test.tsx)验证响应丢失后复用已有工作区。[Control 协议测试](../praxis-control/backend/internal/composition/workspace_protocol_test.go)校验从环境创建命令。[工作台测试](../praxis-client/apps/web/tests/workspaceTarget.test.ts)覆盖目标在后续页及 ID 不匹配。工作台生产构建通过，完整类型检查仍有既有 vendor/zcode 报错。未启动实际节点做端到端联调。
- [x] B09 资源页补齐启动、停止、重启和销毁。按权限与实例状态展示操作，销毁前说明数据影响，操作后核对真实资源状态。[工作区操作测试](../praxis-control/frontend/src/WorkspaceActions.test.tsx)和[实例页测试](../praxis-control/frontend/src/ControlResourcesPage.test.tsx)验证归属、停止后重启、确认输入和回查。[PostgreSQL 测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_runtime_actions_test.go)验证幂等、旧版本、任务占用、关联工作区、直接驱动回执及远端命令送达后节点清单确认。按现有权限只操作本人的资源。销毁工作区删除本地文件，销毁实例仅清理已停止且无工作区的计算资源，保留持久卷。未对线上实例执行操作。

### 单点登录 · Identity

已有 [SAML XML 粘贴解析](../praxis-identity/frontend/src/SSOPage.tsx#L275)。OIDC 依赖 A08。

- [x] B10 支持上传或粘贴 SAML Metadata，处理命名空间、多证书及不同 SSO Binding。预览 EntityID、登录地址和签名证书，缺项时提示具体字段。[Identity 解析测试](../praxis-identity/backend/internal/httpapi/identitymodule/saml_metadata_test.go)验证命名空间、真实 X.509、多证书轮换、加密证书排除、过期和混合 Binding。[表单测试](../praxis-identity/frontend/src/SSOPage.test.tsx)验证粘贴、上传和确认后回填。当前 Identity 发起请求只支持 HTTP-Redirect，只有 POST 时展示原因并阻止误填，SP EntityID 保持独立。
- [x] B11 为 OIDC 和 SAML 提供测试登录及连接诊断。验证真实回调和用户映射，失败时显示原因，保留现有登录方式。已接入[弹窗测试](../praxis-console/frontend/src/modules/ssoTest.ts)和[独立换码](../praxis-console/backend/internal/composition/sso_probe.go)，仅展示同租户映射，注销测试会话。SDK 网关回调测试覆盖 OIDC GET、SAML POST、越权与注销失败，Identity 使用测试替身，未连外部 IdP。Console 前端 105 项通过、1 项跳过，Identity 前端 96 项通过，两服务 Go 测试通过。 [独立 PostgreSQL 复测](scripts/test-sso-postgres.sh)使用临时身份提供方通过 OIDC 与 SAML 签名回调、换码和用户映射，关闭测试弹窗无需等到超时。

## 第三阶段 · P1 · 企业日常管理

### 成员与组织 · Identity

成员和目录同步的实现及验证边界见下方记录。

- [x] C01 支持标准 CSV 和 Excel 导入，提交前预览并标记行号、重复邮箱、缺失字段和组织错误，提交后允许只重试失败行。已实现[文件解析和校验](../praxis-identity/frontend/src/memberImport.ts)及[批量导入](../praxis-identity/frontend/src/BatchImportMembersDialog.tsx)，支持 UTF-8 CSV 和 XLSX 首表，每次 2 MiB、500 条。覆盖原始行号、分页查重、组织歧义、工号保留与部分失败重试。Identity 构建、99 项前端测试和 Go 测试通过。
- [x] C02 核对 SCIM 对外地址与实际服务映射，支持签发、轮换和撤销 Token。用目录客户端验证组织同步、入职、调岗和离职停用，展示同步日志。已配置 [Caddy](../praxis-deploy/edge/Caddyfile) 和 Helm 的 `/scim/v2` 转发，[目录专用 Token](../praxis-identity/backend/internal/httpapi/identitymodule/directory.go) 和[管理面板](../praxis-identity/frontend/src/DirectoryPanel.tsx)已接入。使用 [SQLite + 内嵌 Identity HTTP 客户端](../praxis-identity/backend/internal/composition/directory_integration_test.go) 验证建组、组成员、入职、部门调动、账号实际停用、轮换和撤销。组织同步指 SCIM Groups 和 department，未将目录组映射为权限组织树。日志仅覆盖本实例启动后最近签发的 256 枚 Token，每枚保留 50 次请求。Caddy 配置验证及 90 条写路由检查通过，未对接外部企业目录。
- [x] C03 支持批量调整组织、角色及停用成员，展示逐人结果并核对最终权限。已实现[当页多选、逐人预览、版本校验和权限回读](../praxis-identity/frontend/src/BatchMembers.tsx)。组织保留上级与支持组织，赋角色逐人检查可授权范围，停用前复核影响。Identity 构建和 105 项前端测试通过，Go 测试含 SQLite 停用后有效权限核对，改组织与赋角色通过客户端替身验证。
- [x] C04 支持拖拽调整组织层级，阻止循环关系，保存后核对组织树和继承权限。已实现[拖拽、移至顶层、子树路径及下级权限核对](../praxis-identity/frontend/src/OrganizationMove.tsx)。SQLite 集成测试验证循环拒绝、移至其他上级及回到顶层，前端测试覆盖有效权限回读和原上级、新上级的范围变化。仅核对有权查看的在用成员。Identity 构建、107 项前端测试和 Go 测试通过。

### 密钥管理 · Secret

[授权详情](../praxis-secret/frontend/src/SecretPage.tsx#L182)已有连接、路由和剩余不足 6 小时的到期提示。

- [x] C05 在个人和组织密钥列表展示关联使用方、临近到期授权及影响范围，提供跳转入口和主动通知。已接入[按所有者聚合](../praxis-secret/backend/internal/runtimebindings/secretvault/impact.go)和[控制台预警](../praxis-console/frontend/src/GrantWarnings.tsx)。按未撤销授权展示关联，列表最多展示三个示例，详情跨页读取。控制台可见时每五分钟及返回窗口时检查全量六小时内到期的手动授权和自动续期失败，使用站内通知。PostgreSQL 跨页和所有者隔离、Secret 前端 10 项、Console 前端 106 项通过，另跳过 1 项。
- [x] C06 轮换前展示关联检查结果，轮换后验证受影响的 Git 和模型连接可用，失败时给出恢复步骤。已实现[轮换确认](../praxis-secret/frontend/src/SecretPage.tsx)、[事务内延续选定托管授权](../praxis-secret/backend/internal/runtimebindings/secretvault/sql_repository.go)及[上游连接回查](../praxis-console/frontend/src/modules/rotation.ts)。手动授权需重签，单次最多延续 512 项。验证保存的 Git 与模型列表访问及路由、绑定授权版本，不执行推理或工作区任务。SQLite 验证新值、回滚和幂等，连接验证用替身，未连接真实上游。Secret 前端 11 项、Console 108 项通过，另跳过 1 项，Control 与 Secret Go 测试通过。

### 用量与额度 · Usage

[CSV 导出](../praxis-llm-usage/frontend/src/UsagePage.tsx#L133)和[模型 Top 5](../praxis-llm-usage/frontend/src/UsagePage.tsx#L183)在改造前仅使用已加载数据。

- [x] C07 增加服务端全量聚合，展示 Token、费用趋势和部门、成员、模型 Top 10。翻动明细页时统计结果保持不变。已实现[全量聚合](../praxis-llm-usage/backend/internal/runtimebindings/usageledger/report.go)和[趋势排行](../praxis-llm-usage/frontend/src/UsageCharts.tsx)。按 UTC 入账日、请求时首个直属部门汇总，Token 含缓存读写，费用按 USD、CNY 分列。SQLite 验证租户隔离和币种，测试覆盖 Top 10 截断、翻页保持统计。Usage Go 测试和前端 20 项通过，Console 108 项通过、1 项跳过。
- [x] C08 支持按自然月和筛选条件导出完整 CSV，标明时区及计费单位。用跨页数据核对总行数、Token 和账单金额。已实现[完整 CSV 导出](../praxis-llm-usage/frontend/src/UsageExport.tsx)，可按 UTC 自然月或当前范围导出调用、流水，当月截至导出时刻。先核对全量调用数、各类 Token、积分及分币种微单位，再按成员、模型、结果或流水类型筛选。额度页单独导出本月快照。跨页、闰月、金额不一致、游标循环和 SQLite 明细测试通过，Usage 前端 22 项及 Go 测试通过。未做大账单压力测试。
- [x] C09 支持 80%、100% 等可配置额度阈值，通过邮件或 Webhook 通知。验证同周期去重、失败重试与下周期重置。已实现[策略阈值](../praxis-llm-usage/frontend/src/PolicyPage.tsx)、[结算事务内去重与重试](../praxis-llm-usage/backend/internal/runtimebindings/usageledger/alerts.go)和[分租户 HTTPS Webhook](../praxis-llm-usage/backend/internal/composition/alerts.go)。需按 [README](../praxis-llm-usage/README.md) 配置接收端，按事件 ID 去重。PostgreSQL 验证同周期去重、重试和跨月重置，本地 TLS 验证租户隔离与失败后成功。前端 22 项、Go 测试及 90 条管理路由检查通过，未向真实地址投递。

### 安全模板 · Guard

已有 [密钥、PII、Prompt 注入三组模板](../praxis-llm-guard/frontend/src/GuardManagementPage.tsx#L292)。依赖 A09。

- [x] C10 补充源码外发、越狱检测模板，将检测规则与处置策略一起配置。启用前预览范围和动作，启用后用正反样本验证，支持停用。已实现[组合启停与演练](../praxis-llm-guard/frontend/src/Protection.tsx)，保留 12 条默认规则，新增[源码、越狱、密钥、个人信息样本](../praxis-llm-guard/crates/praxis-llm-guard/src/protection.json)。全组织全量启用，其他版本生效时阻止覆盖。两次发布非原子，失败时回查并尝试停用本次版本，保留草稿。PostgreSQL 实际启停及正反样本通过，Rust 70 项、Console 109 项通过，另跳过 1 项。规则按文本特征识别，不能覆盖所有变体。

### 插件管理 · Plugins

原[快捷导入](../praxis-plugins/frontend/src/index.js#L306)曾只写入目录，提交的 `source_url` 与 [CatalogEntry](../praxis-plugins/backend/internal/governance/store.go#L45) 字段不一致。

- [x] C11 统一导入契约，保留 Git 来源、版本及 MCP 运行配置。重新打开后可核对命令、参数和端点，敏感值通过密钥引用。已将 [导入配置](../praxis-plugins/backend/internal/governance/imports.go) 纳入候选包和版本摘要，补齐 [Console 模块注册和配置回显](../praxis-plugins/frontend/src/index.js)。支持单个 mcpServers、公开 GitHub 根目录 SKILL.md 或 mcp.json，按提交固定。env 与 headers 仅接受 secret:// 引用。PostgreSQL 关闭重开、凭据拒绝、跨租户隔离以及 Console 重挂载回读测试通过。Git 使用替身，未访问外部仓库。
- [x] C12 让 Git URL、JSON 和市场入口进入候选包流程，按类型获取内容、分析、审批、发布及安装。验证审批前不可用、批准后授权用户能实际调用。已实现[市场、Git 与 JSON 候选包](../praxis-plugins/backend/internal/governance/imports.go)及[安装和调用](../praxis-plugins/backend/internal/governance/installation.go)。市场含两项文本 Skill，Git 支持公开 GitHub 根目录。安装按用户与摘要绑定，使用时重验授权。PostgreSQL、本地 MCP stdio 真实工具调用、Skill 网关替身、撤权和 Console 构建模块测试通过。需按[部署说明](../praxis-plugins/PLUGIN_RUNTIME.md)提供独立运行凭据和 MCP 绑定，[本地模型联测](scripts/test-model-postgres.sh)另验证三种导入来源的实际调用和撤权。
- [x] C13 展示权限清单、风险等级、具体风险项与分析依据，区分静态阻断、AI 分析失败和可审批状态。已实现[权限与风险报告](../praxis-plugins/frontend/src/index.js)。展示声明工具、密钥用途、外部主机、敏感数据、文件和模型证据，区分静态阻断、分析失败和可审批状态，报告摘要不符时隐藏批准。静态命中只返回文件和行号，疑似硬编码凭据阻断。本地 Qwen 生成三份可审批报告并校验文件引用。插件 Go 测试及 Console 110 项通过，另跳过 1 项。

## 第四阶段 · P2 · 概览与智能运维

### 企业概览 · Console 与各业务服务

[概览页](../praxis-console/frontend/src/pages/OverviewPage.tsx#L35)已有快速入口及部分插件、额度计数请求。

- [x] D01 根据可用模型路由、仓库绑定、生效护栏和成员邀请记录判断四项初始化进度，完成、撤销后刷新状态，无权限时不误报未完成。 [概览](../praxis-console/frontend/src/pages/overviewFacts.ts)核对已发布路由、有效连接及价格、仓库绑定、执行中的护栏和当前成员的成功邀请记录。无权或加载失败独立展示。Identity Go 全测、Console 类型检查及 7 项概览测试通过，未探测真实上游。
- [x] D02 核对插件审批、分析失败、额度追加的实数，补齐安全复核、权限评审和告警待办。数字与目标页相同筛选条件下的总数一致，接口失败不显示为零。 [六项统计](../praxis-console/frontend/src/pages/overviewFacts.ts)按当前权限取筛选总数，告警合计 active 和 unprocessed，排除 suppressed。插件版本改用后端筛选分页。插件 Go 全测和 Console 类型检查通过，前端 113 通过、1 跳过。

### 智能路由与故障诊断 · Gateway、Monitoring

已有 [主备及权重模板](../praxis-llm-gateway/frontend/src/ModelManagementPage.tsx#L854)、[路由策略](../praxis-llm-gateway/backend/internal/domain/modelgateway/routing_policy.go#L12)和[诊断快照](../praxis-monitoring/frontend/src/MonitoringPage.tsx#L259)。

- [x] D03 修正 80/20 模板重复目标问题，引导选择不同目标并验证实际流量分配及主备切换。 80/20 第二目标留空，前后端校验连接和模型组合。Gateway [Invoke 测试](../praxis-llm-gateway/backend/internal/handlers/modelgateway/routing_policy_test.go)使用替代上游，2000 个请求主目标 1579 次、灰度 421 次，429 切备、400 不切备。Go 全测与模块构建通过。
- [x] D04 增加低成本、低延迟策略，结合错误率和健康状态排除异常目标。展示选择依据，验证指标缺失或目标故障时的回退行为。 [网关排序](../praxis-llm-gateway/backend/internal/handlers/modelgateway/adaptive.go)比较同币种输入输出各百万 Token 总价或成功请求平均耗时。单实例近 5 分钟最多 20 次，异常暂停 30 秒，全异常返回不可用，跨价只在下次请求重新准入。探测展示排序。Go 全测及模块构建通过。
- [x] D05 使用已配置的企业模型分析脱敏诊断证据，展示根因摘要、证据链接和建议动作。模型不可用时仍能查看原始诊断和快照。 [企业模型调用](../praxis-monitoring/backend/internal/runtimebindings/monitoring/aidiagnosis/gateway.go)分析首要故障的首条脱敏证据。[诊断页](../praxis-monitoring/frontend/src/DiagnosisAdvisory.tsx)展示摘要、人工处理建议并打开对应证据抽屉。模型禁用、异常或输出隔离时仍可查看原始诊断和快照。Monitoring Go 全测、前端构建、诊断响应测试与 Helm 渲染通过。替代网关验证租户隔离、签名和非法引用拦截。默认关闭，需[配置专用运行身份和已发布的 Chat 路由](../praxis-monitoring/README.md#企业模型辅助诊断)。 本地告警模型已联调，测试网关两轮签名请求通过，诊断概览、故障明细和快照分标签展示。快照仅在当前页面暂存，最多 20 条。
