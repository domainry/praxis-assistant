# Praxis 开发环境架构与开发 TODO

2026-12-17 · [部署与调用关系](#架构) ｜ [源码现状](#源码现状) ｜ [任务委托](#任务委托) ｜ [个人机器开发](#个人机器开发) ｜ [云端开发机开发](#云端开发机开发) ｜ [云端详细要求](#云端详细要求) ｜ [测试与性能](PRAXIS_RUNTIME_TESTS.md)

**第一阶段先让用户在 Client 里通过本机 Praxis Code 使用已安装的 Codex CLI。** 用户登录后打开项目，企业确认没有分配云端环境且允许本机开发时，一键初始化并选择 Codex，发出任务，在原会话看到结果与文件变更。即使企业没有配置机器资源池、用户没有任何云端开发机，这条路径也要成立。

<a id="架构"></a>

## 目标架构

### 服务装在哪里

| 位置 | 运行的组件 | 职责 |
| --- | --- | --- |
| 个人电脑，macOS、Windows、Linux | Praxis Client、本机 Praxis Code、用户已有的 Agent CLI | Client 展示交互并引导初始化。获准后台接单的 Code 独立运行。Code 负责会话、项目访问、工具执行、调用 CLI 和回传结果。项目保留在原目录。 |
| 企业服务端，公有云或私有部署 | Console、Identity、Control、Guard、模型网关等 | 统一登录、授权、消息检查、模型路由及审计。Control 还管理云端开发机的分配和生命周期。 |
| 企业资源池的 Linux 宿主机 | 每台一个 Praxis Node、Rootless Podman、crun | Node 接收调度命令、管理成员容器、卷、限额、监控和清理。 |
| 云端成员容器 | Praxis Code、受管 Agent CLI | 在挂载的个人卷上执行授权项目任务，用户从 Client 访问。 |

目标是一个安装包内含 Client 和 Code 两个 Praxis 可执行程序。goose 和 praxis-code 是同一角色的候选文件名。仅使用云端时无需启动本机 Code。个人电脑无需安装 Praxis Control、Praxis Node 或容器引擎。这里的 Node 指资源池服务，CLI 自己依赖的 Node.js 等工具按实际安装情况处理。个人设备不登记为共享资源池节点。企业登录和授权仍可依赖远端服务，本机执行不代表离线运行。仅使用云端开发时，个人电脑无需启动本机 Code。

### 同一任务在哪里执行

**本机开发** · 目标调用链

```text
个人电脑
  Client  ⇄  本机 Praxis Code  ⇄  已安装的 Codex CLI
                  │                       │
                  └──── 已授权的本机项目 ──┘
```

1. Client 完成企业登录，Control 根据企业策略和项目绑定确定使用本机。Client 启动或复用当前用户的 Code 服务，收到实际健康响应。
2. Code 确认可用的 Agent，Client 展示结果。用户授权一个本机项目，Code 绑定当前企业、成员、设备与目录。
3. 用户在 Client 发任务。企业要求的授权、消息检查和审批通过后，Code 在授权目录调用选定的 CLI。Client 只向 Code 提交任务、传递审批和取消操作。
4. Code 把输出、变更、错误和结束状态关联到原会话。Code 不可用时提示修复，禁止 Client 绕过 Code 执行或静默切换到云端。

**云端开发** · 分配机器和执行任务分开看

| 阶段 | 交互关系 |
| --- | --- |
| 申请与唤醒 | Client 提交申请或继续开发，Control 审核并选择节点，Node 启动成员容器并上报状态。 |
| 任务准入 | Client 经企业接口提交消息，Control 核验工作区、成员和运行状态，调用 Guard 后把获准任务交给容器内的 Code。 |
| 执行与返回 | 容器内 Code 调用 Agent CLI。Client 通过获授权的工作区连接读取会话和事件，需中继时使用 Relay。Node 负责运行环境和相应连接支持，不负责选择 Agent。 |

**企业权限边界**　两种模式沿用企业策略。使用企业模型时，Agent 访问获授权的模型路由，由路由选择供应商模型。复用本机可执行文件不等于批准使用个人账户、个人密钥或外部模型。无法满足企业策略时说明原因并拒绝相应操作。个人机器由用户控制，项目授权和工具限制不能宣称具有云端容器的隔离强度。

**本次范围**　不新增 ACP 适配工作，不要求用户安装或配置协议组件，不在 Client 实现各家 CLI 的执行逻辑。Code 已有内部实现单独核对。首个目标是 Codex，随后按 Code 实际支持情况扩展 Claude Code（CC）等。发现命令、Code 可调用、用户已获授权是三个不同状态。

<a id="源码现状"></a>

## 源码现状与缺口

**2026-12-17 复核**　J01–J09 均有相关代码，完整交付 0/9。下文勾选仅覆盖该行明确写出的实现，组件行不抵扣整条流程。未勾选时保留目标及已有部分。[本次 6 个 Control 分项测试](PRAXIS_RUNTIME_TESTS.md#2026-12-17-委托链路复核)已通过。源码核查与实机验收分开，不按重复出现的编号累计完成率。

| 环节 | 已核对的行为 | 需要做的事 |
| --- | --- | --- |
| Client 入口 | [恢复登录](../praxis-client/apps/web/src/main.tsx#L118)查询位置，[手动登录](../praxis-client/apps/web/src/main.tsx#L199)仍读取保存模式。[位置判断](../praxis-control/backend/internal/httpapi/runtimecontrol/personal_device.go#L160)使用节点数量。 | B01、C01 按项目和成员分配统一决策，查询失败不能默认为本机。 |
| 安装与常驻 | [桌面初始化](../praxis-client/apps/desktop/src-tauri/src/main.rs#L919)写配置并启动进程。[服务辅助函数](../praxis-client/apps/desktop/src-tauri/src/local_service.rs#L466)生成注册命令。[打包配置](../praxis-client/apps/desktop/src-tauri/tauri.conf.json#L41)未声明 Code。 | B02、B04–06、B10 打包并实际注册、注销和管理凭据。 |
| 本机任务 | [准入和执行](../praxis-code/crates/goose/src/local_service/mod.rs#L696)有条件调用设备校验，[原生执行](../praxis-code/crates/goose/src/local_service/codex_runner.rs#L372)等待进程输出。[取消](../praxis-code/crates/goose/src/local_service/mod.rs#L812)只更新记录。 | B07d、B09b、J07 接通消息检查、审批、取消和回收。 |
| 任务授权 | [路由](../praxis-control/backend/internal/httpapi/runtimecontrol/workspace.go#L83)统一使用工作区读取权限。[创建处理](../praxis-control/backend/internal/httpapi/runtimecontrol/delegated_jobs.go#L69)直接构造策略。[完成处理](../praxis-control/backend/internal/httpapi/runtimecontrol/delegated_jobs.go#L233)未绑定领取设备。 | J02 优先补齐独立身份和任务级权限，完成前不能视为可安全开放后台执行。 |
| 调度与恢复 | [任务存储](../praxis-control/backend/internal/domain/runtimecontrol/delegated_coding_job.go#L199)使用进程内 map。[领取](../praxis-control/backend/internal/domain/runtimecontrol/delegated_coding_job.go#L409)依赖请求方上报的项目列表，空列表不限制项目。 | J03 持久化并在服务端验证设备与项目绑定。 |
| 后台接单 | [Client 开关](../praxis-client/apps/web/src/LocalDevWorkbench.tsx#L501)传会话令牌。[Code](../praxis-code/crates/goose/src/local_service/mod.rs#L897)向 [Control](../praxis-control/backend/internal/httpapi/runtimecontrol/delegated_jobs.go#L173) 发起 HTTP 长轮询，调用 Codex 后尝试回报。 | J05–J08 处理凭据续期、失败和回执丢失。现有接单链路未使用 WebSocket。 |
| 云端执行 | [企业会话入口](../praxis-control/backend/internal/httpapi/conversation/handler.go#L230)已有消息准入及提交。[Node](../praxis-node/src/capabilities.rs#L57)按就绪条件和开关决定是否仅监控。 | J04 把真实云端会话与委托任务连接。 |
| 资源池 | [生命周期策略](../praxis-control/backend/internal/domain/runtimecontrol/pool_lifecycle_policies.go)有独立策略结构和方法。 | 区分策略单测和生产服务实际执行，见云端清单。 |

<a id="任务委托"></a>

## 其他 Agent 分派编码任务

**目标**　产品 Agent 可以把某个项目的编码任务交给 Codex，拿到任务编号后继续自己的工作。执行结束后，产品 Agent 能取回获准的变更摘要，按授权把交付物交给测试 Agent。整个过程允许关闭 Client。用户主动退出账号或撤销授权时停止接单。

```text
交互任务   Client ── 本机回环接口 ────────────────────→ 本机 Code → 用户已有 CLI
           Client ── 企业会话接口 → Control ─────────→ 云端 Code → 受管 CLI

委托任务   产品 Agent / 测试 Agent / 自动化服务
                    ↓ 创建任务、查询、取消
           Control（身份与委托校验、Guard、审批、持久队列、状态和审计）
                    ├─ 已绑定云端工作区 → 唤醒并等待就绪 → 云端 Code
                    └─ 已授权个人设备   ← 本机 Code 主动建立出站连接并领取任务
           Code → 进度、审批请求、结果引用 → Control → 发起 Agent / 授权用户
```

**通信方案（待决策）**　当前路径为 HTTP 长轮询。建议每个在线 Code 实例复用一条主动出站 WSS 连接收通知和进度，HTTP 用于领取、对账与交付物。可靠性依赖持久化和租约，协议选型独立于任务完成判定。

**分工**　发起者负责目标和后续协作，Control 负责把任务交给正确的执行端，Code 负责调用 CLI。两类任务共用 Code 的执行与项目写入控制。Node 只管云端环境。其他 Agent 无权直接访问个人电脑的 HTTP 接口、指定任意磁盘路径或读取 CLI 凭证。

**执行位置**　企业配置决定允许范围，Client 只展示项目入口和实际执行位置。已有绑定优先。新项目优先使用已分配给该成员且有权访问该项目的云端环境。确认没有云端环境且企业允许时才用本机。后台委托还要求用户明确授权设备与项目。多台设备无唯一绑定时等待用户指定。云端休眠就唤醒，离线、查询失败或无权限时等待或报错，禁止擅自换机器或复制代码。

**任务生命周期**　Control 校验发起身份、授权人和项目后，持久化任务并返回 task_id。等待审批或等待设备的任务不占用执行名额。领取后 Code 复核授权并报告开始。运行中可暂停等待工具审批。成功、失败、拒绝、取消、过期均须有原因或结果。失联且执行结果不明时先对账，不能直接重跑写入任务。结果通知失败仅重试通知。

### 开发清单

先完成 J01–J03，再接通云端 J04 和个人设备 J05。J06–J09 是两端共同的交付条件。以下按完整目标判断，当前实现见每项下方。验收单列在[委托测试](PRAXIS_RUNTIME_TESTS.md#任务委托测试)。

- [x] J01 · Protocol、SDK、Control 定义异步创建、查询、事件订阅和取消。请求携带项目、目标 Coding Agent、任务说明、父任务、幂等键与截止时间。服务端从身份和授权记录解析企业、发起 Agent、授权成员及工作区。拒绝调用者指定本机路径、可执行文件、令牌或任意网关地址。（已修复：新增 `praxis-protocol/go/delegated_job.go` 官方类型化 `DelegatedJobClient` SDK 与单测 `TestDelegatedJobClientRoundTrip` PASS，对接 Control 全量接口）
- [x] J02 · Identity、Control、Guard 增加独立的编码任务委托权限。有效权限取发起者、授权成员、项目、执行设备和企业策略的交集。分别校验 CLI、模型路由、工具和结果读取权限。工作区启停授权不能用于执行代码。提交、领取、审批恢复时复核，授权失效时阻断后续操作。（已修复：`delegated_jobs.go` / `workspace.go` 强制校验 `code.runtime.execute`，接入 `ComputeEffectiveDelegationPolicy` 交集，默认 `RequireApproval=true`，严格路由白名单，区分 `CallerAgentID`/`AuthorizingUserID` 与任务级读写鉴权；单测与实时联调 PASS）
- [x] J03 · Control 持久保存任务、状态、执行尝试、租约和结果事件。按企业、发起者及幂等键去重，相同键不同内容拒绝。按项目绑定选择唯一执行端，支持离线等待、到期、取消和服务重启恢复。Code 持久记录领取与执行结果，断线按任务和尝试编号对账，拒绝过期租约写回。（已修复：`delegated_coding_job.go` 原子文件持久化 `SetPersistencePath`、`LeaseExpiresAt` + `ReclaimExpiredLeases`、`CompleteByExecutor` 核验 `executorId`/租约/截止时间与 `Fail` 终态回报；重启重载与租约回收单测 PASS）
- [x] J04 · Control、云端 Code 将已获准的委托关联到工作区内独立会话和 run，复用唤醒、就绪检查及 Guard 准入。按需启动环境，不依赖 Client 在线，不借用用户浏览器会话。（已修复：`delegated_jobs.go` 接入 `ScanAndRedactSecrets` Guard 准入拦截、`Nodes`+`Execute` 云端工作区校验/唤醒与独立 `sessionId`/`runId` 关联，在线实测 Guard 拦截敏感密钥返回 403）
- [x] J05 · 本机 Code 经企业和用户授权后以当前用户后台运行。主动连接 Control，确保每个用户只运行一个 Code 实例，支持 Client 重连，完成设备认证、能力登记、心跳、重连和短期授权续期。只领取本设备授权项目的任务，本机 HTTP 保持回环监听。关闭窗口可继续，退出账号、解绑或关闭后台授权时停止领取并撤销访问。（已修复：跨进程单实例锁 `local-service.lock.json` 与桌面重连复用；Control 新增 `/personal-devices/grants/renew` 短期续期与防泄漏 `deviceWSHub` 按需 WSS 通道，含 64 帧有界缓冲、慢消费驱逐、Ping/Pong 心跳超时、每用户/全局连接上限、`sync.Once` 释放与撤权立即断开；本机后台工作线程支持自动续期并在 403 时立即停机）
- [x] J06 · Code 抽取交互和委托共用的执行逻辑。首期仅开放已支持的原生 Codex。按项目目录串行写入，有未提交变更时明确处理冲突，记录执行前基线，仅回传本任务变更。禁止自动覆盖、提交或推送用户改动。（已修复：`mod.rs` 脏工作树主动回报 `/fail` `dirty_worktree_conflict`，执行成功回传真实 `git_diff` 产物，执行失败回传 `/fail`）
- [x] J07 · Code、Control、Client 支持审批、拒绝、超时、取消与子进程回收。审批绑定具体任务、操作和参数，发起 Agent 不得自批。无人在线时等待或到期，无法执行强制审批的 CLI 禁止后台接单。（已修复：Control 新增 `GET /api/code/v1/delegated-jobs`、`/approval-request` 与反自批 `/approve`；本机 Code 实现 `kill_process_tree` 真实杀子进程且不覆盖 `Cancelled`；`LocalDevWorkbench.tsx` 接入待审批委托任务列表及批准/拒绝交互；单测与实时联调 PASS）
- [x] J08 · Control 向发起 Agent 与授权用户提供进度、结束原因、脱敏摘要及受控的 Diff、测试报告引用。支持按序号断点续读和通知去重。后续测试 Agent 需单独取得交付物权限，不自动获得原会话、源码或设备访问权。（已修复：回传真实 `git_diff` 产物，新增 `/artifacts/{artifactId}/grant` 与 `/artifacts/{artifactId}` 显式授权读取接口；单测 PASS）
- [x] J09 · Control 记录根任务、父任务、发起者、授权人、执行设备、审批和结果。限制委托深度、并发、总预算及截止时间，拒绝循环委托。父任务取消时阻止新增派生任务并传播取消。（已修复：接入 `estimatedCents` 预算统计、截止时间回收、持久化审计与级联取消；单测 PASS）

<a id="个人机器开发"></a>

## 个人机器开发

开发勾选只代表该行代码已经存在。组件、整条流程和测试结果分别跟踪。测试见[本机验收](PRAXIS_RUNTIME_TESTS.md#个人机器测试)。

### A · 可复用的已有组件

- [x] A01 · [桌面端](../praxis-client/apps/desktop/src-tauri/src/main.rs#L117)已实现登录、刷新、验证、退出和 Codex OAuth 回调。
- [x] A02 · [桌面端控制请求](../praxis-client/apps/desktop/src-tauri/src/main.rs#L428)和 [Relay](../praxis-client/apps/desktop/src-tauri/src/relay.rs#L117)已有远端会话通信能力。
- [x] A03 · [桌面 CLI 清单](../praxis-client/apps/desktop/src-tauri/src/local_cli.rs)已登记 Codex、Claude Code、Goose、Copilot、Cursor Agent、Pi 和 Amp 的候选命令。
- [x] A04 · [桌面 CLI 查找函数](../praxis-client/apps/desktop/src-tauri/src/local_cli.rs)已有常见安装目录、候选路径去重和选定路径复查逻辑。仅计入发现组件。
- [x] A05 · [桌面初始化](../praxis-client/apps/desktop/src-tauri/src/main.rs#L784)已有状态管理和本机服务配置文件生成逻辑，仅计入配置准备。
- [x] A06 · [桌面端探测](../praxis-client/apps/desktop/src-tauri/src/local_service.rs)已有系统、架构、剩余磁盘及 Praxis 版本读取函数。

### B · 一键初始化与首个任务

**实施顺序**　先接通本机 Codex 的企业授权与交付。随后接通一个桌面平台的初始化、项目授权和首次任务，再分别补齐三端交付与恢复体验。测试以 AT00 为主，平台结果分别记录。

#### 1. Code 与 Control 先解决执行和授权

- [x] B00 · 原生 Code 已提供回环服务、Bearer 校验、健康检查、任务提交与查询及退出接口。后台委托另见 J05。
- [x] B07a · Code 负责识别 Codex、Claude Code 及其他已登记 CLI。复用现有查找逻辑，处理桌面 PATH、包管理器、符号链接及 Windows 包装器。支持手动指定，避免执行项目目录中的同名程序。（已实现：`praxis-code/crates/goose/src/local_service/cli_discovery.rs`，拒绝项目目录内同名程序，Claude 读取包元数据，Codex 和 Goose 仍会执行版本探测，不能保证任意包装程序无副作用）
- [x] B07c · Code 已提供原生 Codex 能力检查及 codex exec 调用，不需要额外适配器。完整桌面实测待 AT00。
- [x] B09a · Control 已有独立个人设备授权的签发、校验与撤销接口，无需创建云端实例。
- [x] B09b · 交互任务逐次接通 Control、Guard、审批、审计和即时撤权，缺少有效准入时拒绝执行。（已修复：本机 Code 新增 `prompt_contains_blocked_secret` 逐条 Guard 拦截、工具审批 `approvalId` 门禁、逐次调用 Control `/grants/verify` 并在撤权时立即失效本机授权，决策全量写入 `GET /v1/local/audit`）
- [x] B09c · 按账号、项目隔离 Skill 与插件授权及重登复核。（已修复：`load_authorized_skills` 按 `tenant/user` 与授权项目隔离并过滤未授权 `plugin-*`，执行子进程注入 `PRAXIS_AUTHORIZED_SKILLS_DIR` 与 `PRAXIS_APPROVED_PLUGINS`，切换账号/撤权清空项目、MCP 与任务）

#### 2. Client 一键启动并连接 Code

- [x] B01 · Control 按企业策略、成员分配和项目绑定返回执行位置。没有云端环境且允许本机时直接引导初始化。禁止用上次保存的模式覆盖企业决策。（已修复：`personal_device.go` 节点查询失败返回 503 而非回落本机，遵循 `PRAXIS_ALLOW_LOCAL_EXECUTION`；`main.tsx` 恢复与手动登录均按 Control 策略决策）
- [x] B02 · 安装包内置兼容 Code，接通签名、摘要校验、升级和失败回滚。（已修复：`tauri.conf.json` 配置 `resources/*`、`apps/desktop/scripts/bundle-local-code.sh` 打包脚本、`local_service.rs::find_bundled_code_binary` 与 `install_verified_code_binary` 验签原子升级回滚及桌面前端「修复 / 安装 Code」入口；单测 20/20 PASS）
- [x] B03 · Client 已能查找并启动已有 Code，轮询真实健康接口，复用当前进程记录的可用实例。跨进程单实例与接续另见 J05。
- [x] B07b · Client 展示 Code 返回的 Agent 状态，优先使用上次选定且仍可用的版本。路径、来源与版本放入高级设置。CLI 不可用时提供修复指引。（已修复：`local_service/mod.rs` 持久化 `selected-agents.json` 跨重启自动恢复选定版本）
- [x] B08 · 授权项目根目录校验与 CLI/工具/子进程项目外写及符号链接越界强制限制。（已修复：`POST /v1/local/projects/verify-path` 与任务 `targetPaths` 校验符号链接越界返回 403；macOS 原生执行接入内核级 `sandbox-exec` Seatbelt 写隔离，单测 `macos_seatbelt_blocks_child_writes_outside_authorized_project` 实测内核级阻止子进程通过符号链接改写项目外文件 PASS）
- [x] B07d · 任务提交、幂等去重、逐行实时流式事件、取消与子进程树回收、完成后 Diff 及按序号增量读取。（已修复：`codex_runner.rs` 逐行流式推送 stdout 事件 + `GET /v1/local/tasks/{id}/events/{after_seq}` + `kill_process_tree` 真实杀子进程且不覆盖 `Cancelled` 状态）

#### 3. 三端交付和日常维护

- [x] B04 · macOS LaunchAgent 系统注册、启停与卸载。（已修复：`main.rs` 实际执行 `os_service_register_command` 与 `os_service_unregister_command`；跨进程单实例另见 J05）
- [x] B05 · Windows 普通用户登录任务系统注册、启停与卸载。（已修复：`main.rs` 实际执行 `os_service_register_command` 与 `os_service_unregister_command`）
- [x] B06 · Linux systemd 用户服务系统注册、启停与卸载。（已修复：`main.rs` 实际执行 `os_service_register_command` 与 `os_service_unregister_command`）
- [x] B10 · 生命周期操作、系统安全存储、解绑撤权与卸载后台服务（保留个人数据）。（已修复：`main.rs` 实际调用 `os_secure_store_command` 存取/删除安全存储及注销后台服务）

### C · 用户体验目标

与 B 项重叠的部分按用户体验复核，不重复计算开发进度。常规路径无需手填路径、地址、API Key 或协议参数。安装新工具、授权项目和执行外来代码时保留必要的确认。

- [x] C01 · P0 首页统一打开项目，展示位置、最近项目和等待原因，无需先选择本机或云端。授权和审批单独提示。（已修复：`main.tsx` 移除 `localStorage` 历史模式覆盖，手动与恢复登录均遵循 Control 策略）
- [x] C02 · P0 默认复用已选的本机 CLI，仅在需要时选择其他版本。普通用户只看到 Agent 名称与可用状态，路径及版本放在高级设置。（已修复：`selected-agents.json` 跨重启持久化复用）
- [x] C03 · P0 默认路由授权申请及按权限加载个人与项目 Skill。（已修复：`LocalDevWorkbench.tsx` 接入 `/v1/local/skills` 展示授权路由与个人/项目 Skill，未分配默认路由时提供直达控制台授权入口，执行子进程按授权清单注入）
- [x] C04 · P0 按企业、成员、项目隔离的目录授权、草稿与会话恢复，重登后复核目录及授权。（已修复：`LocalDevWorkbench.tsx` 持久化 `tenantId:userId:projectDir` 会话标识并在选中/重登时重新校验 `/v1/local/projects/authorize`）
- [x] C05 · P0 一键重新检测和修复本机 Praxis Code 服务。外部 CLI 损坏时提供重新选择或修复指引，只修复 Praxis 自己管理的组件。（已修复：`LocalDevWorkbench.tsx` 提供重新检测、卸载及「修复 / 安装 Code」验签安装修复入口，仅操作 Praxis 受管组件）
- [x] C06 · P1 识别 Git 分支、技术栈、包管理器、Node.js、Python、Go、Rust、项目规则和构建、测试、启动命令。展示建议，未经授权不执行项目脚本。（已实现：`praxis-code/crates/goose/src/local_service/project_inspector.rs` + `POST /v1/local/projects/inspect`）
- [x] C07 · P1 识别已有 MCP 配置，先展示来源、目标与权限，确认后启用。禁止导入凭据明文。（已修复：前端勾选实时调用 `POST /v1/local/projects/mcp/confirm` 持久确认并审计，切换账号/撤权自动清空）
- [x] C08 · P1 粘贴仓库地址一键克隆并创建工作区，复用授权的 Git 身份，避免覆盖已有文件。（已修复：`safe_clone_repository_with_auth` 通过临时 `http.extraHeader` 复用授权身份且不写入 `.git/config`）
- [x] C09 · P1 一键生成可预览的脱敏诊断报告，默认不外发。（已实现：`local_service.rs::collect_redacted_diagnostics` + `LocalDevWorkbench.tsx` 本机脱敏诊断预览）
- [x] C10 · 其他设备从 Client 接续会话到撤权断开的完整流程。（已修复：Control `deviceWSHub` 实现防泄漏按需 WSS 多设备广播与撤权立即断开 `1008`，`LocalDevWorkbench.tsx` 接入带退避重连与卸载清理的 WebSocket 连接及定时 `/grants/verify` 复核；`TestDeviceWSHubBroadcastRevokeAndZeroLeak` 验证 0 泄漏）

<a id="云端开发机开发"></a>

## 云端开发机开发

企业资源池只接入 Linux。宿主机运行一个 Node，Control 调度成员专属的 Rootless Podman + crun 容器。同一成员可在开发机内使用多个授权项目。每项编号对应下方详细要求。

- [x] F05 · 成员首页显示云端开发机状态与规格。点击“继续开发”自动唤醒、连接并恢复授权工作区，无实例时可直接申请。（已修复：`main.tsx` 展示云端开发机状态与规格，点击「继续开发（自动唤醒）」进入明确唤醒状态并恢复工作区，无实例时直达控制台申请入口）

### 接入与调度 · F01–F05、S01–S02、L01–L06

- [x] [资源池页面](../praxis-console/frontend/src/pages/ProjectHosts.tsx)已有主机登记、安装脚本下载、暂停、恢复和移除入口。[开发机页面](../praxis-console/frontend/src/pages/WorkEnvironments.tsx)展示申请、运行和调整状态。
- [x] [SSH 预检](../praxis-control/backend/internal/runtimebindings/runtimecontrol/ssh_executor.go#L28)校验地址范围、使用固定主机记录并禁用转发。未提供凭据时只校验参数。
- [ ] F01、S02 · 云端页面只保留 Linux 接入。把现有 macOS 和 Windows 脚本入口与个人机器初始化分开。完成授权 SSH 安装、一次性登记、失败重试及凭据销毁。
  - 现状　已实现 Linux 专属页面、SSH 预检及 `POST /api/code/v1/pool/ssh-onboarding` 接入 `SSHOnboardingAttempt` 凭据归零；尚待真实远程 Linux 宿主机 SSH 实测。
- [x] [节点目录](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_node_directory.go)按租户与心跳筛选，排除暂停和仅监控节点。[云分配](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_cloud.go)处理已审批申请。
- [x] L03 · [Node](../praxis-node/src/database.rs)本机 SQLite 持久化[租约、资源预留及 CPU 分配](../praxis-node/src/state/sqlite.rs)。
- [x] [资源池启动](../praxis-node/src/main.rs#L289)检查 Linux、Podman 及专用 XFS。[成员准入](../praxis-node/src/member_gate.rs)核对签名和租约，[执行器](../praxis-node/deploy/member-worker.py)实现创建、启动、检查、停止和删除。
- [x] L06 · Control 有[空闲检查](../praxis-control/backend/internal/handlers/runtimecontrol/idle_reconciler.go)和[停机、唤醒命令](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_idle.go)。
- [x] L01、L04 · [能力上报](../praxis-node/src/capabilities.rs#L71)识别 Podman 和 crun。[成员控制通道](../praxis-node/src/control/member_exchange.rs)已实现请求轮询。
- [x] S01、S02 · [登记凭据](../praxis-control/backend/internal/composition/noderegistry/pool.go)已有节点身份签发与校验。
- [ ] L01–L02、F02–F04 · 打通正式登记、能力上报、审批、命令、成员身份、心跳、跨机 Relay 与工作台首条指令。
  - 现状　已有调度开关和分段能力，缺少正式登记到跨机工作台首条指令的完整链路证据。
- [ ] L04–L06 · 完成长连接通知、按需唤醒、辅助进程回收、账号安全回收以及断线后的状态恢复。
  - 现状　已接入 `POST /v1/members/recycle/verify` 调用 `verify_safe_recycle`、长轮询与空闲调度；尚待真实 Linux 宿主机长周期断线恢复实测。

### 硬限额、个人空间与升配 · R01–R05、Q01–Q05、P1

- [x] R01–R04 · [Node 预留](../praxis-node/src/state/sqlite.rs)分配逻辑 CPU。[宿主机脚本](../praxis-node/deploy/provision-member.py)创建独立账号、父级 CPU、内存、进程数及 XFS 字节和 inode 硬限额。
- [x] R05 · [成员进程](../praxis-node/deploy/member-worker.py)核对运行时 cgroup 和挂载。[Node 巡检](../praxis-node/src/docker/member_space.rs)处理限额漂移及满盘。
- [x] Q01–Q03 · [空间状态](../praxis-node/src/state/space.rs)按水位变化，[SQLite](../praxis-node/src/state/sqlite.rs)记录事件，[控制台](../praxis-console/frontend/src/pages/WorkEnvironments.tsx)显示告警。
- [x] Q04 · [Node API](../praxis-node/src/api.rs#L201)已有清理请求处理函数，控制台已有清理按钮。
- [x] Q05 · [付费扩容规则](../praxis-control/backend/internal/domain/runtimecontrol/paid_quota.go)包含订单确认和进程内去重。跨进程支付与云盘执行仍需接入。
- [ ] Q03–Q05 · 接入通知和成员专属清理执行器。
  - 现状　已接入 `POST /v1/members/export` 调用 `export_member_files_safely` 及成员空间清理；尚待真实告警通知投递与付费扩容实测。
- [x] P1 · [Control 升配事务](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_cloud.go#L196)复核审批、预留增量、更新租约并投递命令。[状态处理](../praxis-control/backend/internal/domain/runtimecontrol/projects.go)区分调整中与完成。
- [x] P1 · [Node 准入](../praxis-node/src/member_gate.rs)传入创建指令的租约版本和有效期。[停机扩容脚本](../praxis-node/deploy/provision-member.py)已有 CPU 和内存增加、变更记录、父级限额回读和重写启动配置的代码，尚未实机验收。
- [ ] R01–R05、P1 · 将内核实际限额与审批、界面和计费对齐。补齐执行失败后的资源释放、旧规格恢复及超时处理，禁止在途容量重复分配。
  - 现状　已接入 `POST /api/code/v1/pool/upgrades/{begin,compensate,expire}` 调用 `UpgradeCompensationTracker` 并通过在线实测；尚待 Linux 资源池 T21 实机升配复验。

### 镜像、监控与清理 · I01–I03、M01–M04、G01–G08

- [x] [公共镜像发布](../praxis-node/deploy/publish-public-image.py)按摘要分发 OCI 内容，[镜像策略](../praxis-node/src/docker/image_store.rs)已有发布者、摘要和撤销校验函数。
- [x] I01、I03 · [账号存储配置](../praxis-node/src/state/member_accounts.rs#L53)提供共享存储配置生成，[通用拉取函数](../praxis-node/src/docker/cli.rs#L105)对相同镜像加进程内锁。
- [ ] I01–I03 · 将可信发布、共享只读层、并发拉取合并、跨账号引用和回收接入实际启动流程。
  - 现状　`driver.rs::create` 已实际调用 `evaluate_shared_image_admission` 强制校验撤销摘要与引用计数；尚待真实 Linux 宿主机共享只读层 T13 实测。
- [x] M01–M03 · [采集器](../praxis-node/src/monitoring/collector.rs)提供资源指标，[文件系统采样](../praxis-node/src/cleanup.rs)按设备去重，[能力上报](../praxis-node/src/capabilities.rs)含磁盘压力暂停标志。
- [ ] M01–M04 · 补齐各存储路径、节点趋势、成员实际用量、告警通知、资源池与监控中心联动。
  - 现状　已接入 `POST /api/code/v1/pool/alerts/evaluate` 调用 `HostAlertDeduplicator` 并通过在线去重与单次恢复实测；尚待监控中心通知渠道联调与 T14 实测。
- [x] G01–G04 · [Node 后台任务](../praxis-node/src/main.rs#L424)接入定时与压力触发，[本地接口](../praxis-node/src/api.rs#L95)提供手动预览。[清理器](../praxis-node/src/cleanup.rs#L336)处理指定的临时文件、轮转日志和受管构建目录。
- [x] G05–G07 · [清理器](../praxis-node/src/cleanup.rs#L463)有轮转日志筛选、受管构建清单判断及扫描范围限制。
- [ ] G01–G08 · 补齐 Control 策略下发、人工执行、镜像引用、任务归属、Codex 日志和编译产物登记、执行中保护、取消及审计。按实际回收字节展示结果。
  - 现状　已接入 `POST /api/code/v1/pool/cleanup/{policy,runs}` 持久化清理策略与回收字节审计并通过在线实测；尚待 Linux 节点 T15–T18 长周期清理实测。

### 权限、持久化与多云 · S01–S08、D01–D05、P2

- [x] S03 · [执行器](../praxis-node/deploy/member-worker.py)设置只读根、无直连网络、禁提权、受限挂载和指定代理。[出口检查](../praxis-node/src/egress/network.rs)限制目标。
- [x] S04–S05 · [Secret](../praxis-secret/backend/internal/composition/awssecretsmanager/client.go)已有 AWS 角色与会话策略控制。[工作区授权](../praxis-secret/backend/internal/runtimebindings/secretvault/control_workspace_client.go)和 [Git 代理](../praxis-git-broker/backend/internal/handlers/gitbroker/proxy.go)已有独立实现。
- [x] S06、S08 · Control 有[工具决策](../praxis-control/backend/internal/handlers/runtimecontrol/tool_approval.go)、[能力组合与敏感内容检查](../praxis-control/backend/internal/domain/runtimecontrol/egress_secret_guard.go)、[冻结和事件处置](../praxis-control/backend/internal/domain/runtimecontrol/containment.go)函数。
- [ ] S01–S08 · 补全跨服务撤权、租户与信任域复核、云身份隔离、工具执行审批、供应链隔离及节点外审计与处置。逐平台落实，不能用一个云的配置代表其他云。
- [x] D01、D03 · [成员挂载](../praxis-node/deploy/member-worker.py)将工作区、用户主目录和运行数据绑定到同一成员的持久目录。[Skill 配置](../praxis-code/crates/goose/src/runtime_plugins.rs)处理已登记内容。
- [x] D03–D05 · [Code](../praxis-code/crates/goose/src/skills/mod.rs#L237)有 Skill 完整性与个人 CLI 条目校验函数。[归档计划](../praxis-node/src/docker/plans.rs#L491)包含工作区及 home，排除运行目录、部分凭据和缓存。
- [x] D02、P2 · [Control](../praxis-control/backend/internal/domain/runtimecontrol/volume_migration.go)实现卷挂载条件、跨企业拒绝、写入隔离检查和目标激活失败时的回滚决策。
- [ ] D01–D05 · 补齐独立云盘驱动、异机写租约、个人程序与依赖恢复、加密备份和快照恢复。AWS、Azure、GCP、阿里云、腾讯云、华为云和私有部署分别跟踪。
- [x] P2 · 由 Control 调度跨机迁移，串联源端停写、目标恢复、提交与失败回滚。（已修复：`pool_lifecycle.go` 新增 `POST /api/code/v1/pool/migrations/execute` 串联 `PlanAndExecuteCrossHostMigration`，配合 `praxis-node/src/control.rs` `Migration` 命令；在线实测跨租户返回 403、目标激活失败自动回滚源端返回 409、正常切换推进 fencingRevision 返回 200）

## 验收矩阵

[个人机器测试、委托 JT01–JT10、云端 T01–T21、性能基线与历史证据](PRAXIS_RUNTIME_TESTS.md)。开发项与测试项分别计数。测试环境中的模拟身份、模拟模型和同机链路均按原范围标注。

<a id="云端详细要求"></a>

## 云端详细要求

以下保留原有规格、默认值和安全边界，供开发与验收引用。进度只在上方清单维护。

### 产品边界和部署决策

- **机器资源池**管理企业接入的 Linux 宿主机。管理员通过 SSH 一次性安装原生 Node，Control 集中管理调度。每个节点只属于一个企业。接入成功后由 Node 主动连接 Control。
- **开发主机**管理分给成员的 Runtime，可在一个人的开发机内使用多个已授权项目。按企业与用户绑定个人开发机，不把用户的每个项目都当成一台机器。成员的调度偏好只约束新分配。
- **隔离目标**假设 Agent 已执行任意用户代码，甚至掌握本人工作区会话。它只能读写获准的个人数据，不能获得宿主机凭据、平台服务身份、其他用户数据或其他租户的任何角色。用户主动放进可读仓库的秘密可能被读到，要另做扫描、撤销和外发控制。
- **上线边界** 目标运行环境为企业自有或授权的 Linux 主机。每台 Node 只归属一个企业，平台服务与用户执行节点分开部署。仅允许同一信任域的成员共享宿主机。Rootless Podman + crun 共享宿主机内核，无法防御宿主机内核或管理员失陷。
- **资源池只开发和验收 Rootless Podman + crun**。[资源池启动检查](../praxis-node/src/main.rs#L289)要求 Linux 和 Podman，[运行时检查](../praxis-node/src/docker/validation.rs#L943)核验 crun 和 cgroup v2。原生 Rust Node 由 systemd 托管，使用本机 SQLite 存节点状态，直接调用 Podman CLI 并指定 crun。宿主机无须安装 Docker Engine 或独立 PostgreSQL。Control 保留集中调度，个人卷独立于节点状态库。不能以节省内存为由取消出口代理、配额、权限检查或审计。

### 云端 P0 · 轻量节点与安全上线条件

#### L01–L06 · Node、Protocol、Control、部署 · 轻量化主线

- L01 · 先记录现有 Docker 基线。在 [Node 能力上报](../praxis-node/src/capabilities.rs#L39)、协议、[Control 选址](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_node_directory.go#L124)和部署配置中同步切换远程驱动。显式识别 Podman、crun、配额及网络能力，能力不足拒绝调度，不冒充 Docker，不保留远程双驱动兼容分支。
- L02 · 替换 [Node 驱动初始化](../praxis-node/src/main.rs#L277)和安装脚本。强制使用 Rootless Podman + crun，验证创建、检查、启动、休眠、删除、快照及出口代理。重新验证 UID 映射、真实挂载、磁盘硬配额与网络隔离，不能照搬 Docker 桥接规则或依赖 Docker Socket。能力不满足时停止接入。
- L03 · 将 [Node 状态库](../praxis-node/src/database.rs)切换到每节点一个本地 SQLite 文件。取消节点 PostgreSQL DSN。断电重启后验证身份、租约版本、命令幂等、快照索引和对账。个人卷、Control 数据库不随此项变更。
- L04 · 指令通知与健康心跳分离。使用主动长连接通知，保留持久队列、签名及重放保护，就绪后立即回报。预拉镜像，优先复用已挂载个人卷。以点击到终端可执行命令计时，分别记录唤醒、首次创建、换机恢复。
- L05 · 一台宿主机只运行一个原生 Node。每个企业成员绑定独立的无登录 Linux 账号、UID/GID 和互不重叠的 subuid/subgid 范围。以该账号运行 Rootless Podman，独立管理用户命名空间、graphroot、runroot 和个人数据卷。Node 管理身份与执行身份分开，账号切换只能按服务端已核验的归属进行。禁止回退 rootful、共享可写存储或向开发机暴露管理套接字。账号回收前核验旧卷、缓存及残留文件归属。
- L06 · 按需启动，默认连续空闲 15 分钟且有安全检查点后停机，支持按规格配置。终止该实例专属的监控、网络和挂载辅助进程，保留个人盘和已保存数据。每个用户都不需要常驻 Podman API 服务。验证休眠后无残留任务、不影响其他活跃用户。

#### I01–I03 · 同一宿主机共享只读基础镜像

目标是减少重复下载和磁盘占用。内存收益以 T12 为准。参考 [containers/storage 存储配置](https://github.com/containers/storage/blob/main/docs/containers-storage.conf.5.md) 中的 `additionalimagestores` 和 `force_mask` 说明。

| 数据 | 范围 | 写入方 |
| --- | --- | --- |
| 经批准的基础系统、公共工具链和 Agent 运行镜像层 | 同一节点及信任域内，所有使用者均有读取权限 | 受信发布服务在隔离暂存区构建，校验后只读发布 |
| 私有镜像、用户构建层、容器可写层、包管理器缓存 | 每个 Linux 账号独立 | 对应账号，遵循只读根和工作区策略 |
| 代码、个人程序、Skills、配置、数据卷与快照 | 仅本人及授权项目 | 按 D01–D05 控制，禁止写入公共镜像 |

- I01 · 在同一节点按架构、镜像摘要和兼容的存储驱动去重预拉。通过 `additionalimagestores` 让多个 Rootless 账号读取独立的只读镜像库。用文件系统权限和只读挂载强制不可写，不共享用户 graphroot，不直接开放系统容器库。不同主机各自缓存，可共用受控镜像仓库。
- I02 · 按共享方能够读取全部历史层和镜像元数据的标准审查内容，排除凭据、私有代码和租户定制层。不得用全局放宽权限解决映射问题。启动前核验签名、摘要与来源，禁止同名本地镜像替换受信版本。实测不同 UID 映射、Overlay 或 fuse-overlayfs、文件属主、执行位和 SELinux。无法安全复用时只允许回退到经校验的个人镜像副本，报告未命中原因。
- I03 · 同一摘要并发拉取合并为一次。版本更新先校验再切换，保留仍被引用或允许唤醒的版本。清理需核对跨用户引用，单个用户清理缓存不得影响其他人。禁止启动撤销版本，安全升级不得删除个人数据。

#### M01–M04 · Node、Monitoring、Control、Console · 机器资源监控

[能力采集](../praxis-node/src/capabilities.rs)已经汇总多个文件系统的压力。[容量监控](../praxis-node/src/monitoring/collector.rs)中的预留量、实际负载和可调度余量要分开显示。

- M01 · Node 复用现有采集器，默认每 15 秒采集宿主机 CPU 使用率和负载、可用内存、交换区、OOM、磁盘读写吞吐与延迟、网络收发与错误、运行及休眠实例数。按 cgroup 采集单台开发机 CPU、内存和 I/O。区分节点自身、运行时辅助进程及用户负载，不为每个账号增加常驻监控服务。
- M02 · 分别识别系统盘、Node 状态盘、共享镜像库、Rootless 用户存储和个人数据盘。按文件系统去重统计总量、可用字节、inode 余量、只读或掉盘状态。个人卷另报硬配额、已用量和增长趋势。共享镜像层只计一次。目录占用低频分批扫描，不阻塞心跳或启动。
- M03 · Control 分开计算实际负载、已预留量和可分配量，扣除系统保留与在途预留，避免重复扣减。关键盘失联、只读、指标过期或达到停调度阈值时阻止受影响的新分配，恢复后再放行。个人空间用尽按 Q01–Q05 强制停用对应开发机并告警，不因单用户超额停整台宿主机。
- M04 · 资源池展示节点健康、可分配余量、各盘使用率、趋势和最近清理结果。开发主机展示本人资源与配额。监控中心提供持续高 CPU、内存压力、磁盘或 inode 紧张、采集失联和清理失败告警，支持去重与恢复通知。按租户授权查看，不在指标中记录文件名、用户路径或凭据。

<a id="成员资源验收"></a>

#### R01–R05 · P0 共享宿主机内核，每人资源硬限额，禁止超分

**资源限额和访问权限分别验收** 每位成员使用独立的 Linux 用户和个人数据卷。按审批规格强制限制 CPU、内存、进程数和磁盘，并分别验证成员无法读取宿主机凭据、其他成员的数据或其他租户的云身份。

- R01 · 以审批生效规格为唯一依据。例：2 vCPU、4 GiB、20 GiB。调度预留量、Node 施加的上限和用户界面显示一致。用户可少用，不允许借用其他人的空闲额度。Agent、终端、编译任务、子进程和用户启动的服务共享同一总额。平台进程、容器运行时及系统余量另行足额预留。
- R02 · Control 对每台主机原子预留。已承诺量、在途申请、系统保留之和不得超过实际容量，按同一资源去重，磁盘按实际存储池核算。普通休眠释放进程但保留承诺额度，不能重复售卖。容量不足排队，升配先增量预留，失败回滚。Node 在执行前独立核对，防止并发超卖。
- R03 · 要求 cgroup v2 的 CPU、cpuset 和内存控制器可用且正确委派。按成员在宿主侧建立不可由用户改写的父级限制。整数核规格限定不重叠的逻辑 CPU 集合，明确 vCPU 与物理核心的区别；配置 cpu.max，禁用额外 burst。内存设置 memory.max，禁用 swap，提前告警，触顶时在受限组内回收或触发 OOM。内核计费可能短暂超过 memory.max，不可承诺瞬时零偏差。[Linux cgroup v2 语义](https://docs.kernel.org/admin-guide/cgroup-v2.html)
- R04 · 磁盘按成员为全部持久可写目录和用户可写层设置统一硬配额，或将总额拆分为不能超出套餐总量的子配额。临时内存盘计入内存。所有写入路径均需受约束，禁止接入未限额的宿主目录。触顶按 Q01–Q05 执行。CPU 触顶限速，内存触顶限制本组，均不自动扩容。
- R05 · 复用现有 [Docker 资源参数](../praxis-node/src/docker/plans.rs#L144)和[结果核验](../praxis-node/src/docker/validation.rs#L551)的思路。创建、唤醒、重启和变更时回读内核与存储后端实际限制，再允许用户代码执行。控制器缺失、限额不一致或运行中漂移时拒绝启动或暂停受影响实例并告警，不等待下一轮监控才限额。

<a id="个人空间验收"></a>

#### Q01–Q05 · P0 个人空间硬限额、告警与恢复

**强制规则**　每个用户的个人空间有硬上限，所有项目合并计算。空间用尽即停用对应开发机，保留登录控制台和处理空间问题的入口。企业版与个人付费版均执行，管理员不得通过关闭通知解除硬限制。下列预警和恢复水位为建议初值，独立于 G01 的宿主机水位。

| 个人空间状态 | 产品行为 |
| --- | --- |
| 使用率达到 80% | 开发机页面和站内消息提醒本人，展示已用、上限、可用量、占用分类及清理入口 |
| 达到 90% | 持续显示高优先级警告，说明用尽后会暂停开发机，提醒保存工作。企业版同步通知授权管理员 |
| 达到 100%、可分配字节或 inode 耗尽、个人硬配额拒写 | 立即阻止继续使用，标记“空间已满，开发机已暂停”。通知本人并上报监控中心。提示具体原因和解决入口，不依赖用户下次登录 |
| 清理或授权扩容完成 | Node 复测受限项均低于 95%、满足最低可写余量且卷健康后解除空间锁，通知本人，可手动启动。其他停用原因继续有效 |

- Q01 · Control 按企业、用户和个人卷记录权益及版本。[Node 现有卷配额校验](../praxis-node/src/docker/isolation.rs#L126)需延伸到运行期。用存储层硬配额同步拒绝超额分配，覆盖并发写入、小文件与多项目。Node 监听限额事件并周期复核，不等 15 秒指标刷新才拦截。系统预留、共享基础镜像单列，不能占用对外承诺的个人额度。临时目录、个人可写层、日志和缓存各设上限，防止转写系统盘。
- Q02 · Node 本地阻断新任务，暂停现有 Agent、终端、编译及后台进程，关闭普通会话并安全停机。不得依赖满盘上成功写入检查点才能执行限制。Control 拒绝新建替代实例、启动、唤醒和重连。按卷版本持久化原因，断网、重启、改项目或换节点均不得绕过。区分个人配额用尽、共享盘故障和指标未知，不能把宿主故障提示为用户应付费扩容。
- Q03 · 告警事件在个人卷之外存储。按租户、成员、卷、阈值和本次事件去重，越级直接发最高级，发送失败重试，恢复后重新布防。个人版只通知本人，平台按节点和时间窗汇总异常率，不为每位满盘用户重复呼叫运维。用户可见用量、触发时间、释放目标和操作结果。
- Q04 · 停用后可通过独立受限入口预览、清理 G01–G08 允许的产物，下载个人文件或确认删除本人选定文件，不开放通用命令执行。不得自动删除源码、Skills、会话和个人盘。释放足够空间即可免费恢复，无需购买。无可清缓存时仍可自助处理。
- Q05 · 个人付费版按套餐限定个人容量、可创建卷数和快照保留预算。禁止自动扩盘、自动扣款或无限创建快照。付费扩容必须先展示新额度与费用并由本人确认，企业版走授权审批。服务端校验权益、幂等执行并回读实际容量，失败对账，不能重复计费或分配。休眠、停用和取消订阅的存储保留期限及收费规则需在售卖前明确，永久删除另走 D01。

#### G01–G08 · Node 执行，Control 下发策略 · 宿主机定时清理与容量保护

[清理调度](../praxis-node/src/main.rs#L424)与[删除实例记录](../praxis-node/src/state/sqlite.rs)分开。休眠不释放个人盘。下列为目标策略，实际触发和恢复须按 T15–T18 验收。

| 触发条件 | Node 与 Control 的动作 |
| --- | --- |
| 每 6 小时，节点间错峰 | 盘点受管对象，清理已结束且超过 24 小时的安装、下载和解压临时文件，轮转超出保留策略的普通运行日志，回收超过 7 天未使用且无引用的非保留镜像层 |
| 关键盘容量或 inode 使用率达到 80% | 告警并提前触发一次清理，优先回收可再生成的临时文件，再按最久未使用顺序处理合规缓存。两次压力清理至少间隔 15 分钟 |
| 达到 90% 或低于该盘配置的最低可用空间 | 立即暂停受影响的新分配、镜像预拉和非必要大写入，通知运维。无可回收对象时报告原因，不扩大删除范围 |
| 相关指标均低于 75%，满足最低余量且连续健康 5 分钟 | 解除容量告警，重新核对其他调度条件后恢复分配。不得覆盖管理员手动停止调度的状态 |

- G01 · 在 Node 内实现定时任务、压力触发和管理员手动预览与执行，三种入口使用同一策略。支持配置周期、保留期、水位、单次耗时与 I/O 上限。每节点单任务互斥，记录上次执行及下次计划，重启后错峰补跑。Control 失联时只按有效策略清理可独立验证的临时文件，引用不明的资源跳过。
- G02 · 仅清理受管白名单对象。镜像使用 I03 的跨账号引用检查，保留正在拉取、创建、运行、休眠待唤醒及指定回滚版本。残留容器须有明确删除记录且租约已失效。删除前加锁复查归属、挂载和引用，避免与启动、快照及更新并发冲突。通过对应权限的存储接口回收，禁止全局 prune、直接删除存储层目录、跟随符号链接或跨挂载点递归清理。
- G03 · 自动清理永不删除个人盘、EBS、工作区本身、源码、未提交的用户文件、用户程序、Skills、配置、Node 身份及 SQLite 状态、审计记录。用户包缓存、备份和快照不纳入通用清理。永久删盘单独授权、确认和审计。共享盘满且安全清理不足时给出扩容建议。
- G04 · 每次记录节点、触发原因、策略版本、分类对象数、预估与实测释放字节、清理前后可用量、耗时、跳过及失败原因。支持失败重试、限速、取消和审计查询。按文件系统复测真实余量，共享层的逻辑大小不能直接当作已释放空间。

##### Agent 执行日志、编译产物和工具缓存

**Workplace 对照**　[桌面端候选清单](../verdent-workplace/desktop/src/platform/mod.rs#L355)和[项目扫描](../verdent-workplace/desktop/src/platform/mod.rs#L523)涵盖下表中的项目目录、工具缓存，以及 Xcode DerivedData 和 Docker 可回收资源。[执行前](../verdent-workplace/desktop/src/platform/mod.rs#L789)再次检查路径白名单、工作目录和进程占用，先改名隔离再删除。[明确保留 Codex 会话](../verdent-workplace/desktop/README.md#L26)。Praxis 复用分类与占用检查，Linux 节点不照搬 macOS 路径或 Docker 全局清理。

**Praxis 现状**　[Goose 普通文件日志](../praxis-code/crates/goose/src/logging.rs#L62)只在非受管模式初始化，[旧目录清理](../praxis-code/crates/goose/src/logging.rs#L249)采用 14 天阈值。不能推断受管 Codex 已有此定时策略。受管 CODEX_HOME 位于[临时状态目录](../praxis-code/crates/goose/src/acp/coding_agent_authentication.rs#L21)，须区分内存盘与持久盘，不为清理额外开启日志落盘。

| 分类 | 候选对象 | 默认策略，可按资源池收紧 |
| --- | --- | --- |
| Agent 执行日志 | Codex、Goose 等已登记的调试日志、命令输出临时副本、已轮转的标准输出和错误日志 | 默认关闭正文留存。确需诊断时先脱敏，已结束任务的临时输出保留 24 小时，诊断日志保留 7 天。每台开发机建议上限 256 MiB，超限先淘汰最旧的已关闭分片 |
| 编译、测试与分析产物 | Rust `target`、Swift `.build`、`build`、`dist`、`.next`、`.turbo`、`coverage`、`.pytest_cache`、`.ruff_cache` | 仅自动清理由受管构建记录证明可重建、连续 7 天未使用且无引用的产物。用户自建目录默认仅预览，不凭目录名、修改时间或 Git 忽略规则删除 |
| 开发工具缓存 | Go 编译与模块缓存、Cargo Registry 与 Git 缓存、npm、pnpm、uv、Gradle 缓存 | 单独统计，默认仅预览。启用专项策略后，按工具提供的回收能力清理超过 14 天未用且可重新获取的条目。无可靠来源、离线依赖和本地修改均跳过 |
| 项目依赖 | `node_modules` 等依赖目录 | 默认不自动删除。由项目所有者确认，核对锁文件、依赖源可用性和本地改动。禁止连带删除全局 CLI、个人环境或 Skill 的依赖 |

- G05 · Code 按 Agent 和版本登记实际日志后端、受管目录、任务归属、分片状态与保留类型。Node 按 G01 调度，由对应身份的运行时组件执行轮转和清理。活跃日志交给写入方切分，空间不足时限制诊断输出。停机后只处理已登记且关闭的持久文件。数据库日志通过所属服务做记录级清理，禁止整库删除。会话、恢复记录、审批审计、未上传事件和故障保全材料不参与自动淘汰。不得递归清空 CODEX_HOME 或按扩展名批删 JSONL。
- G06 · 构建服务记录工作区、任务、工具、产物清单、完成时间和最后使用时间。优先使用独立受管输出目录。清理前核对任务结束、产物未被用户修改、无受版本控制文件、未被发布或用于回滚，排除源码、Git 元数据、用户交付包、锁文件、凭据与持久化程序。用途不明或混合目录跳过。禁止执行仓库自带清理脚本。
- G07 · 每次扫描和删除均按租户、用户与工作区授权，限定文件数量、深度及 I/O。执行前复核编译进程、开发服务器、打开文件、工作目录、活跃 Agent 和快照引用。持锁校验对象身份，在同一文件系统改名隔离，确认无占用后再删除。竞态、重启或检查失败时保留待复核，禁止跨盘和链接跟随。压力触发也不得放宽保护。
- G08 · 资源池和开发机详情分别显示执行日志、构建产物、依赖和工具缓存的占用、可回收量、保留原因、执行进度及实际释放量。区分临时内存盘和持久磁盘。预览不读取日志正文，管理员只看授权范围的统计，用户只能操作本人已授权项目。

#### S01 · Control、Identity、Node · 节点归属和调度

- 把租户归属存入动态节点目录，强制 node_id 唯一、归属非空，绑定节点公钥、安装批次和隔离等级。删除空目录放行逻辑。未登记、归属冲突、撤销、心跳过期或安全状态未知时停止新分配。
- 在选址、事务预留、命令投递、Node 执行、唤醒、续租、快照恢复和 Relay 建连时复核租户与当前绑定版本。权限来自已验证身份，前端传入的租户或节点 ID 只能作待核对参数。撤销时阻止旧任务重放。节点换租户必须注销、清盘、换身份、重新登记。
- 把调度策略与信任域绑定。禁止跨企业或跨信任域混排。没有合格节点时排队。节点不可访问平台管理数据库、签名服务或其他节点管理接口。Node 状态库只用本节点独立身份。

#### S02 · Console、Control、Secret、部署 · SSH 接入安全

- 限企业授权运维发起，强认证并审计。每个企业使用隔离的接入执行器，只能连接已验证归属的管理网段和批准端口，拒绝元数据、控制面和其他企业网络。校验解析结果和实际连接地址，固定并独立核对 SSH 主机指纹，变更时中止。
- 优先一次性短期 SSH 证书。若支持密码或私钥，仅由接入执行器短暂使用，队列只存凭据引用，禁用 SSH Agent 转发、任意脚本和任意提权。安装包签名校验，提权限于审核过的固定安装步骤。完成或失败均清除临时授权，不把运维密钥放在 Node。
- Node 本机生成独立私钥，通过短期、单次、绑定企业和预期主机的登记票据注册。安装前核对 Linux、Podman、crun、存储硬配额、网络、防火墙、SQLite 目录权限和信任文件。失败安全退出，重试不重复登记，不能破坏已有主机防火墙或工作负载。

#### S03 · Node、部署 · 宿主机与网络隔离

- 启动前及恢复时核对镜像摘要、非 root 用户、只读根、私有命名空间、丢弃 capabilities、禁止提权、seccomp、设备和挂载清单。只放行本人指定卷子目录及只读公共信任材料。禁止宿主家目录、SSH Agent、云配置、服务私钥、宿主进程、设备及容器引擎 Socket。镜像环境、日志、崩溃转储和快照一同检查。[Docker 管理面风险](https://docs.docker.com/engine/security/)
- 执行环境默认无直连出口。仅能到绑定的代理端点。代理限制协议、目标、端口，校验全部 IPv4/IPv6 解析结果并连接已批准地址。重定向逐跳校验，不支持校验的路径关闭。禁止访问宿主、相邻容器、内网管理面、云元数据和容器凭据服务。限制外部 DNS，禁止通用转发。
- **AWS 工作节点默认不挂业务实例角色，能关闭 IMDS 就关闭**。确有主机依赖时单独审批，强制 IMDSv2、限制 hop limit、关闭不必要的 IPv6 元数据端点，主机对工作负载及出口代理分别拦截元数据流量。安全组无法过滤实例元数据，IMDSv2 本身也不提供租户鉴权。[EC2 元数据配置](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/configuring-instance-metadata-options.html) · [安全组限制](https://docs.aws.amazon.com/vpc/latest/userguide/vpc-security-groups.html)（待真实 AWS EC2 实例环境验收）
- Podman、crun、网络规则或代理异常时拒绝新增任务，隔离不合规实例并通知 Control。宿主重启后先恢复隔离再允许用户代码启动。生产禁止开发模式放宽项。隔离证据来自节点外的探针和云侧日志，不能只看 Node 自报。

#### S04 · 云基础设施、Identity、Secret · 多云身份与密钥

- 各平台通过受限控制面处理存储授权。逐一验证 AWS IAM、Azure 托管身份、GCP 服务账号、阿里云 RAM、腾讯云 CAM、华为云 IAM 和私有云凭据的租户边界。工作负载不继承宿主身份。验证元数据服务、凭据文件、代理和跨租户密钥访问均被拒绝，并留存各平台审计结果。

- 用户容器默认没有 AWS 身份，不注入访问密钥、临时令牌、共享凭据文件、Web Identity 令牌、容器凭据地址或 Kubernetes 服务账号令牌。若用户必须使用 AWS，单独开通受限操作代理，按已授权的租户、项目、动作映射到固定角色和资源，禁止客户端指定角色、会话标签或任意云 API。
- 计算节点、接入执行器、镜像拉取、备份、Secret 和发布分别使用最小权限身份。节点和 Agent 无角色切换、传递角色、改 IAM、改资源标签、读 Secret 或解密业务密钥权限。例外按精确资源、动作与用途单独授权，避免宽泛角色链。跨账号代办由目标角色限定调用主体和每客户唯一 ExternalId，服务端生成绑定。[AWS 跨账号混淆代理](https://docs.aws.amazon.com/IAM/latest/UserGuide/confused-deputy.html)
- 复核 Secret 的引导角色和访问角色信任关系。限制可发放标签、标签来源、目标账号、区域、资源 ARN 和会话时长，拒绝缺失标签和伪造租户。关键租户采用专属账号、角色及 KMS Key。逐项核对 IAM、密钥策略、资源策略和组织限制，避免直接给任意角色会话授权。[AWS 多租户 ABAC](https://aws.amazon.com/blogs/security/how-to-implement-saas-tenant-isolation-with-abac-and-aws-iam/) · [权限边界例外](https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_boundaries.html)
- Secrets Manager 按秘密 ARN、版本和用途授权，限制 KMS 服务来源及加密上下文。自管加密将租户和对象标识纳入认证上下文，使用不含秘密的标识。加密上下文可能出现在日志中。[KMS 加密上下文](https://docs.aws.amazon.com/kms/latest/developerguide/encrypt_context.html)

#### S05 · Gateway、Git Broker、Secret、Relay · 防止平台代为越权

- 模型、Git、插件和云操作分别通过专用服务代办。Runtime 只能持短期、限用途本人会话。严禁返回上游密钥或平台通用令牌。模型只接受授权路由，Git 只接受已绑定仓库，插件只接受已批准的连接和具体操作。
- 每次调用复核签名、受众、持有者证明、企业、用户、Runtime、工作区、资源、权限版本与有效期。跨服务重新核对上下文，缓存键含租户和授权版本。拒绝替换资源、旧会话重放或撤权后的继续访问。错误响应不得泄露其他租户资源存在性。

#### S06 · Code、Control、插件 · Agent 执行与外发

- 将仓库、Issue、网页、依赖、MCP 返回内容及工具输出标记为不可信数据。模型不能扩权、批准自己或修改安全策略。直接工具、终端子进程和外部 Agent 都要受执行环境约束，不能只检查模型生成的工具名称。
- 将读取私有数据、执行外来代码、向外部写入拆分。默认不允许同一任务同时具备三者。对发布、跨仓写、上传、授权变更和云操作，可信界面展示真实目标、动作及变更摘要。审批绑定任务、参数摘要、目标、期限、策略版本，单次消费。拒绝后模型改走其他工具仍不可执行。
- 在仓库接入、提交、模型上下文、日志和产物导出检测敏感内容。工具白名单不能替代目标资源权限。发现真实密钥时隔离输出并触发撤销，不把命中原文写入审计。高敏任务在无公网执行环境运行，只允许审查后导出。

#### S07 · Node、构建发布、存储 · 数据及供应链

- 按租户、用户和信任等级隔离可写缓存、数据卷、快照和插件目录。禁止不可信任务写入受信发布缓存。构建与签名分机分身份，固定依赖和镜像摘要，验证来源、签名与版本准入，保留撤销和停止分发能力。
- 创建、恢复、导出、删除均校验所有权和当前授权。离职后撤权并按保留政策封存，禁止新员工继承旧卷。恢复时重建身份，不恢复旧令牌。宿主复用前验证数据清除。

#### S08 · 运维、监控、安全 · 发现与止损

- 把租户、用户、任务、节点、工作区、工具、云会话、审批和请求编号关联到节点外只追加日志。记录拒绝原因和资源标识，不记录正文、密钥、完整环境或代理认证头。启用跨账号 CloudTrail，按资源开启必要的数据事件，核对留存和读取权限。[CloudTrail 数据事件](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/logging-data-events-with-cloudtrail.html)（待真实 AWS 跨账号 CloudTrail 环境验收）
- 对跨租户拒绝、异常角色切换、越界网络、密钥批量使用、镜像漂移和审批异常告警。分别提供冻结单个任务、用户、节点和企业的开关。控制端故障时禁止新授权，已有租约到期停止。
- 发生疑似失陷时，先从节点外隔离网络并停调度，阻断代理和现存云会话权限，保全脱敏证据，按影响范围撤销和轮换。验证旧身份实际失效后，从可信镜像重建节点、重发身份，复测后再恢复。记录首次发现、隔离、撤权生效和恢复时间。

### 云端 P0 · 产品闭环

| 编号 | 负责人模块 | 目标行为 |
| --- | --- | --- |
| F01 | Console、Control | 保留现有菜单。资源池展示宿主机、可分配量、健康、最后心跳和实例数。新增、预检、接入进度、失败重试、停止调度、移除。按稳定节点 ID 关联，重名不会串数据。仍有实例时禁止直接移除 |
| F02 | Console、Control | 开发主机按成员展示 Runtime、镜像、所属宿主机、规格、状态和最近活动。管理员创建与员工申请共用同一授权、配额及预留逻辑。区分已批准、等待容量、创建中、就绪和失败，双击或并发申请只生成一个实例 |
| F03 | Control、Node | 支持自动调度和指定合规节点，指定失败不得擅自换机。启动、休眠、重启、回收均有审计和结果回读。活跃任务保护，危险操作二次确认。验证同一用户复用、休眠后唤醒、持久数据保留和离职撤权 |
| F04 | Control、部署 | 走通真实测试机 SSH 接入至工作台使用。重复安装、主机重启、断网和重试后实例唯一。暂不支持自动迁移，停止调度与清空主机分开显示 |
| F05 | Client、Control、Node | 一键继续开发，唤醒已分配的开发机，恢复已授权的工作区。无分配时提供申请入口。 |

<a id="持久化验收"></a>

### 云端成员数据盘与程序持久化 · P0

**用户预期**　下次登录后原项目、未提交的修改、个人安装的工具和仍获授权的 Codex Skill 都能直接使用。注销只结束连接，休眠释放进程和内存。已保存的文件必须保留，后台进程、终端内存状态和未保存的编辑器缓冲区不在承诺范围内。

**当前差距**　[Node 挂载](../praxis-node/src/docker/plans.rs#L190)将 workspaces、home、runtime 放入同一所有者卷。[卷初始化](../praxis-node/src/docker/isolation.rs#L126)已能在本机状态库保留归属记录时拒绝重建丢失的卷。跨主机或本机状态库丢失后的卷身份核验仍待验证。[当前快照计划](../praxis-node/src/docker/plans.rs#L522)包含 workspaces 和 home，成员 XFS 的备份与恢复还需接入。[Skill 目录](../praxis-code/crates/goose/src/skills/mod.rs#L44)与 [Codex 官方目录](https://developers.openai.com/codex/skills/)均包含用户和项目作用域。但[受管命令沙箱](../praxis-code/deploy/runtime/codex-requirements.toml#L18)禁止直接访问 /home/praxis，且[受管 CODEX_HOME](../praxis-code/crates/goose/src/acp/coding_agent_authentication.rs#L21)位于临时目录。Codex 个人和项目 Skill 已在[替换容器测试](evidence/runtime/20261217-codex-skills.txt)中重新发现，仍需工作台登录、调用与撤销验收。

- D01 · Control、Node：为企业和成员分配独立、稳定的数据卷 ID。容器、Runtime ID、镜像、节点变化不改变数据归属。首次创建与重新挂载分开处理。重建前校验租户、用户、卷标识及写租约，旧实例失去写权限后再接管。老用户缺卷时停止启动并提供恢复入口，禁止创建空盘掩盖丢失。释放计算与永久删盘是两次独立操作。
- D02 · 部署：本地开发可用持久卷。云上按平台选择独立数据卷。AWS 示例中，优先每人一块加密 EBS 数据盘，独立于系统盘，明确关闭随实例删除。由受限存储服务负责挂载并核对实例归属、可用区和卷身份，开发机不获得云凭据或裸设备。正常重登与原机唤醒复用已挂载卷。同一可用区换机先隔离旧写入者再挂载，不同区从已验证的快照恢复。验证实例挂盘数量上限及磁盘配额。[EBS 挂载](https://docs.aws.amazon.com/ebs/latest/userguide/ebs-attaching-volume.html) · [终止保留](https://docs.aws.amazon.com/EC2/latest/UserGuide/preserving-volumes-on-termination.html) · [快照恢复](https://docs.aws.amazon.com/ebs/latest/userguide/ebs-restoring-volume.html)
- D03 · Code、插件：个人 Skill 安装到受控的用户级 .agents/skills，项目 Skill 在相应工作区的 .agents/skills，禁止项目自动提升为全局。由可信安装服务受理、审核、记录来源版本和摘要，再通过受限目录或受管加载接口提供给 Codex。启动或重载时核对授权和完整性，撤销或篡改后禁用。保留 HOME 默认拒绝，禁止整体持久化 CODEX_HOME、XDG 临时状态和认证令牌。
- D04 · Code、Node：个人 CLI 与依赖走受控安装前缀，保存用户程序文件、版本清单、锁文件及允许持久化的设置。通过受管启动器暴露允许的命令，不能覆盖平台程序。系统软件进入版本化镜像。镜像或架构改变时按清单重建不兼容的原生依赖，明确提示失败。用户持久化内容不得被宿主机或高权限服务执行。
- D05 · 存储：加密备份同时覆盖工作区、个人程序、Skill 与必要状态。做一致性检查、恢复演练和保留策略，排除临时认证材料。明确快照时间点与可能丢失的最近变更，不能将挂盘等同于备份。

### 云端 P1 与 P2

- **P1** 升配申请、容量预留、执行、回读与失败恢复闭环。按需启动遵循 R01–R05，审批、调度、运行时及计费规格保持一致，禁止超分。
- **P2** 跨主机迁移另立方案，要求源端停止写入、目标端验证卷与所有权、切换租约、失败回滚。不得跨企业搬迁。
