import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { formatRecordingDate } from "@/lib/time"
import { projectClient, ProjectClientError, type DirectoryEntry, type DirectoryPage, type Occasion } from "./project-client"

export type DirectoryLoader<T> = (page: number, search: string, signal: AbortSignal) => Promise<DirectoryPage<T>>

export const loadScenes: DirectoryLoader<DirectoryEntry> = (page, search, signal) => projectClient.directory("scenes", page, search, signal)
export const loadContacts: DirectoryLoader<DirectoryEntry> = (page, search, signal) => projectClient.directory("contacts", page, search, signal, true)
export const loadContactDirectory: DirectoryLoader<DirectoryEntry> = (page, search, signal) => projectClient.directory("contacts", page, search, signal)
export const loadOccasions: DirectoryLoader<Occasion> = (page, search, signal) => projectClient.occasions(page, search, signal)
export const nameOf = (entry: DirectoryEntry) => entry.name
export const hasDirectoryItems = (page: DirectoryPage<unknown>) => page.items.length > 0
export function contactLabel(entry: DirectoryEntry) {
  if (entry.status === "archived") return `${entry.name} · 已停用`
  if (entry.status === "deleting") return `${entry.name} · 清理中`
  return entry.name
}
export const titleOf = (entry: Occasion) => entry.title
export function occasionOptionLabel(entry: Occasion) {
  return [entry.title, formatRecordingDate(entry.starts_at), entry.location].filter(Boolean).join(" · ")
}

export function useDirectoryPage<Page extends DirectoryPage<unknown>>(
  load: (page: number, search: string, signal: AbortSignal) => Promise<Page>, page: number, search: string, revision: number, enabled = true,
  { refreshOnForeground = false, refreshWhile }: {
    refreshOnForeground?: boolean
    refreshWhile?: (value: Page) => boolean
  } = {},
) {
  const [value, setValue] = useState<Page>()
  const [error, setError] = useState("")
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!enabled) return
    let previousRead: AbortController | undefined
    let timer: number | undefined
    let polling = false
    let retryAfter = 0
    const followVisibility = refreshOnForeground || !!refreshWhile

    function read(background = false) {
      window.clearTimeout(timer)
      if (background && retryAfter > Date.now()) {
        timer = window.setTimeout(() => read(true), Math.min(2 ** 31 - 1, retryAfter - Date.now()))
        return
      }
      previousRead?.abort()
      const controller = new AbortController()
      previousRead = controller
      const signal = refreshWhile ? AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]) : controller.signal
      void load(page, search, signal).then((data) => {
        if (controller.signal.aborted) return
        polling = refreshWhile?.(data) ?? false
        setValue(data)
        setError("")
      }).catch((cause: unknown) => {
        if (controller.signal.aborted) return
        if (cause instanceof ProjectClientError && (cause.status === 429 || cause.status === 503)) {
          retryAfter = cause.retryAfterAt ?? 0
          if (refreshWhile && retryAfter > Date.now()) polling = true
        }
        const unavailable = cause instanceof ProjectClientError && [401, 403, 404].includes(cause.status)
        if (unavailable) {
          polling = false
          setValue(undefined)
        } else if (background && polling) {
          return
        }
        setError(cause instanceof Error ? cause.message : "暂时无法载入。")
      }).finally(() => {
        if (polling && !document.hidden && !controller.signal.aborted) {
          timer = window.setTimeout(() => { read(true) }, 3000)
        }
      })
    }
    function refreshWhenVisible() {
      window.clearTimeout(timer)
      if (!document.hidden) read(true)
    }
    setValue(undefined)
    setError("")
    read()
    if (followVisibility) document.addEventListener("visibilitychange", refreshWhenVisible)
    return () => {
      previousRead?.abort()
      window.clearTimeout(timer)
      if (followVisibility) document.removeEventListener("visibilitychange", refreshWhenVisible)
    }
  }, [load, page, search, revision, enabled, attempt, refreshOnForeground, refreshWhile])
  return { value, error, reload: () => setAttempt((current) => current + 1) }
}

