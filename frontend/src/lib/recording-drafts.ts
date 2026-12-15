import { maxCaptureGaps, type CaptureGap, type CaptureTimeline } from "./capture-timeline"
import { checkpointSamples, pcmBytesPerSample, pcmSampleRate, type CaptureBlock, type DraftCaptureBlock } from "./pcm-capture"

export const localDraftCapacity = 256 * 1024 * 1024

const draftStore = "drafts"
const blockStore = "blocks"

export type DraftOwner = { tenant: string; user: string }
export type RecordingDraft = {
  id: string
  title: string
  occasionID?: string
  createdAt: number
  samples: number
  blocks: number
  uploadedSamples?: number
  uploadedBlocks?: number
  tail?: Blob
  sealed: boolean
  resumeSave?: boolean
  timeline?: CaptureTimeline
}

type BlockOrigin = { id: string; sequenceOffset: number; sampleOffset: number }
type DraftRecord = RecordingDraft & {
  owner: string
  blockOrigin?: BlockOrigin
  openGap?: { gap: CaptureGap; closedGaps: number }
}
type BlockRecord = CaptureBlock & { owner: string; draft: string }

function blockOrigin(draft: DraftRecord): BlockOrigin {
  return draft.blockOrigin ?? { id: draft.id, sequenceOffset: 0, sampleOffset: 0 }
}

export function durableDraftSamples(draft: RecordingDraft) {
  return draft.samples + (draft.tail?.size ?? 0) / pcmBytesPerSample
}

