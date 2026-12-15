import assert from "node:assert/strict"
import { createHash } from "node:crypto"

// Observe the bytes on the wire separately from the application uploader.
// Never retain audio, subprotocol tickets or login headers in the report.
export function observeCaptureStreams(page, receipts) {
  const confirmed = new Map()
  const traces = []
  const errors = []
  page.on("websocket", socket => {
    const match = new URL(socket.url()).pathname.match(/^\/api\/recording-captures\/([^/]+)\/stream$/)
    if (!match) return
    const capture = match[1]
    const digest = createHash("sha256")
    let start, finish
    const trace = { frames: 0, samples: 0, acknowledged: 0, maxInFlight: 0, saved: false }
    traces.push(trace)
    const observe = read => event => {
      if (errors.length) return
      try { read(event.payload) } catch (error) { errors.push(error) }
    }
    socket.on("framesent", observe(payload => {
      if (typeof payload === "string") {
        const message = JSON.parse(payload)
        if (message.type === "start") {
          assert.equal(start, undefined)
          assert.equal(message.capture, capture)
          assert.equal(message.format, "s16le-16000-mono")
          start = message.block
          trace.block = start
        } else {
          assert.equal(message.type, "finish")
          finish = message.chunk
          assert.equal(finish.sequence, start)
          assert.equal(finish.offset, start * 480000)
          assert.equal(finish.samples, trace.samples)
          assert.equal(finish.sha256, digest.digest("hex"))
        }
        return
      }
      assert.ok(trace.ready && !finish)
      assert.equal(trace.samples, trace.frames * 320)
      assert.ok(payload.length > 8 && payload.length <= 648 && payload.length % 2 === 0)
      assert.equal(payload.readUInt32BE(0), start * 1500 + trace.frames)
      assert.equal(payload.readUInt32BE(4), start * 480000 + trace.samples)
      digest.update(payload.subarray(8))
      trace.samples += (payload.length - 8) / 2
      trace.frames++
      trace.maxInFlight = Math.max(trace.maxInFlight, trace.frames - trace.acknowledged)
      assert.ok(trace.maxInFlight <= 100)
    }))
    socket.on("framereceived", observe(payload => {
      const message = JSON.parse(payload)
      if (message.type === "ready") {
        assert.equal(message.next, start * 1500)
        assert.equal(message.timestamp, start * 480000)
        trace.ready = true
      } else if (message.type === "progress") {
        const frames = message.next - start * 1500
        assert.ok(frames > trace.acknowledged && frames <= trace.frames)
        assert.equal(message.timestamp, start * 480000 + Math.min(trace.samples, frames * 320))
        trace.acknowledged = frames
      } else {
        assert.equal(message.type, "saved")
        assert.deepEqual(message.chunk, finish)
        const blocks = receipts.get(capture) ?? new Map()
        blocks.set(start, message.chunk)
        receipts.set(capture, blocks)
        confirmed.set(start, message.chunk)
        trace.saved = true
      }
    }))
  })
  const read = () => {
    if (errors.length) throw errors[0]
    return traces
  }
  read.receipt = block => confirmed.get(block)
  return read
}

// Close the first connection midway, then withhold a real durable receipt
// from the uploader on the second connection. The server runs unmodified.
export async function interruptCaptureStreams(context) {
  await context.addInitScript(() => {
    const faults = window.captureStreamFaults = { disconnected: false, receiptLost: false }
    window.WebSocket = class extends WebSocket {
      constructor(url, protocols) {
        super(url, protocols)
        if (!/^\/api\/recording-captures\/[^/]+\/stream$/.test(new URL(this.url).pathname)) return
        let block, count = 0
        this.addEventListener("message", event => {
          if (block === 1 && JSON.parse(event.data).type === "saved") {
            event.stopImmediatePropagation()
            faults.receiptLost = true
            this.close()
          }
        })
        const send = this.send.bind(this)
        this.send = payload => {
          if (typeof payload === "string") {
            const control = JSON.parse(payload)
            if (control.type === "start") block = control.block
          }
          send(payload)
          if (block === 0 && typeof payload !== "string" && ++count === 25) {
            faults.disconnected = true
            this.close()
          }
        }
      }
    }
  })
}
