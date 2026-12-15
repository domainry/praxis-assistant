import { checkpointSamples, createPCMChunker, pcmSampleRate, type CaptureBlock } from "./pcm-capture"

type PersistBlock = (block: CaptureBlock) => Promise<void>
type CapturePersistence = { block: PersistBlock; tail: PersistBlock }
const tailIntervalSamples = 5 * pcmSampleRate

export function createCaptureBuffer(
  persist: CapturePersistence, onSaved: (samples: number, canUpload: boolean) => void, onFailure: () => void,
) {
  const chunker = createPCMChunker()
  let savedSamples = 0
  let scheduled = 0
  let committed = 0
  let writingTail = false
  let pending = Promise.resolve()
  let failed = false

  function ingest(audio: Uint8Array) {
    if (failed || !chunker.ingest(audio, enqueue)) return false
    if (chunker.samples - Math.max(scheduled, savedSamples) >= tailIntervalSamples) checkpoint()
    return true
  }

  function checkpoint() {
    if (failed || writingTail || chunker.samples <= Math.max(scheduled, savedSamples)) return
    const tail = chunker.snapshot()
    if (!tail || tail.samples >= checkpointSamples) return
    writingTail = true
    schedule(tail, "tail")
    pending = pending.finally(() => { writingTail = false })
  }

  async function checkpointFlushedTail() {
    // The processor has flushed its audio. Let any periodic write complete
    // before taking a fresh snapshot of the tail.
    await pending
    checkpoint()
    await pending
  }

  function enqueue(block: CaptureBlock) {
    if (failed || scheduled - committed >= 2 * checkpointSamples) return false
    scheduled = block.offset + block.samples
    schedule(block, "block")
    return true
  }

  function schedule(block: CaptureBlock, destination: keyof CapturePersistence) {
    pending = pending.then(async () => {
      if (failed) return
      try {
        await persist[destination](block)
        const canUpload = destination === "block"
        savedSamples = block.offset + block.samples
        if (canUpload) committed = savedSamples
        onSaved(savedSamples, canUpload)
      } catch {
        failed = true
        onFailure()
      }
    })
  }

  async function finish() {
    if (!chunker.finish(enqueue)) {
      await pending
      chunker.finish(enqueue)
    }
    await pending
    return !failed
  }

  return {
    get samples() { return chunker.samples },
    get savedSamples() { return savedSamples },
    ingest, checkpoint, checkpointFlushedTail, finish,
  }
}

export type CaptureBuffer = ReturnType<typeof createCaptureBuffer>
