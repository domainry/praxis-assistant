import { useCallback, useState } from "react"
import { Button } from "@/components/ui/button"
import { formatDuration } from "@/lib/time"
import { DirectoryPagination, hasDirectoryItems, useDirectoryPage } from "./DirectoryPicker"
import { projectClient, type PlaybackLocation } from "./project-client"

export function OccasionSpeakers({ occasion, revision }: { occasion: string; revision: number }) {
  const [page, setPage] = useState(1)
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.occasionSpeakers(occasion, page, signal), [occasion])
  const list = useDirectoryPage(load, page, "", revision, true, { refreshWhile: hasDirectoryItems })
  return <section className="directory-detail" aria-label="已确认发言人">
    <h3>已确认发言人</h3>
    {list.error ? <div className="capture-feedback" role="alert"><span>{list.error}</span><Button variant="outline" onClick={list.reload}>重新读取发言人</Button></div>
      : !list.value ? <p className="muted" role="status">正在读取发言人…</p>
      : <>
        {list.value.items.length ? <ul className="directory-list">{list.value.items.map((person) => <li key={person.id}>{person.name}</li>)}</ul>
          : <p className="muted">这个场合还没有已确认的发言人。</p>}
        <DirectoryPagination label="发言人分页" page={page} hasNext={list.value.has_next} change={setPage} />
      </>}
  </section>
}

export function ContactSpeech({ contact, revision, open }: { contact: string; revision: number; open: (source: PlaybackLocation) => void }) {
  const [page, setPage] = useState(1)
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.contactSpeech(contact, page, signal), [contact])
  const list = useDirectoryPage(load, page, "", revision, true, { refreshOnForeground: true })
  return <section className="directory-detail" aria-label="联系人发言">
    <h3>已确认发言</h3>
    {list.error ? <div className="capture-feedback" role="alert"><span>{list.error}</span><Button variant="outline" onClick={list.reload}>重新读取发言</Button></div>
      : !list.value ? <p className="muted" role="status">正在读取发言…</p>
      : <>
        {list.value.items.length ? <ul className="directory-list contact-speech">{list.value.items.map((speech) => <li key={speech.id}>
          <div><strong>{speech.title}</strong><p className="muted">
            {speech.occasion_title || (speech.crosses_occasion_range ? "起点场合待归类" : "场合待归类")}
            {speech.crosses_occasion_range && " · 跨场合区间"}
          </p><p>{speech.text}</p></div>
          <Button type="button" variant="outline" size="sm" onClick={() => open({ recording_id: speech.recording_id, start_ms: speech.start_ms, segment_id: speech.id })}>回放 {formatDuration(speech.start_ms, true)}</Button>
        </li>)}</ul> : <p className="muted">还没有确认属于此人的发言。</p>}
        <DirectoryPagination label="联系人发言分页" page={page} hasNext={list.value.has_next} change={setPage} />
      </>}
  </section>
}
