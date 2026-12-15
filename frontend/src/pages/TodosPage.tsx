import { FormEvent, useCallback, useEffect, useState } from "react"
import { AlertTriangle, CheckCircle2, Clock, History, Pencil, Plus, RefreshCw, Search } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { showErrorToast } from "@/components/ToastHost"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { formatLocalDateTime, translate, type Locale } from "@/work-i18n"
import {
  projectClient,
  type PriorityLevel,
  type TodoProgressLogItem,
  type TodoRecordItem,
  type TodoStatus,
} from "@/work-client"

const TODO_STATUSES: TodoStatus[] = ["inbox", "planned", "in_progress", "blocked", "done", "cancelled"]
const PRIORITIES: PriorityLevel[] = ["urgent", "high", "normal", "low"]

function statusBadgeTone(status: TodoStatus): string {
  switch (status) {
    case "done":
      return "border-[#137A50]/25 bg-[#137A50]/10 text-[#137A50]"
    case "blocked":
      return "border-[#A15C08]/25 bg-[#A15C08]/10 text-[#A15C08]"
    case "in_progress":
      return "border-[#3267B8]/25 bg-[#3267B8]/10 text-[#3267B8]"
    case "cancelled":
      return "border-border bg-secondary text-muted-foreground"
    default:
      return "border-primary/20 bg-accent text-primary"
  }
}

function priorityBadgeTone(priority: PriorityLevel): string {
  switch (priority) {
    case "urgent":
      return "border-[#B6362E]/25 bg-[#B6362E]/10 text-[#B6362E]"
    case "high":
      return "border-[#A15C08]/25 bg-[#A15C08]/10 text-[#A15C08]"
    default:
      return "border-border bg-secondary text-muted-foreground"
  }
}

