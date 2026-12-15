export type Locale = "zh-CN" | "en-US"

export const ACCEPTED_DEFAULT_LOCALE: Locale = "zh-CN"
export const SUPPORTED_LOCALES: readonly Locale[] = ["zh-CN", "en-US"] as const

const LOCALE_STORAGE_KEY = "praxis-work:locale"

export const LOCALE_NATIVE_NAMES: Record<Locale, string> = {
  "zh-CN": "简体中文",
  "en-US": "English",
}

export function loadInitialLocale(): Locale {
  try {
    const stored = window.localStorage.getItem(LOCALE_STORAGE_KEY)
    if (stored === "zh-CN" || stored === "en-US") return stored
  } catch {
    // Ignore storage unavailability in restricted contexts.
  }
  return ACCEPTED_DEFAULT_LOCALE
}

export function persistLocale(locale: Locale) {
  try {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, locale)
  } catch {
    // Ignore storage unavailability.
  }
}

export function formatLocalDateTime(epochMs: number | null | undefined, locale: Locale): string {
  if (typeof epochMs !== "number" || !Number.isFinite(epochMs) || epochMs <= 0) return "—"
  return new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(new Date(epochMs))
}

export const MESSAGES = {
  "zh-CN": {
    "app.name": "Praxis Work",
    "app.subtitle": "个人工作模式",
    "app.loadingSession": "正在恢复会话…",
    "locale.label": "界面语言",
    "auth.storyEyebrow": "个人工作模式",
    "auth.loginHeadline": "把多源上下文，\n收敛成今天能推进的 Todo。",
    "auth.loginStory": "不耦合编程记忆，专注个人工作推进：汇聚外部 Agent 同步信号，与个人 Work Agent 协作规划、调用工具并持续闭环。",
    "auth.signalContext": "多 Agent 上下文汇聚",
    "auth.signalTodo": "个人 Todo 持续推进",
    "auth.signalTools": "定时 · 通知 · 外部工具",
    "auth.welcomeEyebrow": "欢迎回来",
    "auth.loginTitle": "登录工作台",
    "auth.loginSubtitle": "使用初始化凭据或个人账号继续。",
    "auth.loginAccount": "登录账号",
    "auth.loginPassword": "密码",
    "auth.loginSubmit": "登录",
    "auth.loginSubmitting": "正在登录…",
    "auth.loginRequired": "请输入登录账号和密码",
    "auth.loginFailed": "登录失败，请稍后重试",
    "auth.show": "显示",
    "auth.hide": "隐藏",
    "auth.securityEyebrow": "账号安全",
    "auth.securityRequired": "必须完成",
    "auth.passwordHeadline": "首次进入工作台前，\n请设置只有你知道的新密码。",
    "auth.passwordStory": "初始化密码仅用于建立首次会话。更新完成后，个人工作台与全部业务接口才会开放。",
    "auth.passwordTitle": "首次登录，请更新密码",
    "auth.passwordSubtitle": "更新成功后将直接进入个人工作台，无需重新登录。",
    "auth.currentAccount": "当前账号",
    "auth.currentPassword": "当前初始化密码",
    "auth.newPassword": "新密码",
    "auth.confirmPassword": "确认新密码",
    "auth.passwordRuleTitle": "密码要求",
    "auth.passwordRuleDesc": "至少 8 个字符，且不能与当前密码相同；最终校验以服务端策略为准。",
    "auth.passwordMissing": "请输入当前密码和新密码",
    "auth.passwordMismatch": "两次输入的新密码不一致",
    "auth.passwordTooShort": "新密码至少需要 8 个字符",
    "auth.passwordSame": "新密码不能与当前密码相同",
    "auth.passwordFailed": "密码更新失败，请检查密码要求后重试",
    "auth.passwordSubmit": "更新密码并继续",
    "auth.passwordSubmitting": "正在更新…",
    "auth.logout": "退出登录",
    "nav.primaryLabel": "主导航",
    "nav.openMenu": "打开导航",
    "nav.closeMenu": "关闭导航",
    "nav.groupDaily": "日常推进",
    "nav.groupSystem": "接入与自动化",
    "nav.workAgent": "Work Agent",
    "nav.todos": "个人 Todo",
    "nav.context": "上下文收件箱",
    "nav.notifications": "通知提醒",
    "nav.sources": "外部同步源",
    "nav.automations": "定时与集成",
    "role.administrator": "管理员",
    "role.personal_owner": "个人工作主",
    "role.external_sync_agent": "外部同步 Agent",
    "role.work_agent": "Work Agent",
    "role.unknown": "成员",
    "status.connecting": "正在验证 Runtime 连接…",
    "status.connected": "已连接 {name} Runtime",
    "status.retry": "重试连接",
    "status.unavailable": "无法连接产品后端",
    "workspace.placeholderTitle": "个人工作台已就绪",
    "workspace.placeholderDesc": "连接实时 Runtime 后，可在此直接与 Work Agent 协作推进个人 Todo、处理外部同步上下文与管理定时提醒。",
    "todo.status.inbox": "待整理",
    "todo.status.planned": "已规划",
    "todo.status.in_progress": "进行中",
    "todo.status.blocked": "已阻塞",
    "todo.status.done": "已完成",
    "todo.status.cancelled": "已取消",
    "priority.urgent": "紧急",
    "priority.high": "高",
    "priority.normal": "普通",
    "priority.low": "低",
    "context.status.active": "待处理",
    "context.status.processed": "已处理",
    "context.status.archived": "已归档",
    "context.kind.progress": "进展同步",
    "context.kind.blocker": "阻塞信号",
    "context.kind.lead": "待办线索",
    "context.kind.decision": "决策要点",
    "context.kind.signal": "外部提醒",
    "source.status.active": "启用中",
    "source.status.paused": "已暂停",
  },
  "en-US": {
    "app.name": "Praxis Work",
    "app.subtitle": "Personal Work Mode",
    "app.loadingSession": "Restoring session…",
    "locale.label": "Display language",
    "auth.storyEyebrow": "Personal Work Mode",
    "auth.loginHeadline": "Turn synced agent signals\ninto focused personal todos.",
    "auth.loginStory": "Decoupled from coding memory and focused on personal execution: aggregate context from external agents, plan with your Work Agent, and close loops cleanly.",
    "auth.signalContext": "Multi-Agent Context Sync",
    "auth.signalTodo": "Personal Todo Progression",
    "auth.signalTools": "Schedules · Inbox · Tools",
    "auth.welcomeEyebrow": "Welcome Back",
    "auth.loginTitle": "Sign in to Workspace",
    "auth.loginSubtitle": "Continue with your bootstrap credentials or personal account.",
    "auth.loginAccount": "Account",
    "auth.loginPassword": "Password",
    "auth.loginSubmit": "Sign in",
    "auth.loginSubmitting": "Signing in…",
    "auth.loginRequired": "Enter your account and password",
    "auth.loginFailed": "Sign in failed, please try again",
    "auth.show": "Show",
    "auth.hide": "Hide",
    "auth.securityEyebrow": "Account Security",
    "auth.securityRequired": "Required",
    "auth.passwordHeadline": "Set a personal password\nbefore entering your workspace.",
    "auth.passwordStory": "Initial credentials only establish the first session. Workspace navigation and APIs unlock immediately after your password is updated.",
    "auth.passwordTitle": "Update Initial Password",
    "auth.passwordSubtitle": "You will enter the workspace directly after saving your new password.",
    "auth.currentAccount": "Current account",
    "auth.currentPassword": "Current initial password",
    "auth.newPassword": "New password",
    "auth.confirmPassword": "Confirm new password",
    "auth.passwordRuleTitle": "Password requirements",
    "auth.passwordRuleDesc": "At least 8 characters and different from the current password. Server policy is authoritative.",
    "auth.passwordMissing": "Enter your current password and a new password",
    "auth.passwordMismatch": "New password confirmation does not match",
    "auth.passwordTooShort": "New password must be at least 8 characters",
    "auth.passwordSame": "New password must differ from the current password",
    "auth.passwordFailed": "Password update failed, check requirements and try again",
    "auth.passwordSubmit": "Update Password & Continue",
    "auth.passwordSubmitting": "Updating…",
    "auth.logout": "Sign out",
    "nav.primaryLabel": "Primary navigation",
    "nav.openMenu": "Open navigation",
    "nav.closeMenu": "Close navigation",
    "nav.groupDaily": "Daily Progression",
    "nav.groupSystem": "Sources & Automation",
    "nav.workAgent": "Work Agent",
    "nav.todos": "Personal Todos",
    "nav.context": "Context Inbox",
    "nav.notifications": "Notifications",
    "nav.sources": "External Sources",
    "nav.automations": "Schedules & Integrations",
    "role.administrator": "Administrator",
    "role.personal_owner": "Workspace Owner",
    "role.external_sync_agent": "External Sync Agent",
    "role.work_agent": "Work Agent",
    "role.unknown": "Member",
    "status.connecting": "Verifying Runtime connection…",
    "status.connected": "Connected to {name} Runtime",
    "status.retry": "Retry connection",
    "status.unavailable": "Unable to reach product backend",
    "workspace.placeholderTitle": "Personal Workspace Ready",
    "workspace.placeholderDesc": "Once connected to Runtime, collaborate with Work Agent to progress todos, triage synced contexts, and monitor reminders.",
    "todo.status.inbox": "Inbox",
    "todo.status.planned": "Planned",
    "todo.status.in_progress": "In Progress",
    "todo.status.blocked": "Blocked",
    "todo.status.done": "Done",
    "todo.status.cancelled": "Cancelled",
    "priority.urgent": "Urgent",
    "priority.high": "High",
    "priority.normal": "Normal",
    "priority.low": "Low",
    "context.status.active": "Active",
    "context.status.processed": "Processed",
    "context.status.archived": "Archived",
    "context.kind.progress": "Progress",
    "context.kind.blocker": "Blocker",
    "context.kind.lead": "Todo Lead",
    "context.kind.decision": "Decision",
    "context.kind.signal": "Signal",
    "source.status.active": "Active",
    "source.status.paused": "Paused",
  },
} as const

export type MessageKey = keyof (typeof MESSAGES)["zh-CN"]

export function translate(locale: Locale, key: MessageKey, params?: Record<string, string>): string {
  const table = MESSAGES[locale] ?? MESSAGES[ACCEPTED_DEFAULT_LOCALE]
  let text: string = table[key] ?? key
  if (params) {
    for (const [paramKey, value] of Object.entries(params)) {
      text = text.replace(`{${paramKey}}`, value)
    }
  }
  return text
}

export function localizeRole(locale: Locale, roleKey: string | undefined): string {
  switch (roleKey) {
    case "administrator":
      return translate(locale, "role.administrator")
    case "personal_owner":
      return translate(locale, "role.personal_owner")
    case "external_sync_agent":
      return translate(locale, "role.external_sync_agent")
    case "work_agent":
      return translate(locale, "role.work_agent")
    default:
      return translate(locale, "role.unknown")
  }
}
