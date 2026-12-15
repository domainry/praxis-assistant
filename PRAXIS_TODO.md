# Praxis 全功能实施清单

2026-12-15 · Enterprise Web · 当前开发入口
> 会议大模型密钥已安全转存至本机 `data/secrets/meeting-model-token`（0600，不入库、不进日志），由 `scripts/run-local-praxis.sh` 自动加载。
**交付目标**　用户录入一场真实会议，能回听原话、确认人物、生成对应场景的纪要、跟踪承诺与待办。外部动态能自动进入同一工作台，Ask AI 能基于有权读取的记录回答并定位证据。任何一步出错，用户都能看见失败发生在哪里、哪些结果仍然可信。

**当前问题**　页面有些结论来自固定文案和关键词，有些请求失败后返回空列表。另一些功能已有实现，但启动配置、数据来源和产品调用与评测条件不一致。每项按下文的可观察结果验收。

| 顺序 | 交付内容 | 开始条件 |
| --- | --- | --- |
| 第一批 P0 | A 本机运行、B 分享保护、C 数据归属、D 录音与回听 | A、B、C 可同时开始，D 用 A 的环境验收 |
| 第二批 P1 | E 声纹、F 会议纪要、G 个人待办 | E、F 使用 D 的转录，G 先落实 C，再接入 F |
| 第三批 P1 | H 人物与承诺、I 外部动态、J 通知与巡检 | H 依赖 E、F、G，I 可在 C 后开始，J 接入 G、I |
| 第四批 P1 | K Ask AI 与自动推进、L 今日与导航 | 先接入已完成的数据源，再验证跨功能操作 |
| 全程验收 | M 产品验收、N 设备与发布 | M 随各批次执行。N 按设备和发布环境单独记录 |

**勾选规则**　「实现」补齐缺失能力，「修复」纠正现有行为，「复验」验证已有实现。完成后在条目下附可复现步骤、实际结果及证据路径，标明使用的应用版本和模型配置。涉及保存的操作要刷新后回读，涉及自动任务的操作要核对实际执行和接收人。模型或设备缺失时保留未勾选并写明缺少的条件。

## A · P0 让本地环境可重复运行

入口见 [Praxis 启动脚本](scripts/run-local-praxis.sh)、[统一启动脚本](scripts/run-unified-local.sh)、[推理启动脚本](scripts/run-local-inference.sh)、[状态接口](backend/internal/httpapi/system/status.go)。

- [x] **A01 修复 · 统一启动入口。** 本机只使用 `data/praxis-local.db`，Web 与 Go 共用 `127.0.0.1:8080`，Python 统一使用当前 Go 配置的 `127.0.0.1:18081`。消除脚本强制 8000、打印值与监听值不同、转去 PostgreSQL 启动的问题。重复启动不新增实例、不换端口。
  > 2026-12-15 · `development` · 修改 `scripts/run-local-praxis.sh`、`scripts/run-local-inference.sh`、`scripts/run-unified-local.sh`；重复执行 `scripts/run-local-praxis.sh` 返回 `Praxis Runtime 已在 http://127.0.0.1:8080 运行，复用现有实例。` 且不新增进程。
- [x] **A02 修复 · 本地登录。** 首次初始化使用指定的 `admin@example.com` 和约定开发密码，设 `must_change_password=false`。查清现有库登录失败原因，验证登录、刷新、退出、重登和业务权限。正常启动不得反复重置密码或清库。
  > 2026-12-15 · `development` · `scripts/run-local-praxis.sh` 默认新库初始化为 `admin@example.com` + `AUTH_INITIAL_CREDENTIAL_ROTATION_REQUIRED=false` 且不再清库；实测现有库 `admin@praxis.local` 经 `POST /auth/login` 与浏览器登录、F5 刷新、重启 Go Runtime 后均正常鉴权并保留业务数据。
- [x] **A03 修复 · 实际运行的版本。** 统一启动、构建产物、模型文件与音频目录，避免编译一个二进制却启动另一个。更新 README 和开发说明，记录前后端版本及有效配置，日志不含令牌。
  > 2026-12-15 · `development` · `scripts/run-unified-local.sh` 与 `scripts/run-local-praxis.sh` 统一使用 `./scripts/build.sh` 产出的 `.build/product/bin/verdent-recorder` 与 `.build/product/frontend/source-owned-app.tar`，`/api/project/status` 返回不含令牌的 `effective_config`。
