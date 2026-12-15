import { readFileSync } from "node:fs"
import { runInNewContext } from "node:vm"
import { URL as NodeURL } from "node:url"
import { expect, test } from "vitest"
import type { CaptureGap } from "./lib/capture-timeline"

type WorkletMessage = { type: string; offset?: number; frames?: Uint8Array; tail?: Uint8Array; peak?: number; reason?: string; gap?: CaptureGap }

function recordedSamples(messages: WorkletMessage[]) {
  const pcm: number[] = []
  for (const { frames, tail, offset } of messages) {
    if (!frames || !tail || offset === undefined) continue
    expect(frames.byteLength % 640).toBe(0)
    expect(tail.byteLength % 2).toBe(0)
    expect(tail.byteLength).toBeLessThan(640)
    expect(offset).toBeLessThanOrEqual(pcm.length)
    const batch = new DataView(frames.buffer, frames.byteOffset, frames.byteLength + tail.byteLength)
    for (let i = (pcm.length - offset) * 2; i < batch.byteLength; i += 2) pcm.push(batch.getInt16(i, true))
  }
  return pcm
}

function createWorklet(limit: number, inputRate = 48_000) {
  const read = readFileSync(new NodeURL("./lib/pcm-worklet.js", import.meta.url), "utf8")
  const messages: WorkletMessage[] = []
  let clock = 0
  type Processor = {
    port: { onmessage: (event: { data: string | { type: "context-suspended"; observedAt: number } }) => void }
    process: (input: Float32Array[][]) => boolean
  }
  type ProcessorConstructor = new (options: { processorOptions: { limit: number } }) => Processor
  const registration: { create?: ProcessorConstructor } = {}
  runInNewContext(read, {
    sampleRate: inputRate,
    Date: { now: () => clock },
    AudioWorkletProcessor: class { port = { postMessage: (message: WorkletMessage) => messages.push(message) } },
    registerProcessor: (name: string, processor: ProcessorConstructor) => {
      expect(name).toBe("recorder-pcm")
      registration.create = processor
    },
  })
  const create = registration.create
  expect(create).toBeDefined()
  if (!create) throw new Error("audio processor was not registered")
  return { processor: new create({ processorOptions: { limit } }), messages, advance: (ms: number) => { clock += ms } }
}

test("resamples a 48 kHz input to mono PCM and excludes paused samples", () => {
  const { processor, messages } = createWorklet(1)
  processor.process([[new Float32Array(4800).fill(0.25)]])
  processor.port.onmessage({ data: "pause" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "paused"])
  processor.process([[new Float32Array(4800).fill(0.8)]])
  processor.port.onmessage({ data: "resume" })
  processor.process([[new Float32Array(4800).fill(-0.25)]])
  processor.port.onmessage({ data: "stop" })
  const pcm = recordedSamples(messages)
  expect(pcm.length).toBe(3200)
  expect(pcm.slice(0, 1600).every((sample) => sample === 8192)).toBe(true)
  expect(pcm.slice(1600).every((sample) => sample === -8192)).toBe(true)
  expect(messages.at(-1)).toEqual({ type: "end", reason: "stopped" })
})

test("preserves PCM sample counts across 44.1 kHz callbacks and clips to signed 16 bits", () => {
  const { processor, messages } = createWorklet(1, 44_100)
  for (const level of [1.1, -1.1]) {
    for (const size of [128, 128, 128, 57]) {
      processor.process([[new Float32Array(size).fill(level)]])
    }
  }
  processor.port.onmessage({ data: "stop" })
  const pcm = recordedSamples(messages)
  expect(pcm).toEqual([...Array(160).fill(32767), ...Array(160).fill(-32768)])
})

