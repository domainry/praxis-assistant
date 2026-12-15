import type { ReactNode } from "react"
import {
  Calendar,
  Database,
  FileText,
  Globe,
  Kanban,
  Mail,
  MessageSquare,
  Plug,
  Sparkles,
  Wallet,
  Webhook,
} from "lucide-react"

import type { AppLocale } from "@/lib/app-locale"

export type PluginCategory = "all" | "mail_calendar" | "messaging" | "docs" | "tasks_dev" | "crm_biz"

type LocalizedText = Record<AppLocale, string>

export type PluginVisualMeta = {
  category: Exclude<PluginCategory, "all">
  name: LocalizedText
  summary: LocalizedText
  bg: string
  fg: string
  border: string
  mark: ReactNode
}

function monogram(text: string) {
  return <span className="text-[13px] font-extrabold tracking-tight">{text}</span>
}

export const PLUGIN_META: Record<string, PluginVisualMeta> = {
  gmail: {
    category: "mail_calendar",
    name: { "zh-CN": "Gmail", "en-US": "Gmail", "ja-JP": "Gmail" },
    summary: {
      "zh-CN": "实时接收重要邮件线索，支持 Ask AI 跨邮件与录音检索",
      "en-US": "Sync key email threads and search them alongside recordings in Ask AI",
      "ja-JP": "重要なメールを自動連携し、会議記録と横断検索",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#4285F4" d="M2 18.2V8.4l4.5 3.4v7.9H3.5A1.5 1.5 0 0 1 2 18.2Z" />
        <path fill="#34A853" d="M17.5 19.7v-7.9L22 8.4v9.8a1.5 1.5 0 0 1-1.5 1.5h-3Z" />
        <path fill="#FBBC04" d="M17.5 5.8v6L22 8.4V6.8a2 2 0 0 0-3.2-1.6l-1.3.6Z" />
        <path fill="#EA4335" d="M6.5 11.8v-6L12 9.9l5.5-4.1v6L12 15.9l-5.5-4.1Z" />
        <path fill="#C5221F" d="M2 6.8v1.6l4.5 3.4v-6l-1.3-.6A2 2 0 0 0 2 6.8Z" />
      </svg>
    ),
  },
  outlook: {
    category: "mail_calendar",
    name: { "zh-CN": "Outlook", "en-US": "Microsoft Outlook", "ja-JP": "Outlook" },
    summary: {
      "zh-CN": "同步企业邮件与客户往来，自动捕捉报价与跟进提醒",
      "en-US": "Sync work emails and customer threads into your daily brief",
      "ja-JP": "業務メールと顧客のやり取りを同期し、フォロー漏れを防止",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <rect x="8" y="4" width="14" height="16" rx="2" fill="#0A2767" />
        <path fill="#28A8EA" d="M8 7l7 4.5L22 7v11a2 2 0 0 1-2 2H8V7Z" />
        <path fill="#0078D4" d="M8 11.5L15 16l7-4.5V18a2 2 0 0 1-2 2H8v-8.5Z" />
        <rect x="2" y="6" width="11" height="12" rx="2" fill="#0364B8" />
        <circle cx="7.5" cy="12" r="3.1" fill="none" stroke="#fff" strokeWidth="1.7" />
      </svg>
    ),
  },
  google_calendar: {
    category: "mail_calendar",
    name: { "zh-CN": "Google 日历", "en-US": "Google Calendar", "ja-JP": "Google カレンダー" },
    summary: {
      "zh-CN": "同步会议日程与改期/取消变更，会前自动准备 30 秒简报",
      "en-US": "Sync invites and schedule changes to trigger pre-meeting briefs",
      "ja-JP": "予定と変更を同期し、会議前の30秒ブリーフを自動準備",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#4285F4" d="M17.5 3h-11A3.5 3.5 0 0 0 3 6.5v11h4.5v-10h10V3Z" />
        <path fill="#1967D2" d="M17.5 3v4.5H21V6.5A3.5 3.5 0 0 0 17.5 3Z" />
        <path fill="#FBBC04" d="M17.5 7.5H21v10h-3.5v-10Z" />
        <path fill="#34A853" d="M7.5 17.5h10V21h-10v-3.5Z" />
        <path fill="#188038" d="M3 17.5h4.5V21H6.5A3.5 3.5 0 0 1 3 17.5Z" />
        <path fill="#EA4335" d="M17.5 21v-3.5H21L17.5 21Z" />
        <text x="12.2" y="15.1" textAnchor="middle" fontSize="7.5" fontWeight="700" fill="#4285F4" fontFamily="system-ui, sans-serif">31</text>
      </svg>
    ),
  },
  microsoft_calendar: {
    category: "mail_calendar",
    name: { "zh-CN": "Outlook 日历", "en-US": "Outlook Calendar", "ja-JP": "Outlook カレンダー" },
    summary: {
      "zh-CN": "关联 Microsoft 365 日程，自动匹配参会人与录音记录",
      "en-US": "Connect Microsoft 365 calendars to match attendees and recordings",
      "ja-JP": "Microsoft 365の予定と録音・参加者を自動紐付け",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <rect x="3" y="4" width="18" height="17" rx="2.5" fill="#0078D4" />
        <rect x="3" y="9" width="18" height="12" rx="2" fill="#28A8EA" />
        <rect x="6" y="12" width="3" height="2.5" rx="0.5" fill="#fff" />
        <rect x="10.5" y="12" width="3" height="2.5" rx="0.5" fill="#fff" />
        <rect x="15" y="12" width="3" height="2.5" rx="0.5" fill="#fff" />
        <rect x="6" y="16" width="3" height="2.5" rx="0.5" fill="#fff" />
        <rect x="10.5" y="16" width="3" height="2.5" rx="0.5" fill="#fff" />
      </svg>
    ),
  },
  feishu: {
    category: "messaging",
    name: { "zh-CN": "飞书", "en-US": "Feishu / Lark", "ja-JP": "Feishu / Lark" },
    summary: {
      "zh-CN": "接入飞书消息、审批与文档动态，一键转成个人推进待办",
      "en-US": "Stream Feishu messages, approvals, and docs into actionable tasks",
      "ja-JP": "Feishuのメッセージ・承認・ドキュメントをタスクへ連携",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#00D6B9" d="M3.5 6.2 12.2 12l8.3-6.4L14.8 18 11 20.2 3.5 14.5V6.2Z" />
        <path fill="#3370FF" d="M12.2 12 20.5 5.6 14.8 18 11 20.2l1.2-8.2Z" />
        <path fill="#1456F0" d="M3.5 14.5 12.2 12 11 20.2 3.5 14.5Z" />
      </svg>
    ),
  },
  lark: {
    category: "messaging",
    name: { "zh-CN": "Lark", "en-US": "Lark", "ja-JP": "Lark" },
    summary: {
      "zh-CN": "同步 Lark 团队消息、日程与知识库，跨语种协同跟进",
      "en-US": "Connect Lark chats, calendar, and docs across global teams",
      "ja-JP": "Larkのチャット・予定・ドキュメントをリアルタイム連携",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#00D6B9" d="M3.5 6.2 12.2 12l8.3-6.4L14.8 18 11 20.2 3.5 14.5V6.2Z" />
        <path fill="#3370FF" d="M12.2 12 20.5 5.6 14.8 18 11 20.2l1.2-8.2Z" />
      </svg>
    ),
  },
  slack: {
    category: "messaging",
    name: { "zh-CN": "Slack", "en-US": "Slack", "ja-JP": "Slack" },
    summary: {
      "zh-CN": "捕捉 @提及、频道决策与阻塞提醒，自动汇总到今日推进台",
      "en-US": "Capture @mentions, channel decisions, and blockers in real time",
      "ja-JP": "メンション・決定事項・ブロッカーをリアルタイム集約",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#E01E5A" d="M6 15a2 2 0 1 1-2-2h2v2Zm1 0a2 2 0 1 1 4 0v5a2 2 0 1 1-4 0v-5Z" />
        <path fill="#36C5F0" d="M9 6a2 2 0 1 1 2-2v2H9Zm0 1a2 2 0 1 1 0 4H4a2 2 0 1 1 0-4h5Z" />
        <path fill="#2EB67D" d="M18 9a2 2 0 1 1 2 2h-2V9Zm-1 0a2 2 0 1 1-4 0V4a2 2 0 1 1 4 0v5Z" />
        <path fill="#ECB22E" d="M15 18a2 2 0 1 1-2 2v-2h2Zm0-1a2 2 0 1 1 0-4h5a2 2 0 1 1 0 4h-5Z" />
      </svg>
    ),
  },
  dingtalk: {
    category: "messaging",
    name: { "zh-CN": "钉钉", "en-US": "DingTalk", "ja-JP": "DingTalk" },
    summary: {
      "zh-CN": "接入钉钉待办、群聊与审批提醒，统一归集到个人推进",
      "en-US": "Sync DingTalk approvals, chats, and action items",
      "ja-JP": "DingTalkの承認・チャット・タスクを一元管理",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <circle cx="12" cy="12" r="10" fill="#0089FF" />
        <path fill="#fff" d="M17.2 8.7c-.4-.3-2.5-.9-4.5-1.4-2-.5-4.3-1.4-5.4-1.8-.3-.1-.5.2-.3.5.7 1.3 2.5 3.1 4.1 3.7-1.2-.1-2.8-.5-3.6-.7-.3-.1-.4.3-.2.5.9 1.1 2.5 2 4.1 2.2l-1.1 2.3h2.1l-.9 3.6 4.7-5.6h-2.2l1.6-2.2c.8-.3 2-.8 1.6-1.1Z" />
      </svg>
    ),
  },
  wecom: {
    category: "messaging",
    name: { "zh-CN": "企业微信", "en-US": "WeCom", "ja-JP": "WeCom" },
    summary: {
      "zh-CN": "连接企业微信客户群与审批流，重要客户承诺不遗漏",
      "en-US": "Connect WeCom customer threads and internal approvals",
      "ja-JP": "WeComの顧客スレッドと社内承認フローを連携",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#2B7BD6" d="M10.5 4C6.4 4 3 6.8 3 10.3c0 2 1.1 3.8 2.8 4.9L5 18l3-1.5c.8.2 1.6.3 2.5.3 4.1 0 7.5-2.8 7.5-6.3S14.6 4 10.5 4Z" />
        <path fill="#48B338" d="M15.8 10.5c-3.1 0-5.7 2.1-5.7 4.7 0 2.6 2.6 4.7 5.7 4.7.7 0 1.4-.1 2-.3l2.2 1.1-.6-2c1.2-.9 2-2.1 2-3.5 0-2.6-2.5-4.7-5.6-4.7Z" />
      </svg>
    ),
  },
  notion: {
    category: "docs",
    name: { "zh-CN": "Notion", "en-US": "Notion", "ja-JP": "Notion" },
    summary: {
      "zh-CN": "将录音摘要一键归档至 Notion，并在 Ask AI 中直接检索笔记",
      "en-US": "Archive recording notes to Notion and query workspace pages in Ask AI",
      "ja-JP": "議事録をNotionへ保存し、Ask AIからページを検索",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#111827" d="M4.5 4.2 16 3.3c.9-.1 1.2.1 1.8.5l2.5 1.8c.4.3.5.5.5.9v13.2c0 .8-.3 1.3-1.3 1.4l-13.1.8c-.8.1-1.2-.1-1.6-.6L2.9 18.8c-.4-.5-.5-.9-.5-1.5V5.6c0-.8.3-1.3 1.3-1.4h.8Zm1.9 2.4c.1.4.4.5.9.5l11.6-.7c.5 0 .7-.2.7-.6 0-.2-.1-.3-.4-.5l-2-1.4c-.3-.2-.6-.3-1.1-.2L5.6 4.5c-.4 0-.6.2-.6.5 0 .2.1.4.4.6l1 1Zm.9 13.6c-.4 0-.7-.2-.7-.7V8.4c0-.5.2-.7.7-.8l11.6-.7c.5 0 .7.2.7.7v11.1c0 .5-.2.8-.7.8l-11.6.7Zm9.5-10.3-1.5.1v6.2l-3.9-6-1.8.1v8.2l1.5-.1v-5.7l3.7 5.5 2-.1v-8.1Z" />
      </svg>
    ),
  },
  google_drive: {
    category: "docs",
    name: { "zh-CN": "Google 云端硬盘", "en-US": "Google Drive", "ja-JP": "Google ドライブ" },
    summary: {
      "zh-CN": "直接读取和检索报价单、合同与方案文档，辅助录音问答",
      "en-US": "Search proposals, contracts, and spreadsheets directly in Ask AI",
      "ja-JP": "見積書・契約書・資料をAsk AIから直接検索・参照",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#0066DA" d="M8.5 3.5 2.5 14l3.2 5.5 6-10.5L8.5 3.5Z" />
        <path fill="#FFBA00" d="M15.5 3.5h-7l6 10.5h7l-6-10.5Z" />
        <path fill="#00AC47" d="M21.5 14h-12l-3.8 5.5h12.6L21.5 14Z" />
      </svg>
    ),
  },
  confluence: {
    category: "docs",
    name: { "zh-CN": "Confluence", "en-US": "Confluence", "ja-JP": "Confluence" },
    summary: {
      "zh-CN": "检索团队 Wiki 与技术规格，让回答严格对齐最新文档",
      "en-US": "Ground answers in your team wiki and technical specs",
      "ja-JP": "チームWikiや仕様書を参照し、正確な回答を生成",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#2684FF" d="M3.4 16.5c-.3.5-.1 1.1.4 1.4l4.1 2.5c.5.3 1.1.1 1.4-.4 1.5-2.5 3.2-2.2 6.4-.7l4 1.9c.5.2 1.1 0 1.4-.5l1.8-3.9c.2-.5 0-1.1-.5-1.4l-4.2-2c-5.4-2.5-10.5-2.3-14.8 3.1Z" />
        <path fill="#0052CC" d="M20.6 7.5c.3-.5.1-1.1-.4-1.4l-4.1-2.5c-.5-.3-1.1-.1-1.4.4-1.5 2.5-3.2 2.2-6.4.7l-4-1.9c-.5-.2-1.1 0-1.4.5L1.1 7.2c-.2.5 0 1.1.5 1.4l4.2 2c5.4 2.5 10.5 2.3 14.8-3.1Z" />
      </svg>
    ),
  },
  linear: {
    category: "tasks_dev",
    name: { "zh-CN": "Linear", "en-US": "Linear", "ja-JP": "Linear" },
    summary: {
      "zh-CN": "同步研发 Issue 进度与阻塞状态，录音待办一键建单",
      "en-US": "Sync engineering issues and create tickets from recording tasks",
      "ja-JP": "開発Issueの進捗を同期し、会議アクションから起票",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <circle cx="12" cy="12" r="9.5" fill="#5E6AD2" />
        <path stroke="#fff" strokeWidth="1.6" strokeLinecap="round" d="M5.5 13.5 10.5 18.5M4.8 10.5 13.5 19.2M6.2 8 16 17.8" />
      </svg>
    ),
  },
  github: {
    category: "tasks_dev",
    name: { "zh-CN": "GitHub", "en-US": "GitHub", "ja-JP": "GitHub" },
    summary: {
      "zh-CN": "追踪 PR 评审、Issue 进展与发布阻塞，自动汇总工作进展",
      "en-US": "Track pull requests, reviews, and release blockers automatically",
      "ja-JP": "PRレビュー・Issue進捗・リリース障害を自動追跡",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#181717" fillRule="evenodd" clipRule="evenodd" d="M12 2C6.48 2 2 6.58 2 12.23c0 4.52 2.87 8.35 6.84 9.7.5.1.68-.22.68-.49 0-.24-.01-1.04-.01-1.88-2.78.62-3.37-1.21-3.37-1.21-.45-1.18-1.11-1.5-1.11-1.5-.91-.64.07-.62.07-.62 1 .07 1.53 1.05 1.53 1.05.9 1.57 2.35 1.12 2.92.85.09-.66.35-1.12.63-1.37-2.22-.26-4.56-1.14-4.56-5.06 0-1.12.39-2.03 1.03-2.75-.1-.26-.45-1.3.1-2.71 0 0 .84-.27 2.75 1.05A9.38 9.38 0 0 1 12 6.84c.85 0 1.7.12 2.5.35 1.91-1.32 2.75-1.05 2.75-1.05.55 1.41.2 2.45.1 2.71.64.72 1.03 1.63 1.03 2.75 0 3.93-2.34 4.8-4.57 5.05.36.32.68.94.68 1.9 0 1.37-.01 2.48-.01 2.82 0 .27.18.59.69.49A10.23 10.23 0 0 0 22 12.23C22 6.58 17.52 2 12 2Z" />
      </svg>
    ),
  },
  jira: {
    category: "tasks_dev",
    name: { "zh-CN": "Jira", "en-US": "Jira", "ja-JP": "Jira" },
    summary: {
      "zh-CN": "关联 Sprint 任务与缺陷单，会后直接同步状态更新",
      "en-US": "Link sprint tickets and sync status updates after meetings",
      "ja-JP": "スプリント課題と連携し、会議後のステータスを更新",
    },
    bg: "bg-white",
    fg: "text-foreground",
    border: "border-border/80 shadow-xs",
    mark: (
      <svg viewBox="0 0 24 24" className="size-6" aria-hidden="true">
        <path fill="#2684FF" d="M21.2 3.5H12a4.2 4.2 0 0 0 4.2 4.2h1.7v1.7a4.2 4.2 0 0 0 4.2 4.2V4.4c0-.5-.4-.9-.9-.9Z" />
        <path fill="#0052CC" d="M16.6 8.1H7.4a4.2 4.2 0 0 0 4.2 4.2h1.7V14a4.2 4.2 0 0 0 4.2 4.2V9c0-.5-.4-.9-.9-.9Z" />
        <path fill="#2684FF" d="M12 12.7H2.8A4.2 4.2 0 0 0 7 16.9h1.7v1.7a4.2 4.2 0 0 0 4.2 4.2v-9.2c0-.5-.4-.9-.9-.9Z" />
      </svg>
    ),
  },
  hubspot: {
    category: "crm_biz",
    name: { "zh-CN": "HubSpot CRM", "en-US": "HubSpot", "ja-JP": "HubSpot" },
    summary: {
      "zh-CN": "同步客户商机与跟进阶段，结合人物档案生成客户拜访简报",
      "en-US": "Sync deals and contacts to enrich pre-meeting customer briefs",
      "ja-JP": "商談と顧客情報を同期し、商談前ブリーフを強化",
    },
    bg: "bg-orange-500/12",
    fg: "text-orange-700",
    border: "border-orange-500/25",
    mark: monogram("HS"),
  },
  salesforce: {
    category: "crm_biz",
    name: { "zh-CN": "Salesforce", "en-US": "Salesforce", "ja-JP": "Salesforce" },
    summary: {
      "zh-CN": "关联企业级客户档案、商机与承诺履约记录",
      "en-US": "Connect enterprise accounts, opportunities, and follow-ups",
      "ja-JP": "エンタープライズ顧客・商談・約束事項を連携",
    },
    bg: "bg-sky-500/12",
    fg: "text-sky-700",
    border: "border-sky-500/25",
    mark: monogram("SF"),
  },
  stripe: {
    category: "crm_biz",
    name: { "zh-CN": "Stripe", "en-US": "Stripe", "ja-JP": "Stripe" },
    summary: {
      "zh-CN": "追踪客户付款、订阅续费与账单异常事件",
      "en-US": "Monitor customer invoices, renewals, and payment events",
      "ja-JP": "請求・更新・決済イベントをリアルタイム監視",
    },
    bg: "bg-indigo-500/12",
    fg: "text-indigo-700",
    border: "border-indigo-500/25",
    mark: <Wallet className="size-5" strokeWidth={2} />,
  },
  webhook: {
    category: "tasks_dev",
    name: { "zh-CN": "通用 Webhook / 外部 Agent", "en-US": "Webhook & External Agents", "ja-JP": "Webhook・外部エージェント" },
    summary: {
      "zh-CN": "接收自研系统与外部 Agent 的实时事件推送，零轮询入流",
      "en-US": "Receive real-time events from custom systems and external agents",
      "ja-JP": "自社システムや外部エージェントからのイベントを即時受信",
    },
    bg: "bg-emerald-600/10",
    fg: "text-emerald-700",
    border: "border-emerald-600/20",
    mark: <Webhook className="size-5" strokeWidth={2} />,
  },
}