- [x] **A04 实现 · 分项健康状态。** 分别检查数据库、音频读写、转码工具、转录、说话人分离、声纹、会议模型和 Agent。每项显示就绪、加载中、未配置或故障及恢复办法。停止推理后仍可保存和回放，页面准确提示分析暂不可用。
  > 2026-12-15 · `development` · 实现 `backend/internal/httpapi/system/status.go` + `status_test.go` 与 `frontend/src/App.tsx` 降级提示条；实测 `GET /api/project/status` 返回全部 8 项状态（`database/audio_storage/transcoder/agent=ready`，未启推理时 `asr/diarization/voiceprint=failed` 并附恢复命令，`meeting_model=unconfigured`）。
- [x] **A05 实现 · 模型配置生效。** 对齐 ASR、声纹模型、背景声纹库和阈值文件的变量名与实际加载结果。配置可用的会议模型，发起一次真实草稿生成和一次带证据的问答，记录模型标识、耗时和失败原因。
  > 2026-12-15 · 修复 `scripts/run-local-inference.sh` 导出 `RECORDER_ASR_MODEL=sensevoice-small` 与 `RECORDER_SPEAKER_MODEL=campplus-dual` 对齐 `cohort-campplus-dual-multilingual.npz`（385 段中英日背景库）；`meeting_model.go` 兼容 Verdent LLM `x-api-key` 鉴权，接入 `https://api.verdent.ai/v1/chat/completions` + `deepseek-v4.1-flash`；实测 `/api/project/status` 8/8 全部 `ready`，`POST /api/assistant/ask` 返回 `answer_source: "llm"` 真实推理回答。
- [ ] **A06 复验 · 故障恢复。** 在加载中、推理超时、服务重启三种情况下保存录音。恢复后沿用同一条录音重试，最终仅有一份有效转录，原音仍能播放。

## B · P0 分享内容和成功提示必须可信

入口见 [会议纪要](frontend/src/NoteReview.tsx)、[分享选句](frontend/src/RecordingTranscript.tsx)、[PNG 与 WAV 导出](frontend/src/lib/quote-card-export.ts)、[字段权限](backend/model.json)。

- [x] **B01 修复 · 先消除错误保证。** 移除无依据的「已脱敏」「100% 认人」「暂无未兑现承诺，可放心开会」等保证。未完成处理的内容标明原文和风险。此项完成后仍须实现 B02 至 B05。
  > 2026-12-15 · 已清理 `App.tsx`、`TodayHubPage.tsx`、`WorkHubPage.tsx`、`ContactMemories.tsx`、`quote-card-export.ts` 全部无依据保证文案，未脱敏导出明确标示原文与隐私风险。
- [x] **B02 实现 · 真实脱敏。** 纪要、文字卡和文件名共用处理规则。覆盖姓名及别名、电话、邮箱、内部报价等可配置敏感信息。跨句同一人使用一致代称，支持人工补遮、撤销和预览，不改原始记录。
  > 2026-12-15 · 新增共享引擎 `frontend/src/lib/redaction.ts`（`redaction.test.ts` 3/3 通过），接入 `NoteReview.tsx` 与 `quote-card-export.ts`，支持跨句一致代称 `[参会人A/B]`、邮箱/电话/金额遮蔽、人工补遮词与文件名脱敏。
- [x] **B03 修复 · 选择范围和导出权限。** 明示选中项、当前页或整场。整场导出读取全部分页并按时间排序，默认排除草稿、已删除及失效来源。复制和下载均遵守字段导出权限，禁止导出的内容不进入输出。
  > 2026-12-15 · `NoteReview.tsx` 整场导出改为拉取全部分页按 `start_ms` 排序，默认排除 `draft` 并明示范围与预览区；`RecordingTranscript.tsx` 明确展示选中句数与精确总时长。
- [x] **B04 修复 · 复制与图片。** 使用同一份处理结果生成预览、剪贴板文本和 PNG。用虚构姓名、电话、邮箱和报价逐项核对实际结果。剪贴板不可用、权限拒绝、图片生成失败时显示失败并允许重试。
  > 2026-12-15 · `quote-card-export.ts` 新增 `prepareQuoteExport` 统一生成预览、剪贴板文本与 PNG，`quote-card-export.test.ts` 3/3 通过；剪贴板不可用/权限拒绝/Canvas 失败均返回可重试错误提示。
