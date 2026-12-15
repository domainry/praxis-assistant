import { useEffect, useState } from "react"
import { Check, ChevronDown, History, Play } from "lucide-react"
import { formatDuration, formatPlaybackTime } from "@/lib/time"
import { checkpointSamples, pcmSampleRate } from "@/lib/pcm-capture"
import { assertCaptureSession, projectClient, type PreviewChange, type PreviewResult } from "./project-client"
import type { IdentitySession } from "./auth-client"

const blockMS = checkpointSamples * 1000 / pcmSampleRate
type PreviewState = "waiting" | "working" | "ready" | "unavailable"
export type PreviewFeed = { blocks: PreviewResult[]; state: PreviewState }

// Follow acknowledged blocks without putting any inference on the save path.
// If many blocks arrive together after an outage, resume at the newest one.
export function startPreview(id: string, session: IdentitySession | null, lifetime: AbortSignal, render: (feed: PreviewFeed) => void) {
  const cancel = new AbortController()
  const signal = AbortSignal.any([lifetime, cancel.signal])
  let blocks: PreviewResult[] = []
  let latest = -1
  let running = false
  function show(state: PreviewState) {
    if (!signal.aborted) render({ state, blocks })
  }
  async function load() {
    running = true
    const block = latest
    const speaker = new RegExp(`^${block + 1}-[1-9][0-9]*$`)
    try {
      show("working")
      assertCaptureSession(session)
      const result = await projectClient.previewCapture(id, block, signal)
      signal.throwIfAborted()
      assertCaptureSession(session)
      if (result.block !== block || !Array.isArray(result.items) || result.items.some(turn =>
        !turn || !Number.isInteger(turn.start_ms) || !Number.isInteger(turn.end_ms) ||
        turn.start_ms < block * blockMS || turn.start_ms >= turn.end_ms || turn.end_ms > (block + 1) * blockMS ||
        typeof turn.text !== "string" || (turn.temporary_id !== undefined && !speaker.test(turn.temporary_id))
      )) throw new Error("预览分段无效")
      blocks = [...blocks.filter(row => row.block !== block), result].slice(-2)
      show("ready")
    } catch {
      show("unavailable")
    } finally {
      running = false
      if (!signal.aborted && latest > block) void load()
    }
  }
  show("waiting")
  return {
    uploaded(samples: number) {
      const block = Math.floor(samples / checkpointSamples) - 1
      if (signal.aborted || block <= latest) return
      latest = block
      if (!running) void load()
    },
    stop() { cancel.abort() },
    snapshot() { return blocks },
  }
}

function temporary(id?: string) {
  return id ? `临时 ${id}` : "说话人待定"
}

export function CapturePreview({ blocks, state }: { blocks: PreviewResult[]; state?: PreviewState }) {
  const [online, setOnline] = useState(navigator.onLine)
  useEffect(() => {
    function update() { setOnline(navigator.onLine) }
    window.addEventListener("online", update)
    window.addEventListener("offline", update)
    return () => {
      window.removeEventListener("online", update)
      window.removeEventListener("offline", update)
    }
  }, [])
  const last = blocks.at(-1)
  const notice = !state ? "整场转录完成后会替换下方预览。"
    : !online ? "已离线，录音继续保存在本机。联网补传后恢复预览。"
    : state === "unavailable" ? "本段暂时无法预览。下一段会继续尝试，停录后仍会转录整场。"
    : state === "working" ? "正在转录已上传的分段…"
    : state === "waiting" ? "录满 30 秒并上传后显示首段预览。"
    : last && !last.items.length ? "最近一段未识别到发言。"
    : "每 30 秒更新，临时编号仅限本段。"
  return <section className="capture-preview" aria-label="转录预览">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="text-sm font-semibold">转录预览</h3>
      {last && <span className="text-xs tabular-nums text-muted-foreground">最近一段 {formatDuration(last.block * blockMS)} – {formatDuration((last.block + 1) * blockMS)}</span>}
    </div>
    <p className="text-sm text-muted-foreground" role="status">{notice}</p>
    {blocks.some(row => row.items.length) && <ol aria-label="最近的临时发言">
      {blocks.flatMap(row => row.items.map((turn, index) => <li key={`${row.block}-${index}`}>
        <span className="tabular-nums">{formatDuration(turn.start_ms)}</span>
        <strong>{temporary(turn.temporary_id)}</strong><p>{turn.text}</p>
      </li>)).slice(-5)}
    </ol>}
  </section>
}

export function PreviewChanges({ changes, speaker, original, derived, ready, seek }: {
  changes: PreviewChange[]; speaker: string; original: string; derived?: boolean; ready: boolean; seek(ms: number): void
}) {
  const [open, setOpen] = useState(false)
  const differences = changes.filter(item => item.text_changed || item.bounds_changed).length
  return <div className="capture-changes">
    <button className="preview-toggle" type="button" aria-expanded={open}
      aria-label={open ? "收起预览记录" : "查看预览记录"} onClick={() => setOpen(value => !value)}>
      <History size={14} />预览对照
      {differences > 0 && <span>{differences} 段有变化</span>}
      <ChevronDown size={14} />
    </button>
    {open && <div className="preview-comparison">
      {original !== speaker && <p>{derived ? "分段调整时" : "完整转录"} · {original} → 当前 · {speaker}</p>}
      {changes.map((item, index) => <div className="preview-comparison-row" key={index}>
        <button type="button" disabled={!ready} aria-label={`回听预览位置 ${formatPlaybackTime(item.start_ms)}`}
          onClick={() => seek(item.start_ms)}>
          <Play size={12} />{formatPlaybackTime(item.start_ms)}
        </button>
        <span title="录制时的临时说话人编号">{temporary(item.temporary_id)}</span>
        <span className="preview-diff" data-changed={item.text_changed || item.bounds_changed}>
          {!item.text_changed && !item.bounds_changed && <Check size={14} />}
          {item.text_changed ? "文字有变化" : "文字一致"}{item.bounds_changed ? " · 时间范围有变化" : ""}
        </span>
      </div>)}
    </div>}
  </div>
}
