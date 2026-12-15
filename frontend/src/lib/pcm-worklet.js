const rate = 16000
const frameSamples = rate * 20 / 1000
const sampleBytes = 2
const frameBytes = frameSamples * sampleBytes
const batchSize = 6 * frameSamples
const maxPendingBatches = 68 // About eight seconds of PCM in flight.
const minimumClockGapMS = 1000

function createPCMProcessor(port, limit) {
  let paused = false
  let muted = false
  let ended = false
  let total = 0
  let delivered = 0
  let position = 0
  let area = 0
  let writeIndex = 0
  let peak = 0
  let pendingBatches = 0
  let pageStalled = false
  let lastInputAt = null
  let lastInputUntil = null
  let inputMissing = false
  let gap = null
  let buffer = new Uint8Array(batchSize * sampleBytes)
  let view = new DataView(buffer.buffer)

  port.onmessage = ({ data }) => {
    if (ended) return
    if (data === 'stop' || data === 'interrupt') {
      end(data === 'interrupt' ? 'interrupted' : 'stopped')
    } else if (data === 'checkpoint' || data?.type === 'context-suspended') {
      const now = Date.now()
      const suspendedAt = data?.observedAt
      if (Number.isFinite(suspendedAt) && !gap && (lastInputAt === null || lastInputAt <= suspendedAt)) {
        // An explicit context suspension has no timing threshold. Ignore a
        // delayed notification once newer input has already been captured.
        openGap(lastInputUntil ?? suspendedAt, 'interruption')
      } else {
        flush(true)
      }
      const elapsed = lastInputUntil !== null && now - lastInputUntil >= minimumClockGapMS
      const open = gap ?? (elapsed ? { start: lastInputUntil, kind: 'interruption' } : null)
      const observed = measureGap(now, open)
      port.postMessage(observed ? { type: 'checkpointed', gap: observed } : { type: 'checkpointed' })
    } else if (data === 'pause' || data === 'resume') {
      setBlocked(data === 'pause', muted)
      if (data === 'pause') port.postMessage({ type: 'paused' })
    } else if (data === 'mute' || data === 'unmute') {
      setBlocked(paused, data === 'mute')
      if (data === 'mute') {
        inputMissing = true
        port.postMessage({ type: 'muted' })
      }
    } else if (data === 'samples-received') {
      pendingBatches = Math.max(0, pendingBatches - 1)
    }
  }

  function end(reason) {
    ended = true
    const now = Date.now()
    checkClockGap(now)
    closeGap(now)
    flush()
    port.postMessage({ type: 'end', reason })
  }

  function setBlocked(nextPaused, nextMuted) {
    const waitingForPage = pendingBatches >= maxPendingBatches
    const before = paused ? 'pause' : muted || waitingForPage ? 'interruption' : null
    const after = nextPaused ? 'pause' : nextMuted || waitingForPage ? 'interruption' : null
    paused = nextPaused
    muted = nextMuted
    if (after !== before && (!after || gap?.kind !== after)) {
      // A device notification can precede the first usable input quantum.
      if (!after && gap?.kind === 'interruption') return
      const now = Date.now()
      checkClockGap(now)
      closeGap(now)
      if (after) openGap(now, after)
      else lastInputUntil = now
    }
  }

  function openGap(start, kind) {
    flush()
    position = 0
    area = 0
    lastInputUntil = null
    gap = { start, kind }
  }

  function measureGap(now, open) {
    if (!open) return null
    const duration = Math.round(now - open.start)
    return duration > 0 ? { after_samples: total, duration_ms: duration, kind: open.kind } : null
  }

  function closeGap(now) {
    const observed = measureGap(now, gap)
    if (observed) port.postMessage({ type: 'gap', gap: observed })
    gap = null
  }

  function checkClockGap(now) {
    if (lastInputUntil !== null && now - lastInputUntil >= minimumClockGapMS) {
      openGap(lastInputUntil, 'interruption')
      closeGap(now)
    }
  }

  function checkMissingInput(now) {
    if (gap) return
    lastInputUntil ??= now
    if (now - lastInputUntil < minimumClockGapMS) return
    openGap(lastInputUntil, 'interruption')
    if (!inputMissing) {
      inputMissing = true
      port.postMessage({ type: 'input-missing' })
    }
  }

  function flush(keepPartialFrame = false) {
    if (total === delivered) {
      if (!keepPartialFrame) writeIndex = 0
      return
    }
    const end = writeIndex * sampleBytes
    const frameEnd = end - end % frameBytes
    const frames = buffer.subarray(0, frameEnd)
    const tail = buffer.subarray(frameEnd, end)
    const next = new Uint8Array(buffer.length)
    if (keepPartialFrame) next.set(tail)
    pendingBatches++
    // Checkpoints persist the tail immediately. Its samples appear again as
    // the start of the next complete frame, at the same absolute offset.
    port.postMessage({ type: 'samples', offset: total - writeIndex, frames, tail, peak }, [buffer.buffer])
    delivered = total
    writeIndex = keepPartialFrame ? (end - frameEnd) / sampleBytes : 0
    buffer = next
    view = new DataView(buffer.buffer)
    peak = 0
  }

  function process(inputs) {
    if (ended || paused || muted || pendingBatches >= maxPendingBatches) return true
    const mono = inputs[0]?.[0]
    const now = Date.now()
    if (!mono?.length) {
      checkMissingInput(now)
      return true
    }
    checkClockGap(now)
    closeGap(now)
    if (pageStalled) {
      pageStalled = false
      port.postMessage({ type: 'page-restored' })
    }
    if (inputMissing) {
      inputMissing = false
      port.postMessage({ type: 'input-restored' })
    }
    lastInputAt = now
    lastInputUntil = now + mono.length * 1000 / sampleRate
    for (let frame = 0; frame < mono.length; frame++) {
      const value = mono[frame]
      let pending = rate
      while (pending > 0) {
        const portion = Math.min(pending, sampleRate - position)
        position += portion
        area += portion * value
        pending -= portion
        if (position < sampleRate) continue
        const sample = Math.max(-1, Math.min(1, area / sampleRate))
        peak = Math.max(peak, Math.abs(sample))
        view.setInt16(writeIndex * sampleBytes, Math.round(sample * (sample < 0 ? 32768 : 32767)), true)
        writeIndex++
        total++
        position = 0
        area = 0
        if (writeIndex === batchSize) flush()
        if (total === limit) {
          end('limit')
          return true
        }
        if (pendingBatches >= maxPendingBatches) {
          // Leave room for the page to drain the bounded queue. The next
          // input after an acknowledgment closes the gap and resumes PCM.
          openGap(now + (frame + 1) * 1000 / sampleRate, 'interruption')
          pageStalled = true
          port.postMessage({ type: 'page-stalled' })
          return true
        }
      }
    }
    return true
  }

  return process
}

registerProcessor('recorder-pcm', class extends AudioWorkletProcessor {
  constructor(options) {
    super()
    this.capture = createPCMProcessor(this.port, options.processorOptions.limit * rate)
  }

  process(inputs) {
    return this.capture(inputs)
  }
})
