import { useEffect, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { formatDuration } from "@/lib/time"
import { useDirectoryCommand } from "./DirectoryPicker"
import { projectClient, type TranscriptLayoutEdit, type TranscriptSegment } from "./project-client"

const maxLength = 8000

export function TranscriptLayoutForm({ recording, segment, next, nextPage, playhead, close, saved, reload }: {
  recording: string; segment: TranscriptSegment; next?: TranscriptSegment; nextPage?: number; playhead: number
  close: () => void; saved: () => void; reload: () => void
}) {
  const [baseline] = useState(segment)
  const [neighbor, setNeighbor] = useState(next)
  const [nextError, setNextError] = useState("")
  const [nextAttempt, setNextAttempt] = useState(0)
  const canSplit = baseline.end_ms - baseline.start_ms >= 2
  const [mode, setMode] = useState<"split" | "merge">(canSplit ? "split" : "merge")
  const [at, setAt] = useState(() => (Math.round(playhead > baseline.start_ms && playhead < baseline.end_ms
    ? playhead : (baseline.start_ms + baseline.end_ms) / 2) / 1000).toString())
  const characters = Array.from(baseline.text)
  const middle = Math.ceil(characters.length / 2)
  const [left, setLeft] = useState(() => characters.slice(0, middle).join("").trim())
  const [right, setRight] = useState(() => characters.slice(middle).join("").trim())
  const command = useDirectoryCommand()

  useEffect(() => {
    if (mode !== "merge" || neighbor || !nextPage) return
    const controller = new AbortController()
    setNextError("")
    void projectClient.recordingTranscript(recording, nextPage, controller.signal).then((result) => {
      if (controller.signal.aborted) return
      if (result.items[0]) setNeighbor(result.items[0])
      else setNextError("找不到下一段发言，请重新读取转录。")
    }).catch(() => { if (!controller.signal.aborted) setNextError("暂时无法读取下一段发言。"); })
    return () => controller.abort()
  }, [mode, neighbor, nextPage, nextAttempt, recording])

  const canReadNext = !!neighbor || !!nextPage
  const currentPosition = Math.round(playhead)
  const canUseCurrent = currentPosition > baseline.start_ms && currentPosition < baseline.end_ms
  const splitMS = Math.round(Number(at) * 1000)
  const validSplit = Number.isSafeInteger(splitMS) && splitMS > baseline.start_ms && splitMS < baseline.end_ms &&
    [left.trim(), right.trim()].every((part) => !!part && Array.from(part).length <= maxLength)
  const sameSpeaker = neighbor?.speaker_local_id === baseline.speaker_local_id
  const validMerge = !!neighbor?.layout_sha256 && sameSpeaker && Array.from(`${baseline.text}\n${neighbor.text}`).length <= maxLength

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!baseline.layout_sha256) return
    const key = { segment_id: baseline.id, expected_layout_sha256: baseline.layout_sha256 }
    let input: TranscriptLayoutEdit
    if (mode === "split" && validSplit) {
      input = { ...key, split: { at_ms: splitMS, left, right } }
    } else if (mode === "merge" && validMerge && neighbor?.layout_sha256) {
      input = { ...key, merge: { next_id: neighbor.id, expected_layout_sha256: neighbor.layout_sha256 } }
    } else return
    const result = await command.run(JSON.stringify(input), (idempotencyKey) => projectClient.editTranscriptLayout(recording, input, idempotencyKey))
    if (result) saved()
  }

  return <form className="directory-form" aria-label="分段调整" onSubmit={(event) => { void submit(event) }}>
    <div className="capture-actions">
      <Button type="button" size="sm" variant={mode === "split" ? "default" : "outline"} aria-pressed={mode === "split"} disabled={!canSplit || command.busy} onClick={() => setMode("split")}>拆分</Button>
      <Button type="button" size="sm" variant={mode === "merge" ? "default" : "outline"} aria-pressed={mode === "merge"} disabled={!canReadNext || command.busy} onClick={() => setMode("merge")}>与下一段合并</Button>
    </div>
    {mode === "split" ? <>
      <label>拆分位置（录音秒数）<Input type="number" step="0.001" value={at} disabled={command.busy} onChange={(event) => setAt(event.target.value)} /></label>
      <p className="muted">可在 {(baseline.start_ms / 1000).toFixed(3)} 秒至 {(baseline.end_ms / 1000).toFixed(3)} 秒之间拆分。</p>
      <div className="capture-actions"><Button type="button" size="sm" variant="outline" disabled={!canUseCurrent || command.busy}
        onClick={() => setAt((currentPosition / 1000).toString())}>使用当前回放位置</Button></div>
      <label>前半段文案<Textarea value={left} maxLength={2 * maxLength} disabled={command.busy} onChange={(event) => setLeft(event.target.value)} /></label>
      <label>后半段文案<Textarea value={right} maxLength={2 * maxLength} disabled={command.busy} onChange={(event) => setRight(event.target.value)} /></label>
    </> : neighbor ? <>
      <p><strong>下一段 {formatDuration(neighbor.start_ms, true)}</strong> {neighbor.text}</p>
      {!sameSpeaker && <p className="muted">请选择同一说话人的相邻发言进行合并。</p>}
      {sameSpeaker && !validMerge && <p className="muted">合并后文案最多 8000 字符。</p>}
    </> : nextError ? <div className="capture-feedback" role="alert"><span>{nextError}</span>
      <Button type="button" size="sm" variant="outline" onClick={() => setNextAttempt((value) => value + 1)}>重试读取下一段</Button>
    </div> : <p role="status">正在读取下一段发言…</p>}
    {command.error && <div className="capture-feedback" role="alert"><span>{command.error}</span>
      <Button type="button" size="sm" variant="outline" onClick={reload}>重新读取片段</Button>
    </div>}
    <div className="capture-actions">
      <Button type="submit" disabled={command.busy || (mode === "split" ? !validSplit : !validMerge)}>{mode === "split" ? "保存拆分" : "保存合并"}</Button>
      <Button type="button" variant="ghost" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
