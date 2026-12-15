// @vitest-environment node
import { IDBFactory, IDBObjectStore } from "fake-indexeddb"
import { expect, test, vi } from "vitest"

import { createCaptureBuffer } from "./lib/capture-buffer"
import { checkpointSamples, createPCMChunker, pcmBytesPerSample, pcmSampleRate, type CaptureBlock } from "./lib/pcm-capture"
import { durableDraftSamples, openRecordingDrafts } from "./lib/recording-drafts"
import type { CaptureGap } from "./lib/capture-timeline"

const owner = { tenant: "enterprise-a", user: "operator-a" }
const id = "draft-abc"

test("reopens ordered checkpoints for the same owner and removes only acknowledged audio", async () => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  await storage.begin(id, "项目周会", 1000)
  await storage.append(id, 0, 0, new Blob([new Int16Array([1, -2])]))
  await expect(storage.append(id, 1, 4, new Blob([new Int16Array([8])]))).rejects.toThrow("顺序")
  await storage.append(id, 1, 2, new Blob([new Int16Array([3, -4, 5])]))
  storage.close()

  const restarted = await openRecordingDrafts(owner, factory)
  const sameTenantDifferentUser = await openRecordingDrafts({ ...owner, user: "operator-b" }, factory)
  const sameUserDifferentTenant = await openRecordingDrafts({ ...owner, tenant: "enterprise-b" }, factory)
  expect(await sameTenantDifferentUser.list()).toEqual([])
  expect(await sameUserDifferentTenant.list()).toEqual([])
  await expect(sameTenantDifferentUser.seal(id)).rejects.toThrow("不存在")

  expect(await restarted.list()).toMatchObject([{ id, samples: 5, blocks: 2, sealed: false }])
  await restarted.seal(id)
  await expect(restarted.append(id, 2, 5, new Blob([new Int16Array([6])]))).rejects.toThrow("顺序")
  const first = await restarted.nextBlock(id)
  expect(first).toMatchObject({ sequence: 0, offset: 0, samples: 2 })
  expect(Array.from(new Int16Array(await first!.audio.arrayBuffer()))).toEqual([1, -2])
  expect(await restarted.acknowledge(id, first!)).toBe(2)
  const next = await restarted.nextBlock(id)
  expect(next).toMatchObject({ sequence: 1, offset: 2, samples: 3 })
  expect(Array.from(new Int16Array(await next!.audio.arrayBuffer()))).toEqual([3, -4, 5])
  expect(await restarted.acknowledge(id, next!)).toBe(5)
  expect(await restarted.nextBlock(id)).toBeUndefined()
  expect(await restarted.get(id)).toMatchObject({ title: "项目周会", samples: 5, uploadedBlocks: 2, uploadedSamples: 5 })
  await restarted.remove(id)
  expect(await restarted.list()).toEqual([])
  await expect(restarted.nextBlock(id)).rejects.toThrow("不存在")
  restarted.close()
  sameTenantDifferentUser.close()
  sameUserDifferentTenant.close()
})

test("commits explicit save intent with a sealed draft and keeps a deferred draft available to its owner", async () => {
  const factory = new IDBFactory()
  const ownerStore = await openRecordingDrafts(owner, factory)
  const audio = new Blob([new Int16Array([15, -30])])
  await ownerStore.begin(id, "录音", 1000)
  await ownerStore.checkpointTail(id, { sequence: 0, offset: 0, samples: 2, audio }, [])
  await ownerStore.seal(id, { gaps: [] }, { resumeSave: true })
  ownerStore.close()

  const reopened = await openRecordingDrafts(owner, factory)
  const other = await openRecordingDrafts({ ...owner, user: "operator-b" }, factory)
  expect(await reopened.get(id)).toMatchObject({ sealed: true, resumeSave: true, blocks: 1, samples: 2 })
  expect(await other.get(id)).toBeUndefined()
  await reopened.seal(id, undefined, { resumeSave: false })
  expect(await reopened.get(id)).toMatchObject({ sealed: true, resumeSave: false, blocks: 1, samples: 2 })
  expect(await (await reopened.nextBlock(id))?.audio.arrayBuffer()).toEqual(await audio.arrayBuffer())
  reopened.close()
  other.close()
})