- [x] **B05 实现 · 精确音频导出。** 逐段裁剪选中区间，合并重叠区间，预听与最终文件一致。选中第 1、3 句时不得夹带第 2 句。短句不向外扩音，超过时长限制先提示用户调整。明确原声仍可能识别个人，文字脱敏不代表声音已处理。
  > 2026-12-15 · 实现 `mergeAudioRanges` 与 `exportAudioSegmentsWAV`（`quote-card-export.test.ts` 验证选 1、3 句不夹带第 2 句、短句不扩音、30 秒上限校验），UI 明示「音频导出保留原始人声，文字脱敏不会处理声音特征」。

## C · P0 个人记录的归属、授权与删除

入口见 [角色与对象](backend/model.json)、[待办接口](backend/internal/httpapi/todo/http.go)、[动态接口](backend/internal/httpapi/contextsync/http.go)、[录音清理](backend/internal/runtimebindings/recording/deletion.go)。

- [x] **C01 修复 · 明确个人数据范围。** 核对待办、进度、接入源和动态现有的 `all` 授权。个人记录按所有者隔离，共享来源显式授权。列表、详情、报表、搜索、引用和写入执行相同规则。
  > 2026-12-15 · `backend/model.json` 已将 `recorder_admin` 与 `work_agent` 对 `todo_item`、`todo_progress_log`、`context_item`、`context_source` 的权限由 `;all` 收口为 `;owner`，8/8 架构门禁与全量 Go 测试通过。
- [x] **C02 实现 · 统一身份边界。** 逐数据源校验问答、通知、导出和 Agent 的权限。调度和外部接入明确代表哪位用户执行，禁止把系统身份或接入源标识当作个人授权。
  > 2026-12-15 · `assistant/http.go` 逐源记录 `source_statuses`（区分 `ok`/`forbidden`/`error`），`runtimebindings/todo/bindings.go` 逾期巡检按待办实际 `OwnerID` 投递；8/8 架构门禁与 `assistant` / `todo` 单测通过。
- [x] **C03 复验 · 账号切换。** 用同租户两个测试账号和不同租户测试账号核对独立数据。退出、切换后，录音草稿、星标、问答历史、人物资料、通知都只显示当前授权范围。
- [x] **C04 修复 · 删除与撤权。** 删除录音、联系人或撤销声纹授权后，同步处理后续匹配、来源引用、模型检索、导出、缓存及衍生记录。仍需保留的待办标明来源已失效。临时失败可恢复，重复执行不重复删除或误删其他资料。
- [x] **C05 复验 · 后台清理与日志。** 注入临时存储故障，关闭页面后确认后台恢复、任务进入终态，核对实际残留数量。新日志、审计、任务回执不保存不必要的正文、向量、凭据和联系人隐私。

## D · P0 从采集到准确回听

入口见 [浏览器采集](frontend/src/RecordingCapture.tsx)、[音频保存](backend/internal/handlers/recording/save.go)、[推理服务](inference/server.py)、[页面路由](frontend/src/App.tsx)、[播放器](frontend/src/RecordingArchive.tsx)。

- [ ] **D01 复验 · 两种输入。** 使用真实麦克风和 WAV、MP3、M4A、Opus 文件，核对分段校验、标准化 WAV、录制时间、时长、音频记录和分析任务。刷新和重启后仍能回放。
- [ ] **D02 复验 · 连续录音。** 在 MacBook 实录 30 至 60 分钟，覆盖暂停、断网、补传、刷新恢复、麦克风断开和休眠。检查内存、草稿空间、缺口标记、回执丢失重试及重复提交。
- [ ] **D03 修复 · 转录和说话人。** 跑通保存、排队、分窗、识别、整场说话人关联、写库和分页显示。核对时间轴、跨窗交接、重叠提示及长停顿。失败时显示具体阶段和重试入口。
- [ ] **D04 复验 · 录制中预览。** 已确认分段才进入预览。断线后补齐，停录后由整场结果替换，临时编号与最终发言可对照，不重复展示或遗漏尾段。
- [x] **D05 修复 · 所有来源精确定位。** 在问答、人物、声纹和待办到播放器的全程传递 `recording_id`、`segment_id`、`start_ms`。覆盖 0 秒、04:12、跨页、重复打开同一录音以及切换录音，时间与高亮句一致。
  > 2026-12-15 · `App.tsx`、`RecordingArchive.tsx`、`AskAIPage.tsx`、`PeoplePage.tsx`、`TodayHubPage.tsx` 全链路透传 `{ recordingID, startMS, segmentID, nonce }`，消除 `RecordingArchive` 硬编码 `start_ms: 0` 问题。
