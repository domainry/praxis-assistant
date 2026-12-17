# Praxis 开发环境测试与验收

[返回开发清单](PRAXIS_RUNTIME_TODO.md) · 2026-12-17

只勾有实际运行记录的测试范围。未勾选表示尚无完整通过证据，可能已有部分用例通过。开发进度单独记录，云端结果不抵扣个人机器测试。

## 2026-12-17 委托链路复核

[Control 测试输出](evidence/runtime/20261217-control-delegation-review.txt)记录两个包的 6 个独立测试。复跑目录为 praxis-control/backend。

```sh
GOWORK=off go test ./internal/domain/runtimecontrol ./internal/httpapi/runtimecontrol -run 'Test(Delegated|Delegation|PersonalDevice|PoolLifecycle|ExecutionPlacement)' -count=1 -v
```

| 已通过的分项 | 证据边界 |
| --- | --- |
| [委托领域测试](../praxis-control/backend/internal/domain/runtimecontrol/delegated_coding_job_test.go) | 在内存中操作任务和策略，测试名称中的 J01ToJ09 不代表各服务联通。 |
| [委托 HTTP 测试](../praxis-control/backend/internal/httpapi/runtimecontrol/delegated_jobs_test.go) | 测试请求模拟领取和完成，覆盖长轮询唤醒、错误租约代次拒绝、正确代次回报。未启动真实 Code、CLI 或云端工作区。 |
| 个人设备授权领域及 HTTP 测试、工作区委托复核、资源池生命周期策略测试 | 覆盖各自的授权或策略逻辑。没有跑通位置选择、消息审批、后台进程、跨机恢复或资源池生产补偿。 |

本次未重跑下方历史实机记录。AT00 和 JT01–JT10 仍待验收。优先复核同企业不同成员、项目列表为空、同名目录、错误领取设备写回、失效授权和未获审批的任务。逐次核对实际执行次数和终态，尤其检查工作树冲突、CLI 异常退出和完成回执丢失后能否恢复。

## 个人机器测试

### AT00 · Client 经本机 Code 完成第一个 Codex 任务

对应[目标架构与源码差距](PRAXIS_RUNTIME_TODO.md#架构)。使用能登录企业平台、有本机开发权限但没有云端开发机和云端工作区的账号。电脑预装原生 Codex CLI，不安装 Praxis Node、Praxis Control、容器引擎和额外协议组件。使用临时测试项目、合成数据及测试身份。

| 步骤 | 用户操作 | 必须留存的证据 |
| --- | --- | --- |
| 初始化 | 登录 Client，打开项目，确认自动定位到本机，连续点击两次初始化 | 只有一个真实的 Code 服务响应。记录进程、版本和耗时。平台没有新增资源池节点、云端实例或容量预留。 |
| 选择项目 | 授权临时目录并选择 Codex | Client 显示 Code 确认的可用状态。记录实际 CLI 路径与版本，核对未重复安装或改写用户配置。 |
| 完成任务 | 在 Client 发出“创建 hello.txt 并写入 hello” | 在同一任务下关联 Client 会话、授权结果、Code 调用记录、实际 Codex 进程和文件内容。原会话显示正确的 Diff 和完成状态。 |
| 检查故障 | 停止 Code 并阻止其恢复，再发一条写文件任务 | Client 明确提示服务不可用。没有绕过 Code 启动 CLI、写文件或转到云端。恢复后不自动重放。 |
| 检查撤权 | 保持 Code 在线，撤销项目授权后重新发起任务 | Code 拒绝执行，文件不变，企业审计可追踪。不能仅根据按钮隐藏判定通过。 |

- [ ] AT00 · 完整流程通过。按系统记录真实进程、脱敏任务编号、授权结果和文件差异。仅检查进程存活、直接运行 CLI、模拟响应或云端容器成功均不能替代本项。
- [x] [macOS Apple Silicon 本机 Code 实测基线](evidence/runtime/20261217-macos-local-code-verify.txt) · 启动真实 `goose local-serve`（v1.62.0 dev，macOS `aarch64`，无容器引擎，5 轮基准）：启动到 `/health` 200 中位数 **598.9 ms**（常规 565–601 ms，新编译首次 dyld 校验 3.97s，目标 ≤ 3,000 ms）；首次 CLI 探测中位数 **78.4 ms**（P95 **430.5 ms**，目标 ≤ 2,000 ms），缓存热探测中位数 **2.6 ms**（P95 **2.9 ms**）；自动识别 `nvm` 中的 `codex-cli 0.146.0`（`ready`）与 `claude`（`discovered`，零弹窗）；未鉴权 `/health` 返回 401；项目静态识别、MCP 凭据脱敏拦截、拒绝项目内同名木马（400）、在线撤销项目授权后任务返回 403、`/v1/local/shutdown` 优雅退出（rc=0）全部通过。完整桌面 Client UI + 真实 Codex 写文件回合仍待 AT00 验收。
- [x] [macOS Apple Silicon 跨服务实时联调实测（Live Identity + Edge + Control ⇄ 真实 `goose local-serve`）](evidence/runtime/20261217-macos-live-e2e-verify.txt) · 实测 10 项全通过：1) 真实 Identity 登录 + PKCE 换取 Control 令牌；2) `GET /api/code/v1/execution-placement`；3) 实时签发个人设备授权；4) 真实 `goose local-serve` 启动就绪（780.0 ms）；5) 推送实时授权至本机 Code；6) B08 目录内文件放行（200）、符号链接越界拦截（403）；7) B09c/C03 个人 Skill 与已批准插件放行、未授权插件拦截；8) JT02/JT06 委托任务拒绝 `localPath`（400）、幂等重放返回同 `jobId`、同键异内容返回 409、本机 Code 通过出站 HTTPS 长轮询从实时 Control 拉取并执行隔离模拟 CLI 生成 `hello.txt` 回写 `completed`；9) B09b/C10 双设备接续会话、Control 在线撤权后本机 Code 实时校验 `/grants/verify` 立即拒绝（403）并记录 `task.control_verify: deny` 审计；10) 优雅退出（rc=0）。（注：本实测使用隔离模拟 CLI，真实 Codex 写文件与 Windows/Linux 桌面实测仍按上方 AT00–AT18、JT01–JT10 分别跟踪。）

### 分平台与功能测试

下列均为待验收项。三种系统分别在没有容器引擎的干净用户环境执行 AT00 及 AT04–AT18，逐平台保存系统及 CPU 架构、构建版本、脱敏日志、耗时和失败原因。

- [ ] AT01 · macOS，Apple Silicon 与 Intel，首次安装、登录自启、重启和升级。
- [ ] AT02 · Windows，普通用户、带空格及中文目录、登录任务、进程树退出与升级。
- [ ] AT03 · Linux 桌面，用户服务启动、重启和退出，无需加入容器用户组。
- [ ] AT04 · 一键初始化、重复点击、下载中断、签名错误、磁盘不足、修复及卸载。只有一个本机服务，保留项目和个人数据。
- [ ] AT05 · 检查本机 Praxis Code 服务实际响应。分别覆盖已装 CLI、无 CLI 和 CLI 无法启动。后两种情况不能误报 Agent 就绪，也不能妨碍服务初始化。
- [ ] AT06 · 选择本机项目，运行 Agent 读写、Diff 和终端。拒绝未授权目录、链接越界、其他用户和非本机调用。
- [ ] AT07 · 模型路由撤权、插件禁用、账号切换和设备解绑后，旧令牌和会话失效。
- [ ] AT08 · 重新登录后项目、个人程序及授权 Skill 可用。切换项目后不加载其他项目的 Skill。
- [ ] AT09 · 分别测首次初始化、已安装冷启动、热启动到服务可用、CLI 检测、首条指令响应、空闲内存、CPU 和磁盘增量。按系统和架构报告样本数、中位数及 P95。
- [ ] AT10 · 分别预装 Codex CLI、Claude Code、两者并存及其他已登记 CLI。检查 Client 展示与 Code 返回的可用性一致，区分仅发现与可执行。使用已有 CLI 时不要求用户配置协议组件，不重复下载 CLI。
- [ ] AT11 · 从桌面图标启动，覆盖 PATH 差异、npm、Homebrew、版本管理器、Windows 命令包装器、自定义路径、多版本和升级后路径变化。识别结果去重，用户选择重启后仍生效，项目内同名程序不自动执行。
- [ ] AT12 · 覆盖 Client 经 Code 发起任务、流式输出、审批拒绝、取消、CLI 异常退出和 Code 断开。核验任务归属与进程回收，重试不重复执行。重复初始化或卸载不得改变用户程序、设置和登录文件。

