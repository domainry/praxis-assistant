import { audioSHA256 } from "@/project-client"
import type { DraftOwner } from "./recording-drafts"

export type FileUploadDraft = {
  key: string
  title: string
  occasion_id?: string
  recorded_at?: number
  fingerprint: string
}

export function fileUploadDraftKey({ tenant, user }: DraftOwner) {
  return `verdent-recorder:file-upload:${JSON.stringify([tenant, user])}`
}

export function validFileRecordingTime(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0 && value <= 253_402_300_799_999
}

export function readFileUploadDraft(key: string): FileUploadDraft | undefined {
  const raw = localStorage.getItem(key)
  if (!raw) return undefined
  try {
    const value = JSON.parse(raw)
    if (typeof value.key === "string" && /^[0-9a-f-]{36}$/.test(value.key) &&
        typeof value.title === "string" && value.title &&
        (value.occasion_id === undefined || typeof value.occasion_id === "string") &&
        (value.recorded_at === undefined || validFileRecordingTime(value.recorded_at)) &&
        typeof value.fingerprint === "string" && /^[0-9a-f]{64}$/.test(value.fingerprint)) return value
  } catch {
    return undefined
  }
  return undefined
}

export async function identifyUploadFile(audio: File, chunkBytes: number, signal: AbortSignal) {
  if (!Number.isSafeInteger(chunkBytes) || chunkBytes <= 0) throw new Error("上传分段大小无效，请刷新后重试。")
  const chunkHashes: string[] = []
  for (let offset = 0; offset < audio.size; offset += chunkBytes) {
    signal.throwIfAborted()
    chunkHashes.push(await audioSHA256(audio.slice(offset, offset + chunkBytes)))
  }
  signal.throwIfAborted()
  const fingerprint = await audioSHA256(new Blob([JSON.stringify([audio.size, chunkBytes, chunkHashes])]))
  return { fingerprint, chunkHashes }
}