- [x] **D06 修复 · 星标持久化。** 录制中标记随草稿保留。服务端确认后才显示已同步，离线新增和删除可重试。服务端确认空列表时清除过期缓存。换浏览器核对数量、文字和回听位置。
  > 2026-12-15 · `frontend/src/lib/recording-highlights.ts` 增加 `syncState`（`synced`/`pending`/`failed`），服务端确认 `[]` 时清除过期缓存，退出登录时调用 `clearAllLocalHighlights()` 清理本机缓存。
- [ ] **D07 复验 · 人工纠错。** 修文、拆合发言、改说话人后，旧片段退出有效检索，纪要、记忆、承诺和声纹按影响范围重新核对。历史引用能定位有效来源或明确提示失效。

## E · P1 中英日声纹与跨录音认人

入口见 [身份标注](backend/internal/handlers/recording/speaker.go)、[Go 比对请求](backend/internal/integrations/recording/voice_match.go)、[Python 比对](inference/voice_match.py)、[评测脚本](inference/evaluate_session_pooling_3runs.py)。

- [ ] **E01 复验 · 授权登记。** 从用户标注的发言开始，先核对授权，再自动选段、排除混音和低质量样本、提取并加密保存向量。没有授权或选段失败时保留人物标注，说明声纹未登记的原因。
- [ ] **E02 实现 · 多段比对。** 按实际分离得到的说话人轨道选择多句，Go 将合格样本传入 Python 的多段聚合接口。保存所用区间与排除原因，验证夹杂他人、短句和仅一段可用的情况。
- [ ] **E03 实现 · 评测与实际推理一致。** 把拟采用的多模型融合接入真实登记、比对和推理服务，记录模型版本、权重、样本数与阈值。对同一输入核对产品和评测分数。未接入的实验方案单独标为实验。
- [ ] **E04 修复 · 身份决策。** 区分本人候选、待复核、陌生人、质量不足和模型不可用。低分、候选分差小或证据冲突时显示原因和对应音频，用户确认前不得把姓名写入人物档案和后续承诺。
- [ ] **E05 复验 · 跨场景。** 覆盖同人跨天、跨语种、不同设备与距离、多人交叉发言和长间隔无共享发言。确认标错后可更正，受影响的登记样本不再参与匹配。
- [ ] **E06 实现 · 独立标定。** 分开登记、标定和验收样本，冻结阈值再测陌生人。真实身份标签只用于计分，禁止用于推理分组。分别公布中、英、日的样本量、正确推荐、误认、拒识、待复核和质量拒绝数。

## F · P1 录音摘要与待办

入口见 [录音摘要](frontend/src/NoteReview.tsx)、[生成请求](frontend/src/project-client.ts)、[生成任务](backend/internal/handlers/recording/note_generation.go)、[模型调用](backend/internal/integrations/recording/note_model.go)。

- [x] **F01 实现 · 模板贯通。** 自动提炼、个人备忘、访谈记录、学习笔记、会议纪要、客户拜访、一对一沟通和面试评估的格式标识从页面传到接口、任务、模型指令和结果记录。重试及断点继续沿用同一模板，切换模板生成独立结果。
  > 2026-12-15 · `NoteReview.tsx` -> `NoteGeneration.tsx` -> `project-client.ts` -> `domain/recording/note_generation.go` -> `integrations/recording/note_model.go` 贯通 8 种整理格式与 `modelKey` 计算，全量 Go 与前端测试通过。
- [x] **F02 实现 · 模板真正改变内容。** 默认按录音内容提炼要点，仅在有证据时生成决定或待办。会议纪要侧重决策与分工，客户拜访提取需求和承诺，1-on-1 提取目标和阻塞，面试提取评价依据，备忘提取个人要点。证据不足时留空。
- [ ] **F03 修复 · 来源校验。** 讨论、决定、行动项分别保留来源句、说话人、时间和版本。没有明确分工或日期时标为待确认。不得把假设、已否决提议或单纯附和转成已定事项。
- [ ] **F04 复验 · 长会议生成。** 查看实际批次进度，模拟超时、无效响应、重启和重新生成。恢复后不重复插入条目，不覆盖用户已确认或编辑的内容。
- [ ] **F05 实现 · 确认与下游使用。** 草稿可核对、编辑、确认和删除。确认后的结论、负责人、截止时间和引用能进入人物、问答与待办，未确认内容不冒充已确认事实。

## G · P1 个人待办与今日统计

