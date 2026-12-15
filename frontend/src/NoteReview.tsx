import { useCallback, useEffect, useState } from "react"
import { ChevronDown, Download } from "lucide-react"
import { Button } from "@/components/ui/button"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import { loadRecordingHighlights, removeRecordingHighlight, subscribeRecordingHighlights, syncRecordingHighlightsFromServer, type RecordingHighlight } from "@/lib/recording-highlights"
import { buildPseudonymMap, redactText } from "@/lib/redaction"
import { DirectoryPagination, hasDirectoryItems, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { NoteEntryForm, noteKindLabels } from "./NoteEntryForm"
import { NoteGeneration } from "./NoteGeneration"
import { projectClient, type NoteEntry } from "./project-client"
import { workClient } from "./work-client"

const statusLabels: Record<NoteEntry["status"], string> = { draft: "待确认草稿", confirmed: "用户确认", edited: "用户修改" }

export function NoteReview({ recording, revision, ready, seek, changed, tasks, onSummaryReady }: {
  tasks: boolean
  onSummaryReady?: (available: boolean) => void
  recording: string
  revision: number
  ready: boolean
  seek: (ms: number, segment: string) => void
  changed: () => void
}) {
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState<{ entry: NoteEntry; mode: "review" | "remove" }>()
  const [reviewNotice, setReviewNotice] = useState("")
  const [copiedNotice, setCopiedNotice] = useState("")
  const [redactExport, setRedactExport] = useState(true)
  const [includeDraftsInExport, setIncludeDraftsInExport] = useState(true)
  const [customMaskInput, setCustomMaskInput] = useState("")
  const [exportPreview, setExportPreview] = useState<{ text: string; scopeLabel: string; count: number } | null>(null)
  const [promotedTodos, setPromotedTodos] = useState<Record<string, boolean>>({})
  const [promotingId, setPromotingId] = useState<string | null>(null)
  const [inlineEdit, setInlineEdit] = useState<{ id: string; text: string } | null>(null)
  const [highlights, setHighlights] = useState<RecordingHighlight[]>(() => loadRecordingHighlights(recording))
  const command = useDirectoryCommand()

  useEffect(() => {
    setHighlights(loadRecordingHighlights(recording))
    void syncRecordingHighlightsFromServer(recording).then(setHighlights)
    return subscribeRecordingHighlights(recording, () => setHighlights(loadRecordingHighlights(recording)))
  }, [recording])
  const load = useCallback((page: number, _search: string, signal: AbortSignal) =>
    projectClient.noteEntries(recording, tasks, page, signal), [recording, tasks])
  const entries = useDirectoryPage(load, page, "", revision, true, { refreshWhile: hasDirectoryItems })
  const current = editing && entries.value?.items.find((entry) => entry.id === editing.entry.id)
  const invalidReview = !!editing && !!entries.value && (!current || current.revision !== editing.entry.revision ||
    current.assignee_id !== editing.entry.assignee_id || !(editing.mode === "review" ? current.can_review : current.can_remove))

  useEffect(() => {
    if (!invalidReview) return
    setEditing(undefined)
    setReviewNotice("条目已更新，请重新打开后核对。")
  }, [invalidReview])

  useEffect(() => {
    if (!tasks && entries.value) onSummaryReady?.(entries.value.items.length > 0)
  }, [tasks, entries.value, onSummaryReady])

  function saved() {
    setEditing(undefined)
    changed()
  }
  async function remove(entry: NoteEntry) {
    const result = await command.run(`${entry.id}-${entry.revision}`, (key) => projectClient.removeNoteEntry(recording, entry, key))
    if (result) {
      setPage(1)
      saved()
    }
  }

  async function promoteToPersonalTodo(entry: NoteEntry) {
    setPromotingId(entry.id)
    setReviewNotice("")
    try {
      await workClient.createTodo({
        title: entry.text.slice(0, 200),
        objective: entry.assignee_name ? `来自录音待办（原负责人：${entry.assignee_name}）` : "来自录音待办",
        priority: "normal",
        source_recording_id: recording,
        source_action_item_id: entry.id,
        due_at: entry.due_at ?? null,
      })
      setPromotedTodos((prev) => ({ ...prev, [entry.id]: true }))
      setReviewNotice("已一键加入「个人待办」。")
    } catch (cause) {
      setReviewNotice(cause instanceof Error ? cause.message : "加入个人待办失败，请重试。")
    } finally {
      setPromotingId(null)
    }
  }

  async function buildNotesExport(): Promise<{ text: string; scopeLabel: string; count: number } | null> {
    const allItems: NoteEntry[] = []
    let p = 1
    const controller = new AbortController()
    while (p <= 20) {
      const res = await projectClient.noteEntries(recording, tasks, p, controller.signal)
      allItems.push(...(res.items ?? []))
      if (!res.has_next) break
      p += 1
    }
    const filtered = allItems
      .filter((entry) => includeDraftsInExport || entry.status !== "draft")
      .sort((a, b) => a.start_ms - b.start_ms)

    if (filtered.length === 0) {
      setCopiedNotice(includeDraftsInExport ? "当前没有可导出的条目" : "当前没有已确认条目（可勾选「含草稿」后导出）")
      return null
    }
    const personNames = filtered.map((e) => e.assignee_name).filter((n): n is string => Boolean(n))
    const customTerms = customMaskInput.split(/[,，\n]/).map((s) => s.trim()).filter(Boolean)
    const pseudonyms = buildPseudonymMap(personNames)
    const redactionOptions = { enabled: redactExport, personNames, customTerms }

    const scopeLabel = includeDraftsInExport ? `全部条目（含草稿，共 ${filtered.length} 条）` : `已确认条目（共 ${filtered.length} 条）`
    const modeLabel = redactExport ? "已执行文本规则脱敏" : "原文内容（未脱敏）"
    const header = `## ${tasks ? "行动待办" : "录音摘要"}（${modeLabel}）\n范围：${scopeLabel}\n`
    const body = filtered.map((entry) => {
      const prefix = entry.kind === "task" ? "- [ ] " : "- "
      const rawLine = entry.kind === "task" && entry.assignee_name ? `${entry.text}（@${entry.assignee_name}）` : entry.text
      const processed = redactText(rawLine, redactionOptions, pseudonyms).text
      return `${prefix}${processed}`
    }).join("\n")
    return { text: header + "\n" + body, scopeLabel, count: filtered.length }
  }

  async function previewOrCopyNotes(copyNow: boolean) {
    setCopiedNotice("")
    try {
      const built = await buildNotesExport()
      if (!built) return
      setExportPreview(built)
      if (!copyNow) return
      if (!navigator.clipboard?.writeText) {
        setCopiedNotice("剪贴板不可用，请从下方预览区手动复制或检查浏览器权限")
        return
      }
      await navigator.clipboard.writeText(built.text)
      setCopiedNotice(redactExport ? `已复制脱敏摘要（${built.count} 条）` : `已复制原文摘要（${built.count} 条，未脱敏）`)
      window.setTimeout(() => setCopiedNotice(""), 3000)
    } catch (cause) {
      setCopiedNotice(cause instanceof Error ? `导出失败：${cause.message}` : "剪贴板写入被拒绝，请重试或从预览区复制")
    }
  }

  async function saveInlineEdit(entry: NoteEntry) {
    if (!inlineEdit || inlineEdit.id !== entry.id) return
    const nextText = inlineEdit.text.trim()
    if (!nextText || nextText === entry.text) {
      setInlineEdit(null)
      return
    }
    const result = await command.run(`inline-${entry.id}-${entry.revision}`, (key) =>
      projectClient.reviewNoteEntry(recording, entry, {
        text: nextText,
        assignee_id: entry.assignee_id,
        due_at: entry.due_at,
      }, key),
    )
    if (result) {
      setInlineEdit(null)
      saved()
    }
  }

  return <section className="directory-detail note-review" aria-label={tasks ? "待办事项" : "录音摘要"}>
    <NoteGeneration recording={recording} completed={() => { setEditing(undefined); setPage(1); changed() }} />
    {!tasks && !!entries.value?.items.length && <details className="note-export">
      <summary><Download size={15} />导出摘要<ChevronDown size={14} /></summary>
      <div className="flex flex-wrap items-center gap-3 pt-3">
        <label className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
          <input type="checkbox" checked={redactExport} onChange={(e) => setRedactExport(e.target.checked)} />
          <span>规则脱敏</span>
        </label>
        <label className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
          <input type="checkbox" checked={includeDraftsInExport} onChange={(e) => setIncludeDraftsInExport(e.target.checked)} />
          <span>含草稿</span>
        </label>
        <input
          type="text"
          aria-label="人工补遮敏感词"
          placeholder="补遮词（逗号分隔）"
          value={customMaskInput}
          onChange={(e) => setCustomMaskInput(e.target.value)}
          className="h-8 w-36 rounded-md border border-border bg-card px-2 text-xs"
        />
        <Button type="button" size="sm" variant="ghost" disabled={!entries.value?.items.length} onClick={() => void previewOrCopyNotes(false)}>
          预览导出
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={!entries.value?.items.length} onClick={() => void previewOrCopyNotes(true)}>
          {redactExport ? "复制脱敏摘要" : "复制原文摘要"}
        </Button>
        {copiedNotice && <span className="muted text-xs" role="status">{copiedNotice}</span>}
      </div>
    </details>}
    {!tasks && exportPreview && (
      <div className="mb-3 grid gap-2 rounded-xl border border-border bg-secondary/35 p-3.5 text-xs" role="region" aria-label="摘要导出预览">
        <div className="flex items-center justify-between gap-2">
          <strong className="text-foreground">导出预览 · {exportPreview.scopeLabel}</strong>
          <Button type="button" size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={() => setExportPreview(null)}>收起预览</Button>
        </div>
        <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-lg border border-border bg-card p-2.5 text-xs text-foreground">{exportPreview.text}</pre>
      </div>
    )}
    {highlights.length > 0 && (
      <div className="highlight-bookmark-bar" aria-label="录音重点星标">
        <span className="text-xs font-semibold text-foreground">★ 录音重点：</span>
        {highlights.map((item) => (
          <span key={item.id} className="highlight-bookmark-pill">
            <button type="button" className="cursor-pointer font-medium" disabled={!ready} onClick={() => seek(item.atMS, "")}>
              {formatDuration(item.atMS, true)}{item.note ? ` · ${item.note}` : ""}
            </button>
            <button
              type="button"
              aria-label={`移除重点 ${formatDuration(item.atMS, true)}`}
              className="ml-1 opacity-70 hover:opacity-100"
              onClick={() => setHighlights(removeRecordingHighlight(recording, item.id))}
            >
              ×
            </button>
          </span>
        ))}
      </div>
    )}
    {reviewNotice && <p className="muted" role="status">{reviewNotice}</p>}
    {entries.error ? <div className="capture-feedback" role="alert"><span>{entries.error}</span>
      <Button type="button" variant="outline" onClick={entries.reload}>重新读取摘要</Button>
    </div> : !entries.value ? <p className="muted" role="status">正在读取摘要…</p>
      : <>
        {entries.value.items.length === 0 ? <p className="note-empty">{tasks ? "还没有待办。" : "还没有摘要。"}可在转录中点「更多」添加笔记草稿。</p>
          : <ul className="directory-list" aria-label={tasks ? "录音待办" : "录音要点与结论"}>
            {entries.value.items.map((entry) => {
              const open = editing?.entry.id === entry.id && !invalidReview ? editing : undefined
              return <li key={entry.id}>
                <div className="person-memory-entry">
                  <p className="muted">{noteKindLabels[entry.kind]} · {statusLabels[entry.status]}</p>
                  {entry.draft_origin === "model" && <p className="muted">模型生成{entry.draft_model && ` · ${entry.draft_model}`}</p>}
                  {inlineEdit?.id === entry.id ? (
                    <div className="grid gap-2 py-1">
                      <textarea
                        className="w-full rounded-lg border border-primary/50 bg-background px-3 py-2 text-sm text-foreground focus:outline-none focus:ring-2 focus:ring-primary/30"
                        rows={2}
                        aria-label="行内编辑摘要正文"
                        value={inlineEdit.text}
                        onChange={(event) => setInlineEdit({ id: entry.id, text: event.target.value })}
                        onKeyDown={(event) => {
                          if (event.key === "Escape") setInlineEdit(null)
                          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
                            event.preventDefault()
                            void saveInlineEdit(entry)
                          }
                        }}
                      />
                      <div className="flex items-center gap-2">
                        <Button type="button" size="sm" disabled={command.busy} onClick={() => void saveInlineEdit(entry)}>保存修改</Button>
                        <Button type="button" size="sm" variant="ghost" onClick={() => setInlineEdit(null)}>取消</Button>
                      </div>
                    </div>
                  ) : (
                    <p
                      className={entry.can_review ? "person-memory-content cursor-text rounded px-1 -mx-1 hover:bg-muted/60" : "person-memory-content"}
                      title={entry.can_review ? "点击直接行内编辑" : undefined}
                      onClick={() => { if (entry.can_review && !open) setInlineEdit({ id: entry.id, text: entry.text }) }}
                    >
                      {entry.text}
                    </p>
                  )}
                  {entry.kind === "task" && <p className="muted">
                    {entry.assignee_name || "负责人待定"}{entry.due_at ? ` · 截止 ${formatRecordingDate(entry.due_at)}` : ""}
                  </p>}
                  {entry.source_changed && <p className="muted">来源发言已变更，需重新核对。</p>}
                  <div className="capture-actions">
                    <Button type="button" size="sm" variant="outline" disabled={!ready} onClick={() => seek(entry.start_ms, entry.segment_id)}>
                      回听来源 {formatDuration(entry.start_ms, true)}
                    </Button>
                    {entry.kind === "task" && (
                      <Button
                        type="button"
                        size="sm"
                        variant={promotedTodos[entry.id] ? "secondary" : "outline"}
                        disabled={promotingId === entry.id || promotedTodos[entry.id]}
                        onClick={() => void promoteToPersonalTodo(entry)}
                      >
                        {promotedTodos[entry.id] ? "已加入个人 Todo" : promotingId === entry.id ? "添加中…" : "转为个人 Todo"}
                      </Button>
                    )}
                    {entry.can_review && !open && <Button type="button" size="sm" variant="ghost" disabled={command.busy}
                      onClick={() => { setReviewNotice(""); setEditing({ entry, mode: "review" }) }}>{entry.status === "draft" ? "核对并确认" : "修改条目"}</Button>}
                    {entry.can_remove && !open && <Button type="button" size="sm" variant="ghost" disabled={command.busy}
                      onClick={() => { setReviewNotice(""); setEditing({ entry, mode: "remove" }) }}>删除条目</Button>}
                  </div>
                  {open?.mode === "review" && <NoteEntryForm recording={recording} entry={open.entry} revision={revision}
                    submit={(_kind, values, key) => projectClient.reviewNoteEntry(recording, open.entry, values, key)} saved={saved} close={() => setEditing(undefined)} />}
                  {open?.mode === "remove" && <section className="directory-form" aria-label="确认删除笔记条目">
                    <p>删除这条笔记条目的正文。此操作无法撤销。</p>
                    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
                    <div className="capture-actions">
                      <Button type="button" size="sm" variant="destructive" disabled={command.busy} onClick={() => { void remove(open.entry) }}>确认删除</Button>
                      <Button type="button" size="sm" variant="outline" disabled={command.busy} onClick={() => setEditing(undefined)}>取消</Button>
                    </div>
                  </section>}
                </div>
              </li>
            })}
          </ul>}
        <DirectoryPagination page={page} hasNext={entries.value.has_next} change={(value) => { setEditing(undefined); setPage(value) }} label="笔记条目分页" />
      </>}
  </section>
}
