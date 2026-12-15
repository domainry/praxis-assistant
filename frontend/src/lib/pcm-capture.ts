import type { CaptureTimeline } from "./capture-timeline"

export const pcmSampleRate = 16_000
export const pcmBytesPerSample = 2
export const checkpointSamples = 30 * pcmSampleRate
const checkpointBytes = checkpointSamples * pcmBytesPerSample

export type CaptureBlock = { sequence: number; offset: number; samples: number; audio: Blob }
export type CaptureSubmission = {
  title: string
  recorded_at: number
  occasion_id?: string
  blocks: number
  samples: number
  timeline: CaptureTimeline
}
export type DraftCaptureBlock = CaptureBlock & { checkpoint: CaptureSubmission }

type AcceptBlock = (block: CaptureBlock) => boolean

export function createPCMChunker() {
  const pcm = new Uint8Array(checkpointBytes)
  let buffered = 0
  let offset = 0
  let blocks = 0
  let finished = false

  function snapshot(): CaptureBlock | undefined {
    if (!buffered) return undefined
    if (buffered % pcmBytesPerSample !== 0) throw new Error("录音尾段包含不完整的 PCM 样本。")
    const samples = buffered / pcmBytesPerSample
    const audio = new Blob([pcm.subarray(0, buffered)])
    return { sequence: blocks, offset, samples, audio }
  }

  function emit(accept: AcceptBlock) {
    const block = snapshot()
    if (!block) return true
    if (!accept(block)) return false
    blocks++
    offset += block.samples
    buffered = 0
    return true
  }

  return {
    get samples() { return offset + Math.floor(buffered / pcmBytesPerSample) },
    get blocks() { return blocks },
    snapshot,
    ingest(input: Uint8Array, accept: AcceptBlock) {
      if (finished) throw new Error("此录音的 PCM 分段已结束。")
      if (buffered === checkpointBytes && !emit(accept)) return false
      for (let start = 0; start < input.byteLength;) {
        const size = Math.min(input.byteLength - start, checkpointBytes - buffered)
        pcm.set(input.subarray(start, start + size), buffered)
        buffered += size
        start += size
        if (buffered === checkpointBytes && !emit(accept)) return false
      }
      return true
    },
    finish(accept: AcceptBlock) {
      if (!emit(accept)) return false
      finished = true
      return true
    },
  }
}