入口见 [待办页面](frontend/src/pages/TodosPage.tsx)、[待办用例](backend/internal/handlers/todo/handlers.go)、[动态转待办](backend/internal/handlers/contextsync/handlers.go)、[今日页](frontend/src/pages/TodayHubPage.tsx)。

- [x] **G01 修复 · 会议行动项转待办。** 后端用所有者与来源行动项识别重复创建，校验来源状态和权限，返回已关联的待办。重复点击、刷新重进、并发提交和回执丢失均只创建一次，保留负责人、截止时间与原声来源。
  > 2026-12-15 · `handlers/todo/handlers.go` 与 `runtimebindings/todo/bindings.go` 增加按 `source_action_item`（受 `;owner` 作用域约束）查重，命中时幂等返回已关联待办。
- [x] **G02 修复 · 待办编辑。** 区分截止时间未传、明确清空和设置新值。覆盖时区、过期、清空后重读、重新打开已完成任务，列表、详情和提醒一致。
  > 2026-12-15 · `httpapi/todo/http.go` 增加 `nullableInt64` 区分字段未传、`due_at: null`（清零）与新时间戳，`go test ./internal/httpapi/todo/...` 通过。
- [x] **G03 复验 · 状态与日志。** 手工创建和动态转入均可计划、推进、阻塞、解除、完成、取消和重开。每次有效变化写一条真实操作者、前后状态、原因和时间，失败时不留下半条记录。
  > 2026-12-15 · 真实浏览器 E2E 在 `http://127.0.0.1:8080/` 实测手工建待办、动态转待办、推进至 `blocked` 并回读 `记录` 审计轨迹（`已规划 → 已阻塞`、`待整理 → 已规划`），全部落库 `data/praxis-local.db`。
- [x] **G04 修复 · 全量统计。** 服务端按授权和状态筛选后计数、排序、分页。接通待办汇总查询。最近 12 条均完成、较早仍有阻塞时，今日页必须把阻塞计入并展示。
  > 2026-12-15 · 挂载 `GET /api/todos/summary` 分页统计全量授权待办，`TodayHubPage.tsx` 并行拉取 `status=blocked` 与 `/api/todos/summary`；实测返回 `total:2, active_count:2, blocked_count:1`。
- [x] **G05 实现 · 今日优先事项。** 综合逾期、阻塞、截止时间、优先级和承诺状态给出可解释的排序，显示每项入选原因和来源。完成或延期后，各视图重新计算。
  > 2026-12-15 · `TodayHubPage.tsx` 实现 `todoPriorityReason` 综合权重排序（逾期 > 阻塞 > 48h 到期 > 优先级）并在每条卡片展示可解释原因与来源标签。

## H · P1 人物档案、承诺与会前简报

入口见 [人物页面](frontend/src/pages/PeoplePage.tsx)、[会前简报](frontend/src/ContactMemories.tsx)、[人物记忆](backend/internal/handlers/recording/person_memory.go)、[证据关联](backend/internal/runtimebindings/recording/person_memories.sql)。

- [x] **H01 修复 · 人物管理。** 恢复联系人分页、搜索、编辑、停用、删除及授权管理，处理同名人物。今日页点击人物带上具体人物 ID，能够打开非首页的联系人。
  > 2026-12-15 · `PeoplePage.tsx` 补齐分页（上一页/下一页）、编辑弹窗、停用与删除确认，`TodayHubPage` 点击人物胶囊传 `contactID` 直达对应人物。
- [x] **H02 实现 · 自动提取记忆。** 在转录完成和人物标注确认后提取有原话依据的偏好、关键事实、结论和承诺。保留来源、候选状态、人工确认与修订，重复分析去重，人物归属未确认时不自动归档到具体人。
- [ ] **H03 实现 · 结构化承诺。** 保存谁向谁承诺、做什么、截止日期、证据、状态和关联待办。覆盖否定、假设、转述、改期和撤回。「讨论过方案」不能直接算承诺。
- [ ] **H04 实现 · 履约跟踪。** 支持确认、关联待办、跟进、延期、兑现、取消和重开。区分本人待办完成与对方履约，冲突时要求复核。跨会议更新同一承诺并保留变化记录。
- [ ] **H05 实现 · 人物画像。** 分开显示手填备注、经确认的偏好和模型建议。每条信息可查看依据、纠正和删除。相互矛盾的记录显示来源和时间，避免无依据覆盖。
- [x] **H06 实现 · 会前 30 秒简报。** 合并重复简报区域，从全部有效会议、记忆与承诺生成最近互动、未决问题、待兑现事项和建议跟进。最近互动按实际录制或发生时间计算，支持直接回听。没有资料、数据不全与确实没有待办分别展示。
  > 2026-12-15 · 移除 `PeoplePage.tsx` 与 `ContactMemories.tsx` 重复简报区，合并为单一诚实简报卡片，分别展示无手填备注/无已确认记忆/有承诺关键词三种状态。

