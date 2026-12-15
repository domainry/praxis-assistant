import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { useDirectoryCommand } from "./DirectoryPicker"
import { projectClient, type TranscriptSegment, type TranscriptTextEdit } from "./project-client"

const maxTextLength = 8000

export function TranscriptTextForm({ recording, segment, close, saved, reload }: {
  recording: string; segment: TranscriptSegment; close: () => void; saved: () => void; reload: () => void
}) {
  const [baseline] = useState(() => ({ id: segment.id, text: segment.text, original: segment.model_text, sha: segment.text_sha256 }))
  const [text, setText] = useState(baseline.text)
  const command = useDirectoryCommand()
  const edited = text.trim()
  const tooLong = Array.from(edited).length > maxTextLength
  const canSave = !!edited && !tooLong && edited !== baseline.text

  async function save(restore = false) {
    if (!baseline.sha || (!restore && !canSave)) return
    const input: TranscriptTextEdit = {
      segment_id: baseline.id, expected_text_sha256: baseline.sha, ...(restore ? { restore_original: true } : { text: edited }),
    }
    const result = await command.run(JSON.stringify(input), (key) => projectClient.editTranscriptText(recording, input, key))
    if (result) saved()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    void save()
  }

  return <form className="directory-form" aria-label="修正转录文案" onSubmit={submit}>
    <label>转录文案<Textarea value={text} onChange={(event) => setText(event.target.value)} maxLength={2 * maxTextLength} disabled={command.busy} /></label>
    {tooLong && <p role="alert">转录文案最多 8000 字符。</p>}
    {command.error && <div className="capture-feedback" role="alert"><span>{command.error}</span>
      <Button type="button" size="sm" variant="outline" onClick={reload}>重新读取文案</Button>
    </div>}
    <div className="capture-actions">
      <Button type="submit" disabled={command.busy || !canSave}>保存文案</Button>
      {baseline.original !== undefined && <Button type="button" variant="outline" disabled={command.busy} onClick={() => { void save(true) }}>{segment.derived ? "恢复调整时文案" : "恢复模型原文"}</Button>}
      <Button type="button" variant="ghost" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