export const FEATURED_PLUGIN_KEYS = [
  "gmail",
  "google_calendar",
  "outlook",
  "feishu",
  "slack",
  "notion",
  "linear",
  "github",
  "jira",
  "google_drive",
  "hubspot",
  "salesforce",
  "dingtalk",
  "wecom",
  "stripe",
]

export function resolvePluginVisual(key: string, fallbackName: string, capabilities: string[] = []): PluginVisualMeta {
  const norm = key.toLowerCase().replace(/[^a-z0-9]+/g, "_")
  if (PLUGIN_META[norm]) return PLUGIN_META[norm]
  // Partial match (e.g. "google_gmail" -> "gmail", "microsoft_outlook" -> "outlook")
  for (const [knownKey, meta] of Object.entries(PLUGIN_META)) {
    if (norm.includes(knownKey)) return meta
  }

  const caps = capabilities.join(" ").toLowerCase()
  let category: Exclude<PluginCategory, "all"> = "crm_biz"
  let mark: ReactNode = <Globe className="size-5" strokeWidth={1.9} />
  let bg = "bg-slate-500/10"
  let fg = "text-slate-700"
  let border = "border-slate-500/20"

  if (norm.includes("mail") || norm.includes("cal") || caps.includes("mail") || caps.includes("calendar")) {
    category = "mail_calendar"
    mark = norm.includes("cal") ? <Calendar className="size-5" strokeWidth={2} /> : <Mail className="size-5" strokeWidth={2} />
    bg = "bg-blue-500/10"; fg = "text-blue-700"; border = "border-blue-500/20"
  } else if (norm.includes("chat") || norm.includes("msg") || norm.includes("teams") || norm.includes("discord") || norm.includes("telegram") || norm.includes("whatsapp")) {
    category = "messaging"
    mark = <MessageSquare className="size-5" strokeWidth={2} />
    bg = "bg-teal-500/10"; fg = "text-teal-700"; border = "border-teal-500/20"
  } else if (norm.includes("doc") || norm.includes("drive") || norm.includes("wiki") || norm.includes("box") || norm.includes("note")) {
    category = "docs"
    mark = <FileText className="size-5" strokeWidth={2} />
    bg = "bg-amber-500/10"; fg = "text-amber-700"; border = "border-amber-500/20"
  } else if (norm.includes("git") || norm.includes("issue") || norm.includes("task") || norm.includes("asana") || norm.includes("trello") || norm.includes("sql") || norm.includes("db")) {
    category = "tasks_dev"
    mark = norm.includes("db") || norm.includes("sql") ? <Database className="size-5" strokeWidth={2} /> : <Kanban className="size-5" strokeWidth={2} />
    bg = "bg-violet-500/10"; fg = "text-violet-700"; border = "border-violet-500/20"
  } else {
    const letters = (fallbackName || key).replace(/[^A-Za-z0-9\u4e00-\u9fa5]/g, "").slice(0, 2).toUpperCase() || "PL"
    mark = monogram(letters)
  }

  return {
    category,
    name: { "zh-CN": fallbackName || key, "en-US": fallbackName || key, "ja-JP": fallbackName || key },
    summary: {
      "zh-CN": "接入后可由 Ask AI 自动按需调用并同步关键业务动态",
      "en-US": "Connect to sync key updates and unlock on-demand Ask AI actions",
      "ja-JP": "接続すると重要イベントを同期し、Ask AIから自動利用可能になります",
    },
    bg,
    fg,
    border,
    mark,
  }
}

