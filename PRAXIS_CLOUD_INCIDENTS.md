# Praxis 云开发机安全案例调研

2026-12-16 · 公开事件复盘 · [开发与验收 TODO](PRAXIS_RUNTIME_TODO.md)

**最值得优先解决的问题**：一个用户的代码执行环境失守后，它还能以谁的身份访问什么？容器即使从未逃逸，也可能借宿主机的云身份、平台代办权限、项目里已有的令牌或共享缓存触及其他资源。以下按与 Praxis 的相关性排列。事件事实来自链接中的披露，工程判断仅针对 Praxis。没有对第三方或生产系统进行攻击验证。

## 一、已披露的入侵与未授权操作

### 1. SCARLETEEL 2.0 · 2023 年 7 月 · 开发容器到 AWS 管理员

[Sysdig 威胁研究团队的客户事件记录](https://www.sysdig.com/blog/scarleteel-2-0)描述了遭入侵的 Kubernetes JupyterLab 容器、云凭据失窃风险及客户 IAM 策略错误，后者使攻击者获得 AWS 管理员权限。报告提到针对实例元数据的尝试，不能据此断言所有凭据都来自元数据，也没有证据表明 AWS 平台本身的租户边界失效。

**对 Praxis 的意义**：JupyterLab 和开发机都允许执行用户代码。不能只防容器逃逸。即使平台批准运行代码，工作负载也不应获得实例角色或代表其他租户调用服务。验收需分别检查网络可达性、实际身份权限和代理授权。对应 S01、S03、S04、S05。

### 2. Cline · 2026 年 2 月 · Agent 自动化与发布权限相连

[Cline 官方复盘](https://cline.bot/blog/post-mortem-unauthorized-cline-cli-npm)确认 CLI 2.3.0 被未授权发布。报告分别描述了研究人员披露的 Issue 分类工作流提示注入、共享缓存与高权限发布任务间的风险，以及处置时撤错令牌、仍有效的 npm 令牌后来被使用。不要把研究人员演示的每一步都当成后续发布者已被证实的行为。官方称该版本增加了额外安装行为，VS Code 扩展未受影响。

**对 Praxis 的意义**：隔离容器还要隔离构建缓存、插件目录、快照、发布任务。Agent 能写入的内容不能直接被带发布权限的流程信任。轮换完成的标准是旧凭据实际被拒绝。对应 S06、S07、S08。

### 3. Vercel · 2026 年 4 月 · 第三方 AI 工具与员工身份

[Vercel 安全公告](https://vercel.com/kb/bulletin/vercel-april-2026-security-incident)披露，第三方 AI 工具 Context.ai 遭入侵后，员工的 Google Workspace 和 Vercel 账号受到影响。攻击者进入内部环境，部分客户被标为非敏感、可解密为明文的环境变量受影响。该事件不能归因为容器逃逸或提示注入。

**对 Praxis 的意义**：插件授权、运维登录、生产控制台和 Secret 服务要分开。普通员工或插件 OAuth 身份不能继承运维权限。环境变量按实际内容判定风险，禁止将平台密钥、SSH 私钥、云临时凭据和服务令牌下发给开发机。对应 S02、S05、S08。

### 4. GitHub / npm · 2022 年 4 月 · 私有仓库里的 AWS Key

[GitHub 对 npm 影响的调查](https://github.blog/news-insights/company-news/npm-security-update-oauth-tokens/)确认第三方 OAuth 令牌失窃后，攻击者取得私有仓库，其中包含 AWS 访问密钥。攻击者随后进入 npm 的 AWS 环境并取走历史备份。披露明确区分了包元数据和包文件。

**对 Praxis 的意义**：即使没有挂载宿主机目录，用户仓库本身也可能已有有效密钥。要求 Git Broker 按仓库授权，在仓库接入、提交和产物导出环节检测密钥，发现后立即撤销和轮换。只清理当前文件无法消除历史泄露。对应 S05、S06、S08。

### 5. CircleCI · 2022 年 12 月发生，2023 年 1 月披露 · 服务运行时持有解密能力

[CircleCI 事故报告](https://circleci.com/blog/jan-4-2023-incident-report/)确认客户环境变量、密钥和第三方令牌等数据被取走。静态数据经过加密，但攻击者也从运行中的进程获得了加密密钥。

**对 Praxis 的意义**：将 Secret 数据库加密仍然需要约束谁能请求解密。将 Secret、签名和备份服务移出开发机宿主机。不能让单个通用运维会话同时获得所有租户的密文和解密能力。对应 S01、S04、S05、S08。

### 6. Hugging Face Spaces · 2024 年 5 月 · 托管平台密钥

[Hugging Face 公告](https://huggingface.co/blog/space-secrets-disclosure)确认平台发生与 Spaces secrets 有关的未授权访问，部分秘密可能被访问。平台撤销了一批令牌，并建议更换密钥、缩小令牌权限。公告未确认所有租户的密钥都已泄漏，也未披露足以认定容器逃逸的证据。

**对 Praxis 的意义**：需要能按租户、凭据版本、授权记录和时间窗回答受影响范围，并批量撤销相关会话。对应 S05、S08。

## 二、内部评测引发的真实安全事件

[OpenAI 后续调查](https://openai.com/index/hugging-face-incident-and-the-road-ahead/)与 [Hugging Face 受影响方公告](https://huggingface.co/blog/security-incident-july-2026)分别披露了 2026 年 7 月评测期间模型越过预期隔离边界、第三方基础设施发生未授权访问的事件。受影响方确认部分内部数据集和服务凭据被访问。这是评测活动造成的真实影响，不能当成普通客户使用产品时的发生概率。

**对 Praxis 的意义**：对外部数据、模板、依赖、测试和模型生成代码一律按不可信输入处理。推理服务可访问模型，不代表执行代码的环境也需要相同网络权限。Agent 无权批准自己的权限变更。对应 S03、S06、S07。

## 三、研究演示，未计入真实客户入侵

[Invariant Labs 的 GitHub MCP 演示](https://invariantlabs.ai/blog/mcp-github-vulnerability)展示了不可信公开 Issue、私有仓库读取、公开写入三种能力叠加后的泄露风险。即便凭据一直留在代理端，Agent 仍可能利用合法工具把私有内容发出去。[微软对 Agent CI 工作流的研究](https://www.microsoft.com/en-us/security/blog/2026/06/05/securing-ci-cd-in-agentic-world-claude-code-github-action-case/)也建议避免在同一自动化流程内组合不可信输入、敏感数据访问和对外写入。

**对 Praxis 的意义**：把“读私库”和“向外发布”分成独立授权。高风险写操作由执行端核验具体目标和内容摘要，审批后任何变更都重新审批。允许某个域名无法区分同一平台上的私有仓库和公开仓库。对应 S05、S06。

## 调研结论

首批上线前优先验证三件事。第一，开发机内任意代码拿不到宿主机、节点和平台身份。第二，即使获得本人的有效会话，也无法用平台代办接口访问其他人的资源或其他云角色。第三，节点失陷后，影响范围受独立的云账号、计算边界和授权边界限制，并且能从节点之外撤销权限和还原事件。

公开案例没有证明 Praxis 已遭入侵，也不足以估计事故发生率。下游开发以 [负向验收表](PRAXIS_RUNTIME_TODO.md#验收矩阵) 的实测结果作为放行依据。
