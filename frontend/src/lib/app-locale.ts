export type AppLocale = "zh-CN" | "en-US" | "ja-JP"

const LOCALE_STORAGE_KEY = "praxis.locale.v1"

export function loadAppLocale(): AppLocale {
  if (typeof window === "undefined") return "zh-CN"
  try {
    const saved = window.localStorage.getItem(LOCALE_STORAGE_KEY)
    if (saved === "zh-CN" || saved === "en-US" || saved === "ja-JP") return saved
  } catch {
    // ignore
  }
  return "zh-CN"
}

export function saveAppLocale(locale: AppLocale): void {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, locale)
  } catch {
    // ignore
  }
}

export const SHELL_COPY: Record<AppLocale, {
  today: string
  recordings: string
  todos: string
  people: string
  peopleDirectory: string
  voiceprints: string
  signals: string
  signalStream: string
  sourceManager: string
  askAI: string
  languageLabel: string
  logout: string
  loggingOut: string
  askGreeting: string
  askSubtitle: string
  askPlaceholder: string
  attachFile: string
  attachRecording: string
  attachPerson: string
  promptTemplatesLabel: string
  newChat: string
  voiceInput: string
  voiceRecording: string
  voiceTranscribing: string
  mentionHint: string
  quickPrompts: string[]
  officeTemplates: Array<{ id: string; title: string; desc: string; prompt: string }>
}> = {
  "zh-CN": {
    today: "今日",
    recordings: "录音",
    todos: "TODO",
    people: "联系人",
    peopleDirectory: "联系人列表",
    voiceprints: "声纹库",
    signals: "收件箱",
    signalStream: "消息收件箱",
    sourceManager: "插件与集成",
    askAI: "Ask AI",
    languageLabel: "界面语言",
    logout: "退出登录",
    loggingOut: "正在退出…",
    askGreeting: "有什么可以帮你？",
    askSubtitle: "直接对话即可；需要时我会自动检索你的录音原声、人物记忆、外部动态与个人推进。",
    askPlaceholder: "发消息给 Praxis，输入 @ 引用人物或录音…",
    attachFile: "上传文档 / 图片 / 音频",
    attachRecording: "引用一场录音",
    attachPerson: "引用一位人物",
    promptTemplatesLabel: "办公场景模板",
    newChat: "新建对话",
    voiceInput: "语音输入",
    voiceRecording: "点击结束并转写",
    voiceTranscribing: "正在转写语音…",
    mentionHint: "输入关键词筛选人物或录音（↑↓ 选择，Enter 确认）",
    quickPrompts: [
      "我有哪些待办被阻塞了？",
      "Kenji SLA 报价进展如何？",
      "帮我整理今天最该优先推进的 3 件事",
    ],
    officeTemplates: [
      {
        id: "pre-brief",
        title: "会前 30 秒简报",
        desc: "汇总历史沟通、待兑现承诺与注意事项",
        prompt: "请结合最近录音、人物记忆和待办，帮我整理一份 30 秒会前简报：1) 上次达成的结论；2) 我尚未兑现的承诺；3) 本次沟通需要注意的风险点。",
      },
      {
        id: "follow-up-email",
        title: "起草对外跟进邮件",
        desc: "脱敏整理录音要点和后续安排",
        prompt: "请根据当前上下文，帮我起草一封专业、简洁的对外跟进邮件（包含核心结论、双方分工和明确截止日期，自动隐藏内部敏感备注）。",
      },
      {
        id: "extract-todos",
        title: "提取待办并一键入库",
        desc: "识别行动项并直接创建到我的个人推进",
        prompt: "请从当前文档/录音中提取所有明确的行动项（负责人、事项、截止时间），并直接调用工具帮我创建到个人推进待办中。",
      },
      {
        id: "risk-review",
        title: "阻塞与风险盘点",
        desc: "盘点卡点、逾期项和需要升级的事项",
        prompt: "请盘点我当前所有被阻塞或临近逾期的推进项，按紧急程度排序，并给出每项最直接的破局建议。",
      },
    ],
  },
  "en-US": {
    today: "Today",
    recordings: "Recordings",
    todos: "TODO",
    people: "Contacts",
    peopleDirectory: "All Contacts",
    voiceprints: "Voiceprints",
    signals: "Inbox",
    signalStream: "Message Inbox",
    sourceManager: "Plugins & Integrations",
    askAI: "Ask AI",
    languageLabel: "Language",
    logout: "Sign out",
    loggingOut: "Signing out…",
    askGreeting: "How can I help you today?",
    askSubtitle: "Chat naturally — I will query your recordings, people memories, external signals, and tasks when needed.",
    askPlaceholder: "Message Praxis, type @ to mention people or recordings…",
    attachFile: "Upload doc / image / audio",
    attachRecording: "Reference a recording",
    attachPerson: "Reference a person",
    promptTemplatesLabel: "Office templates",
    newChat: "New chat",
    voiceInput: "Voice input",
    voiceRecording: "Click to stop & transcribe",
    voiceTranscribing: "Transcribing voice…",
    mentionHint: "Filter people or recordings (↑↓ navigate, Enter select)",
    quickPrompts: [
      "Which of my tasks are currently blocked?",
      "What is the latest status on Kenji's SLA quote?",
      "Summarize my top 3 priorities for today",
    ],
    officeTemplates: [
      {
        id: "pre-brief",
        title: "30s Pre-meeting Brief",
        desc: "Past decisions, open commitments & watch-outs",
        prompt: "Based on recent recordings, people memories, and tasks, give me a 30-second pre-meeting brief: 1) Last key decisions; 2) My open commitments; 3) Risks to watch out for.",
      },
      {
        id: "follow-up-email",
        title: "Draft Follow-up Email",
        desc: "Clean external recap without internal notes",
        prompt: "Draft a concise, professional external follow-up email based on the current context, including key decisions, owners, and due dates (excluding internal notes).",
      },
      {
        id: "extract-todos",
        title: "Extract & Save Action Items",
        desc: "Pull tasks and create them in my Progress list",
        prompt: "Extract all concrete action items from the current document or recording and create them directly in my personal tasks.",
      },
      {
        id: "risk-review",
        title: "Blockers & Risk Review",
        desc: "Rank stalled/overdue work with next steps",
        prompt: "Review all my blocked or near-overdue tasks, rank them by urgency, and recommend the fastest way to unblock each one.",
      },
    ],
  },
  "ja-JP": {
    today: "今日",
    recordings: "録音",
    todos: "TODO",
    people: "連絡先",
    peopleDirectory: "連絡先一覧",
    voiceprints: "声紋ライブラリ",
    signals: "受信トレイ",
    signalStream: "メッセージ受信箱",
    sourceManager: "プラグイン連携",
    askAI: "Ask AI",
    languageLabel: "表示言語",
    logout: "ログアウト",
    loggingOut: "ログアウト中…",
    askGreeting: "何かお手伝いできますか？",
    askSubtitle: "そのまま話しかけてください。必要に応じて録音・人物記憶・外部シグナル・タスクを自動で検索します。",
    askPlaceholder: "Praxis に送信、@ で人物や録音を参照…",
    attachFile: "資料・画像・音声を添付",
    attachRecording: "録音を参照",
    attachPerson: "人物を参照",
    promptTemplatesLabel: "業務テンプレート",
    newChat: "新しいチャット",
    voiceInput: "音声入力",
    voiceRecording: "クリックして停止・文字起こし",
    voiceTranscribing: "音声を文字起こし中…",
    mentionHint: "人物・録音を絞り込み（↑↓ 選択、Enter 決定）",
    quickPrompts: [
      "ブロック中のタスクはありますか？",
      "Kenji さんの SLA 見積もりの進捗は？",
      "今日優先すべき 3 つのタスクを整理して",
    ],
    officeTemplates: [
      {
        id: "pre-brief",
        title: "会議前 30 秒ブリーフ",
        desc: "前回合意・未完了の約束・注意点を整理",
        prompt: "最近の録音・人物記憶・タスクをもとに、会議前 30 秒ブリーフを作成してください：1) 前回の決定事項、2) 未完了の約束、3) 今回の注意点。",
      },
      {
        id: "follow-up-email",
        title: "社外向けフォローメール作成",
        desc: "内部メモを除いて決定事項と期限を整理",
        prompt: "現在のコンテキストをもとに、決定事項・担当者・期限を簡潔にまとめた社外向けフォローメールを作成してください（内部メモは含めないこと）。",
      },
      {
        id: "extract-todos",
        title: "アクション抽出＆タスク登録",
        desc: "資料や録音からタスクを抽出して自動登録",
        prompt: "添付資料または録音から具体的なアクションアイテムを抽出し、私のタスク一覧に直接登録してください。",
      },
      {
        id: "risk-review",
        title: "ブロッカー＆リスク棚卸し",
        desc: "遅延・ブロック案件を優先度順に整理",
        prompt: "現在ブロック中または期限間近のタスクを優先度順に整理し、それぞれの解消アクションを提案してください。",
      },
    ],
  },
}