export function useDirectoryCommand() {
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const pending = useRef<{ fingerprint: string; key: string } | undefined>(undefined)
  const executing = useRef(false)

  async function run<T>(fingerprint: string, command: (key: string) => Promise<T>) {
    if (executing.current) return undefined
    executing.current = true
    setBusy(true)
    setError("")
    if (pending.current?.fingerprint !== fingerprint) pending.current = { fingerprint, key: crypto.randomUUID() }
    try {
      const value = await command(pending.current.key)
      pending.current = undefined
      return value
    } catch (cause: unknown) {
      setError(cause instanceof Error ? cause.message : "暂时无法保存。")
      return undefined
    } finally {
      executing.current = false
      setBusy(false)
    }
  }

  return { run, busy, error }
}

export function DirectoryPagination({ page, hasNext, change, label }: {
  page: number; hasNext: boolean; change: (page: number) => void; label: string
}) {
  if (page === 1 && !hasNext) return null
  return <nav className="directory-pages" aria-label={label}>
    <Button type="button" variant="outline" size="sm" disabled={page === 1} onClick={() => change(page - 1)}>上一页</Button>
    <span>第 {page} 页</span>
    <Button type="button" variant="outline" size="sm" disabled={!hasNext} onClick={() => change(page + 1)}>下一页</Button>
  </nav>
}

export function DirectoryPicker<T extends { id: string }>({
  label, selected, load, labelFor, pick, revision = 0, disabled = false, clear, clearLabel = "清除选择",
}: {
  label: string; selected?: T; load: DirectoryLoader<T>; labelFor: (item: T) => string
  pick: (item: T) => void; revision?: number; disabled?: boolean; clear?: () => void; clearLabel?: string
}) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const [query, setQuery] = useState("")
  const [page, setPage] = useState(1)
  const visible = open && !disabled
  const { value, error, reload } = useDirectoryPage(load, page, query, revision, visible)

  useEffect(() => {
    if (!visible) return
    const timeout = window.setTimeout(() => {
      setPage(1)
      setQuery(search.trim())
    }, 200)
    return () => window.clearTimeout(timeout)
  }, [search, visible])

  return <Popover open={visible} onOpenChange={setOpen}>
    <div className="directory-picker">
      <div className="capture-actions">
        <PopoverTrigger asChild><Button type="button" variant="outline" disabled={disabled}>{label}</Button></PopoverTrigger>
        {selected && <span className="muted directory-picker-selection">{labelFor(selected)}</span>}
        {clear && selected && <Button type="button" variant="ghost" disabled={disabled} onClick={clear}>{clearLabel}</Button>}
      </div>
    </div>
    <PopoverContent align="start" sideOffset={6} collisionPadding={12} aria-label={label} className="directory-picker-panel p-3">
      <Input aria-label={`搜索${label}`} placeholder="按名称搜索" value={search} onChange={(event) => setSearch(event.target.value)} />
      {error ? <div className="capture-feedback" role="alert"><span>{error}</span><Button type="button" variant="outline" onClick={reload}>重新加载</Button></div>
        : !value ? <p className="muted" role="status">正在加载…</p>
        : <>
          {value.items.length ? <ul>{value.items.map((item) => {
            const optionLabel = labelFor(item)
            return <li key={item.id}>
              <Button type="button" variant={item.id === selected?.id ? "secondary" : "ghost"} title={optionLabel}
                className="h-auto min-h-10 w-full min-w-0 justify-start whitespace-normal text-left"
                onClick={() => { pick(item); setOpen(false) }}>
                <span className="directory-picker-option">{optionLabel}</span>
              </Button>
            </li>
          })}</ul> : <p className="muted">没有匹配的记录。</p>}
          <DirectoryPagination page={page} hasNext={value.has_next} change={setPage} label={`${label}分页`} />
        </>}
    </PopoverContent>
  </Popover>
}