test("flushes exactly the allowed samples and cannot restart a completed recording", () => {
  const { processor, messages } = createWorklet(1)
  processor.process([[new Float32Array(49_000)]])
  processor.port.onmessage({ data: "resume" })
  processor.process([[new Float32Array(6000)]])
  processor.port.onmessage({ data: "stop" })
  expect(recordedSamples(messages).length).toBe(16_000)
  expect(messages.filter((message) => message.type === "end")).toEqual([{ type: "end", reason: "limit" }])
  expect(messages.at(-1)?.type).toBe("end")
})

test("a checkpoint hands off the incomplete batch without ending capture", () => {
  const { processor, messages, advance } = createWorklet(60)
  processor.process([[new Float32Array(4800).fill(.25)]])
  advance(100)
  processor.port.onmessage({ data: "checkpoint" })
  processor.port.onmessage({ data: "checkpoint" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "checkpointed", "checkpointed"])
  expect(recordedSamples([messages[0]]).length).toBe(1600)
  advance(300)
  processor.process([[new Float32Array(4800).fill(-.25)]])
  advance(100)
  processor.port.onmessage({ data: "stop" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "checkpointed", "checkpointed", "samples", "end"])
  const pcm = recordedSamples(messages)
  expect(pcm).toEqual([...Array(1600).fill(8192), ...Array(1600).fill(-8192)])
})

test.each(["pause", "mute", "suspended"])("checkpoints a still-open %s gap without ending it", (cause) => {
  const { processor, messages, advance } = createWorklet(60)
  const input = [[new Float32Array(4800).fill(.25)]]
  processor.process(input)
  advance(100)
  if (cause !== "suspended") processor.port.onmessage({ data: cause })
  advance(1500)
  processor.port.onmessage({ data: "checkpoint" })
  const gap = { after_samples: 1600, duration_ms: 1500, kind: cause === "pause" ? "pause" : "interruption" }
  expect(messages.at(-1)).toEqual({ type: "checkpointed", gap })
  expect(messages.some((message) => message.type === "gap")).toBe(false)

  advance(500)
  if (cause === "pause") processor.port.onmessage({ data: "resume" })
  if (cause === "mute") processor.port.onmessage({ data: "unmute" })
  processor.process(input)
  expect(messages.filter((message) => message.type === "gap")).toEqual([
    { type: "gap", gap: { ...gap, duration_ms: 2000 } },
  ])
})

test("checkpoints a partial frame and completes the same frame after capture continues", () => {
  const { processor, messages, advance } = createWorklet(60)
  processor.process([[new Float32Array(1302).fill(.25)]])
  advance(28)
  processor.port.onmessage({ data: "checkpoint" })
  processor.port.onmessage({ data: "checkpoint" })
  processor.process([[new Float32Array(618).fill(-.25)]])
  processor.port.onmessage({ data: "stop" })

  const packets = messages.filter(message => message.type === "samples")
  expect(packets.map(({ offset, frames, tail }) => [offset, frames?.byteLength, tail?.byteLength]))
    .toEqual([[0, 640, 228], [320, 640, 0]])
  expect(Array.from(packets[1].frames?.slice(0, 2) ?? [])).toEqual([0, 32])
  expect(recordedSamples(messages)).toEqual([...Array(434).fill(8192), ...Array(206).fill(-8192)])
})

test("bounds queued audio while the page is stalled and resumes with an interruption", () => {
  const { processor, messages, advance } = createWorklet(60)
  processor.process([[new Float32Array(48_000 * 11).fill(0.25)]])
  expect(messages.filter((message) => message.type === "samples")).toHaveLength(68)
  expect(messages.at(-1)).toEqual({ type: "page-stalled" })
  advance(10_000)
  processor.process([[new Float32Array(48_000).fill(0.8)]])
  expect(messages.filter((message) => message.type === "samples")).toHaveLength(68)
  advance(1000)
  for (let index = 0; index < 68; index++) processor.port.onmessage({ data: "samples-received" })
  processor.process([[new Float32Array(4800).fill(-0.25)]])
  advance(100)
  processor.port.onmessage({ data: "stop" })

  const queued = 68 * 1920
  const pcm = recordedSamples(messages)
  expect(pcm.slice(0, queued).every((sample) => sample === 8192)).toBe(true)
  expect(pcm.slice(queued)).toEqual(Array(1600).fill(-8192))
  expect(messages.filter((message) => message.type === "gap")).toEqual([
    { type: "gap", gap: { after_samples: queued, duration_ms: 2840, kind: "interruption" } },
  ])
  expect(messages.filter((message) => message.type === "page-restored")).toHaveLength(1)
  expect(messages.filter((message) => message.type === "end")).toEqual([{ type: "end", reason: "stopped" }])
})

