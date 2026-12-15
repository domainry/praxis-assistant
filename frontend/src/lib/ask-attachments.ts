import { identitySession } from "@/auth-client"

export type ParsedAttachment = {
  id: string
  documentId?: string
  name: string
  kind: "document" | "image" | "audio"
  mimeType: string
  sizeBytes: number
  content?: string
  imageDataUrl?: string
  durationMs?: number
  originalChars?: number
  chunkCount?: number
  indexed?: boolean
  outline?: string
  truncated?: boolean
  note?: string
}

export type UploadProgressState = {
  fileName: string
  percent: number
  stage: "uploading" | "indexing"
  resumed: boolean
}

const MAX_IMAGE_EDGE = 1280
const CHUNK_SIZE_BYTES = 512 * 1024 // 512 KiB per chunk

async function compressImageIfNeeded(file: File): Promise<File> {
  if (!file.type.startsWith("image/") || file.type === "image/gif" || file.size < 300 * 1024) {
    return file
  }
  try {
    const bitmap = await createImageBitmap(file)
    const scale = Math.min(1, MAX_IMAGE_EDGE / Math.max(bitmap.width, bitmap.height))
    const width = Math.max(1, Math.round(bitmap.width * scale))
    const height = Math.max(1, Math.round(bitmap.height * scale))
    const canvas = document.createElement("canvas")
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext("2d")
    if (!ctx) {
      bitmap.close()
      return file
    }
    ctx.drawImage(bitmap, 0, 0, width, height)
    bitmap.close()
    const blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob(resolve, "image/jpeg", 0.82),
    )
    if (!blob || blob.size >= file.size) return file
    const nextName = file.name.replace(/\.\w+$/, ".jpg")
    return new File([blob], nextName, { type: "image/jpeg", lastModified: file.lastModified })
  } catch {
    return file
  }
}

function authHeaders(extra?: Record<string, string>): Record<string, string> {
  const current = identitySession()
  const headers: Record<string, string> = { ...(extra ?? {}) }
  if (current?.access_token) headers.Authorization = `Bearer ${current.access_token}`
  if (current?.tenant_id) headers["X-Tenant-ID"] = current.tenant_id
  return headers
}

function buildFingerprint(file: File): string {
  return `${file.name}:${file.size}:${file.lastModified}`
}

export async function uploadAttachmentResumable(
  rawFile: File,
  options?: {
    onProgress?: (state: UploadProgressState) => void
    signal?: AbortSignal
  },
): Promise<ParsedAttachment> {
  const file = await compressImageIfNeeded(rawFile)
  const fingerprint = buildFingerprint(file)

  const initResp = await fetch("/api/assistant/uploads/init", {
    method: "POST",
    headers: authHeaders({ "Content-Type": "application/json" }),
    body: JSON.stringify({
      filename: file.name,
      mime_type: file.type || "application/octet-stream",
      size_bytes: file.size,
      chunk_size: CHUNK_SIZE_BYTES,
      fingerprint,
    }),
    signal: options?.signal,
  })
  const initData = await initResp.json().catch(() => ({})) as {
    upload_id?: string
    chunk_size?: number
    total_chunks?: number
    received_chunks?: number[]
    resumed?: boolean
    message?: string
    error?: { message?: string }
  }
  if (!initResp.ok || !initData.upload_id) {
    throw new Error(initData.error?.message || initData.message || `初始化上传 ${file.name} 失败`)
  }

  const uploadID = initData.upload_id
  const chunkSize = initData.chunk_size || CHUNK_SIZE_BYTES
  const totalChunks = initData.total_chunks || Math.max(1, Math.ceil(file.size / chunkSize))
  const receivedSet = new Set<number>(initData.received_chunks ?? [])
  const resumed = Boolean(initData.resumed && receivedSet.size > 0)

  const report = (completedChunks: number, stage: "uploading" | "indexing") => {
    const pct = stage === "indexing"
      ? 96
      : Math.min(92, Math.round((completedChunks / totalChunks) * 92))
    options?.onProgress?.({
      fileName: file.name,
      percent: pct,
      stage,
      resumed,
    })
  }

  report(receivedSet.size, "uploading")

  let doneChunks = receivedSet.size
  for (let i = 0; i < totalChunks; i++) {
    if (receivedSet.has(i)) continue
    const start = i * chunkSize
    const end = Math.min(file.size, start + chunkSize)
    const slice = file.slice(start, end)

    const putResp = await fetch(`/api/assistant/uploads/${encodeURIComponent(uploadID)}/chunks/${i}`, {
      method: "PUT",
      headers: authHeaders({ "Content-Type": "application/octet-stream" }),
      body: slice,
      signal: options?.signal,
    })
    if (!putResp.ok) {
      const errData = await putResp.json().catch(() => ({})) as { message?: string; error?: { message?: string } }
      throw new Error(errData.error?.message || errData.message || `分片 ${i + 1}/${totalChunks} 上传失败，可重试断点续传`)
    }
    doneChunks += 1
    report(doneChunks, "uploading")
  }

  report(totalChunks, "indexing")

  const completeResp = await fetch(`/api/assistant/uploads/${encodeURIComponent(uploadID)}/complete`, {
    method: "POST",
    headers: authHeaders(),
    signal: options?.signal,
  })
  const payload = await completeResp.json().catch(() => ({})) as {
    document_id?: string
    name?: string
    kind?: "document" | "image" | "audio"
    mime_type?: string
    size_bytes?: number
    content?: string
    image_data_url?: string
    duration_ms?: number
    original_chars?: number
    chunk_count?: number
    indexed?: boolean
    outline?: string
    truncated?: boolean
    note?: string
    message?: string
    error?: { message?: string }
  }
  if (!completeResp.ok) {
    throw new Error(payload.error?.message || payload.message || `解析 ${file.name} 失败（HTTP ${completeResp.status}）`)
  }
  return {
    id: payload.document_id || `${file.name}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
    documentId: payload.document_id,
    name: payload.name || file.name,
    kind: payload.kind || "document",
    mimeType: payload.mime_type || file.type,
    sizeBytes: payload.size_bytes ?? file.size,
    content: payload.content,
    imageDataUrl: payload.image_data_url,
    durationMs: payload.duration_ms,
    originalChars: payload.original_chars,
    chunkCount: payload.chunk_count,
    indexed: payload.indexed,
    outline: payload.outline,
    truncated: payload.truncated,
    note: payload.note,
  }
}

export async function transcribeVoiceBlob(blob: Blob, filename = "voice.webm"): Promise<{ text: string; duration_ms: number }> {
  const form = new FormData()
  form.append("audio", blob, filename)
  const response = await fetch("/api/assistant/transcribe", {
    method: "POST",
    headers: authHeaders(),
    body: form,
  })
  const payload = await response.json().catch(() => ({})) as {
    text?: string
    duration_ms?: number
    message?: string
    error?: { message?: string }
  }
  if (!response.ok) {
    throw new Error(payload.error?.message || payload.message || `语音转写失败（HTTP ${response.status}）`)
  }
  return {
    text: (payload.text || "").trim(),
    duration_ms: payload.duration_ms ?? 0,
  }
}
