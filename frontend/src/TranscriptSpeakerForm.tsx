import { useCallback, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { speakerLabel } from "@/lib/speaker-label"
import { formatDuration } from "@/lib/time"
import { DirectoryPagination, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { projectClient, type SegmentSpeakerChoice, type SegmentSpeakerEdit, type TranscriptSegment } from "./project-client"

export function TranscriptSpeakerForm({ recording, segment, close, saved, reload }: {
  recording: string; segment: TranscriptSegment; close: () => void; saved: () => void; reload: () => void
}) {
  const [baseline] = useState(() => ({ id: segment.id, label: segment.speaker_local_id ?? "", sha: segment.speaker_sha256, changed: segment.speaker_changed }))
  const [choice, setChoice] = useState<SegmentSpeakerChoice>()
  const [page, setPage] = useState(1)
  const command = useDirectoryCommand()
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.transcriptSpeakers(recording, page, signal), [recording])
  const speakers = useDirectoryPage(load, page, "", 0)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!choice || !baseline.sha) return
    const input: SegmentSpeakerEdit = { segment_id: baseline.id, expected_speaker_sha256: baseline.sha, ...choice }
    const result = await command.run(JSON.stringify(input), (key) => projectClient.reassignSegmentSpeaker(recording, input, key))
    if (result) saved()
  }

  return <form className="directory-form" aria-label="调整片段说话人" onSubmit={(event) => { void submit(event) }}>
    <div className="capture-actions">
      <Button type="button" size="sm" variant={choice?.mode === "new" ? "default" : "outline"} aria-pressed={choice?.mode === "new"}
        disabled={command.busy} onClick={() => setChoice({ mode: "new" })}>设为新说话人</Button>
      {baseline.label && <Button type="button" size="sm" variant={choice?.mode === "unknown" ? "default" : "outline"} aria-pressed={choice?.mode === "unknown"}
        disabled={command.busy} onClick={() => setChoice({ mode: "unknown" })}>设为未知</Button>}
      {baseline.changed && <Button type="button" size="sm" variant={choice?.mode === "model" ? "default" : "outline"} aria-pressed={choice?.mode === "model"}
        disabled={command.busy} onClick={() => setChoice({ mode: "model" })}>{segment.derived ? "恢复调整时说话人" : "恢复模型说话人"}</Button>}
    </div>
    {speakers.error ? <div className="capture-feedback" role="alert"><span>{speakers.error}</span>
      <Button type="button" size="sm" variant="outline" onClick={speakers.reload}>重新读取说话人</Button>
    </div> : !speakers.value ? <p role="status">正在读取本次录音中的说话人…</p> : <>
      <div className="capture-actions" role="group" aria-label="本次录音中的说话人">
        {speakers.value.items.filter((item) => item.id !== baseline.label).map((item) => {
          const selected = choice?.mode === "existing" && choice.speaker_local_id === item.id
          return <Button key={item.id} type="button" size="sm" variant={selected ? "default" : "outline"} aria-pressed={selected}
            className="h-auto min-h-8 max-w-full whitespace-normal py-1 text-left [overflow-wrap:anywhere]"
            disabled={command.busy} onClick={() => setChoice({ mode: "existing", speaker_local_id: item.id })}>
            {item.contact_name || speakerLabel(item.id)} · {formatDuration(item.start_ms, true)}
          </Button>
        })}
      </div>
      <DirectoryPagination page={page} hasNext={speakers.value.has_next} change={setPage} label="说话人分页" />
    </>}
    {command.error && <div className="capture-feedback" role="alert"><span>{command.error}</span>
      <Button type="button" size="sm" variant="outline" onClick={reload}>重新读取发言</Button>
    </div>}
    <div className="capture-actions">
      <Button type="submit" disabled={command.busy || !choice || !baseline.sha}>保存说话人</Button>
      <Button type="button" variant="ghost" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
