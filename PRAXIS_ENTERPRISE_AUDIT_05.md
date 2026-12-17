# Praxis 企业 TODO 第五轮审计

## 修复后复测

K01、K02、K03、K05、P01、P04 的已复现场景通过。P03 已修正模型路由与逐请求签名，仍待真实身份、模型报告和计量联调。详见[分析身份配置](../praxis-plugins/ANALYZER_RUNTIME.md)。其余 19 项缺口和 8 项待验未在本次修复中关闭。

## 修复前审计快照

[原清单](PRAXIS_ENTERPRISE_TODO.md)仍有 34 项勾选。本轮按[第四轮](PRAXIS_ENTERPRISE_AUDIT_04.md)之后的提交增量复核。**7 项有直接反例，19 项仍缺实现，8 项待验。建议重开前 26 项。** 数量和上轮相同，但多个旧反例已修复，本轮复现的是不同条件下的失败。

优先修复知识数据丢失、权限归属和过期审批。模型分析仍未打通，需在交付企业上传之前完成真实网关联调。以下验证在隔离环境进行，未发现或验证生产环境有数据泄露或损失。

## 上轮修复效果

| 项目 | 已通过的场景 | 本轮新增检查 |
| --- | --- | --- |
| K01 | 缺文档列表和未完分页会被拒绝 | 列表内的空记录、重复文档标识 |
| K02 | 空白读者名单不再回退到来源授权 | 已同步文档的来源失效 |
| K03 | 个人来源禁止企业远程同步 | 企业空间与个人来源归属不同 |
| K05 | 旧建议不能覆盖新正文 | 两份文档使用同一操作编号 |
| P01 | 已删除条目携带原正修订号时被拒 | 页面刷新后发送 0 |
| P04 | 同一目录中先批新版再批旧版会冲突 | 删除后同名重建，修订号重新从 1 开始 |
| P03 | 配置路由键后，路径可命中网关 | 客户端实际请求能否通过网关处理器 |

## 9 个失败用例，涉及 7 项任务