test("moves only the unuploaded PCM into an independent draft and preserves its local timing", async () => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  const boundaryGap: CaptureGap = { after_samples: checkpointSamples, duration_ms: 900, kind: "pause" }
  const tailGap: CaptureGap = { after_samples: checkpointSamples + 2, duration_ms: 650, kind: "interruption" }
  const source = new Blob([new Int16Array(checkpointSamples)])
  const tail = new Blob([new Int16Array([123, -42, 58, -97])])
  await storage.begin(id, "项目周会", 1000, "occasion-a")
  await storage.append(id, 0, 0, source)
  await storage.acknowledge(id, (await storage.nextBlock(id))!)
  await storage.checkpointTail(id, { sequence: 1, offset: checkpointSamples, samples: 4, audio: tail }, [boundaryGap, tailGap])
  await storage.seal(id)

  const total = checkpointSamples + 4
  await expect(storage.moveUnuploadedAudio(id, "continuation", checkpointSamples - 1, total)).rejects.toThrow("重新核对")
  await storage.begin("occupied", "其他录音", 2000)
  await expect(storage.moveUnuploadedAudio(id, "occupied", checkpointSamples, total)).rejects.toThrow()
  expect(await storage.nextBlock(id)).toMatchObject({ sequence: 1, offset: checkpointSamples, samples: 4 })

  const writes = vi.spyOn(IDBObjectStore.prototype, "add")
  try {
    await storage.moveUnuploadedAudio(id, "continuation", checkpointSamples, total)
    expect(writes.mock.contexts.filter((store) => store instanceof IDBObjectStore && store.name === "blocks")).toHaveLength(0)
  } finally {
    writes.mockRestore()
  }
  storage.close()
  const reopened = await openRecordingDrafts(owner, factory)
  expect(await reopened.get(id)).toBeUndefined()
  await reopened.remove(id)
  expect(await reopened.get("occupied")).toMatchObject({ title: "其他录音", samples: 0 })
  expect(await reopened.get("continuation")).toMatchObject({
    title: "项目周会（补存）", createdAt: 31_900, occasionID: "occasion-a", samples: 4, blocks: 1, sealed: true,
    timeline: { gaps: [{ ...tailGap, after_samples: 2 }], end_reason: "draft_ended" },
  })
  const block = await reopened.nextBlock("continuation")
  expect(block).toMatchObject({ sequence: 0, offset: 0, samples: 4 })
  expect(await block?.audio.arrayBuffer()).toEqual(await tail.arrayBuffer())
  reopened.close()
})

test("rebases a second continuation and releases each acknowledged physical block once", async () => {
  const storage = await openRecordingDrafts(owner, new IDBFactory())
  const source = new Blob([new Uint8Array(checkpointSamples * pcmBytesPerSample)])
  const tail = new Blob([new Int16Array([20, -40])])
  const total = 2 * checkpointSamples + 2
  await storage.begin(id, "连续录音", 1000)
  await storage.append(id, 0, 0, source)
  await storage.append(id, 1, checkpointSamples, source)
  await storage.append(id, 2, 2 * checkpointSamples, tail)
  await storage.seal(id)
  await storage.acknowledge(id, (await storage.nextBlock(id))!)
  await storage.moveUnuploadedAudio(id, "first-continuation", checkpointSamples, total)

  const first = (await storage.nextBlock("first-continuation"))!
  expect(first).toMatchObject({ sequence: 0, offset: 0, samples: checkpointSamples })
  await storage.acknowledge("first-continuation", first)
  await storage.moveUnuploadedAudio("first-continuation", "second-continuation", checkpointSamples, checkpointSamples + 2)
  await storage.remove("first-continuation")

  const last = (await storage.nextBlock("second-continuation"))!
  expect(last).toMatchObject({ sequence: 0, offset: 0, samples: 2, checkpoint: { recorded_at: 61_000, blocks: 1 } })
  expect(await last.audio.arrayBuffer()).toEqual(await tail.arrayBuffer())
  const deletion = vi.spyOn(IDBObjectStore.prototype, "delete")
  try {
    expect(await storage.acknowledge("second-continuation", last)).toBe(2)
    await storage.remove("second-continuation")
    const pcmDeletes = deletion.mock.calls.filter((_call, index) => {
      const store = deletion.mock.contexts[index]
      return store instanceof IDBObjectStore && store.name === "blocks"
    })
    expect(pcmDeletes).toEqual([[[JSON.stringify([owner.tenant, owner.user]), id, 2]]])
  } finally {
    deletion.mockRestore()
    storage.close()
  }
})

