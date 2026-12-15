import { validFileRecordingTime } from "./file-upload-draft"
import type { DraftOwner } from "./recording-drafts"

type ClipPart = {
  file: File
  title: string
  uploadID: string
  fingerprint: string
  startMS: number
  durationMS: number
}

export type ClipBundle = {
  archiveSHA: string
  chunkBytes: number
  parts: [ClipPart, ...ClipPart[]]
}

export type ClipImportSettings = {
  recordedAt?: number
  occasion?: { id: string; title: string }
}

const checksum = /^[0-9a-f]{64}$/
const uploadID = /^clip-v1-[0-9a-f]{64}$/
const PCM_BYTES_PER_MS = 32
const WAV_HEADER_BYTES = 44

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

function invalidBundle() {
  return new Error("请选择包含 manifest.json 和全部 WAV 的 Clip 分卷目录。")
}

export async function readClipBundle(files: readonly File[]): Promise<ClipBundle> {
  const root = files[0]?.webkitRelativePath.split("/")[0]
  if (!root) throw invalidBundle()
  const directFiles = new Map<string, File>()
  for (const file of files) {
    if (file.webkitRelativePath !== `${root}/${file.name}`) continue
    if (directFiles.has(file.name)) throw invalidBundle()
    directFiles.set(file.name, file)
  }
  const index = directFiles.get("manifest.json")
  if (!index || index.size > directFiles.size * 512 + 4096) throw invalidBundle()
  let metadata: unknown
  try {
    metadata = JSON.parse(await index.text())
  } catch {
    throw invalidBundle()
  }
  if (!object(metadata) || metadata.format !== "recorder-clip-bundle-v1") {
    throw new Error("此分卷清单没有设备存档校验信息，请用新版适配器从已校验的 Clip 存档重新导出。")
  }
  const archiveSHA = metadata.clip_archive_sha256
  const chunkBytes = metadata.file_chunk_bytes
  const entries = metadata.parts
  if (typeof archiveSHA !== "string" || !checksum.test(archiveSHA) ||
      typeof chunkBytes !== "number" || !Number.isSafeInteger(chunkBytes) || chunkBytes <= 0 ||
      !Array.isArray(entries) || entries.length === 0 || entries.length >= directFiles.size ||
      metadata.sample_rate !== 16000 || metadata.channels !== 1 || metadata.sample_width !== 2) {
    throw invalidBundle()
  }

  let start = 0
  const keys = new Set<string>()
  const parts = entries.map((entry: unknown, index) => {
    if (!object(entry)) throw invalidBundle()
    const name = `${String(index + 1).padStart(4, "0")}.wav`
    const file = directFiles.get(name)
    const { end_ms: end, fingerprint, title, upload_id: key } = entry
    if (entry.start_ms !== start || typeof end !== "number" || !Number.isSafeInteger(end) || end <= start ||
        (end - start) % 20 !== 0 || entry.file !== name || !file ||
        file.size !== entry.file_bytes || file.size !== WAV_HEADER_BYTES + (end - start) * PCM_BYTES_PER_MS ||
        typeof fingerprint !== "string" || !checksum.test(fingerprint) ||
        typeof key !== "string" || !uploadID.test(key) || keys.has(key) ||
        typeof title !== "string" || !title.trim() || Array.from(title).length > 160) throw invalidBundle()
    const startMS = start
    const durationMS = end - startMS
    start = end
    keys.add(key)
    return { file, title, uploadID: key, fingerprint, startMS, durationMS }
  })
  const [first, ...rest] = parts
  if (!first || start !== metadata.duration_ms) throw invalidBundle()
  return { archiveSHA, chunkBytes, parts: [first, ...rest] }
}

export function clipImportKey({ tenant, user }: DraftOwner, bundle: ClipBundle) {
  return `verdent-recorder:clip-import:${JSON.stringify([tenant, user, bundle.parts[0].uploadID])}`
}

function bundleLayout(bundle: ClipBundle) {
  return JSON.stringify([bundle.archiveSHA, ...bundle.parts.map(({ uploadID, fingerprint }) => [uploadID, fingerprint])])
}

export function clipVolumeTime(recordedAt: number | undefined, startMS: number) {
  if (recordedAt === undefined) return undefined
  const time = recordedAt + startMS
  if (!validFileRecordingTime(recordedAt) || !validFileRecordingTime(time)) {
    throw new Error("请填写有效的 Clip 录制时间，并确保每卷的开始时间在支持范围内。")
  }
  return time
}

export function readClipImportSettings(key: string, bundle: ClipBundle): ClipImportSettings | undefined {
  const raw = localStorage.getItem(key)
  if (raw === null) return undefined
  let saved: unknown
  try {
    saved = JSON.parse(raw)
  } catch {
    throw new Error("无法读取此 Clip 会话已保存的导入信息。")
  }
  if (!object(saved) || saved.layout !== bundleLayout(bundle)) {
    throw new Error("此 Clip 会话已有导入记录，请重新选择原分卷目录。")
  }
  const { occasion, recordedAt } = saved
  if (recordedAt !== undefined && !validFileRecordingTime(recordedAt)) {
    throw new Error("无法读取此 Clip 会话已保存的导入信息。")
  }
  clipVolumeTime(recordedAt, (bundle.parts.at(-1) ?? bundle.parts[0]).startMS)
  if (occasion === undefined) return { recordedAt }
  if (!object(occasion) || typeof occasion.id !== "string" || !occasion.id || typeof occasion.title !== "string") {
    throw new Error("无法读取此 Clip 会话已保存的导入信息。")
  }
  return { occasion: { id: occasion.id, title: occasion.title }, recordedAt }
}

export function saveClipImportSettings(key: string, bundle: ClipBundle, settings: ClipImportSettings) {
  localStorage.setItem(key, JSON.stringify({ layout: bundleLayout(bundle), ...settings }))
}