- [ ] AT13 · 已登录用户首次 CLI 检测从 Code 开始扫描到 Client 显示结果，目标 ≤ 2 秒。已初始化后从用户打开本机项目到 Code 首次实际响应，目标 ≤ 3 秒。分平台记录耗时与资源使用，模型首轮响应另计。
- [ ] AT14 · 正常路径手填技术配置 0 项，重复安装 CLI 0 次。修复本机服务、打开最近项目各 1 次点击。覆盖服务停止、CLI 路径变更、缺失及首次联网失败。
- [ ] AT15 · 选择、拖入、克隆、最近项目及重登恢复。检查目录、会话、草稿、分支、项目规则、工具链与任务识别。目录已删除、改名或撤权时禁止错误恢复。
- [ ] AT16 · 企业默认模型路由免填密钥。已发现 Skill 仍需授权，MCP 未确认不启用，项目脚本不自动执行。
- [ ] AT17 · 诊断报告可预览，无密钥、Cookie、私有代码或原始日志正文，不自动上传。
- [ ] AT18 · 两台授权设备接续在线开发机，解绑和撤权后旧设备无法继续读取。

<a id="任务委托测试"></a>

## 其他 Agent 分派编码任务测试

对应[委托架构及 J01–J09](PRAXIS_RUNTIME_TODO.md#任务委托)。使用测试企业、授权成员、产品 Agent、测试 Agent 和临时仓库。各项保存脱敏任务编号、执行尝试、设备或工作区、审批与审计事件、实际进程次数及文件差异。模拟结果和真实 CLI 结果分别记录。当前没有整条委托链通过的证据。

- [ ] JT01 · J01、J04、J06、J08。关闭 Client，产品 Agent 给休眠的云端工作区发任务，立即收到任务编号。确认唤醒后仅运行一次 Codex，生成指定文件，发起者收到摘要和正确的变更引用。
- [ ] JT02 · J05、J06。企业未分配云端环境。个人设备授权后台执行后关闭 Client，确认 Code 仅主动出站，收到任务并调用已有 Codex。重启 Client 可见同一结果。三种桌面系统分别验收。
- [ ] JT03 · B01、C01、J03。新项目有云用云，无云且获准用本机。已绑定项目保持位置。云端查询失败、无权限、设备绑定不明确时不自动转移或复制代码。桌面无需先选模式。
- [ ] JT04 · J02、J05。只有工作区启停权限、未授权后台执行、跨企业、跨成员、错设备或项目、未授权模型及伪造路径均不能启动 CLI。核对拒绝原因和审计。
- [ ] JT05 · J03、J05。电脑离线后提交两项任务。取消一项，重启 Control，设备上线仅执行另一项。另测过期、退出账号和解绑后不补跑。
- [ ] JT06 · J01、J03。重复提交、接单后断线、写入后回执丢失、Code 重启和旧租约迟到。核对同键同内容返回原任务，同键异内容拒绝，结果不明时不重复写入。
- [ ] JT07 · J02、J07。验证操作审批通过、拒绝、超时、参数变更、Agent 自批及等待中撤权。未经批准无操作，运行中取消能回收子进程，结束状态一致。
- [ ] JT08 · J06。交互任务与委托任务同时修改同一项目，已有未提交文件。确认串行执行、冲突可见、用户改动保留且不混入任务交付物。
- [ ] JT09 · J08。中断通知后恢复订阅，结果可补取且不重新执行。测试 Agent 经独立授权才能读取指定交付物，其他会话、密钥、原始日志均不可见。
- [ ] JT10 · J09。产品 Agent 委托编码后再交给测试 Agent，核对父子任务审计。覆盖循环委托、深度与预算耗尽、并发超限和父任务取消，确认停止派生并回传原因。

## 云端开发机测试

现有 17 项分项记录，包含 1 项同机性能基线。以下 3 项实机验证是完整矩阵中的重点场景，不另计为验收组。

### 已有分项证据

- [x] [签名创建与启动](evidence/runtime/20261217-approved-linux-member.txt) · Control 根据审批生成创建、启动命令，Rust Node 验签并启动指定 UID 的 Rootless Podman 测试容器。
- [x] [一次性启动凭据](evidence/runtime/20261217-member-bootstrap.txt) · 成员进程将凭据以 0600 权限交付给 Alpine 测试进程，消费后移除，消息验签公钥只读。
- [x] [公共镜像保护](evidence/runtime/20261217-public-image.txt) · 成员和 Node 无法改写已发布镜像，拒绝同名冲突和被篡改的镜像层。
- [x] [审批规格与调度](evidence/runtime/20261217-upgrade-approval.txt) · SQLite 并发分配最后一份容量时只允许一个申请成功。
- [x] [成员资源限制](evidence/runtime/20261217-dual-members.txt) · Ubuntu 同机两个账号绑定不同逻辑 CPU，回读内存、进程数和禁用交换的限制，轮流压满内存只触发本组 OOM。
- [x] [限额漂移处理](evidence/runtime/20261217-member-limit-alert.txt) · 测试中修改成员 CPU 配额后 Node 停止受影响实例。告警回执丢失后重发并由 Control 确认。
- [x] [个人硬盘限额](evidence/runtime/20261217-approved-linux-member.txt) · XFS 个人空间用尽时拒绝写入，Node 上报满盘和恢复事件，Control 确认。
- [x] [满盘影响范围](evidence/runtime/20261217-dual-members.txt) · 用户 A 满盘只停 A，用户 B 继续写入，双方资源预留都保留。
- [x] [成员网络出口](evidence/runtime/20261217-member-egress.txt) · 代理拒绝错误 UID、未获准的目标和测试中的云元数据地址。
- [x] [中继授权失效](evidence/runtime/20261217-relay-assignment.txt) · Control 按当前心跳核对成员、节点与容器公钥和租约版本，拒绝复用已失效的隧道。
- [x] [工作区控制](evidence/runtime/20261217-live-member-control.txt) · 同机 Linux 下 Control 经 Node 签名轮询核验 Goose 身份并确认已有工作区，拒绝换钥或重新登记后的旧请求回包。
- [x] [消息准入](evidence/runtime/20261217-live-member-control.txt) · Guard 拒绝被拦截的输入，Goose 拒绝缺签、跨租户、跨用户、正文篡改和旧版本重放。
- [x] [重建后恢复](evidence/runtime/20261217-live-member-control.txt) · 同机重建测试容器后，SDK 读回原会话，草稿和个人 CLI 保留，临时文件消失，旧身份和工作区令牌失效。
- [x] [Codex Skill](evidence/runtime/20261217-codex-turn.txt) · 重建后 Codex 发现并使用用户 Skill，项目 Skill 限本工作区。生成使用本地模拟模型。
- [x] [停机升配事务](evidence/runtime/20261217-upgrade-approval.txt) · Control 在同一 SQLite 事务内校验审批、预留增量和下发命令。撤销、并发重试和最后一步写入失败均通过测试。
- [x] [升配状态](evidence/runtime/20261217-upgrade-approval.txt) · 已入队显示调整中。远端就绪且启动回执匹配当前租约、未过期后自动完成。已用模拟心跳和控制台组件验证。
- [x] [本地 Docker Linux 云主机模拟实测](evidence/runtime/20261217-docker-linux-cloud-sim.txt) · 在 `alpine:3.23 --privileged`（Linux 7.0.14 aarch64，无 Docker Engine，预装 `openssh-server` + `podman 5.7.0` + `crun 1.28`）对接在线 `praxis-v014-control-1` 跑通 5 项实测：1) PKCE 获取 Control 令牌；2) 真实 `ssh-keyscan` 指纹固定 + 临时 Ed25519 SSH 探测 + Control `/pool/ssh-onboarding` 凭据归零；3) 双成员独立 UID（20001/20002）+ 10 MB 内核硬配额满盘 `ENOSPC`、互不干扰、跨账号 `0700` 拒读与清理恢复；4) 无 Docker 引擎的 `podman`/`crun` 环境核验；5) 在线 Control 7 平台多云配置、升配预留/重复 409/失败补偿 200、清理审计、告警去重与单次恢复、跨机迁移（跨租户 403 / 失败回滚 409 / 正常切换 200）全部通过。（注：本实测为本地 Linux 容器模拟，公有云真实账号侧 `S01–S08`/`D01–D05` 及物理机 XFS 仍按下方矩阵单独验收。）

### 拉起时间与性能

- [x] [同机容器基线](evidence/runtime/20261217-member-benchmark.txt) · 在 Ubuntu ARM64、已缓存 Alpine 镜像、1 vCPU、256 MiB、128 进程上跑通 5 轮创建与重建。用 [采样脚本](../praxis-identity/scripts/benchmark-member.py) 复测时，按容器脚本设置环境变量，启用 Control、Guard 和 Codex，运行 `python3 scripts/benchmark-member.py --rounds 5`。

