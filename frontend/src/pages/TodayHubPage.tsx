import { useCallback, useEffect, useState, type FormEvent } from "react"
import { AlertTriangle, ArrowRight, CheckCircle2, Mic, Plus, Radio, RefreshCw, Sparkles, Users } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { showErrorToast, showToast } from "@/components/ToastHost"
import { formatDuration } from "@/lib/time"
import { projectClient, type DirectoryEntry, type RecordingRow } from "@/project-client"
import { workClient, type ContextEntryItem, type DailyPlanResponse, type PlannedActionItem, type TodoRecordItem } from "@/work-client"
import { formatLocalDateTime, translate } from "@/work-i18n"

const PRIORITY_WEIGHT: Record<string, number> = { urgent: 40, high: 30, normal: 15, low: 5 }

function todoPriorityReason(item: TodoRecordItem, nowMs: number): { score: number; reasons: string[] } {
  let score = PRIORITY_WEIGHT[item.priority] ?? 10
  const reasons: string[] = []
  if (item.due_at && item.due_at > 0 && item.due_at <= nowMs) {
    score += 100
    reasons.push("已逾期")
  } else if (item.due_at && item.due_at > nowMs && item.due_at - nowMs <= 48 * 3600 * 1000) {
    score += 45
    reasons.push("48h 内到期")
  }
  if (item.status === "blocked") {
    score += 80
    reasons.push("存在阻塞")
  }
  if (item.priority === "urgent" || item.priority === "high") {
    reasons.push(item.priority === "urgent" ? "紧急优先" : "高优先级")
  }
  if (item.source_recording_id) reasons.push("来自录音")
  else if (item.source_context_id) reasons.push("来自外部动态")
  return { score, reasons }
}

