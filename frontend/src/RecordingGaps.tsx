import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import type { CaptureEndReason, CaptureTimeline } from "@/lib/capture-timeline"
import { pcmSampleRate } from "@/lib/pcm-capture"
import { formatDuration } from "@/lib/time"
import { projectClient } from "./project-client"

const endings: Record<CaptureEndReason, string> = {
  device_ended: "麦克风采集中断，录音在此结束。",
  capture_failed: "录音采集异常，音频在此结束。",
  storage_ended: "存储或音频处理跟不上，录音在此结束。",
  local_limit: "本地待上传空间已满，录音在此结束。",
  draft_ended: "这是恢复的草稿，音频截止于最后保存的位置。",
  gap_limit: "缺口记录已达上限，录音在此结束。",
}

const seconds = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 })

export function RecordingGaps({ id, duration, ready, seek }: {
  id: string; duration: number; ready: boolean; seek: (milliseconds: number) => void
}) {
  const [timeline, setTimeline] = useState<CaptureTimeline>()
  const [unavailable, setUnavailable] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    void projectClient.captureTimeline(id, controller.signal).then((value) => {
      if (!controller.signal.aborted) setTimeline(value)
    }).catch(() => { if (!controller.signal.aborted) setUnavailable(true) })
    return () => controller.abort()
  }, [id, attempt])

  if (unavailable) return <div className="capture-feedback" role="alert">
    <span>暂时无法读取录音缺口。</span>
    <Button size="sm" variant="outline" onClick={() => { setUnavailable(false); setAttempt((value) => value + 1) }}>重试读取缺口</Button>
  </div>
  const gaps = timeline?.gaps ?? []
  if (!timeline || (!gaps.length && !timeline.end_reason)) return null

  return <section className="recording-gaps" aria-label="录音缺口">
    <h3>录音缺口</h3>
    <div className="recording-gap-track" aria-hidden="true">
      {gaps.map((gap, index) => <span key={index} style={{ left: `${Math.min(100, 100_000 * gap.after_samples / (pcmSampleRate * duration))}%` }} />)}
      {timeline.end_reason && <span className="recording-gap-end" />}
    </div>
    <ol>
      {gaps.map((gap, index) => {
        const position = gap.after_samples * 1000 / pcmSampleRate
        const time = formatDuration(position)
        const kind = gap.kind === "pause" ? "手动暂停" : "采集中断"
        const length = gap.duration_ms < 1000 ? `${gap.duration_ms} 毫秒`
          : gap.duration_ms < 60_000 ? `${seconds.format(gap.duration_ms / 1000)} 秒` : formatDuration(gap.duration_ms)
        return <li key={index}>
          <Button size="sm" variant="outline" disabled={!ready} onClick={() => seek(position)} aria-label={`定位${kind} ${time}`}>{time}</Button>
          <span>{kind} · {length}</span>
        </li>
      })}
      {timeline.end_reason && <li><span className="recording-gap-time">{formatDuration(duration)}</span><span>{endings[timeline.end_reason]}</span></li>}
    </ol>
  </section>
}