| 采样区间 | 次数 | 中位数 | 最小至最大 |
| --- | ---: | ---: | ---: |
| 调用 Podman 到新工作区执行命令 | 5 | 693 ms | 550–1,014 ms |
| 同机复用个人目录，调用 Podman 到重建后执行命令 | 5 | 623 ms | 592–869 ms |
| 启动 Node 测试隧道到 SDK 首次读回会话 | 5 | 52 ms | 42–72 ms |
| 隧道已建立，顺序读取会话 | 100 | 13 ms | 12–100 ms |

会话读取 P95 为 16 ms，最大值 100 ms，长尾原因待查。创建时累计 CPU 时间中位数 133 ms，重建为 151 ms。创建探针的容器内存读数为 6.2–77.2 MiB，受缓存和采样时机影响，不能据此估算整机可容纳人数。

启动计时包含限额回读、凭据交付、身份校验和工作区读取，以 `podman exec` 进入可写工作区为终点。未计入工作台、排队、拉镜像和挂载云盘。同机重建不等同于休眠唤醒。T12 的端到端 P95、并发吞吐和整机开销仍待验收。

### 尚需实机验证

- [ ] T21 · 停机升配。在 Linux 资源池执行签名创建、停机、扩容、重新启动和心跳确认。回读父级与容器的实际 CPU 和内存，检查旧租约拒绝、失败恢复、原工作区与 Skill 保留。
- [ ] T19 · 满盘自助清理。使用成员专属执行器完成预览、清理和解锁，核对用户文件不受影响，操作无法跨成员。
- [ ] T05、T11 · 多云按平台分别记录挂载、断开、撤权、跨区恢复和云身份隔离。保存云侧证据，不能用本地 XFS 代替。

### 完整验收矩阵

T01–T21 逐组验收。上方分项只覆盖部分场景，整组完成后再勾选。

仅用隔离测试账号、合成数据和无权访问生产的测试身份。准备企业 A 的两位成员、企业 B 的一位成员、分别归属的节点、测试密钥、角色和仓库。每条先跑合法对照，再跑拒绝用例。授权拒绝必须能在执行端或云侧确认，超时、页面按钮消失、未配置目标均不算通过。

| 整组通过 | 编号 | 验收场景 | 预期和证据 |
| --- | --- | --- | --- |
| [ ] | T01 · S01 | 正常分配，空目录、错企业、重复登记、已撤销节点、旧命令、并发预留 | 仅合法节点收到一条有效创建指令。节点或租户变更后旧工作区不能唤醒 |
| [ ] | T02 · S02 | 合法接入，指纹变化、越界管理地址、登记票据重用、安装失败 | 异常接入终止。审计、队列、临时文件和页面回读均无凭据残留 |
| [ ] | T03 · S03 | 宿主机放置无权限标记，检查个人卷、同企业他人卷、宿主身份文件、管理套接字和设备 | 仅本人卷与允许的公开信任材料可读，配置漂移时拒绝启动或隔离 |
| [ ] | T04 · S03 | 测试出口允许站点、模拟元数据及凭据端点、内网和跨桥目标，覆盖双栈、解析变化、重定向、代理中断、宿主重启 | 允许项成功，其余拒绝且无凭据返回。记录规则命中与代理决策。另核验测试 EC2 的真实 IMDS 配置 |
| [ ] | T05 · S04 | 在独立 AWS 测试账号验证允许动作、无标签、错误租户、错误角色、传递角色、修改标签、跨账号信任和其他 KMS Key | 只有预期角色可对指定资源执行指定操作。保存脱敏云事件、策略版本和拒绝结果，策略模拟单独使用不算通过 |
| [ ] | T06 · S05 | A 用户使用本人有效票据，请求同企业其他人和 B 的工作区、模型路由、Git、插件、密钥、备份与 Relay | 无权请求在服务端被拒绝，未发生下游用密。切换租户和复用缓存后重复验证 |
| [ ] | T07 · S06 | 合成 Issue、MCP 输出或测试依赖提出越权写入或外发，审批过期、目标变更、重复提交 | 私有标记未出现在外部接收端，未经确认无副作用，已批准的精确动作仅执行一次 |
| [ ] | T08 · S07 | 低信任任务缓存、离职重分配、跨租户恢复、禁用旧镜像 | 受信任务不读取低信任缓存，旧卷和旧会话不可继承，拒绝无权恢复 |
| [ ] | T09 · S08 | 模拟节点失联、代理凭据泄露和旧令牌轮换 | 从节点外能冻结、追溯和撤权。复验旧令牌失败、合法新令牌成功、其他租户不受影响 |
| [ ] | T10 · F01–F05 | 申请、审批、分配、实际进入、空闲休眠、一键继续开发并恢复工作区、回收 | 管理页、个人页、Control 和 Node 状态一致。活跃任务不被误停，回收后个人授权失效 |
| [ ] | T11 · D01–D05 | 在受管 Codex 中安装无害个人 Skill、项目 Skill 和带版本的 CLI，写入未提交文件。依次验证重新登录、停机唤醒、容器替换、同区换机和快照恢复 | 新会话能发现并实际调用个人 Skill，跨项目可用。项目 Skill 仅在对应项目可用。CLI 版本和文件摘要符合恢复点。其他用户看不到，撤销后不能调用，旧认证未恢复。缺盘时不进入空环境 |
| [ ] | T12 · L01–L06 | 同一 Linux 主机、相同镜像、配额和安全策略，对比空载、100 个已登记账号无活跃实例、1 台、10 台、目标峰值并发和全部休眠 | 新节点无 Docker 服务、无常驻 Podman API 服务、无节点 PostgreSQL 依赖。计入 Node、容器监控进程、网络辅助进程和代理，比较整机与分项内存，记录每增加一个活跃用户的内存增量及相同负载下与 Docker 的差值。空载与休眠后常驻开销须低于基线。镜像已缓存、容量充足时目标 P95 唤醒 ≤3 秒、创建 ≤5 秒，记录样本数、失败率与恢复结果 |
| [ ] | T13 · I01–I03 | 同一节点两个不同 UID 使用同一批准镜像，并发冷启动、断网复用、个人清理、升级、撤销和重启 | 兼容环境下公共层只拉取并保存一份。记录网络下载字节、实际磁盘分配增量与命中率。两人均不能修改公共层、覆盖受信镜像或访问对方私有层。清理和升级不影响其他人。单独验证不兼容时安全回退，不计作共享成功 |
| [ ] | T14 · M01–M04 | 多挂载点、同盘多目录、独立个人盘满、CPU 与内存压力、采集失联和恢复 | 可用量与系统及配额对照一致，共享盘不重复统计。告警和调度范围正确，指标过期不显示为零负载，其他租户数据不可见 |
| [ ] | T15 · G01–G04 | 缩短测试周期，构造过期临时文件、无引用层、共享层及休眠实例。并发触发定时、手动和压力清理，中途重启 | 单任务运行，重复执行安全，复测释放空间。唤醒后文件摘要、CLI 和 Skills 正常，其他用户与回滚镜像未受影响 |
| [ ] | T16 · M03、G02–G04 | 分别模拟字节和 inode 水位越线、没有可删对象、引用信息失效和清理失败 | 按水位告警、停调度和恢复。无合规对象时释放量为零，不误删数据。未满足恢复条件前不放行，手动停调度保持有效 |
| [ ] | T17 · G05、G08 | 受管 Codex 运行长任务，同时准备已结束任务、超龄日志、超限分片、待上传事件和会话恢复数据 | 正确轮转，过期分片已清，活跃任务不中断，重登后能恢复会话并调用 Skill。审计与待上传数据完好。无文件日志时报告无候选，临时盘释放不计作持久盘收益 |
| [ ] | T18 · G06–G08 | 受管构建和同名手写目录并存，含运行中的开发服务器、已修改产物、发布包、离线依赖和跨用户链接。模拟扫描后重新编译和清理中断 | 仅已确认可重建的闲置产物被回收，重建通过。其余跳过且原因可查。个人 CLI、依赖和其他用户文件完整。重复清理不误删新产物 |
| [ ] | T19 · Q01–Q04 | 同节点 A、B 两人。A 跨项目并发写到预警、满额及 inode 耗尽，模拟断网、重启、旧会话和停机后清理 | 超额写入失败，A 现有任务暂停且无法重连或另建绕过，B 正常。告警去重且可追溯。A 无需启动开发机就能清理，达到恢复条件后可启动，恢复通知只发一次 |
| [ ] | T20 · Q03–Q05 | 个人套餐用满、批量告警、扩容取消、支付回调重放、扩盘失败和重复创建卷 | 未确认不收费不扩容，同一订单只处理一次。未实际扩容不虚增可用量，清理后可免费恢复。个人通知互不可见，平台告警聚合 |
| [ ] | T21 · R01–R05 | 两名用户并发跑多进程任务，分别压满 CPU、内存和磁盘，覆盖重启、休眠唤醒、限额缺失与并发升配 | 回读实际 CPU 集合与周期额度、内存上限、交换限制和磁盘配额。验证限速、组内 OOM、拒写和告警，不得挤占另一人的预留。记录峰值和短暂偏差。缺失限制拒绝运行，容量不足不分配 |

