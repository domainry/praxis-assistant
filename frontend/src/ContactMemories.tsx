import { useCallback, useEffect, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import { DirectoryPagination, hasDirectoryItems, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { PersonMemoryForm } from "./PersonMemoryForm"
import { projectClient, type PersonMemory, type PlaybackLocation } from "./project-client"

export function ContactMemories({ contact, contactName, contactNotes, revision, changed, open }: {
  contact: string
  contactName?: string
  contactNotes?: string
  revision: number
  changed: () => void
  open: (location: PlaybackLocation) => void
}) {
  const [draft, setDraft] = useState("")
  const [query, setQuery] = useState("")
  const [page, setPage] = useState(1)
  const [active, setActive] = useState<{ memory: PersonMemory; mode: "edit" | "remove" }>()
  const [reviewNotice, setReviewNotice] = useState("")
  const command = useDirectoryCommand()
  const load = useCallback((page: number, term: string, signal: AbortSignal) =>
    projectClient.personMemories(contact, page, term, signal), [contact])
  const result = useDirectoryPage(load, page, query, revision, true, { refreshWhile: hasDirectoryItems })
  const current = active && result.value?.items.find((memory) => memory.id === active.memory.id)
  const invalidReview = !!active && !!result.value && (!current || current.revision !== active.memory.revision ||
    !(active.mode === "edit" ? current.can_edit : current.can_remove))

  useEffect(() => {
    if (!invalidReview) return
    setActive(undefined)
    setReviewNotice("记忆已更新，请重新打开后核对。")
  }, [invalidReview])

  function search(event: FormEvent) {
    event.preventDefault()
    setActive(undefined)
    setReviewNotice("")
    setPage(1)
    setQuery(draft.trim())
  }

  function saved() {
    setActive(undefined)
    setPage(1)
    changed()
  }

  async function remove(memory: PersonMemory) {
    const result = await command.run(`${memory.id}-${memory.revision}`, (key) => projectClient.removePersonMemory(memory.id, memory.revision, key))
    if (result) saved()
  }

  const items = result.value?.items ?? []
  const commitmentItems = items.filter((m) => /承诺|答应|待办|跟进|截止|下周|明天|确认|发送|报价|方案/.test(m.content))
  const latestMemory = items[0]

  return <section className="directory-detail" aria-label="人物记忆">
    <h3>人物记忆</h3>
    {!query && (
      <section className="pre-meeting-brief" aria-label="会前 30 秒简报">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <strong className="text-sm font-semibold text-foreground">⚡ 会前 30 秒简报</strong>
          <span className="muted text-xs">
            {items.length > 0
              ? `已确认 ${items.length} 条录音记忆 · ${commitmentItems.length} 条含承诺关键词`
              : `暂无已确认录音记忆${contactName ? `（${contactName}）` : ""}`}
          </span>
        </div>
        <div className="pre-meeting-brief-grid">
          <div className="pre-meeting-brief-cell">
            <p className="muted text-xs font-semibold">手填备注与最近互动</p>
            {latestMemory ? (
              <>
                <p className="mt-1 text-sm text-foreground">{latestMemory.recording_title}</p>
                <p className="muted mt-0.5 text-xs">{latestMemory.occasion_title || "场合待归类"} · {formatRecordingDate(latestMemory.confirmed_at)}</p>
              </>
            ) : (
              <p className="mt-1 text-sm text-foreground">{contactNotes || "暂无手填备注，也尚未产生已确认录音记忆。"}</p>
            )}
          </div>
          <div className="pre-meeting-brief-cell">
            <p className="muted text-xs font-semibold">承诺与待复核事项</p>
            <p className="mt-1 text-sm text-foreground">
              {items.length === 0
                ? "尚未关联录音记忆，在转录中标注说话人并确认记忆后将自动汇总于此。"
                : commitmentItems.length > 0
                  ? `检测到 ${commitmentItems.length} 条含承诺/跟进关键词的记录，建议会前复核下方条目。`
                  : "已确认记忆中暂未检测到承诺类关键词，请结合完整记录核对。"}
            </p>
          </div>
        </div>
      </section>
    )}
    <form className="capture-actions" role="search" aria-label="搜索此人的记忆" onSubmit={search}>
      <Input type="search" maxLength={120} aria-label="记忆关键词" placeholder="搜索此人的历史记忆…" className="h-9 max-w-xs flex-1" value={draft} onChange={(event) => setDraft(event.target.value)} />
      <Button type="submit" size="sm" variant="outline" disabled={command.busy}>搜索记忆</Button>
      {query && <Button type="button" variant="ghost" disabled={command.busy} onClick={() => { setDraft(""); setQuery(""); setPage(1); setActive(undefined); setReviewNotice("") }}>清除搜索</Button>}
    </form>
    {reviewNotice && <p className="muted" role="status">{reviewNotice}</p>}
    {result.error ? <div className="capture-feedback" role="alert"><span>{result.error}</span>
      <Button type="button" variant="outline" onClick={result.reload}>重新读取记忆</Button>
    </div> : !result.value ? <p role="status" className="muted">正在读取记忆…</p>
      : <>
        {result.value.items.length === 0 ? <p className="muted">{query ? "没有匹配的记忆。" : "还没有人物记忆。可以从已标注联系人的发言旁添加。"}</p>
          : <ul className="directory-list" aria-label="已保存记忆">
            {result.value.items.map((memory) => {
              const review = active?.memory.id === memory.id && !invalidReview ? active : undefined
              const isCommitment = /承诺|答应|待办|跟进|截止|下周|明天|确认|发送|报价|方案/.test(memory.content)
              return <li key={memory.id}>
                <div className={isCommitment ? "person-memory-entry memory-commitment-card" : "person-memory-entry memory-silent-card"}>
                  <div className="flex items-center justify-between gap-2">
                    <span className={isCommitment ? "text-xs font-semibold text-amber-700" : "muted text-xs"}>
                      {isCommitment ? "🔔 重要承诺 / 待跟进" : "自动沉淀"}
                    </span>
                    <span className="muted text-xs">{memory.status === "edited" ? "用户修改" : "用户确认"} · {formatRecordingDate(memory.confirmed_at)}</span>
                  </div>
                  <p className="person-memory-content">{memory.content}</p>
                  <p className="muted">{memory.recording_title} · {formatDuration(memory.start_ms, true)} – {formatDuration(memory.end_ms, true)}</p>
                  <p className="muted">{memory.scene_name || "场景待归类"} · {memory.occasion_title || "场合待归类"}
                    {memory.crosses_occasion_range && "（按来源起点，发言跨场合区间）"}
                    {memory.occasion_starts_at ? ` · 场合开始 ${formatRecordingDate(memory.occasion_starts_at)}` : ""}
                    {memory.occasion_location ? ` · 地点 ${memory.occasion_location}` : ""}
                    {memory.recorded_at ? ` · 录制时间 ${formatRecordingDate(memory.recorded_at)}` : " · 录制时间未知"}
                  </p>
                  {memory.source_changed && <p className="muted">来源发言已变更，需重新核对。</p>}
                  <div className={isCommitment ? "capture-actions" : "capture-actions memory-silent-actions"}>
                    <Button type="button" variant="outline" size="sm" onClick={() => open(memory)}>回听来源</Button>
                    {memory.can_edit && !review && <Button type="button" variant="ghost" size="sm" disabled={command.busy}
                      onClick={() => { setReviewNotice(""); setActive({ memory, mode: "edit" }) }}>修改记忆</Button>}
                    {memory.can_remove && !review && <Button type="button" variant="ghost" size="sm" disabled={command.busy}
                      onClick={() => { setReviewNotice(""); setActive({ memory, mode: "remove" }) }}>删除记忆</Button>}
                  </div>
                  {review?.mode === "edit" && <PersonMemoryForm title="修改人物记忆" content={review.memory.content}
                    submit={(text, key) => projectClient.editPersonMemory(review.memory.id, review.memory.revision, text, key)} saved={saved} close={() => setActive(undefined)} />}
                  {review?.mode === "remove" && <section className="directory-form" aria-label="确认删除记忆">
                    <p>删除这条记忆的正文。此操作无法撤销。</p>
                    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
                    <div className="capture-actions">
                      <Button type="button" variant="destructive" size="sm" disabled={command.busy} onClick={() => { void remove(review.memory) }}>确认删除</Button>
                      <Button type="button" variant="outline" size="sm" disabled={command.busy} onClick={() => setActive(undefined)}>取消</Button>
                    </div>
                  </section>}
                </div>
              </li>
            })}
          </ul>}
        <DirectoryPagination page={page} hasNext={result.value.has_next} change={(value) => { setActive(undefined); setReviewNotice(""); setPage(value) }} label="人物记忆分页" />
      </>}
  </section>
}