test("emits exact 30 second checkpoints and persists the final partial block", async () => {
  const blocks: { sequence: number; offset: number; size: number }[] = []
  let saved = 0
  const capture = createCaptureBuffer({
    block: async ({ sequence, offset, audio }) => { blocks.push({ sequence, offset, size: audio.size }) },
    tail: async () => {},
  }, (samples) => { saved = samples }, () => { throw new Error("unexpected checkpoint failure") })

  expect(capture.ingest(new Uint8Array((checkpointSamples - 7) * pcmBytesPerSample))).toBe(true)
  expect(capture.ingest(new Uint8Array((16) * pcmBytesPerSample))).toBe(true)
  expect(await capture.finish()).toBe(true)
  expect(blocks).toEqual([
    { sequence: 0, offset: 0, size: checkpointSamples * 2 },
    { sequence: 1, offset: checkpointSamples, size: 18 },
  ])
  expect(saved).toBe(checkpointSamples + 9)
})

test("splits device bytes on sample boundaries even when reads split a sample", async () => {
  const input = new Int16Array(checkpointSamples + 2)
  input[0] = -123
  input[checkpointSamples] = 1031
  input[checkpointSamples + 1] = -77
  const encoded = new DataView(new ArrayBuffer(input.length * pcmBytesPerSample))
  input.forEach((sample, i) => encoded.setInt16(i * pcmBytesPerSample, sample, true))
  const bytes = new Uint8Array(encoded.buffer)
  const chunker = createPCMChunker()
  const blocks: CaptureBlock[] = []
  const accept = (block: CaptureBlock) => { blocks.push(block); return true }
  const split = checkpointSamples * pcmBytesPerSample - 1
  const packet = bytes.slice(0, split)
  expect(chunker.ingest(packet, accept)).toBe(true)
  packet.fill(0)
  expect(chunker.ingest(bytes.subarray(split), accept)).toBe(true)
  expect(chunker.finish(accept)).toBe(true)
  expect(blocks.map(({ sequence, offset, samples }) => ({ sequence, offset, samples }))).toEqual([
    { sequence: 0, offset: 0, samples: checkpointSamples },
    { sequence: 1, offset: checkpointSamples, samples: 2 },
  ])
  const reassembled = new Uint8Array(await new Blob(blocks.map(({ audio }) => audio)).arrayBuffer())
  expect(Buffer.compare(reassembled, bytes)).toBe(0)

  const interrupted = createPCMChunker()
  interrupted.ingest(new Uint8Array([0]), accept)
  expect(() => interrupted.finish(accept)).toThrow("不完整的 PCM 样本")
})

test("recovers saved gaps and marks the draft ending at the last durable audio", async () => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  const savedGap: CaptureGap = { after_samples: 2, duration_ms: 2350, kind: "interruption" }
  const unrecordedGap: CaptureGap = { after_samples: 90, duration_ms: 850, kind: "pause" }
  await storage.begin(id, "采集中断", 1000)
  await storage.append(id, 0, 0, new Blob([new Int16Array([1, 2, 3, 4])]), [savedGap, unrecordedGap])
  storage.close()

  const reopened = await openRecordingDrafts(owner, factory)
  await reopened.seal(id)
  await reopened.seal(id, { gaps: [], end_reason: "device_ended" })
  expect(await reopened.get(id)).toMatchObject({ samples: 4, sealed: true, timeline: { gaps: [savedGap], end_reason: "draft_ended" } })
  reopened.close()
})

