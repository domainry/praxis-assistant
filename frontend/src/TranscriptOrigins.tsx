import { useCallback, useState } from "react"
import { Button } from "@/components/ui/button"
import { speakerLabel } from "@/lib/speaker-label"
import { formatDuration } from "@/lib/time"
import { DirectoryPagination, useDirectoryPage } from "./DirectoryPicker"
import { projectClient } from "./project-client"

export function TranscriptOrigins({ recording, segment, ready, seek }: {
  recording: string; segment: string; ready: boolean; seek: (milliseconds: number) => void
}) {
  const [open, setOpen] = useState(false)
  const [path, setPath] = useState([segment])
  const [page, setPage] = useState(1)
  const current = path[path.length - 1]
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.transcriptOrigins(recording, current, page, signal), [recording, current])
  const result = useDirectoryPage(load, page, "", 0, open)

  function follow(id: string) {
    setPath((value) => [...value, id])
    setPage(1)
  }

  return <div className="directory-detail">
    <Button type="button" size="sm" variant="outline" aria-expanded={open} onClick={() => setOpen((value) => !value)}>{open ? "收起片段来源" : "查看片段来源"}</Button>
    {open && <section aria-label="片段来源" className="directory-detail">
      {path.length > 1 && <Button type="button" size="sm" variant="ghost" onClick={() => { setPath((value) => value.slice(0, -1)); setPage(1) }}>返回上一层来源</Button>}
      {result.error ? <div className="capture-feedback" role="alert"><span>{result.error}</span><Button size="sm" type="button" variant="outline" onClick={result.reload}>重试读取来源</Button></div>
        : !result.value ? <p role="status">正在读取片段来源…</p>
        : <>
          <ul className="transcript-origins">
            {result.value.items.map((item) => <li key={item.id}>
              <div className="capture-actions">
                <Button type="button" size="sm" variant="ghost" disabled={!ready} onClick={() => seek(item.start_ms)} aria-label={`回听来源 ${formatDuration(item.start_ms, true)}`}>{formatDuration(item.start_ms, true)}</Button>
                <span className="muted">{item.derived ? "此前调整" : "模型片段"} · {speakerLabel(item.speaker_local_id)}</span>
              </div>
              <p>{item.text}</p>
              {item.original_text && <p className="transcript-original"><strong>{item.derived ? "调整时文案" : "模型原文"}</strong> {item.original_text}</p>}
              {(item.model_speaker_local_id ?? "") !== (item.speaker_local_id ?? "") && <p className="transcript-original">{item.derived ? "调整时标记为" : "模型标记为"}{speakerLabel(item.model_speaker_local_id)}</p>}
              {item.derived && <Button type="button" size="sm" variant="outline" onClick={() => follow(item.id)}>查看更早来源</Button>}
            </li>)}
          </ul>
          <DirectoryPagination page={page} hasNext={result.value.has_next} change={setPage} label="片段来源分页" />
        </>}
    </section>}
  </div>
}