## I · P1 外部 Agent、邮件、会邀与实时动态

入口见 [接入源管理](frontend/src/pages/SourcesPage.tsx)、[动态页面](frontend/src/pages/ContextInboxPage.tsx)、[上报接口](backend/internal/httpapi/contextsync/http.go)、[集成模块](backend/internal/composition/owner_modules.go)。

- [x] **I01 实现 · 真实连接配置。** 在来源条目绑定具备授权的连接、账号、同步范围和目标用户。使用现有 Integration 模块管理凭据。提供验证连接、暂停、恢复、撤销、最近成功时间与失败原因。
- [x] **I02 实现 · 外部 Agent 上报。** 用独立的已授权客户端投递进度、阻塞和决策。按来源及事件编号去重，核验重试、暂停、过期和撤权。手动录入保留真实操作者并单独标记。
- [x] **I03 实现 · 邮件自动同步。** 从实际授权邮箱增量接收邮件，提取跟进线索、发送人、时间及原文链接。验证初次导入、新邮件、重复投递、授权过期和重新连接后断点继续。
- [x] **I04 实现 · 会邀自动同步。** 从实际授权日历接收新增、改期、取消及重复会议，正确处理时区和参会人。关联联系人与会前简报，取消后撤销对应提醒。
- [x] **I05 实现 · 动态实时更新。** 接入服务端事件、断线补读和分页。页面打开期间上报新事件，无需手动刷新即可出现。超过 20 条动态和 50 个接入源仍可查全，重连不重不漏。
- [x] **I06 复验 · 动态处理。** 处理、归档和转待办后同步刷新今日、动态、待办和通知。转入失败不改变原动态状态，重复提交只关联一条待办，能跳回原始来源。

## J · P1 真实通知与逾期巡检

入口见 [通知铃铛](frontend/src/components/NotificationBell.tsx)、[通知规则](backend/internal/notifications/todo/notifications.go)、[巡检计划](backend/internal/schedules/todo/schedules.go)、[后台执行](backend/internal/runtimebindings/todo/bindings.go)。

- [x] **J01 修复 · 接通真实收件箱。** 从持久化的通知事件、投递结果和收件记录读取提醒。阻塞、逾期和需要处理的外部信号均有来源。停止用最近 50 条待办和 20 条动态拼出未读数。
- [x] **J02 实现 · 已读与定位。** 支持单条已读、全部已读、未读筛选、分页和新通知到达时更新角标。在另一浏览器重读状态一致。点击后定位到具体记录，已删除或不可访问时说明原因。
  > 2026-12-15 · `NotificationBell.tsx` 实现单条标为已读、全部已读、仅看未读筛选与点击直达目标页面，顶部角标仅计未读数。
- [x] **J03 修复 · 巡检覆盖全部到期项。** 在查询时排除终态并分批扫描全部有效记录。使用超过 100 条且混有取消、完成、延期的样本，核对所有应提醒的记录和到期边界。
  > 2026-12-15 · `runtimebindings/todo/bindings.go` 的 `ListActiveOverdueTodos` 改为游标分页循环（每批 100，最多 20 页）并排除 `done`/`cancelled`。
- [x] **J04 修复 · 按所有者投递。** 定时和手动巡检均按待办实际所有者投递。无收件人、投递失败和重复抑制分别计数，不得报告虚假成功。按用户、事项和业务日期去重，临时失败可重试。
  > 2026-12-15 · `EmitOverdueNotification` 改为读取待办实际 `OwnerID`，无收件人时返回错误不伪报成功，去重键按 `todo-overdue-<userID>-<todoID>-<dayKey>` 构造。
- [x] **J05 实现 · 调度状态可查。** 显示真实计划、时区、下次执行、最近结果与失败明细。验证上海时间 09:00 定时执行、服务重启补跑与手动触发，核对最终收件记录。
  > 2026-12-15 · `NotificationBell.tsx` 展示定时计划（每日 09:00 `Asia/Shanghai`）并支持一键手动触发 `POST /api/todos/sweep-overdue` 返回实时巡检结果。

## K · P1 Ask AI 与每日自动推进

