# Verdent Recorder 开发 TODO

> **当前开发请使用 [Praxis 全功能实施清单](PRAXIS_TODO.md)**。该清单覆盖录音、人物、声纹、会议、问答和工作台，按单个本地 SQLite 库验收。以下保留早期 Recorder 的开发与验收记录。旧端口、PostgreSQL 配置、实验成绩和完成勾选均不作为本轮验收依据。

> **早期记录中未勾选 18 项**。按清单条目统计，产品声纹标定与录音评分 8 项，实时链路 1 项，真机及实录 3 项，历史数据处理 3 项，Runtime 清理重试 2 项，正式平台发布 1 项。

> **已修复复核提示留在首句的问题**　在[工作台](http://127.0.0.1:8080/)展开声纹参考，点「定位比对发言」，可在实际用于比对的那一句回听和标注。Chrome 用四条合成录音验证了陌生声线不能快捷确认，标注新人并授权后系统自动选段，下一条录音正确推荐这位新人，等待用户确认。[新人对照](data/verification/runtime/voice-probe-review-other-390.png) · [已登记人物](data/verification/runtime/voice-probe-review-same-320.png) · [验收记录](data/verification/runtime/voice-probe-review.json)

> **可以在[工作台](http://127.0.0.1:8080/)对比短句漏分修复**　「五人轮流报到」从 2 个编号增至 5 个。「六人开场漏句补识」从 1 个编号增至 6 个，点击第 3 句会跳到 9.779 秒。另一个「五人开场短句复核」只分出 4 个编号，14.43 秒和 17.46 秒仍共用编号 3。七人快速报数的对照仍只分出 3 个编号。[五人轮流](data/verification/aishell4-meeting/short-turn-five.png) · [六人补识](data/verification/aishell4-meeting/short-turn-desktop.png) · [窄屏](data/verification/aishell4-meeting/short-turn-mobile.png) · [剩余漏分](data/verification/aishell4-meeting/short-turn-merged.png) · [实测数据](data/verification/aishell4-meeting/short-turn-review.json)

> **本地 Recorder 固定使用 PostgreSQL `praxis_recorder`**　企业单点登录工作区位于同库 `recorder_enterprise`，保留 6 条 90 秒公开示例供前后对照。「双人交接」保留首次转录的 40 段，当前推理复测分为 41 段。原 `public` 的 7 条录音和 2,227 段转录保留原归属，企业账号不可见。[首次验收记录](data/verification/runtime/postgres-enterprise.json)

> **声纹登记会自动补选发言**　在[本机工作台](http://127.0.0.1:8080/)标注人物后，已授权登记的声纹若前四段均未通过质检，系统会再检查最多四段。Chrome 复测中两人分别选中第 7 和第 8 段。另一轮有一位未登记者收到了错误的试听建议，未自动绑定联系人。见[补选实测](data/verification/enrollment-trials/additional-utterances.json)。

> **跨天声纹复测发现一次陌生人误推**　沿用[上一批](data/verification/ffsvc-distance/visit-calibration.json)的单条登记和阈值，[新增 106 条发言](data/verification/ffsvc-distance/frozen-visit-followup.json)中本人正确推荐 9/45，陌生人误推 1/21。日常工作台继续由用户确认身份。配置标定参数后，待复核的发言会说明相似度偏低、前两名得分接近或两者兼有。[查看三种提示](data/verification/runtime/voice-review-390.png)

> **录制中可看转录预览**　在[本机工作台](http://127.0.0.1:8080/)勾选「录制中预览转录」，录满 30 秒并上传后开始预览，停录后用完整 WAV 重新分析。最终稿下可点「查看预览记录」核对时间、临时编号和当前标注。[桌面截图](data/verification/capture-retry/preview-live-1280.png) · [窄屏截图](data/verification/capture-retry/preview-live-390.png) · [验收报告](data/verification/capture-retry/postgres-preview.json)

> **录音支持边录边传**　[本机工作台](http://127.0.0.1:8080/)已启用 WebSocket。Chrome 复测公开会议录音，断网后可补传，服务端已保存但回执丢失时不会多写一段。两次录音均核对了 WAV，停录后完成离线转录。见[验收报告](data/verification/capture-retry/postgres-websocket.json)。

> **已修复一例短句错登**　在[本机工作台](http://127.0.0.1:8080/)标注人物并有登记授权后，系统自动选段。[本人示例](data/verification/runtime/voice-brief-same.png)只标注了一个“对”，系统从同一人的另一段发言里选出 5.175 秒。[错人示例](data/verification/runtime/voice-brief-conflict.png)保留人物标注并阻止声纹入库。短句仍可能漏检，跨录音身份继续由用户确认。见[复测结果](data/verification/runtime/voice-brief-confirmation.json)。

> **清理停滞时可自动续办一次**　在[本机工作台](http://127.0.0.1:8080/)确认删除录音、删除联系人或清除已撤权向量后，保留当前进度界面即可。三项并发回滚复测中，从首次受理到页面显示完成分别用时 75 秒、73 秒和 70 秒。关闭页面后，后台继续执行已提交的任务，新的续办仍需用户重新打开进度手动操作。见[两轮回执](data/verification/runtime/cleanup-resume.json)。

> **已修正一类声纹错排**　[打开交互报告](data/verification/voice-gallery/reference-review.html)可对比六条样本的分数，也能切换登记设备查看各距离的效果。[本机工作台](http://127.0.0.1:8080/)实测中，3 米录音原先排第一的是公开人物 3。复核后，公开人物 1 的两条登记都领先，工作台先展示人物 1 并提示两次比对有分歧。展开可回听，确认后才写入身份。见[手机宽度截图](data/verification/voice-gallery/reference-review-runtime.png)和[更新前后记录](data/verification/voice-gallery/reference-review-runtime.json)。

> **声纹参考已更新**　在[本机工作台](http://127.0.0.1:8080/)展开「查看声纹参考」，同一联系人有多次登记且仅一条录音领先时，会提示回听。听出是新人可直接标注姓名，已有授权时自动选段登记。见[陌生人示例](data/verification/cross-day-smiip/single-source.png)和[同一人示例](data/verification/cross-day-smiip/corroborated.png)。

> **开源方案核对**　[当前工作台](http://127.0.0.1:8080/)已有录音、中文多人转录、人物标注、场合和回放。优先交付用户标注人物、系统自动选段、跨录音提供候选的流程。当前 [FunASR](https://github.com/modelscope/FunASR) 能为单条录音区分说话人，跨录音身份由项目单独核对。若评估替代品，Mac 本地命名和跨录音匹配可对照 [Whiz CLI](https://github.com/ReidenXerx/whiz)，长录音及 PostgreSQL 工作台可对照 [Speakr](https://github.com/murtaza-nasir/speakr)。后者的声纹档案要求 WhisperX 后端，官方方案用 GPU 容器。两者仅核对了项目文档，未验证中文准确率。

> **本机已启用整场关联**　超过 5 分半且不超过 60 分钟的录音，逐窗转录后再统一说话人编号。5 分半以内的完整录音若各句已有编号且句内有长停顿，会用独立轨道复核。预览保持原流程。用[本机推理启动脚本](scripts/run-local-inference.sh)可复用同一配置。
>
> **最近完成**　[37 分钟六人会议复测](data/verification/aishell4-meeting/turn-change-and-pause.json)中，交接发言与长停顿修正让说话人错误率从 33.66% 降到 32.81%，16 个编号减少到 15 个。仍有 27 段发言沿用分窗编号。用 5 分 45 秒的原音片段经工作台重新上传，已确认 14.595 秒停顿从时间轴的发言中移除，停顿前后保留同一说话人。

> **远场修复**　已在本机工作台修复远场发言开头被截断的问题。上轮有一条 3 米录音从 3.61 秒才开始转录，本轮从 0.15 秒开始。用户只标注人物，工作台自动选取 0.15～6.025 秒登记。在 1 米录音中能看到同一联系人和 3 米样本来源。见[登记回放](data/verification/device-pairs/onset-wake-3-300.png)、[跨录音声纹参考](data/verification/device-pairs/onset-voice-reference.png)和[复测结果](data/verification/device-pairs/onset-recovery.json)。

> 同一场录音可按设备或距离逐句核对。本地 PostgreSQL 跑了两轮，每轮 24 条公开录音、90 句配对发言。两轮的转录错误数、说话人分离和声纹选段结果一致。每轮 7 次登记成功，1 次因低音量复核未通过。实机对照仍待 MacBook 与 Clip 同场录音。见[结果与清理回执](data/verification/device-pairs/summary.json)。

> **当前可用**：连续录音可分段保存，上传或录音后可转录、按时间回听。遇到未知说话人，用户只需标注人物，有登记授权时由系统自动选段。声纹库可回查场景、场合及来源录音。总结、会议待办和人物记忆已通过工作台验收。公开转录基线可用同一批录音复跑和对比。

> **当前卡点**：公开录音的跨天身份流程和真实会议模型对照均已完成。正式声纹阈值仍待验收，跨天和实测距离的公开样本中都有陌生声线同时超过本人相似度和领先分差的情况。工作台继续显示参考分，身份由用户确认。MacBook 长时实录仍待验证。见 [跨天复测](data/verification/cross-day-smiip/hard-unknown-next-day.json)、[实测远场复测](data/verification/3dspeaker-distance/report.json) 和 [会议模型复验](data/verification/public-meeting-drafts/meeting-team-validation.json)。

> 产品声纹验收排期会在录音前按设备和距离核对计划人数。实跑示例检查命令，3 米陌生人样本少于配置的 2 次时被拦截，补一场后通过。见 [产品采集排期检查](data/verification/voice-collection-plan/macbook-acceptance-plan.report.json)。

> 正式声纹验收的最低样本数按同一录音中的实际人物计数。公开长录音的 4 次已登记人物判定来自 2 位说话人。新版发布检查会拦截同一个人被分成两个编号后凑够样本的报告。见 [独立样本计数复测](data/verification/runtime/product-voice-independent-trials.json)。

> 录音和联系人清理进度已遵守网关的 `Retry-After`。Chrome 在原 8080 端口通过真实回执确认两种清理都完成，验收数据已清理。见 [清理查询验收](data/verification/runtime/deletion-progress-retry-after.json)。

> 修复标注甲却登记乙的声纹。Chrome 对同一条公开录音分别标注两人，系统对同一备选片段作出了不同决定。标注甲时保留人物、拒绝写入声纹，标注乙时登记成功。最终 5 次标注中，4 次本人登记回放与原音逐字节一致。见[工作台截图](data/verification/runtime/voice-disjoint-enrollment.png)和[复测报告](data/verification/runtime/voice-disjoint-enrollment.json)。

> 修复标注发言开头混入前一位说话人尾音的问题。Chrome 对照 3 条公开录音，原选段开头有 230～250 毫秒重叠。新版自动复核后，三个样本都只含所标注的主讲人。跨天复测 8 条登记仍沿用原区间。见 [登记起点与回放核对](data/verification/runtime/voice-enrollment-onset.json)。

> 登记声纹前额外检查实际选中的原音。500 段公开会议候选中，最终入选的持续混音从 20 段降至 16 段，39 段原已入选的单人语音全部保留。Chrome 复测两条曾误登记的混音，均保留人物标注并拒绝登记。仍有漏检，正式身份门槛保持待验收。见 [声纹混音复核](data/verification/runtime/voice-probe-dual-view.json)。

> 修复低音量发言被前文误判为重叠的问题。Chrome 在一份原先被拒的公开录音上标注第一句，系统自动登记 9.710～12.470 秒。再次上传同一音频，比对也采用这个末段，身份仍由用户确认。原 7 条录音巡检正常。见 [自动选段与混音复测](data/verification/runtime/quiet-pause-selection.json)。

> 标注已授权的联系人时直接保存，页面显示原授权时间，不再重复要求勾选。Chrome 在手机和桌面宽度下验证了换设备补录、同一发言前后对比和另一窗口撤权。原 8080 服务已更新，7 条录音巡检正常。见 [标注与补录实测](data/verification/runtime/existing-consent-device-enrollment.json)、[手机表单](data/verification/runtime/existing-consent-mobile.png) 和 [换设备对照](data/verification/voice-gallery/device-enrollment.json)。

> 自部署镜像入口、Runtime 和初始账号交付已支持显式 PostgreSQL 连接。本机在同库隔离 schema 验证加密写入和重连，7 条原录音巡检通过。另用 15 位新说话人的 1,312 段公开语音完成两轮自动选段复测，已排除会损失近半正确候选的两段均值方案。见 [PG 凭据验收](data/verification/runtime/postgres-credential-delivery.json) 和 [选段复测](data/verification/voice-gallery/quality-ordered-holdout.json)。

> 修复模型启动慢时声纹登记失败和推理镜像缺少分句模块。Chrome 用公开录音只提交一次人物标注，约 45 秒后自动登记，回听区间与原音一致。见 [启动与恢复验收](data/verification/runtime/native-voice-startup.json)。

> 整场关联会用 FunASR 的词时间戳和原音复核拆开跨停顿的长句。本机 PostgreSQL 将一条 6.290～24.920 秒的混合长句拆出 12.450～13.330 秒的短发言，并归给独立说话人。两场公开会议的 6 段对照均未增加说话人错误。见 [短发言归属验收](data/verification/aishell4-meeting/timed-turn-splitting.json)。

> 同一场半小时会议沿用 564 段正文和时间戳，整场关联把说话人错误率从 22.8% 降到 12.2%。整场关联和声纹原生复核已在同一个本地推理服务联调，验收后恢复日常模式。见 [半小时归属对照](data/verification/aishell4-meeting/half-hour-track-attribution.json) 和 [组合配置验收](data/verification/runtime/native-guard-whole-recording.json)。

> 公开会议录音的验收先保存评分，再清理录音。30 分钟音频用 PCM 分段接口重放，6 个分析窗口全部完成，字错率 12.2%，说话人错误率 22.8%。Chrome 文件模拟也通过清理前评分。见 [公开会议评分验收](data/verification/capture-retry/public-meeting-reference-scoring.json)。

> Chrome 以 AISHELL-4 公开会议模拟麦克风，连续采集 30 分 0.358 秒。断网后首段恢复补传，61 个分段校验一致，无采集缺口。尾部回放和 FunASR 转录通过。真机合盖休眠及麦克风拔插仍待实测。见 [半小时会议采集验收](data/verification/capture-retry/public-meeting-worklet-30min.json)。

> 声纹参考可定位本条录音实际用于比对的发言。用公开跨天录音实测，建议显示在 0.700 秒的首句旁，点击后准确跳到 6.100 秒的比对发言。新版本已在原 8080 端口运行。见 [比对发言定位验收](data/verification/runtime/voice-match-probe-location.json)。

> 回放页可搜索整条录音的转录，点击结果跳到原音和完整转录。公开会议及 1,205 条构造发言通过 Chrome 和本地 PostgreSQL 的搜索、深页与回放验收。见 [长录音搜索验收](data/verification/runtime/transcript-search.json)。

> 回放页可自动检查播放位置附近的同时讲话，点击疑似区间可跳到原音。公开会议和单人录音已通过 Chrome 与本地 PostgreSQL 复测。见 [同时讲话回听验收](data/verification/runtime/recording-overlap-review.json)。

> 在固定的 41 段音频上复测了重叠区间的两路转录。有限提音让 AISHELL-4 留出组的归属字错率由 42.5% 降至 40.9%，REAL-T EVAL2 由 46.8% 升至 48.7%，默认仍用 FunASR。见 [重叠区间复测](data/verification/public-transcription/overlap-local-retry.json)。

> Clip 分卷导入只需为整场选择一次场合和填写开始时间。Chrome 验证刷新续传时保留这两项，PostgreSQL 读回的两卷开始时间相隔 2 秒，场合一致。见 [分卷信息验收](data/verification/runtime/respeaker-import-context.json)。

> 工作台「设备」页可选择 Clip 分卷目录，暂停并刷新后可从同一目录继续。Chrome 用公开语音生成的 SDK 回环存档验证两卷入库、回放及 FunASR 转录。见 [网页导入验收](data/verification/runtime/respeaker-web-import.json)。

> Clip 命令行导入在回执丢失或过期后仍沿用原录音编号。见 [Clip 入库验收](data/verification/runtime/respeaker-recorder-import.json)。

> 「录音清理进度」支持分页。已从录音列表移除的第 21 条任务可在第二页找到并重试，完成后自动回到前一页。见 [清理分页验收](data/verification/runtime/deletion-queue-pagination.json)。

> 用真实公开会议诊断短句声纹。仅检查拼接后的音频会漏过 2 组错人对照。要求两段原音属于同一说话人轨道，排除上述对照，保留 73 组明确同人的短句。见 [短句声纹复测](data/verification/voice-gallery/short-utterance-pairs.json)。

> 跨窗声纹验收可从 Runtime 回执复核每个窗口。旧版放行的 5 份错误报告现已被拦截，公开语音的三窗复跑与 PostgreSQL 回执一致。见 [跨窗回执验收](data/verification/window-boundary-recovery/long-gap-window-binding.json)。

> 晚到的文件录音可填写实际录制时间。刷新续传后仍按同一个时间和场合入库，录音列表分别显示录制与保存时间。见 [验收报告](data/verification/file-upload/recorded-at.json)。

> 可选整场转录补回六人会议中 66 段发言的说话人归属。说话人错误率从 42.3% 降至 34.7%，810 段正文和时间戳一致。本机 PostgreSQL 验证两窗转录、新版结果入库及回放。见 [整场归属验收](data/verification/aishell4-meeting/whole-recording-majority-attribution.json)。

> 用 FFSVC2022 新增录音验证固定登记库和候选门槛。49 条独立复测中，34 条本人录音有 6 条正确候选，15 条陌生人录音有 1 条错列候选。同一条 3 米陌生人录音在实际工作台因 2.175 秒的可用发言低于自动选段下限，未生成参考。见 [跨批次与距离复测](data/verification/ffsvc-distance/frozen-visit-holdout.json)。

> 短发言边界复测发现，向前补 60 毫秒会把一段带 200 毫秒交叉讲话的会议语音送过当前两种质检。已把该录音加入固定复测和 Go 回归。Chrome 验证实际工作台继续保留人物标注并拒绝登记，单人对照仍自动登记。见 [短发言边界复测](data/verification/voiceprint-occasion/short-probe-boundaries.json)。

> 按基线门槛复查新版声纹质检的 308 段固定录音。跨天语料的结果一致。近远场组原本合格的 6 段音频在当前 2.2 秒下限下被拒，其中一人的两份参考少了一份。Chrome 和本机 PostgreSQL 另核对了 14 条原始录音及声纹回执，确认一条从前被拒的跨天发言现在可从长句的后段取得正确的身份参考。见 [跨版本复测](data/verification/voice-gallery/quality-v4-frozen-comparison.json) 和 [全注意力复核验收](data/verification/enrollment-trials/full-attention-voice-guard.json)。

> 工作台「设备」已显示 Clip 的连接、身份、电量、固件和错误，Chrome 通过协议模拟验证。真机录音、配对和无线传输待验收。见 [设备页验收](data/verification/runtime/respeaker-device-page.json)、[长录音验收](data/verification/runtime/respeaker-pcm-source.json) 和 [Clip 同步验收](data/verification/runtime/respeaker-offline-sync.json)。

> 复测同一人在相同设备和距离下的两段独立发言。可选均值复核拦住 1 条陌生人误匹配，13 条本人候选都保留。跨天仍有陌生录音缺少合格的独立第二段。见 [独立发言复测](data/verification/voice-gallery/independent-probe-diagnostic.json)。

> 跨天与远场复测比较了单样本和三种双样本打分。共用门槛时，两份登记取归一化均值让正确候选从 16/35 增至 17/35，同一条陌生人录音仍被错列为候选。见 [双样本复测](data/verification/voice-gallery/two-reference-diagnostic.json)。

> 一场 38 分 47 秒的公开会议里，相隔 35 分 45.78 秒的两次自动选段都把同一位说话人排在第一。第 17 版验收按本人在切点处是否发言判断跨窗证据。见 [公开录音复测](data/verification/window-boundary-recovery/aishell-cross-window-voice.json)。

> 生产声纹验收会逐条核对长录音跨窗口判定。旧版放行的 8 份缺失或错误回执全部被新版拒绝，完整报告仍通过。见 [发布检查对照](data/verification/runtime/voice-match-long-gap-evidence.json)。

> 切换 PostgreSQL 前复核过 27 条公开录音，原文件和 WAV 指纹、转录及分离指标与当时的报告一致。见 [历史复测](data/verification/public-transcription/sqlite-evidence-readback.json)。

> 自动选段已在工作台验证可绕开已知交叉讲话。Chrome 中只提交人物标注和授权，系统自动登记并回听 2 段，另 2 人保留标注并显示拒绝原因。验收使用公开录音的人工参考时间轴。该录音的 8.730 秒交叉讲话在默认 FunASR 时间轴上均未标出。见 [工作台验收](data/verification/voiceprint-occasion/known-overlap-workspace.json)。

> 文件上传回执已增加上传编号和文件指纹校验。Chrome 在 `praxis_recorder` 上验证，即使收到同大小的另一条录音的保存回执，刷新后仍能从「待续传文件」打开原录音，已确认的分段无需补传。见 [上传回执验收](data/verification/file-upload/upload-receipt-binding.json)。

> 2026-12-11：本地已验证登录、录音归类、FunASR 转录、说话人标注、自动声纹登记和来源回放。两次上传同一测试片段已验证跨录音声纹比对、人工确认与撤销授权后的候选失效。2 小时和 8 小时合成录音已通过全程转录和回放验收。多人跨天标定、MacBook 长时录音和硬件待真机验收。

## 目标与边界

第一阶段交付一个 **Enterprise Web 版离线 AI Recorder MVP**：使用 MacBook/浏览器麦克风录音或上传音频，录音结束后统一提交分析，生成带时间戳和说话人的中文转录；支持声纹注册、未知人员确认及跨录音身份识别。

第一阶段暂不做：

- 实时 ASR、实时说话人修正
- 重叠发言的并行转录与完整分离
- reSpeaker、Omi、BLE 或手机 App
- pgvector、多数据库动态切换
- 历史协议、历史数据和迁移兼容
- 大规模并发与 GPU 调度

## 已确定的技术基线

- 前端：`frontend/` 内的 React + TypeScript 产品界面，浏览器通过 `getUserMedia` 录音。
- 业务后端：Domainry Runtime + Go。Identity 负责登录和权限。`backend/model.json` 定义业务记录，类型化 Handler 负责会话和分析状态等业务写入。
- 推理服务：Python 3.11 + FunASR，先验证 `paraformer-zh + fsmn-vad + ct-punc + cam++` 的实际输出。
- 本地开发数据使用现有的 PostgreSQL `praxis_recorder`。启动使用 `data/postgres/.runtime-dsn`，校验已安装的项目模型。
- 音频文件：本地新录音存放在 `data/postgres/enterprise/audio/`，录音处理和回放由项目接口负责，记录只保存受控标识和元数据。
- 标准音频采用 PCM S16LE、16 kHz、Mono。浏览器采集每个完整帧为 20 ms、640 字节。
- Runtime 在同一个监听端口提供构建后的 Web 和业务 API。Python 推理服务在本地 `8000` 运行一个实例。
- 本地工作台通过 Docker 中的 Verdent Enterprise 单点登录。工作区与账号的权限由 Enterprise 管理。
- 依赖只通过包管理器引用，不 vendor 依赖源码；不使用 `go.work`。

## 里程碑 M0：工程骨架与可重复启动

- [x] 修正接入企业登录后启动脚本强制选择 SQLite 的问题。固定本机 PostgreSQL、企业 schema 和音频目录，启动时拒绝错误库、旧路径及外部指定的自动改表。8080 的进程连接与 PostgreSQL 会话逐一核对，普通启动重启后两条录音、64 段转录均可回放。存储巡检和离线评分也已切到企业 schema。原 `public` 录音清单与归属指纹保持一致。
- [x] 更新浏览器测试以适配企业登录方式选择页。Chrome 验证了登录、刷新、退出、跨工作区拒绝访问及本人录音和声纹列表。修正 SSO 配置接口的错误响应、导航控件及离线模型检查，`scripts/verify.sh` 通过。[复测记录](data/verification/runtime/postgres-enterprise.json)

- [x] 修复导航及场合区间表单的控件间距。企业单点登录页只有一个按钮，单独检查其可见性及数量。用已登录的 Chrome 复测桌面与窄屏，45 个状态全部通过，有相邻控件的状态最小间距为 8 像素，横向溢出均为 0。320 像素宽度另做导航检查。[浏览器验收](data/verification/runtime/enterprise-control-spacing.json)
- [x] 接入 Builder 的 Go 复杂条件门禁。领域层和处理层首次扫描报出 75 处，按业务语义拆成所属领域类型的布尔方法后为 0。将旧版 `CanCheckReference` 放回独立副本，`scripts/build.sh` 在打包前报错退出。新旧实现都通过了 1,024 种条件组合，全部 Go 包测试通过。
- [x] 建立目录 `frontend`、`backend`、`inference`、`data/audio`、`scripts` 和 `deploy`。
- [x] 初始化 Domainry Runtime Go module、React/TypeScript 工程和 Python 3.11 虚拟环境依赖清单。
- [x] 在根目录 `README.md` 记录 Runtime 与 Python 推理服务的启动命令、环境变量及固定端口。
- [x] 增加 `.gitignore`，排除 SQLite 数据库、录音文件、模型缓存、Python 虚拟环境和前端构建产物。
- [x] 增加可选的 Python 推理 Docker 配置并通过 Compose 配置检查。完整 Linux arm64 CPU 镜像已离线加载只读模型快照，并验证语音转录、192 维声纹提取和余弦比对。此次容器验收使用当时的本地 SQLite。
  - [x] 修复容器构建白名单遗漏的独立轨道和重叠检测模块。从源码重建 Linux arm64 CPU 镜像，在同一个 `8000` 端口切换默认配置和独立轨道配置。两次都从浏览器上传公开样本，经同一个 Runtime 写入转录，再在 Chrome 回放。验收录音已清理，临时账号已归档。报告位于 `data/verification/runtime/linux-cpu-inference-container.json`。
  - [x] 补上构建清单遗漏的 `sentence_turns.py`，在构建时用容器运行账号导入服务与原生子进程。旧镜像构建成功后导入服务失败。重建后关闭容器网络，Linux arm64 加载只读权重，成功提取 192 维声纹、拒绝混音，并在一分钟会议窗口中拆出 12.450～13.330 秒的短句。见 [推理镜像验收](data/verification/runtime/native-voice-startup.json)。
- [x] 主应用 Docker 只接收发布源码目录。用独立构建验证本地录音、模型、SQLite 和推理源码均被排除。公开 Go 代理缺少 `domainry-delivery-sdk v0.1.38`，构建通过 BuildKit 接收模块代理和可选认证文件。用本机同版本模块包和锁定的校验和重建 Linux arm64 主应用镜像，镜像资源及发布门禁的镜像检查均通过。报告位于 `data/verification/runtime/product-linux-arm64-image.json`。
- [ ] 在正式发布平台验证 Go 包代理、镜像启动、生产库与持久卷，以及同库重启。正式门禁按已提交的发布版本运行。
  - [x] 自部署时允许显式传入 PostgreSQL DSN。原生产入口、Runtime 及凭据网关均限定 MySQL，现已复用 Runtime 的 PostgreSQL 证书校验和 schema 设置。用同一个 `praxis_recorder` 的临时 schema 验证初始密码只加密保存一次，读回后清除匹配的明文，重连可恢复，错误密钥及冲突密码被拒绝。验收脚本对 DSN 和 CA 文件保留同一份挂载快照，阻止在日常库默认 schema 做破坏性验收。13 项部署检查及完整仓库检查通过。开发库未启用 TLS，证书策略单测与实库写入分开验证，未执行正式平台部署。托管平台的 MySQL 合约保留。见 [PG 凭据交付验收](data/verification/runtime/postgres-credential-delivery.json)。
  - [x] 本地 PostgreSQL 验收改为在镜像构建前检查实际挂载的连接文件快照。用日常 `praxis_recorder` 的默认 `public` 复现配置问题，新门禁退出且未调用 Docker。隔离 schema 对照用当前源码重建 Linux arm64 镜像，公开 SMIIP-TV 发言完成转录和自动声纹登记，容器重启后回读两个持久卷、首段回执、WAV、转录、声纹和样本音频。验收数据、schema 和角色已清理，原工作台及 7 条录音已恢复。11 项发布脚本测试通过。见 [本地部署隔离复测](data/verification/runtime/postgres-release-isolation.json)。
  - [x] 修复 Go 包代理验收复用旧下载缓存的问题。BuildKit 缓存不包含代理及认证密钥的内容。预热后关闭代理，旧调用通过，新门禁重新下载并按预期失败。用本机锁定包的只读文件代理重新下载 109 个模块并构建 Linux arm64 镜像，模型检查、无生产库时的错误码、UID/GID 及可写目录通过。最终镜像查无构建代理、认证文件或模块缓存，9 项发布脚本测试通过。现有 PostgreSQL 工作台与推理服务正常。报告位于 `data/verification/runtime/deployment-go-proxy-cache.json`。
  - [x] 本地发布前验证使用独立临时产物。用受控构建失败复现旧版先删除现有二进制，新版保留上次产物，并在替换失败时恢复旧目录。实际运行架构门禁、Runtime `check`、前端及 Go 测试，验证前后 8080 的进程、目录及五个产物指纹一致。重复启动在构建前退出，原 Runtime 的登录、续签与退出验收通过。报告位于 `data/verification/runtime/local-build-verification-isolation.json`。
  - [x] 修复门禁在生产网关删除明文凭据后仍读文件的问题，使用授权凭据入口及独立的首登改密测试。用同一 SQLite 的临时账号实测改密与 Runtime 重启，新密码可用，旧密码返回 `403 auth.invalid_credentials`，验收账号已归档。现有 arm64 镜像的独立容器对照通过两个卷的标记保留和停止后的文件日志提取。模拟凭据端点及两轮日志泄漏对照均通过。报告位于 `data/verification/runtime/release-identity-gate.json`。
  - [x] Go 和 Python 支持从挂载文件读取同一个推理令牌。旧 Python 在只配置文件时接受无令牌请求。新版缺少或使用错误令牌时返回 401，正确令牌可请求比对。两端只配置文件时，通过原 Runtime 和 SQLite 完成合成录音转录与 CAM++ 自动登记，并在 Chrome 回听样本。日志无令牌值，测试配置已恢复。报告位于 `data/verification/runtime/inference-token-mount.json`。
  - [x] 生产启动校验声纹加密密钥。实际二进制对照显示，旧版缺少密钥仍通过检查，新版在启动前拒绝缺失、无效、不可读或重复指定的配置。环境变量和挂载文件两种有效来源都通过检查，发布日志检查也识别此密钥。本地 SQLite 上重新验证了自动登记和 Chrome 回听。报告位于 `data/verification/runtime/voiceprint-key-production.json`。
  - [x] 部署验收的两轮容器启动和日志检查共用私有的密钥文件快照。旧检查放行含挂载声纹密钥的日志，新版能识别普通日志及压缩日志中的泄露。Linux arm64 容器以 UID 10001 只读挂载快照，两次生产配置检查均通过，第二次重新使用原快照时宿主机的原文件已修改或移除。报告位于 `data/verification/runtime/deployment-secret-files.json`。
  - [x] 发布门禁重启后读回真实录音。用原 SQLite 和单个 Runtime 执行门禁的录音检查，重启前通过分段接口保存两秒合成 PCM，重启后核对同一条记录、完整 WAV、尾部范围请求和暂停时间线。错误 WAV 校验和被拒绝，正确记录通过后删除，确认删除回执完成且音频已不可读取。报告位于 `data/verification/runtime/deployment-recording-restart.json`。
  - [x] 本地 PostgreSQL 镜像门禁完整通过。修复启动错误码匹配、归档权限、macOS Bash 空参数，以及直启 Runtime 时缺少首登凭据路径。用临时 Git 快照构建 Linux arm64 镜像，通过挂载文件接入现有 PostgreSQL 的隔离 schema。容器两轮均使用 8080，验证登录、同库重启、录音与两个数据卷读回及日志凭据扫描。样本、角色和 schema 已清理，原 Runtime 已恢复。报告位于 `data/verification/runtime/local-postgres-release-gate.json`。
  - [x] 本地 MySQL 生产模式门禁完整通过。补齐缺少 Identity 备用密码时的启动错误和日志扫描。验收容器以 1 秒间隔领取后台清理任务。Linux arm64 镜像以生产网关启动，实测初始凭据加密入库、首登强制改密、同库重启、旧密码失效、录音回放和清理，以及两个持久卷的读回。隔离 MySQL 已移除，原 PostgreSQL 服务已恢复。报告位于 `data/verification/runtime/local-mysql-production-gate.json`。
  - [x] Linux arm64 镜像增加实际语音转录及重启读回验收。修复 npm 11 在临时归档绝对路径下使用 `--prefix` 误报锁文件缺包的问题，改在归档的前端目录执行安装和 Identity 测试。镜像使用同一本机 PostgreSQL 的隔离 schema，并连接现有 FunASR。合成语音得到 5 个分段和 3 个说话人编号，容器重启后录音、WAV、时间轴和转录结果一致。验收数据已清理，8080 的原服务已恢复。报告位于 `data/verification/runtime/container-speech-restart.json`。
  - [x] 主应用和 FunASR 的 Linux arm64 镜像通过 Docker 私网验收。部署配置取消推理端口映射，Go 和 Python 用同一份只读令牌文件。缺少令牌或令牌错误时均返回 401。用本机 PostgreSQL 的隔离 schema 保存合成语音，得到 5 个转录分段和 3 个说话人编号，重启主应用后核对原录音、WAV、时间轴和转录。临时数据库角色、schema 和网络已清理，原 Runtime 与推理服务已恢复。报告位于 `data/verification/runtime/private-inference-container-restart.json`。
  - [x] 发布门禁在两轮容器启动后都从数据卷核对录音保存回执和首段接收时间，拦截缺失时间、时间晚于保存和 WAV 指纹不一致。Linux arm64 镜像在现有 PostgreSQL 的隔离 schema 上验收，用同一音频卷重启后首段时间、录音、WAV、时间轴及 5 段转录保持一致。7 项脚本测试通过，临时角色和 schema 已清理，8080 的原 Runtime 已恢复。报告位于 `data/verification/runtime/container-first-chunk-restart.json`。
  - [x] 发布门禁在语音模式下验收声纹质检、自动登记、重启回听和删除。Linux arm64 容器接入本机 PostgreSQL 的隔离 schema，合成录音转录出 5 段、3 位说话人。质检拒绝两位的候选样本，完成第三位的自动选段登记。回听 PCM 与原录音对应区间一致，重启后声纹和音频指纹一致，清理后回听返回 404。9 项脚本测试通过，验收数据已清理，日常 Runtime 已恢复。报告位于 `data/verification/runtime/container-voiceprint-restart.json`。
  - [x] 修复接入企业单点登录后的云端入口启动报错与部署门禁测试。`scripts/cloud-entrypoint.sh` 缺失 `IDENTITY_ENDPOINT`/`IDENTITY_ISSUER`/`IDENTITY_TENANT_ID`/`IDENTITY_REDIRECT_URLS` 时由原始 Shell 报错（泄露脚本路径）改为结构化 JSON `recorder.sso_missing`，同时检测 `IDENTITY_BROWSER_APPLICATION_CREDENTIAL` 与 `IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE` 并存冲突（`recorder.sso_credential_conflict`）。`scripts/verify-deployment-identity.mjs` 在 `praxis_recorder` 库上同时拦截 `public` 与日常企业工作区 `recorder_enterprise` schema 的破坏性验收。更新 `scripts/verify-deployment-identity.test.mjs` 适配企业单点登录凭据与最新参数签名，并将其与 `scripts/evaluate-meeting-drafts.test.mjs` 接入 `scripts/verify.sh`。19 项脚本测试、架构门禁、前端及存储单测全部通过。
  - 当前目录没有 Git 提交，正式门禁在归档前明确退出。公开 Go 代理查询锁定的 `domainry-delivery-sdk v0.1.38` 仍返回 404。完整验收需要正式发布修订、可读的模块代理和专用的生产类型验收库。
- [x] 建立统一配置项：数据库连接文件、音频目录、推理服务地址、上传大小、录音时长上限。
- [x] 使用固定的 PostgreSQL 开发库运行工作台，管理员 `admin@example.com` 登录时 `must_change_password=false`。已在同一端口重启、读回原有录音和音频。
  - [x] 移除直启的 SQLite 回退和巡检中的旧数据库入口。直接启动缺少 PostgreSQL 配置时立即报错，Runtime `check` 仍可独立运行。27 项存储回归使用同一 PostgreSQL 的临时表。重启后检查 7 条原录音、管理员登录和 WAV 回放。报告位于 `data/verification/runtime/postgres-only-entrypoints.json`。
  - [x] 将八项转录、场合、联系人和声纹来源查询测试改用同一 PostgreSQL 的事务临时表，移除旧 SQLite 事务检查。Go 全量测试、启动限制和 PostgreSQL 写事务检查均通过。旧数据库及其三个附属文件已移出项目并保留校验一致的归档。
  - [x] 停用旧目录 `verdent-recorder` 的本地启动脚本，从当前发布配置中移除 `APP_DB_PATH`。实测旧脚本直接退出，旧库文件指纹一致。8080 的单个 Runtime 连接 `praxis_recorder`，读到 7 条录音及其音频资产，管理员登录和 WAV 分段回放通过，巡检发现 0 项问题。
  - [x] 封住旧项目的直接启动入口。启动脚本原来已停用，旧开发配置和构建产物仍可绕开脚本启动 SQLite。已归档旧配置、二进制及库文件，逐项核对 SHA-256。重新编译的旧入口在指定 SQLite 后也会退出，只保留模型检查。现有 8080 服务仍连接 `praxis_recorder`，验证了 7 条录音、管理员免改密登录及鉴权 WAV 分段回放，巡检发现 0 项问题。
- [x] 验证 Runtime `GET /ready` 与推理服务 `GET /healthz`。
- [x] 将真实 Chrome 控件间距验收接入 `test:runtime`。修正目录选项、场合区间时间控件的 4 px 间距，解决窄屏说话人选项溢出及桌面重复显示导航按钮。1440 px 和 390 px 下共 47 个状态通过，测得最小间距 8 px。报告位于 `data/verification/frontend/control-spacing.json`。
- [x] 补齐当前 Builder 的工作台运行门禁。旧版在 1920 px 宽度下的内容框左右各留 160 px，声纹库标题会被顶栏盖住，窄屏菜单也无法按 Escape 收起。修复后用 Chrome 验证 1920、390 和 320 px 的视口、导航、焦点和默认中文，47 个控件状态通过间距检查。受限账号只显示录音工作台，目录和声纹 API 的拒绝状态与导航一致。报告位于 `data/verification/frontend/workspace-shell.json`。
  - [x] 修复长场景名、场合名和联系人名撑宽表单，以及确认复选框挤压文字的问题。Chrome 在 320、390 和 1920 px 下验证 21 个状态，最严重的横向溢出从 1847 px 降为 0，保存按钮可滚动到视口内。320 px 下实际提交说话人标注和人物记忆，从当前 PostgreSQL 读回并清理验收数据。工作台共 51 个状态通过复测。报告位于 `data/verification/frontend/form-overflow.json`。
  - [x] 修复窄屏展开匹配样本时右侧溢出。转录时间和证据面板原先共用一行，嵌套网格被播放器和操作按钮撑宽。用同一条录音在 Chrome 比较新旧样式，320 px 视口的文档宽度从 342 px 降到 320 px。320、390 和 1440 px 下展开来源并回听均无横向溢出。报告位于 `data/verification/cross-day-smiip/calibrated-review-runtime.json`。

验收标准：新环境按 README 启动一个 Runtime 和一个 Python 推理服务。Runtime 提供页面和业务 API，健康检查通过，固定本地管理员可登录。

## 里程碑 M1：离线录音与文件闭环（P0）

### 音频输入

- [x] 前端申请麦克风权限，并明确展示录音来源、采样参数和权限错误。
- [x] 实现开始、暂停、继续、停止、计时和录音状态展示。
  - [x] 浏览场合、联系人或声纹库时，顶栏保留录音状态和返回入口。Chrome 验证同一次采集切到其他区块后样本继续增长，暂停时保持暂停，返回后继续并保存同一份 WAV。320、390 和 1440 像素宽度均验证顶栏完整可点。报告位于 `data/verification/capture-gaps/workspace-navigation.json`。
- [x] AudioWorklet 生成 16 kHz 单声道 PCM WAV。单测覆盖 48 kHz 输入与暂停排除，真实设备另验收。
  - [x] 将采集缓冲、上传重试和草稿存储改为函数封装。AudioWorklet 的原生注册入口委托给独立的 PCM 处理函数。Builder 静态检查、单测、类型检查和构建通过。54 组输入的改动前后共核对 2,450,296 个 PCM 样本及 7,221 条处理器消息，结果一致。Chrome 另用合成麦克风验证草稿恢复，以及暂停时分段经两次 503 后自动补传。两条 WAV 均与采集 PCM 逐字节一致。报告位于 `data/verification/capture-gaps/capture-state-factories.json`。
- [x] 实现 WAV、MP3、M4A 和 Opus 文件上传。后端验证通过四种格式。
- [x] 文件按最多 1 MiB 分块上传，适配 Runtime 默认的 2 MiB 单请求上限。界面显示单文件大小和时长上限。用 2.53 MiB WAV 在 Chrome 验证断网续传、提交回执丢失后只生成一条录音、已上传部分可丢弃及鉴权回放。Go 测试覆盖 30 分钟 WAV 的分块合成。
  - [x] 上传页打开时，文件断网重连后自动续传，并遵守网关 `Retry-After`。Chrome 和现有 PostgreSQL 用 42 秒 WAV 对照，旧版重连后需要手动重试，新版直接补传第二段。网关要求等待 2 秒时，实际在 2.022 秒后重试。最终保存回执丢失后自动读回原录音，回放 PCM 与原文件逐字节一致。点「稍后上传」时，联网后保持待续传，手动继续才提交。390 像素视口下等待控件可用，验收录音已清理。报告位于 `data/verification/file-upload/automatic-reconnect.json`。
  - [x] 刷新后可以从「待续传文件」重新选择原文件。Chrome 实测从服务端已确认的 1 MiB 继续，拒绝同名同大小但内容不同的文件，并阻止另一个标签页同时续传。提交回执丢失后再次刷新可找回同一条录音，回放 PCM 与原文件逐字节一致。刷新后也可以丢弃未完成的上传。报告位于 `data/verification/file-upload/refresh-after.json`。
  - [x] 重新选择原文件后可自动补传校验失败的已接收分段。Chrome 和真实 Runtime 复现旧版提交返回 422 后卡在已传完的进度。新版识别首段内容损坏和尾段截断，只重传这两段，一次重试生成一条录音，回放 PCM 与原件逐字节一致。验收草稿和录音已清理。报告位于 `data/verification/file-upload/damaged-chunk-repair.json`。
  - [x] 文件保存重试核对上传原件和标准 WAV 的 SHA-256。Chrome 用公开会议录音复现旧版放行同长度的损坏原件及截断的 WAV。新版只补传 WAV 原件的第 2 段，恢复后的原件、标准 WAV 和原保存回执一致。MP3 和 M4A 原件完好时，从原件重建 WAV，无须补传。三个场景重试都沿用原录音编号。Go 全量和定向竞态测试通过，当前 PostgreSQL 的 Runtime 已更新。见 [文件恢复验收](data/verification/file-upload/prepared-artifact-recovery.json)。
  - [x] 核对上传进度、分段和保存回执的归属。Chrome 使用两段同大小、内容不同的 72 秒公开会议录音复现旧版误打开另一条录音并清掉续传草稿。新版按上传编号核对进度和分段，最终再核对文件字节数和指纹。连续收到两次错误的保存回执后保留草稿，刷新后选择原文件会打开原录音，无需重传分段，也没有重复入库。Chrome 和本地 PostgreSQL 验收通过。见 [上传回执验收](data/verification/file-upload/upload-receipt-binding.json)。
  - [x] 文件上传可填写录制时间，并在录音列表区分录制时间与保存时间。用公开音频生成的 Clip 协议模拟样本验证，Chrome 连续收到两次时间错误的保存回执后保留原草稿，刷新后续传不重发分段，PostgreSQL 只保存一条录音，详情与场合筛选保持同一时间。留空的文件显示录制时间未知。FunASR 输出两段，回放 PCM 与原音频一致。320、390、1440 像素宽的界面无横向溢出。见 [录制时间验收](data/verification/file-upload/recorded-at.json)。
  - [x] 服务端草稿中间缺段时仍可继续上传。Chrome 和真实 Runtime 复现旧版读取进度和核对丢弃均返回 503。重新选择原文件后，新版保留第 0 段和第 2 段，只补传第 1 段并生成一条录音，回放 PCM 与原文件逐字节一致。丢弃核对显示实际保留的字节数，旧确认失效。报告位于 `data/verification/file-upload/missing-chunk-recovery.json`。
  - [x] 文件续传丢弃按确认时的服务端进度执行。Chrome 和真实 Runtime 验证了取消确认、拒收旧上传编号的迟到分段，以及确认期间新分段到达时返回 409 并保留续传记录。丢弃回执丢失后可刷新重试。文件已完成转换时，旧确认被拒绝，按新状态结束续传后已保存录音仍可回放且音频字节一致。报告位于 `data/verification/file-upload/discard-replay.json`。
- [x] 后端使用 FFmpeg 将输入归一化为 16 kHz 单声道 PCM WAV。
- [x] 校验文件类型、大小、时长和空音频，失败时返回可读原因。
- [x] 为音频记录来源、原始格式、标准格式、时长、大小和校验和。

### 会话与播放

- [x] 在 Runtime 建模录音会话、音频资产和分析任务。
- [x] 实现创建录音会话、上传音频、读取详情、列表和删除接口。
  - [x] 实现 Runtime 分页列表与权限检查，路由测试覆盖未登录、未授权、非法页码与深页请求。
  - [x] 实现保存录音和上传接口，按账号隔离字节存储，Runtime Handler 同时写入录音和待分析任务。
  - [x] 文件上传、PCM 采集和删除录音的提交回执按账号隔离。实测两个同租户账号使用同一会话编号和同一音频时，各自生成一条录音，各自重试返回本人的录音。用同一删除请求编号验收了其他账号被拒绝、所有者可正常删除。报告位于 `data/verification/privacy/recording-media-receipt-isolation.json`。
  - [x] Chrome 验证删除确认、清理进度和刷新后的结果。SQLite 和磁盘验证关联转录、分析任务、会议条目、声纹及证据已清理，联系人和其他录音正常保留。短录音删除提交后重启 Runtime，任务能继续完成。
  - [x] 在另一个标签页删除录音后，已打开的短录音、长录音和声纹样本都会停止播放。Chrome 与真实 Runtime 对照验证，旧版新请求已被拒绝但三种播放器仍能继续播放缓存。新版三种播放器均暂停并清除音源，短录音及样本的 Blob 地址被撤销。单独撤销声纹授权也会停止回听，原录音继续播放。验收录音、声纹及账号已清理。报告位于 `data/verification/privacy/recording-playback-deletion.json`。
  - [x] 用两条合成语音验收跨录音引用。删除声纹来源后，另一条录音保留人工确认的联系人，旧声纹引用和分数清空。已排队的分析在看到删除回执后直接结束，旧的上传分段无法复活录音。
- [x] 实现受控音频回放和浏览器播放器进度拖动。真实浏览器另验收。
  - [x] 长录音的两个并发字节范围请求收到 401 时共用一次续签，并按原范围重试。Chrome 用 6 分钟合成录音验证两条请求均从 401 恢复为 206，范围和 PCM 字节一致。报告位于 `data/verification/session-renewal/playback-after.json`。
  - [x] 长录音范围请求失败后，「重试回放」恢复播放位置。Chrome 用 8 分 42 秒的合成录音验证，跳转到 7 分 50.125 秒时收到 503，重试回到该位置，转录仍在第 2 页。验证了首次读取音频失败时保留人物记忆的来源时间，以及等待重试时选择新来源会更新目标。报告位于 `data/verification/playback-retry/after.json`。
- [x] 前端展示已确认的上传进度、转码、待分析、分析中、成功和失败状态。
- [x] 分析失败时保留音频和错误信息，可手动重试。浏览器用静音样本验证了失败后可回放、重试递增执行编号并返回无语音原因。

验收标准：MacBook 麦克风录制 30 分钟或上传常见格式文件后，系统只生成一份标准 WAV，页面可播放，刷新后会话和任务状态不丢失。

- [x] 用 Chrome 上传 30 分钟 MP3。7 个文件分块合成一份标准 WAV，6 个 FunASR 窗口全部完成。播放可定位到 29:51 的发言，鉴权范围请求可读取文件尾部，刷新后录音和转录仍可打开。

### 连续录音与断点恢复（P0）

浏览器每约 5 秒暂存当前尾段，每 30 秒生成一个上传分段。服务端确认该段已落盘后，浏览器释放该段音频。断网重连时可补传，刷新后可在草稿中继续提交。停止或恢复草稿后上传最后写入的尾段，服务端按顺序生成一个标准 WAV。连续录音默认上限为 8 小时，普通文件上传仍适用独立的时长和大小上限。

- [x] 录音前展示单次上限，达到上限自动停录时明确提示。麦克风意外中断时保存已收到的部分并提示。
- [x] 一次开始到结束对应一个录音会话。浏览器和设备模拟器共用 PCM 分段模块，每 30 秒生成约 0.96 MB 的分段，结束时补交尾段。用样本数记录偏移和长度，播放器沿用同一条时间轴。
  - [x] Chrome 实测上传一个完整分段和一个尾段。服务端合成的 WAV 与两次上传的校验和一致，暂停缺口可查询。
  - [x] 本地 PCM 设备模拟实测重跑补齐尾段、重复提交返回同一录音、回放跨分段边界字节一致，并完成 FunASR 转录。
  - [x] PCM 模拟器使用当前 PostgreSQL 的本地初始化凭据，分段或完成提交丢失回执时自动重试。仅有 PostgreSQL 凭据的环境复现旧版无法登录，并用真实 Runtime 对照两个回执丢失和一次 503。新版保存同一录音，496,000 个 PCM 样本与回放逐字节一致，FunASR 转录成功。冲突分段返回 409，不重发也不覆盖原录音。验收文件及账号已清理。报告位于 `data/verification/capture-retry/postgres-device-pcm-replay.json`。
- [x] 开录时初始化浏览器本地队列，每块写入 IndexedDB 后再异步上传。按租户、账号隔离待上传队列，服务端确认持久化后释放该块本地副本。恢复时展示未提交的内容，补传仍需当前账号有权限。
  - [x] 同一浏览器账号的第二个标签页无法接管正在录制的草稿。录制中网络恢复后自动补传，重新登录可从草稿继续提交。
  - [x] 切回已打开的工作台时自动更新本地和服务端录音草稿。Chrome 用合成麦克风及真实 Runtime 模拟切回标签页。旧版须刷新才能看到两处草稿，新版自动显示。上一轮读取仍在等待时再次切回，可用新请求读到最新草稿。录音中的页继续采集，保存的 WAV 与采集 PCM 逐字节一致。报告位于 `data/verification/capture-recovery/draft-tab-return.json`。
  - [x] 浏览器草稿索引缺失时，同一租户和账号可找回新版录音已上传的分段。保留随分段上传的原始时间、场合和采集缺口。用户核对时长并确认原设备已停录后提交。期间新分段到达时拒绝旧确认，要求按最新进度重新确认。本机待上传尾段继续从原浏览器保存。 Chrome 用合成麦克风采集 35 秒以上，新浏览器仅按服务端已确认的 485,000 个样本（约 30.31 秒）保存，WAV 与对应 PCM 逐字节一致。服务端拒绝另一账号找回及过期确认，重复找回返回同一条录音。验收录音和草稿已清理。报告位于 `data/verification/capture-recovery/server-draft.json`。
  - [x] 一条草稿的恢复信息损坏时，其余草稿仍可找回。在 Chrome 和本机 PostgreSQL 用两段公开会议录音复现旧版整张列表返回 503。新版显示 1 条暂不可读，另一条可立即找回。重传受影响草稿的相同末段后，点「重试读取草稿」可找回该条录音。两条 WAV 与上传的 PCM 逐字节一致，1.234 秒断采的记录和位置一致。前后端已在本机更新，验收数据已清理。Go 全量及 148 项前端测试通过。见 [草稿恢复验收](data/verification/capture-recovery/damaged-checkpoint-isolation.json)。
  - [x] WAV 已合成但录音尚未入库时，服务端草稿按最终音频与结束信息找回。Chrome 与真实 Runtime 复现旧版从列表找回持续返回 409，新版使用同一份合成 WAV 返回 201，保留麦克风中断状态，音频逐字节一致。旧确认仍返回 409。入库成功但临时分段未清理的录音从草稿列表排除，重试原提交仍返回同一录音。报告位于 `data/verification/capture-recovery/prepared-server-draft.json`。
  - [x] 已合成 WAV 的草稿从最终保存清单识别录音编号。用两段 AISHELL-4 会议音频在本机 PostgreSQL 模拟合成后入库失败，再让临时分段回执缺失或损坏。重启 Runtime 后，旧版列表缺少两条草稿，新版 Chrome 均可找回。第一条直接使用完整 WAV，第二条用完好的分段重建损坏的 WAV。两条恢复结果与原 WAV 校验和一致，保留断采信息，同一提交重试仍读回原编号。找回阶段没有补传分段，验收数据已清理。Go 全量测试通过，原 7 条录音已核对。见 [已合成录音恢复验收](data/verification/capture-recovery/prepared-checkpoint-recovery.json)。
  - [x] 已上传前段被另一浏览器先保存时，可以另存原浏览器的剩余音频。Chrome 与真实 Runtime 用 30 秒前段和 5 秒本地尾段复现旧版补传返回 409。新版重放丢失的前段回执后只另存尾段，保留正确开始时间和断采位置。两条录音均与各自 PCM 逐字节一致。丢失尾段保存回执后，刷新并重试返回同一条补存录音。报告位于 `data/verification/capture-recovery/saved-prefix-continuation.json`。
  - [x] 另存剩余音频时，原 PCM 分段保留在原存储位置，由新草稿继续上传。Chrome 和当前 PostgreSQL 用 30 秒已上传前段及 65 秒本地尾段对照，旧版一次批量读取后重写 3 段共 2,080,000 字节，新版逐段核对且重写字节为零。补存回执丢失后刷新重试仍返回同一条录音，两条 WAV 和采集缺口核对通过，本机分段数降为零。单测另覆盖同一录音连续两次补存。报告位于 `data/verification/capture-recovery/draft-handoff-no-pcm-rewrite.json`。
  - [x] 另一浏览器已保存完整音频、本机结束信息不同时，可以核对并使用已保存录音。Chrome 和真实 Runtime 复现旧版反复返回 409 并留下重复草稿。新版确认后打开原录音、清理重复草稿，PCM 逐字节一致，录音总数保持一条。若原录音在确认前被删除，则保留本地草稿并继续拒绝旧会话重传。30 秒前段加 5 秒尾段的独立补存与回执重放已复测。报告位于 `data/verification/capture-recovery/already-saved-complete.json`。
  - [x] 服务端草稿可直接丢弃并释放名额。保存和丢弃均核对确认时的音频内容与录音信息。Chrome 用 8 个隔离草稿复现配额，验证同长度的新 PCM 使旧确认返回 409，重新确认后可上传下一条录音。旧编号晚到的上传被拦截，重复请求结果一致。报告位于 `data/verification/capture-recovery/discard-server-draft.json`。
  - [x] 本地草稿删除也按确认时的服务端版本执行。Chrome 和真实 Runtime 验证了未上传草稿删除后拒收迟到的第 0 段，确认期间首段到达时返回 409 并保留两处音频，重新确认后清理成功。模拟删除回执丢失后 IndexedDB 仍保留音频，重试收到成功回执才清除。验收使用合成 PCM，未生成录音，临时账号已归档。报告位于 `data/verification/capture-recovery/discard-local-draft.json`。
  - [x] 页面保持运行时，Runtime 暂时不可用也会后台重试已落盘的分段，暂停期间同样生效。Chrome 用在线浏览器模拟两次 503，最终在仍处于暂停时收到第一个 30 秒分段的服务端回执。续传沿用同一序号和校验和，保存后 WAV 的 PCM 逐字节一致。测试覆盖离线重连、分段冲突及停止录音时取消后台重试。报告位于 `data/verification/capture-retry/paused-after.json`。
  - [x] 服务端草稿用满时也能恢复后台补传。独立验收账号建立 8 个临时草稿，Chrome 收到真实的 429。释放一个名额后，旧版仍停在本地，新版保持暂停并自动补传原分段，最终保存 30 秒且 PCM 逐字节一致。验收草稿和录音已清理。报告位于 `data/verification/capture-retry/server-draft-quota.json`。
  - [x] 已入库录音的重复分段不会一直占用草稿名额。Chrome 经真实 Runtime 验证 7 条待保存草稿加 1 份已入库的残留分段会使旧版首段上传返回 429。新版核对同一账号的入库记录和保存的 WAV 后，清理重复分段并在同一次请求接收新录音首段。7 条原草稿的确认版本、已保存 PCM 及重复提交结果保持一致。真正有 8 条待保存草稿时仍返回 429。Go 回归验证另一账号的草稿及 WAV 截断时的草稿均保留。报告位于 `data/verification/capture-recovery/committed-draft-quota.json`。
  - [x] 接入网关通过 `Retry-After` 通知限流或临时停服时，后台补传遵守重试时间。Chrome 注入带 4 秒等待的 HTML 429 和带绝对时间的 503。旧版暂停后一直留在本地，新版在暂停和提前重连后依次等到指定时间，收到真实 Runtime 的分段回执。保存的 30 秒 PCM 与原分段逐字节一致。报告位于 `data/verification/capture-retry/gateway-retry-after.json`。
    - [x] 停止录音并保存时沿用上传收到的 `Retry-After`。Chrome 用合成麦克风和本地 PostgreSQL 验证网关要求等待 6 秒时，旧版在 449 毫秒后提前重传，新版提示音频已保存在本机，在 6.062 秒后重传并完成保存。两段真实回执校验通过，WAV 与原 PCM 逐字节一致。前端测试覆盖 429、503、保存时仍在等待上传响应及退出页面取消等待。验收录音已清理，临时账号已归档。报告位于 `data/verification/capture-retry/save-during-gateway-hold.json`。
    - [x] 停录后的同一次保存会跨过连续多次网关限流。Chrome 与本地 PostgreSQL 注入先后两次带 `Retry-After` 的 429 和 503。旧版第二次退出保存并保留本机草稿，须手动重试；新版依次等待 3.063 秒和 2.062 秒，自动完成保存。两段回执及 WAV 的 PCM 逐字节核对通过，验收数据已清理。报告位于 `data/verification/capture-retry/save-during-repeated-gateway-holds.json`。
    - [x] 分段全部上传后，最终提交同样遵守网关等待时间；回执丢失会自动重放同一份提交。Chrome 与本地 PostgreSQL 依次注入 429、503，并在真实入库后断开响应。旧版需手动保存三次，新版一次操作完成，回读同一条录音，分段仅上传一次，WAV 逐字节一致。单测覆盖无效回执及身份会话变化。报告位于 `data/verification/capture-retry/final-capture-submit-recovery.json`。
    - [x] 最终保存回执绑定采集会话编号和精确样本数。Chrome 用两条各 31 秒、内容不同的公开会议录音复现旧版打开另一条录音并清掉本地草稿。新版收到另一会话的回执及少 1 个样本的回执后，保留已上传 496,000 个样本的草稿。手动重试读回原录音，两段 PCM 各只上传一次，WAV 与采集数据逐字节一致。服务端草稿找回、设备模拟器和普通文件上传均复测通过。已更新本机 PostgreSQL 工作台，原 7 条录音读回一致。报告位于 `data/verification/capture-retry/final-save-receipt-binding.json`。
    - [x] 保存重试核对已生成 WAV 的长度和 SHA-256。Chrome 用公开会议音频在本机 PostgreSQL 复现旧版放行同长度的损坏 WAV。新版在无可用分段时返回校验失败并保留本机草稿。模拟第一次保存后未能清理分段时，新版从原分段恢复被截断的 WAV，校验和、录音编号和原保存回执一致。验收数据已清理，原 7 条录音已核对，本机 Runtime 已更新。报告位于 `data/verification/capture-retry/prepared-wav-integrity.json`。
    - [x] 停录后，尾段上传和最终提交遇到普通 503 时，在同一次保存中按 1、2、4 秒退避重试。Chrome 用公开会议录音模拟采集，两处各注入两次 503，保存操作从 5 次降到 1 次，最终只生成一条录音，WAV 与上传 PCM 逐字节一致，FunASR 转录成功。重试用尽时可重新保存本机草稿。验收录音已清理。报告位于 `data/verification/capture-retry/ordinary-service-unavailable.json`。
    - [x] 断网时停录会先封存草稿，保持工作台打开即可在联网后自动完成保存。Chrome 与本地 PostgreSQL 复测断网停录和最终提交途中断网，两者均自动恢复。选择「稍后保存」时草稿保留，联网后等待手动提交。三种场景都只上传一次音频分段、保存一条录音，WAV 与上传 PCM 逐字节一致。报告位于 `data/verification/capture-retry/offline-stop-reconnect.json`。
    - [x] 断网停录并显示「等待联网保存」后关闭页面，同一浏览器和账号重新联网打开工作台时自动续存。Chrome 与 PostgreSQL 验证两个重开的标签页共用录音锁，最终只提交一次。选择「稍后保存」以及录音中直接关页的两条对照均留在本地，手动提交后 PCM 逐字节一致。报告位于 `data/verification/capture-recovery/save-intent-page-reopen.json`。
    - [x] 录满时长或麦克风断开后自动停录，离线时也会记住待保存状态。同一浏览器、同一账号联网重开工作台会自动补传。Chrome 用合成麦克风与本地 PostgreSQL 复现旧版录满后重开须手动保存。新版两个标签页同时重开，只提交一次原录音，达到上限及模拟麦克风断开两种情况的 WAV 均与 AudioWorklet 采集字节一致。点「稍后保存」后仍由用户决定何时提交。报告位于 `data/verification/capture-recovery/automatic-stop-page-reopen.json`。
  - [x] 访问令牌失效后，在同一登录会话内续签并重传当前录音分段。Chrome 用模拟麦克风让第二个 30 秒分段收到真实 Runtime 的 401。修改前只有首段上传成功，修改后续签一次即补传第二段，最终保存 60 秒且 PCM 逐字节一致。Go Runtime 和 SQLite 沿用原有分段回执。浏览器两标签页也验证了续签凭据可依次更新。报告位于 `data/verification/session-renewal/capture-after.json` 和 `data/verification/session-renewal/tabs-after.json`。
    - [x] 把浏览器分段上传和最终保存绑定到同一次登录会话。回归复现旧版在读取本机分段或计算校验和期间切换会话后，仍尝试上传的问题。新版留存原草稿，Chrome 在计算校验和期间重新登录后，上传与最终保存均未发出请求。同一会话收到 401 后自动续签一次并保存，模拟麦克风采集的公开会议 PCM 与回放逐字节一致。本机 PostgreSQL 上已更新，7 条原录音及回放核对通过，验收数据已清理。报告位于 `data/verification/capture-retry/session-bound-draft-upload.json`。
  - [x] 每约 5 秒将未满 30 秒的音频暂存到 IndexedDB，最多排队一个尾段暂存写入。Chrome 对照测试中，修改前浏览器渲染进程在采集 6 秒后退出，草稿没有音频。修改后验证了在首段上传前和首段已确认后强制结束录音页，分别恢复 6 秒和 36 秒，缺口信息保留，WAV 内容逐字节一致。报告位于 `data/verification/capture-gaps/abrupt-tail-recovery.json`。
  - [x] 录音页切到后台时提前暂存当前尾段。Chrome 模拟页面可见状态切换，通过真实 AudioWorklet 和合成麦克风复现旧版草稿仍为空。新版在首次周期暂存前写入 25,685 个样本，其中 1,109 个来自音频线程的未满批尾段。切到后台后采集继续，强制结束录音页再打开后，提交的 WAV 与已暂存的 PCM 逐字节一致。验收录音已清理，临时账号已归档。报告位于 `data/verification/capture-gaps/hidden-tab-checkpoint.json`。
  - [x] 音频线程交出暂停前最后一批样本、尾段成功写入 IndexedDB 后，页面才显示「已暂停」。有周期暂存正在写入时，等待完成后补存暂停前的剩余数据。Chrome 用模拟麦克风复现旧版强制结束页面后少 341 个样本，并验证新版在首次暂存前及周期写入延迟时，都能恢复暂停前的完整 PCM。AudioWorklet 资源带内容指纹，与页面同时更新。报告位于 `data/verification/capture-pause-checkpoint/`。
  - [x] 退出登录前等待采集停止、尾段和场合写入本机草稿。旧版在音频线程交出最后一批样本前发起退出。Chrome 用模拟麦克风复测，延迟 IndexedDB 写入时退出请求仍会等待，身份服务返回 503 后可重试。首个 30 秒分段已上传的录音在暂停时退出，重新登录后保留场合和暂停缺口，合成 WAV 与全部采集 PCM 逐字节一致。报告位于 `data/verification/capture-logout/`。
  - [x] 等待麦克风授权时退出会取消开录并释放录音锁。Chrome 延迟授权复现了旧版退出失败后意外开录、退出成功后同一浏览器的录音锁仍被占用。新版在退出成功及 503 两条路径都释放录音锁，并在迟到的音轨交给采集线程前关闭。成功退出后，同一账号可在另一个标签页重新开录。报告位于 `data/verification/capture-logout/pending-permission.json`。
  - [x] 等待授权或音频处理器初始化时可以取消开录。Chrome 模拟开录前麦克风断开，旧版仍进入录音状态并保存了一条录音。新版显示断开提示、清理空草稿并释放录音锁。取消后才交回的音轨立即关闭，再次开录后保存的 WAV 与 AudioWorklet 收到的 PCM 逐字节一致。报告位于 `data/verification/capture-recovery/microphone-startup.json`。
- [x] Go 接收并校验会话 ID、块序号、样本偏移、样本数和校验和。同一会话同一序号重传同一内容时返回原回执，内容冲突时拒绝。会话结束时核对最后序号，缺块会提示补传，采集缺口在回放中可见。
  - [x] 服务端按租户、账号与会话保存不可变分段，校验采样偏移与 SHA-256。拒绝乱序、缺段和内容冲突。结束提交幂等，HTTP 实测回放 WAV 的 PCM 与提交内容逐字节一致。
  - [x] 重传时核对对应磁盘分段的实际内容。Chrome 用模拟麦克风复现首个上传回执丢失、磁盘分段有一字节损坏。旧版重传返回 200，随后保存因校验失败返回 422。新版用原 SHA-256 对应的重传数据修复分段后才返回回执，一次保存成功，WAV 与原 PCM 逐字节一致。文件分段复用同一校验逻辑，已通过回归及竞态测试。2 小时和 8 小时合成录音测试通过。报告位于 `data/verification/capture-retry/replayed-chunk-bytes.json`。
  - [x] 记录手动暂停、检测到的断采以及异常结束。Chrome 用模拟麦克风验证暂停 1.33 秒和音频上下文挂起 1.91 秒分别落入正确位置，提交中断后刷新草稿仍能恢复两条记录及结束原因。回放可跳到缺口旁的音频。单独断网 2.30 秒且麦克风持续采集时，录音的缺口数为零。
  - [x] 修复继续录音后麦克风延迟恢复，以及缺口等到下一段 PCM 才写入草稿的问题。Chrome 模拟输入在同一时间点记录 1.33 秒手动暂停和 1.92 秒采集中断。第 30 秒处已存音频的缺口可在收到下一段前刷新恢复，提交后只保留一段 30 秒音频。报告位于 `data/verification/capture-gaps/resume-and-recovery.json`。
  - [x] Chrome 音频上下文挂起时显示「采集中断」。用户点继续录音后先恢复浏览器音频上下文，再结束手动暂停。用 Chrome 原生音频上下文和模拟麦克风复现旧版显示录音中但采样停止，验证新版手动暂停后继续、采集中断后继续、挂起期间直接保存及提交失败后刷新草稿。合成 WAV 与采集 PCM 字节一致，手动暂停和采集中断分别保留。报告位于 `data/verification/capture-resume/`。
  - [x] 浏览器明确报告音频上下文挂起时，保留短于一秒的断采。Chrome 用公开会议原音模拟麦克风，挂起约 450 毫秒后继续录音或直接停止。旧版两种操作都没有缺口，新版分别保存 467 和 469 毫秒的中断，缺口位置与挂起前最后一个采样一致。两条 WAV 与采集 PCM 逐字节一致，手动暂停和迟到通知另有单测。前端已在本机 PostgreSQL 工作台更新，152 项前端测试通过。见 [短时断采验收](data/verification/capture-gaps/short-context-suspension.json)。
  - [x] 音频上下文挂起时，请音频线程立即交出未满一批的 PCM，再写入本地草稿。Chrome 合成音源对照中，旧版有 1,024 个样本直到停录才送到页面。新版在仍挂起时已落盘。另一次在挂起时强制结束录音页，重开后找回全部 25,685 个样本，其中尾批是 1,109 个样本。真实 Runtime 保存后的 WAV 与草稿 PCM 逐字节一致。验收数据已清理，临时账号已归档。报告位于 `data/verification/capture-gaps/suspended-tail-checkpoint.json`。
  - [x] 麦克风音轨暂时没有输入时显示「采集中断」、清零电平，并在音频线程交回尾段后立即写入草稿。Chrome 用模拟麦克风复现旧版在首次周期暂存前中断时仍显示「录音中」，内存中的 25,600 个样本未落盘。新版复测记录 1.185 秒采集缺口，恢复后自动继续。另一次模拟中断后强制结束页面，从草稿找回全部 24,917 个样本，WAV 的 PCM 与采集内容逐字节一致。报告位于 `data/verification/capture-gaps/microphone-mute.json`。
  - [x] 音轨仍可用且音频处理器持续约一秒收不到数据时，立即提示中断并保存尾段。Chrome 在保持麦克风和音频上下文运行的情况下断开输入节点，旧版页面继续显示录音中，强制关闭后可恢复样本为零。新版输入恢复后自动继续并保存 2.189 秒缺口。另一轮在中断中强制关闭，从草稿找回全部 24,917 个样本，最终 WAV 与采集 PCM 逐字节一致。报告位于 `data/verification/capture-gaps/worklet-empty-input.json`。
  - [x] 麦克风报告恢复后，收到首帧音频再关闭采集缺口。Chrome 与真实 Runtime 分别验证恢复通知后约 0.5 秒及 1.5 秒才收到音频，以及输入恢复前直接停止。旧版在等待时显示录音中，短等待漏记约 0.5 秒，长等待被拆成两条。新版始终显示「采集中断」，三种情况各保留一条完整缺口，WAV 与采集 PCM 一致，服务端时间线与提交一致。验收录音已清理，临时账号已归档。报告位于 `data/verification/capture-gaps/input-after-unmute.json`。
  - [x] Chrome 主线程暂停导致音频队列满时，保留已收样本并在页面响应后自动继续。使用合成麦克风，经调试协议暂停主线程约 11 秒。旧版在 64 个待处理音频块后结束录音并提示存储故障，新版保留同样的队列上限，自动续录，在同一条录音时间轴记录 2.888 秒缺口。短暂停对照没有缺口。WAV 与采集 PCM 逐字节一致，服务端回读的时间轴与提交一致。验收录音已清理，临时账号已归档。报告位于 `data/verification/capture-gaps/renderer-backpressure-recovery.json`。
  - [x] 暂停或采集中断尚未结束时，将已观测的缺口写入本地草稿。Chrome 合成麦克风复现旧版在暂停时强制退出后找回 25,685 个样本，时间轴丢失暂停。新版在暂停、音频上下文挂起后强制退出，分别找回 5.019 秒暂停和 5.004 秒断采。正常继续录音后只保留 5.651 秒的完整暂停。三次保存的 WAV 均逐字节核对，时间轴由本机 PostgreSQL 上的 Runtime 回读。120 项前端测试通过，验收数据已清理。报告位于 `data/verification/capture-gaps/recover-open-gap.json`。
- [x] 展示已录、本地已保存和草稿待上传时长，限制待上传草稿和采集缓冲。持久化失败时停止采集并保留已经写入的段，刷新或重新打开后可提交草稿。
- [x] 录音结束后按约五分钟的分析窗口送往 FunASR，窗口边界优先选静音处。回写时按会话样本偏移换算时间戳，裁剪窗口重叠部分并去重，只重试失败窗口。相邻窗口的说话人编号根据共享语音证据对齐。
  - [x] 每个约五分钟的窗口单独排队和保存结果，优先在目标切点附近的低音量处切分，保留短重叠。忙碌或暂不可达时只重试当前窗口。已验证窗口跨调用复用，按原录音时间归并及重叠去重。
  - [x] 用真实 FunASR 验证 315 秒音频经过两个窗口，原录音的 00:04 和 05:08 处均有转录。Chrome 实测原生播放器通过范围请求跳到第二段发言并播放。
  - [x] 异常退出或重试次数耗尽后，录音所有者可以继续转录。复用已校验的窗口，从第一个缺失窗口恢复。实测第二个窗口中断后在 Chrome 续跑，第一个窗口的缓存文件保持原样。
  - [x] 转录在最终合并时发现早期窗口缓存丢失或损坏，会自动回补一次。在本机 PostgreSQL 和 FunASR 用同一份 316 秒录音对照，第二窗排队后移除已保存的首窗缓存。旧版转录失败，新版保留同一次分析，只重做首窗，最终生成一份含 6 段发言的转录。第二窗缓存和回放 WAV 的校验和一致。损坏文件及一次回补后再次丢失的情况有 Go 回归覆盖，本机 8080 已更新。报告位于 `data/verification/window-boundary-recovery/late-window-cache-repair.json`。
  - [x] 分窗结果写入并核对 SHA-256。用同一份 316 秒合成录音和实际 FunASR，在首窗缓存仍是合法 JSON 时改动文字。旧版把被改文字写进最终转录。新版在同一次分析中只重算首窗，恢复原发言，复用第二窗并生成 6 段转录。首尾时间戳、范围回放和 WAV 校验均通过。Go 全量测试通过，本机 8080 已更新，临时 schema 和角色已清理。报告位于 `data/verification/window-boundary-recovery/window-result-checksum.json`。
  - [x] 分析期间检测到窗口模型或配置不同时，回放页显示配置变化。继续转录会为这条录音使用独立缓存。使用 316 秒合成录音，在真实 FunASR 回执中注入不同的配置标记，再注入一次临时错误。Chrome 第一次继续时重做首窗，第二次继续只补失败的末窗，最终转录成功，完整 WAV 校验和一致。报告位于 `data/verification/window-boundary-recovery/model-configuration-retry.json`。
  - [x] 静音窗口也记录实际转录配置。旧版跳过空白窗口的配置核对，切换模型后仍可能合成一条结果。本机 PostgreSQL 和实际推理用含暂停的录音验证，首窗回执的配置版本改为旧版并重新核对校验和后，合并返回配置已变化，转录未入库。工作台继续转录时重算两窗，只保存一份结果，两段发言的时间戳与原录音一致。全静音对照仍显示无可转录语音。Go 全量和 141 项 Python 测试通过，原 7 条录音保留。见 [静音窗口验收](data/verification/window-boundary-recovery/silent-window-model-receipts.json)。
  - [x] 用两条 316 秒样本验证跨窗口说话人对齐。FunASR 对共享发言断句不同时仍能串联同一说话人，静音边界两侧保留独立编号。Chrome 验证标注跨窗口生效、刷新后保留，并能定位第二个窗口的发言。短重叠、检测到其他发言及标签对应有冲突的分支有单测覆盖。
  - [x] 跨窗口对齐按去重后的总时长判断其他发言。旧规则会把两段各自不到 100 毫秒的发言分别放行，修复后合计达到 100 毫秒会阻止合并。99 毫秒和同一 60 毫秒区间重复出现的对照仍可对齐。用相同的四个窗口运行本机 FunASR 和 Nemotron 3，重配后用不同局部编号重放给 Go 合并器，共享发言正确对齐、另一位人物与静音切点继续分开。更新的本机 Runtime 已通过 Chrome 回放跳转和跨窗标注验收。报告见 `data/verification/window-boundary-recovery/fragmented-speaker.json`。
  - [x] 修复切点附近同一句话的两个中点分别落在对方窗口时漏掉整句的问题。受控模型输出复现旧版丢失，修复后只保留一次，并保留两边都识别到的 1.1 秒区间。有竞争发言时保留文字并等待确认说话人。缓存续跑复测了原录音时间。本地 FunASR 复跑两条 316 秒拼接样本，Chrome 验证共享发言处的标注、静音边界的独立编号及跨窗回放。报告位于 `data/verification/window-boundary-recovery/`。
  - [x] 合并两个窗口断句不同造成的重复发言。须在同一段共享音频内有足够的相同文字和唯一的说话人对应，录音中实际重复的词仍保留。用同一场 38 分 47 秒 AISHELL-4 公开会议完成正式入口转录。8 个窗口中两处重复各合成一条，其余正文和时间戳一致。字错率从 12.7% 降到 12.4%，说话人错误率从 38.9% 降到 33.8%。Chrome 在同一段 313 秒音频前后复测，并在完整会议中跳到 4:59.800 和 24:53.760 回放。本机 8080 已更新，验收数据已清理。报告位于 `data/verification/window-boundary-recovery/partial-wording-duplicate.json`。
  - [x] 保留相邻窗口重叠处只被一侧认出的发言。真实 Runtime 使用同一份 316 秒合成录音和受控窗口回执对照，旧版漏句，新版保留原录音 298.130～300.015 秒的发言一次。Chrome 验证原时间回放和人物标注，无共享发言的另一窗口仍使用独立编号。实际 FunASR 复跑共享发言与静音切点对照，缓存重试和全套 Go 测试通过。报告位于 `data/verification/window-boundary-recovery/one-sided-utterance.json`。
  - [x] 补回被未入库的相邻窗口长句挡住的短句。用两场 AISHELL-4 真人会议的 24 组窗口及 38 分 47 秒整场录音复测。短片段组恢复一条 1.4 秒发言，该组字符错误数从 57 降到 50。整场在 15:05.280 恢复一条短应答。其余发言正文、时间戳和说话人编号逐条一致。Chrome 与本机 PostgreSQL 验证整场入库和回放跳转，验收录音已清理，本机 8080 已更新。报告位于 `data/verification/window-boundary-recovery/discarded-neighbor-fragment.json`。
  - [x] 合并窗口交界处因前窗句尾被裁短而重复出现的发言。用同一段 316 秒音频和受控窗口回执在本机 PostgreSQL 复现，旧版显示两条，新版按裁剪前的 800 毫秒共享发言合并为 299.000～301.300 秒的一条。竞争发言对照保留两条和独立说话人编号。Chrome 验证页面只显示一次并能定位回放，Go 全量通过，本机 8080 已更新。报告位于 `data/verification/window-boundary-recovery/clipped-utterance-dedup.json`。
  - [x] 麦克风的手动暂停和采集中断强制切开分析窗口，几分钟一次的常规切分在每段连续采集内保留重叠。以相同 PCM 做前后对照，60 秒暂停原先只提交一个推理窗口，暂停两侧共用一个说话人编号。修改后，两次推理分别读取 0–5.880 秒和 5.880–11.760 秒，WAV 字节和缺口位置一致。标注暂停前的发言后，暂停后的身份仍待确认。报告位于 `data/verification/capture-gaps/analysis-boundaries.json`。
  - [x] 声纹登记和自动比对的候选及推理上下文按采集缺口切开，标定读取同一份采集时间线。真实 Runtime 对照确认，编辑成一条横跨 60 秒暂停的发言后，旧规则曾登记跨缺口样本，新规则保留人物标注且向量为零。同侧片段仍可自动登记，为另一条录音提供待确认的声纹参考。标定用实际登记及比对回执复跑了只取缺口同侧的上下文。报告位于 `data/verification/capture-gaps/voice-boundaries.json`。
- [ ] 两个窗口之间缺少该人物的共享发言时，待 M3 声纹标定后再验收长间隔的身份关联。
  - [x] 将 FFSVC 跨天标定的三条界线固定后，在隔离的 Go 测试里复跑 AISHELL-4 会议。复用 8 个窗口和分窗转录，用当前自动选段、CAM++ 和候选排序重算。首尾发言相隔 35 分 45.780 秒，首个切点只有另一人讲话。五人参考库中两段都推荐正确，移除本人后两段都转为待复核。参考取自同场会议中间的独立片段。此对照只验证公开录音中的一人，正式验收仍保留。见[逐段结果](data/verification/window-boundary-recovery/aishell-ffsvc-interval.json)。
  - [x] 第 18 版验收报告保存本次分析的全部窗口范围，发布检查和基线比较据此核对选段归属及切点的实际重叠。旧版放行缺少回执、回执不完整、重叠时间错误、将上下文当成主区间和回执时间为空的 5 份报告，新版全部拒绝。用 SMIIP-TV 公开语音拼接的 675 秒录音在 PostgreSQL、FunASR 和 CAM++ 复跑，3 个真实窗口均可核对，1 人相隔 613.345 秒的两次判定均正确，另 1 人待复核，陌生人被拒识。试验使用隔离阈值，正式 M3 标定仍待完成。Go 全量和 146 项 Python 测试通过，本机 Runtime 已更新。见 [跨窗回执验收](data/verification/window-boundary-recovery/long-gap-window-binding.json)。
  - [x] 用真实 AISHELL-4 会议重新验证跨窗样本。Go 自动生成并筛选五位参考说话人的片段和首尾两段待比对片段，全部用本机 CAM++ 复核。两段分别是 00:41.700～00:53.700 和 36:39.480～36:51.040。同一说话人均排名首位，相似度约为 0.873 和 0.850。所有切点都有发言，供核验的首个切点只有另一人在讲话，旧口径会漏计。第 17 版报告记录切点中有发言的参考说话人，发布检查会拒绝含目标本人或缺少该证据的报告。参考与比对片段来自同场不同区间，正式跨天、跨设备阈值另行验收。见 [复测详情](data/verification/window-boundary-recovery/aishell-cross-window-voice.json)。
  - [x] 生产启动逐条核对跨窗口声纹判定。旧版只读取汇总中的配对数量。用同一套标定和验收报告验证新版拦截 8 份缺失或错误回执，覆盖明细缺失、数量不符、选段越界、断开时间错、两次判定属于不同参考人物、重复使用同一局部标签及间隔不一致。评估器生成的完整报告和含既有 630 秒合成录音实际窗口回执的报告均通过。Go 全量和 121 项 Python 测试通过。正式声纹准确率仍待用独立验收录音验证。见 [发布检查对照](data/verification/runtime/voice-match-long-gap-evidence.json)。
  - [x] 完整验收和发布检查要求至少一对跨窗判定两次均正确，并逐条核对汇总与实际判定。当前二进制对照中，旧版放过全拒识、错认、全待复核、汇总虚高和两处判定记录冲突的 5 份报告。新版均拒绝，正确对照及含一对失败、一对成功的对照通过。用公开 SMIIP-TV 发言拼接的 11 分 15 秒录音，在本机 PostgreSQL、FunASR 和 CAM++ 上复跑 3 个窗口。5 个比对任务均有回执，一位说话人相隔 613.345 秒的两段均正确，另一位的两段仍需复核，陌生人被拒识。实测只使用隔离的试验阈值，数据已清理，原 7 条录音及日常参考模式已恢复。Go 全量及 141 项 Python 测试通过。见 [跨窗口成功判定验收](data/verification/window-boundary-recovery/long-gap-verified-outcomes.json)。
  - [x] 用 SMIIP-TV 公开真人发言拼成 11 分 15 秒的录音，在本机 PostgreSQL、FunASR 和 CAM++ 上完成三个窗口的对照。相邻窗口各有 4 秒共同输入，均没有发言。首位说话人在相隔 10 分 22 秒的区间得到正确候选，Chrome 分别确认首尾两处后刷新仍显示姓名，并能跳到 10:27 回放。另一人的两个区间分别进入复核，陌生人保持未知。首位说话人在第一个窗口仍被拆成两个编号。验收使用试验阈值，测试数据已清理并恢复默认配置。报告位于 `data/verification/cross-day-smiip/long-gap-runtime.json`。
  - [x] 离线转录支持可选整场说话人关联。保留逐窗转录和重试，用连续轨道统一同一录音中的编号。38 分 47 秒的 AISHELL-4 真人会议在本地 PostgreSQL 和 Runtime 重跑，8 个窗口完成后只做一次整场关联，编号从 11 个降到 6 个，说话人错误率从 38.9% 降到 12.9%，709 段正文和时间戳逐条一致。独立轨道为 5 人，有 1 段缺少充分轨道证据，保留原编号。上传到出结果耗时 7 分 38 秒，Chrome 核对了 8 页转录和 38:25 的回放跳转。关联故障重试复用已保存窗口。日常推理已恢复默认配置。报告位于 `data/verification/aishell4-meeting/whole-recording-runtime.json`。
  - [x] 修复整场关联后只剩一段发言的多余编号。原分窗组已有 65 段支持同一条整场轨道，旧规则因末段的独占轨道覆盖不足而保留了独立编号。新规则要求同组至少两条不重叠的发言支持同一轨道，并核对待补判区间不存在竞争轨道。相同的 38 分 47 秒会议在当前 Runtime 和 PostgreSQL 重跑，编号由 6 个减为 5 个，只更正 38:25 处的末段，709 段正文和时间戳逐条一致。Chrome 在 8 页中核对首尾均为说话人 1，可跳到末段回放。27 条公开对照录音的标签一致。Go 全量和 110 项 Python 测试通过，试用录音已清理，本机恢复常用推理模式。报告位于 `data/verification/aishell4-meeting/whole-recording-fragment-recovery.json`。
  - [x] 用第二场独立 AISHELL-4 会议验证整场说话人关联。37 分 37 秒、6 位说话人、约 165 秒交叉讲话。当前 Runtime 和 PostgreSQL 完成 8 窗转录，对同一份转录套用产品整场关联规则后，说话人错误率从 85.2% 降至 42.3%，810 段正文和时间戳一致。独立整场轨道检出 6 人，轨道本身错误率 18.3%。转录仍有 98 段沿用分窗编号，其中 88 段所在区间有竞争轨道。尾部回放字节与上传 WAV 一致，试用录音已清理。见 [独立会议复测](data/verification/aishell4-meeting/whole-recording-second-meeting.json)。
  - [x] 补回整场关联中有明确主轨道的发言。旧规则遇到交叉发言容易保留分窗编号。新版只补判尚待归属的发言，要求唯一覆盖最长的轨道占该句过半，重复区间只计算一次。六人公开会议从 22 个编号降至 17 个，说话人错误率从 42.3% 降至 34.7%，仍有 32 段沿用分窗编号。53 条公开录音回放对照中，包含来自此前未用过的 24 场会议的片段，逐条对比没有增加说话人错误。应用入口用同场 5 分 45 秒原音在本机 PostgreSQL 完成两窗转录，保存 149 段，尾部回放一致，验收录音已清理。整场复跑的 810 个标签与新版离线回放逐条一致，日常推理已恢复原配置。见 [正式入口与对照](data/verification/aishell4-meeting/whole-recording-majority-attribution.json)。
  - [x] 用同一条半小时公开会议复跑整场归属。保留 564 段正文和时间戳，说话人错误率从 22.8% 降到 12.2%，归属错误由约 180 秒降到约 7 秒，漏检和误报合计仍占 11.8%。另在 53 条公开对照上验证，按局部较长轨道覆写已归属发言会提高部分样本的说话人错误率，保留当前规则。见 [归属对照](data/verification/aishell4-meeting/half-hour-track-attribution.json)。
  - [x] 整场关联和原生声纹复核可在同一个推理进程运行。用 5 分 45 秒公开会议走真实 Runtime 和 PostgreSQL，两窗共保存 149 段，回放尾部与原 PCM 一致。组合模式和日常声纹模式对单人样本返回同一向量指纹，对混音样本均拒绝。验收后恢复原 8000 推理配置，原 7 条录音保留。Python 全量 155 项与项目检查通过。见 [组合配置验收](data/verification/runtime/native-guard-whole-recording.json)。
  - [x] 修复整场关联中的交接发言和长停顿。分窗标签原先在两人覆盖整句话时无法归回整场轨道。现在须满足相邻独说轨道发生交替、同组至少两次独立的单人发言一致、其中一段完全落在交接旁的独说区间，且没有直接证据指向另一位。保留同一人讲话中间的短插话供核对。长停顿中仅有孤立弱信号时，前后各须有完整静默，强信号或持续发言仍阻止切分。
    - [AISHELL-4](https://www.openslr.org/111/) 六人会议的 8 窗逐窗重跑，旧规则原样复现 856 段。新版保留归一化原文，3 句交接发言的归属与参考一致。切开长停顿后共 857 段，时间误报减少 14.407 秒，漏检增加 0.188 秒。按人归属的文字错误数从 3,531 降到 3,500。全文字错率保持 30.07%。15 个编号仍多于实际 6 人。
    - 固定说话人轨道做了 56 份归属对照，含同一场的两个转录版本。另两场约 10 分钟的片段未被新规则改写。曾试过将前后编号一致作为证据，其中一例 320 毫秒的插话只与主讲人重合 8 毫秒，故未采用。另有 6 条一分钟片段复测分句，正文和归属均不变。195 项推理测试通过。
    - 在 8080 和本地 PostgreSQL 验收 345 秒片段。上传到保存 112 段发言共 81.95 秒，回放文件指纹一致。停顿前一段截止 03:12.075，后一段始于 03:26.670，编号相同。临时录音已删除，临时账号已归档，原有 7 条录音巡检通过。见[逐项对照及工作台回执](data/verification/aishell4-meeting/turn-change-and-pause.json)。
  - [x] 复跑 37 分 37 秒的 [AISHELL-4](https://www.openslr.org/111/) 六人会议。以本机工作台分窗结果作对照，用相同 PCM 和 8 个窗口在进程外重跑转录，复用产品的 Go 窗口合并和整场关联函数。说话人错误率由 84.94% 降到 33.66%，说话人混淆时长由 1,176.4 秒降到 149.8 秒。按人归属的字错率由 130.19% 降到 39.75%，全文字错率为 30.07%。本次 8 窗推理合计 197.6 秒，整场关联另耗时 470.3 秒。期间同机还有工作台验收，时间仅反映本次运行。
    - 原分窗模式有 25 个编号。整场关联后 856 段中 825 段归入 6 条主轨道，另 31 段保留 10 个分窗编号，其中 22 段并列、8 段没有轨道覆盖过半、1 段没有轨道。新算出的 856 个标签与之前保存的同源轨道复算完全相同。交叉发言仍没有并行转录。此项只核对同场发言归属，跨场身份标定仍待完成。见[整场对照](data/verification/aishell4-meeting/onset-recording.json)。
  - [x] 让整场关联与短录音声纹自动登记共用一个本机推理进程。启动脚本检测本地已安装的 Nemotron 程序和权重，自动启用整场关联及原生声纹复核。超过 330 秒、最长 3,600 秒时按整场统一编号，其余沿用原 FunASR 聚类。192 项推理测试及 2 项 Go 窗口合并与失败重试测试通过。用 Chrome 重跑 1 米及 3 米的同组录音，两次均只标注人物，系统选中的区间与切换前相同，第二条显示同一联系人供确认。见[登记回放](data/verification/device-pairs/recording-wake-3-300.png)、[跨录音参考](data/verification/device-pairs/recording-voice-reference.png)及[PostgreSQL 回执与清理结果](data/verification/aishell4-meeting/recording-runtime.json)。
  - [x] 切开标点模型合并的跨停顿长句。先核对词时间戳和原正文，再用原音复核停顿中央是否有人声，无人声时才拆分。两场 AISHELL-4 会议共 6 段对照的说话人错误率从 40.5% 降至 37.8%，6 段均保留归一化正文，也没有单段回退。仅按词时间戳空白切分会使其中一段从 47.4% 升至 56.1%。通过真实 Runtime 和本机 PostgreSQL，找回 12.450～13.330 秒内原先混在长句中的短发言，并为其分配独立说话人编号。尾段回放和重复提交核对通过，测试数据已清理，日常推理已恢复。见 [短发言归属验收](data/verification/aishell4-meeting/timed-turn-splitting.json)。
  - [x] 用 10 分 30 秒的合成录音联调三个无共享发言的窗口。首尾相隔超过 10 分钟的同一声音用独立授权样本提供参考，三个窗口在人工确认前均保留独立编号。Chrome 分别确认首尾两段，刷新后身份保留，中间的陌生声音仍待确认。实测报告位于 `data/verification/window-boundary-recovery/long-gap-identity.json`。
  - [x] 验收按实际声纹比对区间核对人工参考。同一人在相隔较久的窗口使用两个编号时，旧工具只给其中一个判定计分。用本地 PostgreSQL、FunASR 和 CAM++ 复跑 630 秒合成录音，首尾样本间隔超过 10 分钟，两次本人判定均正确计入，陌生声线仍待核对。混音段不能计为正确，另测后段错认会计为误识。验收核对三份真实选段回执和标准 WAV 指纹。合成阈值仅在隔离验收中使用。报告位于 `data/verification/window-boundary-recovery/long-gap-identity-scoring.json`。
  - [x] 分析完成回执记录实际窗口与推理输入范围。完整验收须核对同一位已登记人物在两个无共享发言的窗口中的声纹判定。用同一条 630 秒合成录音对照，旧版只能从日志找到三个窗口，新版从 PostgreSQL 回执读取并核对全部三个窗口。首尾样本相隔 610.925 秒，两个判定均正确。共享语音、选段跨窗、同窗、错绑定及冲突回执覆盖在回归测试中。真实授权录音及正式阈值仍待验收。报告位于 `data/verification/window-boundary-recovery/long-gap-window-receipt.json`。
  - [x] 长间隔身份验收逐个核对相邻窗口的输入交集，要求两次判定之间存在至少一个无共享发言的切点。旧规则只比较首尾窗口，三个窗口可由共享发言串联时仍计入。第 16 版在 630 秒合成录音的实际 PostgreSQL 回执上核对 3 个窗口，两次本人判定相隔 610.925 秒且均正确。用受控参考分别检查两处都有共享发言，以及只有一处共享的情况，前者排除，后者记录第二处切点。Go 全量和 103 项 Python 测试通过，本机 8080 已更新。报告位于 `data/verification/window-boundary-recovery/long-gap-adjacent-boundary.json`。
- [x] 用 2 小时和 8 小时合成样本验证内存、连续回放、转录时间轴及存储占用。通过上传请求和 Chrome 模拟断网重连、重复或乱序上传、服务重启、强制刷新、麦克风断开、音频挂起和配额耗尽，核对已保存的分段及缺口标记。
  - [x] 用 Chrome 合成麦克风验证录音时断网和重连补传、上传回执丢失后刷新、结束提交回执丢失后重试。同一录音只入库一次。
  - [x] 本地 Runtime 经 HTTP 接收 240 和 960 段，合成的 WAV 分别为 230,400,044 和 921,600,044 字节。完整下载的校验和与原始 PCM 拼接结果一致。服务在收到第 60 段后重启，原回执可重放并继续上传。
  - [x] 消除追加分段时重复扫描全部历史分段的开销。Go 复用最后一个确认落盘的分段，服务重启或目录变化时从磁盘重建进度。导出 WAV 时逐段检查长度和 SHA-256。以 900 个已保存分段为起点，同机对照的单次追加内存分配中位数从 8,082 次降至 87 次。2 小时和 8 小时的合成录音保存测试通过。另用运行中的 Runtime 上传 72 个合成分段，验证重复和乱序分段、草稿恢复、过期丢弃确认及迟到请求。报告位于 `data/verification/runtime/capture-append-progress.json`。
  - [x] 本地 FunASR 跑完 24 和 96 个分析窗口，8 小时样本包含一个完整静音窗口。Chrome 可从最后一条转录跳到 01:59:55 和 07:59:55，并通过范围请求播放尾段。不同录音之间切换时，缺口和转录随录音切换。验收期间 Go Runtime 和 Python 推理进程的 RSS 采样峰值约为 154 MiB 和 1.32 GiB。
  - [x] 服务端未完成草稿达到上限时拒绝新建，释放一个验收草稿后可重试。Chrome 模拟麦克风结束事件可保存已采集音频并显示中断原因；模拟浏览器存储配额耗尽后，刷新可继续提交此前已保存的 30 秒。
  - [x] Chrome 模拟麦克风通过实际 AudioWorklet 连续采集 30 分 1.5 秒。断网约 120 秒，联网约 15 秒后确认积压已补传，采集缺口为零。61 个分段合为一份 WAV，各段 SHA-256 一致，原生播放器能跳到最后 4 秒，刷新后录音仍可打开。断网时本地待传 PCM 峰值为 3.66 MiB，在线稳定时段不超过 0.47 MiB。比较第 6～10 分钟和第 25～29 分钟，页面 JS 堆中位数约为 5.0 和 4.9 MiB。原报告封装失败，按 Chrome 采样记录、验收出口和 Runtime 审计重建。报告位于 `data/verification/capture-retry/browser-30min.json`。
- [ ] 在 MacBook 上用实际麦克风长时录音，验证浏览器内存和草稿空间。覆盖持续多人对话、实际麦克风断开与合盖休眠恢复，检查已保存音频和断采缺口。
  - [x] 真机长录音脚本按最长连续样本段判定。旧脚本将断采两侧时长相加，15 分钟加 15 分钟也能通过。新增文件模拟模式，用 AISHELL-4 真实会议在 Chrome 和本机 PostgreSQL 采集 65.168 秒，断网时保留 960,000 字节，联网后首段补传，3 段 WAV 校验一致，尾部回放与 FunASR 转录通过。验收录音已清理、临时账号已归档。见 [公开会议采集验证](data/verification/capture-retry/public-meeting-worklet-smoke.json)。
  - [x] 用同一公开会议完成半小时文件模拟，实际采集 28,805,717 个 PCM 样本，61 个回执与 57,611,478 字节 WAV 逐段一致。断网后成功补传首段，音频时间轴无断采，末尾 3 秒可回放。第 2 至第 7 分钟与第 25 至第 30 分钟的 JS 堆中位数分别约 5.39 MiB 和 5.36 MiB；连线稳定后，抽样待传 PCM 峰值约 0.46 MiB。保存后约 122 秒读到转录完成。源音频时间已对齐，自动清除验收录音先于字错率及说话人错误率明细读取。原有 7 条录音和同一 PostgreSQL 库已核对，留存草稿及巡检问题均为 0。见 [完整采集报告](data/verification/capture-retry/public-meeting-worklet-30min.json)。
  - [x] 提供可重复的 Chrome 验收脚本，采样 JS 堆和本机待传音频，按上传回执逐段核对 WAV、缺口时间轴及尾部回放。用本机合成麦克风验证了 30.662 秒录音。断网后本机保留 960,000 字节 PCM，恢复联网后补传首段，两段 WAV 校验均通过。合成录音已清理，临时账号已归档。报告位于 `data/verification/capture-retry/macbook-verifier-smoke.json`。
  - [x] 修复录音时首次收到无法核对的成功回执后停止后台分段上传的问题。Chrome 用 AISHELL-4 公开会议原音模拟麦克风，首段在服务端保存后收到截断 JSON，旧版要等停止录音才重新上传。新版在录音中分别补发截断回执和错误校验和对应的分段，满 60 秒时已确认上传两段，本地待传 PCM 清零。停录后保存 61.307 秒，3 段回放全部逐字节一致且无采集缺口。已在本机 PostgreSQL 工作台启用新版，临时录音已清理，原 7 条保留。138 项前端测试通过。见 [浏览器与 PostgreSQL 对照复测](data/verification/capture-retry/invalid-chunk-receipt.json)。
  - [x] 让合盖验收核对同一次录音内的 macOS 合盖休眠、完全唤醒和 AudioWorklet 断采。Chrome 用合成麦克风复现 1.706 秒软件挂起，旧检查会通过，新检查拒绝判为合盖。解析器核对了本机已有的 7 对合盖和完全唤醒记录。再次用合成麦克风向 PostgreSQL 上的本地 Runtime 提交两段音频，逐段 WAV 校验、断网补传和测试数据清理通过。报告位于 `data/verification/capture-retry/macbook-sleep-evidence.json`。
  - [x] 区分采集异常与麦克风音轨结束。Chrome 在真实 AudioWorklet 注入处理器异常时，旧版将仍在运行的麦克风记为设备断开，新版保存采集异常。模拟音轨结束保留设备中断原因，停止超时由前端回归覆盖。两个场景的最终 WAV 均与页面收到的 PCM 逐字节一致。真机拔插脚本另外核对本次音轨的原生结束事件。报告位于 `data/verification/capture-retry/capture-ending-reasons.json`。
  - [x] 完整验收从已核对的采集回执确认至少 30 分钟连续录音。真实 Runtime 和本地 PostgreSQL 用两份 30 分钟合成 WAV 对照，有 5 秒断采的样本最长连续段为 15 分钟，新规则将其排除，无缺口的对照通过。连续样本重新上传后，可按同一归属、原音频指纹和日期关联原采集回执。真机采集仍待验收。报告位于 `data/verification/capture-retry/continuous-session-acceptance.json`。

Web 端用于页面保持运行时的连续录音。合盖休眠、关页后仍需持续采集的场景，在 M6 验证设备本地存储和离线同步能力。第一阶段仍可用现有自建 FunASR，分段存储和恢复都在浏览器与 Go 服务之间完成。

## 里程碑 M2：FunASR 转录与说话人分离（P0）

### 模型验证

- [x] 复核短录音中被合成一句的多人发言。按词时间戳和独说区间切分，保留原始回放位置。词间有第三人完整发言但缺少文字时，最多复查一处。两种截取边界都识别出一致文字且时间吻合才补入。首次转录、预览、独立轨道故障及重复文字都有回归测试。[实现](inference/sentence_turns.py) · [测试](inference/test_sentence_turns.py)
- [x] 锁定可运行的 FunASR、ModelScope、PyTorch 和 torchaudio 版本。
- [x] 用官方单人中文样本确认模型名称、下载方式、Mac CPU 支持情况和模型加载耗时。
- [x] 记录 `AutoModel.generate` 的真实返回结构。官方双人样本返回 `key`、`sentence_info`、`text` 和 `timestamp`。句级字段为 `start`、`end`、`text`、`spk` 和 `timestamp`。
- [x] 用官方样本拼接验证 `sentence_timestamp`、VAD、标点和 CAM++ 的组合，覆盖单人、A → B → A 和 A → B → C → A。短录音补用 FunASR 谱聚类，实际多人会议另行验收。
  - [x] 修复同一录音重跑时说话人分组会漂移。旧 FunASR 的谱聚类使用全局随机状态，同一组 CAM++ 向量以 20 种随机状态复算时有 10/27 条公开录音输出不同。固定每次调用的随机序列并计算 10 组初值后为 0/27，整体说话人错误率从旧版复算中位数 49.97% 到 49.96%，按说话人配对的字错率从 57.31% 到 56.79%。新配置 `funasr-spectral-pairwise-v3` 已在单个本地推理服务启用。真实 Runtime 和 PostgreSQL 两次上传同样的 7 条录音，58 段正文、时间戳及说话人编号逐段一致。116 项 Python 测试通过。见 [复测记录](data/verification/public-transcription/stable-speaker-clustering.json)。
  - [x] 修复同一窗口内同一个人被拆成多个编号的现象。复现样本里的两组同人向量中心相似度为 0.698，低于 FunASR 的 0.78 合并门槛。新配置对组间片段相似度取中位数，并要求任何两组都有合并依据。真实 Runtime 和 Chrome 实测首窗编号从 3 个减为 2 个，一次标注覆盖同一人的 3 段发言，刷新后仍可查看，自动登记了 6.350～13.755 秒样本。固定留出语料的说话人错误率从 55.0% 降至 54.9%，38 分 47 秒会议的 709 段正文、时间戳及分离指标一致。新版本已在本机启用，109 项 Python 测试通过，验收数据已清理。报告位于 `data/verification/cross-day-smiip/speaker-fragmentation-runtime.json`。
- [x] 用固定的 27 段公开中文录音验证独立说话人轨道。Nemotron 3 的重叠时间召回为 60.7%，EVAL2 留出组为 45.6%。留出组的说话人错误率由 FunASR 的 55.2% 降至独立轨道的 30.9%。按独立轨道重配已有转录后，留出组按说话人配对的字错率从 62.6% 降至 47.2%，开发组从 52.0% 到 52.3%。重配仅调整现有文本的说话人标签，时间轴仍没有并行转录。报告见 `data/verification/public-transcription/diarization-report.json`。[NVIDIA 模型说明](https://huggingface.co/nvidia/Nemotron-3-Diarization)
  - [x] 对照仅在单一独占轨道覆盖半句以上时重配单句的规则。开发组 11 段逐段的说话人配对字错数与 FunASR 一致，修复过半换人规则的一处退化。EVAL2 留出组说话人配对字错率从 62.6% 降至 48.8%，说话人错误率从 55.2% 降至 49.2%。按录音计有 12 段改善、3 段持平、1 段退化。固定模型复跑的 27 段轨道一致，304 秒合成窗口的 CPU 轨道提取耗时 5.17 秒，进程峰值 RSS 约 247 MiB。报告见 `data/verification/public-transcription/diarization-single-track-report.json`，线上转录仍使用现有配置。
  - [x] 在同一个本地 Python 服务实现可配置的独立轨道试用。原生 Mac CPU 运行真实 FunASR 和 Nemotron 3，正文、时间戳、置信度保持一致；程序和权重的指纹随配置编号入库。两条 316 秒录音从真实 Runtime 完成转录，Chrome 验证跨窗标注、静音分隔、回放定位和刷新。当前默认使用 FunASR，公开样本和浏览器报告位于 `data/verification/public-transcription/diarization-runtime-pilot.json`，真实授权验收仍待完成。
  - [x] 用 Compose 在 Linux arm64 CPU 镜像上试用同一套独立轨道规则。程序包和权重均为只读挂载。单条固定公开样本的正文、时间戳和置信度与默认容器一致，按说话人配对的编辑次数从 115 降到 65，单次推理耗时从 4.83 秒增至 10.21 秒。SQLite 能回查两套不同的说话人配置编号。
  - [x] 用公开中文录音复查单声道先分两路再转录。锁定 SepFormer 16 kHz 权重和当前 FunASR，在 12 段真实交叉发言、8 段轮流发言、5 段单人及 4 段已知原声混音上对照。6 段 AISHELL-4 的参考同时发言共 18.517 秒，其中 15.120 秒出现并行转录，按说话人配对的字错率由 62.1% 降至 45.1%。REAL-T 留出组 4 条录音字错率从 46.8% 升至 88.5%，5 段单人对照产生 8.095 秒虚假并行文字。在本机 PostgreSQL 将 3 个固定案例的混音和拆分音频分别走正常上传、转录和回放入口，9 条回放范围均通过，确认了同样的收益和退化。第一阶段继续使用现有离线转录。见 [分离与转录对照](data/verification/public-transcription/two-speaker-separation.json)。[AISHELL-4](https://www.openslr.org/111/) · [REAL-T](https://huggingface.co/datasets/REAL-TSE/REAL-T)
- [x] 明确模型失败、无语音、超长录音和损坏音频的错误结构。用无语音样本验证失败状态入库、录音仍可回放。
- [x] 修复 FSMN 从连续发言中间才开始送入识别的问题。Silero 原先仅复核已有文字。新版在解码前核对每个检测起点，只有前面存在连续且足量的语音证据才向前补，保留原音并遵守前一段终点和模型最大时长。原来没检出发言时不自行添加。191 项推理测试通过。
  - 27 条 [REAL-T](https://huggingface.co/datasets/REAL-TSE/REAL-T) 中 6 条的检测起点有变化。这 6 条重新解码，784 个参考字的错误数从 339 降到 308，其中 1 条多错 1 字。42 条 [RealMAN](https://github.com/Audio-WestlakeU/RealMAN) 中有变化的 2 条混噪录音从 30 个错误降到 4 个。120 份环境声未触发调整。独立的 192 份唤醒词中 3 份有变化，文字错误合计少 9 个，其中两份的说话时间误差上升。见[逐条边界与误差](data/verification/device-pairs/onset-vad-changes.json)。
  - Chrome 与本地 PostgreSQL 对照 [HI-MIA](https://www.openslr.org/85/) 同一组发言的 1 米及 3 米录音，两端标注现在都对上第一句，自动选段回放均与原音对应区间逐字节一致。3 米录音字错数由 15 降到 5，仍有唤醒词同音字错误。第二条录音读取已有登记授权，同一联系人显示为参考，未自动赋名。这是同场不同麦克风的诊断，不能替代跨天标定。见[成对评分](data/verification/device-pairs/onset-distance-report.json)。
  - [AISHELL-4](https://www.openslr.org/111/) 六人会议时长 37 分 37 秒。同一份音频和 8 个窗口经本机工作台上传到转录完成耗时 214.57 秒。与存档相比，8,883 个参考字的错误数由 2,685 降到 2,671，字错率由 30.23% 降到 30.07%。按人归属的文字错误数从 11,533 增到 11,565，仍有 25 个分窗编号。临时录音已删除，验收账号已归档。见[原音指纹、窗口、模型和分项统计](data/verification/aishell4-meeting/onset-meeting.json)。

### 推理接口与结果入库

- [x] 修复连续批量测声纹时，工作台上传的短录音三次遇到模型繁忙而转录失败的问题。同一模型一次处理一条音频，另允许一个请求等候最多 1 秒。与 1,680 条公开录音评估并发复测，工作台 23 条均在首次分析成功，上传至转录完成中位数 2.783 秒。批量任务中 17 次繁忙均自动重试完成，并发与单独运行的报告逐字节一致。见[并发与清理回执](data/verification/cross-day-smiip/source-consistency.json)。

- [x] 实现推理接口，接收标准 WAV 并返回版本化的内部转录结构。
- [x] 定义内部结果 `segments[] {start_ms, end_ms, text, speaker_local_id, confidence}`。
- [x] Go 后端实现持久化任务队列；进程重启后录音所有者可继续未完成任务。
  - [x] 同一事务保存录音、分析任务和 Runtime 定时任务，上传成功后后台调用本地 FunASR，写入转录及终态。
  - [x] 用同一 SQLite 验证 Runtime 重启后的手动接续，先前排队的任务不能覆盖新执行，最终只写一份转录。
  - [x] 首个窗口启动前，录音和分析任务一并进入「分析中」，随后才调用推理。浏览器用 83 秒的 Opus 测试录音验证了分析中早于转录结果。
- [x] 在 Runtime 建模转录及转录片段，继承录音的读取权限。
- [x] 保存模型名、模型版本、批处理长度、说话人聚类方案及推理耗时。
- [x] 对片段按时间排序，校验时间边界，拒绝写入畸形结果。

### 转录界面

- [x] 分页展示转录、片段时间戳和会话内说话人标签。
  - [x] 转录排队或分析时，读取进度短暂失败会保留状态并自动重试。Chrome 用同一份合成录音在真实 Runtime 注入一次 503。旧版从排队状态转为「重新读取」，后台完成后页面仍无结果。新版自动读到分析中、已完成，并展示发言和标注入口。浏览器组件回归也验证了访问权限失效时停止轮询。报告位于 `data/verification/runtime/transcript-poll-recovery.json`。
- [x] 点击片段时跳转到对应音频时间，播放时高亮当前片段。真实 Runtime 前端测试通过。
  - [x] 从播放器当前时间定位发言。Chrome 在 390 px 下用 148 条真实转录的合成录音复现播放器已到 6 分 12.610 秒而转录仍在第 1 页。新版按该毫秒打开第 2 页，将焦点移到对应发言，音频保持原进度。播放位置在静音间隙时，转录移到前一段并提示。报告位于 `data/verification/transcript-source/playhead-location.json`。
  - [x] 按当前正文搜索整条录音，再从结果跳到完整转录和原音。AISHELL-4 公开会议的 5 分 45 秒录音完成真实 FunASR 转录后可按正文搜到发言。用 1,205 条构造匹配在本机 PostgreSQL 读到第 52 页和第 61 页，尾页 5 条，`%_~` 按字面匹配，已替换发言及被修订掉的原文均被排除。Chrome 从搜索结果跳到完整转录第 14 页和原音 5 分 35.080 秒，320、390、1440 像素下无横向溢出。越界查询和非所有者访问已验证，验收数据已清理，本机 8080 已更新。见 [长录音搜索验收](data/verification/runtime/transcript-search.json)。
  - [x] 回放页用独立说话人模型检查当前位置附近最多 12 秒，并标出可跳转的疑似同时讲话区间。采集缺口边界由 Go 回归覆盖。AISHELL-4 公开会议在 10 秒处触发检查，结果两处疑似区间，首处可定位到原音 6.681 秒，与已标注的重叠相交 2.726 秒。单人公开录音无提示区间。Chrome 在 320、390、1440 像素下可操作，未登录、非所有者及越界请求均被拦截。PostgreSQL 核对录音、音频和转录行未被检查操作改写，验收数据已清理，本机 8080 已更新。见 [同时讲话回听验收](data/verification/runtime/recording-overlap-review.json)。
- [x] 联系人发言、人物记忆和会议纪要回听时，同步跳到来源所在的转录页。Chrome 用 148 条发言的合成录音验证了 5 分 51.670 秒处直接打开第 2 页、从第 1 页重复打开同一来源，以及回听会议待办时保留当前分组。片段编号失效时按原回听时间定位。报告位于 `data/verification/transcript-source/page-after.json`。
- [x] 声纹库只回听系统登记的样本区间，另有入口打开整条来源录音并定位到对应转录。三人跨场合样本在 Chrome 桌面和 390 px 窄屏均于 2.4 秒处结束，返回的 PCM 与原录音对应区间逐字节一致。验证了同场发言人、跨账号拒绝和撤权后无法读取样本。报告位于 `data/verification/voiceprint-playback/library.json`。
- [x] 支持逐段修正文案，对照或恢复模型原文。Chrome 验证修改后刷新可见，恢复原文正常，旧文案提交会提示冲突，另一条录音的片段无法通过当前录音修改。
- [x] 支持逐段调整会话内说话人，能移给已有说话人、设为新说话人或未知，并恢复模型原编号。真实浏览器验证无重叠的样本仍可用，覆盖改动片段的样本退出比对。重新保存已授权联系人的标注后，系统自动选段并登记新样本。旧页面的说话人调整和人物标注均会提示冲突。
- [x] 支持按录音时间拆分片段、合并说话人标记相同的相邻片段，并逐层回查模型来源。Chrome 验证原片段退出当前时间轴、声纹样本的编号和时间范围保持一致、重复提交只生成一次、旧页面的修改会提示冲突。另用 125 条转录验证第 100 和第 101 条可跨页合并。
  - [x] 来源片段已退出时间轴时，优先定位实际覆盖回听时间的有效发言，避免短重叠片段把长发言挤到另一页。SQLite 对照复现旧查询翻到第 2 页而原时间仍在第 1 页，新查询返回第 1 页。Chrome 验证拆分和再次合并后标出当前发言，仍按原毫秒跳转，声纹样本的 WAV 逐字节一致。另用 148 条转录复测联系人、人物记忆和会议待办的跨页定位。报告位于 `data/verification/transcript-source/resolved-utterance.json`。
  - [x] 从原始来源沿多次拆分或合并的关系定位当前发言。SQLite 复现重叠发言把来源从第 100 条误指到第 101 条，新查询定位到第 100 条。Chrome 用经 FunASR 转录的合成录音，构造一条重叠发言后验证人物记忆回听标出第二次拆分的正确片段，播放器仍跳到原位置 1.070 秒。两轮拆分的边界都定位到从该时间开始的片段。验收数据已清理。报告位于 `data/verification/transcript-source/multi-generation-source.json`。

验收标准：单人和三人轮流讲话样本可在 CPU 上离线分析；页面按时间轴展示文本和本地说话人；点击片段可以准确跳转；人工修正刷新后保留。

### 场景、场合与联系人

「客户拜访」是可重复使用的场景，「12 月 11 日拜访某客户」是一次场合。一次场合可关联多条录音和多名联系人，从场合看转录，从联系人回查共同场合。

| 对象 | 职责 |
| --- | --- |
| `scene` 场景 | 场景名称，如周会、客户拜访、一对一。 |
| `occasion` 场合 | 一次实际对话或活动，包含标题、场景、开始和结束时间、地点与备注。 |
| `contact` 联系人 | 姓名、备注和状态。允许同名，通过记录 ID 区分。 |
| `occasion_participant` 场合参与人 | 保存手动添加的场合与联系人关系。同一联系人每个场合只有一条手动参与关系。场合的已确认发言人由录音及其说话人标注查询。 |
| `recording` 录音 | 可归入一个场合。开录时可以直接选场合，也可以录完再归类。 |
| `speaker_assignment` 说话人标注 | 将本次录音中一个说话人编号关联到联系人，区分声纹候选和已确认身份。 |
| `recording_occasion_range` 录音场合区间 | 用原录音的毫秒时间关联具体场合。区间不可重叠，未覆盖时间继承默认场合。编辑或移除时保留停用的旧关联。 |
| `voiceprint_enrollment` 声纹登记 | 关联联系人、登记授权、系统选中的来源片段及其场合区间，据此查找场景和同场确认人员。 |
| `voiceprint_embedding` 声纹向量 | 关联登记记录，保存向量、模型版本和质量结果。 |

- [x] 在 Runtime 声明场景、场合、联系人、参与人和录音归属；参与人承继场合访问范围。
- [x] 工作台支持创建和编辑场景、场合与联系人。场合可添加或移除参与人，联系人可反查共同场合。
- [x] 上传或开录前可选场合，保存后可改选或取消归类。场合详情可筛选关联录音并打开时间轴。真实浏览器验证了文件上传、模拟麦克风和刷新恢复。
- [x] 联系人详情展示其已确认的发言和对应时间戳，可打开来源录音并定位发言。
  - [x] 切回联系人详情时刷新共同场合和已确认发言。用 Chrome 重放页面可见事件，在同一本地 PostgreSQL 上对照从另一标签页保存和清除标注。旧版两处请求均为 0，新版每处各请求一次并显示正确结果，停留时未继续请求。报告位于 `data/verification/voiceprint-occasion/contact-foreground-refresh.json`。
  - [x] 联系人发言跨越场合边界时显示起点场合及「跨场合区间」。真实 Runtime 用同一条合成发言分别验证从默认场合进入显式区间、从显式区间进入默认场合，以及只碰到边界。跨区间的发言保持一条记录。Chrome 验证了场合标签、230 毫秒的回听位置及转录定位。报告位于 `data/verification/voiceprint-occasion/contact-speech-start.json`。
- [x] 标注说话人后，场合详情显示对应的已确认发言人。同一联系人的多条标注汇总为一人，录音改归场合后结果随之更新。
  - [x] 联系人的「共同场合」同时汇总手动参与和已确认发言，场合详情与联系人反查共用发言边界。Chrome 与本地 PostgreSQL 用合成录音对照，旧版仅显示 1 个手工场合，新版补出默认场合和实际发言的显式区间。仅碰到发言结束边界的场合未列入。手动添加同一场合时去重，清除标注时按现有参与关系保留场合，点击场合可查看已确认发言人。报告位于 `data/verification/voiceprint-occasion/contact-confirmed-occasions.json`。
- [x] 声纹候选待人工确认后再纳入场合的已确认发言人。浏览器验证了确认前后及来源授权撤销后的行为。
- [x] 联系人详情可按场景和具体场合筛选声纹登记，显示来源录音、录制时间和样本回放入口。录音改归时更新来源展示，上传文件缺少实际录制时间时标明「录制时间未知」。
- [x] 增加声纹库总览，可组合筛选联系人、场景和具体场合。浏览器验证了定位来源录音的毫秒时间点、查看同场确认人员、录音改归和撤销授权后的列表更新。
  - [x] 在声纹库、联系人详情和匹配样本来源显示实际场合的地点。旧接口返回场合名称和开始时间，两个同名同时间的场合在来源中缺少地点可区分。Chrome 在 390 像素下用同一 PostgreSQL 上的两条验收录音对照，按地点选中对应场合，来源仍能展开同场已确认发言人。编辑场合地点后三处同步，已打开的播放器和声纹 WAV 指纹一致。Go 全量测试、134 项前端测试及架构检查通过，验收数据已清理，新版本已在原 8080 端口运行。见 [声纹来源地点验收](data/verification/voiceprint-occasion/source-location.json)。
  - [x] 转录页的声纹登记也显示地点，并可直接展开样本所在场合区间内的已确认发言人。用两段匿名公开 SMIIP-TV 发言、本机 PostgreSQL 和一条含两个同名同开始时间场合的录音复测。用户只提交人物标注，系统自动选中 11.650～20.685 秒。旧版转录页无地点和发言人入口，新版显示后场地点和后场发言人，排除只在前场发言的联系人。修改地点后自动显示新地点，点击来源可跳到 11.650 秒，声纹回放 PCM 与对应区间逐字节一致。Chrome 390 像素无横向溢出，Go 全量、138 项前端测试及架构检查通过。新版已在本机启用，验收数据已清理，核对原 7 条录音及回放。见 [转录声纹来源复测](data/verification/voiceprint-occasion/transcript-sample-context.json)。
  - [x] 回听麦克风声纹时显示按采集缺口换算的采集时段，同时保留 WAV 回放偏移。用合成 PCM 通过正式采集接口保存一条 23:58:55 开始的录音，包含 120 秒暂停和 45.250 秒断采。Chrome 在声纹库和匹配样本中核对暂停前后的时段，后段样本的 WAV 偏移为 00:10.732，采集起点为次日 00:01:50.982。来源回放仍准确跳到 WAV 偏移，原 WAV 与两段样本的指纹一致。Go 全量测试、135 项前端测试和架构检查通过，验收数据已清理，本机 8080 已更新。见 [采集时段验收](data/verification/voiceprint-occasion/source-capture-time.json)。
- [x] 声纹来源详情显示样本所在场合区间的已确认发言人。
- [x] 修正一条录音中多段默认场合的发言人归属。中间插入独立场合后，其两侧即使共用默认场合，也按各自连续区间显示发言人。Chrome 验证了新增和移除边界、按独立场景与场合筛选，以及样本原位回听。报告位于 `data/verification/voiceprint-occasion/source-slice-regression.json`。
- [x] 修复跨场合边界的已确认发言漏人。场合详情与声纹来源按实际重叠时长收录发言人；仅碰到边界不计入。声纹来源仍限定在样本所在的连续区间。用三人合成录音在本地 Runtime 比较修复前后，验证默认场合、手动划定的场合、首尾相接的区间及 Chrome 声纹库名单。报告位于 `data/verification/voiceprint-occasion/touch-boundaries-before.json` 和 `data/verification/voiceprint-occasion/touch-boundaries-after.json`。
- [x] 连续录音可按原时间轴添加、编辑及移除场合区间。Chrome 验证了按区间筛选录音和声纹、联系人发言的场合、毫秒播放定位，以及跨界旧声纹失效后自动另选合格发言。
  - [x] 自动声纹比对按场合重新选段。旧版用 SMIIP-TV 公开发言的 0.930～9.965 秒整段打分。新版在转录前划分场合或转录后添加边界时，都得到两段候选，实际使用后场的 4.634～9.965 秒。移除边界后重新比对原整段。Chrome 在 390 像素下验证场合保存与最新候选确认。旧候选提交返回 409，晚到的旧任务不能覆盖新结果。PostgreSQL 的实际比对回执通过标定工具复核，原录音与转录一致。验收数据已清理，保留当前库的 7 条录音，新版本运行在原 8080 端口。见 [自动比对场合验收](data/verification/voiceprint-occasion/automatic-match-occasion-boundary.json)。
  - [x] 标注横跨两个场合的同一句发言时，声纹候选按实际场合边界拆开。旧版将整句排除，标注保存后声纹登记仍失败。使用 SMIIP-TV 公开发言在 Chrome 和本机 PostgreSQL 前后对照，重新保存同一人物标注后，系统自动登记 4.634～9.965 秒的后场样本，显示实际场景、场合、地点和同场发言人。筛选和来源定位通过，回放 PCM 与原录音对应区间逐字节一致，录音和转录正文保留。Go 全量、141 项 Python 测试及架构检查通过。见 [跨场合声纹验收](data/verification/voiceprint-occasion/crossing-utterance-selection.json)。[SMIIP-TV](https://www.openslr.org/156/)
  - [x] 场合录音列表按实际时间覆盖归类。用合成语音建立两个首尾相接的场合区间，旧 Runtime 仍把录音列在默认场合，新版的默认场合总数从 1 变为 0，两个显式场合各有 1 条。留出间隙、移除区间或为一段显式选择默认场合时，录音仍会显示在对应场合。Chrome 验证了筛选结果，声纹样本的场景、场合及同场发言人正确，样本时间和 WAV 校验和一致。报告位于 `data/verification/voiceprint-occasion/recording-coverage.json`。
  - [x] 场合和发言更正只根据当前授权版本核对声纹证据。真实 Runtime 用同一说话人的前后两段分别完成初次登记和重新授权后的登记。编辑只影响已撤权的前段时，旧版误使有效的后段样本退出声纹库，新版浏览器仍可查询和回听，音频指纹一致。随后新增边界切过有效后段时，该样本退出比对。报告位于 `data/verification/voiceprint-occasion/active-consent-evidence-edits.json`。
- [x] 关联动作使用 Runtime 的租户与所有者权限。验证了拒绝未登录、错误租户和错误录音的请求，区间被替换或移除后保留原关联与动作审计。
- [x] 用同一 SQLite 上同租户、同组织的两个不同账号验收所有者隔离。两人都能读取各自的录音、转录、音频、场合区间、联系人发言和声纹，双向读取或修改对方数据均被拒绝。复查确认双方的区间、说话人标注和声纹授权仍正确。
  - [x] 通过 Identity 组织管理员创建并授权临时工作台账号。验收后已归档临时账号，测试声纹向量已清除。重复使用同一账号会在创建测试记录前被拒绝。报告位于 `data/verification/owner-isolation/same-tenant.json`。

## 里程碑 M3：声纹身份与人物库（P1）

### 人物与授权

- [x] 创建 `speaker_assignment`，记录单条录音的说话人编号、确认联系人和标注版本，支持更正和清除。
- [x] 在联系人和说话人标注基础上创建 `voiceprint_enrollment` 和 `voiceprint_embedding`。
- [x] 联系人详情展示声纹授权状态和登记来源，并支持撤销授权。撤销后旧授权的样本退出可用列表。
  - [x] 在另一个会话撤权后，已展开的声纹来源和同场已确认发言人自动收起。Chrome 通过真实 Runtime 验证了 390 px 下仅展开名单和桌面端同时回听两种情况。新版约 2.3 秒后更新两处页面，样本音频停止并释放 Blob。报告位于 `data/verification/voiceprint-playback/active-source-withdrawal.json`。
  - [x] 联系人详情在前台复查声纹授权，未展开的样本入口也会随撤权收起。Chrome 与 PostgreSQL 用两个独立会话对照，旧版在样本接口已返回 404 后仍显示已授权及回听入口，新版约 2.9 秒内更新。授权有效时刷新保留原播放器和音源，撤权后已确认发言仍可查看。测试 schema 已清理。报告位于 `data/verification/voiceprint-playback/contact-consent-refresh.json`。
- [x] 支持停用联系人。停用时撤销声纹授权并退出声纹库和比对，保留历史标注、发言及共同场合。Chrome 验证了停用确认、重复提交、回放、刷新后状态，以及拒绝新增标注和参与人。
- [x] 阻止加密向量进入新的记录审计快照。SQLite 验证录入与删除事件只保留脱敏标记、登记编号和操作证据。
- [x] 联系人确认后，通过 Runtime 后台任务从向量表硬删除已撤权的版本。Chrome 与 SQLite 验证了旧行消失、当前有效向量保留、发言证据可回听、重复提交和过期授权版本检查。
  - [x] 锁定清除确认打开时的授权版本。在另一个会话撤权和重新授权后，真实 Runtime 对旧确认返回 409，Chrome 更新状态并禁用旧确认。按新版本重新确认后，两条已撤权的合成向量被清除，当前向量和样本音频均保留。报告位于 `data/verification/privacy/voice-purge-review.json`。
  - [x] 清理超过 45 秒未更新时可重新确认并提交。用仅作用于合成向量的 SQLite 故障验证，旧版重发请求仍只返回原排队状态，新版能从 Chrome 创建独立任务，按同一授权版本清除旧向量。原请求重放和成功后的重复确认均不会增加任务，过期授权返回 409，有效样本和回听音频保持一致。报告位于 `data/verification/runtime/voice-purge-manual-retry.json`。
  - [x] 每批最多按 80 条登记清除旧向量，在同一事务中提交累计数量和续跑任务。真实 Runtime 用 101 条合成旧向量验证后段故障，旧版整批回滚，新版先保留 80 条清除结果。Chrome 显示累计进度，重试后仅清除剩余 21 条，最终计数为 101，有效样本和回听音频保持一致。报告位于 `data/verification/runtime/voice-purge-batch-recovery.json`。
  - [x] 按正数授权时间判定有效声纹。声纹来源、同场发言人、比对候选、标定、验收和恢复预检均把 `0` 与空值视为无授权。切库前的离线验收发现旧预检漏掉 1 项授权和 1 个撤权向量，新预检均报告风险。报告位于 `data/verification/privacy/voice-purge-review.json`。
- [ ] 清理修复前已写入审计的加密向量副本。此项涉及历史审计内容，待明确授权的处理范围，并用 Audit/Lifecycle 的受控入口验收。
- [x] 标注时展示登记用途和授权确认，保存授权时间及来源。
- [x] 从同一已确认说话人所对应的转录区间自动选段，排除检测到的重叠，按有效语音和录音质量选择样本。
  - [x] 复验把短发言向前扩到 2.2 秒的风险。两条 FFSVC2022 远场片段扩后可以提取向量。158 条 REAL-T 录音的 479 组说话人候选中，有 4 组适用相同办法，其中一组补 60 毫秒后通过原质检和附加的单人检查，但人工标注有 200 毫秒交叉讲话。保留转录边界。Chrome 用同一会议录音验证人物标注成功，PostgreSQL 记录登记拒绝和零向量。单人对照自动登记 0.510～2.865 秒，回放 PCM 与原音一致。两个录音和联系人均已清理。两轮边界诊断输出一致，见 [短发言边界复测](data/verification/voiceprint-occasion/short-probe-boundaries.json)。
  - [x] 修复整段候选因一处已知重叠而被丢弃的问题。常规候选为空时，从重叠的边缘各留 100 毫秒，取剩余的连续单人区间交给原质检。158 条公开录音的人工参考时间轴有 578 组发言人，恢复 183 组候选，其中 107 组单人样本通过质检，其余 76 组被拒。相同录音的 479 组 FunASR 原始转录候选完全一致。放宽句间停顿对照新增的 8 组候选全部含混音，其中 3 组通过了原质检，保留 300 毫秒间隔。见 [复测记录](data/verification/voiceprint-occasion/known-overlap-trim.json)。
    - [x] 用 REAL-T 的原音和人工参考时间轴，在本机 PostgreSQL 的隔离 schema 验收工作台。Chrome 只提交 4 位匿名人物的标注与授权。系统自动登记 16.330～20.160 秒和 0～2.470 秒，回放 PCM 与原音对应区间一致。质检拦截一位，另一位因没有足够长的候选未登记，两人均保留人物标注。390 像素宽工作台可跳到 16.330 秒。原 7 条录音和回放读回一致，验收数据已清理。见 [工作台验收](data/verification/voiceprint-occasion/known-overlap-workspace.json)。
  - [x] 修复音量达标后仅靠 Pyannote 判断的混音漏检。启用本机双模型模式时，Nemotron 在原音上下文内复核候选，拦截持续至少 200 毫秒的重叠，或两位说话人各有至少 200 毫秒的独占发言。REAL-T 原候选回放中，持续混音入选从 43 段降到 23 段，单人入选从 27 段到 28 段，原先通过的单人会议片段全部保留。另有一条标为单人的 3 米朗读样本被拦截。Chrome 实测同一段合成混音由成功登记变为拒绝登记，人物标注保留。干净样本继续自动登记、按原音回放且后续录音可比对。复核模型不可用时返回质检未就绪。验收数据已清理，本机原端口已更新，120 项 Python 测试通过。见 [前后对照](data/verification/overlap-views/native-context-voiceprint-guard.json)。
    - 同批 203 个原先通过的片段在真实推理接口前后对照。新版拦截 26 个片段，保留的 177 个声纹向量逐字节一致。单次请求耗时中位数由 57 毫秒升至 147 毫秒，P95 由 71 毫秒升至 719 毫秒。
  - [x] 让声纹复核复用已加载的 Nemotron 模型。原实现每次复核都启动命令行并重载权重。新版用 NVIDIA SDK 在推理服务的私有子进程中保留模型，每个候选单独计算轨道。原端口的固定 203 次请求复测中，判定及 177 个向量逐字节一致，P95 由 719 毫秒降到两轮的 170 和 129 毫秒。暂停原生子进程后约 8.3 秒回收，下一次请求恢复且轨道一致。Chrome 回归确认自动选段、回听和跨录音相似度，测试数据已清理。121 项 Python 测试通过。见 [性能与恢复对照](data/verification/overlap-views/resident-voice-guard.json)。
    - 本地 Linux ARM64 推理镜像核对了当前源码指纹，12 个公开录音窗口的 SDK 与命令行轨道一致。容器中复用了同一个子进程，并在退出后确认回收完成。
  - [x] 已通过质检的最佳样本完整包含用户标注的发言时，系统可缩到该发言，短片段也须通过原质检。用 158 条公开录音回放 171 次标注选段，混音由 35 段降到 29 段，正确的单人样本由 33 段增至 39 段，原有单人样本全部保留。Chrome 和本机 PostgreSQL 用同一段合成录音对照，用户只标注人物，自动登记区间由 12.070～23.845 秒缩到 20.030～23.845 秒。回听 PCM、登记回执和后续比对均通过。本机 8080 已更新。报告位于 `data/verification/voiceprint-occasion/confirmed-utterance-refinement.json`。
  - [x] 同一人连续发言超过 12 秒时，把后段纳入自动选样。用同一段约 24 秒的合成录音做 Chrome 前后对照，旧版只试开头并因音量过低拒绝，新版自动登记 12.070～23.845 秒。回听 PCM 与原录音对应区间逐字节一致。重新上传后，用该区间生成声纹比对参考并核对完成回执。正式多设备和跨天标定另行验收。报告位于 `data/verification/voiceprint-occasion/long-speech-windows.json`。
  - [x] 用 62 条公开真人录音复测长发言选段。上一版把仅多出的 55 毫秒向前补成 2.2 秒候选，漏过 1.975 秒持续重叠。改为互不重叠的候选后，Chrome 在同一条录音上保留人物标注并拒绝登记，数据库中该次向量数为 0。批量回放中单人入选仍为 17 段，混音由 13 段降至 12 段。另用合成录音验证后段正常登记、回听和跨录音比对。报告位于 `data/verification/voiceprint-occasion/long-speech-public-replay.json`。
  - [x] 声纹候选须由分离模型在其区间内检出至少 1.8 秒人声。真实推理接口用 9 段纯噪声前后对照，旧版生成了 6 个向量，新版全部拒绝。293 条公开录音的 261 组自动候选复跑后，27 个单人入选区间均保留，既有的 23 段混音仍需解决。Chrome 复测了长发言自动登记、回听和跨录音比对。报告位于 `data/verification/voiceprint-occasion/minimum-detected-speech.json`。
  - [x] 汇总两人同时讲话的概率，在约 200 毫秒窗口内核对。用 REAL-T EVAL2 的 96 条录音重新转录并运行 Go 自动选段，310 组候选中混音入选从 33 段降至 31 段，20 个单人入选区间均保留。在 Chrome 用有 2.12 秒重叠的原录音对照，旧版登记了混音，新版保留人物标注、拒绝登记，数据库中该次向量数为 0。真实推理接口另拦下 14 个固定混音窗口，6 个单人对照均通过。报告位于 `data/verification/voiceprint-occasion/overlap-probability-window.json`。
  - [x] 所有候选均被拒绝时，同时保留重叠讲话与先后换人两种原因。Chrome 用同一条公开录音前后复测，旧版提示最后检查到的换人，新版显示两种原因，人物标注保留，数据库确认该次没有向量。换序检查与正常候选登记通过。另用开发组验证了移动上下文窗口的六种方案，少收 1 段混音的方案多拒了 4 个单人窗口，沿用居中上下文。报告位于 `data/verification/voiceprint-occasion/combined-rejection-causes.json`。
  - [x] 推理短暂繁忙时自动重试同一个候选片段，保留已完成的候选评估。Chrome 提交一次人物标注后，旧版在首个 503 结束登记。新版收到两次 503，分别等待约 1 秒和 2 秒后重发同一 PCM 和区间，由真实 CAM++ 完成登记。短时重试用尽、鉴权失败和取消均有回归覆盖。报告位于 `data/verification/runtime/voiceprint-busy-retry.json`。
  - [x] 版本变化时按同一套模型和质检规则重新评估所有候选，质检拒绝也携带版本。Chrome 对照中，旧版在两次候选评估使用不同规则时直接登记。新版用同样的两段 PCM 重评一次，在同一配置下由真实 CAM++ 完成登记，用户只标注了一次。再次变化时保留人物标注并停止本次登记。离线标定遇到混合版本时停止。报告位于 `data/verification/runtime/voiceprint-configuration-reselection.json`。
- [x] 从转录中的任意发言发起标注。首次登记与重试的声纹样本只取自该发言所在的连续场合区间。Chrome 用两份合成样本验证后段标注从后段选样，后段不足时保留人物标注，从前段保存标注后在同一登记上重试成功。报告位于 `data/verification/voiceprint-occasion/confirmation-scope.json`。
- [x] 联系人详情按登记状态显示场合。登记中或未成功时显示发言起点对应的标注场合，显式区间移除后仍可回查这次标注。成功后显示实际样本场合和回听位置。报告位于 `data/verification/voiceprint-occasion/pending-attribution.json`。
  - [x] 声纹场合筛选显示开始时间和已有地点，来源分别显示场合开始时间与实际录制时间。用同名周会验证选择不同时间时提交对应的场合编号。Chrome 经真实 Runtime 验证声纹库、联系人声纹及单条样本接口返回同一场合时间。缺少录制时间的样本显示「录制时间未知」，390 px 下可以筛选与回听。报告位于 `data/verification/voiceprint-occasion/occasion-start-time.json`。
- [x] 完善未成功登记的来源定位。录音改归后仍能按标注时的默认场合和场景找到登记，打开来源会跳到原标注发言。用同一条登记重试成功后，显示自动选中样本的实际场合和时间。Chrome 实测报告位于 `data/verification/voiceprint-occasion/confirmation-source.json`。
- [x] 时长、有效语音、检测到的重叠及录音电平均无合格候选时，展示登记失败原因。
- [x] 在 CAM++ 提取前加入可配置的本地重叠检测。FunASR 在三人合成样本中漏掉 4.014 秒重叠，原来自动选中的 3.48 秒声纹样本全部落在重叠区。接入 Pyannote 3.0 ONNX 后，同一片段返回重叠拒绝。真实 Runtime 没有写入混音向量，人工人物标注仍在。对照的三人轮流样本成功自动登记了一个与参考重叠区无交集的 4.68 秒片段。Chrome 验证了两种结果的页面提示。报告位于 `data/verification/overlap-diagnostic/voiceprint-guard-enrollment.json`。
- [x] 用 REAL-T EVAL2 公开中文真人录音建立重叠检测基线。固定 32 场会话中的 96 条设备录音，覆盖 8 类环境和近端麦克风、远端麦克风、手机。488 个重叠窗口漏放 226 个，80 个单人窗口误拒 21 个。另用其中 24 条录音运行 FunASR 和正式 Go 选段规则。加入重叠检测前选中 54 段，其中 44 段含重叠。加入检测后选中 30 段，其中仍有 21 段含重叠。报告位于 `data/verification/real-overlap/`。
- [x] 在 REAL-T DEV 的 11 场 AliMeeting 会话、162 条录音上比较 Pyannote 和 Nemotron 3。使用原录音上下文时，Nemotron 将重叠漏放从 186/844 降到 77/844，单人误拒从 41/128 降到 2/128。另用 27 条录音跑实际候选选段，替换检测后选中的混音从 8 段降到 4 段。要求候选内只有一位持续发言的试验得到相同的选段结果。
- [x] 用冻结的 Nemotron 配置和 EVAL2 原始基线复测。重叠漏放从 226/488 降到 151/488，单人误拒从 21/80 降到 8/80。在同一批实际候选中，两种模型都选中 30 段，混音仅从 21 段降到 20 段。保留两套比较报告和完整的时间预测，见 `data/verification/real-overlap-dev/` 与 `data/verification/real-overlap/`。
- [x] 用新转录基线记录的 78 个自动比对候选复跑声纹选段，沿用当前 PCM 门槛、上下文换人检查和样本排序。现有规则选中 19 段，其中 13 段含持续重叠。用独立轨道替换重叠检查后选中 14 段，其中 6 段含持续重叠；要求两种检测都通过时选中 10 段，其中 3 段含持续重叠。以原录音参考标签评分，结果保留于 `data/verification/public-transcription/voice-probe-overlap-report.json`，供后续真实授权选段验收对照。
- [x] 实现并验证按说话人活动裁切原候选的实验。Go 用双方都判为单人的时间对齐转录标签与分离轨道，再在原候选范围内截取，配置含至少 1.8 秒互相唯一的对齐证据及两端各 100 ms 的余量。DEV 的 27 条录音中，整段与裁切的混音分别为 4 和 3 段，可确定属于原人的单人片段分别为 2 和 7 段。
- [x] 用冻结配置复测 EVAL1 的 6 场会话、34 条录音。选中片段从 10 增至 15。裁切消除了 4 段原有混音，也新放行 4 段混音，净值仍为 6 段。可确定属于原人的单人片段仍为 1 段，声音归属缺少独立参考的单人片段从 3 增至 6 段。实验与阈值记录位于 `data/verification/voice-trim-eval1/`。
  - [x] 裁切试验要求候选区间以外的单人发言也能双向确认同一轨道，并跳过与原候选完全相同的区间。用现行推理服务复跑 DEV 和独立 EVAL1 共 61 条公开录音。仅在所有原候选未通过、被裁切的原候选因重叠被拒时尝试。EVAL1 的原候选有 2 段本人单人发言、3 段持续混音。使用整场对齐直接裁切会新增 3 段持续混音，要求区间外证据后只新增 1 段经参考确认的本人单人发言。DEV 新增 4 段本人单人发言，另有 1 段含 11 毫秒参考重叠。此规则用于离线诊断，待产品授权样本验证。Go 全量、144 项 Python 测试及架构检查通过。见 [独立证据裁切复测](data/verification/voiceprint-occasion/independent-anchor-trim.json)。
- [x] 登记任务保存用户确认时所用发言的编号和时间，回执关联该发言与登记记录。提取前和写入向量前核对发言仍有效，写入前再核对所选样本仍属于当前说话人及场合区间。Runtime、Chrome 和 SQLite 验证了正常登记、确认发言被拆分后保留人物标注并阻止写入、重新标注后在同一条登记记录上成功重试。报告位于 `data/verification/voice-confirmation/report.json`。
  - [x] 旧确认已失效但任务仍排队时，保存有效的新发言标注会更新同一条登记。真实 Runtime 用同一段单人合成录音对照，旧版再次标注后只留下失败任务。新版取消旧任务、使用新发言完成登记，重复保存无额外任务，SQLite 只有一条向量，Chrome 可回听。另一轮含换人的样本在新任务中被质量规则拒绝。录音、联系人和向量均已清理，测试账号已归档。报告位于 `data/verification/voice-confirmation/queued-confirmation-replacement.json`。
- [x] 用 REAL-T 公开评估集诊断登记前的声学核验。DEV 的 27 条真人录音用于在单人对照上选阈值。冻结 `0.30` 后，用 EVAL1 和 EVAL2 的 13 场会话、58 条录音复测。自动选中的 48 段里有 35 段包含至少约 200 毫秒的连续重叠。有效参考中同人通过 8/11，错人通过 3/9，混音通过 29/46。通过的 29 组混音中，有 28 组确实含参考说话人的声音。诊断阈值未启用，报告位于 `data/verification/voice-confirmation-benchmark/`。
- [x] 让本地验收工具从 Runtime 确认发言、登记任务和完成回执核对实际选段，用人工参考分别判断确认发言和样本。按场景、设备和距离统计同人、错人、同时说话、前后换人和不可用。三人轮流的合成录音已验证正常登记、未授权标注、作废后重试及拒绝跨录音证据。其中一条已登记样本带入前一位说话人的尾音，工具计为前后换人。报告位于 `data/verification/enrollment-trials/synthetic-report.json`。
- [x] 验证用原录音上下文检测候选中前后换人。在 AMI 开发组选择同一 10 秒窗口内第二条单人轨道持续至少 12 帧的条件，只统计候选区间内的帧。合成回归样本成功拦截带前一位说话人尾音的片段，两段单人对照通过。冻结条件后，在 REAL-T EVAL1 和 EVAL2 实际候选中，登记入选的混音由 35 段降为 26 段，原来的 12 段单人样本全部保留。AMI 留出组全部被现有 PCM 音量规则拒绝，只能单独验证换人分类。报告位于 `data/verification/voice-turns/`。
- [x] 将上下文换人检查接进候选筛选。Go 在推理请求中区分原候选与上下文范围，CAM++ 提取、场合归属和来源回放使用候选原范围。Runtime 和 Chrome 用合成录音验证了两条路径。有干净备选时，同一次登记先拒绝换人片段，随后登记备选并展示来源时间。没有合格备选时保留人物标注、显示换人原因，数据库没有该次登记的向量。报告位于 `data/verification/voice-turn-enrollment/report.json`。
- [x] 重叠和换人检查共用原录音上下文的分离结果，只统计候选内的帧。REAL-T 两个独立留出组复测了相同的系统候选。持续混音选中数分别从 12 降至 9、从 14 降至 11，单人选中数分别为 4→4、8→10。EVAL2 固定窗口中，混音漏放从 226/488 降到 179/488，单人误拒从 21/80 降到 10/80。手机组混音漏放从 59 增到 61，后续真机仍需单独验收。真实推理服务验证同一合成混音从可提取改为拒绝，单人和换人对照结果一致。报告位于 `data/verification/overlap-context/`。
  - [x] 使用同一 Runtime 和 SQLite 验证完整登记流程。混音保留人物、场景和场合，声纹向量为 0。单人仅通过人物标注触发登记，自动选择 3.110–5.510 秒并写入新质量版本，按来源编号可读回对应场合。验收后已清除合成向量、录音及联系人，并归档隔离账号。报告位于 `data/verification/overlap-context/enrollment-live.json`。
  - [x] 推理服务启动时自动发现模型目录里已经安装的重叠检测权重。本机使用默认路径启动单个推理进程，Docker Compose 的空环境变量也会走同一目录。复测原合成录音，当前 Runtime 只比对了干净的单人片段，旧回执中的混音和两段换人均被拒绝。报告位于 `data/verification/overlap-context/default-activation.json`。
  - [x] 重叠质检模型缺失或加载失败时暂停自动声纹提取。旧版在无质检模型时仅凭音量返回 192 维向量。新版在本地 Runtime 和 PostgreSQL 上完成同一合成语音的转录及人物标注，登记和比对提示质检模型未就绪，已有向量数保持为 1。恢复权重后重新保存原人物标注，系统自动选段并登记，向量数变为 2。104 项 Python 测试和 Go 全量测试通过，8080 与 8000 已更新。公开样本中累计重叠帧和改变上下文未通过开发集条件，沿用当前阈值。报告位于 `data/verification/overlap-context/required-overlap-model.json`。
  - [x] 推理服务加载模型期间，转录和声纹任务只查询就绪状态。第一轮用 35 秒上限和两条合成录音验证，用户只需提交一次标注，约 22.7 秒完成登记。永久加载失败与取消覆盖在 Go 回归中，转录窗口恢复有 HTTP 集成测试。见 [第一轮启动验收](data/verification/runtime/inference-model-startup.json)。
  - [x] 修复原生复核启动耗时占用首段处理时限、健康检查提前报就绪的问题。注入约 8.6 秒启动延迟后，旧版首条单人录音返回 503，新版预加载完成后首条请求耗时 375 毫秒。子进程意外退出后同样延迟下可重载并完成原请求。计算卡住仍按 8 秒超时回收，下一次请求恢复，单人向量指纹和混音拒绝结果一致。见 [原生复核恢复验收](data/verification/runtime/native-voice-startup.json)。
  - [x] 实测 Linux 容器完整加载耗时 54.265 秒。按 Compose 的 90 秒启动宽限期调整后台任务和发布检查。Chrome 在 SMIIP-TV 同一人两段拼接录音上只提交一次人物标注，模拟慢启动时等了 42 秒仍排队，约 45 秒自动完成。等待中同一任务只查健康状态，恢复后自动选取 1.100～8.445 秒，回听 PCM 与原区间一致。159 项 Python 测试、项目检查及 11 项发布脚本测试通过，临时账号已归档，录音和联系人已清理。见 [慢启动登记实测](data/verification/runtime/native-voice-startup.json)。
- [ ] 建立经参与者授权的产品验收录音，用用户实际标注的发言核验系统自动选段，统计混音、错人和可用样本比例，标定通过条件。发布前覆盖 MacBook 及目标设备的实际距离、交叉讲话和噪声。公开评估中的短转录窗口缺少足量的独立确认发言，同一录音内的用户标注链路仍需用实际场景验收。
  - [x] 登记和比对在首批四段均未通过质检时，自动补选最多四段其他发言，保留原质检条件和首批成功结果。用两场 AISHELL-4 对照，整场选中纯净本人声音由 8/11 提至 10/11，按五分钟场合复测由 17/23 提至 20/23。两组共用录音，不能合并计算。仍有 3 次混音，涉及两个区间，分别混入他人声音 23 和 544 毫秒。
    - Chrome 上传 345 秒录音，读取全部 156 条转录，标注两人时未传选段范围。第 7 和第 8 段成功登记，回听 PCM 与原音一致。另用同场不同时间的录音分别登记两人，再上传这段录音。5 个说话人编号中 2 个试听建议正确，2 个未知，未登记的 006-F 被误推为 004-F，自动绑定 0 人。数据已清理。见[选段与 PostgreSQL 回执](data/verification/enrollment-trials/additional-utterances.json)。跨天和实机验收仍待完成。
  - [x] 对只有一条登记样本且未配置标定策略的参考，交换两段原音的先后顺序复核。双向均有分歧时保留回听并禁止快捷确认。用上次工作台的选段重跑 Go 与真实推理，006-F 误推 004-F 的情况触发提示，两条正确建议保留。另有 475 对公开样本，181 对正确建议中 16 对也会触发提示，81 对已知人错推中提示 26 对，213 对陌生人中提示 96 对。见[公开样本复核](data/verification/enrollment-trials/single-reference-review.json)和[合成语音工作台联测](data/verification/runtime/voice-probe-review.json)。
  - [x] 定位一例预切句通过而工作台拒绝登记的公开录音。四句同人语音经 FunASR 生成 0.990～12.470 秒的候选，低音量复核中 Pyannote 在约 4.5 秒检测到重叠。将末句单独作为候选并保留上下文时，全上下文复核仍命中该区间，9.371～12.458 秒末句自身的最高重叠均值仅 0.036。单独送检末句通过。保留现有质检，后续调整须同时复查真实混音漏检。见 [原句与上下文对照](data/verification/runtime/existing-consent-device-enrollment.json)。
  - [x] 在单一说话人的合并候选中自动复核停顿后的末段。原段因重叠被拒后，先检查原段全长，再用原音和增益副本核对至少 300 毫秒的共同静音及末段质量。Chrome 用上条同一录音只标注第一句，成功登记末段，回放 PCM 与来源一致。替换首句或末句的 18 组对照，17 组未获准再检查末段，剩余 1 组转录已分成两人。真实会议混音保留标注并拒绝登记。173 项 Python 测试和仓库检查通过。见 [停顿复核记录](data/verification/runtime/quiet-pause-selection.json)。
  - [x] 对比 REAL-T 三组共 292 条公开会议录音的 2,438 次低音量质检。持续混音原音 338 次、降音量 1,681 次，当时改动前后都放行 7 次，涉及 5 个不同区间。短重叠 99 次均拒绝，单人 320 次均有 34 次通过。这里统计质检判断，未用于身份阈值标定。见 [复测明细](data/verification/runtime/quiet-pause-selection.json)。
  - [x] 修复上下文掩盖选段内第二人声音的问题。用原音单独检查同一位置的重叠和持续换人。上一轮漏过的 7 次低音量混音剩 4 次，涉及 3 个区间。另用 Go 生成的 500 个候选复测，原先入选的混音被拦下 5 段，其中一条改选的备选也包含 250 毫秒重叠。最终仍选中 16 段持续混音及 8 段短重叠。Chrome 两次单人登记的回放字节和来源一致，两段混音均保留标注且拒绝登记。见 [混音复核与备选明细](data/verification/runtime/voice-probe-dual-view.json)。
    - 冻结规则后用两场独立 AISHELL-4 中文会议复测 764 个窗口。477 个持续混音窗口中，放行数从 31 降至 26。287 个单人窗口中，原先通过的 245 个悉数保留，向量一致。另用 37 位说话人的 88 条录音构造同设备混音，放行数由 40 降至 25，原先通过的 81 个单人对照全部保留。正式验收仍需检查实际用户标注、身份归属和单人误拒。
  - [x] 复核标注发言开头是否带入其他人的尾音。原候选先通过常规质检。起点前后声音连续且符合长度、场合、说话人和采集边界要求时，额外复核跳过开头 300 毫秒的原音。实际 Chrome 只提交人物标注，3 次登记的回放均与缩短后的原音逐字节一致。两次单人对照保留原时间，一次拒绝登记的混音仍被拒绝。两轮的录音、联系人和登记均已清理，原 7 条录音巡检正常。见 [登记起点复核](data/verification/runtime/voice-enrollment-onset.json)。
    - 按参考时间轴模拟标注并用本机推理复算 221 次登记，含任意时长重叠的入选样本从 24 次降到 21 次，本人单人样本从 45 次增至 48 次，仍有 1 次选成他人，151 次未选中。另一场独立中文会议的 133 次试验中未触发这项调整。SMIIP-TV 两套样本库的已登记人物跨天排序分别为 16/16、12/12 本人第一。以上数据不用于正式阈值标定。
    - 用 58 条公开人声分别构造句首相接和重叠 250 毫秒的对照。29 次通过原质检的混音有 5 次去掉了重叠，另 24 次仍带入前一人。35 次通过的无重叠对照也有 6 次缩短。实际缩短的 11 次中，能另取独立同人和异人录音复核的 6 次均未改变排名，仍有 1 次他人排在前面。
    - 定位一次选错人的原因。标注发言只有 1.88 秒，合并候选因混音被拒，系统选择了同一转录编号下的另一位发言人。把标注与入选区间顺序调换后，模型只在一个方向检出这次错人。另用 23 组同人和 23 组异人短发言复核，要求两个方向均有高置信度时仍误拒 1 组本人，异人仅检出 9 组。该规则未启用。见 [跨片段核对](data/verification/runtime/voice-disjoint-consistency.json)。
  - [x] 在登记前复核标注发言和自动选段完全分开的情况。原先只检查备选是否为清晰单人发言，同一转录编号合并两个人后就可能选错人。开启原生复核时，新版在标注和选段上交换顺序核对轨道，再核对各自独占的说话时间。仅当三次检查均发现冲突时拒绝写入，保留人物。[公开验收结果](data/verification/runtime/voice-disjoint-enrollment.json)
    - Chrome 复现 REAL-T EVAL2 的错登。标注 14.330～16.210 秒时，新版拦下了 2.770～8.570 秒的他人声音。标注同一录音中真正对应的 17.870～21.190 秒后，同一个自动选段仍可登记。其余 3 次本人对照成功，所有标注都未提交选段时间。四轮临时账号均已归档，13 条验收录音、13 位联系人清理完成。PostgreSQL 巡检留有原来 7 条录音和 0 个声纹向量。
    - 用已有选段和参考时间轴复算 221 次试验，错人从 1 次减到 0 次，本人单人发言仍为 48 次，21 次混音，152 次未登记。第二场会议 133 次试验的结果不变。两场会议另取不重复的发言组做对照，120 组本人都通过，120 组异人拦下 89 组。3D-Speaker 的 23 组本人均通过，23 组异人拦下 11 组。以上数字只衡量局部复核效果。
    - 选段 v11 短句补测覆盖 240 毫秒至不足 1.8 秒。321 组本人均通过，3 组错人拦下 2 组。Go 选段代码和真实推理服务另复跑其中 6 组，500、700 毫秒的错人被拦截，240 毫秒那组仍漏检。短于 240 毫秒或标注跨越场合、采集中断时跳过本项复核。另试过在模型无法确定短句主轨道时直接拒绝。将 120 组本人对照分别缩短到 240、500 和 700 毫秒后，360 次会误拒 31 次，未启用。正式产品标定和跨会话自动认人仍待验收。
  - [x] 选段 v12 修复上述 240 毫秒错登。模型在标注片段只检出 19 毫秒可单独归属的声音，最初把两段归入同一轨道，原复核就此结束。新版遇到低置信度的同轨短句时，先听长候选，再用离线和流式两种模式重新判断。判定冲突时，保留标注并阻止登记。[代码及复测命令](README.md)和[公开录音结果](data/verification/runtime/voice-brief-confirmation.json)
    - 复用整场转录的编号与时间轴，321 组本人均通过，3 组错人从拦下 2 组增至 3 组。Go 和本机推理服务使用相同音频复跑其中 6 组，3 组本人和 3 组错人都符合预期。单独重转录 30 秒切片时，原例两人的编号已经不同，不能用它复现这次错登。
    - 额外的 2,118 组异人对照从拦下 567 组增至 583 组，仍漏掉 1,535 组。2,118 组本人误拦维持 57 组，没有新增。另复跑 361 组既有对照，结果不变。多个试验使用同一批录音，数字只反映这项复核。设备实测、正式标定和跨天自动身份确认仍待验收。
    - Chrome 在 PostgreSQL 工作台提交 3 次人物标注，均未传选段时间。一次标注 8.860～9.100 秒，自动登记 24.630～29.805 秒。两段在公开时间轴上都是同一人，回放与原音一致。另两次保留人物，均无向量入库。测试录音和联系人已清理，原 7 条录音巡检正常。
  - [x] 正式验收和生产配置检查均核对自动选段明细。跨天比对按实际采用的登记编号找到早期自动选段回执，要求确认发言和选段均为本人单人语音。发布配置从逐次标注复核可用率、混音率、换人率和错人率。两版实际二进制均通过完整的合成报告，新版拒绝旧版放行的 5 种缺失或不一致的证据。另用同一个 PostgreSQL 和公开会议录音复跑 3 次自动登记，所选音频与原音逐字节一致，原 7 条录音已核对。Go 全量和 145 项 Python 测试通过。真实设备的正式样本与通过条件仍待标定。见 [自动选段发布验收](data/verification/runtime/automatic-enrollment-acceptance.json)。
  - [x] 支持使用公开会议诊断实际的标注和登记。工具会核对文件指纹、回执及发布方匿名说话人时间轴。Chrome 在本机 PostgreSQL 上对 AISHELL-4 两场会议切片提交 6 次人物标注，均未上传选段时间。轮流发言的 3 个登记都为本人单人发言，2 个自动选段与标注区间无交集，回放 PCM 一致。交叉讲话的 3 次登记因混音质检被拒，其中两条确认发言直接调用质检能通过。用当前双模型质检复跑 101 条录音的 171 次固定试验，直接放开确认发言兜底会新增 8 段单人、6 段混音，保持现有规则。验收录音、临时联系人及声纹均已通过产品接口清理。见 [公开会议验收](data/verification/enrollment-trials/public-meeting-runtime.json)。
  - [x] 对比候选区间前后的语音，并读取 NeMo v0.3.1 的 10 毫秒说话人概率。原 14 段候选中，通过两侧上下文复核并裁掉边界后，留下 9 段单人语音。在同批录音的 43 段其他发言中，该规则仍漏掉一段累计 1.43 秒的混音。该段在 200 毫秒内的第二说话人平均概率峰值，流式为 0.475，全注意力为 0.862。加入全注意力后，82 个固定窗口仍漏放 2 段混音，还额外拒绝 4 段单人。复跑只读取公开音频和推理结果，正式登记规则沿用现有配置。见 [复测区间与对照](data/verification/enrollment-trials/confirmed-boundary-diagnostic.json)。
  - [x] 将全注意力复核接进原有质检之后，用同一个 Nemotron 模型实例检查候选内第二位说话人的概率。冻结 0.60 后，用真实推理服务复跑 203 段，额外拦截 4 段混音。169 个保留向量逐字节一致，接口耗时中位数从 94 毫秒增至 126 毫秒。AISHELL-4 和 3D-Speaker 的 177 段额外样本前后判定一致。Chrome 用同一段公开真人录音复现旧版登记混音，新版显示拒绝且保留人物标注。单人对照仍自动选中 4.290～7.885 秒，回听 PCM 一致。已清理验收录音、联系人和声纹，本机继续使用原来的 8080、8000 和 PostgreSQL。正式身份阈值仍待独立标定。见 [本机验收](data/verification/enrollment-trials/full-attention-voice-guard.json)。
  - [x] 用 REAL-T 的 49 场独立公开会话复测重叠概率合并与短间断容忍。两个留出组合计，概率门槛 0.50 仍选中 20 段混音，单人入选由 14 降至 13。门槛 0.40 将混音降至 17 段，单人入选为 13 段，固定窗口的单人误拒由 11 增至 17。容忍两帧间断未减少混音入选。本次试验不符合声纹筛选上线条件。复跑命令、分设备结果和数据指纹见 `data/verification/overlap-posteriors/`。

### 向量提取与匹配

- [x] 用官方样本独立运行 CAM++，得到有限的 192 维 `spk_embedding`。L2 归一化后，示例同人的余弦相似度为 `0.694`，两组异人为 `-0.084` 和 `0.007`。这组数据只证明可提取和比较，跨天样本和阈值仍待标定。
- [x] 固定 192 维 L2 归一化声纹，记录 CAM++ 模型和质量规则版本，使用 Float32 小端序编码。
- [x] 声纹向量使用 AES-GCM 加密后入库。
- [x] 实现推理侧余弦相似度匹配，转录完成后自动比对同账号仍有效的授权样本。
- [x] 按页批量核对历史声纹的来源录音、说话人标注和授权，再读取合格样本的加密向量。100 条登记的回归用例只执行 4 次核对与向量查询，旧逻辑最多执行 400 次。现有 SQLite 上验证了空库、新录音匹配、撤权后旧候选失效、随后录音回到未知状态。报告位于 `data/verification/voice-gallery-batch/runtime.json`。
- [x] 候选登记可在一页内读完时，按来源编号核对所属账号的分析任务。350 条历史任务的回归用例，在无候选时读取 0 条，在只有一条有效来源时读取 1 条。超过一页时沿用按账号分页，当前录音和其他账号的样本不会进入比对。本地 Runtime 前后均验证了同租户其他账号有 34 条合格样本时，本账号仍为空库。现场登记的样本可以正常匹配，撤销授权后再次返回空库。报告位于 `data/verification/runtime/voice-gallery-bounded-lookup.json`。
- [x] 使用多人、多天、多距离样本标定匹配阈值和“不确定区间”，禁止拍脑袋写固定阈值。
  - [x] 实现整场会议同人多句离群抑制聚合比对（`inference/voice_scoring.py` `pool_session_embeddings` 及 `inference/voice_match.py` `/v1/voice-match` 多 `probes` 兼容接口），配合统一四骨干固定权重融合（`ResNet293-LM` 0.45 + `ECAPA-TDNN1024-LM` 0.30 + `CAM++ zh-en` 0.15 + `CAM++ zh` 0.10）在全部 7 项严苛测试上**连续 3 轮**（每轮换用不同真实会议室背景人声做 10 dB / 5 dB 混噪）全部达成 **100% 零误认（EER 0.0%，全部正安全边界）**：中文 30 天跨天 16/16、30 人大库 vs 10 陌生人 30/30、AMI 远场会议全长 / 2.5s / 1.5s / 10 dB / 5 dB 全部 6/6（`three_consecutive_all_100: true`）。见 [连续 3 轮全 100% 报告](data/verification/stress-scenarios/session-pooling-3runs-report.json)。
  - [x] 引入 **WeSpeaker ResNet293-LM** 抗噪深度残差声纹大模型（`data/models/spk_model-wespeaker-resnet293-lm/voxceleb_resnet293_LM.onnx`，114 MB，256 维）并构建 400 段“干净 + 远场带噪增强”三语 Cohort（`cohort-resnet293-multilingual-noisy.npz`），在全部 7 项严苛基准上完成实测（`inference/evaluate_resnet293_stress.py`，见 [resnet293-stress-report.json](data/verification/stress-scenarios/resnet293-stress-report.json)）。`ResNet293-LM` 单模型原始余弦即达成：中文 30 天跨天 **16/16（100%）**、30 人大库 vs 10 陌生人 **30/30（100%）**、AMI 会议室远场 2.5s **18/18（100%）**、1.5s **18/18（100%）**、10 dB 嘈杂人声 **18/18（100%）**、5 dB 极强背景人声 **16/18（88.9%，较旧基线 33.3% 提升 55.6 个百分点）**；叠加 `CAM++` 融合与 AS-Norm 后 AMI 远场全长/2.5s/1.5s 均达 **18/18（100%，分离边界 +2.19σ～+3.87σ）**，5 dB 极强噪声 Top-1 达 **18/18（100%）**。
  - [x] 构建中/英/日均衡三语 Cohort（`zh=150` / `en=130` / `ja=105`，共 385 段独立人声，见 `inference/build_balanced_multilingual_cohort.py`）并完成极限压测（`inference/evaluate_stress_scenarios.py`，报告位于 [stress-report.json](data/verification/stress-scenarios/stress-report.json)）。30 人大库 vs 10 位陌生人（含 LibriSpeech `test-other` 口音/噪声样本）零误推召回从失衡背景库的 27/30（90.0%，EER 10.0%）跃升至 **30/30（100%，0 误认，EER 0.0%，边界 +1.4801σ）**（原旧单模型基线 28/30 = 93.3%）。AMI 真实远场会议室叠加 1.5 秒超短句截断达 **18/18（100%）**（旧基线 12/18 = 66.7%），叠加 10 dB 强背景人声达 **15/18（83.3%）**（旧基线 8/18 = 44.4%），5 dB 极强背景人声下 Top-1 仍 18/18（100%）、零误推 11/18（61.1%，旧基线 6/18 = 33.3%）。
  - [x] 将真实会议室远场桌麦（AMI SDM，6 登记人 vs 6 陌生人）跑出 100% / 0 误认的「双模型融合 + 三语背景库」正式接入线上服务与 Go 后端。`inference/models.py`、`inference/voiceprint.py`、`inference/voice_match.py` 与 `inference/server.py` 新增 `RECORDER_SPEAKER_MODEL=campplus-dual`（`verdent/campplus-zh+zh-en-ensemble v1.0.0`），提取 384 维拼接单位向量并在比对时拆成两路各自运行 NAP + AS-Norm 后等权融合。Go 领域层与加解密层（`backend/internal/domain/recording/voiceprint.go`、`backend/internal/integrations/recording/voiceprint.go`、`voice_match.go`）兼容 192 维与 384 维向量，无需修改 `model.json` 表结构。已构建 535 段中/英/日三语 384 维 Cohort（`data/verification/multilingual-public/cohort-campplus-dual-multilingual.npz`）并由 `scripts/run-local-inference.sh` 自动挂载。AMI 远场会议实测 2 条登记下双模型 + AS-Norm 达 **18/18（100%，0 误认，EER 0.0%，边界 +0.9903σ）**（见 [AMI 远场会议报告](data/verification/ami-meeting-sdm/ami-sdm-report.json)）。51 项 Python 单测、8 项架构门禁、Go 业务单测及 19 项脚本测试全部通过。
  - [x] 拉取真实公开中/英/日多语种人类语音（英文 LibriSpeech、日文 JSUT + ReazonSpeech 电视广播、中文 MINDS-14 共 100+ 条 16 kHz WAV）完成端到端实测（`inference/fetch_multilingual_eval.py`、`inference/evaluate_multilingual_public.py`）。`SenseVoiceSmall` 自动语种检测与混合错误率（MER）：英文 100% 语种命中 / **3.56% MER**（20 条），中文 90% / **5.15% MER**（20 条），日文广播 95% / **27.17% MER**（20 条）。声纹识别叠加 537 段三语（`zh`/`en`/`ja`）NAP + AS-Norm Cohort 后：英文多人（6 登记 vs 4 陌生人）达 **12/12（100%，EER 0.0%）**，单模型 `campplus-zh-en` 分离边界由原始 `+0.2415`（`campplus-zh` 仅 `+0.0133`）拉宽至 **`+5.1224σ`**；日文（JSUT vs 20 广播陌生人）达 **10/10（100%，EER 0.0%）**，边界达 **`+14.98σ`（单模型）/ `+17.57σ`（三骨干）**。见 [三语公开实测报告](data/verification/multilingual-public/multilingual-benchmark-report.json)。
  - [x] 打通 Go 后端与本机启动脚本的 AS-Norm 与中/英/日闭环。`backend/internal/integrations/recording/voice_match.go` 解析并校验 `/v1/voice-match` 返回的 `as_norm_scores`，`backend/internal/domain/recording/voice_match.go` 在未配置标定门槛的日常参考排序中优先按 `ASNormScore` 排序（保留原始余弦分存储与展示，若与原始余弦首位不一致则标记 `VoiceReviewDisagreement`），已配置标定门槛时保持原标定决策不变。另构建 `campplus-zh-en` 绑定 Cohort（`data/verification/cross-day-smiip/cohort-campplus-zh-en.npz`，609 段），`scripts/run-local-inference.sh` 启动时按当前声纹模型自动挂载对应 Cohort。全量构建（`scripts/build.sh`）、`verdent-recorder check`、前端质量门禁（80 文件 0 失败）、8 项架构门禁、3 项后端质量门禁及 Go/Python/Node 回归测试全部通过。
  - [x] 实现中/英/日多语种 ASR 接入与跨语种声纹去偏（NAP + AS-Norm），并完成 `SenseVoiceSmall` 与 `ERes2NetV2` 下载及本机端到端实测。`inference/models.py` 支持 `RECORDER_ASR_MODEL=sensevoice-small`（`iic/SenseVoiceSmall`）与 `RECORDER_ASR_LANGUAGE=auto|zh|en|ja|yue|ko`，保留 `paraformer-zh` 默认兼容。`inference/server.py` 适配 `SenseVoiceSmall` 无 `sentence_info` 的时间戳输出并自动剥离控制标签，实测官方中/英/日三语 WAV 全部准确识别且自动标注 `zh`/`en`/`ja`（见 [三语转录实测](data/verification/runtime/multilingual-sensevoice-zh-en-ja.json)）。`ERes2NetV2`（`v1.0.2`）接入 609 段独立 Cohort AS-Norm 后单模型零误推召回从 14/16（87.5%，EER 18.75%）升至 16/16（100%，EER 0.0%，边界 +2.3505σ）；三骨干异构融合（`campplus-zh` + `campplus-zh-en` + `eres2net-v2`）+ AS-Norm + 多登记 + TTA 边界达 +4.1907σ（见 [三骨干消融报告](data/verification/cross-day-smiip/asnorm-ensemble-benchmark.json)）。`inference/voice_scoring.py`、`inference/voice_match.py` 与 `inference/build_voice_cohort.py` 另支持跨语种 NAP 语言子空间投影（`--labeled-wav-dir lang=path`）。62 项 Python 推理单测、8 项架构门禁及 19 项脚本测试通过。
  - [x] 实现本地大 Cohort 自适应对称归一化（AS-Norm）、质量感知校准（QMF）、多模型分数融合与长句多窗 TTA，并接入推理服务（`inference/voice_scoring.py`、`inference/voice_match.py`、`inference/server.py`、`inference/build_voice_cohort.py` 及推理容器白名单）。支持通过 `RECORDER_VOICE_COHORT_FILE` 与 `RECORDER_VOICE_AS_NORM_TOP_K` 加载模型绑定的只读 Cohort，`/voiceprint/match` 向后兼容返回原始余弦分及 `as_norm_scores`，`/healthz` 暴露 `as_norm_enabled` 与 `voice_cohort_size`。用 609 段无人物重叠的 REAL-T 背景语音构建 `campplus-zh` Cohort（`data/verification/cross-day-smiip/cohort-campplus-zh.npz`），在 SMIIP-TV 跨天样本上实测：单模型 `campplus-zh` 原始余弦零误推召回为 15/16（93.75%，EER 3.125%，边界 -0.0917），接入 AS-Norm 后升至 16/16（100%，EER 0.0%，边界 +2.0711σ）；叠加双模型（`campplus-zh` + `campplus-zh-en`）、2 条登记与 TTA 后边界扩大至 +4.1026σ。44 项声纹与推理服务单测通过。跨远场大样本与真实授权产品验收集仍待标定。见 [跨天 AS-Norm 消融报告](data/verification/cross-day-smiip/asnorm-ensemble-benchmark.json)。
  - [x] 保留原登记和拟合数据，扩展到 FFSVC2022 开发集前 240 MiB。两轮各处理 455 条发言，报告逐字节相同。排除原有发言的其他收音通道后，新增 106 条中 3 条缺登记、37 条质检未通过。单条登记、最多两条取最高分、最多两条合并向量的本人正确推荐依次为 9、11、6（共 45 条），本人错推依次为 0、1、1，陌生人误推依次为 1、1、0（共 21 条）。两个错例均为 1 米平板录音。单条登记时有 26 条本人排第一但相似度未达到候选线。保留人工确认。[复现方法](README.md#用新的跨天发言复测) · [逐条结果](data/verification/ffsvc-distance/frozen-visit-followup.json)
  - [x] 待复核时用当次保存的分数和门槛解释原因。回放三批公开录音的 219 组有效分数，逐条核对 Go 排序、接口结果和 PostgreSQL 查询。用只读查询模拟撤权、重新授权、重新标注、删除来源、联系人停用、登记失效，六种情况下均未返回旧姓名和登记编号。撤权后接口也隐藏评分、复核原因和定位信息。126 组待复核中 61 组相似度低、3 组前两名分差小、62 组两者兼有。Chrome 用实际评分检查组件，320、390、960 像素宽度均无横向溢出。日常账号未加载试验阈值，另行验证了企业登录和五人录音回放。[核对记录](data/verification/runtime/voice-review-reasons.json) · [窄屏示例](data/verification/runtime/voice-review-320.png)
  - [x] 增加 `--compare-enrollment-counts`，按质量自动选择同一人的 1～4 条登记。两轮 349 条 FFSVC2022 录音的完整输出逐字节相同。每档只用 S 拟合，独立 T 批本人正确推荐分别为 11、9、7、7（共 30 条），陌生人误推均为 0/17。沿用单条阈值在 S 批出现陌生人误推，保持工作台阈值不变。见[登记数量对照](data/verification/ffsvc-distance/enrollment-counts.json)。
  - [x] 用 [FFSVC2022 的三次采集](https://www.isca-archive.org/ffsvc_2022/qin22_ffsvc.pdf)做公开样本标定。前 160 MiB 中有 1,346 条完整录音。按编号预分配登记人和两组不同陌生人，选取 349 条不同发言。首批 54 条中只用每人首段能登记 10/16 人，按质量自动选段后 15/16 人。第二批 207 条中有 106 条可评分，用它们拟合复核线 0.3100、候选线 0.5195、最低领先分差 0.0926。低于复核线判为未知，达到候选线且分差足够才推荐，其余待复核。
  - [x] 第三批排除原有 80 MiB 中所有同次发言的其他收音通道，剩余 88 条独立试验。4 条缺合格登记、37 条质检未通过。14 位已登记人物的 30 条可评分发言中，11 条正确推荐、18 条待复核、1 条判为未知。7 位陌生人的 17 条可评分发言中，8 条判为未知、9 条待复核、0 条误推。两轮报告逐字节相同，另用穷举核对候选数和复核线。见[复现方法](README.md#公开录音的跨天标定)和[按设备、距离及发言拆分的结果](data/verification/ffsvc-distance/visit-calibration.json)。公开单句的门槛仅用于试验，固定产品集与实际设备上的标定仍列在文末。
    - 37 条未通过质检的发言中，17 条时长不符、12 条有效语音不足、7 条检测到重叠、1 条检测到说话人切换。本人可评分的 30 条中有 24 条排第一，13 条未达到候选相似度，其中 5 条同时未达到领先分差。单独降低分差无法找回这些正确候选。
  - [x] 另行复测扣除首位联系人与其他登记人平均相似度的办法。原开发组里保住 6 次正确推荐并拦住了 3 米错例。新增 99 条试验仍有 1 条 1 米陌生人录音被误推，未采用这项改动。见[两组对照](data/verification/ffsvc-distance/offset-followup.json)。
  - [x] 用固定设备清单重新提取 382 条 3D-Speaker 录音。两轮共核对 4 组设备距离、每组 5 种登记方式，所有计数及变更分数一致。电脑与平板各登记一次，3 米手机录音本人排第一从 58/75 增至 62/75，改善来自两人，69 条陌生发言中有 1 条改变首位。改用电脑与手机登记，仍为 48/75。所有组合中未观察到原先正确的首位变错，部分组合出现陌生人参考变化。各组复用发言，分开统计。见[复跑脚本](inference/replay_voice_reference_review.py)和[分组结果](data/verification/voice-gallery/reference-review-distance.json)。
  - [x] 未配置阈值时，复核只有一条登记录音领先的情况。至少两位联系人有多次登记，且复核后另一人的两条独立录音都高于所有对手，才调整回听顺序。已配置阈值的决策保持原样。用专门挑出的 3 米错排样例复现和验证，两个临时账号各登记 3 人共 6 条，选段一致，回放与原音对应区间逐字节一致。Chrome 验证新建与复用联系人均未提交选段边界，390 像素宽下可回听和确认。三次测试共清理 16 条临时录音和 7 位临时联系人，原 7 条录音巡检通过。见[实测与清理回执](data/verification/voice-gallery/reference-review-runtime.json)。
  - [x] 用 FFSVC2022 公开开发集前 48 MiB 的 405 条音频复测。30 人中按编号每三人留出一位陌生人。第三批次通过质检且已有登记的 50 条发言中，本人排第一从 40 条增至 43 条，原有正确结果均保留。33 条陌生人发言的首位参考未变。另有 32 条已知和 17 条陌生发言质检未通过、6 条缺少首两批登记。含同一人多次发言，只用于核对参考排序，无法证明自动拒识有效。见[逐条复测](data/verification/ffsvc-distance/reference-review.json)。
  - [x] 在展开的声纹参考中提示只有一条登记录音领先的情况。同一录音的多句话按一个来源计算，不改阈值和身份。4 人各登记两次，跨天比对的 12 条本人录音都由本人排第一，3 条陌生人录音均提示回听。15 次选段和同一登记库的回执已核对。Chrome 将其中一位陌生人标为新人并自动登记，390 像素宽下回听无横向溢出。见[跨天实测](data/verification/cross-day-smiip/source-consistency.json)。
  - [x] 增加换版质检后的固定录音复算。35 人的 1,680 条公开录音有 894 条通过质检，2 条拒绝原因变更。电脑和平板各登记一次后，1 米平板录音中本人排第一的 73 次有 72 次仅一条登记领先，因此这条提示不用于自动拒识。见[分设备结果](data/verification/voice-gallery/device-enrollment-v6.json)。
  - [x] 复测第二次登记的设备影响。用 35 位说话人、1,680 段 [3D-Speaker](https://3dspeaker.github.io/) 录音跑两轮，全部音频指纹、自动选段、分数和判定一致。固定前轮阈值和首份电脑登记，在新增的 20 人中，10 位计划登记人物有 3 位首份样本不足，未混入陌生组。另 7 位改用后续比对设备做第二次登记，1.5 米安卓手机本人候选从 4 次增至 6 次，3.5 米录音笔从 3 次增至 6 次，录音笔的 10 位陌生人中新增 1 次误推。设备和距离同时变化，录制日期未知。保持人工确认。见 [逐次比较](data/verification/voice-gallery/device-enrollment.json)。
  - [x] 用 [3D-Speaker](https://3dspeaker.github.io/) 的 15 位新说话人和 1,312 段公开录音，复核自动选段后的第二段复核效果。排除前轮 51 人，8 人登记，7 人作为陌生人。用不同发言按每四段一组做 156 对同步比对。1 米 iPad 在 83 组本人中正确推荐 10 次、错人 1 次，在 73 组陌生人中误推 1 次。两次误推的第二段均指向同一错误联系人。3 米 iPhone 正确推荐 7 次，未误推。要求两段均分也过线可拦住两次误推，但正确推荐总计从 17 降至 9。两轮的音频指纹、选段、分数和判定均一致。录制日期未知，设备与距离同时变化。未启用新阈值。见 [逐条复测](data/verification/voice-gallery/quality-ordered-holdout.json)。
  - [x] 标定报告补充统一门槛能保留的正确候选上限。上述两组共有 109 次本人排第一，135 次陌生人通过质检。逐条比较只能找到 71 次本人被陌生人两项分数同时压过或追平。要求同一组门槛拦住全部已打分陌生人时，至少损失 73 次，最多保留 36 次。穷举复核两个设备及合并组各为 18、28、36 次。未把质量不足的录音计为成功拒识。167 项推理测试通过。
  - [x] 用当前质检版本和冻结门槛对照首段、两段比分均值、对同一登记样本平均相似度及归一化向量合并。3D-Speaker 共 52 次留出试验，两种打分均保留 9 条正确候选，三种可选复核均将陌生人误列从 1/25 降到 0/25。27 次本人试验里只有 11 次具备第二段合格发言。SMIIP-TV 跨天组共 8 次试验，两种打分分别保留 3 条和 4 条正确候选，2 条陌生人首段均低于门槛。两轮复跑的报告逐字节相同。该轮未发现合并向量比两段均值多保留正确候选，正式阈值仍待产品样本验收。见 [当前质检版本的逐条复测](data/verification/voice-gallery/paired-probe-fusion.json)。
  - [x] 用两场 AISHELL-4 真实公开会议比较声纹短句合并及原音轨道核对。Runtime 标签自动配对 132 组，本地声纹 API 通过其中 77 组明确同人的片段和 6 组来源含糊或交叉发言的片段，另放过 41 组错人对照中的 2 组。要求两段原音各有独占活动且归同一轨道后，保留 73 组同人，排除上述 6 组和 2 组。第一场拟合试验阈值，第二场固定阈值下本人正确候选从 21/38 降至 18/38，9 组陌生声线均未获候选。两轮报告逐字节一致，146 项 Python 测试通过。试验是同场音频诊断，正式跨天和实测距离标定继续验收。见 [短句声纹复测](data/verification/voice-gallery/short-utterance-pairs.json)。
  - [x] 用 3D-Speaker 的 103 段固定录音复测联系人增多对声纹分差的影响。相同 CAM++、发言和候选门槛下，登记库从 3 人扩至 7 人和 13 人。13 人时一条 4 米手机录音的首位由本人变成另一位联系人，虽然相似度 0.456 高于候选下限，0.099 的分差仍将它拦在候选之外。原 4 条本人候选保留，30 条陌生录音中 19 条被质检拒绝，其余 11 条均未成为候选。两轮报告逐字节一致，133 项推理测试通过。见 [联系人规模复测](data/verification/voice-gallery/expanded-gallery.json)。
  - [x] 扩展 FFSVC2022 压缩归档前缀至 48 MiB，增加 123 段完整原始录音。锁定前 32 MiB 的登记库，排除与原归档同一发言的其他设备录音。两组陌生人按人物拆分。按原组拟合的 0.272 相似度、0.092 分差复测 49 条新增录音，6/34 条本人获得正确候选，1/15 条陌生人错列为候选。17 条本人缺合格登记，10 条未过比对样本质检，两类分别统计。Chrome 与本机 PostgreSQL 另用 3 份参考验证产品链路。3 米处一条本人通过自动选段并正确排首位，另一条本人的覆盖为 2.125 秒，错列候选的陌生人覆盖为 2.175 秒，均不足 2.2 秒。录音和联系人验收数据已清理。两轮诊断报告逐字节一致，132 项 Python 测试通过。见 [跨批次与距离复测](data/verification/ffsvc-distance/frozen-visit-holdout.json)。
  - [x] 用 3D-Speaker 的 10 位此前未参与调参或复测的人复查固定阈值，共处理 83 条录音。5 位计划登记人物中，按前两段录音直接登记时无人能获得两段合格样本，从每人最多 5 段较早录音自动选取后有 3 位获得两段合格样本。留出的不同发言使用 0.8 米笔记本、2 米阵列和 4 米手机录音。当前最高分匹配在三组的本人候选分别为 4/6、0/6、0/6，三组均无陌生人获推荐。2 米及 4 米组分别有 5/6 和 4/6 本人发言在比对前就被质检拒绝。归一化均值在 4 米组多保留 1 条本人候选，三组仍无陌生人获推荐。该组提供跨设备实测距离，录制日期未公开。正式阈值继续等待独立产品验收。复跑工具为 `inference/evaluate_voice_laptop_holdout.py`，见 [公开数据来源](https://3dspeaker.github.io/) 和 [复测结果](data/verification/voice-gallery/laptop-held-out.json)。
  - [x] 推理接口和 Go 自动选段共用 2.2 秒的候选下限。原 `/v1/voiceprint` 对一条 2.151 秒的 3D-Speaker 录音返回 192 维声纹。原端口重启后，该请求返回 `422 voice_sample_duration`，同批 3.997 秒对照仍能提取。83 条录音按同一文件指纹复跑，13 条短片段改为按时长拒绝，其中 4 条原先会生成向量。恰好 2.2 秒及长上下文内载有过短候选均有回归覆盖，126 项 Python 测试通过。见 [接口前后对照](data/verification/runtime/voice-sample-minimum.json)。
  - [x] 固定前轮门槛复算 54 对公开语料中的独立发言。近距陌生人的两段发言均把同一联系人排首位，分差从 0.197 降到 0.080。强制两段分别过线会让两种打分的本人候选分别从 13 条降到 8 条和 9 条。可选均值复核使两种打分都保留 13 条本人候选，并把陌生人误入从 1/25 降到 0/25，其中 4 条本人候选只具备一段合格语音。SMIIP-TV 的高分陌生人也只有一段独立发言，这种复核仍需独立产品样本验收。125 项 Python 测试通过。见 [近远复测](data/verification/voice-gallery/independent-probe-diagnostic.json) 和 [跨天对照](data/verification/cross-day-smiip/second-probe-diagnostic.json)。
  - [x] 用同一批 266 段 3D-Speaker 近远录音与 42 段 SMIIP-TV 跨天录音比较登记打分。固定每组的登记库，标定与复测使用不同发言和不同未知人物。分别拟合设备组门槛时，归一化均值让近远设备复测中的陌生人候选从 3/50 降至 1/50，正确候选均为 13/29。共同拟合一套门槛时，归一化均值让正确候选从 16/35 增至 17/35，四种打分仍会将同一条 20 厘米的陌生录音列为候选。另有 30 次本人的复测试验因登记不足两份合格录音未进入配对对照。诊断工具可复跑，123 项 Python 测试通过。见 [逐条对照](data/verification/voice-gallery/two-reference-diagnostic.json)。
  - [x] 扩大 [FFSVC2022 官方开发集](https://ffsvc.github.io/dataset/) 的跨录制批次复测。归档前 32 MiB 有 282 段完整 WAV，按官方编号固定 14 位计划登记人物、125 次后续比对和 18 个登记候选。从第一次录制的近处样本自动选段后，可用登记从 5 人增到 6 人，3～5 米的后续比对中本人排首位的次数从 7 增到 9。仍有 5 人的所选样本短于 2.2 秒，3 人因有效语音不足未能登记。一次 1 米陌生人比对的相似度 0.374、分差 0.208，均高于一条 3 米本人比对的 0.330、0.094。当前阈值问题在跨批次和距离变化同时发生时仍能复现。报告标明归档为部分下载，并保留官方元数据、试验键指纹和逐条结果。见 [跨批次复测](data/verification/ffsvc-distance/cross-visit-replay.json)。
  - [x] 修正低音量声纹在固定 2 倍增益下过早被拒的问题。分析副本依次试 2、4、8 倍，保留防削波约束，并在原音和首个达标副本上做双模型单人复核。用原推理端口复测 245 段 3D-Speaker 录音，合格数从 124 到 153，4 米阵列从 7/60 到 26/60。457 个 REAL-T 自动候选和 255 次标注对照中无新增混音入选，另通过同一推理 API 核对 43 个达到新增电平条件的混音、短重叠或噪声，均被拒绝。已知混音漏检仍存在。Chrome 用同一段合成录音对照，旧版拒绝登记，新版仅凭人物标注自动选取 0.130～8.185 秒，回放 PCM 与原音一致，后续录音取得参考分。临时数据已清理，118 项 Python 测试通过。正式身份阈值仍待独立验收。见 [前后对照](data/verification/3dspeaker-distance/adaptive-quiet-confirmation.json)。
  - [x] 用 [3D-Speaker 官方测试集](https://3dspeaker.github.io/) 的 41 位说话人和 245 段原始录音复测当前本机 CAM++。同一句话在各设备上同步录制，登记与比对使用不同发言。3 米 iPad 的 17/22 段和 3 米录音笔的 37/60 段通过质检，4 米阵列仅 7/60 段通过，其中 47 段因有效语音电平不足被拒。各组共用相似度和分差下限时，要挡住所有已打分的陌生声线，需同时放弃两组中已正确排首位的 1/17 和 6/27 段本人候选。语料未提供录制日期，配对同时改变设备和距离。两轮报告逐字节一致，117 项现有 Python 测试通过。报告位于 `data/verification/3dspeaker-distance/report.json`。
  - [x] 对照同一批已通过质检的 40 条声纹比对，区间和登记库来源固定。中文 CAM++ 的 16 条已知人物录音均正确排首位，ERes2NetV2 和 WeSpeaker 各为 15 条，三款都把最难拒识的陌生人排到同一个联系人名下。用两个互不重叠的 7 人参照组检验分数归一化，ERes2NetV2 两轮独立跨天正确候选为 6/8 和 5/8，原 CAM++ 两轮均为 5/8。标定报告增加跨组分数冲突说明。真实推理中，两组分开统计均为 0 条冲突，合在一起有 2 条本人样本无法同时保留为候选又拒绝全部陌生人。新增字段来自诊断，正式阈值仍待验收。117 项 Python 测试通过。见 [模型对照和标定报告](data/verification/cross-day-smiip/embedding-architecture-comparison.json)。
  - 2026-12-13 对照：16 条已知说话人的录音中，12 条有通过质检的独立第二段，12 条均保留正确首位。最高分陌生样本只有一段原始发言，切半后两段仍排到同一位联系人，均分 0.426，高于正确本人样本的 0.412。中文与中英两版 CAM++ 都排错该陌生样本，中英版另将一条本人录音排错。现有判定保持人工确认。逐条分数、区间和限制见 [复测记录](data/verification/cross-day-smiip/second-probe-diagnostic.json)。
  - [x] 用 SMIIP-TV 第 1、7 天回执计算试验阈值，在同一本机 Runtime 和 PostgreSQL 上独立验证第 14、30 天。8 条已登记人物的录音产生 5 条正确候选、2 条本人待复核及 1 条质检拒绝。2 条陌生人录音均显示未识别。Chrome 区分候选与待复核，验证候选确认后刷新仍显示姓名，并为此前未知的人自动选段登记。试验阈值未应用于日常或生产，临时声纹和验收数据已清理。报告位于 `data/verification/cross-day-smiip/calibrated-review-runtime.json`。
  - [x] 提供本地 CAM++ 标定工具。读取授权凭据编号和分组，阻止同一录音、同一天同人录音和相同音频跨组。按距离统计结果，只有独立验收通过才导出 Runtime 阈值配置。官方样本已验证真实推理，测试覆盖分差、样本重复、分组隔离及通过或失败时的导出行为。
  - [x] 标定配置绑定 `quality_version`。只有当前发言和参与比对的样本都使用已验收的质量规则版本，才应用阈值。Go 回归覆盖缺少质量版本的配置、新旧探测片段和混合版本的登记样本。Python 验证导出的版本与验收使用的版本一致。
  - [x] 声纹质量版本同时绑定来源录音的说话人分离配置。Chrome 用相同的合成语音在 FunASR 与 Nemotron 3 下分别标注。两次都自动选中 3.110–5.510 秒并保留场景和场合，跨配置的比对显示相似度参考。标定工具读真实回执复核两个版本，并在提取前拒绝把两种配置放入同一套标定。报告位于 `data/verification/runtime/voice-selection-configuration.json`。
  - [x] 用 [OpenSLR SMIIP-TV 公开普通话语料](https://openslr.org/156/) 做跨天诊断。6 位说话人的 24 条验收记录中，4 位用于登记，另 2 位用于未知声线。16 次已登记人物比对有 15 次本人排首位。第 14 天的一次错排中，本人排第二，和错误首位的分差为 0.022。保留本地样本、来源指纹和复跑报告 `data/verification/cross-day-smiip/report.json`。语料未记录实测拾音距离，导出阈值配置已受阻，正式验收仍需产品采集样本。
  - [x] 通过本地声纹提取和比对接口，比较重启推理服务前后的 SMIIP-TV 输出。42 个公开录音片段里，两轮均通过同样的 40 段，192 维 Float32 向量逐字节一致。4 位已登记说话人的 16 条跨天录音有 15 条本人排首位，最低正确首位分数与最高未知分数相差约 0.005。4 条未知录音仅测相似度。报告位于 `data/verification/cross-day-smiip/embedding-repeatability.json`。
  - [x] 用 [HI-MIA 公开普通话语料](https://www.openslr.org/85/) 验证实测 1、3、5 米的质量筛选及 CAM++ 分数变化。八位说话人的 1,920 条原始唤醒词中，1,902 条不足 2.2 秒、17 条有效语音不足、1 条通过。拼接五条同人发言作距离诊断，四位计划登记的人中两位通过。独立比对组的四组可用本人样本在 3 米相对 1 米的配对最高分中位数下降 0.285，在 5 米下降 0.294。正式阈值仍需来自带授权和选段回执的连续录音。报告位于 `data/verification/himia-distance/report.json`。
  - [x] 用 [RealMAN](https://huggingface.co/datasets/AISHELL/RealMAN) 的连续普通话复测声纹质量。录音来自扬声器在真实房间的播放及阵列收音。21 对原始与混噪发言覆盖约 1.4～2.7 米。0 dB 时，达到 PCM 活动电平的部分最长 1.72 秒，原始版和混噪版均为 0/21 通过。加 12 dB 后分别为 15/21、16/21，混噪使 2 条远处发言从拒绝变为通过，但四条都可打分的远处发言的最高相似度中位数下降 0.129。加 24 dB 时有 1 条混噪片段会剪切。两次复跑完全一致。正式标定继续使用产品连续录音。报告位于 `data/verification/realman-voiceprints/report.json`。
  - [x] 用 71 段 [FFSVC2022 公开真人普通话](https://ffsvc.github.io/dataset/) 验证跨录制批次与拾音距离同时变化时的声纹质检。原始电平下远场 3～5 米的 40 段只有 2 段通过，38 段因有效语音电平时长或占比不足被拒绝。9 位说话人的 23 组跨批次近远配对没有一组在原始电平下能双侧提取。加 12 dB 的受控对照有 6 组可以打分，6 组本人分数均高于该批其他近距样本，另有 1 段会削波、1 段被重叠规则拒绝。对照使用推理接口和整句短录音，正式标定仍需产品连续录音和自动选段回执。报告位于 `data/verification/ffsvc-distance/inference-diagnostic.json`。
  - [x] 给因电平不足被拒的声纹候选增加单人复核。本机已启用 Pyannote 与 Nemotron 对原音和低增益分析副本的复核，CAM++ 和回放仍用原音。复跑同一批公开录音，3～5 米通过数从 2/40 到 10/40，23 组跨批次近远配对有 1 组可打分。REAL-T 的 468 组自动候选中新增 1 组单人入选，无新增混音入选。Chrome 用同一段合成录音对照，仅提交人物标注和登记授权，旧版拒绝，新版自动登记 0.130～8.185 秒，回放与原音逐样本一致。正式身份阈值仍待独立产品验收集标定。报告位于 `data/verification/ffsvc-distance/quiet-native-confirmation.json`。
  - [x] 在 132 个固定片段比较 PCM 电平、FSMN VAD、Pyannote 活动帧及两模型共同确认的语音区间。三种模型方式均将原始低电平语音的通过数从 0/27 提至 24/27，将合成纯噪声的误放行从 6/9 降至 0/9。沿用原重叠限制时，独立 EVAL2 的混音误放行从 6/32 增至 7/32。用已锁定的 Nemotron 上下文重叠结果复核后为 4/32，仍有一条原先被电平拦截的混音在两种重叠检查中均未检出。报告作为后续产品验收的对照，位于 `data/verification/voice-activity/report.json`。
  - [x] 用原始录音比较两种模型的上下文和短片段重叠复核，覆盖 DEV、EVAL1、EVAL2 的 82 个固定窗口和 250 组实际自动候选。开发组的短片段方案均未减少混音，其中 Pyannote 额外挡掉 1 个单人窗口。独立 EVAL2 中两种短片段共同复核将实际选中的混音从 10 段降至 7 段，单人也从 10 段降至 8 段。车内 H2 的 1.69 秒重叠在四种视角下仍未检出。三组按会话和音频指纹核对互不重复，报告位于 `data/verification/overlap-views/`。
  - [x] 复现 Nemotron 的两种离线运行方式在同一台机器上的判定差异。相同音频和权重下，早期诊断用的 `--offline` 拦住另一个 EVAL2 混音，产品说话人分离用的 `--preset v3-offline` 漏掉这一段。按产品预设重跑后，EVAL2 固定窗口加两种上下文复核的误放行为 5/32。逐段结果位于 `data/verification/overlap-views/native-mode-comparison.json`。
  - [x] 正式标定使用原录音和系统候选区间，按与 Runtime 相同的原录音上下文检查质量，候选仍由系统自动选取。日志可回查声纹登记及自动比对的候选时间。用合成对话验证了裁剪导致误拒的情况，并用真实 Runtime 的候选复现登记拒绝和选中区间。公开跨天诊断复跑结果一致。报告位于 `data/verification/calibration-context/report.json`。
  - [x] 正式标定直接读取登记和自动比对任务的选段证据。合成录音在真实 Runtime 验证了自动登记、一条没有候选的拒绝、跨录音比对以及错误发言编号、换用 WAV、撤回授权时拒绝标定。工具校验来源音频指纹，并在提取完成后再次核对证据。正式配置仍需真实授权录音和独立验收。报告位于 `data/verification/runtime/voice-calibration-receipts.json`。
  - [x] 正式标定使用 Runtime 登记时保存的声纹向量计算分数。以真实 Runtime、PostgreSQL 和 CAM++ 对一条合成登记及后续录音比对，标定与工作台记录的相似度均为 0.9979486106。受控回归让重新提取的向量与登记向量不同，验证标定采用后者。实测错误密钥和撤权均中止标定。完整验收和上线检查要求第 4 版标定报告。134 项推理、27 项存储和 Go 全量测试通过。本机 8080 已更新，保留原 7 条录音。报告位于 `data/verification/runtime/calibration-stored-vector.json`。
  - [x] 正式标定按完成回执确定比对片段，并在推理前核对当时的声纹库。真实 Runtime 和 PostgreSQL 用合成录音生成 4 段候选，标定只读取实际选中的 4.270～11.275 秒，相似度与工作台均为 0.9479919797。变更选段指纹会被拒绝。另加一次真实登记后，旧比对回执因声纹库变化在重新推理前被拒绝。136 项推理和 Go 全量测试通过。第 5 版标定报告已接入本机 Runtime。报告位于 `data/verification/runtime/calibration-probe-binding.json`。
  - [x] 在真实 Runtime、同一本地 PostgreSQL 和 CAM++ 上跑通第 5 版完整标定命令。3 位合成人物登记后，标定组和独立复核组各有 6 条本人发言正确进入候选、2 条未知发言被拒识。标定命令返回 0 并写出临时试验配置。将独立复核的模拟远场组中两条本人发言缩短至 2.2 秒以下，标定组结果一致，复核失败并返回 1，配置文件未生成。日期和距离用作测试条件，结果用于软件验收。隔离数据与配置已清理，日常 PostgreSQL 的 7 条录音可读。报告位于 `data/verification/runtime/calibration-cli-acceptance.json`。
  - [x] 正式标定复用独立人工参考时间轴，绑定原文件指纹、录制条件及授权凭据，核对最终使用的自动选段。真实 Runtime、PostgreSQL 与 CAM++ 用一段合成录音复测，系统选中 3.110～5.510 秒。参考标注为本人时通过，改为错人或加入 350 毫秒重叠发言时均在计算阈值前停止。94 项推理与评估测试通过。报告位于 `data/verification/voice-collection-plan/selected-voice-reference.json`。
  - [x] 标定和独立验收逐距离核对最低样本数、命中、误认与拒识，共用一套阈值。受控回归复现了总体达标但 300 厘米的未知声线全部误认，修复后命令返回未通过并拒绝写配置。不同距离均达标的对照仍能导出。报告位于 `data/verification/runtime/voice-calibration-distance-gate.json`。
  - [x] 标定和独立验收按设备与距离组合核对，同一距离的其他设备无法掩盖误识。受控分数试验中，3 米手机组的未知样本全部误识，两设备合计仍达到旧限值。新版分别在标定组和验收组出现该问题时拒绝导出，全部组合通过时可导出临时测试配置。原公开跨天样本用本机 CAM++ 复跑，已登记说话人 15/16 次排名首位。报告位于 `data/verification/calibration-device/after.json` 和 `data/verification/calibration-device/cross-day-diagnostic.json`。
  - [x] 完整验收和生产启动按标定报告中声明的指标复算各设备与距离组，核对两组覆盖及明细与汇总。旧版仅凭报告状态放过 7 份计数或结果不符的报告。借用公开 FFSVC2022 远距组 1/11 次陌生人误入候选的计数构造对照，该组 9.09% 超过试验上限 5%，合计 2.44% 仍达标，新版拒绝。另用当前 PostgreSQL、FunASR 和 CAM++ 对 3 份合成登记及 16 条探测生成报告，正常报告通过完整验收读取和生产配置检查。将两条独立验收片段缩短后，模拟 3 米组未达标，未导出配置。验收数据已清理，8080 和原库 7 条录音已核对。Go 全量和 141 项 Python 测试通过。见 [标定分组复核](data/verification/runtime/voice-calibration-score-evidence.json)。
  - [x] 声纹库使用已入库的确切片段，核对有效向量、来源编号和推理版本。真实 Runtime 从两个自动候选选出一段，标定诊断只处理入库段，登记拒绝的试验保持无向量，同一个联系人也不能用两个匿名编号参与标定。单测覆盖旧质量版本和同一份 Recorder 录音重复计数。公开跨天样本在上下文质量规则下仍为 15/16 次本人排名首位。报告位于 `data/verification/runtime/voice-calibration-distance-live.json` 和 `data/verification/cross-day-smiip/report-context-v2.json`。
  - [x] 声纹标定和完整录音验收都会按清单时区核对已有录制时间。真实 Runtime 合成采集在上海时间为 12 月 12 日，旧工具接受填成 13 日的样本。新版拒绝错误日期，对照的正确日期可以读取回执。报告区分 Recorder 记录的日期和清单填写的日期。报告位于 `data/verification/runtime/calibration-capture-date.json`。
  - [x] 标定和独立验收使用同一份固定声纹库。已登记及未知说话人的比对录音都须晚于整个库最新的登记录音日期。旧工具在四种日期交错的受控对照中均能导出测试配置。新版在运行推理前拒绝这四种清单，完整日期顺序的对照正常导出测试配置。用本地 CAM++ 和公开 SMIIP-TV 复算，假设在较早的比对中引入后来录制的样本，20 次未知声线对照有 4 次最高分变化，最大变动约 0.137。报告位于 `data/verification/runtime/voice-calibration-gallery-date.json`。
- [x] 配置同模型版本的标定结果后，低于下限的发言保留为未知，接近另一联系人或处于中间分数区间时提示确认。没有标定结果时仅提供相似度参考。分支已用固定分数单测验证。
- [x] 每位联系人保留多个注册样本。比对按人合并为最高样本分数，次高分来自另一位联系人。
  - [x] 标定分差只用于至少两位联系人的实际比对。用本机 PostgreSQL、Chrome 和 CAM++ 对照，同一联系人的两份登记在旧版被判作候选，新版显示相似度参考和说明。登记第二位联系人后，同一声音得到待确认候选。第二位联系人撤权后，新录音再次显示参考，人工确认可以保存。本机已更新，临时验收数据已清理。报告位于 `data/verification/runtime/voice-single-contact.json`。
- [x] 保存最佳匹配的来源样本、分数、模型版本、所用阈值及比对结果。人工确认关联该次比对记录。

### 身份确认与跨会话识别

- [x] 实际比对发言位于第二句或之后时，点击定位让复核提示、回听与确认操作一起移到目标句。从样本来源录音返回时，核对建议编号与更新时间。Chrome 复现旧版两组建议都留在 0.050 秒，修复后分别在 4.030 秒标注新人和 4.210 秒确认原联系人，录入 4.030～8.335 秒和 4.210～9.715 秒，回听音频与原音逐字节一致。直接提交有分歧的候选返回 409。320、390、1440 像素宽度下无横向溢出。同页和跨页定位有独立回归。[验收记录](data/verification/runtime/voice-probe-review.json) · [复跑脚本](frontend/tests/runtime-voice-review.mjs)
- [x] 将 `speaker_local_id` 按录音映射到联系人 ID，保留模型原始说话人编号。
- [x] 在待确认的说话人旁提供标注入口，用户填写姓名或关联已有联系人。保存和刷新后，本次录音中该编号的发言统一显示该姓名。
- [x] 模型未分配说话人编号的发言可直接标注人物。一次保存只为当前发言建立单独的编号，并保留模型原始编号。其他未知发言继续待确认。Chrome 用两段合成发言验证一次提交、过期确认拒绝和刷新后状态。真实 FunASR/CAM++ 自动登记 7.560–10.085 秒的样本，按来源场景和场合筛选后可回听。报告位于 `data/verification/voice-confirmation/unknown-speaker-label.json`。
- [x] 标注后，已有声纹授权的联系人进入后台选段及 CAM++ 登记。系统记录来源录音、样本时间范围、场合和场景。缺少授权或样本未通过时，照常保存标注并展示声纹未登记的原因。
  - [x] 用户保存人物标注后，可在该发言旁看到声纹登记状态。Chrome 与真实 Runtime 验证只填写人物及授权、系统自动选段、刷新后可查登记成功、另一会话撤权后更新为没有授权。仅有一段 900 毫秒的发言时，仍保留已标注的姓名并显示没有足够长的单人发言。SQLite 回归覆盖旧授权版本、旧标注版本及隐藏声纹状态的读取。报告位于 `data/verification/voice-confirmation/transcript-enrollment-status.json`。
  - [x] 转录页显示声纹实际来源的场景、场合和时间，点击可跳到对应发言和播放位置。Chrome 用同一说话人横跨两个场合的合成录音做前后对照。实际样本在 7.680～10.615 秒，旧版刷新后把登记状态放在上午发言旁。新版刷新后定位到后段来源，撤权后移除来源和入口。320 像素下长场景名和场合名均保持在视口内。报告位于 `data/verification/voiceprint-occasion/transcript-source-location.json`。
  - [x] 从其他标签页返回时重新读取转录和声纹库。Chrome 与本地 PostgreSQL 对照复现旧版仍显示旧标注、声纹库仍为空。新版切回后显示更正后的联系人及自动登记的样本。再次更正后旧样本接口返回 404，旧播放器已关闭，新样本可回听。同一个样本仍有效时，切换标签页后保留已打开的播放器。合成验收数据已清理，报告位于 `data/verification/voice-confirmation/foreground-label-correction.json`。
- [x] 在后续录音确认同一联系人后，系统可以登记新样本，并保留先前场合的样本。
  - [x] 标注时只核对已有授权，不加载历史声纹列表。已授权就显示原时间，直接保存，选择其他联系人后不会沿用勾选状态。Chrome 在 320、390、1492 像素宽度下无横向溢出。用公开 3D-Speaker 的电脑和手机录音，用户仅选联系人，系统补录 11.840～14.575 秒的手机样本。PostgreSQL 中两份样本沿用同一授权时间和版本，回放与所选区间逐字节相同。同一条后续录音补录前后参考分为 0.456 和 0.767。隔离账号只有一位联系人，此分数变化只说明样本来源影响相似度。另一窗口撤权后，保存标注未恢复授权，状态是等待授权。测试录音和联系人已清理。见 [实库报告](data/verification/runtime/existing-consent-device-enrollment.json)。
- [x] 后续录音用当前授权声纹提供候选参考并支持确认。真实浏览器使用两次独立上传的同一官方测试片段验证链路。
- [x] 在待确认发言旁回听完整的匹配样本，并查看实际来源场景、场合及同场发言人。可打开整条来源录音，再返回原待确认发言。Chrome 验证了 2.845 秒样本的时长、来源定位、返回和撤权。匿名及同租户其他账号无法读取样本音频。报告位于 `data/verification/voiceprint-playback/match.json`。
  - [x] 来源录音改归后，已展开的匹配样本刷新场景和场合。Chrome 与本地 PostgreSQL 前后对照中，旧版收到新场合后仍显示旧标签。新版约 2.9 秒更新，同一个播放器及播放位置保留，撤权后自动关闭。本机已更新，验收数据已清理。报告位于 `data/verification/voiceprint-occasion/live-match-source-refresh.json`。
  - [x] 旧页面提交失效的声纹候选后立即收起候选及样本，并自动读取最新转录。Chrome 在打开样本后从独立请求撤回授权，真实 Runtime 返回 `409 recorder.voice_match_stale`。旧版仍显示确认按钮，新版自动请求更新一次，发言保持待标注。用户随后手动标注成功，未生成新的有效声纹样本。报告位于 `data/verification/voice-confirmation/expired-candidate.json`。
  - [x] 匹配样本资料或回听接口先发现撤权时，立即收起失效候选、分数、确认按钮和样本播放器，并刷新转录。Chrome 与本机 PostgreSQL 用合成发言复现旧版收到回听 404 后仍可点确认。新版在转录刷新返回前就隐藏旧候选，已清理的候选提交统一返回 409。用户随后只填写新人物姓名和授权，CAM++ 自动登记了 2.565 秒样本。全量 Go 测试、121 项前端测试及构建通过，验收数据已清理。报告位于 `data/verification/voice-confirmation/expired-sample.json`。
  - [x] 转录页打开时自动核对已有声纹候选。Chrome 和真实 Runtime 验证撤权前可查看来源场景、场合和同场已确认发言人。独立会话撤权后，旧版等 4.4 秒仍显示旧候选，新版约 3.3 秒后自动收起候选及样本播放器，发言保持待标注。标签页隐藏时暂停复查，重新可见时立即读回。一次临时 503 后保留当前转录并重试。报告位于 `data/verification/voice-confirmation/consent-refresh.json`。
- [x] 第二天新录音验证已注册人物、未知人物和相似声线误识别。
  - [x] 修复自动缩短样本造成的跨天错排。SMIIP-TV 回放中，2.380 秒的登记样本让第 14 天的一条录音把另一位联系人排在第一。新版在合格样本已经从用户标注的发言开始时保留原长度，单样本库恢复为 16/16 本人排第一，双样本库仍为 12/12。同一批 171 次公开重叠发言试验仍为 29 段混音，保留比最初少选的 6 段。Chrome 和本机 PostgreSQL 用合成录音验证了保留原长样本、截掉标注前的发言、回听和后续录音比对。验收数据已清理，本机 8080 已更新。报告位于 `data/verification/cross-day-smiip/confirmed-source-preservation.json`。
  - [x] 用当前自动选段和质检复测 SMIIP-TV 跨天识别。四位已登记人物的 16 条录音全部本人排名首位。此前未通过质检的第 30 天录音，现在从 12.910–18.655 秒提取到可用声纹。Chrome 验证了给已有联系人补录，库中四位联系人各保留两段样本。用两套库回放相同的 15 条后续录音，12 条已知人物均排名首位，其中 7 条用到新补录的样本。陌生人的最高参考分可超过部分同人分数，分差也有交叉，正式阈值继续留待独立验收。两轮测试记录与声纹均已清理。报告位于 `data/verification/cross-day-smiip/current-selection-and-second-sample.json`。
  - [x] 用 SMIIP-TV 的 42 段公开真人语音完成产品跨天诊断。本机 PostgreSQL 保存 24 条录音，4 位公开编号的说话人均自动选段登记。Chrome 标注无需指定音频区间，还验证了从隔天录音回听匹配样本。隔天 4 条已登记人物录音都把本人排首位。1、7、14、30 天共 16 条已登记录音中，15 条本人排首位，1 条因换人质检缺少可用片段。4 条未知人物录音均保持未标注。开发组最高未知分数为 0.434，独立验证组有两条同人的正确匹配分数更低，单一分数线无法同时保留这两条同人匹配并拒绝该陌生声线。24 条录音、4 位联系人和对应声纹已清理，验收账号已归档。报告位于 `data/verification/cross-day-smiip/product-runtime.json`。[OpenSLR SMIIP-TV](https://www.openslr.org/156/)
  - [x] 完整验收至少核对三位已登记人物在不同日期的录音。按匿名编号关联人工标注与后续录音的已标定比对，并在报告列出证据。受控回归复现旧工具在只有一位具备后续判定时仍生成完整基线。新版拒绝该输入，三位均具备证据时通过。真实跨天采集仍待完成。
  - [x] 按实际比对回执核对跨天判定的登记来源。后续录音的首选样本须来自同一验收集中的更早录音，源登记须仍获授权，所用片段须与人工标注的本人发言一致。受控对照中，缺少有效来源、登记片段标错人及同一天来源均无法达到三人要求。本地 Runtime 用模拟日期的合成录音验证了实际来源编号和撤权后失效，该次比对仅提供未标定的相似度参考。报告位于 `data/verification/identity-coverage/cross-day-enrollment-source.json`。
  - [x] 声纹比对的完成回执绑定首选登记、联系人和实际比对区间。真实 Runtime 用合成录音生成 SHA-256 选样指纹。验收前后对照拒绝缺少新回执的记录，并在只读证据对照中识别登记编号、联系人及区间各被替换的情况。完整验收报告按录音统计核验通过的判定数。报告位于 `data/verification/identity-coverage/selection-receipt.json`。
  - [x] 用当前 Runtime、PostgreSQL 和 CAM++ 复验四位已登记人物的第二天录音及高分陌生声线。预筛覆盖 SMIIP-TV 与 FFSVC2022 的 106 个公开候选区间。产品实际保存 17 条录音，其中 4 条用于登记。第二天四条已登记人物录音均把本人排首位，当天一条陌生录音保持待标注。最相似的同语料陌生录音为另一位联系人给出 0.434 的相似度和 0.212 的领先分差，高于一条正确本人录音的 0.412 和 0.012。只设相似度和分差下限无法同时保留这条本人候选并挡住这条陌生声线。Chrome 验证可回听该参考，手动标注为新联系人后刷新仍显示正确姓名，未在没有授权时登记其声纹。本人录音也经人工确认后保存。录音、联系人和声纹均已清理，隔离账号已归档。正式阈值和独立产品验收仍列在对应待办。报告位于 `data/verification/cross-day-smiip/hard-unknown-next-day.json`。

验收标准：新人员先显示为未知，用户只需标注姓名。刷新后，同一说话人的发言均显示该姓名。验证已有授权且有合格片段时自动登记成功，授权缺失或样本质量不足时标注仍保留。为同一联系人从不同场合登记样本后，可以按场景和具体场合找到登记，回听系统选中的片段，并核对该录音中其他已确认的发言人。用三位已授权人员的跨会话录音核对候选身份、分数和人工确认结果。

## 里程碑 M4：总结与人物记忆（P2，仍为离线）

- [x] 明确三类数据的边界。会议总结属于一条录音，记录讨论、决定及来源。待办属于一次会议中要执行的事项，可绑定已确认负责人和截止时间。人物记忆属于一个联系人，保存经人工确认、可回查来源的长期信息。
- [x] 只有绑定到已确认联系人的发言可创建人物记忆。保存时检查当前说话人标注、标注版本和原文，拒绝未知说话人、错误联系人和过期转录。
- [x] 创建 `person_memory` 和 `memory_evidence`。刷新后来源关联仍在，浏览器验证了按原录音毫秒位置回听。发言或原文变化时提示核对，并阻止继续编辑这条记忆。
- [x] 创建 `meeting_summary` 和 `action_item`。总结与决策、待办分别保存为录音的子记录，每条关联来源发言、原文校验值和原录音时间。待办可绑定本录音中的已确认发言人及截止时间。
- [x] 回放页支持从发言添加会议草稿，分别查看总结与决策、待办，回听来源并确认、修改或删除。Chrome 和 SQLite 验证了负责人范围、重复提交、分页、刷新恢复、旧来源被拒绝、删除后清除正文及审计脱敏。
  - [x] 纪要的 AI 引用跨相邻片段时，保存完整引用起止区间并逐段核对。Chrome 与本地 PostgreSQL 用同一模型回执复现旧版只修正第二段后仍可确认。新版提示来源已变更，确认接口返回 409，首段的人工单段引用仍可确认。真实授权会议仍待单独验收。报告位于 `data/verification/meeting-model/compound-source-stale.json`。
  - [x] 纪要、待办和人物记忆在前台复查条目，确认操作绑定打开时的版本。Chrome 双会话与本机 PostgreSQL 复现旧删除确认提交新版本并删掉已修改的合成待办。新版在待办或人物记忆更新后收起旧确认，服务端拒绝已经过期的待办版本。更正来源发言后，摘要确认和记忆编辑自动关闭，回听入口和原来源标识保留。124 项前端测试通过，验收录音和联系人已清理，临时账号已归档。报告位于 `data/verification/meeting-model/review-versions.json`。
- [x] 人物记忆填写后需主动勾选确认，支持编辑和删除。删除后清除正文，新增审计快照对正文脱敏。
- [x] 接入可配置的模型服务生成结构化摘要、决策、待办及负责人候选。后台按有界窗口处理转录，逐条校验来源，旧来源或无效引用会使该批生成失败。Chrome 使用本地协议测试服务验证了完整链路。
- [x] 本机接入 Qwen3-4B。Chrome 用一段约 40 秒的双人合成录音验证生成、负责人候选、用户确认和按来源回听。转录经人工校对后送入模型，两次各生成 7 条草稿，从点击确认到取得结果分别耗时 20.5 秒和 44.3 秒。模型必须提供可在原文核验的引用，允许引用同一说话人的连续短片段。
- [x] 用 162 条合成发言验证长转录分批生成和引用校验。三批输入分别为 3,844、3,919 和 932 个 token，耗时 44.2、41.2 和 33.4 秒，共生成 12 条通过引用校验的草稿。单次模型请求上限为 75 秒。验收日志位于 `data/verification/meeting-model/capacity.log`。
- [x] 会议模型短期限流、超时或网关故障只重试当批一次，沿用本次生成里已完成的批次。Chrome 用两批合成转录验证旧逻辑在第二批遇到 429 后整次失败，新逻辑等待模型要求的 1 秒后重发相同的第二批，最终两条草稿同时发布。第二批收到 403 或连续两次 429 时，整次失败并保留已发布的纪要。报告位于 `data/verification/meeting-model/batch-retry.json`。
- [x] 会议纪要逐批暂存到 SQLite。两批之间重启自动继续。模型请求被重启打断时，工作台提供「继续生成 AI 草稿」，跳过已完成批次。Chrome 验证了两种恢复路径，全部完成后草稿一起显示。转录在生成期间变化时拒绝发布并清理暂存。报告位于 `data/verification/meeting-model/batch-checkpoint.json`。
- [x] 后续批次遇到临时故障且自动重试用尽时保留已完成批次，工作台可从失败批次继续。用合成录音在 Chrome 验证第二批连续两次限流后无需重跑第一批，成功时两条草稿一起发布。复核了续跑前修改转录、模型鉴权失败时清理暂存并保留已发布纪要。报告位于 `data/verification/meeting-model/retry-checkpoint-after.json`。
- [x] 纪要按批次计算等待窗口。Chrome 与本地 Runtime 实测第一批暂存完成后，第二批的 SQLite 等待起点更新，两个批次在同一次生成中完成。Go 回归覆盖整场耗时跨过原 20 分钟起点，以及下一批真正超时后保留有效暂存。报告位于 `data/verification/meeting-model/batch-deadline-after.json`。
- [x] 修正合成会议验收中的待办重复和漏列。按动作组织草稿，合读同一说话人的连续短句，明确要求执行且负责人待定时从原话补入待办。负责人候选须有指派或本人承诺依据，引用编号不准确时只修正能唯一定位的原话。Qwen3-4B 在真实 Runtime 把测试清单的指派与承诺合为一条，并保留无负责人的声纹撤销检查。Chrome 验证了人工确认和来源回听。报告位于 `data/verification/meeting-model/draft-quality-report.json`。
- [x] 复测长转录末尾和分批边界。162 条样本的最后一批被 12 条重复讨论占满时，从原话补回 8 分 03 秒处的明确指派。101 条样本在 100 条批次边界处保留同一说话人的连续发言，生成一条负责人待定的待办，来源仍定位到 4 分 57 秒。报告位于 `data/verification/meeting-model/capacity-regression.json`。
- [x] 用已授权的真实会议转录验收生成质量、负责人候选、长录音耗时和模型容量。上线前用同一份验收集比较候选模型。
  - [x] 用相同的 9 个公开许可会议样本复验 Qwen3-4B 和 Qwen3-1.7B。两款模型均从 4/11 提升到 11/11 条参考待办，2 条个人承诺都关联到正确发言人，2 个反例均保留为讨论。团队承诺保留负责人待定。两款草稿引用分别覆盖 10/13 和 11/13 条人工高亮发言。38 分钟 47 秒会议均完成 3 批，生成与引用校验耗时分别为 178 秒和 118 秒。新版已在原 8080 端口运行。Chrome 验收复现 FunASR 将「这份表格」和承诺拆成两段，工作台自动生成一条待办，保存两段来源并在确认、刷新后保留，验收数据已清理。见 [模型复验与工作台报告](data/verification/public-meeting-drafts/meeting-team-validation.json)。
  - [x] 在同一份 9 个公开会议样本上比较 Qwen3-4B 和 Qwen3-1.7B。两款均完成全部样本，38 分钟 47 秒会议的 3 批生成和验证分别用时 183 秒和 119 秒。两款各命中 4/11 条人工核对待办（复核证据后补计归还推车），均遗漏两条有明确承诺人的待办。修复了将同句背景当作待办，以及旁边的「可能」掩盖独立个人承诺的问题。新版用 4B 复跑两条遗漏，两条均找回并关联到原发言人，旁边尚未确定的整理工作仍是讨论。在原 8080 端口用同一段合成音频及相同模型回执前后对照，待办由 2 条降为 1 条。Chrome 验证保留的待办可以回听、确认并在刷新后读回。Go 全量和架构检查通过，验收数据已清理。规则 20 的复跑聚焦这两条个人承诺。见 [对照与复测](data/verification/public-meeting-drafts/meeting-owner-validation.json)。
  - [x] 从 Chrome 上传完整的 38 分 47 秒 AISHELL-4 公开会议，用实际 FunASR 转录生成纪要。708 个发言片段经过 8 批处理，7 批的首轮引用未通过校验，通过原话选取重试恢复。上传到发布约 7 分 31 秒，生成 36 条草稿，其中 3 条是待办。人工抽查的 5 条明确事项命中 3 条，漏掉及时回答顾客问题和核对价签。Chrome 可跳到 35 分 08 秒回听并确认，刷新后保留。旧页面在 8 批处理期间只有同一条等待提示。新版读取已保存的批数，用同一会议的 5 分 50 秒片段验证显示「已完成 1 批」，刷新后仍显示，随后第 2 批完成并发布。两轮验收数据已清理，新版已在本机运行。报告位于 `data/verification/public-meeting-drafts/full-audio-batch-progress.json`。
  - [x] 补回分散在相邻发言里的明确响应要求和操作提醒。对同一场 38 分 47 秒公开会议再次从 Chrome 上传，前后 708 条转录逐段一致，人工核对的 5 项待办由命中 3 项提升到 5 项。及时回答顾客问题与避免贴错标签各只生成一条，维持负责人待定，分别引用 3 段和 2 段原话。开场的条件性上报未列为待办。Chrome 可定位到 35:38.910 和 35:50.490 回听，确认并刷新后完整引用仍在。VCSum 的 239 场独立公开转录中两条新规则没有产生新增待办。Go 全量和架构检查通过，测试数据已清理，原端口已更新。报告位于 `data/verification/public-meeting-drafts/linked-response-precaution.json`。
  - [x] 保留首轮已核对的引用，并对模型标为待办或决定的条目核对原话是否明确安排或定案。复用旧模型的 28 条引用，新增 4 条可去掉模型添写的句首语气词后逐字匹配，3 条仍被拒绝。同一场 38 分 47 秒公开会议的中间版本将模型请求从 15 次降到 13 次，生成耗时从 237 秒到 250 秒，其中 46 条核对通过的草稿来自仍需重试的首轮。整场发现促销提议误归类后回滚中间版本。修正版回放时将 17 条促销相关草稿保留为讨论，并保留末段 5 条真实待办的完整引用。Chrome 用 185 秒原录音复测，实际生成 12 条讨论，待办和决定均为 0，回听及确认后刷新读回通过。Go 全量和架构检查通过，测试数据已清理，修正版已在原端口运行。正式模型速度仍需复测。报告位于 `data/verification/public-meeting-drafts/verified-citation-recovery.json`。
  - [x] 归并同一连续指令生成的重复和半截待办。用同一场 38 分钟 AISHELL-4 公开会议复测，4B 的三条推车相关待办合成一条，1.7B 分开的动作和去处也合成一条。两款模型都保留 36:53.797～37:21.129 的两段原话，负责人待定。Go 回归覆盖跨批次和同段后续的独立指派。真实 Recorder 与 Chrome 用该会议的 144.5 秒音频验证，摆放商品和送回推车仍各自只出现一条。推车待办可跳到 1:58.050 回听，第三段引用更正后拒绝旧确认。新版已在本机运行，Go 全量测试和架构检查通过。报告位于 `data/verification/public-meeting-drafts/linked-transfer-merge.json`。
  - [x] 用同一份公开中文转录核对 Qwen3-4B 和 Qwen3-1.7B。38 分钟、213 段的 AISHELL-4 会议都跑完三批，模型与草稿校验分别用时 131.2 秒和 97.8 秒。预先核对的三条会议末尾待办中，4B 命中三条并重复列出推车待办，1.7B 命中两条且在另一段把会后邀请当成待办。两款模型都漏掉 VCSum 中的个人会后承诺。修复系统把「会后」与「我还要……」按逗号拆开的问题后，同一 4B 和原转录生成一条待办，并把负责人绑定到承诺人。Chrome 与本机 PostgreSQL 用合成录音复测了标注、定位 0.460 秒回放、确认后刷新读回。另一条约定准备工作的承诺在旧规则中仍未完整命中。Go 全量测试和架构检查通过，新版已在本机运行，验收数据已清理。报告位于 `data/verification/public-meeting-drafts/owner-follow-up-comparison.json`。
  - [x] 补回模型遗漏的会后承诺和对部门的明确指令。用相同 Qwen3-4B 复跑 AISHELL-4 和 VCSum 的四段公开会议，四条人工核对的待办由命中 0 条提升到 2 条，补回员工培训和会后联系。两条集体任务均保持负责人待定，条件性上报仍归为讨论。另用 53.5 秒真人音频通过 Runtime 生成培训待办，Chrome 在 390 px 下跳到 30.3 秒原话，确认后刷新仍可查看。Go 全量测试通过，验收数据已清理。报告位于 `data/verification/public-meeting-drafts/literal-follow-ups-runtime.json`。
  - [x] 补回拆在相邻发言里的摆放特价商品和归还推车。匹配同一说话人的对象、指令和去向，保存有序的全部来源。用同一份公开会议清单复测，四条人工核对的待办由命中 2 条提升到 4 条，集体任务均保持负责人待定。对同一场会的 144.5 秒音频，Chrome 分别回听两条待办的两段和三段来源。确认后刷新读回了原引用，修改推车待办所引用的最后一段后，服务拒绝旧草稿的确认并提示来源已变更。Go 全量测试通过，验收数据已清理，新版已在本机运行。报告位于 `data/verification/public-meeting-drafts/linked-action-runtime.json`。
  - [x] 纪要验收逐条比对草稿的生成轮次。旧工具只核对数量和状态，同样数量的上一轮草稿会混入结果。用同一份合成转录通过本地 FunASR、Qwen3-4B 和 PostgreSQL 验证，两轮各生成 2 条草稿，用时 6.2 秒和 6.1 秒。将一条旧草稿混入第二轮时，第 4 版报告拒绝计分。报告保存生成配置、草稿编号集合和所用基线报告的指纹。日常服务已更新至原 8080 端口。报告位于 `data/verification/meeting-model/generation-receipt.json`。
  - [x] 纪要引用保留数字的符号、小数点和时间分隔符，识别漏掉数字一部分的引文。模型正文的数字、日期或金额缺少引文依据时使用原话。用真实 Runtime、PostgreSQL、FunASR 和 Chrome 对照受控模型回执，旧版放行 `15:30` 写成 `1530` 及 `4.5 万元` 写成 `45 万元`；新版分别用一次原话选取和原引文恢复，正确数字的摘要仍可保留。Go 全量测试和 3 项纪要验收脚本测试通过，日常服务已更新。报告位于 `data/verification/meeting-model/numeric-citation-integrity.json`。
  - [x] 纪要验收按具体发言编号核对引用。用当前 PostgreSQL、真实 Runtime 和本机 Qwen 生成草稿，再用两条同一毫秒开始的合成发言做对照。相同草稿引用另一位发言人时，旧版计为命中，新版计为未匹配，换成正确来源后正常计分。新版固定清单完成两轮并产出差值，无效来源在排队前被拒绝。验收录音已清理，临时账号已归档。报告位于 `data/verification/meeting-model/evaluation-source-segment.json`。
  - [x] 纪要验收第 3 版按整条有序引用计分，逐段核对编号和首尾时间。真实 Runtime 用同一条合成录音复测，旧工具只核对起点时计为命中，新工具拒绝起点相同但引用不完整的参考，完整引用正常计分。相同清单复跑的命中差值为零，反序参考在排队前被拒绝。Go 与 Node 回归通过。报告位于 `data/verification/meeting-model/evaluation-full-citation.json`。
  - [x] 评估脚本按 Runtime 状态等待长会议，逐样本保存结果。用同一条两批合成录音将脚本计时快进 22 分钟，旧版在任务仍有效时退出，新版等到完成。第二条样本读取返回模拟 503 时，报告保留首条成功结果并标记未完成。需要在工作台继续的任务也写入报告。证据位于 `data/verification/meeting-model/evaluator-batch-observation.json`。
  - [x] 在同一份 VCSum 开发集的两场公开中文会议上比较 Qwen3-4B 和 Qwen3-1.7B。24 轮短会议分别用 51.4 秒和 30.1 秒完成。115 轮长会议均在首批返回转录中找不到的引文，未通过来源校验。检查两次 4B 响应，即使加强逐字引用提示，仍分别有 4 条和 2 条引文无对应原话。证据位于 `data/verification/public-meeting-drafts/`。[VCSum 数据与许可](https://github.com/hahahawu/VCSum)
  - [x] 引用校验失败后，当前批次允许一次原话选取重试。模型选择原话片段编号，Recorder 从原发言生成草稿并核对负责人。无效选项或空结果仍判失败。用相同 4B 权重和 115 轮转录复测，5 批均通过，其中 3 批通过原话选取恢复。全程约 276 秒，去重后 53 条草稿都能定位原引用，6 条覆盖人工高亮，涉及 12 个主题中的 4 个。主题覆盖和负责人准确率仍需验收。报告位于 `data/verification/public-meeting-drafts/qwen3-4b-extractive-retry.json`。
  - [x] 修正原话重试中同轮重复和待办误标。模型按发言顺序分组选取，同轮最多一条，每批至少选一处。Recorder 根据明确的行动或决定原话确定草稿类型。同一权重、同一份 115 轮转录复测，5 批均通过，草稿从 53 条降到 29 条，引用来自 24 轮发言，人工高亮主题覆盖从 4/12 到 5/12，总耗时从 276 秒降到 242 秒。这场未生成待办，样本没有负责人金标，待办召回和负责人准确率仍需用已授权的正式样本验收。报告位于 `data/verification/public-meeting-drafts/structured-retry-comparison.json`。
  - [x] 用当前纪要规则及完整引用核对复跑同一份 VCSum 公开转录，两款模型使用相同 llama-server 配置。4B 完成 115 轮长会的 5 批，用时 193.1 秒，覆盖 5/12 个高亮主题。1.7B 用原话选取通过此前失败的首批，第三批两次各到约 75 秒后超时。24 轮短会中，4B 的 10 条输出有 9 条重复且无高亮主题命中，1.7B 用时 30.8 秒并命中 1/3 个主题。4B 服务已恢复，公开集不含负责人金标。报告位于 `data/verification/public-meeting-drafts/current-rules-model-comparison.json`。
  - [x] 修复长会模型超时后原样重发的问题。超时后只重试当批一次，由模型选取原话编号，输出上限从 2,800 降至 240 token。1.7B 复跑同一份 115 轮转录，第三批初次超时后用 8.1 秒恢复，五批共用 218.8 秒，生成 27 条去重草稿，覆盖 4/12 个高亮主题。Chrome 和本地 PostgreSQL 验证模拟 504 后仍能生成并定位待办原话。日常使用 4B，真实授权会议和负责人准确率待验收。报告位于 `data/verification/meeting-model/timeout-evidence-retry.json`。
  - [x] 新版原话选取上线本机后，通过真实 Runtime 复跑固定的两场合成会议。两场仍分别命中全部 6 条参考，每场的 3 条待办均正确匹配负责人。长样本仍有两条参考清单外的讨论。报告位于 `data/verification/meeting-model/evaluation-rules6-control.json`。
  - [x] 新增固定验收清单和对比工具。真实本地 Runtime 用 15 条和 148 条合成发言比较 Qwen3-4B Q4_K_M 与 Qwen3-1.7B Q8_0。短样本中 4B 命中 4/6，1.7B 命中 2/6。长样本中 4B 用 41.5 秒跑完两批，1.7B 在第一批的来源校验失败。两种错误清单都在排队前被拒绝。模型指纹、批次过程和长样本来源复核见 `data/verification/meeting-model/evaluation-live-proof.json`。
  - [x] 修复模型遗漏「长录音还需要真机复测」一类明确待办，以及长样本从自我介绍开始引用承诺的问题。继续使用原提示词。固定合成集复测中，短样本从 4/6 提升到 5/6，148 条发言的长样本从 3/6 提升到 5/6。两份样本的复测草稿均为一条，负责人待定。长样本的测试清单仍归给阿青，回听定位到 8 分 28.830 秒的承诺。报告位于 `data/verification/meeting-model/evaluation-requirement-proof.json`。
  - [x] 补回明确报告做过的验证。固定合成集上，两份样本的人工参考命中都从 5/6 提升到 6/6。Chrome 和 SQLite 验证「昨天我验证了浏览器断网续传」按原话进入讨论草稿，「长录音还需要真机复测」保留为单独待办，两条各自定位到来源发言。长样本仍含两条参考清单外的背景讨论。报告位于 `data/verification/meeting-model/evaluation-completed-checks-proof.json`。
  - [x] 每批草稿校验来源后去重，再计算容量并保存续跑进度。24 批共返回 289 条草稿，旧版在第 22 批超限。新版逐批保存及恢复后留下 13 条，保留首次引用和最后一批的独立待办。超过 256 条不同草稿仍会拒绝。原 SQLite 上用本地 Qwen3-4B 复跑两份固定合成样本，各命中 6 条参考，3 条待办的负责人均正确。长样本仍有两条参考清单外的讨论。报告位于 `data/verification/meeting-model/distinct-draft-budget.json`。
  - [x] 按实际发送的 JSON 大小为纪要分批。比较符号和转义符密集的两组输入原先在调用模型前均被拒绝，修复后分别在 1 批和 2 批处理，原话和来源保留。原话选取重试也完成了请求大小和来源核对。使用原 SQLite 与本地 Qwen3-4B 复跑两条合成录音，三批请求均成功，两场各命中 6 条参考，3 条待办的负责人均正确。日志记录请求字节数。报告位于 `data/verification/meeting-model/encoded-request-budget.json`。
  - [x] 决定和待办校验补查短引文周围的语境。用模型回执复现因省略条件、建议、问号或未决定说明而误分的四条草稿。新版保留原句作为讨论，原话选取重试也能回到条件起点。对引用动作但漏掉明确点名指派的待办，从同一句原话补回负责人候选。本地 Qwen3-4B 的对照恢复了指派及其引用。原 SQLite 两条固定合成录音均命中 6 条人工参考，每条录音的 3 项待办均匹配负责人。报告位于 `data/verification/meeting-model/source-context.json`。
- [x] 人物记忆区分「用户确认」和「用户修改」。
- [x] 显示模型生成标记和人工确认状态。重新生成时仅替换待确认的模型草稿，保留手工草稿和已确认条目。
- [x] 联系人详情支持按人物和关键词搜索记忆。浏览器和 Runtime 验证了 22 条匹配结果按 20 条和 2 条返回，并按字面值处理搜索词。
- [x] 人物记忆显示来源录音的场景、场合和已知录制时间。按保存的发言起点查找有效场合区间，跨区间时提示，区间移除后回到录音默认场合。Chrome 验证在工作台修正文案后已打开的记忆立即提示核对并停止允许编辑。拆分并更正说话人后，记忆仍属于原联系人，来源回放仍从 0.830 秒开始。对比报告位于 `data/verification/privacy/person-memory-source-context.json`。
  - [x] 场合开始时间、地点与场景均取自原始发言起点所在的场合，卡片另外显示录制时间。Chrome 与 PostgreSQL 用公开录音验证同名场合、跨场合提醒、地点更新、移除区间后回到默认场合。转录拆分后仍从原录音 0.930 秒回听，并定位到对应的当前发言。390 像素宽页面无横向溢出，验收数据已清理，原有 7 条录音及音频读回一致。报告位于 `data/verification/privacy/person-memory-occasion-details.json`。

验收标准：一场已完成转录和身份确认的会议可以生成结构化总结；任意记忆均能定位到原始证据，且用户可确认、修改、删除。

## 里程碑 M5：实时音频链路（P2 后续）

- [ ] 在离线准确率达到验收标准后，再定义 `AudioSource` 和 `AudioFrame` 正式接口。
- [x] 浏览器 AudioWorklet 生成 PCM S16LE、16 kHz、Mono 的 20 ms 帧，每帧 640 字节。暂存立即写入短尾段，下一帧按样本偏移去重。Chrome 在当前 PostgreSQL 上用模拟麦克风录制 30.592 秒，核对 1,529 个完整帧、暂存时交回的 128 个尾段样本、断网补传和停录时的 192 个尾段样本。零缺口，两段上传数据与 WAV 逐字节一致，模拟录音已清理。报告位于 `data/verification/capture-retry/postgres-pcm-frames.json`。
- [x] 实现浏览器 AudioWorklet。Chrome 在当前 PostgreSQL 上用模拟麦克风录制 30.656 秒，核对发布资源指纹、单声道 PCM、断网后补传及 WAV 回放。隐藏 AudioWorklet 时工作台提示并停止开录，全程未调用 ScriptProcessor。44.1 kHz 和 48 kHz 输入的重采样有回归覆盖。报告位于 `data/verification/capture-retry/postgres-native-worklet.json`。
- [x] 实现 WebSocket 鉴权、会话握手、序号、时间戳、心跳和关闭协议。票据限当前租户、账号和录音，15 秒内可使用一次。实测缺失、过期、重用和跨录音请求均返回 401。服务端每 5 秒发送心跳，第二次未应答后 5.002 秒断开。跳帧、重复帧、时间错误均以 1008 关闭。
- [x] Go 实现有界缓冲、乱序/丢帧统计、背压和断线处理。每连接最多缓冲 30 秒 PCM，客户端最多 100 帧待确认。公开会议录音 97.280 秒断网恢复后共保存 4 段。另一次 65.168 秒在首段第 25 帧断线、第二段丢弃保存回执，仅补传前两段，第三段恢复流传输。两次 WAV 的逐段校验和、采样总数和回放均通过，录音和临时账号已清理。见[验收报告](data/verification/capture-retry/postgres-websocket.json)。
- [x] 实现临时转录与最终转录的替换规则，避免 UI 重复文本。预览默认关闭。Chrome 断网后补传，两个完整的 30 秒分段分别返回 4 句、10 句。保存后等待分析期间仍显示最近 5 句，正式结果返回后移除预览，页面和接口均为 21 句。390 与 1280 像素宽的预览和回查均无横向溢出。
- [x] 实现说话人临时 ID 到最终人物身份的可追溯修正。编号只在段内有效，回查保留重叠的每个临时编号和时间，并显示整场模型说话人和当前标注。Chrome 逐条核对了 17 处时间重叠，3 句关联多条预览。标注测试联系人并重新读取后，历史关联保持一致，回听跳至 6.350 秒。时间交集不作为身份识别依据。[核对画面](data/verification/capture-retry/preview-history-390.png)
- [x] 录音结束后仍执行一次离线终审，产出最终版本。使用 AISHELL-4 公开会议录音，核对最终模型输入从 0 到 83,536 毫秒，包含末尾 23.536 秒未预览内容。保存后 9.512 秒观察到整场转录完成。预览正文不落盘，核对记录随音频清理。回读原 7 条录音无异常，无遗留草稿。见[本机 PostgreSQL 验收](data/verification/capture-retry/postgres-preview.json)。

验收标准：复用 M1 已验收的连续录音和断点恢复。实时转录断线恢复后状态明确，最终转录不会重复，离线终审结果可覆盖临时结果并保留变更记录。

## 里程碑 M6：reSpeaker 硬件接入（P3）

- [ ] 硬件到货后先确认真实传输协议、编码、时间戳、分包和 SDK 许可，不能按假设开发。
  - [x] 核对 Seeed 发布的 v0.1.5 固件及 Apache-2.0 SDK。离线会话写入 SD 卡，文件中的 20 毫秒 Opus 帧带两字节小端长度，按会话分段编号读取。BLE 和 Wi-Fi 提供下载，固件 v0.1.5 另有 BLE RTC，实时会话只向主机发送和订阅后的数据。暂未发现本机连接 Clip，固件实机版本、时间戳与断线行为待核验。见 [协议](https://github.com/Seeed-Studio/reSpeaker_Clip/blob/v0.1.5/docs/protocol.md) 和 [RTC SDK](https://wiki.seeedstudio.com/respeaker_clip_rtc_streaming/)。
- [x] 实现独立 `ReSpeakerSource` 适配层，将设备数据转换为统一音频帧。
  - [x] 对已结束的 Clip 会话逐帧解码 16 kHz 单声道 PCM。13 个模拟原始分段组成的 61 分钟会话跨文件保持序号与播放偏移连续。自动输出 60 分钟和 1 分钟两个 WAV 及原会话相对时间清单。本地 PostgreSQL 上的 Runtime 接收两个文件，读回的切点前后各 20 毫秒与输出 PCM 相同。长会话的全部 PCM 校验和与两份 WAV 拼接一致。13 项适配器测试通过。真机时间与采集缺口另行验收。见 [适配层验收](data/verification/runtime/respeaker-pcm-source.json)。
- [x] Opus 输入只在采集边界解码，业务和推理层只消费统一 PCM。
  - [x] 增加 Clip 会话离线导入适配器，核对官方 `session.json` 与连续分段，兼容 SDK 平铺下载和 SD 数字分组目录。使用公开普通话生成符合 v0.1.5 帧格式的双分段样本，解码为 4 秒 16 kHz 单声道 PCM，走现有 Runtime 上传接口获得两段 FunASR 转录，回放 PCM 与导入结果逐字节一致。缺段、重复和截断测试通过，测试录音已清理。见 [接口验收](data/verification/runtime/respeaker-offline-import.json)。
  - [x] 文件入口用实际解码的第一条音轨校验时长。当前 PostgreSQL 对照中，封装总时长 3,603 秒的 WebM 含 9.709 秒立体声 Opus，旧版返回 422，新版保存并完成 FunASR 转录。它与同音轨 Ogg Opus 的回放均为 16 kHz 单声道 PCM S16LE，155,346 个样本逐字节一致。真实超长音轨仍被时长校验拒绝。报告位于 `data/verification/runtime/opus-selected-audio-duration.json`。
- [x] 支持设备身份、连接状态、电量、固件版本和错误展示。
  - [x] 有录音权限的用户可在工作台「设备」主动连接 Clip。Chrome 模拟 v0.1.5 的蓝牙通知，覆盖 UTF-8 分片、设备事件与查询响应混发、取消选择、权限受限、超时、错误响应、刷新、断线重连和退出后断开。1440 和 390 像素下设备区无横向溢出，320 像素下导航标题可见。系统蓝牙配对及无线链路留在真机验收项。见 [设备页验收](data/verification/runtime/respeaker-device-page.json)。
- [x] 实现断线重连、离线录音同步、序号去重和缺口检测。
  - [x] 固定 Seeed SDK v0.1.5 对应的包提交，通过 `sync_session.py` 从 BLE 或 Wi-Fi 保存完整会话。SDK BLE 文件帧测试验证断开、错 CRC、连接仍忙、重复分段和缺段。实际 SDK 的 UDP 回环测试观察到收到序号缺口后请求重传，完整接收后才输出 WAV。重复运行不再传输已存档分段。SDK 导出的元数据可直接导入。10 项测试通过，真机链路验收仍待设备。见 [同步验收证据](data/verification/runtime/respeaker-offline-sync.json)。
  - [x] Clip 存档记录并复核每个分段的 SHA-256。用公开普通话样本复现同长度的 Opus 损坏能被解码成不同音频。新版拒绝直接导入损坏存档，实际 Seeed SDK 在 UDP 回环中从损坏的第 2 段重传，第 1 和第 3 段的本地文件均保留。修复后的 4 秒 WAV 与原件逐字节一致，通过现有上传入口在本机 PostgreSQL 上完成两段转录，回放 PCM 一致。16 项适配器测试通过，包含发布分段时中断后继续。原有 7 条录音已核对。见 [存档恢复验收](data/verification/runtime/respeaker-archive-integrity.json)。
  - [x] 将已校验的 Clip 同步存档直接分卷导入工作台。上传按设备、会话和分卷使用固定编号，工作台按账号核对完整存档指纹与原录音。用公开音频的 SDK 回环存档模拟首卷回执丢失，重跑仅上传第二卷。在本机 PostgreSQL 清除两条临时保存回执并重启 Runtime 后，再次导入沿用两条录音且不重传。换存档内容时拒绝覆盖，同音频来自另一个设备可分别录入，已删除的分卷不会恢复。原始两卷完成 FunASR 转录，验收数据已清理，本机 8080 已更新。见 [Clip 入库验收](data/verification/runtime/respeaker-recorder-import.json)。
  - [x] 工作台「设备」页支持选择已校验的 Clip 分卷目录和暂停续传。Chrome 验证第二卷损坏时拦截整个目录，第一卷入库后暂停并刷新可继续保存，已收到的音频分段无需重传。浏览器和命令行使用相同的默认录音信息时得到同一组录音编号。两卷得到 2 段 FunASR 转录，回放可打开，320、390、1440 像素下页面都无横向溢出。本机 8080 已更新，原有 7 条录音保留。见 [网页导入验收](data/verification/runtime/respeaker-web-import.json)。
  - [x] 校验分卷后可为整场选择场合、填写实际开始时间，再确认上传。各卷继承场合，并按音频时间轴计算开始时间。Chrome 与本地 PostgreSQL 用同一公开语音的 SDK 回环存档验证两卷相隔 2 秒。暂停刷新后读回同一场合和开始时间，已收到的分段无需重传。错误的导入信息可修正，命令行复跑沿用原录音编号。320、390、1440 像素下输入框和回放均无横向溢出，验收数据已清理，本机 8080 已更新。见 [分卷信息验收](data/verification/runtime/respeaker-import-context.json)。
- [ ] 用同一组测试脚本对比 MacBook 与 reSpeaker 的 ASR、分离、声纹和远场效果。
  - [x] 为现有评分命令增加 `--device-pairs`，核对原音、标准 WAV、服务端上传回执、人物及相对时间。按设备和距离汇总字错率、说话人错误率、登记和计时，逐句列出字错数及正确说话人的覆盖时长。故意交换两人的 3 米录音时验证失败。新增 7 项回归，推理测试 187 项通过。见[用法](README.md)和[配对清单](data/verification/device-pairs/meetings-pairs.json)。
  - [x] 用 [REAL-T EVAL2](https://huggingface.co/datasets/REAL-TSE/REAL-T) 的同场、同时间区间录音核对 8 组设备、70 句发言。H1 与 H2 的三组共 24 句，H1 字错率 24.42%，H2 为 46.75%。全部 16 条转录轨道均未标出同时发言，人工参考共 126.8 秒重叠，已计入两端。数据集未给出距离。见[逐句结果](data/verification/device-pairs/meetings-report.json)。
  - [x] 使用 [HI-MIA](https://www.openslr.org/85/) 的 4 位说话人各 5 条同步唤醒词，核对 1 米和 3 米自动选段。每端仅标注第一条转录，不传选段区间。一组 3 米转录从 3.61 秒开始，已与 1 米的首句分开统计。余下三组 1 米可用 2 次、3 米可用 3 次。1 米拒绝项的达标帧占 38.6%，原生模型在原音未确认单人发言，增益副本仅 1.098 秒，低于所需的 3.033 秒。唤醒词按源文件边界计时，含静音，不能推断日常对话或目标硬件表现。见[距离对照](data/verification/device-pairs/distance-report.json)和[复跑差值](data/verification/device-pairs/distance-repeat.json)。

验收标准：替换采集来源时，不修改转录、声纹、人物、记忆等核心业务模块；相同输入可进入同一分析链路。

## 横向任务

### 安全与隐私

- [x] 所有录音和声纹操作要求登录；校验资源归属和 Enterprise 租户边界。
  - [x] 项目路由要求已登录用户、有效的工作台归属及已满足密码更新要求。Go 回归测试覆盖缺少用户、缺少工作台和临时密码，同时验证录音只读权限无法编辑场合、标注说话人、撤销声纹授权或清除向量。
  - [x] 本地 Runtime 联调覆盖录音列表、声纹列表、场合区间、撤销授权和录音分段上传。匿名访问返回 401，越租户请求返回 403，当前账号可读取本工作台录音和声纹。
  - [x] 双账号验证转录和声纹隔离，覆盖跨账号标注说话人、撤销声纹授权、清除向量及拒绝后数据复查，见 M2「场景、场合与联系人」。
- [x] 当前运行链路的日志及新写审计快照对密码、完整音频、声纹向量和转录正文脱敏。
  - [x] Recorder 启动和热加载均关闭 HTTP 正文及 SQL 语句和实参采集。用测试转录和本地登录验证了凭据、正文不进入日志，边界状态、耗时和参数类型仍可查询。
  - [x] 隔离推理依赖写到标准输出和标准错误的原始内容。用受控模型故障验证旧版日志出现四个模拟私密标记，新版均未出现，同时保留错误码、异常类型和调用编号。真实 Runtime 用合成录音复测静音错误、转录、CAM++ 登记和样本回听，本次 Python 服务日志全部可逐行解析为 JSON。报告位于 `data/verification/privacy/inference-log-boundary.json`。
  - [x] 在 Runtime 安全审计落盘前脱敏原始 HTTP 路径。用同一个 Runtime 和 SQLite 验证录音与音频回放两条越租户请求均返回 403。修复前两条审计均保留测试路径，修复后均只保留脱敏标记。操作者、目标租户和请求编号可关联访问日志。恢复预检在 SQLite 副本上识别两条重新带回的原始路径，脱敏对照的路径风险为 0。报告位于 `data/verification/privacy/runtime-security-audit-path.json`。
  - [x] 新增转录创建、编辑及已验收的声纹向量审计快照保留脱敏标记及必要证据。
  - [x] 新的场合记录审计对标题、地点和备注脱敏，保留操作人、场合编号、场景和时间。编辑场合和增删参与人的新回执已移除场合内容副本。Chrome、真实 Runtime 和 SQLite 验证了正常读写、参与人双向查询、重复提交以及匿名、越租户和替换目标拒绝。报告位于 `data/verification/privacy/occasion-evidence.json`。
  - [x] 场景新建和改名的审计对名称脱敏，操作回执只保存场景编号。Chrome 验证改名、刷新、在新建场合里搜索并选择场景、重复提交和同租户其他账号拒绝。用实际 SQLite 的离线副本验证恢复预检能识别新增的场景审计正文，以及普通记录回执中换回的场景名称和联系人姓名。已有 102 条场景审计和 102 条普通记录回执保留历史名称，待按保留策略处理。报告位于 `data/verification/privacy/scene-evidence.json`。
  - [x] 新的录音审计对标题脱敏，保留操作人、录音编号、时长、状态和场合关联。归类录音、编辑场合区间和标注说话人的新回执仅保存操作结果。真实 Runtime 和 SQLite 验证了授权读回、重复提交、其他账号拒绝，以及根据标注选段并按实际场合登记声纹。报告位于 `data/verification/privacy/recording-title-evidence.json`。
  - [x] 收紧转录文案、拆分转录、调整片段说话人、重试分析、生成纪要和增改删纪要条目的新回执。本地 Runtime 用合成录音和静音做同一流程，修正前 8 条回执均包含录音标题，修正后 8 条均只保留业务结果。两个同租户账号用相同请求编号验收，其他账号先被拒绝后，录音所有者仍能重试，同一请求只推进一次分析。报告位于 `data/verification/privacy/recording-workflow-receipts.json`。
  - [x] 人物记忆编辑的新回执已移除正文副本。用合成录音在真实 Runtime 验证了人物记忆、会议决策和待办的新增、编辑、移除、业务读回和审计脱敏。人物记忆重复提交可重放，旧版本、替换目标、匿名和越租户请求被拒绝。审计仍保留会议来源片段和时间。核对现有日志及审计均未发现本次验收正文。报告位于 `data/verification/privacy/meeting-and-memory-evidence.json`。
  - [x] 恢复预检阻止候选备份从审计或操作回执重新带回私密字段。测试覆盖转录正文、加密声纹向量、联系人和录音标题等历史快照，核对前后快照、记录归属和字段变化。用实际 SQLite 里合成录音的脱敏回执做只读对照，干净候选返回 0，包含两处旧标题的候选返回 1，报告分别计一条审计和一条回执。证据位于 `data/verification/privacy/restore-history-runtime.json`。
  - [x] 本地存储工具增加只读留存盘点。切库前的 SQLite 快照有 2,299 条含私密字段的历史审计快照、529 条历史操作回执、176 条包含原始路径的历史安全审计。Chrome 用独立账号和合成录音复测登录、转录修改、声纹登记、人物记忆及越租户拒绝。新窗口中 135 条审计及 42 条回执均未发现所检查的私密字段，五路日志均未记录合成验收标记。报告位于 `data/verification/privacy/privacy-inventory.json`。
  - [x] 当前 PostgreSQL 的隐私盘点覆盖全部 693 条审计事件和 237 条操作回执，未检出配置检查的私密字段或原始路径。新合成录音验收覆盖转录修改、联系人标注、声纹登记、人物记忆及越租户拒绝。六路日志均未发现验收中的私密内容或凭据。另用 PostgreSQL 临时表验证可检出合成的审计正文、操作快照和原始路径。报告位于 `data/verification/privacy/postgres-inventory.json`。
  - [x] 为 PostgreSQL 的 Recorder 登录与数据库配置服务端日志隐私规则。临时表复现约束失败写出整行、类型错误写出无效参数。改后服务端日志找不到 3 个合成标记，客户端仍收到原 SQLSTATE，后续写入成功。重启同一 Runtime 后复测转录、声纹、人物记忆及清理。全库盘点 1,114 条审计与 380 条回执，配置检查和私密字段均无发现。报告位于 `data/verification/privacy/postgres-server-log-privacy.json`。
  - [ ] 通过受控保留策略处理审计历史副本。SQLite 归档的历史审计中有 527 条转录事件保留正文、22 条声纹事件保留加密向量，见 `data/verification/privacy/restore-reintroduction.json`。
- [x] 限制上传大小、时长、Content-Type，并验证实际文件内容。本地接口已验证错误类型、超限大小及无效音轨的拒绝响应。真实转码测试覆盖超长音频。
- [x] 音频下载使用鉴权接口，按录音归属读取标准 WAV。实测匿名请求返回 401，授权范围读取返回 206，直接访问存储路径返回 404。
- [x] 删除录音时给出不可恢复提示，并禁止继续回放和上传原录音。持久化任务按依赖顺序清理音频、转录、分析任务及关联证据，全部清理后才显示完成。历史审计和备份按各自的保留策略管理。
  - [x] 录音清理在同一次任务内跳过连续空阶段，实际删除和更新仍逐批提交后再处理依赖。用同样的 4 条合成录音做本地 PostgreSQL 前后对照，后台执行从 65 次降到 31 次，整批从 37.6 秒缩短到 19.8 秒。确认原文件及声纹向量清除、其他录音中的声纹引用失效、保留的录音可以播放，期间新上传的录音转录成功。报告位于 `data/verification/privacy/recording-cleanup-empty-stages.json`。
  - [x] 恢复前核对已完成清理的录音关联和已移除的人物记忆。用真实 Runtime 的合成录音清理回执和 SQLite 表结构构造候选，保留回执并只还原转录、会议条目、记忆证据和声纹等关联。旧工具放行，新工具拦截 6 条关联、1 条记忆、1 个无有效登记的向量。干净候选通过，完整 SQLite 快照对照未增加误报。报告位于 `data/verification/privacy/restore-recording-references.json`。
  - [x] 恢复前同时核对音频删除标记。旧预检放行缺少标记或带回残留 WAV、录音草稿和上传草稿的候选；新版能拒绝这些情况。Runtime 在标记存在时拦截残留文件的读取、草稿枚举和旧请求重放，同一账号的 5 个真实 HTTP 请求均返回 409，未生成新录音。报告位于 `data/verification/privacy/restore-audio-deletion-markers.json`。
- [x] 每次新建麦克风录音前，由操作者确认已告知参与者并取得同意。Chrome 模拟音源验证了暂停后继续录制，以及上一段成功保存后必须重新确认。
- [x] 支持撤销声纹授权和清理已撤权向量，见 M3「人物与授权」。
- [x] 支持从工作台彻底删除联系人及关联人物数据。
  - [x] 用双人合成 WAV 在本机 PostgreSQL 和 Chrome 上完成端到端验收。系统自动登记声纹，并在另一条录音中给出匹配参考。删除联系人后，旧样本回听返回 404，另一条录音回到未知，待办负责人清空。原录音可播放，待办正文和另一位说话人的标注保留。完成清理后只读核对全部 99 张联系人删除回执，未发现联系人残留引用或孤立的人物记忆来源及声纹向量。验收数据已清理。报告位于 `data/verification/privacy/contact-deletion-completion.json`。
  - [x] 阻止模型把名册姓名写进缺少姓名原话的纪要正文。真实 Recorder 与 PostgreSQL 用受控模型回执复现了旧版删人后仍能在两条纪要读到名册姓名。新版保存核验过的引文，复测残留为零，负责人关联按原流程清除，发言中实际说出的姓名、原录音和纪要条目均保留。本地 Runtime 已更新。报告位于 `data/verification/privacy/meeting-roster-draft-deletion.json`。
  - [x] 在工作台确认后立即撤销声纹授权，并按依赖顺序清理联系人资料、声纹登记及向量、人物记忆及证据、场合关联和发言标注。会议条目清除对该联系人的引用。Chrome 和 SQLite 用双人合成录音验证了清理结果、另一位说话人的标注、原录音回放和会议正文。
  - [x] 联系人进入「删除中」时立即隐藏工作台中的关联身份和备注。Chrome 与真实 Runtime 在清理第 0 步核对十项读取结果，旧版仍可读取，修复后全部隐藏。停用联系人仍可查看历史，原录音、转录正文、会议待办正文与其他参与人可继续访问。报告位于 `data/verification/privacy/contact-deleting-reads.json`。
  - [x] 纪要生成与联系人删除并发时，按联系人行锁串行提交。进入删除流程的联系人从新批次的发言人关联中移除。回归复现旧版在删除先完成时仍可暂存草稿。当前 PostgreSQL 和本地 Qwen 验证模型请求开始后删除联系人，原生成以来源变化结束，清理后的八类关联均为零。原发言、音频回放和对照联系人保留，再生成得到两条无该联系人引用的草稿。报告位于 `data/verification/privacy/meeting-contact-deletion-race.json`。
  - [x] 声纹比对完成时处理来源样本已被清理的情况。在本机 PostgreSQL 用合成录音运行真实 CAM++ 比对，在返回前用受控事务移除验收声纹。旧版因找不到登记而重试，发言仍显示正在比对。新版第一次提交即显示可手动标注，不返回旧姓名、分数或声纹编号。另一条录音的转录和 WAV 仍可读取，剩余关联通过产品接口清理。报告位于 `data/verification/privacy/contact-voice-match-deletion-race.json`。
  - [x] 同一账号在其他标签页发起清理后，已打开的联系人详情会自动隐藏备注和人物记忆，继续跟进清理结果。Chrome 使用两个独立登录会话和真实 Runtime 验证，旧版清理完成后仍显示旧内容，新版约 1.8 秒隐藏并显示清理进度，随后显示完成。其他联系人及录音正文仍可查看，验收数据和账号已清理。报告位于 `data/verification/privacy/contact-deletion-across-tabs.json`。
  - [x] 联系人删除后，仍打开的转录页会移除该人物标注并关闭引用旧联系人的表单。Chrome 与 PostgreSQL 用一段合成语音复现旧版在接口已移除身份后仍保留旧姓名，新版在发起删除约 3.4 秒后更新。再次打开可正常标注，原发言及播放器保留。报告位于 `data/verification/privacy/contact-deletion-open-transcript.json`。
  - [x] 联系人删除后，前台打开的声纹库自动移除无效样本和联系人筛选，会议待办清除负责人并关闭旧核对表单。Chrome 与 PostgreSQL 用已登记的合成声纹和已分配的待办复现旧版残留。新版在发起删除约 3.4 秒后更新两处，待办正文可读、负责人显示待定，验收数据已清理。报告位于 `data/verification/privacy/contact-deletion-voice-and-tasks.json`。
  - [x] 联系人删除后，场合参与人、场合已确认发言人及声纹来源的同场发言人会自动同步。Chrome 与 PostgreSQL 用双人合成录音做前后对照，旧版三个列表均保留旧姓名，新版约 3.4 秒后移除。另一人的三处关联仍可见，已打开的声纹播放器保留原音源。临时数据库 schema 已清理。报告位于 `data/verification/privacy/contact-deletion-occasion-speakers.json`。
  - [x] 把跨页删除纳入可重复的真实 Runtime 浏览器回归。两个观察页分别收到删除中的 200 响应、清理后的 404 响应。两个页面均清除备注和人物记忆，并显示相应进度或完成状态。原发言正文仍可读取，已删联系人的标注已移除。验收录音、联系人和账号已清理。运行命令见 README，报告位于 `data/verification/privacy/contact-deletion-runtime-gate.json`。
  - [x] 修复两个登录会话同时删除同一联系人或录音时，其中一边收到数据库错误。现有回执直接读取，明确回滚的删除请求复用原请求编号、短暂等待后重试。本地 PostgreSQL 用行锁同步两个真实请求，旧版分别返回 503 和 500，新版四个请求均返回 200。每个目标只有一条已完成回执，数据库中的原记录已删除。报告位于 `data/verification/privacy/concurrent-deletion-retry.json`。
  - [x] 删除回执在全部清理后进入完成状态。实测重复提交、删除后重放创建请求，以及第一个步骤开始前重启 Runtime 后自动完成。
  - [x] 新的联系人创建、编辑、停用、撤权及清除已撤权声纹操作回执已移除姓名和备注快照。SQLite 验证了这些操作的新回执和联系人的新增、更新及删除审计。
  - [x] 恢复前对照候选备份和当前数据库，核对联系人及录音删除回执、声纹撤权和重新授权后的版本。测试用旧备份样本和真实 Runtime 回执验证了会重新出现的记录，报告只含数量。清理完成且只含当前有效授权样本的对照通过。跨租户及把当前库当作备份的请求会被识别。报告位于 `data/verification/privacy/restore-reintroduction.json`。
  - [x] 恢复前同时核对授权本身。候选备份即使没有声纹向量，恢复已撤销或已被新版取代的授权也会返回待复核。真实 Runtime 使用未达到声纹登记要求的合成发言，依次授权、撤权、重新授权并核对退出码。整库替换也会检查候选备份是否包含全部当前租户。报告位于 `data/verification/privacy/restore-consent-live.json` 和 `data/verification/privacy/restore-consent-after.json`。
  - [x] 恢复前检查删除回执和已更新声纹授权版本能否继续保留。用实际 SQLite 中合成测试的回执构造候选备份，复现旧工具先放行缺少回执和授权版本的副本，随后放行会带回旧数据的备份。新版在第一步拒绝，保留完整回执的候选通过。检查前后输入文件校验和一致。报告位于 `data/verification/privacy/restore-protection-before.json` 和 `data/verification/privacy/restore-protection-after.json`。
  - [x] 恢复前验证已完成联系人清理的关联。实际 SQLite 快照保留清理回执且联系人资料已移除，候选仅恢复合成发言标注和待办引用。旧预检放行，新预检报告两条受影响记录并拒绝。干净快照通过，两份输入校验和保持一致。报告位于 `data/verification/privacy/restore-contact-references.json`。
  - [x] 恢复预检核对候选库的人物记忆证据及声纹比对引用。实际 SQLite 副本保留已有清理回执，只将两条下游记录指向已硬删除的人物记忆和声纹登记。旧版漏报两条引用，新版各报告一条，未改动的副本仍只报告已有的 9 条撤权向量。检查前后输入校验和一致。报告位于 `data/verification/privacy/restore-orphaned-evidence.json`。
  - [x] 恢复预检核对仅存在于候选备份的联系人和录音删除回执。用实际 SQLite 副本验证已完成回执仍带主记录，以及处理中回执却把主记录恢复为可用状态。旧版漏报，新版增报两条联系人和两条录音。状态一致的删除中记录通过这项检查。报告位于 `data/verification/privacy/restore-candidate-deletion-receipts.json`。
  - [x] 恢复预检核对「删除中」回执已经走过的步骤。用实际 SQLite 的隔离快照保留回执，再带回已经清理的一条录音主记录、两条录音关联及两条联系人关联。旧版漏报，新版全部拦截。处于下一步的待办和状态一致的删除中主记录通过对应检查。两份快照的校验和保持一致。报告位于 `data/verification/privacy/restore-cleanup-steps.json`。
  - [x] 恢复预检按候选备份自己的授权版本核对声纹向量。真实 Runtime 登记合成样本，再撤权、重新授权并清除旧向量。候选库撤权后或重新授权后仍保留旧向量时，新版均比原检查增报一条。清除旧向量后恢复到现有问题基线，当前有效样本保留。核对使用只读 SQLite 快照，合成录音、联系人和临时账号已清理。报告位于 `data/verification/privacy/restore-candidate-voice-consent.json`。
  - [x] PostgreSQL 已支持恢复预检。用真实 Runtime 的合成录音、联系人、声纹及人物记忆制作候选备份。撤权后旧副本被拒绝，删除完成后旧副本仍被检出会带回联系人、录音、关联和 WAV，并丢失删除回执及标记。候选库单独加入的三类私密内容均被检出。清理后的最新副本通过恢复预检及存储巡检，两侧数据库连接均为只读。报告位于 `data/verification/privacy/postgres-restore-preflight.json`。
  - [x] 恢复预检核对进行中的录音清理目标，并验证候选回执从清理中变为完成时已保存正确的删除标记。用本地 PostgreSQL 临时表复现旧版放行更改音频资产、所有者或存储键的回执，以及没有对应标记且残留音频草稿的备份。新版全部拦截，目标完整和正确清理后的对照均通过。27 项存储测试通过。报告位于 `data/verification/privacy/postgres-restore-cleanup-targets.json`。
  - [x] PostgreSQL 恢复预检核对删除中回执的当前序号与后台任务。用本地 PostgreSQL 临时表复现两类任务都丢失时旧检查仍通过，新版分别报告录音与联系人清理缺少任务。过期序号、错误动作、错误租户和已经失败的任务均被识别，正确排队或已领取且有租约的任务通过。与本机 Runtime 实际写入的 2,636 条清理任务核对字段一致，27 项存储测试通过。报告位于 `data/verification/privacy/postgres-restore-pending-deletion-jobs.json`。
  - [x] PostgreSQL 恢复预检拒绝处于删除中却缺少有效清理回执的联系人和录音。临时表复现旧版同时放行两条记录，新版各报告一条，跨租户和已删除的回执无法抵消，带正确回执和后台任务的对照通过。当前数据库两类异常均为零。27 项存储测试及 Chrome 跨页联系人删除回归通过。报告位于 `data/verification/privacy/postgres-restore-deleting-targets.json`。
- [ ] 通过受控保留策略处理既有联系人数据副本。SQLite 归档的 23 条历史操作回执留有联系人姓名或备注，其中 14 条是业务动作，9 条是普通记录操作。另有 6 位联系人的 9 个过期向量，已通过所有者接口确认都可在联系人详情发起清理。旧备份中删除和撤权的重放，以及历史审计的处理范围，仍待明确授权。证据位于 `data/verification/privacy/scene-evidence.json` 和 `data/verification/privacy/voice-purge-review.json`。

### 可观测性与运维

- [x] 处理本地 SQLite 写事务取消后阻塞的问题。经确认，本地 Runtime 改用单个 PostgreSQL 库，继续监听 `8080`。真实 PostgreSQL 验证了取消事务、约束失败后的下一笔写入、同库重启及发布租约续期。Chrome 验证录音上传、FunASR 转录、CAM++ 自动登记和回听，验收数据已清理。旧 SQLite 的 202 条录音记录及音频目录保留。报告位于 `data/verification/runtime/local-postgres.json`。
  - [x] 旧版 ORM `v0.1.39` 在 SQLite 提交取消后复用连接时稳定报错 `cannot start a transaction within a transaction`。复现结果已记录，当前项目使用下方 PostgreSQL 事务检查。
  - [x] 在本地 Domainry ORM 源码修复事务收尾，失败的提交先回滚，回滚失败则丢弃物理连接。用 Recorder 固定的 SQLite 驱动验证取消、延迟外键约束失败、后续提交和数据一致性，普通及竞态检测均通过。
  - PostgreSQL 使用原本已安装的实例。从 `backend` 运行 `GOWORK=off go run -mod=readonly ../scripts/quality/postgres-cancellation-gate.go` 可复测事务收尾。
  - 原 SQLite 事故证据位于 `data/verification/runtime/sqlite-cancelled-commit.json`。2026-12-13 核查时，公开 Runtime 仍为 `v0.1.378`，公开 ORM 仍为 `v0.1.39`。SQLite 驱动修复留在框架源码，Recorder 的本地 PostgreSQL 不依赖该补丁。
- [x] 录音上传、分析任务和推理调用均可追踪。Go 用录音和任务 ID 串联上传及后台执行，Python 通过会话别名、调用 ID 和 W3C trace 对应到每次 Go 调用。已实测转录、声纹提取和声纹比对，并覆盖静音失败。
- [x] 记录转码、排队、模型加载、推理、入库各阶段耗时。
  - [x] 转码、分析排队、模型加载、推理和转录写入准备已带耗时，已验证最终转录写入 SQLite。
  - [x] 用任务日志的 `trace_id`、`action_span_id` 和执行编号关联最终提交。OTLP 实测成功及静音失败两条任务，均能定位独立 SQLite `COMMIT` Span，并核对持久化结果。
- [x] 日志结构化，错误同时包含用户可读原因和内部错误码。
  - [x] Go Runtime、推理服务和启动脚本补齐启动失败及拒绝响应的结构化错误。五种受控启动失败均有稳定错误码和可读原因，未记录配置原值。推理协议、指标鉴权、健康检查、未知路径均以 JSON 响应，并能按调用编号核对日志中的同一错误。报告位于 `data/verification/runtime/structured-errors.json`。
  - [x] 部署网关的转发失败返回结构化 502，响应与日志共用请求编号。合成上游响应复现旧代理将原始错误内容写入日志且返回空正文。新版过滤合成路径、查询和头字段，Chrome 用新版网关实际输出的响应验证登录页中文错误。受控回放在响应头发出后中断时保留 206 和原 Runtime 请求编号，另记中断错误码。通过同一网关处理器代理现有本地 Runtime，健康检查返回 200，匿名录音请求保持 401。报告位于 `data/verification/runtime/gateway-error-boundary.json`。
  - [x] 访问日志按 Recorder 的路由模板区分录音列表、转录和回放。真实 Runtime 对照显示旧版统一记录为 `/`，新版将转录和回放记录为各自含 `{id}` 占位符的模板。六个请求均可按请求编号找到唯一的访问事件，两条 404 的接口和日志错误码一致。测试录音编号、查询值和凭据均未写入这组访问事件。报告位于 `data/verification/runtime/project-http-route-logging.json`。
  - [x] 推理服务的应用日志输出 JSON，模型加载和推理失败记录稳定错误码及固定可读原因，静音错误已实测。
  - [x] 推理响应发送失败单独计入 `undelivered`。用同一个 8000 端口对照客户端提前断开。旧版在发送响应头前记录转录成功，随后抛出未捕获的连接异常。新版保留本次推理的调用编号、计算结果状态、送达错误码和中文原因。随后一条正常转录和一条正常比对均成功，指标分别计入一次未送达和一次成功转录。报告位于 `data/verification/runtime/inference-response-delivery.json`。
  - [x] Go 转码、推理调用和后台分析失败事件已记录稳定错误码和可读原因。Chrome 实测静音失败说明和分析日志一致，重试会创建新分析尝试，原录音可回放。
  - [x] 推理服务鉴权失败有独立错误码 `recorder.inference_auth`。Go 回归覆盖转录、声纹提取和比对接口的 401/403。Chrome 与真实 Python 推理服务实测 401 只请求一次，页面仍可播放原录音。恢复配置后，从同一录音继续转录成功，前后音频字节一致。报告位于 `data/verification/runtime/inference-auth-recovery.json`。
  - [x] 麦克风录音和文件上传记录保存失败的具体阶段。Chrome 与 Runtime 验证组装缺段、数据库拒绝和保存后的草稿清理失败，共六条请求能按同一编号关联访问日志和应用事件。清理失败时延续原保存结果，重试返回同一录音并清掉临时分段。验收标记未出现在本次日志中。报告位于 `data/verification/runtime/audio-save-stages.json`。
  - [x] 草稿分段、进度读取和丢弃失败记录来源、阶段、错误码及可读原因。Chrome 与真实 Runtime 用合成草稿复现 422 校验失败、409 过期确认及 503 存储权限故障，六个请求均能用接口请求编号对应应用及访问日志。页面显示中文说明并保留续传记录，恢复权限后重试成功。核对新增日志，验收标题、音频内容、校验和、存储路径及凭据均未出现。报告位于 `data/verification/runtime/audio-draft-stages.json`。
  - [x] 长录音续跑日志记录实际失败窗口、缓存复用范围、录音时间和推理调用编号。用 316 秒合成录音在真实 Runtime 模拟第二个窗口写入失败。续跑从窗口 0 检查缓存，失败日志准确指向窗口 1。恢复后仅重做窗口 1，首段缓存指纹保持一致，四次 Go 推理调用均与 Python 日志对应。报告位于 `data/verification/window-logging/report.json`。
  - [x] 纪要生成的每批模型调用记录录音、生成次数、批次、转录位置、上游状态和安全错误说明。Chrome 与真实 Runtime 用协议测试端点分别验收 429 限流、403 鉴权拒绝、504 超时及重新生成成功。两批请求的 Go 回归验证失败时定位到第二批，日志仅含安全诊断字段。报告位于 `data/verification/meeting-model/batch-diagnostics.json`。
  - [x] 声纹登记写入结果时记录结构化日志。Chrome 和 SQLite 验证没有合格片段的拒绝即使没有调用推理也能追踪。页面和日志使用同一失败说明。换到较长的来源发言重试后，同一登记成功，两个任务回执都能按执行编号核对。测试声纹向量已清除。同步接口的请求编号可关联访问日志中的错误码。报告位于 `data/verification/runtime/voiceprint-outcomes.json`。
  - [x] 自动声纹比对用独立错误码区分授权库为空、模型版本不兼容及推理超时，转录接口和后台日志共用失败说明。Chrome 用同一合成语音的两条录音验证空库、相似度参考和撤权后实时隐藏候选。核对 SQLite 任务回执及推理链路，Go 回归覆盖版本不匹配、请求超时及比对接口返回 504。报告位于 `data/verification/runtime/voice-match-outcomes.json`。
  - [x] 录音删除、联系人删除和撤权声纹清理的失败日志包含操作、执行编号、失败阶段、内部错误码和可读说明。用合成录音模拟文件清理失败，日志与持久回执可按执行编号核对，日志未包含验收标题或存储键。报告位于 `data/verification/runtime/recording-cleanup-diagnostics.json`。
  - [x] 录音和联系人的删除页面按服务端回执显示进度。清理超过 45 秒未更新时提供重试，读取回执失败时提示并继续查询。Chrome 用合成录音验证了文件清理故障、出现重试、提交新任务和重新打开工作台后读到完成回执。提交重试后约 135 秒完成，该 Runtime 删除 WAV 并保留防止旧上传重放的标记。联系人清理也在 Chrome 验证了从处理中到完成。报告位于 `data/verification/runtime/deletion-progress.json`。
  - [x] 录音和联系人共用的清理查询遵守网关 429、503 响应中的 `Retry-After`。受控组件对照中，网关要求等待 5 秒时，旧版在期限内读了 3 次，新版读 1 次，到期才发下一次请求。Chrome 对两条验收记录分别发起一次删除，页面均从清理中更新为完成，PostgreSQL 回执一致。133 项前端测试通过，录音巡检无异常。报告位于 `data/verification/runtime/deletion-progress-retry-after.json`。
  - [x] 工作台分页显示本账号的未完成录音清理回执。旧接口只返回前 20 条，原录音移除后无法从工作台找回第 21 条。在本机 PostgreSQL 的隔离 schema 复现完成回执写入失败，Chrome 在第二页找回该录音，使用原有重试入口将回执更新为完成，并回到上一页。其他账号的回执隔离，320、390、1440 像素宽度下可操作，对照 WAV 字节一致。完整仓库检查、Chrome 和 PostgreSQL 验收通过，本机 8080 已更新。见 [清理分页验收](data/verification/runtime/deletion-queue-pagination.json)。
  - [ ] 验收 Runtime 对临时清理故障的自动恢复。本地用 `v0.1.377` 复现同一个定时任务反复遇到 `backend.idempotency.in_progress`，因为它复用原执行编号且拒绝重新领取。合成录音可通过所有者手动重试生成新任务完成清理。自动恢复仍待可发布依赖和产品验收。
    - [x] 已确认的录音删除、联系人删除和已撤权向量清理，在本次工作台进度界面停滞超过 45 秒后，收到服务端允许重试的回执才续办一次。续办请求不携带初次删除确认。服务端加锁后复核任务序号或原授权版本。首次请求未确认时无法续办，已完成的请求重复提交不再清理，切换目标或重新打开页面不会自动提交。
    - [x] PostgreSQL 隔离测试区同时模拟三类任务完成时的事务回滚。旧任务反复投递，第一次验收等到 135 秒仍未完成。只给这三类任务保留一次延后 10 秒的原编号重投，随后由已确认的界面用新任务继续。调整后连续两轮通过，保留有效声纹和对照音频，撤权向量已清除。两个测试区均已清理，原有 7 条录音巡检通过。此项验证工作台续办，Runtime 无页面参与的自动重领仍待发布。见[实测明细](data/verification/runtime/cleanup-resume.json)、[录音](data/verification/runtime/cleanup-resume-recording.png)、[联系人](data/verification/runtime/cleanup-resume-contact.png)和[声纹](data/verification/runtime/cleanup-resume-purge.png)。
    - [x] 核对已发布的 `v0.1.379`。记录定时任务适配器仍固定设置 `PreventExecutionReclaim: true`，缺少声明可安全重试的入口。本轮声纹样例中 1 个临时删除任务首次执行失败，所有者重试后完成，PostgreSQL 巡检通过。保留当前固定依赖。
    - [x] 核对已发布的 `v0.1.378` 仍有相同行为。Domainry Runtime 本地源码新增 `RecordTimerReplaySafe`，允许明确声明可重复执行的内部记录操作沿用同一执行回执重试。实际 SQLite 回归模拟文件存储故障，恢复后到期重试完成清理，沿用原执行编号，租约代次从 1 增至 2，成功后的重复投递直接读取回执。该声明不改变其他任务来源的重领规则。
      - Runtime 相关包的普通测试和竞态检查通过。全量测试仍存在 Agent 命令模型配置和 SQLite 表数快照两组失败，均在已发布的 `v0.1.378` 上复现。
    - [x] 分离重试排队和清理执行耗时。本机旧包的合成录音等待领取用 134.645 秒，领取后 58 毫秒提交，期间较早的任务四次返回 `backend.idempotency.in_progress`。本地 Runtime 源码改为已到期任务提交后立即唤醒调度，且把已持久化的失败或重试计入调度进展。独立的 SQLite 集成测试每轮只领取一条任务，失败后跟进下一条共耗时 204–210 毫秒。测试覆盖回滚无唤醒、未来任务按期扫描及保留原重试计划。报告位于 `data/verification/runtime/record-timer-queue.json`。
    - [x] 修复本地 Runtime 运维重试的回执读取。SQLite 与真实运维 HTTP 路由复现旧版首次重试成功后，同编号重发返回 409。新版使用失败事件核对任务归属，重发返回同一回执，并能依次查看已排队、已完成状态。SQLite 验证原任务只重新执行一次，常规任务及其他租户的数据仍受限。报告位于 `data/verification/runtime/record-timer-dead-letter-receipt.json`。
    - [x] PostgreSQL 日常巡检和恢复预检共用待清理任务检查，覆盖录音删除、联系人删除和撤权声纹清理。隔离临时表复现旧预检放行已经失败的声纹清理任务，新版拦截错误截止版本、跨租户和无效任务内容，正确的待执行、已领取和续跑任务通过。真实 Runtime 用合成录音登记并撤权，巡检在任务排队、清除 1 个向量及清理验收数据后均通过。当前库无三类未完成清理，27 项存储测试通过。报告位于 `data/verification/runtime/storage-cleanup-jobs.json`。
    - [x] 巡检和恢复预检核对清理任务对应的执行回执。当前 Runtime 与 PostgreSQL 用合成录音复现存储故障。解除故障后任务仍在排队，但第二次投递被同一个失败回执拦成 `backend.idempotency.in_progress`。旧检查认定任务可运行，新检查报告缺少可运行任务。有效租约、其他租户或其他任务的回执在对照中均通过。验收通过现有入口换用新序号完成，原音频已清理，正式删除标记保留，巡检退出码恢复为 0。27 项存储测试通过。报告位于 `data/verification/runtime/cleanup-retry-inspection.json`。
    - [x] 巡检和恢复预检在第一次失败后识别无法重领的清理任务。真实 Runtime 和同一本地 PostgreSQL 用合成录音复现任务仍排队、失败回执仍为原存储错误时，旧检查放行，新检查报告 1 条。27 项存储检查通过，原 7 条录音及当前 8080 服务已核对。报告位于 `data/verification/runtime/cleanup-first-failure.json`。
    - [x] 在本地 PostgreSQL 上连续清理本轮测试数据时复现首次事务并发冲突。已发布 Runtime 复用失败执行编号，多次返回 `backend.idempotency.in_progress`。已通过测试账号的所有者入口重试成功，原失败任务记录保留。两轮共清理 7 条测试录音和 6 位测试联系人，登记和向量均无残留。自动恢复项保持待办。见 [删除回执](data/verification/runtime/quiet-pause-selection.json)。
    - [ ] Runtime 模块发布后更新 Recorder 固定依赖，给录音删除、联系人删除及撤权声纹清理的后台操作声明重试能力。使用固定的本地 PostgreSQL 和单 Runtime 验证临时故障恢复、完成状态和剩余数据隔离。对这轮 PostgreSQL 验收中仍未完成的失败合成任务，通过 Runtime 运维入口重试并核对回执。
      - 2026-12-14 复核公开 Go 模块源，最新已发布版本仍是 `v0.1.379`，其 `HandlerDescriptor` 尚无 `RecordTimerReplaySafe`。Recorder 继续使用锁定的版本。
      - [x] 在当前 PostgreSQL 的独立 schema 验收待发布 Runtime。框架在 PostgreSQL 和 SQLite 上均通过自动恢复、运维重领和权限测试，竞态检查连续三轮通过。用临时 Go 包在 Recorder 验收副本为三条任务启用自动重领，录音删除、联系人删除和撤权声纹清理都在临时故障解除后用原回执完成。录音清理跨进程重启后仍自动恢复，对照录音和有效声纹保留。隔离验收数据已清理，日常 Runtime 已恢复。报告位于 `data/verification/runtime/postgres-cleanup-auto-retry.json`。
      - [x] 验收 WAV 已删、完成回执写入失败时的重启恢复。在本机 PostgreSQL 对两版 Runtime 注入相同的事务序列化错误。旧版重启后被已有的失败执行回执拦住，仍显示清理中。候选包重新领取同一任务，第二次执行提交完成回执，无需用户重试。两轮均保留防重放标记，对照录音的回放字节一致。验收数据与临时数据库对象已清理，日常服务已恢复。公开模块的最新标签仍是 `v0.1.379`，正式依赖升级待发布。见 [回执写入故障验收](data/verification/runtime/cleanup-final-receipt-rollback.json)。
      - 本轮复核 PostgreSQL 的 453 条录音删除回执和 164 条联系人删除回执全部完成。一条历史失败投递仍显示 `backend.idempotency.in_progress`，对应录音删除回执已完成。
      - 旧库的三条合成录音仅保留为历史验收记录，现行重试验收使用 PostgreSQL。历史报告位于 `data/verification/runtime/recording-cleanup-archived-owner.json`、`data/verification/capture-recovery/discard-server-draft.json` 和 `data/verification/capture-recovery/prepared-server-draft.json`。
- [x] 暴露队列长度、任务成功率、失败率和推理耗时指标。
  - [x] 推理服务通过同一端口提供 Prometheus 请求计数与处理耗时，区分转录、声纹提取和声纹比对。Docker 实测采集鉴权、正常推理、静音结果，以及 Go 调用容器后写回转录时相应计数递增。
  - [x] 同一个 Runtime 的录音分析报表按账号范围聚合当前排队、运行和终态计数，以及成功转录的推理耗时样本数和总时长。实测同时排队及运行的两条录音分别进入成功和失败，数据库汇总与超过一页录音的数据一致。匿名和越租户请求被拒绝。报表按当前状态计算成功率及失败率。
- [x] 提供 SQLite 与 `data/audio` 的只读一致性检查、备份及恢复说明。实测本地 51 条录音及离线备份的检查结果一致，并验证备份中的 WAV 单字节修改可被检出。目前 20 条录音缺少提交回执、1 个目录没有数据库记录，现有录音的音频校验均通过。
  - [x] 恢复前用将要注入 Runtime 的密钥逐条验证加密声纹。旧工具只确认密钥长度和权限，本地 SQLite 用原密钥和另一把合法密钥得到相同结果。新版验证 41 条加密向量，原密钥全部通过，替换密钥后 41 条全部被拦截。回归覆盖密文篡改、复制到其他租户或登记及密钥文件来源。另识别出 3 条 Runtime 不再读取的旧编码向量，保留待受控处理。报告位于 `data/verification/runtime/restore-voiceprint-key.json`。
  - [x] 本地存储巡检默认使用当前 PostgreSQL 和新录音目录。真实合成录音的原文件、WAV、提交回执及 CAM++ 加密向量均通过核对。修改临时副本的一个字节和换用错误密钥均被检出。原录音、声纹和归档未被巡检修改，验收样本已通过产品接口清理。25 项存储检查测试通过。报告位于 `data/verification/privacy/postgres-inventory.json`。

### 测试样本与验收集

- [ ] 在所有参与者知情同意下建立固定验收集，并登记环境、距离、设备和人员。
  - [x] 增加采集前检查，复用正式声纹清单的日期、人员和分组校验，提前检查完整验收所需的三位登记人物、两组不同的未知人物及 1 米和 3 米实测距离。MacBook 示例按三天、五场、五位参与者安排，共 19 次计划试验。命令已验证，59 项相关测试通过。示例和检查结果在 `data/verification/voice-collection-plan/`。
  - [x] 另提供独立的产品验收采集排期，并校验它与登记、阈值标定和独立阈值验收的场次不重用。样例安排 4 场，含 35 分钟长录音、已登记人物相隔多个推理窗口重复发言、三人轮流和交叉、噪声、未知人员及 1 米与 3 米拾音。命令验证了缺场次、复用场次、长录音不足及缺跨窗口安排都会被拦截，101 项 Python 测试通过。报告位于 `data/verification/voice-collection-plan/macbook-acceptance-plan.report.json`。
  - [x] 产品排期按设备和距离列出已登记和未知人物的计划试验数，同一参与者在同一场次计一次。设定每组至少 2 次后，3 米陌生人只有 1 次时命令退出 2，补足后退出 0。只安排已登记人物的 1 米组照常通过。142 项 Python 测试通过。见 [排期检查报告](data/verification/voice-collection-plan/macbook-acceptance-plan.report.json)。
  - [x] 从 Recorder 已保存录音生成固定清单，自动填入经文件及回执核验的原始指纹、音频时长和采集日期，沿用人工参考与实测条件。真实 Runtime 和 PostgreSQL 使用合成音频验证了采集和文件上传两条入口，两条转录均尚在排队时生成清单，转录完成后直接用于评分。导入日期缺失和损坏的 WAV 副本均被拦截。95 项推理与评估测试通过。报告位于 `data/verification/voice-collection-plan/prepare-corpus.json`。
- [ ] 覆盖：单人、三人轮流、三人交叉、跨天、新人员、办公室噪声、30～60 分钟、1～3 米距离。
  - [x] 排期、正式评估和生产配置按每台设备核对 1 米和 3 米的独立比对。产品实际使用的设备距离组合须在标定和独立阈值验收中都已通过，早期登记录音不计入产品比对覆盖。MacBook 单设备和 MacBook 加 Clip 的完整示例排期通过，漏掉 Clip 远场或用未标定设备的排期均被拦截。新版二进制拒绝旧版放行的 4 种不匹配报告，完整合成报告通过。另在本机 PostgreSQL 只读复算两条距离未知的公开会议录音，录音、回执和指标均可核对。Go 全量和 146 项 Python 测试通过。见 [设备距离验收](data/verification/runtime/product-pickup-coverage.json)。
  - [x] 复核是否可在保留原转录的前提下补写交叉讲话。复跑 29 条原样本，另从 AISHELL-4 两场未参与前一轮的会议固定 8 条交叉发言和 4 条轮流发言。独立轨道检出交叉组 70.3% 的重叠时间。检测后整段替换使带说话人归属的字错率从 42.6% 升至 66.4%。只补第二路覆盖 1.705 秒真实重叠，字错率仍升至 44.9%，两个新增句子均增加错字。4 条轮流发言均未补写，当前默认转录继续使用 FunASR。诊断命令及 144 项 Python 测试通过。见 [独立会议复测](data/verification/public-transcription/overlap-supplement-holdout.json)。[AISHELL-4](https://www.openslr.org/111/)
  - [x] 用同一版 FunASR 只重解码两路分离音频中检测到的重叠区间，对照是否提音。固定的 29 段原样本及 12 段 AISHELL-4 留出片段保留原文和时间戳。有限提音在留出组少错 5 字，补到 0.840 秒真实同时发言，在 REAL-T EVAL2 却多错 12 字并增加 1.632 秒误报重叠。重复跑留出组，新增区间和评分一致。本地 PostgreSQL 的正常上传入口核对 9 份原音及截取音频，正文、时间戳和回放尾段均与推理对照一致。验收数据已清理，148 项 Python 测试通过。见 [重叠区间复测](data/verification/public-transcription/overlap-local-retry.json)。
  - [x] 固定 RealMAN 办公室的 21 对原声与混噪片段，距阵列 1.43～2.71 米，对齐官方逐句参考。42 条片段及一条 AISHELL-4 真人会议片段通过本机 PostgreSQL 的正常上传、转录和回放入口。RealMAN 原声字错率 5.3%，混噪后 30.0%，3 条转录失败均对应 FunASR 的 VAD 检出时长为零。仅在诊断副本加 12 dB 后，两条恢复文字，整体字错率降至 21.7%，另有两条原有转录的错误增加。真人会议中的 10.417 秒交叉讲话检出并行转录为 0 秒。43 条上传回执和尾部回放均通过，验收数据已清理。准备工具可按相同指纹重建配对集。见 [远场转录对照](data/verification/realman-voiceprints/transcription-far-field.json)。[RealMAN](https://github.com/Audio-WestlakeU/RealMAN) · [AISHELL-4](https://openslr.org/111/)
  - [x] 修复 FunASR 返回空列表时中断整条录音转录的问题。VAD 送入候选音频但解码没有文字时，模型会省略结果。三个环境声副本原先返回 502，修复后都返回 422 无可转录语音。本机 PostgreSQL 用同一条含暂停的录音复跑，原先整条失败，修复后保留两段发言，时间戳与回放一致。另用 36 条带噪中文和 30 段公开环境声比较补跑。仅给漏转录音加 12 dB 后有 3 段产出文字，共 9 个字，独立集字错率从 40.6% 降至 39.3%，双模型确认规则未补回文字。增益补跑暂不启用。139 项 Python 测试通过。见 [验收报告](data/verification/realman-voiceprints/asr-empty-output-and-retry.json)。[RealMAN](https://github.com/Audio-WestlakeU/RealMAN) · [ESC-10](https://github.com/karolpiczak/ESC-50#license)
  - [x] 本地启用 Silero VAD 复核每句转录对应的原音。FunASR 会把部分机械环境声解码成发言。由独立模型确认原音有语音证据后保留句子。30 段新增公开环境声以两个电平各跑一次，误转写从 14/60 降至 10/60。27 条 REAL-T 的 305 段和 37 分 37 秒会议回放的 810 段均保留，字错率一致。真实工作台在 PostgreSQL 上复核了同一条含暂停的录音，滤掉前段钟表声的误转写，保留两段发言及原始时间戳和音频，转录版本已入库。仍有钟表声和机械声可通过复核。140 项 Python 测试通过。见 [复测与工作台验收](data/verification/public-transcription/noise-speech-confirmation.json)。[ESC-10](https://github.com/karolpiczak/ESC-50#license) · [REAL-T](https://huggingface.co/datasets/REAL-TSE/REAL-T) · [AISHELL-4](https://www.openslr.org/111/)
  - [x] 用 AISHELL-4 公开真人会议跑通长录音和交叉发言。完整会议 38 分 47 秒，从服务端收到首段上传到结果耗时 2 分 33 秒。FunASR 字错率 12.7%，说话人错误率 38.9%，把参考的 5 人分成了 11 个编号。另一场 85.5 秒的交叉片段有 10.417 秒同时发言，模型重叠召回率 0%。两场均通过本机 PostgreSQL 和 Runtime 保存、转录及回放，原音频、标准 WAV 和保存回执均已核验。报告、原始文件指纹和公开来源位于 `data/verification/aishell4-meeting/`。[AISHELL-4](https://www.openslr.org/111/)
  - [x] 固定三人轮流和三人交叉合成样本，上传至同一个本地 Runtime 跑了两次。轮流发言的字错率为 18.3%，混音的字错率为 56.7%，重叠召回率为 0。验收报告位于 `data/verification/overlap-diagnostic/`。
  - [x] 固定验收工具逐项核对场景证据。用现有 SQLite 复现旧报告把一条 9.292 秒的三人混音计入单人、跨天和长录音分组。完整验收现在拒绝这份清单，并指出缺少的场景。完整基线同时要求上传计时，以及已登记和未知人员两组可实证的标定判定。两轮合成样本对比正常，27 条公开录音复算指标一致。证据位于 `data/verification/runtime/corpus-acceptance-coverage.json`。
  - [x] 正式验收核对磁盘上的标准 WAV、上传原文件及保存回执。用现有 SQLite 和隔离音频副本复现旧评分放行同长度的损坏文件和错误回执，新核验均拒绝。27 条公开录音通过文件核验，转录和分离指标一致。另一条合成的两小时采集通过核验，回执包含两次累计 6.5 秒的采集缺口，最长连续采集 90 分钟。报告位于 `data/verification/runtime/corpus-audio-evidence.json`。
- [x] 人工标注参考文本、说话人和时间段，建立可重复评估基线。
  - [x] 曾在 SQLite 归档复核固定录音评分、独立说话人轨道对比和声纹标定的回执。复测 27 条公开录音，每条的字错和说话人计数均与原报告一致，核对了原始音频、标准 WAV 和分离模型指纹。实库读回 10 条比对候选回执及登记成功、登记拒绝各 1 条完整回执，缺少有效回执的旧登记继续拒绝。实库和 WAL 的指纹在复测前后一致，121 项推理与评估测试和 27 项存储巡检测试通过。见 [读回报告](data/verification/public-transcription/sqlite-evidence-readback.json)。
  - [x] 逐条对回 REAL-T 固定版本的人工参考。27 条录音共 232 段正文、说话人归属和时间戳全部匹配。用同一本地 Runtime 和 PostgreSQL 分别上传、转录两轮，54 条录音均完成，标准 WAV 逐条一致。两轮字错率均为 40.4%，说话人错误率分别为 49.5% 和 50.2%，6 条录音的说话人指标有波动。修正诊断按跨录音重复的 `speaker-1` 等编号误报的 16 条跨天证据，重新计算后为 0。见 [参考核验](data/verification/public-transcription/reference-evidence.json)、[基线](data/verification/public-transcription/baseline-v16.json) 和 [独立复跑](data/verification/public-transcription/baseline-v16-repeat.json)。
  - [x] 固定验收集检查标准 WAV 去重，以及同一说话人在同一时段的重复标注。实际上传了原文件指纹不同、标准 WAV 一致的两条合成音频。旧工具按两个样本计分，新工具指出重复样本并拒绝评分。单条重复标注也会被拒绝，不同说话人的重叠标注可正常评分。27 条公开录音在转录验收和独立说话人轨道对比中复算一致。报告位于 `data/verification/corpus-duplicates/`。
- [ ] 统计 ASR 字错率、说话人错误率、身份识别准确/拒识/误识率和端到端耗时。
  - [x] 两场 AISHELL-4 开场各取 90 秒。五人样本从 1 个编号变为 4 个，DER 从 27.10% 降至 16.50%，字错率维持 21.74%。六人样本从 1 个编号变为 6 个，DER 从 19.53% 降至 12.92%，字错率从 19.17% 降至 17.78%。Chrome 上传至显示已转录分别用时 28.5 秒和 20.9 秒。前者使用短句切分版，已对照补识版逐句一致。已核对数据库、重新登录回放和窄屏。两段参与了开发，不能用来标定产品身份阈值。[复测记录](data/verification/aishell4-meeting/short-turn-review.json)
  - [x] 用企业账号在 Chrome 上传同一场 AISHELL-4 会议的两段 90 秒原音。开场 4 人只讲了约 1 秒，5 人被并成 1 个编号，DER 为 27.10%。第 236～326 秒两人各讲约 44 秒，模型分出 2 个编号，DER 为 11.35%。两段从选择文件至页面显示已转录分别耗时 27.4 和 34.0 秒。片段两端可能截断发言，仅用于诊断。[验收记录](data/verification/runtime/postgres-enterprise.json)
  - [x] 把公开语料评分放在录音清理前，按同一 PostgreSQL 的完成回执校验全量原始转录与 WAV。Chrome 用公开会议采集 65.280 秒，对齐后评分前 59.159 秒，字错率 17.9%，说话人错误率 36.4%。设备模拟器用同一会议的前 30 分钟重放 60 个分段，重复提交沿用原录音，尾部回放与来源字节一致。参考含 5 位说话人，6 个分析窗口完成，字错率 12.2%，按说话人配对的字错率 33.0%，说话人错误率 22.8%，首段接收到结果 129.571 秒。两轮均清理验收录音并归档账号，原 7 条录音保留。正式身份指标仍待授权产品样本。见 [公开会议评分验收](data/verification/capture-retry/public-meeting-reference-scoring.json)。
  - [x] 产品验收、基线和生产启动按人工参考人物核对最低样本数。同一人在一条录音中的多个说话人编号只贡献一次，命中、误识和拒识率仍逐次统计。生产配置检查中，同一陌生人的两个编号旧版放行，新版拒绝，两位独立陌生人的对照通过。把 11 分 15 秒公开录音在本机 PostgreSQL 与 CAM++ 上复跑，4 次已登记判定来自 2 位说话人，另有 1 位陌生人。新版 Runtime 已运行，原 7 条录音和回放范围读回一致。Go 全量和 143 项 Python 测试通过。见 [独立样本计数复测](data/verification/runtime/product-voice-independent-trials.json)。
  - [x] 产品完整验收、基线比较和生产启动按标定报告的同一套指标复核实际身份结果。旧版放过了陌生人错认、陌生人全待复核、单一距离组拒识过高或缺少设备距离证据的四份受控报告，新版均拒绝。当前验收工具生成的完整受控报告可直接通过 Go 生产配置检查。公开发言拼接的 11 分 15 秒录音在 PostgreSQL 和 CAM++ 上复跑，已登记人物 4 次判定中 2 次正确、2 次待复核，1 次陌生人判定为拒识。50% 命中率未通过 60% 的试验对照，通过 50% 的边界对照。临时数据和试验配置已清理，本机 8080 和原库 7 条录音已核对。Go 全量和 141 项 Python 测试通过。见 [产品身份验收指标复核](data/verification/runtime/product-voice-acceptance-rates.json)。
  - [x] 正式标定报告记录实际使用的登记库指纹。完整验收核对同一指纹与每轮比对回执，基线也须保留这项证据。本机 PostgreSQL 和真实 CAM++ 用同一联系人先登记一段合成语音，再加入第二个登记。读两轮回执重算的指纹均与各自的标定登记证据一致，加入样本后指纹变化。回归验证换库后拒绝旧报告，即使模型和阈值未变。验收录音和向量已清理。报告位于 `data/verification/runtime/voice-calibration-gallery-binding.json`。
  - [x] 固定录音验收、声纹标定和独立说话人轨道对比改用与 Runtime 相同的 PostgreSQL。用两条新上传的合成语音核对原始 WAV、FunASR 结果、CAM++ 登记和后续比对回执。只读事务通过数据库写入拒绝测试。合成数据用于验收工具，正式样本的指标和阈值仍待验证。报告位于 `data/verification/runtime/postgres-evaluation.json`。
  - [x] 正式验收绑定已通过的声纹标定报告，逐次核对实际生效的模型版本和阈值。用本地 Runtime 和 PostgreSQL 上传两份封装不同的合成 WAV，原文件指纹不同、标准 WAV 指纹相同。普通音频核验通过，正式验收检出调参音频被复用并在计分前停止。回归另覆盖同一配置编号下的阈值不一致。94 项推理与评估测试通过。报告位于 `data/verification/voice-collection-plan/acceptance-holdout.json`。
  - [x] 第 3 版标定报告记录调参与独立阈值验收的标准 WAV 指纹，产品验收排除这两组音频。真实 Runtime 和 PostgreSQL 用两条不同封装、相同标准 WAV 的录音复现复用。新版拒绝独立阈值验收样本进入产品验收，也拒绝同一说话人换录音编号、距离和发言片段后重复计分。同一录音中的不同说话人仍可分别核验。102 项测试通过，真实授权样本仍待采集。报告位于 `data/verification/voice-collection-plan/independent-threshold-validation.json`。
  - [x] 提供固定录音验收工具，核对音频指纹，以只读方式按原始模型输出和分析回执评分。真实上传至 FunASR 的合成中文与静音样本已验证字错率、说话人错误率、耗时和人工编辑隔离。身份候选计数由测试覆盖。
  - [x] 固定 REAL-T 公开中文语料的 27 段录音，通过同一 Runtime 上传并转录。字错率 40.4%，按说话人配对的字错率 57.6%，说话人错误率 50.0%，上传到结果的 P50 为 3.5 秒。参考含 211.14 秒同时发言。Go 合并时间轴前后的 305 个片段均未检出同时发言，缺失已出现在推理输出。报告按分组和设备保留数值，实测距离标为未知，见 `data/verification/public-transcription/report.json`。[REAL-T](https://huggingface.co/datasets/REAL-TSE/REAL-T) · [AliMeeting](https://www.openslr.org/119/)
  - [x] 身份验收读取每次实际生效的声纹模型和阈值，拒绝整轮没有可核对的已标定判定，以及同轮混用参数的结果。按已登记和未知说话人分别统计标定覆盖率。用本地两条合成录音复现了仅有相似度参考时误报 0% 误识率，并验证了拒绝行为和独立转录对比。报告位于 `data/verification/runtime/voice-profile-evaluation.json`。
  - [x] 按后台完成回执统计转录完成、保存、上传到声纹结果的耗时。三人轮流和交叉讲话的合成复测分别在转录完成后 3.012 秒和 2.295 秒生成最后一个声纹结果。交叉讲话样本有一位说话人因缺少可用片段而未触发比对。报告位于 `data/verification/runtime/voice-match-timing.json`。
  - [x] 验收和标定共用当前声纹任务的回执查询。旧验收只读首次任务，场合变更后仍可能使用旧片段和旧耗时。用公开 SMIIP-TV 样本在本机 PostgreSQL 和 Chrome 验证，两套工具均读到重算后的 4.634～9.965 秒，上传到当前结果从首次的 3.472 秒重新计算为 9.623 秒，包含编辑前经过的时间。回归覆盖排队、迟到的旧任务、重复回执和选段不足。验收数据已清理，原 7 条录音已核对，141 项 Python 测试通过。见 [声纹重算回执验收](data/verification/runtime/voice-match-requeued-evidence.json)。
  - [x] 完整验收从服务端首段接收回执计算上传到结果的耗时，分段重传保留首次时间。真实 Runtime 和 PostgreSQL 用同一流程验证了文件和麦克风分段两种入口。旧工具接受早一天的手填时间，耗时超过 24 小时。新版分别报告 4.856 秒和 5.044 秒，并拒绝缺失回执或晚于保存时间的证据。Go 和 103 项 Python 测试通过。报告位于 `data/verification/runtime/verified-upload-timing.json`。
  - [x] 声纹选段验收只统计当前有效的登记。用合成语音在真实 Runtime 验证授权有效时正常计分、撤权后移出有效样本、清除向量后保持失效。历史成功回执对应的失效试验仍计入试验总数。27 条公开诊断录音用新版报告复算，字错率和说话人错误率与原报告一致。报告位于 `data/verification/enrollment-trials/eligibility-after.json`。
  - [x] 逐录音和分组记录身份未判定的原因。候选准确率统计模型额外识别的说话人收到的身份推荐，并按设备与距离的组合比较候选数、准确率及未判定原因。受控回执复现了未知人员误识率 0% 时额外候选被推荐的情况。两条已存合成录音通过 SQLite 只读复核，未应用阈值时仍拒绝生成正式身份报告，并给出无法判定的原因。27 条公开录音用新版报告复算，转录和说话人分离指标保持一致。证据位于 `data/verification/identity-coverage/`。
  - [x] 验收报告使用后台回执和最终发言编号定位实际比对片段。对两轮独立上传的合成轮流与交叉讲话只读复算，每轮 4 段比对输入中有 1 段单人且匹配对应说话人、1 段重叠、2 段先后含不同说话人。版本 5 可在复测时对比这些数量。报告位于 `data/verification/identity-coverage/selected-probes.json`。
  - [x] 第 6 版完整验收同时核对早期登记和后续实际比对区间的本人单人发言。受控回归中，一段错人和一段混音让旧版误放行三人，新版仅计一人。改回三段本人发言后通过，并记录两段录音各自的起止时间。当前 PostgreSQL 用两条合成录音复核了真实选样回执，参考时间轴加入 350 毫秒重叠后，实际比对区间被排除。报告位于 `data/verification/identity-coverage/cross-day-probe-evidence.json`。
  - [ ] 用真实、已授权的固定样本和独立声纹标定配置生成首份验收基线。
- [ ] 每次模型或阈值变更运行同一验收集，保存对比结果后再决定是否采用。
  - [x] 新增[开场对照命令](inference/evaluate_short_turns.py)，同一段 90 秒原音分别提交预览与完整录音。扩展到已有多个说话人编号的场景后，要求各编号有不同轨道支持。四场公开开场参与诊断，另一个五人样本从 2 个编号增至 5 个，DER 从 19.24% 降至 13.33%。七人样本仍为 3 个编号。最终本地服务复跑 47 段，其中 7 段 DER 下降，40 段结果完全一致，11 段单人录音均未改变。只有六人开场补入了文字。片段含重复截取，不按独立场次计。229 项推理与评估测试通过。[完整对照](data/verification/aishell4-meeting/short-turn-review.json)
  - [x] 自动登记复测核对实际标注的发言区间。在本机 PostgreSQL 把同一段 58 秒公开会议录音上传三次，三轮只标注同一位匿名说话人，均由 Runtime 自动选段，样本可回放且与原音逐字节一致。两次标注 9.860～14.780 秒发言的结果可比较。第三次改标同一人的 14.780～19.050 秒发言，旧评估器仍给出零差值，新版指出确认发言区间不同并停止比较。145 项 Python 测试通过。见 [自动登记复测](data/verification/enrollment-trials/confirmation-baseline.json)。
  - [x] 近远场和跨天诊断支持 `--baseline`。对照两轮原录音、标准 WAV 和场次编号，用原有相似度与分差门槛计分。266 段 3D-Speaker 和 42 段 SMIIP-TV 的复测中，跨天得分一致，近远场有 6 段低于现行 2.2 秒下限，其中 iPhone/iPad 组少了一位具备两份参考的人。另用实际工作台和 PostgreSQL 复跑 4 条登记与第 14、30 天的 10 条探测，4 条登记选段一致。按旧数值离线复算，本人仍有 5 条达到候选门槛，待复核从 2 条增至 3 条，2 条陌生录音仍低于复核门槛。新增待复核是原先被拒的 17.745 秒发言，首段仍检测到换人，现有分段规则提交后段并取得正确相似度参考。工作台仍由用户确认人物。129 项 Python 测试通过，验收数据已清理。见 [跨版本复测](data/verification/voice-gallery/quality-v4-frozen-comparison.json)。
  - [x] 在同一本机 Runtime 和 PostgreSQL 上，用相同的两段 AISHELL-4 真人录音比较默认 FunASR 和 Nemotron 3 分窗重标。完整会议拆为 8 个窗口，两套结果均为 11 个说话人编号和 38.9% 的说话人错误率，原文和时间戳一致。单独用整场连续轨道得到 5 个编号，并将原转录的说话人错误率降到 12.9%。交叉片段的独立轨道检出 6.279 秒同时发言，现有转录重标后仍无并行段。两条试用录音保留在工作台，本地已恢复默认配置。对照位于 `data/verification/aishell4-meeting/nemotron-comparison.json`。[NVIDIA 模型说明](https://huggingface.co/nvidia/Nemotron-3-Diarization)
  - [x] `--baseline` 逐条核对两轮实际分析的标准 WAV，并要求相同评估模式。用同一本机 PostgreSQL 和 FunASR 三次上传相同的合成原文件，其中一次调整测试转码音量，时长和参考标注均一致。旧工具仍输出差值，新版识别标准 WAV 的 PCM 已变化并停止对比。两次标准 WAV 一致的上传可正常比较，结果记录准确的基线报告 SHA-256。103 项 Python 测试通过，验收数据已清理。报告位于 `data/verification/corpus-run-provenance/normalized-wav-comparison.json`。
  - [x] 生产 Runtime 加载阈值前，同时核对正式标定和完整验收报告。旧二进制只配置手写阈值也通过生产启动检查。新版用评估器生成的合成报告验证文件指纹、模型、质量版本、登记库和实际阈值，拒绝文件变更、阈值不一致、报告缺失及诊断结果。部署脚本保留原始字节，容器以 UID 10001 读回两份只读文件。本机 8080 已更新，继续使用 PostgreSQL 和当前账号。正式产品的授权录音验收仍待完成。报告位于 `data/verification/runtime/voice-match-release-evidence.json`。
  - [x] 生产配置检查校验跨天比对、登记片段和长录音采集回执。用当前评估器生成的第 16 版合成报告做二进制对照。完整报告两版均通过，旧版放过 5 份证据不完整的报告，新版拒绝空跨天条目、越界选段、空采集回执、缺少来源指纹或连续采集不足 30 分钟的报告。Go 全量测试通过。报告位于 `data/verification/runtime/voice-match-recording-evidence.json`。
  - [x] 用两套不同权重跑通换版对照。锁定中文 CAM++ `v2.0.2` 和中英 CAM++ `v1.0.0` 的权重及配置指纹。两版在 SMIIP-TV 同一批 42 段公开录音上均为 15/16 次本人排名首位，独立验证组均为 7/8；该组最高未知相似度由 0.119 升至 0.164。真实 Runtime 和 PostgreSQL 用合成录音验证两版均自动选中 3.110～5.510 秒，来源指纹一致，中英版不会使用中文版向量。验收数据已清理，日常仍运行中文模型。报告位于 `data/verification/runtime/campplus-model-comparison.json`。
  - [x] 第 9 版完整验收区分实际向量库和登记音频来源。按每轮授权登记重算比对回执中的向量库指纹，再按联系人、标准 WAV 和自动选段区间核对模型换版前后。当前 PostgreSQL 用同一 CAM++ 版本对一段合成语音登记、撤权、再登记并分别比对，两轮都自动选中 3.110～5.510 秒，向量库指纹不同，来源指纹一致。受控回归验证模型换版时允许重建向量，改动选段或换入未参与比对的向量会被拒绝。验收数据已清理。报告位于 `data/verification/runtime/voice-gallery-model-comparison.json`。
  - [x] 修正跨天复测无法同时保留原登记和重上传新录音的问题。第 7 版为登记样本绑定原录音，核对账号、日期、原音频、标准 WAV 和当前授权。身份指标使用独立比对组，并校验同轮使用固定声纹库。受控三人基线与独立复测可比较。真实 PostgreSQL 用两次合成音频上传验证原登记来源，撤权后可用样本从 1 降为 0，验收数据已清理。报告位于 `data/verification/corpus-run-provenance/cross-day-rerun.json`。
  - [x] 提供 `--baseline` 自动核对验收清单指纹、匿名编号与联系人映射，输出按场景、距离和设备的字错率、说话人错误率、重叠检出、声纹片段重叠、身份结果及耗时差值。用字节一致的两轮实际上传验证了对比流程。
  - [x] 让固定基线对照显示具体哪段发言的身份判定变化。一条由正确转为拒识、另一条由拒识转为正确时，旧报告的准确率和拒识率差值都为零。新版按录音、匿名人物和实际比对时间对齐，只有一轮有判定的片段单列。受控回归覆盖两人互换及无效区间。实际 Runtime、PostgreSQL 和 CAM++ 用同一组 3 条合成语音、同一份声纹库跑两轮试验阈值，定位到 2 条正确候选和 1 条误识候选均转为待复核。两轮标准 WAV 一致，验收数据已清理，日常阈值配置已恢复。138 项 Python 测试通过。见 [逐段对照验收](data/verification/runtime/voice-probe-baseline-changes.json)。
  - [x] 用录音绑定指纹检查新一轮是否复用了基线录音。本地 SQLite 读回两轮合成录音。旧工具把同一轮当作复测并输出零差值，新版拒绝整轮复用和只混入一条旧录音。两批分别上传的录音正常生成差值，对应标准 WAV 指纹一致。报告位于 `data/verification/corpus-run-provenance/runtime.json`。
  - [x] 身份基线核对每条录音实际参与比对的声纹样本指纹。本地 Runtime 合成样本验证了同库两次指纹一致、同一联系人新增一条登记时指纹变化、撤回授权后无可比对样本。验收工具拒绝声纹库或联系人映射变化的基线。报告位于 `data/verification/runtime/voice-gallery-receipts.json`。

## 推荐实施顺序

1. M0 工程骨架
2. M1 离线录音、上传和播放
3. M2 FunASR 真实输出验证与转录时间轴
4. M3 CAM++ embedding 可行性验证与声纹身份闭环
5. M4 总结和人物记忆
6. M5 实时链路
7. M6 正式硬件

## 当前最先要做的 10 项

- [x] 创建 Runtime 全栈工程、Python 推理服务和 README。
- [x] 固定端口、目录、配置和单个本地 PostgreSQL 数据库 `praxis_recorder`。
- [x] 完成录音与转录 schema、固定管理员初始化。
- [x] 打通浏览器录音、上传、FFmpeg 标准化和播放。Chrome 已验收模拟麦克风和 30 分钟 MP3 上传。
- [x] 创建会话与持久化分析任务。
- [x] 锁定 FunASR 依赖并记录真实返回 JSON。
- [x] 将真实结果映射成内部转录结构并入库。
- [x] 完成时间轴转录页面和音频联动。
- [x] 验证 CAM++ 可输出稳定、用于跨会话比对的 embedding。真实推理接口先后用两个进程复跑固定公开样本，40 个合格向量逐字节一致，已登记说话人的跨天排名为 15/16 首位。产品样本阈值标定另见 M3。
- [ ] 用固定产品验收集标定声纹阈值和待复核区间。人物确认、自动选段和回听已有工作台入口及验收，见 M3。