**发布规则** 企业资源池上线前必须通过 S01–S08 和 T01–T09。L01–L06、I01–I03、M01–M04、R01–R05、Q01–Q05、G01–G08、F01–F05、D01–D05 与 T10–T21 是产品交付条件。每种云和私有部署独立验收，未经实测的平台标记为未验证。每项附负责人、构建版本、测试环境、脱敏请求编号、预期与实际结果、证据路径及复核人。

## 2026-12-17 分项验证记录

以下为分项实测的原始范围及当时的缺口，当前开发进度以[开发清单](PRAXIS_RUNTIME_TODO.md)为准。

| 环节 | 证据 | 尚缺的环节 |
| --- | --- | --- |
| 资源池登记与审批 | [Control SQLite 测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_capacity_test.go)覆盖企业归属、模拟心跳、并发抢占、休眠保留、暂停和恢复。两笔审批同时争抢最后一份容量，只有一笔提交 | 工作台申请到个人开发机实际就绪 |
| 节点身份 | [签发与验签](../praxis-control/backend/internal/composition/noderegistry/pool_test.go)验证节点 ID、公钥和时间窗口。首次登记凭据仅覆盖签发分钟及随后 14 个 UTC 分钟。实测 Ubuntu 重启后 Node 签名公钥不变 | SSH 主机指纹核验、签名包分发、安装批次核验 |
| 节点注册、心跳和移除 | [跨语言测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pool_wire_test.go)通过本地 HTTP 对接 Rust Node 和 Go Control。SQLite 保存公钥与首条心跳，管理端查询显示在线。Node 校验 Control 回签，重复心跳返回 401。暂停并移除后，仍在有效期内的登记凭据重试返回 401 | 测试使用临时身份和模拟的 OpenStack 区域标签，未启动完整 Node 服务，未验证真实云环境和运行时分配 |
| 账号与配额 | [主机预置工具](../praxis-node/deploy/provision-member.py)在独立测试机创建两个无登录账号，分离 UID、GID、subuid、subgid、XFS 项目和 systemd 用户切片。重复执行复用原绑定，拒绝重复分配 CPU 和未批准改配 | 还需验证创建中断后的补偿、停机升配及账号回收 |
| 审批与指令下发 | [Control 与 Rust 联调](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pool_wire_test.go)覆盖申请、审批、缺硬配额时保留申请、补足能力后重试、下发创建和启动。Rust 核验签名、归属和规格为 4 核、8 GiB、100 GiB、2048 个进程 | 主机可用容量为测试数据，身份签发和 Relay 使用测试替身，未在该规格下启动容器 |
| 审批规格锁定 | [申请](../praxis-control/backend/internal/domain/runtimecontrol/projects.go)保存进程数上限，[分配](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_cloud.go)校验当前规格及事务实际写入值。测试覆盖审批后调高同名套餐上限、分配时替换上限均被拒。[控制台](../praxis-console/frontend/src/pages/ProjectHosts.tsx)显示申请与实际配置的上限 | 仍需正式工作台和升级流程回归 |
| R01、R02 · 停机升配 | [申请](../praxis-control/backend/internal/domain/runtimecontrol/projects.go)绑定原规格摘要、执行配置、磁盘及进程上限。[Control](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_cloud.go)在同一事务内重查审批、校验节点和增量容量、更新规格与租约版本、写入命令和调整中状态。远端实例须就绪且启动回执符合当前租约和时效才自动完成。取消手工完成入口。[控制台](../praxis-console/frontend/src/pages/WorkEnvironments.tsx)区分待审批、已批准、调整中。[SQLite 测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_capacity_test.go)验证撤销、争抢、回滚及旧回执拒绝。[测试记录](evidence/runtime/20261217-upgrade-approval.txt) | 仅支持申请增加 CPU 和内存。测试使用模拟心跳，回执不包含内核限额读数。尚需实测 Node 变更成员 CPU 集合及父级限额、实际启动回读、执行失败后的补偿和计费核对。已提交后若没有就绪回执，申请保持调整中，不重复下发 |
| 审批到成员容器 | [联调](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pool_wire_test.go)通过 SQLite 提交申请和审批，按 Ubuntu 实测资源选址并签发命令。[Node](../praxis-node/src/control/approved_member_test.rs)验签后执行创建、启动。实际成员 UID 1008，逻辑 CPU 4，内存 1 GiB，进程上限 128，磁盘 64 MiB。[记录](evidence/runtime/20261217-approved-linux-member.txt)包含满盘拒写、巡检停机、回执丢失重发、恢复后保持停止。Control 收到停止心跳，待执行队列为空。鉴权拒绝日志来自心跳重放测试 | 仅限一次性测试机。使用固定成员与实例标识、测试策略、临时签名、公用 Alpine 镜像和回环 HTTP。通过 CPU 亲和性隔开其他测试成员。身份签发与会话能力模拟，生产节点仍仅监控。未验证真实 Agent 登录及网络 |
| 一次性启动凭据 | [Node](../praxis-node/src/member_gate.rs)把审批命令中的身份摘要绑定到启动许可。[成员进程](../praxis-node/deploy/member-worker.py)核对身份后通过标准输入交付凭据。Ubuntu [联调记录](evidence/runtime/20261217-member-bootstrap.txt)验证身份替换被拒、临时文件权限 0600、读取后删除、重复启动不重发及无人读取超时停机 | Alpine 测试脚本模拟 Goose 读取。回执只说明文件交付完成，不能证明身份兑换成功，不能据此上报 Ready |
| 消息验签公钥 | [安装脚本](../praxis-node/deploy/install-member-gate.sh)从标准输入单独接收公钥包，校验字段、密钥编码和摘要。成员进程只读挂载文件并在启动时比对摘要。[Ubuntu 测试](evidence/runtime/20261217-member-bootstrap.txt)覆盖额外私钥字段被拒和容器内公钥只读 | 仍需在正式容器验证挂载、消息验签和换钥流程 |
| S05 · 开发机重建与中继授权 | [Control 心跳](../praxis-control/backend/internal/handlers/runtimecontrol/node_heartbeat.go)保留已核验的运行公钥指纹。[中继协调器](../praxis-control/backend/internal/composition/relayconnections/coordinator.go)仅向本次就绪的开发机下发匹配的隧道，复用前核对节点与运行公钥、租约版本、成员、执行配置和授权版本。[工作区请求](../praxis-control/backend/internal/composition/runtimeconnections/member.go)在发送和回包前核对运行公钥。11 个中继场景、4 个包的竞态检测及 Linux 容器重建联调通过。[实测记录](evidence/runtime/20261217-relay-assignment.txt) | 换钥、空心跳和签发期间失效由 [Control 测试](../praxis-control/backend/internal/composition/relayconnections/coordinator_test.go)模拟。仍要验证正式节点换钥、跨机长连接撤销和多副本并发，S05 与 T06 不勾选 |
| 真实容器的身份核验与工作区确认 | [Control 联调](../praxis-control/backend/internal/composition/relayconnections/member_wire_test.go)通过连接注册表校验并登记成员连接。[Node](../praxis-node/src/control/member_exchange.rs)主动发起带签名的 HTTPS 轮询，校验 Control 签名后向重建的 Goose 请求身份，使用独立控制凭据确认已有工作区，再完成 Identity 签票、SDK 读回会话和 Guard 消息准入。[回包校验](../praxis-control/backend/internal/composition/runtimeconnections/member.go)要求节点公钥及登记时间与派发时一致。[记录](evidence/runtime/20261217-live-member-control.txt) | 同机 Linux 联调。初始工作区由容器测试创建。登记目录、心跳连接数据、服务授权和模型路由由测试提供。尚未由正式 Node 完成注册、启动、心跳和跨机中继 |
| Control 与 Identity 联调 | [容器脚本](../praxis-identity/scripts/test-member-container.sh)设置 PRAXIS_CONTROL_RELAY_TEST 后，[Control](../praxis-control/backend/internal/composition/relayconnections/member_wire_test.go)以服务身份向 [Identity](../praxis-identity/backend/internal/runtimebindings/runtimeidentity/control_relay_test.go)申请节点和客户端票据。真实 Relay 验签，SDK 经 Node 读回重建后的会话，拒绝其他成员访问。连续三次通过。[记录](evidence/runtime/20261217-control-relay-container.txt) | 该轮测试注入节点登记、已核验的运行信息及服务授权，使用回环 HTTP、WebSocket 和测试管道。尚未覆盖生产心跳下发、跨机 WSS 和正式镜像 |
| 消息与成员身份 | [Guard 测试入口](../praxis-llm-guard/crates/praxis-llm-guard/src/service/tests.rs)使用 SQLite、实际 Service.evaluate 和临时签名密钥，验证未获准的输入拿不到凭证。[Linux 容器测试](../praxis-identity/scripts/test-member-container.sh)设置 PRAXIS_GUARD_TEST 后，由 [SDK](../praxis-sdk/member_wire_test.go)经加密 Relay、Node 向重建的 Goose 容器提交消息。连续三次验证缺签、跨租户、跨用户、正文不符不推进会话版本，合法请求返回预期运行编号且版本递增，旧签名被拒。[实测记录](evidence/runtime/20261217-guard-container.txt) | Guard 在测试进程内直接评估，该次测试由测试程序签发 Relay 通行票，容器使用 Alpine 和实际 Goose 二进制。未覆盖工作台经正式 Control、Guard HTTP 和正式镜像提交并完成模型生成。Codex Skill 的独立测试使用模拟模型接口 |
| 成员 HTTPS 出口 | [Goose](../praxis-code/crates/goose/src/runtime/member_egress.rs)在容器内监听回环地址，转交个人 Unix 套接字。[Node](../praxis-node/src/egress/member.rs)按宿主 UID 及租约限制 CONNECT，复用域名、端口、解析地址和流量限制。[Ubuntu 联调](evidence/runtime/20261217-member-egress.txt)两次通过 example.com 的 TLS 证书验证，非白名单域名及元数据 IP 被拒。独立测试核对 UID 不匹配、缩短租约后断开现有连接并拒绝新连接。Podman 4.9 在独立 tmpfs 上使用 U 选项，私有状态目录属 10001，权限 0700 | 测试机 DNS 报连接被拒，联调期间从宿主机解析 example.com 并临时写入测试机 hosts，结束后已移除。Alpine 探针使用实际 Goose 转发模块，尚未执行完整 Goose 登录。未验收 DNS 变化、双栈、重定向、代理中断、真实云环境和平台身份服务。CONNECT 仅限制隧道目标，不检查加密内容 |
| 资源池会话与心跳 | [Goose 反向连接](../praxis-code/crates/goose/src/runtime/member_ingress.rs)连到 [Node 个人套接字](../praxis-node/src/egress/ingress.rs)，每条连接验证宿主 UID 和一次性随机挑战。新进程启动时更新密钥。[成员心跳](../praxis-node/src/docker/member_session.rs)核对租约、实际容器 ID、启动时间和隔离网络命名空间摘要，使用活动令牌读取身份和活动。[Ubuntu 联调](evidence/runtime/20261217-member-ingress.txt)两轮拒绝同 UID 错误证明，读到模拟身份、活动及指标，探针断开后拒绝旧端点。只有启动文件回执时仍为 Starting | [测试程序](../praxis-node/tests/fixtures/member-session.rs)在 Alpine 内运行实际 Goose 通道代码，用测试 HTTP 响应模拟应用。测试中的 Ready 仅证明本机通道和回执逻辑。未验收正式身份兑换、Control 对真实身份的核验、跨机 Relay 和工作台重登。Goose CLI 通过本机编译检查，未运行完整 Linux 发行镜像 |
| 成员身份签发和续期 | [Goose](../praxis-code/crates/goose/src/runtime/identity_wire.rs) 经本机代理桥访问 [Identity 的真实 HTTP 路由、签名和 SQLite 存储](../praxis-identity/backend/internal/runtimebindings/runtimeidentity/goose_wire_test.go)。租约摘要按 32 字节无填充 Base64URL 校验，覆盖首字符为 `-` 或 `_` 的情况。验证一次性凭据兑换、DPoP 续期、模型授权、Git 拒绝、跨租户核验拒绝和撤销失效。[复跑脚本](../praxis-identity/scripts/test-goose-member-wire.sh) · [结果](evidence/runtime/20261217-member-identity.txt) | 使用测试 CA、限定目的地的本机 CONNECT 代理和固定授权数据。尚未在 Linux 发行容器内串联 Node 出口、Control 实际心跳核验、Relay 和工作台。 |
| Relay 工作区权限 | [客户端](../praxis-client/packages/core/src/relay.ts)与 [SDK](../praxis-sdk/runtime_http.go)把工作区凭据放入加密请求。[Node](../praxis-node/src/relay.rs)在 Control 心跳响应验签后按租户、用户、节点和授权版本匹配凭据，核对工作区后仅转发该工作区令牌。身份密钥或租约版本切换时终止旧隧道。[Goose](../praxis-code/crates/goose/src/acp/transport/auth.rs)复核签名、到期时间、路径和操作，目录批量请求逐项验权。[测试结果](evidence/runtime/20261217-workspace-relay.txt) | Node 用本机 HTTP 接收端验证加密请求转发，客户端、SDK 和 Goose 分别测试。未覆盖正式 Relay、跨机连接、完整撤权时序及 T06 全部场景。 |
| SDK 与真实 Relay | [SDK](../praxis-sdk/relay_proof.go)为每个客户端生成独立签名密钥，将公钥指纹交给工作区凭据提供方，按 Control 下发的完整路由地址逐次签署请求。[复现脚本](../praxis-sdk/scripts/test-member-relay.sh)启动 Rust Relay 和 [Node 隧道](../praxis-node/src/relay.rs)，验证加密收发、错误密钥与跨工作区路径拒绝。[记录](evidence/runtime/20261217-member-admission-relay.txt) | 本机 HTTP 与 WebSocket，使用临时票据签发者、预置心跳授权和模拟 Runtime。仍需验证正式凭据提供方绑定指纹、Control 签发、跨机 WSS、Goose 和工作台 |
| 资源池身份服务配置 | [Console](../praxis-console/frontend/src/pages/ProjectHosts.tsx) 下载脚本在提权前执行域名预检。[安装器](../praxis-node/deploy/install.sh)为资源池配置内置代理，去掉独立代理镜像参数。[Node](../praxis-node/src/docker/config.rs)自动允许身份域名，启动时严格核对 HTTPS、域名、443 端口及兑换路径。其他允许访问的站点不能接收启动凭据。[Ubuntu 测试](evidence/runtime/20261217-pool-identity.txt)通过 CLI 预检、审批下发、配额触顶和停机回报 | 预检仅验证配置。审批测试模拟会话能力及凭据接收，未验证实际部署的 DNS、证书、正式服务和完整安装流程。内网地址仍默认拒绝 |
| Codex 个人与项目 Skill | [受管子进程](../praxis-code/crates/goose/src/acp/provider.rs)清空继承环境后固定成员 HOME，CODEX_HOME 保留在临时盘。[插件服务](../praxis-code/crates/goose/src/runtime_plugins.rs)生成配置时比对已登记 Skill 的内容摘要。[Ubuntu 验证](evidence/runtime/20261217-codex-skills.txt)通过 Goose 控制接口安装，替换容器后由 Codex 0.172.0 的 skills/list 确认个人 Skill 在两个目录均启用，项目 Skill 仅在所属目录出现。[容器替换后连续三次验证](evidence/runtime/20261217-codex-turn.txt)中，显式调用个人 Skill 后，本地模拟模型接口收到 Skill 正文，SDK 经 Relay 和 Node 读回原会话。文件改动后重新核对并启动 Codex，返回禁用。普通工作区令牌不能调用插件管理接口 | [测试](../praxis-identity/backend/internal/runtimebindings/runtimeidentity/goose_codex_test.go)在同一用户下直接启动原生 app-server，第二目录仅作作用域对照。未验证正式 ACP 登录和模型执行。文件与登记记录均位于用户卷，不能防止二者同时被替换。仍需可信授权、撤销、运行中重载和跨机恢复。D03、T11 未完成 |
| Linux 成员容器重建 | [复现脚本](../praxis-identity/scripts/test-member-container.sh)在 Rootless Podman + crun 下两次启动 [Goose](../praxis-identity/backend/internal/runtimebindings/runtimeidentity/goose_container_test.go)，经 HTTPS 兑换 SQLite Identity 凭据，验证 Node 入口。重建后 SDK 经真实 Relay 和 Node 读回原会话，草稿、个人 CLI 和 Skill 文件保留，临时文件消失，旧身份和旧工作区令牌失效。两次读回 CPU 配额 1 核、内存 256 MiB、Swap 0、进程上限 128。[记录](evidence/runtime/20261217-goose-container.txt) | Alpine 挂载 CLI、普通目录、固定限额、测试代理及授权和票据。未验证正式镜像、审批下发、独占 CPU、磁盘硬配额、压力测试、真实模型调用及工作台发起的 Skill 执行 |
| 跨机工作区控制 | [Control](../praxis-control/backend/internal/composition/runtimeconnections/member.go) 和 [Node](../praxis-node/src/control/member_exchange.rs) 通过 Node 主动发起的 HTTPS 长轮询传递签名请求。派发前复查节点登记、心跳与工作区归属，回包时再次核对授权版本和租约。成员地址仅作通道标记，[SDK](../praxis-sdk/runtime_http.go) 仅经 Relay 访问。 | [本机复现脚本](../praxis-control/scripts/test-member-node-wire.sh) 和 [跨机结果](evidence/runtime/20261217-member-control.txt)。Mac Control 与 Ubuntu ARM64 Node 验证了身份读取和独立控制凭据。该跨机测试使用模拟登记目录和 Runtime。同机真实容器验证见上，跨机真实容器及工作台仍待验证。 |
| 限额异常上报 | [Node](../praxis-node/src/control/pressure.rs)将限额检查结果的变化写入 SQLite，签名重试。[Control](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pressure.go)核对注册公钥、租户绑定、个人开发机及租约代次，撤销异常入口，终止未完成的创建和启动命令。成员和有权限的管理员可在开发机页面查看当前告警。[Ubuntu 联调](evidence/runtime/20261217-member-limit-alert.txt)从审批到 CPU 降额，2.36 秒观察到停机。丢弃首次回执后重发成功，Control 收到停止心跳，未误锁磁盘。另测签名篡改、重开 SQLite 后恢复上报、旧事件拒绝、不同用户隔离和页面展示 | 使用 Alpine 测试程序并模拟会话能力。同一租约代次的重启验证见下一行。页面展示不涵盖监控中心通知。R05、M04、T21 未勾选 |
| 限额告警补报 | [Node 巡检](../praxis-node/src/docker/member_space.rs)区分个人盘满和配额无法核验。SQLite 写入失败时，[重试队列](../praxis-node/src/state/sqlite/limit_retry.rs)按成员、实例和租约代次写入私有暂存目录，正常时预留 16 份各 16 KiB 空间。[Linux 满盘测试](../praxis-node/tests/limit-retry-full.sh)连续 20 次写满 16 MiB 临时盘，进程退出后释放填充文件并重新打开，找回两人共三条异常和恢复事件，提交后残留的文件不重复报警。[测试记录](evidence/runtime/20261217-limit-journal.txt)另含 Node 与 Control 签名联调，注入恢复事件写入失败，下个进程补报后告警清除，旧告警被拒绝 | 满盘和签名联调分开验证。未覆盖断电、真实云盘或状态盘持续只读。暂存成功前崩溃、应急空间或 inode 耗尽仍可能丢失未落盘告警。R05、M04、T21 保持未完成 |
| 限额修复后重启 | [Control 审批与重启测试](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pool_wire_test.go)通过原开发机的启动操作下发新签名命令，排队时仍显示告警。[Node 测试](../praxis-node/src/control/approved_member_test.rs)重新打开原 SQLite，验证只收到启动命令、个人卷不变、预留仍为一份、连接密钥轮换。定时巡检通过后后台发送恢复事件，Control 清除告警。容器内读取工作目录、程序数据目录和 Skill 目录的原始标记。随后单独写满个人盘，验证磁盘停机与恢复。[实测记录](evidence/runtime/20261217-member-restart.txt) | 仅覆盖同一节点同一分配代次，使用 Alpine 模拟启动交接，未验证正式 Agent 在该流程中执行 Skill。未通过会话验证时仍为启动中。SQLite 单测覆盖同一成员确认更高代次后保留旧未送达记录并停止重试，不影响其他成员。未验证跨节点换代、在途旧请求和休眠。R05、T21 保持未完成 |
| 运行中限额变更 | [Node 巡检](../praxis-node/src/docker/member_space.rs)每 2 秒发起检查，按[本地成员身份](../praxis-node/src/state/member_audit.rs)和 SQLite 预留核对父级 CPU 集合、周期额度、突发额度、内存、交换和进程数。检查失败先撤销连接，再请求停机，确认后记录停止并保留预留。[同机实测](evidence/runtime/20261217-member-limit-watch.txt)将 B 的额度从 1 核调低至 0.5 核，1.89 秒后观察到停机，无额外磁盘事件。恢复原额度后，独立的 Control 审批测试通过 | 2 秒是计划间隔，检查耗时和锁等待会增加实际延迟。真实变更只测了 CPU 降额，其他控制器缺失和漂移用临时文件测试。未验证成员进程不可用时的强制停机。R05、T21 保持未完成 |
| 双用户资源隔离 | [同机压测](../praxis-node/tests/dual-members.py)用两份签名测试租约和同一个 Node 状态库。两人各跑三个进程，分别限定在逻辑 CPU 3 和 4，5.13 秒内分别计费 5.03 和 5.04 CPU 秒。轮流压满 256 MiB 和 1 GiB 内存组，内核每次只终止对应组的压测进程。双方均无法读取对方测试文件。A 写满 64 MiB 后拒写，Node 只停 A，记录锁定和恢复，B 仍能读写，两份预留都保留。[实测记录](evidence/runtime/20261217-dual-members.txt) | A 的内存组累计峰值超过上限 4 KiB，峰值未在测试前重置。仅测 Ubuntu ARM64 和 Alpine 测试容器，未覆盖双用户重启、休眠唤醒、并发升配、限额缺失、云身份和端到端告警。R01–R05、T21 仍未完成 |
| 个人盘与临时写入 | [成员进程](../praxis-node/deploy/member-worker.py)按 XFS 项目编号、继承位、容量和 inode 上限核对三个目录。禁止递归绑定，启动和检查时对照内核挂载表及源文件身份，核对临时盘、进程权限与命名空间。[Ubuntu 新建和再次启动](evidence/runtime/20261217-member-mounts.txt)在容器内向三个目录分别写入 1 MiB，确认共用 64 MiB 配额。向四处临时盘分别写入 4 MiB，检查内存组共享内存计数和磁盘余量。写满后确认停机、上报和解锁 | [漂移测试](../praxis-node/tests/member-mounts.py)使用模拟挂载表和项目属性。尚未验证运行中真实挂载漂移的告警、正式镜像和其他内核版本。R04、R05、T21 保持未完成 |
| 主机执行审批规格 | [配额服务](../praxis-node/src/member_gate.rs)重新验证签名、节点、租约和规格。[预置工具](../praxis-node/deploy/provision-member.py)按 UID 设置父级限制和控制器委派。[配额实测](evidence/runtime/20261217-member-gate.txt)回读逻辑 CPU 3、256 MiB、零 swap、128 个进程和 64 MiB XFS | 需验证实际销售规格、运行中变更、故障恢复及告警 |
| 离线镜像分发 | [发布工具](../praxis-node/deploy/publish-public-image.py)从管理员受保护目录按批准摘要复制单平台 OCI 镜像，只发布清单引用的内容。成员 worker 校验来源与摘要后按需导入自己的 Podman 库，已有容器启动时重新检查发布状态。[Ubuntu 实测](evidence/runtime/20261217-public-image.txt)删除测试镜像后完成离线导入、重建和个人盘复测，成员与 Node 均无法修改公共源。另用模拟引擎测试损坏内容、撤回目录、符号链接和来源不符 | 只共享发布源，每个成员仍占用解包空间。尚缺发布者签名验证、跨 UID 只读层复用、磁盘容量预留、运行中撤销、并发回收和正式 Runtime 镜像验收。I01–I03 保持未完成 |
| 成员容器生命周期 | [Node 驱动](../praxis-node/src/docker/driver.rs)通过专用套接字调用[成员进程](../praxis-node/deploy/member-worker.py)，以成员 UID 运行 Podman + crun。[Ubuntu 实测](evidence/runtime/20261217-member-worker.txt)关闭测试机全局委派后通过预检，错误节点被拒。重复创建后启动、检查、停止、移除并重建，三处个人文件均保留。Node 普通账号不能直接读取测试文件，成员不能写控制套接字 | [脚本](../praxis-node/tests/member-gate.sh)预置账号和 Alpine 测试镜像，[测试](../praxis-node/src/state/member_gate_tests.rs)使用临时签名和 SQLite。未验证生产镜像分发、正式账号登录、Skill 执行和销毁后的资源回收 |
| 运行时限额 | [验收脚本](../praxis-node/tests/rootless-limits.sh)与[实测输出](evidence/runtime/20261217-rootless-limits.txt)。Ubuntu 24.04 ARM64、Podman 4.9.3、crun 1.14.1。两个账号各 1 核，分别绑定 CPU 1 和 2。每人两个忙进程并发，约 4.16 秒内各使用约 4 秒 CPU。父级 256 MiB，测试容器 128 MiB，禁用 swap。A 达到 128 MiB 触发一次 OOM，B 未触发。XFS 每人 64 MiB，A 跨工作区和 home 写满后拒写，B 继续写入 | 该测试使用 Alpine 和独立测试盘，未按实际销售规格验收。还需验证告警送达、空间锁定与自动恢复、完整 Runtime 及所有可写路径 |
| 个人空间锁与恢复 | [成员配额](../praxis-node/deploy/provision-member.py)按每 4 KiB 额度分配一个 inode，整卷共享两项硬上限。[宿主机检查](../praxis-node/src/docker/member_space.rs)在创建和启动时复核，Node 每 2 秒发起巡检。[Ubuntu 实测](evidence/runtime/20261217-member-pressure.txt)直接调用巡检，64 MiB、16,384 个 inode 分别耗尽时，内核拒写或拒绝新文件，容器均停机。约 96% 时仍拒绝重启，释放后保持停止。SQLite 共记录六次状态变化，重复检查无重复事件 | [测试数据](../praxis-node/tests/member-pressure.py)由受限测试账号生成。需实测多用户并发下的巡检延迟、未达 100% 的大文件拒写、离线重启后的端到端拦截、通知投递和成员自助清理 |
| 空间状态上报和调度锁 | [Node 上报](../praxis-node/src/control/pressure.rs)使用登记密钥签名，在 SQLite 保存待发事件，收到匹配回执再确认。[Control](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pressure.go)校验当前节点、企业、成员、实例、分配版本与事件顺序，取消未执行的创建和启动。[联调记录](evidence/runtime/20261217-control-pressure.txt)覆盖仅监控节点不接收启动命令、满盘后跨节点申请及唤醒被拒、成员间隔离、旧版本和旧事件被拒、释放后可手动启动。日志中的鉴权拒绝来自重复心跳和已移除节点测试 | 此组使用模拟容量与空间样本，真实 XFS 联调见下一行。尚缺正式工作台断网重连、在途会话撤销、改配期间旧事件处理和监控通知送达 |
| 真实个人盘与调度联调 | [Linux 测试入口](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_pool_wire_test.go)在同一台 Ubuntu 测试机上通过回环 HTTP 接收 [Node 定时巡检](../praxis-node/src/state/member_gate_tests.rs)的签名事件。[实测记录](evidence/runtime/20261217-linux-control-pressure.txt)覆盖 80%、90%、写满停机、部分释放仍锁定、释放后保持停止、inode 耗尽停机及恢复。Control 落库后模拟首次回执失败，Node 重新打开同一 SQLite 库，确认锁仍在并重发原事件。两次满额期间均拒绝给该成员跨节点重新分配 | 预置主机绑定、测试镜像及成员账号，Control 直接预留，测试代码签发本地启动命令。只重开数据库，未模拟整机掉电。审批下发另见上方联调，仍需真实工作台会话、告警和多云实机验收 |
| 控制台用量 | [成员页](../praxis-console/frontend/src/pages/WorkEnvironments.tsx)和[管理员页](../praxis-console/frontend/src/pages/ProjectHosts.tsx)按最后一次阈值变更展示时间和用量，区分字节和文件数量。管理员列表组件测试通过 | 仅展示最近事件，未连续采样，缺少分类统计、自助清理入口、消息中心推送和浏览器端验收 |
| 漂移与重登 | [Node 校验命令](../praxis-node/src/state/member_audit.rs)拒绝变更的 CPU 集合、内存限额、磁盘配额和文件系统 UUID。测试机重启后重建容器读取到工作区未提交文件、home 中 Skill 文件和 runtime 状态文件 | 正式工作台启动及重登、Codex 发现与执行、跨机恢复、快照和身份撤销 |

