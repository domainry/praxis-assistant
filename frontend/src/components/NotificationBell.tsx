import { useCallback, useEffect, useMemo, useState } from "react"
import { AlertTriangle, Bell, Check, CheckCheck, CheckCircle2, Play, RefreshCw } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { showErrorToast, showToast } from "@/components/ToastHost"
import { workClient, type NotificationInboxItem } from "@/work-client"

const READ_STORAGE_PREFIX = "praxis.notifications.read.v2."

function storageKey(scope: string): string {
  return READ_STORAGE_PREFIX + (scope || "anonymous")
}

function loadReadIDs(scope: string): Record<string, number> {
  if (typeof window === "undefined") return {}
  try {
    const raw = window.localStorage.getItem(storageKey(scope))
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === "object" ? parsed : {}
  } catch {
    return {}
  }
}

function saveReadIDs(scope: string, map: Record<string, number>) {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(storageKey(scope), JSON.stringify(map))
  } catch {
    // Ignore quota errors
  }
}

export function NotificationBell({
  accountScope,
  onNavigate,
}: {
  accountScope: string
  onNavigate: (target: "todos" | "context") => void
}) {
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<NotificationInboxItem[]>([])
  const [readMap, setReadMap] = useState<Record<string, number>>(() => loadReadIDs(accountScope))
  const [onlyUnread, setOnlyUnread] = useState(false)
  const [loading, setLoading] = useState(false)
  const [sweeping, setSweeping] = useState(false)
  const [sweepMsg, setSweepMsg] = useState("")

  useEffect(() => {
    setReadMap(loadReadIDs(accountScope))
  }, [accountScope])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await workClient.listNotificationInbox()
      setItems(res.items ?? [])
    } catch {
      // Keep previous list on transient failure
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load, accountScope])

  const isUnread = useCallback(
    (item: NotificationInboxItem) => {
      if (item.read) return false
      const readAt = readMap[item.id]
      if (!readAt) return true
      return (item.updated_at ?? 0) > readAt
    },
    [readMap],
  )

  const unreadCount = useMemo(() => items.filter(isUnread).length, [items, isUnread])
  const visibleItems = useMemo(
    () => (onlyUnread ? items.filter(isUnread) : items),
    [items, onlyUnread, isUnread],
  )

  function markRead(id: string) {
    const next = { ...readMap, [id]: Date.now() }
    setReadMap(next)
    saveReadIDs(accountScope, next)
    setItems((prev) => prev.map((it) => (it.id === id ? { ...it, read: true } : it)))
    void workClient.markNotificationInboxRead([id]).catch(() => {})
  }

  function markAllRead() {
    const now = Date.now()
    const next = { ...readMap }
    const ids: string[] = []
    for (const item of items) {
      next[item.id] = now
      ids.push(item.id)
    }
    setReadMap(next)
    saveReadIDs(accountScope, next)
    setItems((prev) => prev.map((it) => ({ ...it, read: true })))
    if (ids.length > 0) {
      void workClient.markNotificationInboxRead(ids).catch(() => {})
    }
  }

  async function runSweep() {
    setSweeping(true)
    setSweepMsg("")
    try {
      const res = await workClient.sweepOverdueTodos()
      showToast({ kind: "success", message: `巡检完成：${res.overdue_count} 条逾期` })
      await load()
    } catch (cause) {
      showErrorToast(cause, "巡检失败")
    } finally {
      setSweeping(false)
    }
  }

  return (
    <Popover open={open} onOpenChange={(next) => { setOpen(next); if (next) void load() }}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label="提醒收件箱"
          className="relative h-9 gap-1.5 rounded-full px-3 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
        >
          <Bell className="size-4 shrink-0" aria-hidden="true" />
          <span>提醒</span>
          {unreadCount > 0 && (
            <span className="inline-flex min-w-5 items-center justify-center rounded-full bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-bold text-amber-700">
              {unreadCount}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" side="bottom" sideOffset={8} className="w-96 p-0">
        <div className="flex items-center justify-between border-b border-border px-4 py-3">
          <strong className="text-xs font-bold text-foreground">
            实时提醒（未读 {unreadCount} / 共 {items.length}）
          </strong>
          <div className="flex items-center gap-1">
            {unreadCount > 0 && (
              <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={markAllRead}>
                <CheckCheck className="mr-1 size-3" aria-hidden="true" />
                全部已读
              </Button>
            )}
            <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" disabled={sweeping} onClick={() => void runSweep()}>
              <Play className="mr-1 size-3" aria-hidden="true" />
              {sweeping ? "巡检中" : "立即巡检"}
            </Button>
            <Button type="button" variant="ghost" size="icon" className="size-7" aria-label="刷新提醒" onClick={() => void load()}>
              <RefreshCw className={`size-3.5 ${loading ? "animate-spin" : ""}`} />
            </Button>
          </div>
        </div>
        <div className="flex items-center justify-between border-b border-border bg-secondary/30 px-4 py-1.5 text-[11px] text-muted-foreground">
          <span>定时计划：每日 09:00 (Asia/Shanghai)</span>
          <button
            type="button"
            className="font-medium text-primary hover:underline"
            onClick={() => setOnlyUnread((v) => !v)}
          >
            {onlyUnread ? "显示全部" : "仅看未读"}
          </button>
        </div>
        {sweepMsg && <p className="border-b border-border bg-secondary/40 px-4 py-1.5 text-[11px] text-muted-foreground">{sweepMsg}</p>}
        <div className="max-h-80 divide-y divide-border overflow-y-auto">
          {visibleItems.length === 0 ? (
            <div className="grid justify-items-center gap-1.5 px-4 py-8 text-center">
              <CheckCircle2 className="size-6 text-emerald-600/70" aria-hidden="true" />
              <p className="text-xs font-medium text-foreground">
                {onlyUnread ? "没有未读提醒" : "当前没有卡点或逾期提醒"}
              </p>
            </div>
          ) : (
            visibleItems.map((item) => {
              const unread = isUnread(item)
              return (
                <div
                  key={item.id}
                  className={`flex items-start justify-between gap-2 px-4 py-3 transition-colors hover:bg-secondary/50 ${unread ? "bg-amber-500/[0.04]" : "opacity-75"}`}
                >
                  <button
                    type="button"
                    className="grid min-w-0 flex-1 gap-1 text-left"
                    onClick={() => {
                      markRead(item.id)
                      onNavigate(item.target_type === "context" ? "context" : "todos")
                      setOpen(false)
                    }}
                  >
                    <div className="flex min-w-0 items-center gap-1.5 text-xs font-semibold text-foreground">
                      <AlertTriangle className="size-3.5 shrink-0 text-amber-600" aria-hidden="true" />
                      <span className="min-w-0 truncate">{item.title}</span>
                      {unread && <span className="size-1.5 shrink-0 rounded-full bg-amber-600" aria-label="未读" />}
                    </div>
                    <p className="line-clamp-2 text-xs text-muted-foreground">{item.body}</p>
                  </button>
                  {unread && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="size-7 shrink-0 text-muted-foreground hover:text-foreground"
                      aria-label="标为已读"
                      onClick={() => markRead(item.id)}
                    >
                      <Check className="size-3.5" />
                    </Button>
                  )}
                </div>
              )
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
