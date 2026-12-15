import { pcmSampleRate } from "./pcm-capture"

export type CaptureGap = {
  after_samples: number
  duration_ms: number
  kind: "pause" | "interruption"
}

export type CaptureEndReason = "device_ended" | "capture_failed" | "storage_ended" | "local_limit" | "draft_ended" | "gap_limit"

export type CaptureTimeline = {
  gaps: CaptureGap[]
  end_reason?: CaptureEndReason
}

export const maxCaptureGaps = 4096

export function captureTimeRange(recordedAt: number, startMS: number, endMS: number, gaps: CaptureGap[]) {
  if (![recordedAt, startMS, endMS].every(Number.isSafeInteger) || recordedAt <= 0 || startMS < 0 || endMS <= startMS) return
  const startSample = startMS * pcmSampleRate / 1000
  const lastMillisecondSample = (endMS - 1) * pcmSampleRate / 1000
  let elapsedBeforeSample = 0
  for (const gap of gaps) {
    // The transcript and the sample player share the same rounded exclusive end.
    if (gap.after_samples > startSample && gap.after_samples <= lastMillisecondSample) return
    if (gap.after_samples <= startSample) elapsedBeforeSample += gap.duration_ms
  }
  const first = recordedAt + startMS + elapsedBeforeSample
  const last = recordedAt + endMS + elapsedBeforeSample
  if (Number.isSafeInteger(last) && last <= 8.64e15) return [first, last] as const
}