export function TodayHubPage({
  userName,
  onStartRecording,
  onOpenRecordings,
  onOpenRecording,
  onOpenTodos,
  onOpenPeople,
  onOpenSignals,
  onOpenAskAI,
}: {
  userName: string
  onStartRecording: () => void
  onOpenRecordings: () => void
  onOpenRecording: (recordingID: string, startMS?: number, segmentID?: string) => void
  onOpenTodos: () => void
  onOpenPeople: (contactID?: string) => void
  onOpenSignals: () => void
  onOpenAskAI: () => void
}) {
  const [todos, setTodos] = useState<TodoRecordItem[]>([])
  const [todoCounts, setTodoCounts] = useState<{ active: number; blocked: number; overdue: number }>({ active: 0, blocked: 0, overdue: 0 })
  const [recordings, setRecordings] = useState<RecordingRow[]>([])
  const [signals, setSignals] = useState<ContextEntryItem[]>([])
  const [contacts, setContacts] = useState<DirectoryEntry[]>([])
  const [sectionErrors, setSectionErrors] = useState<{ todos?: string; recordings?: string; signals?: string; contacts?: string }>({})
  const [loading, setLoading] = useState(true)
  const [busyID, setBusyID] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [newTitle, setNewTitle] = useState("")
  const [newObjective, setNewObjective] = useState("")
  const [newPriority, setNewPriority] = useState<"urgent" | "high" | "normal" | "low">("normal")
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState("")
  const [dailyPlan, setDailyPlan] = useState<DailyPlanResponse | null>(null)
  const [planning, setPlanning] = useState(false)
  const [actionReceipts, setActionReceipts] = useState<Record<string, string>>({})

  const loadAll = useCallback(async () => {
    setLoading(true)
    const [todosRes, blockedRes, summaryRes, recRes, sigRes, contactRes] = await Promise.allSettled([
      workClient.listTodos({ limit: 20, offset: 0 }),
      workClient.listTodos({ status: "blocked", limit: 20, offset: 0 }),
      workClient.getTodoSummary(),
      projectClient.recordings(1),
      workClient.listContexts({ status: "active", limit: 5, offset: 0 }),
      projectClient.directory("contacts", 1, ""),
    ])

    const nextErrors: { todos?: string; recordings?: string; signals?: string; contacts?: string } = {}

    if (todosRes.status === "fulfilled") {
      const mergedMap = new Map<string, TodoRecordItem>()
      if (blockedRes.status === "fulfilled") {
        for (const t of blockedRes.value.items ?? []) mergedMap.set(t.id, t)
      }
      for (const t of todosRes.value.items ?? []) {
        if (t.status !== "done" && t.status !== "cancelled") mergedMap.set(t.id, t)
      }
      const nowMs = Date.now()
      const activeTodos = Array.from(mergedMap.values())
      activeTodos.sort((a, b) => {
        const diff = todoPriorityReason(b, nowMs).score - todoPriorityReason(a, nowMs).score
        return diff !== 0 ? diff : b.updated_at - a.updated_at
      })
      setTodos(activeTodos)
      if (summaryRes.status === "fulfilled") {
        const s = summaryRes.value as { active_count?: number; blocked_count?: number; overdue_count?: number }
        setTodoCounts({
          active: s.active_count ?? activeTodos.length,
          blocked: s.blocked_count ?? activeTodos.filter((t) => t.status === "blocked").length,
          overdue: s.overdue_count ?? 0,
        })
      } else {
        setTodoCounts({
          active: activeTodos.length,
          blocked: activeTodos.filter((t) => t.status === "blocked").length,
          overdue: 0,
        })
      }
    } else {
      nextErrors.todos = todosRes.reason instanceof Error ? todosRes.reason.message : "加载推进事项失败"
    }

    if (recRes.status === "fulfilled") {
      setRecordings((recRes.value.items ?? []).slice(0, 4))
    } else {
      nextErrors.recordings = recRes.reason instanceof Error ? recRes.reason.message : "加载录音列表失败"
    }

    if (sigRes.status === "fulfilled") {
      setSignals(sigRes.value.items ?? [])
    } else {
      nextErrors.signals = sigRes.reason instanceof Error ? sigRes.reason.message : "加载外部动态失败"
    }

    if (contactRes.status === "fulfilled") {
      setContacts((contactRes.value.items ?? []).slice(0, 6))
    } else {
      nextErrors.contacts = contactRes.reason instanceof Error ? contactRes.reason.message : "加载人物档案失败"
    }

    setSectionErrors(nextErrors)
    setLoading(false)
  }, [])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  async function markDone(item: TodoRecordItem) {
    setBusyID(item.id)
    try {
      await workClient.advanceTodo(item.id, {
        to_status: "done",
        summary: "已在今日推进台标记完成",
        completion_summary: "完成",
      })
      await loadAll()
    } finally {
      setBusyID(null)
    }
  }

  async function convertSignal(sig: ContextEntryItem) {
    setBusyID(sig.id)
    try {
      await workClient.convertContextToTodo(sig.id, { title: sig.title, objective: sig.summary, priority: sig.priority })
      await loadAll()
    } finally {
      setBusyID(null)
    }
  }

  async function handleQuickTodo(event: FormEvent) {
    event.preventDefault()
    if (!newTitle.trim()) return
    setCreating(true)
    setCreateError("")
    try {
      await workClient.createTodo({
        title: newTitle.trim(),
        objective: newObjective.trim() || undefined,
        priority: newPriority,
        status: "planned",
      })
      setNewTitle("")
      setNewObjective("")
      setNewPriority("normal")
      setCreateOpen(false)
      showToast({ kind: "success", message: "已新建个人推进" })
      await loadAll()
    } catch (cause) {
      showErrorToast(cause, "创建失败，请重试。")
    } finally {
      setCreating(false)
    }
  }

  const blockedCount = todoCounts.blocked
  const activeCount = todoCounts.active

  async function handleGenerateDailyPlan() {
    setPlanning(true)
    try {
      const plan = await workClient.generateDailyPlan()
      setDailyPlan(plan)
      showToast({ kind: "success", message: "今日推进计划已生成" })
    } catch (cause) {
      showErrorToast(cause, "生成今日计划失败")
    } finally {
      setPlanning(false)
    }
  }

  async function handleConfirmPlannedAction(act: PlannedActionItem, confirm: boolean) {
    setBusyID(act.action_id)
    try {
      const rcpt = await workClient.executePlannedAction({
        idempotency_key: act.action_id,
        action_kind: confirm ? (act.action_kind === "advance_todo" ? "advance_todo" : "create_todo") : "cancel",
        title: act.title,
        objective: act.reason,
        priority: act.priority,
        target_id: act.target_id,
        target_status: act.target_status,
        confirmed: confirm,
      })
      setActionReceipts((prev) => ({
        ...prev,
        [act.action_id]: rcpt.status === "executed" ? "已执行" : rcpt.status === "cancelled" ? "已忽略" : rcpt.status,
      }))
      if (confirm) await loadAll()
    } catch (cause) {
      setActionReceipts((prev) => ({ ...prev, [act.action_id]: cause instanceof Error ? cause.message : "执行失败" }))
    } finally {
      setBusyID(null)
    }
  }

  return (
    <div className="grid gap-5">
      {/* Top Hero Command Strip */}
      <section className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-border bg-card px-6 py-5 shadow-[0_1px_2px_rgba(15,23,42,0.03),0_10px_30px_-6px_rgba(15,23,42,0.05)]">
        <div className="flex flex-wrap items-center gap-2.5">
          <h2 className="text-xl font-bold tracking-tight text-foreground">你好，{userName}</h2>
          <HelpTip
            label="今日推进台"
            text="录音、外部 Agent 上报与人物记忆会自动汇聚到这里，帮你理清今天最该推进的事。"
          />
          <Badge variant="outline" className="rounded-full border-primary/25 bg-primary/[0.06] text-xs font-semibold text-primary">
            进行中 {activeCount} 项{blockedCount > 0 ? ` · ${blockedCount} 项阻塞` : ""}{todoCounts.overdue > 0 ? ` · ${todoCounts.overdue} 项逾期` : ""}
          </Badge>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <Button type="button" className="h-10 gap-2 rounded-[10px] px-4" onClick={onStartRecording}>
            <Mic className="size-4" aria-hidden="true" />
            <span>开始录音</span>
          </Button>
          <Button type="button" variant="outline" className="h-10 gap-1.5 rounded-[10px]" onClick={() => setCreateOpen(true)}>
            <Plus className="size-4" aria-hidden="true" />
            <span>新建 TODO</span>
          </Button>
          <Button type="button" variant="outline" className="h-10 gap-1.5 rounded-[10px] border-primary/25 text-primary hover:bg-primary/5" disabled={planning} onClick={() => void handleGenerateDailyPlan()}>
            <Sparkles className="size-4" aria-hidden="true" />
            <span>{planning ? "规划中…" : "今日计划"}</span>
          </Button>
          <Button type="button" variant="outline" className="h-10 gap-1.5 rounded-[10px]" onClick={onOpenAskAI}>
            <span>问 Praxis</span>
          </Button>
          <Button type="button" variant="ghost" size="icon" className="size-10 rounded-[10px]" aria-label="刷新今日视图" onClick={() => void loadAll()}>
            <RefreshCw className={`size-4 ${loading ? "animate-spin" : ""}`} />
          </Button>
        </div>
      </section>

      {dailyPlan && (
        <section className="grid gap-3 rounded-2xl border border-primary/25 bg-primary/[0.03] p-5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Sparkles className="size-4 text-primary" aria-hidden="true" />
              <h3 className="text-sm font-bold text-foreground">今日推进计划（需确认后执行）</h3>
              <Badge variant="secondary" className="text-[10px]">{dailyPlan.source === "llm" ? "AI 规划" : "规则汇总"}</Badge>
            </div>
            <button type="button" className="text-xs text-muted-foreground hover:text-foreground" onClick={() => setDailyPlan(null)}>收起</button>
          </div>
          <p className="whitespace-pre-wrap text-sm leading-6 text-foreground/90">{dailyPlan.summary}</p>
          {dailyPlan.actions.length > 0 && (
            <div className="grid gap-2 pt-1">
              {dailyPlan.actions.slice(0, 5).map((act) => {
                const receiptLabel = actionReceipts[act.action_id]
                return (
                  <div key={act.action_id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-card px-3.5 py-2.5">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-xs font-semibold text-foreground">{act.title}</p>
                      <p className="truncate text-[11px] text-muted-foreground">{act.reason}</p>
                    </div>
                    {receiptLabel ? (
                      <Badge variant="outline" className="text-[11px]">{receiptLabel}</Badge>
                    ) : (
                      <div className="flex items-center gap-1.5">
                        <Button type="button" size="sm" className="h-7 rounded-lg px-2.5 text-xs" disabled={busyID === act.action_id} onClick={() => void handleConfirmPlannedAction(act, true)}>
                          确认执行
                        </Button>
                        <Button type="button" size="sm" variant="ghost" className="h-7 rounded-lg px-2 text-xs text-muted-foreground" disabled={busyID === act.action_id} onClick={() => void handleConfirmPlannedAction(act, false)}>
                          忽略
                        </Button>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </section>
      )}

      {/* 2-Column Causal Flow: Left = Progress / Todos, Right = Live Triggers (Recordings + External Signals + People) */}
      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.35fr)_minmax(0,1fr)]">
        {/* LEFT: Personal Work Progress */}
        <section className="overflow-hidden rounded-2xl border border-border bg-card shadow-[0_1px_2px_rgba(15,23,42,0.03),0_10px_30px_-6px_rgba(15,23,42,0.05)]">
          <div className="flex items-center justify-between border-b border-border px-5 py-4">
            <div className="flex items-center gap-2">
              <CheckCircle2 className="size-4 text-primary" aria-hidden="true" />
              <h3 className="text-sm font-bold text-foreground">待办 TODO</h3>
              <span className="rounded-full bg-secondary px-2 py-0.5 text-xs font-semibold text-muted-foreground">{todos.length}</span>
            </div>
            <Button type="button" variant="ghost" size="sm" className="h-8 gap-1 text-xs text-primary" onClick={onOpenTodos}>
              <span>全部待办</span>
              <ArrowRight className="size-3.5" />
            </Button>
          </div>

          {loading ? (
            <div className="grid gap-3 p-5">
              <Skeleton className="h-16 w-full rounded-xl" />
              <Skeleton className="h-16 w-full rounded-xl" />
            </div>
          ) : todos.length === 0 ? (
            <div className="grid gap-5 px-6 py-10">
              <div className="grid gap-1 text-center">
                <p className="text-sm font-semibold text-foreground">3 步开启你的个人工作闭环</p>
                <p className="text-xs text-muted-foreground">不需要手工搬运信息，所有触发源都会自动沉淀到这里</p>
              </div>
              <div className="grid gap-3 sm:grid-cols-3">
                <div className="rounded-xl border border-border bg-secondary/35 p-3.5">
                  <p className="text-xs font-bold text-primary">① 触发采集</p>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">新建录音、导入音频，或接收外部 Agent 上报的进度</p>
                </div>
                <div className="rounded-xl border border-border bg-secondary/35 p-3.5">
                  <p className="text-xs font-bold text-primary">② 声纹与记忆</p>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">中英日声纹辅助认人，人工确认后自动沉淀人物简报与承诺</p>
                </div>
                <div className="rounded-xl border border-border bg-secondary/35 p-3.5">
                  <p className="text-xs font-bold text-primary">③ 持续推进</p>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">将录音里的待办加入清单，也可以用 Ask AI 查找原话</p>
                </div>
              </div>
              <div className="flex justify-center gap-2.5">
                <Button type="button" size="sm" className="rounded-[10px]" onClick={onStartRecording}>去录第一段音</Button>
                <Button type="button" size="sm" variant="outline" className="rounded-[10px]" onClick={() => setCreateOpen(true)}>手动建第一条推进</Button>
              </div>
            </div>
          ) : (
            <div className="divide-y divide-border">
              {todos.map((item) => {
                const { reasons } = todoPriorityReason(item, Date.now())
                return (
                <div key={item.id} className="flex flex-col gap-2.5 px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
                  <div className="grid min-w-0 gap-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-semibold text-foreground">{item.title}</span>
                      <Badge
                        variant="outline"
                        className={`rounded-full text-[11px] font-semibold ${
                          item.status === "blocked"
                            ? "border-[#A15C08]/25 bg-[#A15C08]/10 text-[#A15C08]"
                            : item.status === "in_progress"
                              ? "border-primary/25 bg-accent text-primary"
                              : ""
                        }`}
                      >
                        {translate("zh-CN", `todo.status.${item.status}`)}
                      </Badge>
                      {reasons.slice(0, 2).map((reason) => (
                        <span key={reason} className="rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                          {reason}
                        </span>
                      ))}
                    </div>
                    {item.objective && <p className="line-clamp-2 text-xs text-muted-foreground">{item.objective}</p>}
                    {item.status === "blocked" && item.blocker_reason && (
                      <span className="inline-flex w-fit items-center gap-1 rounded-md border border-[#A15C08]/25 bg-[#A15C08]/8 px-2 py-0.5 text-xs font-medium text-[#A15C08]">
                        <AlertTriangle className="size-3" />
                        {item.blocker_reason}
                      </span>
                    )}
                    <span className="text-[11px] text-muted-foreground tabular-nums">
                      更新于 {formatLocalDateTime(item.updated_at, "zh-CN")}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {item.source_recording_id && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-8 rounded-lg border-primary/25 text-xs text-primary"
                        onClick={() => onOpenRecording(item.source_recording_id!)}
                      >
                        ▶ 回听原声
                      </Button>
                    )}
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busyID === item.id}
                      className="h-8 rounded-lg text-xs"
                      onClick={() => void markDone(item)}
                    >
                      ✓ 完成
                    </Button>
                  </div>
                </div>
                )
              })}
            </div>
          )}
        </section>

        {/* RIGHT: Trigger Sources (Recent Recordings + External Agent Signals + Key People) */}
        <div className="grid gap-5">
          <section className="overflow-hidden rounded-2xl border border-border bg-card shadow-[0_1px_2px_rgba(15,23,42,0.03),0_10px_30px_-6px_rgba(15,23,42,0.05)]">
            <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
              <div className="flex items-center gap-2">
                <Mic className="size-4 text-primary" aria-hidden="true" />
                <h3 className="text-sm font-bold text-foreground">最近录音</h3>
              </div>
              <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 text-xs text-primary" onClick={onOpenRecordings}>
                <span>全部录音</span>
                <ArrowRight className="size-3" />
              </Button>
            </div>
            {recordings.length === 0 ? (
              <p className="px-5 py-6 text-center text-xs text-muted-foreground">暂无录音，点上方「开始录音」即可采集。</p>
            ) : (
              <div className="divide-y divide-border">
                {recordings.map((rec) => (
                  <button
                    key={rec.id}
                    type="button"
                    onClick={() => onOpenRecording(rec.id)}
                    className="flex w-full items-center justify-between gap-3 px-5 py-3 text-left transition-colors hover:bg-secondary/45"
                  >
                    <div className="grid min-w-0 gap-0.5">
                      <span className="truncate text-sm font-medium text-foreground">{rec.title}</span>
                      <span className="text-xs text-muted-foreground tabular-nums">{formatDuration(rec.duration_ms)}</span>
                    </div>
                    <Badge variant="outline" className="shrink-0 rounded-full text-[11px]">
                      {rec.status === "succeeded" ? "已转录" : rec.status === "running" ? "分析中" : "待处理"}
                    </Badge>
                  </button>
                ))}
              </div>
            )}
          </section>

          <section className="overflow-hidden rounded-2xl border border-border bg-card shadow-[0_1px_2px_rgba(15,23,42,0.03),0_10px_30px_-6px_rgba(15,23,42,0.05)]">
            <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
              <div className="flex items-center gap-2">
                <Radio className="size-4 text-primary" aria-hidden="true" />
                <h3 className="text-sm font-bold text-foreground">外部动态与 Agent 上报</h3>
              </div>
              <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 text-xs text-primary" onClick={onOpenSignals}>
                <span>收件箱</span>
                <ArrowRight className="size-3" />
              </Button>
            </div>
            {signals.length === 0 ? (
              <p className="px-5 py-6 text-center text-xs text-muted-foreground">暂无待处理消息，可在「收件箱」查看邮件、会邀或外部 Agent 上报。</p>
            ) : (
              <div className="divide-y divide-border">
                {signals.map((sig) => (
                  <div key={sig.id} className="flex items-start justify-between gap-3 px-5 py-3">
                    <div className="grid min-w-0 gap-0.5">
                      <span className="truncate text-sm font-medium text-foreground">{sig.title}</span>
                      <p className="line-clamp-2 text-xs text-muted-foreground">{sig.summary}</p>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busyID === sig.id}
                      className="h-7 shrink-0 rounded-lg text-xs"
                      onClick={() => void convertSignal(sig)}
                    >
                      转为 TODO
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </section>

          <section className="overflow-hidden rounded-2xl border border-border bg-card shadow-[0_1px_2px_rgba(15,23,42,0.03),0_10px_30px_-6px_rgba(15,23,42,0.05)]">
            <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
              <div className="flex items-center gap-2">
                <Users className="size-4 text-primary" aria-hidden="true" />
                <h3 className="text-sm font-bold text-foreground">关键人物与会前简报</h3>
              </div>
              <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 text-xs text-primary" onClick={() => onOpenPeople()}>
                <span>人物档案</span>
                <ArrowRight className="size-3" />
              </Button>
            </div>
            {sectionErrors.contacts ? (
              <p className="px-5 py-4 text-xs text-destructive" role="alert">{sectionErrors.contacts}</p>
            ) : contacts.length === 0 ? (
              <p className="px-5 py-5 text-center text-xs text-muted-foreground">暂无人物档案，在「人物」页创建或录音中直接标注说话人。</p>
            ) : (
              <div className="flex flex-wrap gap-2 p-4">
                {contacts.map((person) => (
                  <button
                    key={person.id}
                    type="button"
                    onClick={() => onOpenPeople(person.id)}
                    className="inline-flex items-center gap-2 rounded-full border border-border bg-secondary/45 px-3 py-1.5 text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-accent"
                  >
                    <span>{person.name}</span>
                  </button>
                ))}
              </div>
            )}
          </section>
        </div>
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-1.5">
              <span>新建 TODO</span>
              <HelpTip
                label="新建 TODO"
                text="创建一条需要持续推进的真实待办，后续录音和外部 Agent 上报都可关联进来。"
              />
            </DialogTitle>
          </DialogHeader>
          <form className="grid gap-4" onSubmit={handleQuickTodo}>
            {createError && <p className="error-banner" role="alert">{createError}</p>}
            <div className="grid gap-2">
              <Label htmlFor="today-todo-title">标题</Label>
              <Input id="today-todo-title" placeholder="例如：下周五前发正式报价给 Kenji" value={newTitle} onChange={(e) => setNewTitle(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label>优先级</Label>
              <div className="flex flex-wrap gap-2">
                {([
                  ["urgent", "紧急"],
                  ["high", "高"],
                  ["normal", "普通"],
                  ["low", "低"],
                ] as const).map(([key, label]) => (
                  <Button
                    key={key}
                    type="button"
                    size="sm"
                    variant={newPriority === key ? "default" : "outline"}
                    className="h-8 rounded-lg px-3 text-xs"
                    onClick={() => setNewPriority(key)}
                  >
                    {label}
                  </Button>
                ))}
              </div>
            </div>
            <div className="grid gap-2">
              <div className="flex items-center gap-1">
                <Label htmlFor="today-todo-obj">目标或背景</Label>
                <HelpTip label="目标或背景" text="选填，可补充关键约束、价格底线或验收标准。" />
              </div>
              <Textarea id="today-todo-obj" rows={3} placeholder="补充关键约束、价格底线或验收标准…" value={newObjective} onChange={(e) => setNewObjective(e.target.value)} />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>取消</Button>
              <Button type="submit" disabled={creating || !newTitle.trim()}>{creating ? "保存中…" : "确认创建"}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
