# Praxis 企业版功能复核与实施清单

本次对照 [PRAXIS_TODO.md](PRAXIS_TODO.md) 的 75 项验收条件，核对当前工作区的页面、接口、任务、Runtime 绑定、模型定义和推理代码。原清单的勾选保留不动。复核时间为 2026-12-15 08:57，上海时间。工作区尚无提交，检查期间也有其他修改，以下按复核时的源码记录。数据库观测固定在 08:49，未把后续改动当作已部署的结果。

**最先要处理的是误触录音、转录写库失败、导出权限和失效引用。** 本地已有录音、待办、进度日志和真实通知收件记录。采样时这场录音没有生成任何转录段，无法用它验证纪要、声纹和人物记忆。

## 先处理这六件事

1. **L02 防止误录。** [全部录音](frontend/src/pages/TodayHubPage.tsx#L367) 与开始录音共用 [启动回调](frontend/src/App.tsx#L527)。[startNow](frontend/src/RecordingCapture.tsx#L190) 直接调用 `setConsent(true)` 和 `start(true)`，跳过应用内同意检查。浏览器自身权限仍有效。拆开两个按钮，点击列表不得申请麦克风，明确勾选后才能采集。此项按源码确认，没有触发麦克风。
2. **D03 打通保存到转录。** [SenseVoice 配置](inference/models.py#L27) 无需独立标点组件，[Go 校验](backend/internal/domain/recording/transcript.go#L151) 接受两项都空，[写入代码](backend/internal/runtimebindings/recording/analyze.go#L210) 仍传空值，[模型定义](backend/model.json#L291) 却要求两项必填。开始阶段已提交 running，最终写入报错，原状态留在库里。统一可空规则，保留确实使用独立组件时的版本校验。写入失败也要记录原因和可重试状态。重试同一条录音后应只有一份转录，分段和回放时间一致。
3. **B02、B03 关闭导出缺口。** [角色字段权限](backend/model.json#L535) 禁止导出纪要正文，[纪要复制](frontend/src/NoteReview.tsx) 从可读列表拼正文，没有使用导出授权。只允许复制经过权限与来源校验的结果。用虚构姓名、别名、普通报价、电话和邮箱核对实际输出。
4. **K04、K06 修正流式问答。** [Ask AI 主页面](frontend/src/pages/AskAIPage.tsx#L421) 调用流式端点。[已有测试](backend/internal/httpapi/assistant/http_test.go#L186) 走普通问答，未触达同一条路径。两个入口复用来源过滤和错误判断。所有来源失败时应能重试，已失效原句不应被标成已确认。
5. **F01、F02 让模板真正生效。** 前端参数到达 HTTP 后，在 [生成任务](backend/internal/handlers/recording/note_generation.go) 处丢失，[下一批](backend/internal/runtimebindings/recording/note_generation.go) 也只传批号和尝试次数。直接传模板给模型层时普通请求已有差异，但证据重试又覆盖了场景提示。验收要比较五类请求内容、生成记录和断点续跑。
6. **J01、J04 对准真实收件人和投递结果。** [巡检](backend/internal/runtimebindings/todo/bindings.go#L295) 在找不到所有者时回退执行人，[铃铛查询](backend/internal/httpapi/todo/http.go#L488) 又自行拼提醒。先验证两个账号与系统巡检各自收到什么，再用收件记录驱动未读数。当前没有证据证明发生过误投。

## 复核口径

原清单勾选 34 项。其中 32 项还有具体缺口或验收范围不完整，A01、G02 能追到主要实现。未勾选的 E04、F03 已有主要逻辑，建议先补针对性验收。下表的阻断项包含两项依赖前置功能的综合验收，不重复计作独立缺失功能。

| 结论 | 项数 | 含义 |
| --- | ---: | --- |
| 阻断 | 3 | D03 有真实失败记录，M01、M03 依赖未齐 |
| 缺失 | 4 | H03、H04、J01、N01 的核心行为未接通 |
| 部分 | 51 | 已有代码，至少一条要求仍缺实现或缺完整验收 |
| 待验 | 13 | 主要缺场景验证，未据此判断功能失效 |
| 已有 | 4 | 主要路径在源码中可见，未据此宣称全部场景通过 |

## 复现与证据

- 只读检查本机 `data/praxis-local.db`。一条 11,158 毫秒的麦克风录音，录音和分析任务均停在 `running`。08:32:19 的开始操作成功，08:32:20 启动的后续操作为 `failed_terminal`，错误为 `backend.validation.required`，参数为 `punctuation_model_id`。转录、转录片段、纪要、行动项、人物记忆、声纹匹配均为 0。推理健康接口返回 `ok`，模型为 `iic/SenseVoiceSmall`。
- 同库有 2 条待办、3 条进度日志、1 条通知事件和 1 条收件记录。2 条动态的事件键以 `manual-` 开头。Agent 会话和运行计数均为 0。计数仅说明这份库的状态。自建问答路径可以调用模型而不产生 Runtime Agent 记录。
- 本轮选取的现有测试和前端类型检查通过。Go 覆盖 HTTP API 子包、组装、录音与待办处理器、待办领域，共 11 个包。前端规则脱敏、卡片和星标共 3 个文件 7 个用例通过。
- 另外用 Go overlay 临时加载下列 4 个 Go 反例，均复现预期外行为。问答测试使用项目的模拟引擎和模拟模型，不向外发送内容。没有重启服务、写入业务库或改动产品源码。

| 检查 | 输入与路径 | 观察 |
| --- | --- | --- |
| F01 | 分别以 sales、one_on_one、interview、memo 调用 QueueMeetingGeneration，读取排队对象 | 四个任务的 Template 都为空 |
| F02 | 绕过排队，直接给请求构造器传 sales 和 interview 两种模板 | 常规请求正文有差异，证据重试正文完全相同 |
| K04 | 正常录音下返回 superseded=true 的原句，经 search_recordings 进入 askStream | done 引用仍带旧句，fact_state 为 confirmed |
| K06 | 四类查询工具均报错，随后模拟模型正常结束 | 收到 done 和全零计数，未收到任何来源失败标识 |
| B02 | 直接调用 redactText，启用规则且只提供“张三”作为已知姓名 | 虚构姓名、邮箱和手机被替换，“小张”和“7800元”仍在输出中 |

## 逐项 TODO

每项编号链接到原验收条件。“原勾选”仅记录复核时的原始标记。下表按依赖分组，先处理上述六件事，再补承诺、自动同步、每日推进和端到端验收。

### A · 让本地环境可重复运行

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [A01](PRAXIS_TODO.md#L23) 统一启动入口 | 是 | 已有 | 统一脚本默认用 8080、18081 和单个 SQLite 文件，两个端口各见一个监听进程。占用端口时只测 TCP，尚未验证服务身份。 | [run-unified-local.sh L8](scripts/run-unified-local.sh#L8) · [run-local-praxis.sh L10](scripts/run-local-praxis.sh#L10) · [run-local-inference.sh L8](scripts/run-local-inference.sh#L8) |
| [A02](PRAXIS_TODO.md#L25) 本地登录 | 是 | 部分 | 当前库有指定管理员，免改密且有登录记录。启动脚本内置的默认密码与约定值不同。核对首次初始化和退出重登，保留现有库。 | [run-local-praxis.sh L58](scripts/run-local-praxis.sh#L58) · [PRAXIS_TODO.md L26](PRAXIS_TODO.md#L26) |
| [A03](PRAXIS_TODO.md#L27) 实际运行的版本 | 是 | 部分 | 统一入口可重建，但默认只看产物是否存在。README 仍引导到 PostgreSQL。更新说明，显示运行版本、构建来源和有效配置。 | [README.md L7](README.md#L7) · [run-local.sh L38](scripts/run-local.sh#L38) · [run-unified-local.sh L23](scripts/run-unified-local.sh#L23) |
| [A04](PRAXIS_TODO.md#L29) 分项健康状态 | 是 | 部分 | Agent 固定 ready，数据库只查列表就称读写正常，会议模型只看配置。分别验证服务可用性与最近任务成败，暴露 D03 这类写入失败。 | [status.go L54](backend/internal/httpapi/system/status.go#L54) · [status.go L88](backend/internal/httpapi/system/status.go#L88) · [status.go L138](backend/internal/httpapi/system/status.go#L138) |
| [A05](PRAXIS_TODO.md#L31) 模型配置生效 | 是 | 部分 | 健康接口可见 SenseVoice 和 385 条背景样本，已有模型请求实现。清单只记了问答结果，当前库无会议草稿。补齐同一版本生成、耗时和失败原因。 | [run-local-inference.sh L28](scripts/run-local-inference.sh#L28) · [meeting_model.go L411](backend/internal/integrations/recording/note_model.go) · [PRAXIS_TODO.md L32](PRAXIS_TODO.md#L32) |
| [A06](PRAXIS_TODO.md#L33) 故障恢复 | 否 | 待验 | 已有重启或超时后允许重试的判断。修好 D03 后覆盖加载、超时、重启，核对原音和唯一转录。 | [analysis_retry.go L38](backend/internal/domain/recording/analysis_retry.go#L38) · [httpapi/recording/transcript.go L224](backend/internal/httpapi/recording/transcript.go#L224) |

### B · 分享内容和成功提示必须可信

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [B01](PRAXIS_TODO.md#L39) 先消除错误保证 | 是 | 部分 | 仍显示“已脱敏文本”“自动沉淀”，即使规则漏掉敏感内容或记录由人手工确认。改为提示规则覆盖范围和人工复核。 | [quote-card-export.ts L130](frontend/src/lib/quote-card-export.ts#L130) · [RecordingTranscript.tsx L494](frontend/src/RecordingTranscript.tsx#L494) · [ContactMemories.tsx L115](frontend/src/ContactMemories.tsx#L115) |
| [B02](PRAXIS_TODO.md#L41) 真实脱敏 | 是 | 部分 | 已有正则和代称。纪要只收集负责人，卡片只带发言人，WAV 文件名未传人名。补齐别名映射、普通人民币金额、统一补遮及撤销。 | [MeetingReview.tsx L119](frontend/src/NoteReview.tsx) · [redaction.ts L80](frontend/src/lib/redaction.ts#L80) · [RecordingTranscript.tsx L534](frontend/src/RecordingTranscript.tsx#L534) |
| [B03](PRAXIS_TODO.md#L43) 选择范围和导出权限 | 是 | 部分 | 角色禁止导出纪要正文。前端取可读正文自行拼接，最多 20 页，只按草稿筛选。增加导出授权、有效来源检查和完整分页。 | [model.json L535](backend/model.json#L535) · [MeetingReview.tsx L100](frontend/src/NoteReview.tsx) · [MeetingReview.tsx L296](frontend/src/NoteReview.tsx) |
| [B04](PRAXIS_TODO.md#L45) 复制与图片 | 是 | 部分 | 卡片复用格式化函数，但两个按钮的默认标题不同，未展示处理后预览。纪要复制时重新取数。固定预览版本后复制或绘图，实测拒绝和重试。 | [quote-card-export.ts L48](frontend/src/lib/quote-card-export.ts#L48) · [RecordingTranscript.tsx L493](frontend/src/RecordingTranscript.tsx#L493) · [MeetingReview.tsx L137](frontend/src/NoteReview.tsx) |
| [B05](PRAXIS_TODO.md#L47) 精确音频导出 | 是 | 部分 | 有选区合并、30 秒上限、WAV 拼接和声音提示。按钮直接下载，缺整份成品预听。对实际输出逐段比对，现有测试主要验区间。 | [quote-card-export.ts L227](frontend/src/lib/quote-card-export.ts#L227) · [RecordingTranscript.tsx L534](frontend/src/RecordingTranscript.tsx#L534) · [quote-card-export.test.ts L4](frontend/src/lib/quote-card-export.test.ts#L4) |

### C · 个人记录的归属、授权与删除

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [C01](PRAXIS_TODO.md#L54) 明确个人数据范围 | 是 | 部分 | 个人角色已改按所有者授权，外部接入角色仍可全范围读来源、动态和待办。明确共享授权与目标人，验证不同用户的查询与写入。 | [model.json L588](backend/model.json#L588) · [model.json L613](backend/model.json#L613) |
| [C02](PRAXIS_TODO.md#L56) 统一身份边界 | 是 | 部分 | 问答经过权限中间件及 Runtime，仍有前端导出和定时投递身份缺口。用目标用户授权约束采集、导出、查询和投递。 | [assistant/http.go L102](backend/internal/httpapi/assistant/http.go#L102) · [todo/bindings.go L295](backend/internal/runtimebindings/todo/bindings.go#L295) · [MeetingReview.tsx L100](frontend/src/NoteReview.tsx) |
| [C03](PRAXIS_TODO.md#L58) 账号切换 | 否 | 待验 | 已有隔离脚本，问答历史按租户和用户分开，已读表用全局键。补同租户双账号、跨租户和退出重登的浏览器检查。 | [verify-owner-isolation.mjs L23](scripts/verify-owner-isolation.mjs#L23) · [ask-history.ts L15](frontend/src/lib/ask-history.ts#L15) · [NotificationBell.tsx L10](frontend/src/components/NotificationBell.tsx#L10) |
| [C04](PRAXIS_TODO.md#L59) 删除与撤权 | 否 | 部分 | 已有删除、声纹清理和待办来源失效提示。删除清单未列星标，已保存问答摘录未随来源逐条失效。核对撤权、删除、重试后的实际残留。 | [deletion.go L71](backend/internal/runtimebindings/recording/deletion.go#L71) · [todo/http.go L168](backend/internal/httpapi/todo/http.go#L168) · [ask-history.ts L35](frontend/src/lib/ask-history.ts#L35) |
| [C05](PRAXIS_TODO.md#L60) 后台清理与日志 | 否 | 待验 | 有后台分步删除和撤权清理。需注入存储故障，关页面后回读任务终态、残留记录、日志与回执。 | [deletion.go L26](backend/internal/handlers/recording/deletion.go#L26) · [handlers/recording/voiceprint.go L75](backend/internal/handlers/recording/voiceprint.go#L75) |

### D · 从采集到准确回听

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [D01](PRAXIS_TODO.md#L66) 两种输入 | 否 | 待验 | 本地有麦克风保存记录。尚需对 WAV、MP3、M4A、Opus 逐个验证标准化、时长、重启回放和排队。 | [RecordingCapture.tsx L100](frontend/src/RecordingCapture.tsx#L100) · [save.go L145](backend/internal/runtimebindings/recording/save.go#L145) |
| [D02](PRAXIS_TODO.md#L67) 连续录音 | 否 | 待验 | 有暂停、草稿、断采与恢复逻辑。当前单条录音约 11 秒，需 30 至 60 分钟实录验证断网、休眠、设备断开和回执丢失。 | [RecordingCapture.tsx L46](frontend/src/RecordingCapture.tsx#L46) · [replay-pcm-capture.mjs L73](scripts/replay-pcm-capture.mjs#L73) |
| [D03](PRAXIS_TODO.md#L68) 转录和说话人 | 否 | 阻断 | 后台操作终态失败，录音与任务仍为 running。对齐标点组件可空规则，写入失败也要落失败状态，再用同一条录音重试并验证分窗、说话人和分页。 | [models.py L207](inference/models.py#L207) · [domain/recording/transcript.go L152](backend/internal/domain/recording/transcript.go#L152) · [model.json L291](backend/model.json#L291) · [analyze.go L215](backend/internal/runtimebindings/recording/analyze.go#L215) |
| [D04](PRAXIS_TODO.md#L69) 录制中预览 | 否 | 待验 | 有预览队列与最终差异展示。修好 D03 后核对断线补齐、尾段、临时说话人与最终版本的替换。 | [CapturePreview.tsx L14](frontend/src/CapturePreview.tsx#L14) · [preview.go L64](backend/internal/httpapi/recording/preview.go#L64) |
| [D05](PRAXIS_TODO.md#L70) 所有来源精确定位 | 是 | 部分 | 问答和人物入口能传时间，待办只传录音 ID，工作台及待办回调都写死从 0 开始。补片段和时间并核对跨页高亮。 | [TodosPage.tsx L406](frontend/src/pages/TodosPage.tsx#L406) · [App.tsx L549](frontend/src/App.tsx#L549) · [App.tsx L583](frontend/src/App.tsx#L583) |
| [D06](PRAXIS_TODO.md#L72) 星标持久化 | 是 | 部分 | 服务端保存和空列表刷新已接。录制中星标存在组件状态与 ref，保存录音后才提交。删除失败被吞掉，列表仅取前 100。补草稿持久化和增删重试。 | [RecordingCapture.tsx L498](frontend/src/RecordingCapture.tsx#L498) · [recording-highlights.ts L154](frontend/src/lib/recording-highlights.ts#L154) · [highlights.go L48](backend/internal/httpapi/recording/highlights.go#L48) |
| [D07](PRAXIS_TODO.md#L74) 人工纠错 | 否 | 部分 | 编辑能标记旧片段，会议读查询已有过滤，问答工具仍可引用旧句。统一使用有效片段与版本，复核记忆、声纹和会议条目。 | [transcript_layout.go L90](backend/internal/runtimebindings/recording/transcript_layout.go#L90) · [meeting_citation.sql L10](backend/internal/runtimebindings/recording/note_citation.sql) · [agent_loop.go L845](backend/internal/httpapi/assistant/agent_loop.go#L845) |

### E · 中英日声纹与跨录音认人

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [E01](PRAXIS_TODO.md#L80) 授权登记 | 否 | 待验 | 授权、选段与登记处理都有代码。当前库无登记记录。补授权拒绝、低质量、加密保存与人物标注保留的真实验收。 | [handlers/recording/voiceprint.go L105](backend/internal/handlers/recording/voiceprint.go#L105) · [runtimebindings/recording/voiceprint.go L139](backend/internal/runtimebindings/recording/voiceprint.go#L139) |
| [E02](PRAXIS_TODO.md#L81) 多段比对 | 否 | 部分 | Go 会挑多个候选，最后仅发一个 probe。Python 能收 probes。接入同一实际说话人轨道的多段聚合，保存入选与剔除记录。 | [integrations/recording/voiceprint.go L61](backend/internal/integrations/recording/voiceprint.go#L61) · [integrations/recording/voice_match.go L176](backend/internal/integrations/recording/voice_match.go#L176) · [voice_match.py L110](inference/voice_match.py#L110) |
| [E03](PRAXIS_TODO.md#L82) 评测与实际推理一致 | 否 | 部分 | 实际可选单模型或双模型，评测另有四模型加权。固定同一批音频、模型标识和权重逐条对分，未部署方案标明实验。 | [models.py L139](inference/models.py#L139) · [evaluate_session_pooling_3runs.py L25](inference/evaluate_session_pooling_3runs.py#L25) |
| [E04](PRAXIS_TODO.md#L83) 身份决策 | 否 | 已有 | 有候选、复核、陌生、低分与小分差说明，确认动作单独执行。仍需实测冲突、质量拒绝、模型不可用及确认前不写人物。 | [domain/recording/voice_match.go L159](backend/internal/domain/recording/voice_match.go#L159) · [handlers/recording/voice_match.go L39](backend/internal/handlers/recording/voice_match.go#L39) · [VoiceMatchSuggestion.tsx L38](frontend/src/VoiceMatchSuggestion.tsx#L38) |
| [E05](PRAXIS_TODO.md#L84) 跨场景 | 否 | 待验 | 有跨录音比对与来源校验。需同人跨天、语言、设备、交叉说话及纠错后旧声纹退出比对的真实记录。 | [runtimebindings/recording/voice_match.go L129](backend/internal/runtimebindings/recording/voice_match.go#L129) · [handlers/recording/voiceprint.go L35](backend/internal/handlers/recording/voiceprint.go#L35) |
| [E06](PRAXIS_TODO.md#L85) 独立标定 | 否 | 部分 | 部分实验按真实 speaker 标签分组，另有实验用测试集中陌生人最高分算零误认召回。独立冻结阈值，再按实际分离轨道分语言验收。 | [evaluate_session_pooling_3runs.py L84](inference/evaluate_session_pooling_3runs.py#L84) · [evaluate_unified_100.py L104](inference/evaluate_unified_100.py#L104) |

### F · 会议纪要与行动项

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [F01](PRAXIS_TODO.md#L91) 模板贯通 | 是 | 部分 | 页面已传模板，创建任务和继续批次均丢失，结果也没模板字段。将模板贯穿任务、检查点、模型输入及结果键。 | [project-client.ts L461](frontend/src/project-client.ts#L461) · [handlers/recording/meeting_generation.go L28](backend/internal/handlers/recording/note_generation.go) · [runtimebindings/recording/meeting_generation.go L244](backend/internal/runtimebindings/recording/note_generation.go) |
| [F02](PRAXIS_TODO.md#L93) 模板真正改变内容 | 否 | 部分 | 模型请求已能追加场景指令，但上游丢模板。直接传入后常规请求有差异，证据重试又覆盖提示。保留场景要求，用同一输入对比五类结果。 | [domain/recording/meeting_generation.go L86](backend/internal/domain/recording/note_generation.go) · [meeting_request.go L19](backend/internal/integrations/recording/note_request.go) · [meeting_request.go L31](backend/internal/integrations/recording/note_request.go) |
| [F03](PRAXIS_TODO.md#L94) 来源校验 | 否 | 已有 | 已有来源摘要、发言人、证据变更和负责人约束。需用否定、假设、附和、无期限等反例复验模型和人工确认。 | [domain/recording/meeting_generation.go L153](backend/internal/domain/recording/note_generation.go) · [domain/recording/meeting_generation.go L751](backend/internal/domain/recording/note_generation.go) · [meeting_summaries.sql L12](backend/internal/runtimebindings/recording/note_summaries.sql) |
| [F04](PRAXIS_TODO.md#L95) 长会议生成 | 否 | 待验 | 已有批处理、临时失败续跑与单测。需针对长会真实超时、重启、无效响应、重复生成和人工修改验证。 | [meeting_generation_test.go L54](backend/internal/handlers/recording/note_generation_test.go) · [runtimebindings/recording/meeting_generation.go L221](backend/internal/runtimebindings/recording/note_generation.go) |
| [F05](PRAXIS_TODO.md#L96) 确认与下游使用 | 否 | 部分 | 草稿可编辑、确认、删除，但转待办只检查条目类型，来源变更也可点。补确认状态校验，以及确认后人物与问答同步。 | [MeetingReview.tsx L296](frontend/src/NoteReview.tsx) · [todo/handlers.go L25](backend/internal/handlers/todo/handlers.go#L25) · [agent_loop.go L864](backend/internal/httpapi/assistant/agent_loop.go#L864) |

### G · 个人待办与今日统计

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [G01](PRAXIS_TODO.md#L102) 会议行动项转待办 | 是 | 部分 | 按行动项先查再建，可处理串行重复。未见来源确认校验和按所有者加行动项的唯一约束，负责人仅拼进说明。补并发与回执丢失验收。 | [todo/handlers.go L25](backend/internal/handlers/todo/handlers.go#L25) · [todo/bindings.go L30](backend/internal/runtimebindings/todo/bindings.go#L30) · [model.json L501](backend/model.json#L501) · [MeetingReview.tsx L83](frontend/src/NoteReview.tsx) |
| [G02](PRAXIS_TODO.md#L104) 待办编辑 | 是 | 已有 | 已能区分未传、明确清空和新值，前端按本地时间处理。仍需跨时区、重开、提醒去除和清空回读验收。 | [todo/http.go L77](backend/internal/httpapi/todo/http.go#L77) · [todo/http.go L255](backend/internal/httpapi/todo/http.go#L255) · [TodosPage.tsx L168](frontend/src/pages/TodosPage.tsx#L168) |
| [G03](PRAXIS_TODO.md#L106) 状态与日志 | 是 | 部分 | 有状态机和真实日志。本地有 3 条日志，但推进接受调用方传的 actor_kind。服务端按执行身份确定操作者，复验全部状态转换和失败回滚。 | [todo.go L207](backend/internal/domain/todo/todo.go#L207) · [todo/http.go L280](backend/internal/httpapi/todo/http.go#L280) · [todo/bindings.go L321](backend/internal/runtimebindings/todo/bindings.go#L321) |
| [G04](PRAXIS_TODO.md#L108) 全量统计 | 是 | 部分 | 已独立查阻塞和汇总。汇总最多 20 × 100 条。改为按授权聚合或遍历至结束，验证早期阻塞及超过上限的统计。 | [todo/http.go L370](backend/internal/httpapi/todo/http.go#L370) · [TodayHubPage.tsx L83](frontend/src/pages/TodayHubPage.tsx#L83) |
| [G05](PRAXIS_TODO.md#L110) 今日优先事项 | 是 | 部分 | 评分和原因已做。候选仅最近 20 条加阻塞 20 条，可能漏掉更早的非阻塞逾期项，也无履约状态。对全量活跃项排序。 | [TodayHubPage.tsx L84](frontend/src/pages/TodayHubPage.tsx#L84) · [TodayHubPage.tsx L103](frontend/src/pages/TodayHubPage.tsx#L103) |

### H · 人物档案、承诺与会前简报

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [H01](PRAXIS_TODO.md#L117) 人物管理 | 是 | 部分 | 有分页、搜索、编辑、停用和删除。初始联系人不在本页时会选中第一人。按 ID 单独加载，验证同名与跨页跳转。 | [PeoplePage.tsx L70](frontend/src/pages/PeoplePage.tsx#L70) · [PeoplePage.tsx L98](frontend/src/pages/PeoplePage.tsx#L98) |
| [H02](PRAXIS_TODO.md#L119) 自动提取记忆 | 否 | 部分 | 新增按请求提取候选的接口，仅取前 100 句。模型结果按片段 ID 匹配，未校验引用原文。缺转录和标注完成自动触发、人员归属、候选落库与去重。 | [workflows.go L385](backend/internal/httpapi/assistant/workflows.go#L385) · [workflows.go L492](backend/internal/httpapi/assistant/workflows.go#L492) · [person_memory.go L14](backend/internal/handlers/recording/person_memory.go#L14) |
| [H03](PRAXIS_TODO.md#L120) 结构化承诺 | 否 | 缺失 | 已有会议行动项和文本记忆。缺承诺双方、期限、来源、状态与关联待办的结构化记录，以及改期、撤回、转述语义。 | [model.json L64](backend/model.json#L64) · [model.json L134](backend/model.json#L134) · [ContactMemories.tsx L56](frontend/src/ContactMemories.tsx#L56) |
| [H04](PRAXIS_TODO.md#L121) 履约跟踪 | 否 | 缺失 | 待办状态只描述本人的任务。缺独立履约状态、跨会议更新、变更历史和争议复核。 | [todo.go L207](backend/internal/domain/todo/todo.go#L207) · [model.json L487](backend/model.json#L487) |
| [H05](PRAXIS_TODO.md#L122) 人物画像 | 否 | 部分 | 可查看备注和已确认记忆。缺有来源的偏好、模型建议及冲突对照，补逐项修订、删除。 | [PeoplePage.tsx L305](frontend/src/pages/PeoplePage.tsx#L305) · [ContactMemories.tsx L73](frontend/src/ContactMemories.tsx#L73) |
| [H06](PRAXIS_TODO.md#L123) 会前 30 秒简报 | 是 | 部分 | 只看当前页第一条记忆并显示确认时间，正则把“方案”“报价”等也标为重要承诺。按实际互动时间聚合全部有效来源和待履约记录。 | [ContactMemories.tsx L24](frontend/src/ContactMemories.tsx#L24) · [ContactMemories.tsx L55](frontend/src/ContactMemories.tsx#L55) · [ContactMemories.tsx L77](frontend/src/ContactMemories.tsx#L77) · [ContactMemories.tsx L110](frontend/src/ContactMemories.tsx#L110) |

### I · 外部 Agent、邮件、会邀与实时动态

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [I01](PRAXIS_TODO.md#L130) 真实连接配置 | 否 | 部分 | 目录点击只预填来源表单。页面校验只传 ID，启用的来源默认返回就绪。IMAP 分支只验证 TLS。补账号授权、目标用户和真实拉取验证。 | [model.json L460](backend/model.json#L460) · [SourcesPage.tsx L66](frontend/src/pages/SourcesPage.tsx#L66) · [connectors.go L71](backend/internal/httpapi/contextsync/connectors.go#L71) · [connectors.go L118](backend/internal/httpapi/contextsync/connectors.go#L118) |
| [I02](PRAXIS_TODO.md#L131) 外部 Agent 上报 | 否 | 部分 | 有上报接口、来源启用检查和事件重放判断。缺独立投递端与目标授权联验。事件只按键查重，过期时间仅排除负值。补来源维度与过期、撤权测试。 | [contextsync/handlers.go L33](backend/internal/handlers/contextsync/handlers.go#L33) · [contextsync.go L190](backend/internal/domain/contextsync/contextsync.go#L190) · [ContextInboxPage.tsx L189](frontend/src/pages/ContextInboxPage.tsx#L189) |
| [I03](PRAXIS_TODO.md#L132) 邮件自动同步 | 否 | 部分 | 邮件接口接收调用方传入的 raw_messages，解析并写动态。缺授权邮箱增量取信、游标、重连和原文链接。导入读 duplicate，动作返回 replayed，且单封出错直接跳过。 | [connectors.go L146](backend/internal/httpapi/contextsync/connectors.go#L146) · [connectors.go L186](backend/internal/httpapi/contextsync/connectors.go#L186) · [contextsync/handlers.go L18](backend/internal/handlers/contextsync/handlers.go#L18) |
| [I04](PRAXIS_TODO.md#L133) 会邀自动同步 | 否 | 部分 | 已能按请求读 ICS 内容或 URL，每次序号变化都生成新事件，取消时尝试归档新条目。缺日历账号自动同步、重复规则和时区处理、改期覆盖与撤销提醒。 | [connectors.go L242](backend/internal/httpapi/contextsync/connectors.go#L242) · [connectors.go L293](backend/internal/httpapi/contextsync/connectors.go#L293) · [connectors.go L367](backend/internal/httpapi/contextsync/connectors.go#L367) |
| [I05](PRAXIS_TODO.md#L134) 动态实时更新 | 否 | 部分 | 页面已订阅 SSE，后端仅在进程内保留最近 200 条，缓冲满会跳过。来源只取前 100。补持久补读、断线对账与来源分页。 | [contextsync/http.go L145](backend/internal/httpapi/contextsync/http.go#L145) · [stream.go L60](backend/internal/httpapi/contextsync/stream.go#L60) · [ContextInboxPage.tsx L97](frontend/src/pages/ContextInboxPage.tsx#L97) · [SourcesPage.tsx L51](frontend/src/pages/SourcesPage.tsx#L51) |
| [I06](PRAXIS_TODO.md#L135) 动态处理 | 否 | 部分 | 转待办会锁定动态、写待办、日志和关联，并有事件发布。缺从待办回原动态、跨页刷新及失败与重放验收。 | [contextsync/handlers.go L124](backend/internal/handlers/contextsync/handlers.go#L124) · [contextsync/http.go L401](backend/internal/httpapi/contextsync/http.go#L401) · [TodosPage.tsx L397](frontend/src/pages/TodosPage.tsx#L397) |

### J · 真实通知与逾期巡检

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [J01](PRAXIS_TODO.md#L141) 接通真实收件箱 | 否 | 缺失 | 真实通知事件和收件记录已存在。铃铛使用的查询仍用待办和动态临时生成，每类最多 10 × 100 条，查询出错直接停止扫描。接入持久收件与投递结果。 | [todo/http.go L488](backend/internal/httpapi/todo/http.go#L488) · [todo/http.go L547](backend/internal/httpapi/todo/http.go#L547) · [NotificationBell.tsx L47](frontend/src/components/NotificationBell.tsx#L47) |
| [J02](PRAXIS_TODO.md#L142) 已读与定位 | 是 | 部分 | 前端写已读失败时忽略错误，后端收据放在内存，重启丢失，仅按提醒 ID 判断，重复阻塞可能不再提示。补持久化、分页、新版本和对象定位。 | [todo/http.go L433](backend/internal/httpapi/todo/http.go#L433) · [todo/http.go L466](backend/internal/httpapi/todo/http.go#L466) · [NotificationBell.tsx L76](frontend/src/components/NotificationBell.tsx#L76) |
| [J03](PRAXIS_TODO.md#L144) 巡检覆盖全部到期项 | 是 | 部分 | 已用游标，最多 20 批、每批 100 条，完成与取消项在读出后排除。改为查询阶段排除终态并扫描到末页。 | [todo/bindings.go L263](backend/internal/runtimebindings/todo/bindings.go#L263) |
| [J04](PRAXIS_TODO.md#L146) 按所有者投递 | 是 | 部分 | 从 owner_id 或 created_by 读所有者，库列为 owner_user_id、create_by。为空就回退执行人，日期按 UTC。应显式投影所有者并核对实际投递、去重和失败。 | [todo/bindings.go L295](backend/internal/runtimebindings/todo/bindings.go#L295) · [todo/bindings.go L341](backend/internal/runtimebindings/todo/bindings.go#L341) · [todo/handlers.go L143](backend/internal/handlers/todo/handlers.go#L143) |
| [J05](PRAXIS_TODO.md#L148) 调度状态可查 | 是 | 部分 | 后端确有上海 09:00 计划和补跑策略，页面直接写固定时间。缺从调度记录读下次执行、最近结果、失败明细及收件回执。 | [schedules.go L24](backend/internal/schedules/todo/schedules.go#L24) · [NotificationBell.tsx L105](frontend/src/components/NotificationBell.tsx#L105) · [NotificationBell.tsx L155](frontend/src/components/NotificationBell.tsx#L155) |

### K · Ask AI 与每日自动推进

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [K01](PRAXIS_TODO.md#L155) 同一条真实会话链路 | 否 | 部分 | 已注册 Agent。Ask AI 自行解析流，工作台另走普通请求，问答历史存本地。缺统一 SDK 会话、运行记录、可续接游标和跨端恢复。 | [agents.go L80](backend/internal/agents/work/agents.go#L80) · [AskAIPage.tsx L421](frontend/src/pages/AskAIPage.tsx#L421) · [WorkHubPage.tsx L50](frontend/src/pages/WorkHubPage.tsx#L50) · [ask-history.ts L35](frontend/src/lib/ask-history.ts#L35) |
| [K02](PRAXIS_TODO.md#L156) 结构化查询工具 | 否 | 部分 | 已有状态筛选和历史输入，逾期在取前 20 条后判断。流式工具无进度日志或结构化承诺查询。补时间、对象、负责人筛选与歧义追问。 | [agent_loop.go L282](backend/internal/httpapi/assistant/agent_loop.go#L282) · [agent_loop.go L664](backend/internal/httpapi/assistant/agent_loop.go#L664) |
| [K03](PRAXIS_TODO.md#L157) 跨来源检索 | 是 | 部分 | 各来源可查且按类型与 ID 去重。联系人先取前 10 再按 ID 过滤，转录和纪要仅取 8 和 6 条，工具未查询行动项。补范围约束、联合检索和相关性排序。 | [agent_loop.go L163](backend/internal/httpapi/assistant/agent_loop.go#L163) · [agent_loop.go L735](backend/internal/httpapi/assistant/agent_loop.go#L735) · [agent_loop.go L825](backend/internal/httpapi/assistant/agent_loop.go#L825) |
| [K04](PRAXIS_TODO.md#L159) 每条引用可验证 | 是 | 部分 | 有录音状态与记忆证据查询。已替换旧片段仍能以 confirmed 返回，记忆查不到证据仍可能入选。补原句状态、证据版本及失效过滤。 | [agent_loop.go L793](backend/internal/httpapi/assistant/agent_loop.go#L793) · [agent_loop.go L845](backend/internal/httpapi/assistant/agent_loop.go#L845) · [model.json L432](backend/model.json#L432) |
| [K05](PRAXIS_TODO.md#L161) 有依据的回答 | 是 | 部分 | 模型调用和工具检索已实现。引用集合按工具返回项汇总，未逐条校验结论。待办和动态点击只到列表。补结论到证据的绑定与定位。 | [agent_loop.go L212](backend/internal/httpapi/assistant/agent_loop.go#L212) · [AskAIPage.tsx L644](frontend/src/pages/AskAIPage.tsx#L644) |
| [K06](PRAXIS_TODO.md#L163) 区分空结果和故障 | 是 | 部分 | 流内记录了来源错误，但两处 done 均未携带来源状态。全源失败仍可能正常结束。补可识别错误、部分失败提示与重试。 | [agent_loop.go L212](backend/internal/httpapi/assistant/agent_loop.go#L212) · [agent_loop.go L266](backend/internal/httpapi/assistant/agent_loop.go#L266) · [agent_loop.go L621](backend/internal/httpapi/assistant/agent_loop.go#L621) |
| [K07](PRAXIS_TODO.md#L165) 每日计划与实际推进 | 否 | 部分 | 已有按请求生成计划的接口，读取最近 50 条待办和 30 条动态，忽略读取错误。定时任务仍只有逾期巡检。补按用户定时执行、承诺、全量活跃项和来源错误。 | [workflows.go L91](backend/internal/httpapi/assistant/workflows.go#L91) · [workflows.go L102](backend/internal/httpapi/assistant/workflows.go#L102) · [schedules.go L16](backend/internal/schedules/todo/schedules.go#L16) |
| [K08](PRAXIS_TODO.md#L166) 执行控制与回执 | 否 | 部分 | 新计划执行接口要求确认，但回执存内存，动作键可省略。流式问答的创建工具仍直接写入，每次随机生成键。统一确认、撤销、持久回执与幂等。 | [workflows.go L47](backend/internal/httpapi/assistant/workflows.go#L47) · [workflows.go L245](backend/internal/httpapi/assistant/workflows.go#L245) · [agent_loop.go L950](backend/internal/httpapi/assistant/agent_loop.go#L950) |

### L · 今日工作台与导航

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [L01](PRAXIS_TODO.md#L172) 首页状态 | 是 | 部分 | 各区并行加载，但当前仅渲染联系人分区错误，部分失败被展示为空或退回局部计数。除完成与分析中外均显示待处理。补各区错误与独立重试。 | [TodayHubPage.tsx L92](frontend/src/pages/TodayHubPage.tsx#L92) · [TodayHubPage.tsx L388](frontend/src/pages/TodayHubPage.tsx#L388) · [TodayHubPage.tsx L444](frontend/src/pages/TodayHubPage.tsx#L444) |
| [L02](PRAXIS_TODO.md#L174) 操作与导航一致 | 是 | 部分 | “全部录音”和“开始录音”共用回调，自动置同意并开始采集。拆开入口，保留明确同意。把具体对象和时间写入可恢复导航。 | [TodayHubPage.tsx L220](frontend/src/pages/TodayHubPage.tsx#L220) · [TodayHubPage.tsx L367](frontend/src/pages/TodayHubPage.tsx#L367) · [App.tsx L527](frontend/src/App.tsx#L527) · [RecordingCapture.tsx L190](frontend/src/RecordingCapture.tsx#L190) |
| [L03](PRAXIS_TODO.md#L176) 按能力开放入口 | 是 | 部分 | 有设备与铃铛入口。工作台分支禁用目录路由，缺自动化和通知目标页映射。按每项权限接入场景、场合、调度与详情页。 | [App.tsx L235](frontend/src/App.tsx#L235) · [App.tsx L397](frontend/src/App.tsx#L397) · [AutomationsPage.tsx L10](frontend/src/pages/AutomationsPage.tsx#L10) |

### M · 随每批执行的产品验收

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [M01](PRAXIS_TODO.md#L183) 原声到任务 | 否 | 阻断 | 转录写入失败，模板、结构化承诺和履约流程仍有缺口。修复后用同一场双人会议验证原声到待办再到履约、日志与回听。 | [analyze.go L215](backend/internal/runtimebindings/recording/analyze.go#L215) · [MeetingReview.tsx L300](frontend/src/NoteReview.tsx) |
| [M02](PRAXIS_TODO.md#L184) 三个内置问题 | 是 | 部分 | 现有记录覆盖阻塞和联系人两个问题，测试调用普通 ask。缺第三个已确认承诺问题，以及三个问题通过主页面流式入口的验收。 | [PRAXIS_TODO.md L185](PRAXIS_TODO.md#L185) · [http_test.go L134](backend/internal/httpapi/assistant/http_test.go#L134) · [http_test.go L159](backend/internal/httpapi/assistant/http_test.go#L159) |
| [M03](PRAXIS_TODO.md#L186) 外部信息到推进 | 否 | 阻断 | 当前两条动态的事件键均为手工生成格式。需完成账号自动同步和每日推进，再用独立上报、邮箱、日历验证投递和重放。 | [ContextInboxPage.tsx L189](frontend/src/pages/ContextInboxPage.tsx#L189) · [connectors.go L146](backend/internal/httpapi/contextsync/connectors.go#L146) · [schedules.go L16](backend/internal/schedules/todo/schedules.go#L16) |
| [M04](PRAXIS_TODO.md#L187) 失败与隐私 | 否 | 待验 | 现有普通问答失败用例不能覆盖主页面流式请求。补模型停用、全源失败、剪贴板拒绝、撤权、删除及切号的端到端检查。 | [http_test.go L186](backend/internal/httpapi/assistant/http_test.go#L186) · [AskAIPage.tsx L421](frontend/src/pages/AskAIPage.tsx#L421) |
| [M05](PRAXIS_TODO.md#L188) 固定样本与版本对比 | 否 | 待验 | 已有多套独立评测和基线工具。仍需统一授权样本和版本记录，固定阈值，覆盖中英日、噪声、长会、陌生人及端到端耗时。 | [README.md L575](README.md#L575) · [evaluate_session_pooling_3runs.py L84](inference/evaluate_session_pooling_3runs.py#L84) |

### N · 设备与发布条件具备后验收

| 原项目 | 原勾选 | 结论 | 现状与下一步 | 源码定位 |
| --- | --- | --- | --- | --- |
| [N01](PRAXIS_TODO.md#L194) 统一音频输入 | 否 | 缺失 | 设备端有 ClipPCMFrame 和读取器，浏览器另有采集逻辑。未见麦克风、文件和设备共用的帧时钟、序号、缺口与结束契约。 | [source.py L23](adapters/respeaker/source.py#L23) · [RecordingCapture.tsx L23](frontend/src/RecordingCapture.tsx#L23) |
| [N02](PRAXIS_TODO.md#L195) 真机采集 | 否 | 待验 | 有设备管理和读取代码。需要指定真机与固件验证连接、断点、回执去重，以及与 MacBook 同场效果。 | [ClipDevices.tsx L20](frontend/src/ClipDevices.tsx#L20) · [source.py L33](adapters/respeaker/source.py#L33) |
| [N03](PRAXIS_TODO.md#L196) 正式环境 | 否 | 待验 | 有部署和身份验证脚本。此轮仅核对本地开发环境，正式平台、企业登录、卷、模型与重启恢复仍需现场验收。 | [verify-deployment.sh L1](scripts/verify-deployment.sh#L1) · [verify-deployment-identity.mjs L1](scripts/verify-deployment-identity.mjs#L1) |