test("checkpoints gaps at already durable audio without waiting for another PCM block", async () => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  const durableGap: CaptureGap = { after_samples: checkpointSamples, duration_ms: 1300, kind: "pause" }
  const beyondCheckpoint: CaptureGap = { after_samples: checkpointSamples + 5, duration_ms: 2100, kind: "interruption" }
  await storage.begin(id, "继续后音频未恢复", 1000)
  await storage.append(id, 0, 0, new Blob([new Int16Array(checkpointSamples)]))
  const first = await storage.nextBlock(id)
  if (!first) throw new Error("the PCM checkpoint should be awaiting upload")
  await Promise.all([storage.checkpointGaps(id, [durableGap, beyondCheckpoint]), storage.acknowledge(id, first)])
  storage.close()

  const reopened = await openRecordingDrafts(owner, factory)
  await reopened.seal(id)
  expect(await reopened.get(id)).toMatchObject({
    samples: checkpointSamples, uploadedSamples: checkpointSamples, blocks: 1, sealed: true,
    timeline: { gaps: [durableGap], end_reason: "draft_ended" },
  })
  reopened.close()
})

test.each([true, false])("seals a draft with exactly one interruption whether input resumed or not (%s)", async (resumed) => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  const observed: CaptureGap = { after_samples: checkpointSamples, duration_ms: 5000, kind: "interruption" }
  const final = { ...observed, duration_ms: 8000 }
  await storage.begin(id, "结束前的采集中断", 1000)
  await storage.append(id, 0, 0, new Blob([new Int16Array(checkpointSamples)]))
  await storage.checkpointOpenGap(id, { ...observed, duration_ms: 4000 }, 0)
  await storage.checkpointOpenGap(id, observed, 0)
  await storage.checkpointOpenGap(id, { ...observed, duration_ms: 1000 }, 0)
  expect((await storage.nextBlock(id))?.checkpoint.timeline.gaps).toEqual([])
  if (resumed) {
    await storage.checkpointGaps(id, [final])
    await storage.checkpointOpenGap(id, { ...observed, duration_ms: 9000 }, 0)
  }
  storage.close()

  const reopened = await openRecordingDrafts(owner, factory)
  await reopened.seal(id, resumed ? { gaps: [final] } : undefined)
  expect((await reopened.nextBlock(id))?.checkpoint.timeline.gaps).toEqual([resumed ? final : observed])
  expect((await reopened.get(id))?.timeline?.end_reason).toBe(resumed ? undefined : "draft_ended")
  reopened.close()
})

test("recovers a checked-in tail after interruption and uploads it only after sealing", async () => {
  const factory = new IDBFactory()
  const storage = await openRecordingDrafts(owner, factory)
  const gap: CaptureGap = { after_samples: checkpointSamples + 2, duration_ms: 840, kind: "pause" }
  await storage.begin(id, "尾段恢复", 1000)
  await storage.append(id, 0, 0, new Blob([new Int16Array(checkpointSamples)]))
  const first = (await storage.nextBlock(id))!
  const tail = new Blob([new Int16Array([8, -17, 41])])
  await Promise.all([
    storage.checkpointTail(id, { sequence: 1, offset: checkpointSamples, samples: 3, audio: tail }, []),
    storage.acknowledge(id, first),
  ])
  await storage.checkpointGaps(id, [gap])
  expect(await storage.nextBlock(id)).toBeUndefined()
  storage.close()

  const reopened = await openRecordingDrafts(owner, factory)
  expect(durableDraftSamples((await reopened.get(id))!)).toBe(checkpointSamples + 3)
  await reopened.seal(id)
  await reopened.seal(id)
  expect(await reopened.get(id)).toMatchObject({
    samples: checkpointSamples + 3, uploadedSamples: checkpointSamples, blocks: 2, sealed: true,
    timeline: { gaps: [gap], end_reason: "draft_ended" },
  })
  const recovered = (await reopened.nextBlock(id))!
  expect(recovered).toMatchObject({ sequence: 1, offset: checkpointSamples, samples: 3 })
  expect(Array.from(new Int16Array(await recovered.audio.arrayBuffer()))).toEqual([8, -17, 41])
  expect(await reopened.acknowledge(id, recovered)).toBe(checkpointSamples + 3)
  expect(await reopened.nextBlock(id)).toBeUndefined()
  reopened.close()
})