test("acknowledged audio batches can continue beyond the pending message limit", () => {
  const { processor, messages } = createWorklet(60)
  for (let second = 0; second < 12; second++) {
    const count = messages.length
    processor.process([[new Float32Array(48_000)]])
    for (let index = count; index < messages.length; index++) {
      processor.port.onmessage({ data: "samples-received" })
    }
  }
  processor.port.onmessage({ data: "stop" })
  expect(recordedSamples(messages).length).toBe(12 * 16_000)
  expect(messages.at(-1)).toEqual({ type: "end", reason: "stopped" })
})

test("records separate timing gaps for a suspended input and an intentional pause", () => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.3)]]
  processor.process(audio)
  advance(2100)
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "pause" })
  advance(1300)
  processor.process(audio)
  processor.port.onmessage({ data: "resume" })
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "interrupt" })
  expect(messages.filter((message) => message.type === "gap").map((message) => message.gap)).toEqual([
    { after_samples: 1600, duration_ms: 2000, kind: "interruption" },
    { after_samples: 3200, duration_ms: 1300, kind: "pause" },
  ])
  expect(messages.map((message) => message.type)).toEqual(["samples", "gap", "samples", "paused", "gap", "samples", "end"])
  expect(recordedSamples(messages).length).toBe(4800)
  expect(messages.at(-1)).toEqual({ type: "end", reason: "interrupted" })
})

test.each(["resume", "stop"])("keeps a confirmed sub-second AudioContext suspension when the user chooses %s", (action) => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.3)]]
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: { type: "context-suspended", observedAt: 100 } })
  advance(375)
  processor.port.onmessage({ data: "checkpoint" })
  expect(messages.at(-1)).toEqual({ type: "checkpointed", gap: { after_samples: 1600, duration_ms: 375, kind: "interruption" } })
  advance(75)
  if (action === "resume") {
    processor.process(audio)
    advance(100)
  }
  processor.port.onmessage({ data: "stop" })
  expect(messages.filter(({ type }) => type === "gap")).toEqual([
    { type: "gap", gap: { after_samples: 1600, duration_ms: 450, kind: "interruption" } },
  ])
  expect(recordedSamples(messages)).toHaveLength(action === "resume" ? 3200 : 1600)
  expect(messages.at(-1)).toEqual({ type: "end", reason: "stopped" })
})

test("a delayed context event cannot place a gap after newer input", () => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.3)]]
  processor.process(audio)
  advance(450)
  processor.process(audio)
  processor.port.onmessage({ data: { type: "context-suspended", observedAt: 100 } })
  advance(100)
  processor.port.onmessage({ data: "stop" })
  expect(messages.some(({ type }) => type === "gap")).toBe(false)
  expect(recordedSamples(messages)).toHaveLength(3200)
})

test("a context suspension during manual pause stays part of that pause", () => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.3)]]
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "pause" })
  advance(100)
  processor.port.onmessage({ data: { type: "context-suspended", observedAt: 200 } })
  advance(500)
  processor.port.onmessage({ data: "resume" })
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "stop" })
  expect(messages.filter(({ type }) => type === "gap")).toEqual([
    { type: "gap", gap: { after_samples: 1600, duration_ms: 600, kind: "pause" } },
  ])
  expect(recordedSamples(messages)).toHaveLength(3200)
})

