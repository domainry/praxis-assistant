# Recorder 公司单点登录

Recorder 使用独立的全局浏览器应用 `verdent-recorder`。本机由 Docker 容器 `verdent-enterprise-local` 提供登录服务，访问地址为 http://127.0.0.1:8081。Recorder 固定使用 http://127.0.0.1:8080，使用本机 PostgreSQL `praxis_recorder`。

## 企业端登记

1. 在 Enterprise 的浏览器应用和重定向允许列表中登记 `http://127.0.0.1:8080/auth/callback` 和 `http://localhost:8080/auth/callback`。生产环境登记实际 HTTPS 域名下的同一路径。
2. 为此应用单独生成浏览器凭据，授予发布 `project:verdent_recorder` 角色目录、`module:recorder` 和所启用 Runtime 模块的权限。服务凭据绑定到目标工作区和此应用。开发容器从数据卷中的 `recorder-browser` 与 `recorder-service` 读取两个值。
3. 首次启动前将 `IDENTITY_TENANT_ID` 设为当前 Enterprise 工作区 ID。启动时 Runtime 在该工作区注册应用及角色。通过 Enterprise 给需要录音功能的账号分配「录音工作台管理员」角色 `recorder_admin`。该角色沿用录音所有者范围。配置变更后重新登录生效。

## 本机数据库

本机固定通过 `data/postgres/.runtime-dsn` 连接 `praxis_recorder`，使用 `recorder_enterprise` schema。保持默认的本机连接文件和工作区配置，不在 DSN 里设置 `search_path`。录音、上传与声纹密钥位于 `data/postgres/enterprise/`。工作台、录音评分与存储巡检使用同一套表和音频文件。

已安装开发环境运行 `./scripts/run-local.sh`。只有首次安装且目标 schema 尚不存在时才使用 `./scripts/run-local.sh --init-enterprise`。它要求本机开发环境和企业工作区 ID，调用 Runtime 初始化新表并启动 8080。已有 schema 会拒绝重复初始化。以后的启动只校验已安装的模型。

Runtime 将安装租户和企业工作区进行核对。同库旧的 `public` 属于本地登录租户。直接套用企业工作区 ID 会触发租户冲突。原表、原文件与所有者均保留，企业账号只读取本工作区中本人可访问的录音。

## Recorder 配置

- `IDENTITY_ENDPOINT` 是服务端连接地址，`IDENTITY_ISSUER` 是浏览器可访问的企业登录源。容器部署时两者可能不同。
- `IDENTITY_AUDIENCE` 固定为 `verdent-recorder`。`IDENTITY_REDIRECT_URLS` 和企业端回调一致，多个地址用逗号分隔。
- 本机脚本从 Git 忽略的 `data/secrets/recorder-browser` 和 `data/secrets/recorder-service` 读取凭据。部署时通过 `IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE` 或 `IDENTITY_BROWSER_APPLICATION_CREDENTIAL` 注入浏览器凭据，通过 `IDENTITY_SERVICE_ACCESS_TOKEN` 注入服务凭据。不要将密钥写入前端或提交入库。
- 浏览器通过 `/recorder/browser-sso` 获取登录源，以 PKCE S256 授权，经 `/auth/code/exchange` 兑换会话。刷新凭据存入独立 HttpOnly Cookie。退出只结束 Recorder 的会话。
- 真实登录验证使用 `DOMAINRY_RUNTIME_ORIGIN`、`RECORDER_TEST_ISSUER` 和 `DOMAINRY_RUNTIME_CREDENTIAL`。最后一项指向仅测试人员可读的 JSON 文件，字段为 `tenant_id`、`login_id` 和 `initial_password`（企业测试账号的当前密码）。在 frontend 下执行 `npm run test:runtime:identity`。
