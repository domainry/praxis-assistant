import { checkpointSamples, pcmBytesPerSample, pcmSampleRate, type DraftCaptureBlock } from "./pcm-capture"

const frameSamples = pcmSampleRate / 50
const frameBytes = frameSamples * pcmBytesPerSample
const headerBytes = 8
const windowFrames = 100
const framesPerBlock = checkpointSamples / frameSamples

type Connect = (signal: AbortSignal) => Promise<WebSocket>
type BlockStream = ReturnType<typeof createBlockStream>

// The stream is speculative. The normal uploader only releases the IndexedDB
// copy after a durable receipt matching the hash of that exact local block.
function createBlockStream(id: string, block: number, connect: Connect, signal: AbortSignal) {
  const controller = new AbortController()
  let socket: WebSocket | undefined
  let ready = false
  let received = 0
  let sent = 0
  let acknowledged = 0
  let pending = new Uint8Array(headerBytes + frameBytes)
  let used = 0
  const queued: Uint8Array<ArrayBuffer>[] = []
  const first = block * framesPerBlock
  let seal: { draft: DraftCaptureBlock; sha256: string } | undefined
  let finishing = false
  let settle: (ok: boolean) => void
  const result = new Promise<boolean>((resolve) => { settle = resolve })
  let timer = window.setTimeout(stop, 4000)

  function close(saved: boolean) {
    if (controller.signal.aborted) return
    window.clearTimeout(timer)
    signal.removeEventListener("abort", stop)
    controller.abort()
    queued.length = 0
    settle(saved)
    socket?.close()
  }

  function stop() { close(false) }

  function send(payload: string | Uint8Array<ArrayBuffer>) {
    if (socket?.readyState !== WebSocket.OPEN || socket.bufferedAmount > windowFrames * (headerBytes + frameBytes)) {
      stop()
      return
    }
    try { socket.send(payload) } catch { stop() }
  }

  function pump() {
    if (!ready || controller.signal.aborted) return
    while (queued.length && sent - acknowledged < windowFrames) {
      send(queued.shift()!)
      sent++
    }
    if (seal && !queued.length && !finishing && !controller.signal.aborted) {
      finishing = true
      const { sequence, offset, samples, checkpoint } = seal.draft
      send(JSON.stringify({ type: "finish", chunk: { sequence, offset, samples, sha256: seal.sha256 }, checkpoint }))
    }
  }

  function message(event: MessageEvent) {
    if (controller.signal.aborted) return
    try {
      const reply = JSON.parse(event.data)
      if (!ready) {
        if (reply.type !== "ready" || reply.next !== first || reply.timestamp !== block * checkpointSamples) return stop()
        ready = true
        if (!seal) {
          window.clearTimeout(timer)
          timer = window.setTimeout(stop, 45_000)
        }
      } else if (reply.type === "progress") {
        const count = reply.next - first
        if (!Number.isInteger(reply.next) || count <= acknowledged || count > sent ||
          reply.timestamp !== block * checkpointSamples + Math.min(received, count * frameSamples)) return stop()
        acknowledged = count
      } else if (reply.type === "saved" && finishing && seal) {
        const { chunk } = reply
        close(chunk?.sequence === block && chunk.offset === seal.draft.offset &&
          chunk.samples === seal.draft.samples && chunk.sha256 === seal.sha256)
        return
      } else return stop()
      pump()
    } catch { stop() }
  }

  signal.addEventListener("abort", stop, { once: true })
  void connect(controller.signal).then((ws) => {
    if (controller.signal.aborted) { ws.close(); return }
    socket = ws
    ws.onopen = () => send(JSON.stringify({ type: "start", capture: id, block, format: "s16le-16000-mono" }))
    ws.onmessage = message
    ws.onerror = ws.onclose = stop
  }).catch(stop)

  function emit() {
    if (!used || controller.signal.aborted) return
    if (queued.length >= windowFrames) return stop()
    const header = new DataView(pending.buffer)
    header.setUint32(0, first + sent + queued.length)
    header.setUint32(4, block * checkpointSamples + received - used / pcmBytesPerSample)
    queued.push(pending.subarray(0, headerBytes + used))
    pending = new Uint8Array(headerBytes + frameBytes)
    used = 0
    pump()
  }

  function append(offset: number, bytes: Uint8Array) {
    if (offset !== received || seal || bytes.length % pcmBytesPerSample) return stop()
    for (let start = 0; start < bytes.length && !controller.signal.aborted;) {
      const size = Math.min(frameBytes - used, bytes.length - start)
      pending.set(bytes.subarray(start, start + size), headerBytes + used)
      used += size
      received += size / pcmBytesPerSample
      start += size
      if (used === frameBytes) emit()
    }
  }

  function confirm(draft: DraftCaptureBlock, sha256: string) {
    if (received !== draft.samples || draft.offset !== block * checkpointSamples || seal) stop()
    if (!controller.signal.aborted) {
      window.clearTimeout(timer)
      timer = window.setTimeout(stop, 5000)
      emit()
      seal = { draft, sha256 }
      pump()
    }
    return result
  }
  return { append, confirm, stop, closed: controller.signal }
}

export function createCaptureStreams(id: string, connect: Connect, signal: AbortSignal) {
  const streams = new Map<number, BlockStream>()
  function offer(offset: number, bytes: Uint8Array) {
    if (signal.aborted || !navigator.onLine || typeof WebSocket !== "function") return
    for (let start = 0; start < bytes.length;) {
      const sequence = Math.floor(offset / checkpointSamples)
      const within = offset % checkpointSamples
      const count = Math.min(bytes.length - start, (checkpointSamples - within) * pcmBytesPerSample)
      if (!within && !streams.has(sequence) && streams.size < 2) {
        const stream = createBlockStream(id, sequence, connect, signal)
        streams.set(sequence, stream)
        stream.closed.addEventListener("abort", () => streams.delete(sequence), { once: true })
      }
      streams.get(sequence)?.append(within, bytes.subarray(start, start + count))
      start += count
      offset += count / pcmBytesPerSample
    }
  }
  return {
    offer,
    forBlock(sequence: number) { return streams.get(sequence) },
    close() { for (const stream of streams.values()) stream.stop() },
  }
}