test("excludes muted device samples and labels only the measured muted interval", () => {
  const { processor, messages, advance } = createWorklet(60)
  processor.process([[new Float32Array(4800).fill(.2)]])
  advance(100)
  processor.port.onmessage({ data: "mute" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "muted"])
  processor.process([[new Float32Array(4800).fill(.9)]])
  advance(1500)
  processor.port.onmessage({ data: "unmute" })
  processor.process([[new Float32Array(4800).fill(.2)]])
  processor.port.onmessage({ data: "stop" })
  expect(messages.filter((message) => message.type === "gap").map((message) => message.gap)).toEqual([
    { after_samples: 1600, duration_ms: 1500, kind: "interruption" },
  ])
  expect(recordedSamples(messages)).toEqual(Array(3200).fill(6553))
})

test.each([450, 1600])("counts the %i ms without input after the microphone unmutes", (restartDelay) => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.2)]]
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "mute" })
  advance(600)
  processor.port.onmessage({ data: "unmute" })
  processor.process([[]])
  advance(restartDelay)
  processor.process([[]])
  expect(messages.map(({ type }) => type)).toEqual(["samples", "muted"])

  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "stop" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "muted", "gap", "input-restored", "samples", "end"])
  expect(messages[2].gap).toEqual({ after_samples: 1600, duration_ms: 600 + restartDelay, kind: "interruption" })
  expect(recordedSamples(messages)).toEqual(Array(3200).fill(6553))
})

test("closes the interruption at stop when audio has not returned", () => {
  const { processor, messages, advance } = createWorklet(60)
  processor.process([[new Float32Array(4800).fill(.2)]])
  advance(100)
  processor.port.onmessage({ data: "mute" })
  advance(600)
  processor.port.onmessage({ data: "unmute" })
  advance(450)
  processor.port.onmessage({ data: "stop" })

  expect(messages.map(({ type }) => type)).toEqual(["samples", "muted", "gap", "end"])
  expect(messages[2].gap).toEqual({ after_samples: 1600, duration_ms: 1050, kind: "interruption" })
  expect(recordedSamples([messages[0]]).length).toBe(1600)
})

test("separates the user's pause from waiting for input after resume", () => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.2)]]
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "pause" })
  advance(1300)
  processor.port.onmessage({ data: "resume" })
  expect(messages.at(-1)?.gap).toEqual({ after_samples: 1600, duration_ms: 1300, kind: "pause" })
  processor.process([[]])
  advance(2000)
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "stop" })

  expect(messages.filter((message) => message.type === "gap").map((message) => message.gap)).toEqual([
    { after_samples: 1600, duration_ms: 1300, kind: "pause" },
    { after_samples: 1600, duration_ms: 2000, kind: "interruption" },
  ])
  expect(recordedSamples(messages)).toEqual(Array(3200).fill(6553))
})

test("flushes on sustained missing input and records a single gap through a mute event", () => {
  const { processor, messages, advance } = createWorklet(60)
  const audio = [[new Float32Array(4800).fill(.2)]]
  processor.process(audio)
  advance(1099)
  processor.process([[]])
  expect(messages).toEqual([])
  advance(1)
  processor.process([[]])
  expect(messages.map(({ type }) => type)).toEqual(["samples", "input-missing"])
  advance(300)
  processor.process([[]])
  processor.port.onmessage({ data: "mute" })
  advance(400)
  processor.port.onmessage({ data: "unmute" })
  processor.process(audio)
  advance(100)
  processor.port.onmessage({ data: "stop" })
  expect(messages.map(({ type }) => type)).toEqual(["samples", "input-missing", "muted", "gap", "input-restored", "samples", "end"])
  expect(messages.find(({ type }) => type === "gap")?.gap).toEqual({ after_samples: 1600, duration_ms: 1700, kind: "interruption" })
  expect(recordedSamples(messages)).toEqual(Array(3200).fill(6553))
})