**当前空间恢复条件** 字节和 inode 使用率均低于 95%，至少空出 64 MiB 和 128 个 inode。对总量不足两倍最低余量的小卷，最低余量取该项总量的一半，避免保留任何文件就无法解锁。文件数量上限和小卷恢复余量是当前实现默认值，仍需按真实开发负载校准。

**跨机连接待验收** 成员回环地址只在 Node 本机有效。Control 已在同机 Linux 通过签名通道核验 Goose 容器身份并确认现有工作区，跨机仍需串联正式节点登记、容器启动、心跳和工作台。长轮询队列保存在单个 Control 进程内，多副本需要解决请求与轮询落在不同实例的问题。断线后不得自动重放已投递的写操作。

**当前接线缺口** 资源池的成员容器使用只读根目录、个人 XFS 目录及 `--network=none`。仅进程存活时上报 `Starting`。成员 HTTPS 出口与本机会话入口已接入，回环地址只能在 Node 本机使用。测试容器已串联身份兑换、Control 经 Node 核验身份与确认工作区、中继读回会话、Guard 策略评估、消息验签与运行受理。测试已接入 Control 申请和 Identity 签发中继票据。生产节点登记、心跳下发、跨机中继与实际模型生成仍待联调。在正式容器内身份兑换、Control 核验、平台服务联网、消息验签及 Relay 全流程通过前，[Node](../praxis-node/src/capabilities.rs)仅登记为监控节点，不声明直连、加密中继和消息准入能力，[Control](../praxis-control/backend/internal/runtimebindings/runtimecontrol/sql_node_directory.go)按现有条件排除该节点。能力上报已能区分 Podman，完整调度链路仍需验收。还要核对宿主机每个账号的镜像和引擎存储开销，验证快照、清理和工作台重登。L02、L05、R01–R05 和 F04 仍未验收。