test("replaces a checked-in tail when its full block commits", async () => {
  const storage = await openRecordingDrafts(owner, new IDBFactory())
  await storage.begin(id, "完整分段", 1000)
  const prefix = new Blob([new Int16Array([1, 2])])
  await storage.checkpointTail(id, { sequence: 0, offset: 0, samples: 2, audio: prefix }, [])
  const blob = new Blob([prefix, new Int16Array(checkpointSamples - 2)])
  await storage.append(id, 0, 0, blob)
  await storage.seal(id)
  expect(await storage.get(id)).toMatchObject({ samples: checkpointSamples, blocks: 1, tail: undefined })
  const full = (await storage.nextBlock(id))!
  expect(full).toMatchObject({ sequence: 0, offset: 0, samples: checkpointSamples })
  expect(Array.from(new Int16Array(await full.audio.slice(0, 4).arrayBuffer()))).toEqual([1, 2])
  storage.close()
})

test("keeps one periodic tail write pending and reports a tail as local audio only", async () => {
  const progress: [number, boolean][] = []
  const tailWrites: number[] = []
  let release = () => {}
  const pending = new Promise<void>((resolve) => { release = resolve })
  const capture = createCaptureBuffer({
    block: async () => {},
    tail: async ({ samples }) => { tailWrites.push(samples); await pending },
  }, (samples, canUpload) => { progress.push([samples, canUpload]) }, () => { throw new Error("unexpected tail failure") })

  const section = new Uint8Array(5 * pcmSampleRate * pcmBytesPerSample)
  capture.ingest(section)
  capture.ingest(section)
  capture.ingest(section)
  await Promise.resolve()
  expect(tailWrites).toEqual([5 * pcmSampleRate])
  release()
  expect(await capture.finish()).toBe(true)
  expect(progress).toEqual([[5 * pcmSampleRate, false], [15 * pcmSampleRate, true]])
})

test("checkpoints the flushed pause tail after the periodic write finishes", async () => {
  const writes: number[] = []
  const progress: [number, boolean][] = []
  let release = () => {}
  const periodicWrite = new Promise<void>((resolve) => { release = resolve })
  const capture = createCaptureBuffer({
    block: async () => {},
    tail: async ({ samples }) => {
      writes.push(samples)
      if (writes.length === 1) await periodicWrite
    },
  }, (samples, canUpload) => { progress.push([samples, canUpload]) }, () => { throw new Error("unexpected pause checkpoint failure") })

  const periodicSamples = 5 * pcmSampleRate
  const flushedSamples = 341
  capture.ingest(new Uint8Array((periodicSamples) * pcmBytesPerSample))
  capture.ingest(new Uint8Array((flushedSamples) * pcmBytesPerSample))
  const paused = capture.checkpointFlushedTail()
  await Promise.resolve()
  expect(writes).toEqual([periodicSamples])
  expect(progress).toEqual([])

  release()
  await paused
  expect(writes).toEqual([periodicSamples, periodicSamples + flushedSamples])
  expect(progress).toEqual([[periodicSamples, false], [periodicSamples + flushedSamples, false]])
})

test("bounds pending checkpoints and drains already captured blocks when storage pauses", async () => {
  const writes: number[] = []
  let release = () => {}
  const pending = new Promise<void>((resolve) => { release = resolve })
  const capture = createCaptureBuffer({
    block: async ({ sequence }) => { writes.push(sequence); if (sequence === 0) await pending },
    tail: async () => {},
  }, () => {}, () => { throw new Error("unexpected checkpoint failure") })

  const chunk = new Uint8Array(checkpointSamples * pcmBytesPerSample)
  expect(capture.ingest(chunk)).toBe(true)
  expect(capture.ingest(chunk)).toBe(true)
  expect(capture.ingest(chunk)).toBe(false)
  await Promise.resolve()
  expect(writes).toEqual([0])
  release()
  expect(await capture.finish()).toBe(true)
  expect(writes).toEqual([0, 1, 2])
  expect(capture.savedSamples).toBe(checkpointSamples * 3)
})

test("retains committed sample count when a later write hits the device quota", async () => {
  let failures = 0
  const capture = createCaptureBuffer({
    block: async ({ sequence }) => { if (sequence === 1) throw new DOMException("browser quota", "QuotaExceededError") },
    tail: async () => {},
  }, () => {}, () => { failures++ })
  capture.ingest(new Uint8Array((checkpointSamples) * pcmBytesPerSample))
  capture.ingest(new Uint8Array((17) * pcmBytesPerSample))
  expect(await capture.finish()).toBe(false)
  expect(failures).toBe(1)
  expect(capture.savedSamples).toBe(checkpointSamples)
})
