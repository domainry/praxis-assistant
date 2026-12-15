import { FormEvent, useCallback, useEffect, useRef, useState } from "react"
import { Archive, ArrowRightCircle, Check, Inbox, Plus, RefreshCw, Search } from "lucide-react"

import { identitySession } from "@/auth-client"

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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { showErrorToast, showToast } from "@/components/ToastHost"
import { formatLocalDateTime, translate, type Locale } from "@/work-i18n"
import {
  projectClient,
  type ContextEntryItem,
  type ContextKind,
  type ContextSourceItem,
  type ContextStatus,
  type PriorityLevel,
} from "@/work-client"

const CONTEXT_KINDS: ContextKind[] = ["progress", "blocker", "lead", "decision", "signal"]
const CONTEXT_STATUSES: ContextStatus[] = ["active", "processed", "archived"]
const PRIORITIES: PriorityLevel[] = ["urgent", "high", "normal", "low"]

export function ContextInboxPage({ locale, onConvertedToTodo }: { locale: Locale; onConvertedToTodo?: () => void }) {
  const isZh = locale === "zh-CN"
  const [items, setItems] = useState<ContextEntryItem[]>([])
  const [sources, setSources] = useState<ContextSourceItem[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [liveConnected, setLiveConnected] = useState(false)
  const lastEventIdRef = useRef("")
  const [loading, setLoading] = useState(true)
  const [search, setSearch] = useState("")
  const [statusFilter, setStatusFilter] = useState<ContextStatus | "all">("active")
  const [kindFilter, setKindFilter] = useState<ContextKind | "all">("all")
  const [busyID, setBusyID] = useState("")

  const [captureOpen, setCaptureOpen] = useState(false)
  const [sourceKey, setSourceKey] = useState("")
  const [title, setTitle] = useState("")
  const [summary, setSummary] = useState("")
  const [kind, setKind] = useState<ContextKind>("signal")
  const [topic, setTopic] = useState("")
  const [priority, setPriority] = useState<PriorityLevel>("normal")
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState("")

  const loadData = useCallback(async () => {
    setLoading(true)
    try {
      const [contextPage, sourcePage] = await Promise.all([
        projectClient.listContexts({
          search: search.trim() || undefined,
          status: statusFilter === "all" ? "" : statusFilter,
          kind: kindFilter === "all" ? "" : kindFilter,
          limit: 20,
          offset,
        }),
        projectClient.listSources({ limit: 100, offset: 0 }),
      ])
      setItems(contextPage.items)
      setTotal(contextPage.total)
      setSources(sourcePage.items)
      if (!sourceKey && sourcePage.items.length > 0) {
        setSourceKey(sourcePage.items[0].source_key)
      }
    } catch (cause) {
      showErrorToast(cause, isZh ? "加载实时消息失败" : "Failed to load messages")
    } finally {
      setLoading(false)
    }
  }, [search, statusFilter, kindFilter, isZh, sourceKey, offset])

  useEffect(() => {
    void loadData()
  }, [loadData])

  // Real-time SSE subscription with Last-Event-ID replay on reconnect (I05)
  useEffect(() => {
    let active = true
    let controller: AbortController | null = null
    let reconnectTimer: number | null = null

    async function connect() {
      if (!active) return
      controller = new AbortController()
      const session = identitySession()
      const headers: Record<string, string> = { Accept: "text/event-stream" }
      if (session?.access_token) headers.Authorization = `Bearer ${session.access_token}`
      if (session?.tenant_id) headers["X-Tenant-ID"] = session.tenant_id
      if (lastEventIdRef.current) headers["Last-Event-ID"] = lastEventIdRef.current
      try {
        const res = await fetch("/api/contexts/stream", { headers, signal: controller.signal })
        if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`)
        if (active) setLiveConnected(true)
        const reader = res.body.getReader()
        const decoder = new TextDecoder("utf-8")
        let buf = ""
        while (active) {
          const { done, value } = await reader.read()
          if (done) break
          buf += decoder.decode(value, { stream: true })
          const blocks = buf.split("\n\n")
          buf = blocks.pop() ?? ""
          for (const block of blocks) {
            const idLine = block.split("\n").find((l) => l.startsWith("id:"))
            if (idLine) lastEventIdRef.current = idLine.slice(3).trim()
            if (block.includes("event: context.")) {
              void loadData()
            }
          }
        }
      } catch {
        // Reconnect below
      }
      if (active) {
        setLiveConnected(false)
        reconnectTimer = window.setTimeout(() => void connect(), 3000)
      }
    }

    void connect()
    return () => {
      active = false
      controller?.abort()
      if (reconnectTimer) window.clearTimeout(reconnectTimer)
    }
  }, [loadData])

  async function handleStatus(id: string, nextStatus: "processed" | "archived") {
    setBusyID(id)
    try {
      await projectClient.processContext(id, nextStatus)
      showToast({ kind: "success", message: nextStatus === "archived" ? (isZh ? "已归档" : "Archived") : (isZh ? "已标为已处理" : "Marked processed") })
      await loadData()
    } catch (cause) {
      showErrorToast(cause, isZh ? "更新状态失败" : "Status update failed")
    } finally {
      setBusyID("")
    }
  }

  async function handleConvert(item: ContextEntryItem) {
    setBusyID(item.id)
    try {
      await projectClient.convertContextToTodo(item.id, {
        title: item.title,
        objective: item.summary,
        priority: item.priority,
      })
      showToast({ kind: "success", message: isZh ? "已转为个人推进" : "Converted to todo" })
      await loadData()
      onConvertedToTodo?.()
    } catch (cause) {
      showErrorToast(cause, isZh ? "转为推进失败" : "Convert to todo failed")
    } finally {
      setBusyID("")
    }
  }

  async function submitCapture(event: FormEvent) {
    event.preventDefault()
    if (!sourceKey || !title.trim() || !summary.trim()) {
      setFormError(isZh ? "请选择同步源并填写标题与摘要" : "Source, title, and summary are required")
      return
    }
    setSaving(true)
    setFormError("")
    try {
      const idemKey = `manual-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
      await projectClient.ingestContext({
        source_key: sourceKey,
        idempotency_key: idemKey,
        title: title.trim(),
        summary: summary.trim(),
        kind,
        topic: topic.trim() || undefined,
        priority,
      })
      setCaptureOpen(false)
      setTitle("")
      setSummary("")
      setTopic("")
      await loadData()
    } catch (cause) {
      setFormError(cause instanceof Error ? cause.message : (isZh ? "录入失败" : "Capture failed"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="grid gap-5" data-list-page="contexts">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-64 max-w-full">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
            <Input
              aria-label={isZh ? "搜索上下文" : "Search contexts"}
              placeholder={isZh ? "搜索上下文标题、摘要或主题…" : "Search title, summary, topic…"}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="h-10 rounded-[10px] bg-card pl-9 text-sm"
            />
          </div>
          <Select value={statusFilter} onValueChange={(v) => setStatusFilter(v as ContextStatus | "all")}>
            <SelectTrigger aria-label={isZh ? "按处理状态筛选" : "Filter by status"} className="h-10 w-32 rounded-[10px] bg-card text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{isZh ? "全部状态" : "All"}</SelectItem>
              {CONTEXT_STATUSES.map((s) => (
                <SelectItem key={s} value={s}>{translate(locale, `context.status.${s}`)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={kindFilter} onValueChange={(v) => setKindFilter(v as ContextKind | "all")}>
            <SelectTrigger aria-label={isZh ? "按类型筛选" : "Filter by kind"} className="h-10 w-36 rounded-[10px] bg-card text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{isZh ? "全部类型" : "All kinds"}</SelectItem>
              {CONTEXT_KINDS.map((k) => (
                <SelectItem key={k} value={k}>{translate(locale, `context.kind.${k}`)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => void loadData()} className="h-10 rounded-[10px] gap-1.5">
            <RefreshCw className="size-4" aria-hidden="true" />
            <span>{isZh ? "刷新" : "Refresh"}</span>
          </Button>
          <Button type="button" onClick={() => { setFormError(""); setCaptureOpen(true) }} className="h-10 rounded-[10px] gap-1.5">
            <Plus className="size-4" aria-hidden="true" />
            <span>{isZh ? "录入消息" : "Log Message"}</span>
          </Button>
        </div>
      </div>

      <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
        <div className="flex items-center justify-between border-b border-border bg-secondary/60 px-5 py-3 text-xs font-semibold text-muted-foreground">
          <div className="flex items-center gap-2.5">
            <span>{isZh ? `共 ${total} 条实时消息` : `${total} synced messages`}</span>
            <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${liveConnected ? "bg-emerald-500/12 text-emerald-700" : "bg-secondary text-muted-foreground"}`}>
              <span className={`size-1.5 rounded-full ${liveConnected ? "bg-emerald-500" : "bg-muted-foreground/50"}`} />
              {liveConnected ? (isZh ? "实时推送中" : "Live") : (isZh ? "重连中…" : "Reconnecting")}
            </span>
          </div>
          <div className="flex items-center gap-2">
            {total > 20 && (
              <>
                <Button type="button" variant="outline" size="sm" className="h-7 rounded-lg px-2 text-xs" disabled={offset === 0} onClick={() => setOffset((v) => Math.max(0, v - 20))}>
                  {isZh ? "上一页" : "Prev"}
                </Button>
                <span className="tabular-nums">{Math.floor(offset / 20) + 1} / {Math.max(1, Math.ceil(total / 20))}</span>
                <Button type="button" variant="outline" size="sm" className="h-7 rounded-lg px-2 text-xs" disabled={offset + 20 >= total} onClick={() => setOffset((v) => v + 20)}>
                  {isZh ? "下一页" : "Next"}
                </Button>
              </>
            )}
            <span>{isZh ? "按同步时间倒序" : "Newest first"}</span>
          </div>
        </div>

        {loading ? (
          <div className="grid gap-3 p-5">
            <Skeleton className="h-16 w-full rounded-[10px]" />
            <Skeleton className="h-16 w-full rounded-[10px]" />
          </div>
        ) : items.length === 0 ? (
          <div className="grid justify-items-center gap-3 px-6 py-12 text-center">
            <Inbox className="size-8 text-muted-foreground/60" aria-hidden="true" />
            <p className="text-sm font-semibold text-foreground">{isZh ? "暂无待处理消息" : "No pending messages"}</p>
            <p className="max-w-md text-sm text-muted-foreground">
              {isZh ? "外部 Agent 上报的进展、阻塞、邮件或会邀线索会实时汇聚到这里，支持一键转为个人推进。" : "Progress updates, blockers, emails, and invite leads pushed by external agents appear here."}
            </p>
          </div>
        ) : (
          <div className="divide-y divide-border">
            {items.map((item) => (
              <div key={item.id} className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-start sm:justify-between">
                <div className="grid min-w-0 gap-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold text-foreground">{item.title}</span>
                    <Badge variant="outline" className="rounded-full border-primary/20 bg-accent text-xs font-semibold text-primary">
                      {translate(locale, `context.kind.${item.kind}`)}
                    </Badge>
                    <Badge variant="outline" className="rounded-full text-xs">
                      {translate(locale, `context.status.${item.status}`)}
                    </Badge>
                    {item.source_name ? (
                      <span className="text-xs font-medium text-muted-foreground">{item.source_name}</span>
                    ) : null}
                  </div>
                  <p className="text-sm text-muted-foreground">{item.summary}</p>
                  <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground tabular-nums">
                    <span>{formatLocalDateTime(item.synced_at, locale)}</span>
                    {item.topic ? <span>#{item.topic}</span> : null}
                  </div>
                </div>

                <div className="flex shrink-0 flex-wrap items-center gap-2">
                  {item.status !== "archived" && !item.linked_todo_id ? (
                    <Button
                      type="button"
                      size="sm"
                      disabled={busyID === item.id}
                      onClick={() => void handleConvert(item)}
                      className="h-9 rounded-[10px] gap-1.5"
                    >
                      <ArrowRightCircle className="size-4" aria-hidden="true" />
                      <span>{isZh ? "转为 Todo" : "Convert to Todo"}</span>
                    </Button>
                  ) : null}
                  {item.status === "active" ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busyID === item.id}
                      onClick={() => void handleStatus(item.id, "processed")}
                      className="h-9 rounded-[10px] gap-1"
                    >
                      <Check className="size-3.5" aria-hidden="true" />
                      <span>{isZh ? "已处理" : "Processed"}</span>
                    </Button>
                  ) : null}
                  {item.status !== "archived" ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busyID === item.id}
                      onClick={() => void handleStatus(item.id, "archived")}
                      className="h-9 rounded-[10px] gap-1"
                    >
                      <Archive className="size-3.5" aria-hidden="true" />
                      <span>{isZh ? "归档" : "Archive"}</span>
                    </Button>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      <Dialog open={captureOpen} onOpenChange={setCaptureOpen}>
        <DialogContent className="flex max-h-[85vh] flex-col overflow-hidden rounded-[18px] p-0 sm:max-w-[540px]" data-list-dialog="context-capture">
          <DialogHeader className="border-b border-border px-6 py-4">
            <DialogTitle className="flex items-center gap-1.5">
              <span>{isZh ? "录入工作上下文" : "Capture Work Context"}</span>
              <HelpTip
                label={isZh ? "录入工作上下文" : "Capture Work Context"}
                text={isZh ? "手动补充或模拟外部 Agent 上报一条结构化工作上下文。" : "Manually record or simulate an external-agent context sync entry."}
              />
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={submitCapture} className="flex min-h-0 flex-1 flex-col">
            <div className="grid gap-4 overflow-y-auto px-6 py-5" data-dialog-scroll-body="true">
              {formError ? <p className="error-banner" role="alert">{formError}</p> : null}
              <div className="grid gap-2">
                <Label>{isZh ? "外部同步源" : "Context source"}</Label>
                <Select value={sourceKey} onValueChange={setSourceKey}>
                  <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm">
                    <SelectValue placeholder={isZh ? "请先在外部同步源中创建来源" : "Create a source first"} />
                  </SelectTrigger>
                  <SelectContent>
                    {sources.map((s) => (
                      <SelectItem key={s.id} value={s.source_key}>{s.name} ({s.source_key})</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="ctx-title">{isZh ? "标题" : "Title"}</Label>
                <Input id="ctx-title" value={title} onChange={(e) => setTitle(e.target.value)} className="h-[42px] rounded-[10px] bg-card text-sm" />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="ctx-summary">{isZh ? "上下文摘要" : "Summary"}</Label>
                <Textarea id="ctx-summary" rows={3} value={summary} onChange={(e) => setSummary(e.target.value)} className="rounded-[10px] bg-card text-sm" />
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid gap-2">
                  <Label>{isZh ? "类型" : "Kind"}</Label>
                  <Select value={kind} onValueChange={(v) => setKind(v as ContextKind)}>
                    <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      {CONTEXT_KINDS.map((k) => (
                        <SelectItem key={k} value={k}>{translate(locale, `context.kind.${k}`)}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-2">
                  <Label>{isZh ? "优先级" : "Priority"}</Label>
                  <Select value={priority} onValueChange={(v) => setPriority(v as PriorityLevel)}>
                    <SelectTrigger className="h-[42px] rounded-[10px] bg-card text-sm"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      {PRIORITIES.map((p) => (
                        <SelectItem key={p} value={p}>{translate(locale, `priority.${p}`)}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="grid gap-2">
                <div className="flex items-center gap-1">
                  <Label htmlFor="ctx-topic">{isZh ? "主题标签" : "Topic"}</Label>
                  <HelpTip
                    label={isZh ? "主题标签" : "Topic"}
                    text={isZh ? "可选，用于按主题归类和检索上下文条目。" : "Optional tag used to group and search synced context entries."}
                  />
                </div>
                <Input id="ctx-topic" value={topic} onChange={(e) => setTopic(e.target.value)} className="h-[42px] rounded-[10px] bg-card text-sm" />
              </div>
            </div>
            <DialogFooter className="border-t border-border bg-card px-6 py-4 gap-2" data-dialog-fixed-actions="true">
              <Button type="button" variant="outline" onClick={() => setCaptureOpen(false)} className="rounded-[10px]">
                {isZh ? "取消" : "Cancel"}
              </Button>
              <Button type="submit" disabled={saving || sources.length === 0} className="rounded-[10px]">
                {saving ? (isZh ? "提交中…" : "Submitting…") : (isZh ? "提交同步" : "Submit")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