function requestResult<T>(request: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

function transactionComplete(transaction: IDBTransaction) {
  return new Promise<void>((resolve, reject) => {
    transaction.oncomplete = () => resolve()
    transaction.onabort = () => reject(transaction.error ?? new Error("本地录音写入被中断。"))
  })
}

function ownerKey(owner: DraftOwner) {
  return JSON.stringify([owner.tenant, owner.user])
}

export function acquireCaptureLock(owner: DraftOwner, waitSignal?: AbortSignal) {
  return acquireDraftLock(`verdent-recorder:${ownerKey(owner)}`, waitSignal)
}

export function acquireDraftLock(key: string, waitSignal?: AbortSignal) {
  return new Promise<(() => void) | undefined>((resolve, reject) => {
    if (!navigator.locks) {
      reject(new Error("当前浏览器无法安全保存录音草稿，请使用支持 Web Locks 的浏览器。"))
      return
    }
    const options = waitSignal ? { signal: waitSignal } : { ifAvailable: true }
    void navigator.locks.request(key, options, async (lock) => {
      if (!lock) {
        resolve(undefined)
        return
      }
      await new Promise<void>((release) => resolve(release))
    }).catch(reject)
  })
}

export async function openRecordingDrafts(owner: DraftOwner, factory = indexedDB) {
  const opening = factory.open("verdent-recorder", 1)
  opening.onupgradeneeded = () => {
    const db = opening.result
    db.createObjectStore(draftStore, { keyPath: ["owner", "id"] }).createIndex("owner", "owner")
    db.createObjectStore(blockStore, { keyPath: ["owner", "draft", "sequence"] }).createIndex("draft", ["owner", "draft"])
  }
  const db = await requestResult(opening)
  const key = ownerKey(owner)
  db.onversionchange = close

  function close() { db.close() }

  async function list(): Promise<RecordingDraft[]> {
    const drafts: DraftRecord[] = await requestResult(db.transaction(draftStore).objectStore(draftStore).index("owner").getAll(key))
    return drafts.sort((left, right) => right.createdAt - left.createdAt)
  }

  async function get(id: string): Promise<RecordingDraft | undefined> {
    return requestResult(db.transaction(draftStore).objectStore(draftStore).get([key, id]))
  }

  async function begin(id: string, title: string, createdAt: number, occasionID?: string) {
    const transaction = db.transaction(draftStore, "readwrite", { durability: "strict" })
    transaction.objectStore(draftStore).add({ owner: key, id, title, occasionID, createdAt, samples: 0, blocks: 0, sealed: false } satisfies DraftRecord)
    await transactionComplete(transaction)
  }

  async function append(id: string, sequence: number, offset: number, audio: Blob, gaps: CaptureGap[] = []) {
    const samples = audio.size / pcmBytesPerSample
    if (!Number.isSafeInteger(samples) || samples < 1 || samples > checkpointSamples) {
      throw new Error("录音分段大小无效。")
    }
    const transaction = db.transaction([draftStore, blockStore], "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft || draft.sealed || draft.blocks !== sequence || draft.samples !== offset || audio.size < (draft.tail?.size ?? 0)) {
      throw new Error("录音草稿的分段顺序无效。")
    }
    transaction.objectStore(blockStore).add({ owner: key, draft: id, sequence, offset, samples, audio } satisfies BlockRecord)
    const received = offset + samples
    drafts.put({ ...draft, samples: received, blocks: sequence + 1, tail: undefined,
      timeline: { gaps: gaps.filter((gap) => gap.after_samples <= received) } } satisfies DraftRecord)
    await transactionComplete(transaction)
  }

  async function checkpointTail(id: string, tail: CaptureBlock, gaps: CaptureGap[]) {
    if (!Number.isSafeInteger(tail.samples) || tail.samples < 1 || tail.samples >= checkpointSamples ||
        tail.audio.size !== tail.samples * pcmBytesPerSample) throw new Error("录音尾段大小无效。")
    const transaction = db.transaction(draftStore, "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft || draft.sealed || draft.blocks !== tail.sequence || draft.samples !== tail.offset || tail.audio.size < (draft.tail?.size ?? 0)) {
      throw new Error("录音草稿的尾段顺序无效。")
    }
    drafts.put({ ...draft, tail: tail.audio,
      timeline: { gaps: gaps.filter((gap) => gap.after_samples <= tail.offset + tail.samples) } } satisfies DraftRecord)
    await transactionComplete(transaction)
  }

  async function checkpointGaps(id: string, gaps: CaptureGap[]) {
    const transaction = db.transaction(draftStore, "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft) throw new Error("本地录音草稿不存在。")
    if (!draft.sealed) {
      const durableGaps = gaps.filter((gap) => gap.after_samples <= durableDraftSamples(draft))
      if (durableGaps.length > (draft.timeline?.gaps.length ?? 0)) {
        drafts.put({ ...draft, timeline: { gaps: durableGaps } } satisfies DraftRecord)
      }
    }
    await transactionComplete(transaction)
  }

  async function checkpointOpenGap(id: string, gap: CaptureGap, closedGaps: number) {
    const transaction = db.transaction(draftStore, "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft) throw new Error("本地录音草稿不存在。")
    const previous = draft.openGap
    if (!draft.sealed && closedGaps < maxCaptureGaps && closedGaps === (draft.timeline?.gaps.length ?? 0) &&
        gap.after_samples <= durableDraftSamples(draft) &&
        (previous?.closedGaps !== closedGaps || previous.gap.duration_ms < gap.duration_ms)) {
      drafts.put({ ...draft, openGap: { gap, closedGaps } } satisfies DraftRecord)
    }
    await transactionComplete(transaction)
  }

  async function seal(id: string, timeline?: CaptureTimeline, { resumeSave }: { resumeSave?: boolean } = {}) {
    const transaction = db.transaction([draftStore, blockStore], "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft) throw new Error("本地录音草稿不存在。")
    if (!draft.sealed) {
      const result: CaptureTimeline = timeline ?? { gaps: draft.timeline?.gaps ?? [], end_reason: "draft_ended" }
      const samples = durableDraftSamples(draft)
      let blocks = draft.blocks
      if (draft.tail) {
        transaction.objectStore(blockStore).add({ owner: key, draft: id, sequence: blocks, offset: draft.samples,
          samples: samples - draft.samples, audio: draft.tail } satisfies BlockRecord)
        blocks++
      }
      const gaps = result.gaps.filter((gap) => gap.after_samples <= samples)
      const open = draft.openGap
      if (open && open.closedGaps === result.gaps.length && open.gap.after_samples <= samples) gaps.push(open.gap)
      drafts.put({ ...draft, samples, blocks, tail: undefined, openGap: undefined, sealed: true,
        resumeSave: resumeSave ?? draft.resumeSave, timeline: { ...result, gaps } } satisfies DraftRecord)
    } else if (resumeSave !== undefined && draft.resumeSave !== resumeSave) {
      drafts.put({ ...draft, resumeSave } satisfies DraftRecord)
    }
    await transactionComplete(transaction)
  }

  async function nextBlock(id: string): Promise<DraftCaptureBlock | undefined> {
    const transaction = db.transaction([draftStore, blockStore])
    const draft: DraftRecord | undefined = await requestResult(transaction.objectStore(draftStore).get([key, id]))
    if (!draft) throw new Error("本地录音草稿不存在。")
    const sequence = draft.uploadedBlocks ?? 0
    const offset = draft.uploadedSamples ?? 0
    if (sequence === draft.blocks) return undefined
    const origin = blockOrigin(draft)
    const block: BlockRecord | undefined = await requestResult(transaction.objectStore(blockStore)
      .get([key, origin.id, origin.sequenceOffset + sequence]))
    if (!block || block.offset !== origin.sampleOffset + offset || block.audio.size !== block.samples * pcmBytesPerSample) {
      throw new Error("本地录音草稿的音频分段不完整。")
    }
    const samples = offset + block.samples
    return { sequence, offset, samples: block.samples, audio: block.audio, checkpoint: {
      title: draft.title, recorded_at: draft.createdAt, occasion_id: draft.occasionID,
      blocks: sequence + 1, samples,
      timeline: {
        gaps: (draft.timeline?.gaps ?? []).filter((gap) => gap.after_samples <= samples),
        end_reason: draft.sealed && samples === draft.samples ? draft.timeline?.end_reason : undefined,
      },
    } }
  }

  async function acknowledge(id: string, block: CaptureBlock) {
    const transaction = db.transaction([draftStore, blockStore], "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (!draft || block.sequence !== (draft.uploadedBlocks ?? 0) || block.offset !== (draft.uploadedSamples ?? 0) || block.sequence >= draft.blocks) {
      throw new Error("录音分段的上传回执与本地草稿不一致。")
    }
    const uploadedSamples = block.offset + block.samples
    drafts.put({ ...draft, uploadedBlocks: block.sequence + 1, uploadedSamples } satisfies DraftRecord)
    const origin = blockOrigin(draft)
    transaction.objectStore(blockStore).delete([key, origin.id, origin.sequenceOffset + block.sequence])
    await transactionComplete(transaction)
    return uploadedSamples
  }

  async function moveUnuploadedAudio(id: string, continuationID: string, savedSamples: number, expectedSamples: number) {
    const transaction = db.transaction([draftStore, blockStore], "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    const prefixBlocks = draft?.uploadedBlocks ?? 0
    if (!draft?.sealed || draft.samples !== expectedSamples || savedSamples !== draft.uploadedSamples ||
        savedSamples !== prefixBlocks * checkpointSamples || savedSamples <= 0 || savedSamples >= draft.samples) {
      throw new Error("本地草稿与服务端录音进度已变化，请重新核对。")
    }

    const origin = blockOrigin(draft)
    const scan = transaction.objectStore(blockStore).index("draft").openCursor([key, origin.id])
    let sequence = prefixBlocks
    let offset = savedSamples
    for (let cursor = await requestResult(scan); cursor; cursor = await requestResult(scan)) {
      const block: BlockRecord = cursor.value
      const samples = Math.min(checkpointSamples, draft.samples - offset)
      if (block.sequence !== origin.sequenceOffset + sequence || block.offset !== origin.sampleOffset + offset || block.samples !== samples ||
          samples <= 0 || block.audio.size !== samples * pcmBytesPerSample) {
        throw new Error("本地剩余音频的分段不连续。")
      }
      sequence++
      offset += samples
      cursor.continue()
    }
    if (sequence !== draft.blocks || offset !== draft.samples) throw new Error("本地剩余音频不完整。")

    let createdAt = draft.createdAt + Math.floor(savedSamples * 1000 / pcmSampleRate)
    const gaps: CaptureGap[] = []
    for (const gap of draft.timeline?.gaps ?? []) {
      if (gap.after_samples <= savedSamples) createdAt += gap.duration_ms
      else gaps.push({ ...gap, after_samples: gap.after_samples - savedSamples })
    }
    const suffix = "（补存）"
    const title = `${Array.from(draft.title).slice(0, 160 - suffix.length).join("")}${suffix}`
    // Replace the draft and rebase its offsets atomically. Its PCM remains at
    // the original keys until the continuation is acknowledged or removed.
    drafts.add({
      owner: key, id: continuationID, title, occasionID: draft.occasionID,
      createdAt, samples: draft.samples - savedSamples, blocks: draft.blocks - prefixBlocks, sealed: true,
      blockOrigin: { id: origin.id, sequenceOffset: origin.sequenceOffset + prefixBlocks, sampleOffset: origin.sampleOffset + savedSamples },
      timeline: { ...draft.timeline, gaps },
    } satisfies DraftRecord)
    drafts.delete([key, id])
    await transactionComplete(transaction)
  }

  async function remove(id: string) {
    const transaction = db.transaction([draftStore, blockStore], "readwrite", { durability: "strict" })
    const drafts = transaction.objectStore(draftStore)
    const draft: DraftRecord | undefined = await requestResult(drafts.get([key, id]))
    if (draft) {
      const blocks = transaction.objectStore(blockStore)
      const keys = await requestResult(blocks.index("draft").getAllKeys([key, blockOrigin(draft).id]))
      for (const blockKey of keys) blocks.delete(blockKey)
      drafts.delete([key, id])
    }
    await transactionComplete(transaction)
  }

  return {
    close, list, get, begin, append, checkpointTail, checkpointGaps, checkpointOpenGap, seal, nextBlock,
    acknowledge, moveUnuploadedAudio, remove,
  }
}

export type RecordingDrafts = Awaited<ReturnType<typeof openRecordingDrafts>>