export function customPluginIcon(): ReactNode {
  return (
    <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl border border-primary/20 bg-primary/10 text-primary">
      <Sparkles className="size-5" strokeWidth={1.9} />
    </span>
  )
}

export function defaultPluginIcon(): ReactNode {
  return (
    <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl border border-border bg-secondary text-muted-foreground">
      <Plug className="size-5" strokeWidth={1.9} />
    </span>
  )
}

export const PLUGIN_HUB_COPY: Record<AppLocale, {
  pageTitle: string
  pageSubtitle: string
  signalsTitle: string
  signalsSubtitle: string
  eventBannerTitle: string
  eventBannerDesc: string
  syncActiveBtn: string
  syncedMsg: (count: number) => string
  connectedSection: (count: number) => string
  connectedHint: string
  addCustomBtn: string
  refreshBtn: string
  emptyConnectedTitle: string
  emptyConnectedDesc: string
  catalogTitle: string
  searchPlaceholder: string
  showAllBtn: (total: number) => string
  showFeaturedBtn: string
  categories: Record<PluginCategory, string>
  connectBtn: string
  connectingBtn: string
  connectedBadge: string
  testBtn: string
  disconnectBtn: string
  enableBtn: string
  pauseBtn: string
  toolsLabel: (enabled: number, total: number) => string
  customModalTitle: string
  customModalDesc: string
  customUrlLabel: string
  customUrlPlaceholder: string
  customNameLabel: string
  customNamePlaceholder: string
  customTokenLabel: string
  customTokenPlaceholder: string
  customSubmitBtn: string
  connectModalTitle: (name: string) => string
  connectModalDesc: string
  authTokenLabel: string
  authTokenPlaceholder: string
  advancedToggle: string
  cancelBtn: string
  confirmConnectBtn: string
  retryBtn: string
  loadError: string
  installError: string
  customUrlRequired: string
  statusConnected: string
  statusPaused: string
  testPassed: string
  testFailed: string
  testing: string
  noMatches: string
}> = {
  "zh-CN": {
    pageTitle: "插件与集成中心",
    pageSubtitle: "一键连接常用办公工具与自定义服务，Ask AI 自动按需调用，外部事件实时推送",
    signalsTitle: "实时消息流",
    signalsSubtitle: "外部 Agent 上报 · 邮件与会邀实时动态",
    eventBannerTitle: "事件驱动同步（零轮询 · 实时入流）",
    eventBannerDesc: "已连接服务的邮件、会邀与消息变更自动推送到动态流，离线用户零后台开销。",
    syncActiveBtn: "立即同步",
    syncedMsg: (n) => `事件驱动运行中（0 个后台定时器）· 已按需刷新 ${n} 个活跃源`,
    connectedSection: (n) => `已启用插件（${n}）`,
    connectedHint: "Ask AI 自动按需发现并调用，不占用多余上下文",
    addCustomBtn: "添加自定义插件",
    refreshBtn: "刷新",
    emptyConnectedTitle: "还没有连接任何办公工具",
    emptyConnectedDesc: "从下方选择 Gmail、日历、飞书、Slack、Notion 等一键接入，或添加你自己的自定义服务。",
    catalogTitle: "发现集成",
    searchPlaceholder: "搜索邮箱、日历、飞书、Slack、Notion、Linear…",
    showAllBtn: (n) => `展开全部 ${n} 款集成`,
    showFeaturedBtn: "仅看精选",
    categories: {
      all: "全部",
      mail_calendar: "邮件与日历",
      messaging: "即时通讯",
      docs: "文档与知识库",
      tasks_dev: "项目与研发",
      crm_biz: "客户与商业",
    },
    connectBtn: "一键接入",
    connectingBtn: "连接中…",
    connectedBadge: "已接入",
    testBtn: "测试连接",
    disconnectBtn: "断开",
    enableBtn: "启用",
    pauseBtn: "暂停",
    toolsLabel: (e, t) => `${e}/${t} 项能力已开启`,
    customModalTitle: "添加自定义插件",
    customModalDesc: "粘贴任意远程工具服务地址（自动完成能力发现与安全授权，无需手动配置协议）。",
    customUrlLabel: "服务地址",
    customUrlPlaceholder: "https://mcp.example.com/sse 或你的工具网关地址",
    customNameLabel: "显示名称（可选）",
    customNamePlaceholder: "例如：公司内部知识库、CRM 助手",
    customTokenLabel: "访问凭证 / API Key（可选）",
    customTokenPlaceholder: "如需鉴权请填写，安全加密托管",
    customSubmitBtn: "验证并接入",
    connectModalTitle: (name) => `接入 ${name}`,
    connectModalDesc: "授权后 Praxis 将自动接收相关更新，并在 Ask AI 需要时安全调用。",
    authTokenLabel: "访问凭证 / Token",
    authTokenPlaceholder: "粘贴对应平台的 Token 或密钥（安全加密存储）",
    advancedToggle: "高级配置（实例标识 / 附加参数）",
    cancelBtn: "取消",
    confirmConnectBtn: "确认接入",
    retryBtn: "重试",
    loadError: "暂时无法加载插件列表。",
    installError: "接入失败，请检查配置后重试。",
    customUrlRequired: "请先输入有效的 HTTPS 服务地址",
    statusConnected: "已连接",
    statusPaused: "已暂停",
    testPassed: "连接正常",
    testFailed: "连接异常",
    testing: "检测中…",
    noMatches: "没有找到匹配的插件，可以试试「添加自定义插件」。",
  },
  "en-US": {
    pageTitle: "Integrations & Plugins",
    pageSubtitle: "Connect your everyday work apps or custom tools in one click — Ask AI discovers them automatically",
    signalsTitle: "Live Signal Stream",
    signalsSubtitle: "Real-time updates from external agents, mail, and calendars",
    eventBannerTitle: "Event-Driven Sync (Zero Polling)",
    eventBannerDesc: "Changes from connected mail, calendar, and chat apps push directly into your stream with zero idle overhead.",
    syncActiveBtn: "Sync Now",
    syncedMsg: (n) => `Event-driven active (0 timers) · Refreshed ${n} active sources`,
    connectedSection: (n) => `Connected (${n})`,
    connectedHint: "Auto-discovered on demand by Ask AI without bloating context",
    addCustomBtn: "Add Custom Plugin",
    refreshBtn: "Refresh",
    emptyConnectedTitle: "No apps connected yet",
    emptyConnectedDesc: "Pick Gmail, Calendar, Slack, Notion, or Linear below to connect in one click, or add a custom endpoint.",
    catalogTitle: "Explore Integrations",
    searchPlaceholder: "Search Gmail, Calendar, Slack, Notion, Linear…",
    showAllBtn: (n) => `Show all ${n} integrations`,
    showFeaturedBtn: "Featured only",
    categories: {
      all: "All",
      mail_calendar: "Mail & Calendar",
      messaging: "Messaging",
      docs: "Docs & Wiki",
      tasks_dev: "Tasks & Dev",
      crm_biz: "CRM & Business",
    },
    connectBtn: "Connect",
    connectingBtn: "Connecting…",
    connectedBadge: "Connected",
    testBtn: "Test",
    disconnectBtn: "Disconnect",
    enableBtn: "Enable",
    pauseBtn: "Pause",
    toolsLabel: (e, t) => `${e}/${t} capabilities active`,
    customModalTitle: "Add Custom Plugin",
    customModalDesc: "Paste any remote tool URL — Praxis automatically discovers its capabilities with zero manual setup.",
    customUrlLabel: "Endpoint URL",
    customUrlPlaceholder: "https://tools.example.com/mcp",
    customNameLabel: "Display Name (optional)",
    customNamePlaceholder: "e.g., Internal Wiki, Custom CRM",
    customTokenLabel: "Access Token / API Key (optional)",
    customTokenPlaceholder: "Encrypted at rest if required",
    customSubmitBtn: "Verify & Connect",
    connectModalTitle: (name) => `Connect ${name}`,
    connectModalDesc: "Once connected, Praxis streams key updates and lets Ask AI use it safely on demand.",
    authTokenLabel: "Access Token / API Key",
    authTokenPlaceholder: "Paste your token (encrypted at rest)",
    advancedToggle: "Advanced options (instance key / extra fields)",
    cancelBtn: "Cancel",
    confirmConnectBtn: "Connect Now",
    retryBtn: "Retry",
    loadError: "Unable to load integrations right now.",
    installError: "Connection failed. Please verify your settings.",
    customUrlRequired: "Please enter a valid HTTPS endpoint URL.",
    statusConnected: "Connected",
    statusPaused: "Paused",
    testPassed: "Healthy",
    testFailed: "Connection failed",
    testing: "Testing…",
    noMatches: "No matching integrations found. Try Add Custom Plugin.",
  },
  "ja-JP": {
    pageTitle: "プラグイン・連携センター",
    pageSubtitle: "普段使う業務アプリやカスタムツールをワンクリック連携。Ask AIが必要な時に自動活用します",
    signalsTitle: "リアルタイムメッセージ",
    signalsSubtitle: "外部エージェント・メール・予定のリアルタイム更新",
    eventBannerTitle: "イベント駆動同期（ポーリング不要）",
    eventBannerDesc: "メール・カレンダー・チャットの変更をWebhook経由で即時反映。待機中の無駄な負荷はありません。",
    syncActiveBtn: "今すぐ同期",
    syncedMsg: (n) => `イベント駆動稼働中（タイマー0件）・アクティブな連携先 ${n} 件を更新`,
    connectedSection: (n) => `接続済みプラグイン（${n}）`,
    connectedHint: "Ask AIが必要に応じて自動検出し、コンテキストを圧迫しません",
    addCustomBtn: "カスタムプラグイン追加",
    refreshBtn: "更新",
    emptyConnectedTitle: "まだアプリが接続されていません",
    emptyConnectedDesc: "下からGmail・カレンダー・Slack・Notionなどをワンクリック接続するか、カスタム連携を追加してください。",
    catalogTitle: "連携アプリを探す",
    searchPlaceholder: "Gmail、カレンダー、Slack、Notion、Linear を検索…",
    showAllBtn: (n) => `全 ${n} 件を表示`,
    showFeaturedBtn: "おすすめのみ",
    categories: {
      all: "すべて",
      mail_calendar: "メール・予定",
      messaging: "チャット",
      docs: "ドキュメント",
      tasks_dev: "タスク・開発",
      crm_biz: "CRM・ビジネス",
    },
    connectBtn: "接続する",
    connectingBtn: "接続中…",
    connectedBadge: "接続済み",
    testBtn: "接続テスト",
    disconnectBtn: "解除",
    enableBtn: "有効化",
    pauseBtn: "一時停止",
    toolsLabel: (e, t) => `${e}/${t} 機能が有効`,
    customModalTitle: "カスタムプラグインを追加",
    customModalDesc: "リモートツールのURLを貼り付けるだけで、機能を自動検出して安全に接続します。",
    customUrlLabel: "サービスURL",
    customUrlPlaceholder: "https://tools.example.com/mcp",
    customNameLabel: "表示名（任意）",
    customNamePlaceholder: "例：社内ナレッジベース、自社CRM",
    customTokenLabel: "アクセストークン / APIキー（任意）",
    customTokenPlaceholder: "認証が必要な場合に入力（暗号化保存）",
    customSubmitBtn: "検証して接続",
    connectModalTitle: (name) => `${name} を接続`,
    connectModalDesc: "接続すると重要な更新を自動取り込みし、Ask AIから安全に利用できるようになります。",
    authTokenLabel: "アクセストークン / APIキー",
    authTokenPlaceholder: "トークンを貼り付け（暗号化保存）",
    advancedToggle: "詳細設定（インスタンス識別子・追加項目）",
    cancelBtn: "キャンセル",
    confirmConnectBtn: "接続を確定",
    retryBtn: "再試行",
    loadError: "プラグイン一覧を読み込めませんでした。",
    installError: "接続に失敗しました。設定を確認して再試行してください。",
    customUrlRequired: "有効なHTTPSのURLを入力してください。",
    statusConnected: "接続中",
    statusPaused: "一時停止",
    testPassed: "接続正常",
    testFailed: "接続エラー",
    testing: "確認中…",
    noMatches: "一致するプラグインが見つかりません。「カスタムプラグイン追加」をお試しください。",
  },
}
