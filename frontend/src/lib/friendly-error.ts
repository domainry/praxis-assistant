import { loadAppLocale, type AppLocale } from "@/lib/app-locale"

type TriCopy = Record<AppLocale, string>

const CODE_MESSAGES: Array<{ match: RegExp; copy: TriCopy }> = [
  {
    match: /^praxis\.governance\.custom_plugin_forbidden$/i,
    copy: {
      "zh-CN": "企业安全策略限制：请先提交申请，管理员批准后即可使用。",
      "en-US": "Blocked by enterprise policy. Please submit a request for admin approval.",
      "ja-JP": "企業セキュリティポリシーにより制限されています。管理者へ利用申請を送信してください。",
    },
  },
  {
    match: /^praxis\.governance\./i,
    copy: {
      "zh-CN": "企业插件安全服务暂不可用，请稍后重试。",
      "en-US": "Enterprise plugin security service is temporarily unavailable. Please try again.",
      "ja-JP": "プラグイン管理サービスに接続できません。しばらくしてから再試行してください。",
    },
  },
  {
    match: /^backend\.integration\.|^integration\./i,
    copy: {
      "zh-CN": "该插件服务暂未完成配置或连接异常，请稍后重试。",
      "en-US": "This integration isn't ready yet or failed to connect. Please try again later.",
      "ja-JP": "この連携サービスの設定が未完了か接続できません。時間をおいて再試行してください。",
    },
  },
  {
    match: /^auth\.token_required$|^auth\.session_expired$|^auth\.unauthenticated$|^backend\.unauthenticated$/i,
    copy: {
      "zh-CN": "登录状态已过期，请重新登录。",
      "en-US": "Your session has expired. Please sign in again.",
      "ja-JP": "ログインの有効期限が切れました。再度ログインしてください。",
    },
  },
  {
    match: /^auth\.invalid_credentials$|^auth\.login_failed$/i,
    copy: {
      "zh-CN": "账号或密码不正确，请检查后重试。",
      "en-US": "Incorrect account or password. Please check and try again.",
      "ja-JP": "アカウントまたはパスワードが正しくありません。",
    },
  },
  {
    match: /^auth\.forbidden$|^backend\.permission_denied$|^backend\.forbidden$/i,
    copy: {
      "zh-CN": "当前账号没有执行此操作的权限。",
      "en-US": "You don't have permission to perform this action.",
      "ja-JP": "この操作を実行する権限がありません。",
    },
  },
  {
    match: /^backend\.validation\.|^backend\.invalid_json$|^backend\.bad_request$/i,
    copy: {
      "zh-CN": "填写的信息格式有误，请检查后重试。",
      "en-US": "Some input looks invalid. Please review and try again.",
      "ja-JP": "入力内容に誤りがあります。確認して再試行してください。",
    },
  },
  {
    match: /^backend\.not_found$|^backend\.route_not_found$|^http\.not_found$/i,
    copy: {
      "zh-CN": "目标内容不存在或已被删除。",
      "en-US": "The requested item could not be found or was deleted.",
      "ja-JP": "対象のデータが見つからないか、削除されています。",
    },
  },
  {
    match: /^backend\.conflict$|^backend\.idempotency\./i,
    copy: {
      "zh-CN": "数据刚刚已更新，请刷新后再试。",
      "en-US": "This item was just updated. Please refresh and try again.",
      "ja-JP": "データが更新されました。再読み込みしてからお試しください。",
    },
  },
  {
    match: /^praxis\.assistant\.sources_unavailable$/i,
    copy: {
      "zh-CN": "工作区数据暂时无法读取，请稍后重试。",
      "en-US": "Workspace data is temporarily unavailable. Please try again shortly.",
      "ja-JP": "ワークスペースのデータを読み込めません。しばらくしてから再試行してください。",
    },
  },
  {
    match: /^praxis\.uploads\.|^praxis\.attachments\./i,
    copy: {
      "zh-CN": "文件上传或解析失败，请检查文件格式与大小后重试。",
      "en-US": "File upload or parsing failed. Please check the file and try again.",
      "ja-JP": "ファイルのアップロードまたは解析に失敗しました。ファイルを確認してください。",
    },
  },
  {
    match: /^recorder\.gateway_runtime_unavailable$|^recorder\.inference_unavailable$/i,
    copy: {
      "zh-CN": "语音分析服务暂不可用，请稍后重试。",
      "en-US": "Audio analysis service is temporarily unavailable. Please try again.",
      "ja-JP": "音声解析サービスが一時的に利用できません。しばらくしてから再試行してください。",
    },
  },
  {
    match: /^recorder\.inference_timeout$/i,
    copy: {
      "zh-CN": "处理超时，请稍后重试。",
      "en-US": "Processing timed out. Please try again.",
      "ja-JP": "処理がタイムアウトしました。再度お試しください。",
    },
  },
  {
    match: /^recorder\.voice_match_unavailable$/i,
    copy: {
      "zh-CN": "声纹比对服务暂不可用，请稍后重试。",
      "en-US": "Voiceprint matching is temporarily unavailable. Please try again.",
      "ja-JP": "声紋照合サービスが一時的に利用できません。",
    },
  },
  {
    match: /^recorder\.recording_deleting$/i,
    copy: {
      "zh-CN": "该录音正在删除，无法继续操作。",
      "en-US": "This recording is being deleted and can no longer be modified.",
      "ja-JP": "この録音は削除処理中のため操作できません。",
    },
  },
]