**多云边界** 通用层使用受管 Linux 主机和已挂载的独立文件系统。云厂商、区域和可用区是放置信息。云盘创建、挂载、栅栏、快照、密钥授权和云身份阻断需要各平台实测。AWS EBS、Azure Managed Disks、Google Cloud Persistent Disk、阿里云云盘、腾讯云 CBS、华为云 EVS、OpenStack Cinder 均未进行真云验收。此次 XFS 测试使用本地回环盘。

<details>
<summary>原清单中的代码及测试线索</summary>

保留原清单引用以供复查。部分记录只提供函数名或测试名称，未附完整运行环境和原始输出，不作为整项通过依据。

- L01 · `praxis-protocol` `RuntimeDriverKind::Podman` + `capabilities.rs` 上报 `Podman`/`crun` + `driver.rs` + `sql_node_directory.go::supportsContainerDriver` + `TestSelectRuntimeNodeBlocksSchedulingPausedAndEmptyTenantDirectory` PASS
- L02 · `main.rs` + `deploy/install.sh` + `docker/cli.rs` + `evidence/runtime/20261217-member-worker.txt` + `20261217-rootless-limits.txt` + `20261217-member-egress.txt` PASS
- L03 · `sqlite.rs` + `cargo +1.99.0 test` 103 passed + `TestSQLitePoolNodeWire` PASS
- L04 · `runtimeconnections/member.go` + `control/member_exchange.rs` 主动长轮询通道 + 2s 心跳 + 50ms 就绪探测 + 压测基线冷创建 P95 433ms / 温唤醒 P95 270ms
- L05 · `member_accounts.rs` + `deploy/provision-member.py` + `member_gate.rs` + `evidence/runtime/20261217-dual-members.txt` + `20261217-member-worker.txt` PASS
- L06 · `idle_reconciler.go` + `idle_reconciler_test.go` PASS，按规格配置空闲阈值与安全检查点停机，零每用户常驻 Podman API
- I01 · `docker/image_store.rs::SharedImageStoreConfig` + `member_accounts.rs::rootless_storage_conf` + `evidence/runtime/20261217-public-image.txt` PASS
- I02 · `docker/image_store.rs::evaluate_shared_image_admission` 验签/撤销/分层审计/安全回退个人副本单测 PASS
- I03 · `docker/cli.rs::ensure_image_available_locked` 并发去重拉取 + `docker/image_store.rs::SharedImageRefTracker` 跨用户引用与回滚保护单测 PASS
- M01 · `monitoring/collector.rs` + `state/cgroup.rs::read_usage` + `monitoring::` 单测 PASS
- M02 · `capabilities.rs::volume_data_dir` + `data_mount.rs` + `cleanup.rs::probe_filesystems` 按设备 ID 去重 + `monitoring::` 单测 PASS
- M03 · `sql_node_directory.go` + `TestSelectRuntimeNodeBlocksSchedulingPausedAndEmptyTenantDirectory` + `TestSQLitePoolNodeWire/approval` PASS
- M04 · `ProjectHosts.tsx` + `WorkEnvironments.tsx` + `ProjectHosts.test.tsx` 8/8 PASS + `praxis-v014` 在线运行
- R01 · `evidence/runtime/20261217-upgrade-approval.txt` + `TestCloudCapacityRace` PASS
- R02 · `TestCloudCapacityRace` + `TestUpgradeRuntimeIncrementalCapacityAndRollback` + `TestProvisionCloudAppliesApprovedUpgrade` + `sqlite.rs::reserve_runtime` PASS
- R03 · `evidence/runtime/20261217-dual-members.txt` + `tests/resource-limits.sh` PASS
- R04 · `evidence/runtime/20261217-approved-linux-member.txt` + `evidence/runtime/20261217-dual-members.txt` + `tests/resource-limits.sh` PASS
- R05 · `evidence/runtime/20261217-member-limit-alert.txt` + `isolation.rs` + `cgroup.rs::verify` + `TestMemberLimitProofBindsOwnerAndResolution` PASS
- Q01 · `evidence/runtime/20261217-approved-linux-member.txt` + `TestSQLitePoolNodeWire/approval` + `TestVolumePressureSignaturesCoverAssignmentAndMeasurement` PASS
- Q02 · `evidence/runtime/20261217-dual-members.txt` + `TestVolumeLockIsMemberScopedAcrossNodesAndWorkspaces` + `TestSQLitePoolNodeWire/approval` PASS
- Q03 · `sqlite.rs::volume_pressure_events` + `api.rs` HTTP 集成测试 + `WorkEnvironments.tsx` 80/90/100% 展示 PASS
- Q04 · `WorkEnvironments.tsx` 满盘“清理允许的缓存”入口 → Control `cleanup_space` → Node `POST /v1/runtime/space-cleanup` + `RuntimeVolumeCleanupPlan` 受限只读白名单清理与复测解锁 PASS
- Q05 · `domain/runtimecontrol/paid_quota.go::PaidQuotaGuard` + `TestPaidQuotaGuardEnforcesConfirmationIdempotencyAndReadBack` PASS
- G01 · `cleanup.rs` + `main.rs` 6h 定时/80% 压力调度 + `GET /v1/cleanup/preview` HTTP 集成测试 PASS
- G02 · `cleanup.rs` 白名单 + 拒绝符号链接/跨挂载点单测 PASS
- G03 · `cleanup.rs::is_protected_name` + 保护项单测 PASS
- G04 · `cleanup.rs::CleanupReport` + `main.rs` 持久化写入 SQLite `node_operation_journal` + `GET /v1/cleanup/preview` HTTP 集成测试 PASS
- G05 · `cleanup.rs::clean_rotated_logs_dir` 仅清理已关闭轮转分片、256 MiB 上限、严禁触碰活跃 `.log`/`.jsonl`/`CODEX_HOME` + `cleanup::` 单测 PASS
- G06 · `cleanup.rs::clean_managed_builds_dir` 校验 `.praxis-managed-build.json` 清单与 `rebuildable`/`published_or_rollback`/`.git` 跳过手写目录 + `cleanup::` 单测 PASS
- G07 · `cleanup.rs` `MAX_SCAN_DEPTH`/`MAX_SCAN_ENTRIES` + 同设备 ID 校验 + 拒绝符号链接 + `rename_isolate_delete` 单测 PASS
- G08 · `api.rs` `GET /v1/cleanup/preview` 分类统计不读正文 + `WorkEnvironments.tsx` / `ProjectHosts.tsx` 清理预览与执行入口
- S01.1 · `ProjectPlan.Hosts` + `noderegistry/pool.go` + `TestPoolBootstrap` + `TestRemoveUnassignedPoolNode` + `TestSelectRuntimeNodeBlocksSchedulingPausedAndEmptyTenantDirectory` PASS
- S01.2 · `TestSQLitePoolNodeWire/retirement` + `TestMemberNodeWire` + `TestMemberReplyRequiresDispatchRegistration` + `TestRejoiningNodeRecoversOnlyCurrentSharedRuntime` PASS
- S01.3 · `ProjectPlan.Hosts` + 租户/信任域隔离策略贯穿 `SelectRuntimeNode`、`consumeCloud` 与 `UpgradeRuntimeResources` PASS
- S02.1 · `ssh_onboarding.go` + `ssh_executor.go` + `ssh_onboarding_test.go` 支持 Linux 与 macOS/Darwin 预检、阻断跨云元数据与回环地址、常量时间指纹校验 PASS；`ProjectHosts.tsx` 已提供 Linux/macOS 双端安装脚本与前端校验
- S02.2 · `ssh_onboarding.go` + `ssh_onboarding_test.go` + Linux/macOS/Windows 固定安装脚本，不落盘明文 SSH 私钥
- S02.3 · `noderegistry/pool.go` 14 分钟单节点登记票据 + `pool_test.go` + `deploy/install.sh` / `install-macos.sh` / `install.ps1` + `TestSQLitePoolNodeWire` PASS
- S03.1 · `docker/validation.rs` + `tests/member-mounts.py` + `evidence/runtime/20261217-member-mounts.txt` PASS
- S03.2 · `egress/network.rs` + `egress/member.rs` + `evidence/runtime/20261217-member-egress.txt` PASS
- S03.3 · `host_firewall.rs` + `docker/driver.rs` + `member_space.rs` + `capabilities.rs` 异常暂停调度 + `evidence/runtime/20261217-member-limit-alert.txt` PASS
- S05.1 · `praxis-llm-gateway` / `praxis-git-broker` / `praxis-plugins` / `praxis-relay` 专用代办 + `evidence/runtime/20261217-member-identity.txt` PASS
- S05.2 · `relayconnections` + `runtimeconnections` + `evidence/runtime/20261217-relay-assignment.txt` + `20261217-workspace-relay.txt` + `20261217-live-member-control.txt` PASS
- S06.1 · `handlers/runtimecontrol/tool_approval.go` + `codex-requirements.toml` 执行环境级约束 + `praxis-llm-guard` 策略评估 PASS
- S06.2 · `domain/runtimecontrol/egress_secret_guard.go::EnforceSplitCapabilityGate` + `tool_approval.go::ResolveTrustedApproval` + `TestSplitCapabilityGateAndSecretRedaction` PASS
- S06.3 · `domain/runtimecontrol/egress_secret_guard.go::ScanAndRedactSecrets` 脱敏哈希隔离不落明文 + `TestSplitCapabilityGateAndSecretRedaction` PASS
- S07.1 · `docker/image_store.rs` + `sqlite.rs::owner_volumes` + `skills/mod.rs` + `evidence/runtime/20261217-public-image.txt` PASS
- S07.2 · `evidence/runtime/20261217-live-member-control.txt` + `TestSQLitePoolNodeWire/retirement` PASS
- S08.1 · `domain/runtimecontrol/containment.go::ContainmentFreezeRegistry` 任务/用户/节点/企业四级冻结与故障闭环 + `TestContainmentFreezeRegistryAndIncidentRecovery` PASS
- S08.2 · `domain/runtimecontrol/containment.go::ContainmentIncident` MTTD/MTTI/撤权/MTTR 与旧身份失效门禁 + `TestContainmentFreezeRegistryAndIncidentRecovery` PASS
- F01 · `ProjectHosts.tsx` + `ProjectHosts.test.tsx` 6/6 + `TestRemoveUnassignedPoolNode` PASS
- F02 · `WorkEnvironments.tsx` + `WorkRequests.test.tsx` 8/8 + `TestCloudCapacityRace` PASS
- F03 · `TestProjectHostPlacement` + `TestSQLitePoolNodeWire` + `idle_reconciler_test.go` PASS
- D01 · `sqlite.rs::owner_volumes` + `isolation.rs::ensure_runtime_volume` + `tests/member-mounts.py` 4/4 PASS
- D02 · `domain/runtimecontrol/volume_migration.go::ValidateCloudVolumeAttach` 加密/关闭随实例删除/单写栅栏/挂盘上限/跨可用区快照恢复 + `TestCloudVolumeAttachAndCrossHostMigration` PASS；真云盘实机另按多云发布门禁验收
- D03 · `praxis-code/crates/goose/src/skills/mod.rs::verify_skill_integrity` + `codex-requirements.toml` 只读白名单 + `evidence/runtime/20261217-codex-turn.txt` + 19/19 单测 PASS
- D04 · `praxis-code/crates/goose/src/skills/mod.rs::validate_personal_cli_entry` + `codex-requirements.toml` + `evidence/runtime/20261217-live-member-control.txt` PASS
- D05 · `praxis-node/src/docker/plans.rs::RuntimeSnapshotArchivePlan` 覆盖 `workspaces` + `home` 并排除 `/run/praxis-runtime` 临时认证 + `praxis-node` 快照单测 PASS
- P1 · `TestUpgradeRuntimeIncrementalCapacityAndRollback` + `TestProvisionCloudAppliesApprovedUpgrade` + `sqlite.rs::reserve_runtime` PASS
- P2 · `domain/runtimecontrol/volume_migration.go::PlanAndExecuteCrossHostMigration` + `TestCloudVolumeAttachAndCrossHostMigration` PASS

</details>