| 编号 | 复现结果 | 根因与验收要求 |
| --- | --- | --- |
| K01 | 两个用例分别返回仅含空对象的列表、含重复外部标识的列表。同步都返回成功，此前能查到的原文均不再命中。 | [同步事务](backend/internal/knowledge/sync.go#L170)按未验证的标识写入，再[清理未出现的文档](backend/internal/knowledge/sync.go#L263)。在改动任何记录前校验每条记录的非空、唯一外部标识。异常批次应保留原正文和原权限。 |
| K02 | 先同步含有效文档授权的来源，再在测试库将来源状态改为 inactive。原读者仍搜到 1 条。此用例验证数据层，未操作真实停用页面。 | [权限判定](backend/internal/knowledge/store.go#L437)已有逐文档名单时未检查来源状态。来源或空间停用后，搜索、原文、下载、引用都必须失效。 |
| K03 | 企业空间归管理员，个人来源归员工甲。当前允许创建此组合。甲读取个人文档被拒，管理员却可以读取。 | [创建来源](backend/internal/knowledge/store.go#L274)未约束归属组合，[读取](backend/internal/knowledge/store.go#L449)先取空间所有者。应拒绝不合法组合，或保证个人来源严格按其所有者隔离。 |
| K05 | 同一员工先更新甲文档，再用相同命令号更新乙文档。第二次返回成功并附甲的回执，回读乙文档仍为旧内容。 | [回执查询](backend/internal/knowledge/store.go#L545)只按租户和命令号匹配，在核对文档、操作者和内容之前就返回。仅完全相同的操作允许重用回执，其他应返回冲突。 |
| P01 | 申请创建时已有目录项。删除该项后，按页面重新读取目录未命中的行为传 0，批准成功并重新创建了条目。 | [申请写入](../praxis-plugins/backend/internal/governance/store.go#L695)未固定目标身份和版本。[页面](../praxis-plugins/frontend/src/index.js#L569)只取前 100 项，[服务端](../praxis-plugins/backend/internal/governance/store.go#L857)依赖提交值区分新增。应由服务端在申请时记录是否首次接入和目标身份。 |
| P04 | 原条目版本号为 1，Skill 送审后删除该条目并同名重建。新条目版本号也为 1，旧候选成功发布。回读重建后的目录，生效版本已变为 1.0.0。 | [新增目录](../praxis-plugins/backend/internal/governance/store.go#L602)重新计数，[发布](../praxis-plugins/backend/internal/governance/workflow_and_versions.go#L670)只比对键和修订号。应绑定不可复用的目录记录 ID 与修订号，删除后取消旧申请和候选。 |
| P03 | 用本地 HTTP 接收器记录分析客户端实际构造的两份请求，回放到网关真实处理器。默认路径返回 404，配置路由键后返回 401，均未进入模型调用函数。 | [客户端](../praxis-plugins/backend/internal/governance/packages.go#L196)默认路径与[网关路由](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L91)不符。配置路径后仍发送 Bearer，网关要求[运行时 DPoP 身份](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L263)和[路由修订号](../praxis-llm-gateway/backend/internal/httpapi/modelgateway/data_plane.go#L145)。应接入受限运行任务身份，逐请求生成证明，核验实际模型请求、报告和计量。 |

## 其余 27 项

下表沿用第四轮的代码定位，区分未补齐的实现和需联调的结果。未将未变化的功能描述为本轮已实机验收。

| 状态 | 编号 | 待核验内容 |
| --- | --- | --- |
| 实现缺口 | A03、P02、P05、P06 | 持久化凭据托管、依赖可用性、员工安装验签与委托身份、外部账号授权范围 |
| 实现缺口 | F01、F02 | 额度审批遵循版本化流程定义，生产通知首次投递及失败重试 |
| 实现缺口 | M01、M02、Q01、Q02 | 调用主体角色、带凭据试调用、角色预算、全企业零用量成员查询 |
| 实现缺口 | I02、I05、W01 | 身份失效时的有效权限预览、按租户初始化、受管联网凭据 |
| 实现缺口 | H01、H02、K04 | 风险下钻、知识与运维跨服务审计、引用定位与权限撤销 |
| 实现缺口 | O01、O02、O03 | 专项监控、目标服务执行、实际调度重跑回执 |
| 待验 | A01、A02、P07、Q03、M03、I01、I03、I04 | 真实会话与授权一致性、重建回读、额度异常恢复、模型结算、调岗撤权、LDAP、目录预配 |

## 证据与复跑

- 快照为 Recorder c50bc45、Plugins 26d25aa、Gateway 64ef76b、Usage 89e1161、Identity 917a203、Console 860af00、Deploy 5ca0a0a、Monitoring 6458af3。相对第四轮只有 Recorder 和 Plugins 发生提交变化。知识和运维继续分别在 Recorder 与 Monitoring 核对。
- 重新运行 Plugins、Gateway、Usage、Monitoring 后端全套 Go 测试，以及 Recorder 的 knowledge、assistant 和 Identity 的 identitymodule。53 个有测试的包通过。
- 从 Recorder 仓库根目录执行 `python3 scripts/audit_enterprise_05.py`。脚本通过 Go overlay 注入临时测试，依赖同级的 praxis-plugins 和 praxis-llm-gateway 仓库。使用临时 SQLite、本地模拟 HTTP 接收器及测试身份桩，退出时删除临时文件。不会启动业务服务或连接真实模型。
- [复测脚本](scripts/audit_enterprise_05.py)修复前 12 个子用例中有 9 个失败，修复后 12 个全部通过。P03 采集端改用临时密钥签名，并检查路由、工作区、修订号和请求体。网关处理器仍使用测试身份桩，另用 Identity SDK 验证了两种路由的签名。上述检查未使用真实企业凭据。