const STATUS_MESSAGES: Record<number, TriCopy> = {
  400: {
    "zh-CN": "请求内容有误，请检查填写信息后重试。",
    "en-US": "Invalid request. Please check your input and try again.",
    "ja-JP": "入力内容に誤りがあります。確認して再試行してください。",
  },
  401: {
    "zh-CN": "登录状态已过期，请重新登录。",
    "en-US": "Your session has expired. Please sign in again.",
    "ja-JP": "ログインの有効期限が切れました。再度ログインしてください。",
  },
  403: {
    "zh-CN": "当前账号没有执行此操作的权限。",
    "en-US": "You don't have permission to perform this action.",
    "ja-JP": "この操作を実行する権限がありません。",
  },
  404: {
    "zh-CN": "目标内容不存在或已被删除。",
    "en-US": "The requested item was not found.",
    "ja-JP": "対象のデータが見つかりませんでした。",
  },
  409: {
    "zh-CN": "数据刚刚发生变化，请刷新后重试。",
    "en-US": "This item changed recently. Please refresh and try again.",
    "ja-JP": "データが更新されています。再読み込みして再試行してください。",
  },
  413: {
    "zh-CN": "文件体积超出限制，请压缩或拆分后重试。",
    "en-US": "File is too large. Please upload a smaller file.",
    "ja-JP": "ファイルサイズが上限を超えています。",
  },
  429: {
    "zh-CN": "操作过于频繁，请稍等片刻再试。",
    "en-US": "Too many requests. Please wait a moment and try again.",
    "ja-JP": "操作が集中しています。少し待ってから再試行してください。",
  },
  500: {
    "zh-CN": "服务开小差了，请稍后重试。",
    "en-US": "Something went wrong on our side. Please try again shortly.",
    "ja-JP": "サーバーエラーが発生しました。しばらくしてから再試行してください。",
  },
  502: {
    "zh-CN": "服务连接中断，请稍后重试。",
    "en-US": "Service connection interrupted. Please try again shortly.",
    "ja-JP": "サービスへの接続が中断されました。しばらくしてから再試行してください。",
  },
  503: {
    "zh-CN": "服务正在繁忙或维护中，请稍后重试。",
    "en-US": "Service is temporarily unavailable. Please try again shortly.",
    "ja-JP": "サービスが一時的に利用できません。しばらくしてから再試行してください。",
  },
  504: {
    "zh-CN": "请求响应超时，请稍后重试。",
    "en-US": "The request timed out. Please try again.",
    "ja-JP": "応答がタイムアウトしました。再度お試しください。",
  },
}

const GENERIC_ERROR: TriCopy = {
  "zh-CN": "操作未能完成，请稍后重试。",
  "en-US": "Something went wrong. Please try again.",
  "ja-JP": "処理を完了できませんでした。しばらくしてから再試行してください。",
}

