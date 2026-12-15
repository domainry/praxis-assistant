import { useCallback, useEffect, useState, type FormEvent } from "react"
import { ArrowRight, Bot, CheckSquare, Inbox, Play, RefreshCw, Search, Send, Sparkles } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { formatDuration } from "@/lib/time"
import { formatLocalDateTime, translate, type Locale } from "@/work-i18n"
import { projectClient, type AssistantAskResponse, type ContextEntryItem, type TodoRecordItem } from "@/work-client"

const QUICK_ASK_PROMPTS_ZH = [
  "我有哪些待办被阻塞了？",
  "最近承诺过谁什么事？",
  "客户报价或价格底线是多少？",
]
const QUICK_ASK_PROMPTS_EN = [
  "Which todos are currently blocked?",
  "What commitments did I make recently?",
  "What pricing terms were discussed?",
]

export function WorkHubPage({
  locale,
  onNavigate,
  onOpenRecording,
}: {
  locale: Locale
  onNavigate: (route: "todos" | "context" | "sources" | "notifications" | "automations") => void
  onOpenRecording?: (recordingID: string, startMS?: number) => void
}) {
  const isZh = locale === "zh-CN"
  const [todos, setTodos] = useState<TodoRecordItem[]>([])
  const [contexts, setContexts] = useState<ContextEntryItem[]>([])
  const [todoTotal, setTodoTotal] = useState(0)
  const [contextTotal, setContextTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [question, setQuestion] = useState("")
  const [asking, setAsking] = useState(false)
  const [askError, setAskError] = useState("")
  const [askHistory, setAskHistory] = useState<AssistantAskResponse[]>([])

  async function submitQuestion(rawQuestion: string) {
    const trimmed = rawQuestion.trim()
    if (!trimmed || asking) return
    setAsking(true)
    setAskError("")
    try {
      const response = await projectClient.askAssistant({ question: trimmed })
      setAskHistory((prev) => [response, ...prev].slice(0, 8))
      setQuestion("")
    } catch (cause) {
      setAskError(cause instanceof Error ? cause.message : (isZh ? "追问失败，请稍后重试" : "Failed to ask assistant"))
    } finally {
      setAsking(false)
    }
  }

  function onAskSubmit(event: FormEvent) {
    event.preventDefault()
    void submitQuestion(question)
  }

  const loadOverview = useCallback(async () => {
    setLoading(true)
    setError("")
    try {
      const [todoPage, contextPage] = await Promise.all([
        projectClient.listTodos({ limit: 6, offset: 0 }),
        projectClient.listContexts({ status: "active", limit: 6, offset: 0 }),
      ])
      setTodos(todoPage.items)
      setTodoTotal(todoPage.total)
      setContexts(contextPage.items)
      setContextTotal(contextPage.total)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : (isZh ? "加载工作台失败" : "Failed to load workspace"))
    } finally {
      setLoading(false)
    }
  }, [isZh])

  useEffect(() => {
    void loadOverview()
  }, [loadOverview])

  return (
    <div className="grid gap-6">
      <div className="library-header">
        <div>
          <h2>{isZh ? "Ask AI 工作台" : "Ask AI Workbench"}</h2>
          <span>{isZh ? "跨录音 · 记忆 · 待办" : "Recordings · Memories · Todos"}</span>
        </div>
      </div>
      <section className="overflow-hidden rounded-[16px] border border-primary/20 bg-card shadow-[0_8px_24px_rgba(36,87,214,0.06)]" aria-label="跨录音 Ask AI 追问">
        <div className="border-b border-border bg-primary/[0.03] px-6 py-4">
          <div className="flex items-center gap-2">
            <Search className="size-4 text-primary" aria-hidden="true" />
            <h3 className="text-sm font-semibold text-foreground">
              {isZh ? "跨录音 Ask AI 追问（带原声时间戳引用）" : "Cross-Recording Ask AI (with Audio Timestamp Citations)"}
            </h3>
          </div>
          <form className="mt-3 flex flex-wrap items-center gap-2" onSubmit={onAskSubmit}>
            <Input
              className="h-10 min-w-[220px] flex-1 rounded-[10px]"
              placeholder={isZh ? "问任何事：例如“上个月和日本客户谈的价格底线是多少？”" : "Ask across all recordings, person memories, and todos…"}
              value={question}
              disabled={asking}
              onChange={(event) => setQuestion(event.target.value)}
            />
            <Button type="submit" disabled={asking || !question.trim()} className="h-10 gap-1.5 rounded-[10px] px-5">
              <Send className="size-3.5" aria-hidden="true" />
              <span>{asking ? (isZh ? "检索中…" : "Searching…") : (isZh ? "追问" : "Ask")}</span>
            </Button>
          </form>
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            {(isZh ? QUICK_ASK_PROMPTS_ZH : QUICK_ASK_PROMPTS_EN).map((prompt) => (
              <button
                key={prompt}
                type="button"
                className="prompt-suggestion"
                disabled={asking}
                onClick={() => void submitQuestion(prompt)}
              >
                {prompt}
              </button>
            ))}
          </div>
          {askError && <p className="mt-2 text-xs text-destructive" role="alert">{askError}</p>}
        </div>

        {askHistory.length > 0 && (
          <div className="divide-y divide-border px-6 py-2">
            {askHistory.map((item, idx) => (
              <article key={`${item.question}-${idx}`} className="grid gap-3 py-4">
                <p className="text-sm font-semibold text-foreground">Q: {item.question}</p>
                <p className="whitespace-pre-line text-sm leading-6 text-foreground/90">{item.answer}</p>
                {item.citations.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    {item.citations.slice(0, 6).map((cite) => {
                      const canJump = Boolean(cite.recording_id && onOpenRecording)
                      return (
                        <button
                          key={`${cite.kind}-${cite.id}`}
                          type="button"
                          disabled={!canJump}
                          onClick={() => { if (cite.recording_id && onOpenRecording) onOpenRecording(cite.recording_id, cite.start_ms) }}
                          className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-secondary/60 px-2.5 py-1.5 text-left text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5 disabled:cursor-default disabled:opacity-80"
                        >
                          {cite.start_ms && cite.start_ms > 0 ? (
                            <span className="inline-flex items-center gap-1 font-mono font-semibold text-primary">
                              <Play className="size-3" aria-hidden="true" />
                              {formatDuration(cite.start_ms, true)}
                            </span>
                          ) : null}
                          <span className="max-w-[200px] truncate font-medium">{cite.title}</span>
                          {cite.excerpt && <span className="max-w-[220px] truncate text-muted-foreground">· {cite.excerpt}</span>}
                        </button>
                      )
                    })}
                  </div>
                )}
              </article>
            ))}
          </div>
        )}
      </section>

      <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_8px_24px_rgba(23,25,28,0.04)]">
        <div className="flex flex-wrap items-center justify-between gap-4 border-b border-border px-6 py-5">
          <div className="flex items-start gap-3.5">
            <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-[12px] bg-accent text-primary">
              <Bot className="size-5" aria-hidden="true" />
            </span>
            <div className="grid gap-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold text-foreground">
                  {isZh ? "Praxis 个人工作与记忆 Agent" : "Praxis Personal Memory & Work Agent"}
                </h2>
                <Badge variant="outline" className="rounded-full border-[#137A50]/25 bg-[#137A50]/10 text-xs font-semibold text-[#137A50]">
                  {isZh ? "已打通录音 · 记忆 · 待办" : "Recordings · Memories · Todos Unified"}
                </Badge>
              </div>
              <p className="max-w-2xl text-sm text-muted-foreground">
                {isZh
                  ? "统一汇聚真实录音、声纹辅助识别的人物记忆、外部动态与个人推进，支持跨录音 Ask AI 追问与每日推进。"
                  : "Unifies real-world recordings, voiceprint-verified person memories, synced contexts, and personal todos with cross-recording Ask AI."}
              </p>
            </div>
          </div>
          <Button type="button" variant="outline" size="sm" onClick={() => void loadOverview()} className="h-9 rounded-[10px] gap-1.5">
            <RefreshCw className="size-3.5" aria-hidden="true" />
            <span>{isZh ? "刷新" : "Refresh"}</span>
          </Button>
        </div>

        <div className="grid divide-y divide-border sm:grid-cols-3 sm:divide-x sm:divide-y-0">
          <article className="grid gap-1 p-5">
            <span className="text-xs font-semibold uppercase tracking-[0.06em] text-muted-foreground">
              {isZh ? "个人 Todo 总数" : "Personal Todos"}
            </span>
            <strong className="text-[28px] font-semibold leading-tight tabular-nums text-foreground">
              {loading ? "—" : todoTotal}
            </strong>
            <span className="text-xs text-muted-foreground">{isZh ? "由 Runtime 权威持久层分页统计" : "Authoritative Runtime total"}</span>
          </article>
          <article className="grid gap-1 p-5">
            <span className="text-xs font-semibold uppercase tracking-[0.06em] text-muted-foreground">
              {isZh ? "待处理外部上下文" : "Active Synced Contexts"}
            </span>
            <strong className="text-[28px] font-semibold leading-tight tabular-nums text-primary">
              {loading ? "—" : contextTotal}
            </strong>
            <span className="text-xs text-muted-foreground">{isZh ? "来自外部 Agent 幂等同步" : "Idempotently synced from external agents"}</span>
          </article>
          <article className="grid gap-1 p-5">
            <span className="text-xs font-semibold uppercase tracking-[0.06em] text-muted-foreground">
              {isZh ? "自动化守护" : "Active Guardrails"}
            </span>
            <strong className="text-[28px] font-semibold leading-tight tabular-nums text-foreground">09:00</strong>
            <span className="text-xs text-muted-foreground">{isZh ? "每日逾期巡检 + 阻塞站内提醒" : "Daily overdue sweep + blocked alerts"}</span>
          </article>
        </div>
      </section>

      {error ? (
        <div className="error-banner" role="alert">
          <span>{error}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => void loadOverview()} className="rounded-[10px]">
            {isZh ? "重试" : "Retry"}
          </Button>
        </div>
      ) : null}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.15fr)_minmax(0,0.85fr)]">
        <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
          <div className="flex items-center justify-between border-b border-border px-5 py-4">
            <div className="flex items-center gap-2">
              <CheckSquare className="size-4 text-primary" aria-hidden="true" />
              <h3 className="text-sm font-semibold text-foreground">{isZh ? "当前个人 Todo 焦点" : "Current Personal Todo Focus"}</h3>
            </div>
            <Button type="button" variant="ghost" size="sm" onClick={() => onNavigate("todos")} className="h-8 gap-1 rounded-lg text-xs text-primary">
              <span>{isZh ? "查看全部" : "View all"}</span>
              <ArrowRight className="size-3.5" aria-hidden="true" />
            </Button>
          </div>
          {loading ? (
            <div className="grid gap-3 p-5">
              <Skeleton className="h-12 w-full rounded-[10px]" />
              <Skeleton className="h-12 w-full rounded-[10px]" />
            </div>
          ) : todos.length === 0 ? (
            <div className="grid gap-2 px-5 py-10 text-center">
              <p className="text-sm font-medium text-foreground">{isZh ? "暂无待推进 Todo" : "No todos yet"}</p>
              <div className="mt-1">
                <Button type="button" size="sm" onClick={() => onNavigate("todos")} className="rounded-[10px]">
                  {isZh ? "前往创建 Todo" : "Go to Personal Todos"}
                </Button>
              </div>
            </div>
          ) : (
            <div className="divide-y divide-border">
              {todos.map((item) => (
                <div key={item.id} className="flex items-center justify-between gap-3 px-5 py-3.5">
                  <div className="grid min-w-0 gap-0.5">
                    <span className="truncate text-sm font-medium text-foreground">{item.title}</span>
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {item.due_at ? `${isZh ? "截止：" : "Due: "}${formatLocalDateTime(item.due_at, locale)}` : formatLocalDateTime(item.updated_at, locale)}
                    </span>
                  </div>
                  <Badge
                    variant="outline"
                    className={`shrink-0 rounded-full text-xs font-semibold ${
                      item.status === "blocked"
                        ? "border-[#A15C08]/25 bg-[#A15C08]/10 text-[#A15C08]"
                        : item.status === "in_progress"
                          ? "border-primary/25 bg-accent text-primary"
                          : item.status === "done"
                            ? "border-[#137A50]/25 bg-[#137A50]/10 text-[#137A50]"
                            : ""
                    }`}
                  >
                    {translate(locale, `todo.status.${item.status}`)}
                  </Badge>
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
          <div className="flex items-center justify-between border-b border-border px-5 py-4">
            <div className="flex items-center gap-2">
              <Inbox className="size-4 text-primary" aria-hidden="true" />
              <h3 className="text-sm font-semibold text-foreground">{isZh ? "待处理外部上下文" : "Active Synced Contexts"}</h3>
            </div>
            <Button type="button" variant="ghost" size="sm" onClick={() => onNavigate("context")} className="h-8 gap-1 rounded-lg text-xs text-primary">
              <span>{isZh ? "进入收件箱" : "Open Inbox"}</span>
              <ArrowRight className="size-3.5" aria-hidden="true" />
            </Button>
          </div>
          {loading ? (
            <div className="grid gap-3 p-5">
              <Skeleton className="h-12 w-full rounded-[10px]" />
              <Skeleton className="h-12 w-full rounded-[10px]" />
            </div>
          ) : contexts.length === 0 ? (
            <div className="grid gap-2 px-5 py-10 text-center">
              <Sparkles className="mx-auto size-6 text-muted-foreground/60" aria-hidden="true" />
              <p className="text-sm font-medium text-foreground">{isZh ? "所有外部上下文已清零" : "All synced contexts triaged"}</p>
              <p className="text-xs text-muted-foreground">
                {isZh ? "外部 Agent 推送新工作信号后会实时出现在这里。" : "New signals pushed by external agents will appear here."}
              </p>
            </div>
          ) : (
            <div className="divide-y divide-border">
              {contexts.map((item) => (
                <div key={item.id} className="grid gap-1 px-5 py-3.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-sm font-medium text-foreground">{item.title}</span>
                    <Badge variant="outline" className="shrink-0 rounded-full border-primary/20 bg-accent text-xs text-primary">
                      {translate(locale, `context.kind.${item.kind}`)}
                    </Badge>
                  </div>
                  <p className="line-clamp-2 text-xs text-muted-foreground">{item.summary}</p>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  )
}