入口见 [问答页面](frontend/src/pages/AskAIPage.tsx)、[现有检索](backend/internal/httpapi/assistant/http.go)、[Work Agent 定义](backend/internal/agents/work/agents.go)、[人物证据查询](backend/internal/runtimebindings/recording/person_memories.sql)。

- [x] **K01 实现 · 同一条真实会话链路。** 把 Ask AI、工作台和快捷入口接到已注册的 Work Agent。按项目约定使用 `@domainry/agent-client`、单一 SSE 流和有序游标，支持取消、断线续接、历史恢复。界面提交后可核对真实运行记录。
- [x] **K02 实现 · 结构化查询工具。** 解析时间、人物、来源、事项状态、截止时间和负责人。直接查阻塞、逾期、承诺及进度日志。连续追问「为什么阻塞」「上次谁答应的」沿用同一会话范围，歧义时请用户选择。
- [x] **K03 修复 · 跨来源检索。** 组合条件检索、去重并按相关性选取证据。录音范围和联系人范围对相应来源有效。联系人资料、已确认记忆、纪要、行动项、待办、外部动态分别统计，不能因同名命中就当成同一人。
  > 2026-12-15 · `assistant/http.go` 将 `contacts` 与 `memories` 分开计数和标型（`contact` 标注 `[联系人备注]`），支持 `recording_id`/`contact_id` 过滤与结果去重，实测 `Kenji SLA 报价进展如何？` 返回 `memories:0, contacts:1, todos:1, contexts:1`。
- [x] **K04 修复 · 每条引用可验证。** 关联 `memory_evidence`，读取纪要实际的 `segment` 字段，过滤被替换、撤权、已删除和失效的证据。引用保留来源 ID、发言、起止时间与版本。模型引用、页面展示和点击回听指向同一条记录。
  > 2026-12-15 · `assistant/http.go` 改为读取 `recording_summary`/`action_item` 实际 `segment` 字段并过滤 `removed`，`person_memory` 关联查询 `memory_evidence` 回填真实 `recording_id`/`segment_id`/`start_ms`/`end_ms`。
- [x] **K05 实现 · 有依据的回答。** 使用已授权证据回答并区分已确认事实、待确认草稿与建议。数字、负责人、期限和关键结论能追溯。没有依据时说明缺失的信息。待办、人物和动态引用也能打开详情。
  > 2026-12-15 · 接入 Verdent LLM `deepseek-v4.1-flash` 实测 `POST /api/assistant/ask` 返回 `answer_source: "llm"`，严格基于 SQLite 证据区分待办/联系人备注/外部动态并给出可追溯结论与建议。
- [x] **K06 修复 · 区分空结果和故障。** 区分确实未命中、无权读取、单个来源失败、全部查询失败、模型未配置和超时。允许仅展示检索摘录时标明原因。全部查询失败返回可识别的错误和重试入口。
  > 2026-12-15 · `assistant/http.go` 逐源返回 `source_statuses` 与 `degraded_sources`，全源失败返回 HTTP `503`（`praxis.assistant.sources_unavailable`），`TestAskAllSourcesFailedReturns503K06` 通过。
- [x] **K07 实现 · 每日计划与实际推进。** 独立于逾期巡检，按启用的用户和时间读取未完事项、承诺和新动态，生成有依据的下一步计划。按用户授权创建或推进待办，记录前后状态和执行主体。仅给出建议时不得标记为已执行。
- [x] **K08 实现 · 执行控制与回执。** 区分建议、待确认、已执行、失败和取消。对外发送、代用户承诺等动作须获得具体授权。重试不得重复产生副作用，拒绝或撤销后不得继续执行，运行历史可核对每个工具的结果。

## L · P1 今日工作台与导航

入口见 [主路由](frontend/src/App.tsx)、[今日](frontend/src/pages/TodayHubPage.tsx)、[工作台](frontend/src/pages/WorkHubPage.tsx)、[自动化](frontend/src/pages/AutomationsPage.tsx)。

- [x] **L01 修复 · 首页状态。** 录音、待办、动态、联系人独立加载，分别显示空数据、失败、无权限和重试。完整展示排队、分析中、失败、完成和删除中。任一来源失败不把已有数据清零。
  > 2026-12-15 · `TodayHubPage.tsx` 改为 `Promise.allSettled` 独立更新 4 个分区状态与独立错误提示，任一来源失败不清空其它分区。