const NETWORK_ERROR: TriCopy = {
  "zh-CN": "网络连接失败，请检查网络或服务状态后重试。",
  "en-US": "Network connection failed. Please check your connection and retry.",
  "ja-JP": "ネットワークに接続できません。接続状態を確認して再試行してください。",
}

const TIMEOUT_ERROR: TriCopy = {
  "zh-CN": "请求超时，请稍后重试。",
  "en-US": "Request timed out. Please try again.",
  "ja-JP": "リクエストがタイムアウトしました。再度お試しください。",
}

/** Detects raw backend/runtime/JS technical error strings that end users cannot understand. */
export function isTechnicalErrorText(text: string): boolean {
  const s = text.trim()
  if (!s) return true
  // Dotted technical error codes like backend.integration.management_failed or auth.token_required
  if (/^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$/i.test(s)) return true
  // Bare snake_case error identifiers like invalid_json or internal_error
  if (/^[a-z][a-z0-9]*(_[a-z0-9]+)+$/i.test(s)) return true
  // Raw HTTP status strings like "HTTP 500", "Request failed (503)", "Request failed with status 502"
  if (/^(?:HTTP\s*)?[45]\d\d\b/i.test(s) || /^Request failed\s*\(\d{3}\)/i.test(s) || /status\s*(?:code)?\s*[45]\d\d/i.test(s)) return true
  // JS / Go / SQLite low-level error prefixes
  if (/^(?:TypeError|SyntaxError|ReferenceError|RangeError|Error|SQLITE_|dial tcp|EOF|unexpected end of JSON)/i.test(s)) return true
  if (/failed to fetch|load failed|networkerror|econnrefused|enotfound|etimedout/i.test(s)) return true
  // Embedded dotted backend code anywhere in a short string
  if (s.length < 90 && /\b(?:backend|auth|http|praxis|recorder|integration)\.[a-z0-9_.-]+/i.test(s)) return true
  return false
}

export function friendlyErrorMessage(
  input: unknown,
  options?: { code?: string; status?: number; locale?: AppLocale; fallback?: string },
): string {
  const locale = options?.locale ?? loadAppLocale()
  const rawMessage =
    typeof input === "string"
      ? input.trim()
      : input instanceof Error
        ? input.message.trim()
        : input && typeof input === "object" && "message" in input && typeof (input as { message: unknown }).message === "string"
          ? (input as { message: string }).message.trim()
          : ""
  const rawCode =
    options?.code?.trim() ||
    (input && typeof input === "object" && "code" in input && typeof (input as { code: unknown }).code === "string"
      ? (input as { code: string }).code.trim()
      : "") ||
    (/^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$/i.test(rawMessage) ? rawMessage : "")

  // 1. Exact/prefix match on error code
  if (rawCode) {
    for (const rule of CODE_MESSAGES) {
      if (rule.match.test(rawCode)) return rule.copy[locale]
    }
  }
  // Check if rawMessage itself contains a known code
  if (rawMessage) {
    const embeddedCode = rawMessage.match(/\b((?:backend|auth|http|praxis|recorder|integration)\.[a-z0-9_.-]+)\b/i)?.[1]
    if (embeddedCode) {
      for (const rule of CODE_MESSAGES) {
        if (rule.match.test(embeddedCode)) return rule.copy[locale]
      }
    }
  }

  // 2. Network & timeout detection
  if (/failed to fetch|load failed|networkerror|network request failed|econnrefused|err_connection/i.test(rawMessage)) {
    return NETWORK_ERROR[locale]
  }
  if (/timeout|timed out|aborted|deadline exceeded/i.test(rawMessage)) {
    return TIMEOUT_ERROR[locale]
  }

  // 3. HTTP status code mapping
  if (options?.status && STATUS_MESSAGES[options.status]) {
    if (!rawMessage || isTechnicalErrorText(rawMessage)) {
      return STATUS_MESSAGES[options.status][locale]
    }
  }

  // 4. If message is already clean, human-readable text (not technical code), keep it
  if (rawMessage && !isTechnicalErrorText(rawMessage)) {
    return rawMessage
  }

  // 5. Fallback
  if (options?.fallback && !isTechnicalErrorText(options.fallback)) {
    return options.fallback
  }
  return GENERIC_ERROR[locale]
}