function toLocalDateTimeInputValue(epochMs: number | null | undefined): string {
  if (!epochMs || epochMs <= 0) return ""
  const date = new Date(epochMs)
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function TodosPage({
  locale,
  onOpenRecording,
}: {
  locale: Locale
  onOpenRecording?: (recordingID: string) => void
}) {
  const isZh = locale === "zh-CN"
  const [items, setItems] = useState<TodoRecordItem[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [search, setSearch] = useState("")
  const [statusFilter, setStatusFilter] = useState<TodoStatus | "all">("all")
  const [priorityFilter, setPriorityFilter] = useState<PriorityLevel | "all">("all")
  const [offset, setOffset] = useState(0)
  const limit = 20

  const [editorOpen, setEditorOpen] = useState(false)
  const [editing, setEditing] = useState<TodoRecordItem | null>(null)
  const [title, setTitle] = useState("")
  const [objective, setObjective] = useState("")
  const [priority, setPriority] = useState<PriorityLevel>("normal")
  const [initialStatus, setInitialStatus] = useState<TodoStatus>("planned")
  const [dueLocal, setDueLocal] = useState("")
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState("")

  const [advanceTarget, setAdvanceTarget] = useState<TodoRecordItem | null>(null)
  const [advanceStatus, setAdvanceStatus] = useState<TodoStatus>("in_progress")
  const [advanceSummary, setAdvanceSummary] = useState("")
  const [advanceBlocker, setAdvanceBlocker] = useState("")
  const [advancing, setAdvancing] = useState(false)
  const [advanceError, setAdvanceError] = useState("")

  const [logTarget, setLogTarget] = useState<TodoRecordItem | null>(null)
  const [logs, setLogs] = useState<TodoProgressLogItem[]>([])
  const [logsLoading, setLogsLoading] = useState(false)

  const loadTodos = useCallback(async () => {
    setLoading(true)
    try {
      const page = await projectClient.listTodos({
        search: search.trim() || undefined,
        status: statusFilter === "all" ? "" : statusFilter,
        priority: priorityFilter === "all" ? "" : priorityFilter,
        limit,
        offset,
      })
      setItems(page.items)
      setTotal(page.total)
    } catch (cause) {
      showErrorToast(cause, isZh ? "加载推进列表失败" : "Failed to load todos")
    } finally {
      setLoading(false)
    }
  }, [search, statusFilter, priorityFilter, offset, isZh])

  useEffect(() => {
    void loadTodos()
  }, [loadTodos])

  function openCreateDialog() {
    setEditing(null)
    setTitle("")
    setObjective("")
    setPriority("normal")
    setInitialStatus("planned")
    setDueLocal("")
    setFormError("")
    setEditorOpen(true)
  }

  function openEditDialog(item: TodoRecordItem) {
    setEditing(item)
    setTitle(item.title)
    setObjective(item.objective ?? "")
    setPriority(item.priority)
    setInitialStatus(item.status)
    setDueLocal(toLocalDateTimeInputValue(item.due_at))
    setFormError("")
    setEditorOpen(true)
  }

  async function submitEditor(event: FormEvent) {
    event.preventDefault()
    if (!title.trim()) {
      setFormError(isZh ? "请输入 Todo 标题" : "Todo title is required")
      return
    }
    const dueMs = dueLocal ? new Date(dueLocal).getTime() : null
    if (dueLocal && (dueMs === null || !Number.isFinite(dueMs))) {
      setFormError(isZh ? "截止时间格式无效" : "Invalid due date/time")
      return
    }
    setSaving(true)
    setFormError("")
    try {
      if (editing) {
        await projectClient.updateTodo(editing.id, {
          title: title.trim(),
          objective: objective.trim(),
          priority,
          due_at: dueMs,
        })
      } else {
        await projectClient.createTodo({
          title: title.trim(),
          objective: objective.trim(),
          priority,
          status: initialStatus,
          due_at: dueMs,
        })
      }
      setEditorOpen(false)
      await loadTodos()
    } catch (cause) {
      setFormError(cause instanceof Error ? cause.message : (isZh ? "保存失败" : "Save failed"))
    } finally {
      setSaving(false)
    }
  }

  function openAdvanceDialog(item: TodoRecordItem) {
    setAdvanceTarget(item)
    setAdvanceStatus(item.status === "in_progress" ? "done" : "in_progress")
    setAdvanceSummary("")
    setAdvanceBlocker(item.blocker_reason ?? "")
    setAdvanceError("")
  }

  async function submitAdvance(event: FormEvent) {
    event.preventDefault()
    if (!advanceTarget) return
    if (!advanceSummary.trim()) {
      setAdvanceError(isZh ? "请填写本次推进摘要" : "Progression summary is required")
      return
    }
    if (advanceStatus === "blocked" && !advanceBlocker.trim()) {
      setAdvanceError(isZh ? "标记为阻塞时必须填写阻塞原因" : "Blocker reason is required when marking blocked")
      return
    }
    setAdvancing(true)
    setAdvanceError("")
    try {
      await projectClient.advanceTodo(advanceTarget.id, {
        to_status: advanceStatus,
        summary: advanceSummary.trim(),
        blocker_reason: advanceStatus === "blocked" ? advanceBlocker.trim() : undefined,
        completion_summary: advanceStatus === "done" ? advanceSummary.trim() : undefined,
      })
      setAdvanceTarget(null)
      await loadTodos()
    } catch (cause) {
      setAdvanceError(cause instanceof Error ? cause.message : (isZh ? "推进失败" : "Advance failed"))
    } finally {
      setAdvancing(false)
    }
  }

  async function openProgressLogs(item: TodoRecordItem) {
    setLogTarget(item)
    setLogs([])
    setLogsLoading(true)
    try {
      const page = await projectClient.listTodoProgressLogs(item.id, { limit: 50, offset: 0 })
      setLogs(page.items)
    } catch {
      setLogs([])
    } finally {
      setLogsLoading(false)
    }
  }

  return (
    <div className="grid gap-5" data-list-page="todos">
      <div className="library-header">
        <div>
          <h2>{isZh ? "TODO 待办" : "TODO"}</h2>
          <span>{isZh ? `${total} 项` : `${total} items`}</span>
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-64 max-w-full">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
            <Input
              aria-label={isZh ? "搜索 Todo" : "Search todos"}
              placeholder={isZh ? "搜索标题、目标或阻塞原因…" : "Search title, objective, blocker…"}
              value={search}
              onChange={(event) => {
                setOffset(0)
                setSearch(event.target.value)
              }}
              className="h-10 rounded-[10px] bg-card pl-9 text-sm"
            />
          </div>
          <Select
            value={statusFilter}
            onValueChange={(value) => {
              setOffset(0)
              setStatusFilter(value as TodoStatus | "all")
            }}
          >
            <SelectTrigger aria-label={isZh ? "按状态筛选" : "Filter by status"} className="h-10 w-36 rounded-[10px] bg-card text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{isZh ? "全部状态" : "All statuses"}</SelectItem>
              {TODO_STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {translate(locale, `todo.status.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={priorityFilter}
            onValueChange={(value) => {
              setOffset(0)
              setPriorityFilter(value as PriorityLevel | "all")
            }}
          >
            <SelectTrigger aria-label={isZh ? "按优先级筛选" : "Filter by priority"} className="h-10 w-32 rounded-[10px] bg-card text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{isZh ? "全部优先级" : "All priorities"}</SelectItem>
              {PRIORITIES.map((p) => (
                <SelectItem key={p} value={p}>
                  {translate(locale, `priority.${p}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => void loadTodos()} className="h-10 rounded-[10px] gap-1.5">
            <RefreshCw className="size-4" aria-hidden="true" />
            <span>{isZh ? "刷新" : "Refresh"}</span>
          </Button>
          <Button type="button" onClick={openCreateDialog} className="h-10 rounded-[10px] gap-1.5">
            <Plus className="size-4" aria-hidden="true" />
            <span>{isZh ? "新建 TODO" : "New TODO"}</span>
          </Button>
        </div>
      </div>

      <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
        <div className="flex items-center justify-between border-b border-border bg-secondary/60 px-5 py-3 text-xs font-semibold text-muted-foreground">
          <span>{isZh ? `共 ${total} 项个人 Todo` : `${total} personal todos`}</span>
          <span className="tabular-nums">{isZh ? `第 ${Math.floor(offset / limit) + 1} 页` : `Page ${Math.floor(offset / limit) + 1}`}</span>
        </div>

        {loading ? (
          <div className="grid gap-3 p-5">
            <Skeleton className="h-14 w-full rounded-[10px]" />
            <Skeleton className="h-14 w-full rounded-[10px]" />
            <Skeleton className="h-14 w-full rounded-[10px]" />
          </div>
        ) : items.length === 0 ? (
          <div className="grid justify-items-center gap-3 px-6 py-12 text-center">
            <CheckCircle2 className="size-8 text-muted-foreground/60" aria-hidden="true" />
            <p className="text-sm font-semibold text-foreground">{isZh ? "当前没有匹配的个人 Todo" : "No matching personal todos"}</p>
            <p className="max-w-md text-sm text-muted-foreground">
              {isZh ? "直接新建个人 Todo，或前往“上下文收件箱”将外部 Agent 同步的信号一键转为 Todo。" : "Create a personal todo directly or convert synced signals from Context Inbox."}
            </p>
            <Button type="button" onClick={openCreateDialog} className="mt-1 rounded-[10px] gap-1.5">
              <Plus className="size-4" aria-hidden="true" />
              <span>{isZh ? "新建 Todo" : "New Todo"}</span>
            </Button>
          </div>
        ) : (
          <div className="divide-y divide-border">
            {items.map((item) => (
              <div key={item.id} className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
                <div className="grid min-w-0 gap-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate text-sm font-semibold text-foreground">{item.title}</span>
                    <Badge variant="outline" className={`rounded-full text-xs font-semibold ${statusBadgeTone(item.status)}`}>
                      {translate(locale, `todo.status.${item.status}`)}
                    </Badge>
                    <Badge variant="outline" className={`rounded-full text-xs font-medium ${priorityBadgeTone(item.priority)}`}>
                      {translate(locale, `priority.${item.priority}`)}
                    </Badge>
                  </div>
                  {item.objective ? <p className="line-clamp-2 text-sm text-muted-foreground">{item.objective}</p> : null}
                  {item.status === "blocked" && item.blocker_reason ? (
                    <div className="inline-flex w-fit items-center gap-1.5 rounded-md border border-[#A15C08]/25 bg-[#A15C08]/8 px-2.5 py-1 text-xs font-medium text-[#A15C08]">
                      <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                      <span>{item.blocker_reason}</span>
                    </div>
                  ) : null}
                  <div className="flex flex-wrap items-center gap-4 text-xs text-muted-foreground">
                    {item.due_at ? (
                      <span className="inline-flex items-center gap-1 tabular-nums">
                        <Clock className="size-3.5" aria-hidden="true" />
                        {isZh ? "截止：" : "Due: "}
                        {formatLocalDateTime(item.due_at, locale)}
                      </span>
                    ) : null}
                    <span className="tabular-nums">
                      {isZh ? "更新：" : "Updated: "}
                      {formatLocalDateTime(item.updated_at, locale)}
                    </span>
                  </div>
                </div>

                <div className="flex shrink-0 flex-wrap items-center gap-2">
                  {item.source_recording_id && item.source_invalidated ? (
                    <span className="inline-flex h-9 items-center rounded-[10px] border border-amber-500/30 bg-amber-500/8 px-3 text-xs font-medium text-amber-800">
                      {isZh ? "来源录音已失效" : "Source recording removed"}
                    </span>
                  ) : item.source_recording_id && onOpenRecording ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => onOpenRecording(item.source_recording_id!)}
                      className="h-9 rounded-[10px] border-primary/25 text-primary hover:bg-primary/5"
                    >
                      {isZh ? "▶ 回听来源" : "▶ Audio"}
                    </Button>
                  ) : null}
                  <Button type="button" variant="outline" size="sm" onClick={() => openAdvanceDialog(item)} className="h-9 rounded-[10px]">
                    {isZh ? "推进状态" : "Advance"}
                  </Button>
                  <Button type="button" variant="outline" size="sm" onClick={() => void openProgressLogs(item)} className="h-9 rounded-[10px] gap-1">
                    <History className="size-3.5" aria-hidden="true" />
                    <span>{isZh ? "记录" : "Logs"}</span>
                  </Button>
                  <Button type="button" variant="outline" size="sm" onClick={() => openEditDialog(item)} aria-label={isZh ? `编辑 ${item.title}` : `Edit ${item.title}`} className="h-9 rounded-[10px]">
                    <Pencil className="size-3.5" aria-hidden="true" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        {total > limit ? (
          <div className="flex items-center justify-end gap-2 border-t border-border bg-secondary/40 px-5 py-3">
            <Button type="button" variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffset((prev) => Math.max(0, prev - limit))} className="rounded-[10px]">
              {isZh ? "上一页" : "Previous"}
            </Button>
            <Button type="button" variant="outline" size="sm" disabled={offset + limit >= total} onClick={() => setOffset((prev) => prev + limit)} className="rounded-[10px]">
              {isZh ? "下一页" : "Next"}
            </Button>
          </div>
        ) : null}
      </section>

      <Dialog open={editorOpen} onOpenChange={setEditorOpen}>
        <DialogContent className="flex max-h-[85vh] flex-col overflow-hidden rounded-[18px] p-0 sm:max-w-[540px]" data-list-dialog="todo-editor">
          <DialogHeader className="border-b border-border px-6 py-4">
            <DialogTitle className="flex items-center gap-1.5">
              <span>{editing ? (isZh ? "编辑 Todo" : "Edit Todo") : (isZh ? "新建个人 Todo" : "New Personal Todo")}</span>
              <HelpTip
                label={editing ? (isZh ? "编辑 Todo" : "Edit Todo") : (isZh ? "新建个人 Todo" : "New Personal Todo")}
                text={isZh ? "聚焦个人工作推进，记录明确目标、优先级与截止时间。" : "Capture a clear objective, priority, and due time for personal progression."}
              />
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={submitEditor} className="flex min-h-0 flex-1 flex-col">
            <div className="grid gap-4 overflow-y-auto px-6 py-5" data-dialog-scroll-body="true">
              {formError ? <p className="error-banner" role="alert">{formError}</p> : null}
              <div className="grid gap-2">
                <Label htmlFor="todo-title">{isZh ? "标题" : "Title"}</Label>
                <Input id="todo-title" value={title} onChange={(e) => setTitle(e.target.value)} className="h-[42px] rounded-[10px] bg-card text-sm" />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="todo-objective">{isZh ? "目标与推进说明" : "Objective"}</Label>
                <Textarea id="todo-objective" rows={3} value={objective} onChange={(e) => setObjective(e.target.value)} className="rounded-[10px] bg-card text-sm" />
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid gap-2">
                  <Label>{isZh ? "优先级" : "Priority"}</Label>
                  <Select value={priority} onValueChange={(v) => setPriority(v as PriorityLevel)}>
                    <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {PRIORITIES.map((p) => (
                        <SelectItem key={p} value={p}>{translate(locale, `priority.${p}`)}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                {!editing ? (
                  <div className="grid gap-2">
                    <Label>{isZh ? "初始状态" : "Initial status"}</Label>
                    <Select value={initialStatus} onValueChange={(v) => setInitialStatus(v as TodoStatus)}>
                      <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(["inbox", "planned", "in_progress"] as TodoStatus[]).map((s) => (
                          <SelectItem key={s} value={s}>{translate(locale, `todo.status.${s}`)}</SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                ) : null}
              </div>
              <div className="grid gap-2">
                <div className="flex items-center gap-1">
                  <Label htmlFor="todo-due">{isZh ? "截止时间" : "Due date & time"}</Label>
                  <HelpTip
                    label={isZh ? "截止时间" : "Due date & time"}
                    text={isZh ? "按本地时区解析并保存为截止时间，留空表示不限。" : "Interpreted in your local timezone; leave blank for no deadline."}
                  />
                </div>
                <Input id="todo-due" type="datetime-local" value={dueLocal} onChange={(e) => setDueLocal(e.target.value)} className="h-[42px] rounded-[10px] bg-card text-sm" />
              </div>
            </div>
            <DialogFooter className="border-t border-border bg-card px-6 py-4 gap-2" data-dialog-fixed-actions="true">
              <Button type="button" variant="outline" onClick={() => setEditorOpen(false)} className="rounded-[10px]">
                {isZh ? "取消" : "Cancel"}
              </Button>
              <Button type="submit" disabled={saving} className="rounded-[10px]">
                {saving ? (isZh ? "保存中…" : "Saving…") : (isZh ? "保存" : "Save")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={advanceTarget !== null} onOpenChange={(open) => { if (!open) setAdvanceTarget(null) }}>
        <DialogContent className="flex max-h-[85vh] flex-col overflow-hidden rounded-[18px] p-0 sm:max-w-[500px]">
          <DialogHeader className="border-b border-border px-6 py-4">
            <DialogTitle>{isZh ? "推进 Todo 状态" : "Advance Todo Status"}</DialogTitle>
            <DialogDescription>{advanceTarget?.title}</DialogDescription>
          </DialogHeader>
          <form onSubmit={submitAdvance} className="flex min-h-0 flex-1 flex-col">
            <div className="grid gap-4 overflow-y-auto px-6 py-5">
              {advanceError ? <p className="error-banner" role="alert">{advanceError}</p> : null}
              <div className="grid gap-2">
                <Label>{isZh ? "目标状态" : "Target status"}</Label>
                <Select value={advanceStatus} onValueChange={(v) => setAdvanceStatus(v as TodoStatus)}>
                  <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TODO_STATUSES.filter((s) => s !== advanceTarget?.status).map((s) => (
                      <SelectItem key={s} value={s}>{translate(locale, `todo.status.${s}`)}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="advance-summary">{isZh ? "推进摘要" : "Progress summary"}</Label>
                <Textarea id="advance-summary" rows={3} value={advanceSummary} onChange={(e) => setAdvanceSummary(e.target.value)} className="rounded-[10px] bg-card text-sm" />
              </div>
              {advanceStatus === "blocked" ? (
                <div className="grid gap-2">
                  <div className="flex items-center gap-1">
                    <Label htmlFor="advance-blocker">{isZh ? "阻塞原因" : "Blocker reason"}</Label>
                    <HelpTip
                      label={isZh ? "阻塞原因" : "Blocker reason"}
                      text={isZh ? "标记为阻塞时必填，将同步触发站内阻塞提醒。" : "Required when marking blocked; triggers an in-app blocker alert."}
                    />
                  </div>
                  <Input id="advance-blocker" value={advanceBlocker} onChange={(e) => setAdvanceBlocker(e.target.value)} className="h-[42px] rounded-[10px] bg-card text-sm" />
                </div>
              ) : null}
            </div>
            <DialogFooter className="border-t border-border bg-card px-6 py-4 gap-2">
              <Button type="button" variant="outline" onClick={() => setAdvanceTarget(null)} className="rounded-[10px]">
                {isZh ? "取消" : "Cancel"}
              </Button>
              <Button type="submit" disabled={advancing} className="rounded-[10px]">
                {advancing ? (isZh ? "提交中…" : "Submitting…") : (isZh ? "确认推进" : "Confirm")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Sheet open={logTarget !== null} onOpenChange={(open) => { if (!open) setLogTarget(null) }}>
        <SheetContent className="w-full sm:max-w-[460px]">
          <SheetHeader>
            <SheetTitle>{isZh ? "推进记录" : "Progress Logs"}</SheetTitle>
            <SheetDescription>{logTarget?.title}</SheetDescription>
          </SheetHeader>
          <div className="mt-5 grid gap-3 overflow-y-auto">
            {logsLoading ? (
              <Skeleton className="h-16 w-full rounded-[10px]" />
            ) : logs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{isZh ? "暂无推进记录。" : "No progress logs yet."}</p>
            ) : (
              logs.map((entry) => (
                <div key={entry.id} className="grid gap-1 rounded-[12px] border border-border bg-secondary/40 p-3.5">
                  <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                    <span className="font-semibold text-foreground">
                      {translate(locale, `todo.status.${entry.from_status}`)} → {translate(locale, `todo.status.${entry.to_status}`)}
                    </span>
                    <span className="tabular-nums">{formatLocalDateTime(entry.recorded_at, locale)}</span>
                  </div>
                  <p className="text-sm text-foreground">{entry.summary}</p>
                </div>
              ))
            )}
          </div>
        </SheetContent>
      </Sheet>
    </div>
  )
}