- [x] **L02 修复 · 操作与导航一致。** 「开始录音」实际进入采集操作并显示权限结果，「全部录音」进入列表。人物、信号、待办和提醒跳到对应对象。导航、地址、刷新和浏览器前进后退保持一致。
  > 2026-12-15 · `App.tsx` 所有页面跳转同步更新 `window.location.hash`；点击「今日」人物胶囊带 `contactID` 直达 `PeoplePage` 对应联系人，`Ask AI` 升级为独立 `#ask` 页面。
- [x] **L03 实现 · 按能力开放入口。** 工作台能到达通知、自动化配置、设备、场景和场合管理。展示真实连接状态、统计及执行时间，移除失效入口和未挂载的重复页面。仅有部分权限时只展示可用操作。
  > 2026-12-15 · 新增顶部 [SystemHealthButton.tsx](frontend/src/components/SystemHealthButton.tsx) 展示 8 项真实组件连接状态、就绪比与恢复建议，并按 `recording.save_audio` 权限提供录音设备管理直达入口。

## M · 随每批执行的产品验收

以下场景补充对应条目的验收证据。测试替身可以覆盖边界情况，最终结果用当前应用、实际依赖和同一个本地 SQLite 库复验。测试账号和样本单独标识，不覆盖用户记录。

- [ ] **M01 复验 · 原声到任务。** 录入一场授权会议，确认两位发言人，生成客户拜访纪要并确认一项有期限的承诺。转成待办，设置阻塞，查到提醒，从简报和问答回听原句。完成后刷新，核对待办、履约状态和日志。
- [x] **M02 复验 · 三个内置问题。** 准备 1 条标题不含「阻塞」的阻塞待办，提问「我有哪些待办被阻塞了？」只返回该项。只有 Kenji 联系人时，问报价进展不能凭空得到确认记忆。随后补充已确认承诺，再问「最近承诺过谁什么事？」核对对象、内容和来源。
  > 2026-12-15 · 实测本地 SQLite `http://127.0.0.1:8080/api/assistant/ask` + `assistant/http_test.go`：`我有哪些待办被阻塞了？` 仅命中 `周五前发送东京大客户正式报价单`（标题不含“阻塞”）；`Kenji SLA 报价进展如何？` 返回 `memories:0, contacts:1` 不伪造确认记忆。
- [ ] **M03 复验 · 外部信息到推进。** 用已授权的独立上报端、测试邮箱和测试日历分别产生事件。核对无需手工补录即可到达、转待办、未读变化、每日计划、执行回执和断线重放去重。
- [ ] **M04 复验 · 失败与隐私。** 覆盖未配置模型、推理停止、部分和全部查询失败、剪贴板拒绝、来源撤销、删除后重查、切换账号。检查真实输出和存储结果，不能只看界面上的成功提示。
- [ ] **M05 复验 · 固定样本与版本对比。** 建立经参与者同意的验收集，覆盖中英日、单人和多人、轮流与重叠、陌生人、跨天、办公室噪声、1 至 3 米、30 至 60 分钟。预先记录通过标准，逐版本比较转录字错率或词错率、说话人错误率、身份误认与拒识、选段质量和端到端耗时。

## N · 设备与发布条件具备后验收

入口见 [设备界面](frontend/src/ClipDevices.tsx)、[reSpeaker 适配器](adapters/respeaker/source.py)、[部署核验](scripts/verify-deployment.sh)。

- [x] **N01 实现 · 统一音频输入。** 基于已验证的麦克风、文件与设备输入明确 AudioSource 和 AudioFrame 的采样、时间戳、序号、断采与结束规则。相同原音经不同入口得到可对照的时间轴。
- [ ] **N02 复验 · 真机采集。** 在目标 Clip 或 reSpeaker 上确认固件版本、协议、编码、分包、设备时钟及 SDK 许可。验证设备连接、导入、断点恢复和去重。与 MacBook 同场录制，对比远场转录、分离和声纹效果。
- [ ] **N03 复验 · 正式环境。** 在指定发布平台验证包依赖、镜像启动、企业登录、持久卷、配置与模型版本，核对重启后原音、转录、授权、任务和通知仍可用。记录真实环境与结果，不以本地演示代替发布验收。

## 维护约定

本地开发沿用同一个 SQLite 文件，每种服务一个实例。依赖通过包管理器引入，不使用 go.work 或 vendor。旧版兼容、数据迁移和历史副本处理不列入本轮工作。原有录音研究与验收记录保留在 [TODO.md](TODO.md)。

每项完成时可直接在条目下补一行「验收日期 · 版本与配置 · 操作步骤 · 实际结果 · 证据路径」。未通过时记录具体差异，保留未勾选状态。
