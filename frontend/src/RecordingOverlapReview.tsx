import { useEffect, useRef, useState } from "react"
import { AudioLines } from "lucide-react"

import { Button } from "@/components/ui/button"
import { formatDuration, formatPlaybackTime } from "@/lib/time"
import { RecordingInfoRow } from "./RecordingInfoRow"
import { projectClient, type OverlapReview } from "./project-client"

type ReviewState =
  | { kind: "checking" }
  | { kind: "result"; review: OverlapReview }
  | { kind: "failed"; message: string }

export function RecordingOverlapReview({ id, playhead, ready, seek }: {
  id: string
  playhead: number
  ready: boolean
  seek: (position: number) => void
}) {
  const [state, setState] = useState<ReviewState>()
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])

  async function check() {
    if (!ready || request.current) return
    const controller = new AbortController()
    request.current = controller
    setState({ kind: "checking" })
    try {
      const review = await projectClient.reviewOverlap(id, Math.floor(playhead), controller.signal)
      if (!controller.signal.aborted) setState({ kind: "result", review })
    } catch (cause) {
      if (!controller.signal.aborted) {
        const message = cause instanceof Error && cause.name !== "TimeoutError"
          ? cause.message
          : "同时讲话检查超时，请重试。"
        setState({ kind: "failed", message })
      }
    } finally {
      request.current = null
    }
  }

  const checking = state?.kind === "checking"
  return <RecordingInfoRow icon={AudioLines} title="同时讲话检查"
    description={<>检测播放位置 <span className="tabular-nums">{formatDuration(playhead)}</span> 附近是否有多人同时讲话</>}
    action={<Button type="button" size="sm" variant="outline" disabled={!ready || checking}
      aria-label={checking ? "正在检查…" : "检查当前播放位置的同时讲话"}
      onClick={() => { void check() }}>
      {checking ? "正在检查…" : "检查当前位置"}
    </Button>}>
    {state?.kind === "failed" && <p role="alert" className="capture-feedback">{state.message}</p>}
    {state?.kind === "result" && <>
      <p role="status" className="text-muted-foreground">
        已检查 {formatPlaybackTime(state.review.start_ms)} 至 {formatPlaybackTime(state.review.end_ms)}
        {state.review.intervals.length === 0 ? "，未检测到同时讲话。" : "，可能存在同时讲话。"}
      </p>
      {state.review.intervals.length > 0 && <ul className="m-0 flex min-w-0 list-none flex-wrap gap-2 p-0">
        {state.review.intervals.map((interval) => {
          const start = formatPlaybackTime(interval.start_ms)
          return <li key={interval.start_ms} className="min-w-0">
            <Button type="button" size="sm" variant="outline" disabled={!ready}
              aria-label={`跳到可能同时讲话处 ${start}`} onClick={() => seek(interval.start_ms)}>
              {start} 至 {formatPlaybackTime(interval.end_ms)}
            </Button>
          </li>
        })}
      </ul>}
    </>}
  </RecordingInfoRow>
}
