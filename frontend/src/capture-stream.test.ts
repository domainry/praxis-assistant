import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { createCaptureStreams } from "./lib/capture-stream"
import { checkpointSamples } from "./lib/pcm-capture"

function harness() {
  const controller = new AbortController()
  const frames: Uint8Array[] = []
  const control: string[] = []
  const socket = {
    readyState: WebSocket.OPEN, bufferedAmount: 0,
    send(value: string | Uint8Array) {
      if (typeof value === "string") control.push(value)
      else frames.push(value)
    },
    close: vi.fn(),
  } as unknown as WebSocket
  const connect = vi.fn(async () => socket)
  const streams = createCaptureStreams("capture", connect, controller.signal)
  const reply = (data: unknown) => socket.onmessage!.call(socket, new MessageEvent("message", { data: JSON.stringify(data) }))
  async function ready(block = 0) {
    await Promise.resolve()
    socket.onopen!.call(socket, new Event("open"))
    expect(JSON.parse(control[0])).toEqual({ type: "start", capture: "capture", block, format: "s16le-16000-mono" })
    reply({ type: "ready", next: block * 1500, timestamp: block * checkpointSamples })
  }
  return { controller, connect, streams, socket, reply, ready, frames, control }
}

beforeEach(() => { vi.useFakeTimers() })
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it("stops at 100 unacknowledged frames and drops only the transport on sustained backpressure", async () => {
  const { ready, streams, reply, socket, frames } = harness()
  streams.offer(0, new Uint8Array(640))
  await ready()
  streams.offer(320, new Uint8Array(199 * 640))
  expect(frames).toHaveLength(100)
  expect(socket.close).not.toHaveBeenCalled()
  reply({ type: "progress", next: 25, timestamp: 8000 })
  expect(frames).toHaveLength(125)
  streams.offer(200 * 320, new Uint8Array(26 * 640))
  expect(frames).toHaveLength(125)
  expect(streams.forBlock(0)).toBeUndefined()
  expect(socket.close).toHaveBeenCalledOnce()
})

it.each(["ok", "wrong hash", "timeout", "abort", "disconnect"])("verifies a split frame, terminal tail and durable receipt (%s)", async mode => {
  const { ready, streams, controller, frames, reply, control, socket } = harness()
  const offset = checkpointSamples
  streams.offer(offset, new Uint8Array(622).fill(1))
  await ready(1)
  streams.offer(offset + 311, new Uint8Array(50).fill(2))
  const chunk = { sequence: 1, offset, samples: 336, sha256: "a".repeat(64) }
  const checkpoint = { title: "测试", recorded_at: 120, blocks: 2, samples: offset + 336, timeline: { gaps: [] } }
  const result = streams.forBlock(1)!.confirm({ ...chunk, audio: new Blob(), checkpoint }, chunk.sha256)
  expect(frames.map(frame => frame.length)).toEqual([648, 40])
  for (const [i, packet] of frames.entries()) {
    const view = new DataView(packet.buffer)
    expect(view.getUint32(0)).toBe(1500 + i)
    expect(view.getUint32(4)).toBe(offset + i * 320)
  }
  expect(frames[0][629]).toBe(1)
  expect(frames[0][630]).toBe(2)
  expect(JSON.parse(control[1])).toEqual({ type: "finish", chunk, checkpoint })
  if (mode === "timeout") vi.advanceTimersByTime(5000)
  else if (mode === "disconnect") socket.onclose!.call(socket, new CloseEvent("close"))
  else if (mode === "abort") controller.abort()
  else reply({ type: "saved", chunk: { ...chunk, sha256: mode === "ok" ? chunk.sha256 : "b".repeat(64) } })
  await expect(result).resolves.toBe(mode === "ok")
  expect(socket.close).toHaveBeenCalledOnce()
  expect(streams.forBlock(1)).toBeUndefined()
})

it("rejects stale sockets, impossible progress and gaps after going offline", async () => {
  const { connect, ready, streams, reply, socket } = harness()
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false)
  streams.offer(0, new Uint8Array(640))
  online.mockReturnValue(true)
  streams.offer(320, new Uint8Array(640))
  expect(connect).not.toHaveBeenCalled()
  streams.offer(checkpointSamples, new Uint8Array(640))
  await ready(1)
  reply({ type: "progress", next: 1502, timestamp: checkpointSamples + 640 })
  expect(streams.forBlock(1)).toBeUndefined()
  streams.offer(checkpointSamples * 2, new Uint8Array(640))
  streams.close()
  await Promise.resolve()
  expect(socket.close).toHaveBeenCalledTimes(2)
})
