import { useEffect, useId, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { clipImportKey, clipVolumeTime, readClipBundle, readClipImportSettings, saveClipImportSettings, type ClipBundle, type ClipImportSettings } from "@/lib/clip-bundle"
import { identifyUploadFile } from "@/lib/file-upload-draft"
import { acquireDraftLock, type DraftOwner } from "@/lib/recording-drafts"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import { identitySession } from "./auth-client"
import { DirectoryPicker, loadOccasions, titleOf } from "./DirectoryPicker"
import { assertCaptureSession, projectClient, ProjectClientError, type Occasion, type RecordingRow, type UploadProgress } from "./project-client"

type Progress = { part: number; total: number; upload?: UploadProgress }
type VerifiedPart = ClipBundle["parts"][number] & { chunkHashes: string[] }
type PreparedBundle = { bundle: ClipBundle; parts: VerifiedPart[]; key: string; settings?: ClipImportSettings }

export function ClipBundleImport({ owner, onImported, onOpen }: {
  owner: DraftOwner
  onImported: () => void
  onOpen: (recordingID: string) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const transfer = useRef<AbortController | null>(null)
  const [progress, setProgress] = useState<Progress>()
  const [saved, setSaved] = useState<RecordingRow[]>([])
  const [notice, setNotice] = useState("")
  const [error, setError] = useState("")
  const [prepared, setPrepared] = useState<PreparedBundle>()
  const [occasion, setOccasion] = useState<Occasion>()
  const [recordedAt, setRecordedAt] = useState("")
  const recordedAtID = useId()
  const supported = typeof HTMLInputElement !== "undefined" && "webkitdirectory" in HTMLInputElement.prototype &&
    !!globalThis.crypto?.subtle && !!navigator.locks

  useEffect(() => () => {
    const upload = transfer.current
    transfer.current = null
    upload?.abort()
  }, [])

  async function runTransfer(work: (signal: AbortSignal) => Promise<void>) {
    if (transfer.current) return
    const controller = new AbortController()
    transfer.current = controller
    const signal = controller.signal
    setProgress({ part: 0, total: 0 })
    setSaved([])
    setNotice("")
    setError("")
    try {
      await work(signal)
    } catch (cause) {
      if (transfer.current !== controller) return
      if (signal.aborted) setNotice("已暂停导入。重新选择同一目录可继续。")
      else setError(cause instanceof Error ? cause.message : "Clip 导入未完成，可重新选择同一目录继续。")
    } finally {
      if (transfer.current === controller) {
        transfer.current = null
        setProgress(undefined)
      }
    }
  }

  function selectFolder(files: File[]) {
    if (files.length === 0) return
    void runTransfer(async (signal) => {
      setPrepared(undefined)
      setOccasion(undefined)
      setRecordedAt("")
      const bundle = await readClipBundle(files)
      const key = clipImportKey(owner, bundle)
      const settings = readClipImportSettings(key, bundle)
      const limits = await projectClient.recordingLimits(signal)
      if (limits.file_chunk_bytes !== bundle.chunkBytes ||
          bundle.parts.some((part) => part.file.size > limits.bytes || part.durationMS > limits.seconds * 1000)) {
        throw new Error("分卷超过工作台的上传限制，请按工作台限制重新导出。")
      }
      const parts: VerifiedPart[] = []
      for (const [index, part] of bundle.parts.entries()) {
        signal.throwIfAborted()
        setProgress({ part: index + 1, total: bundle.parts.length })
        const identity = await identifyUploadFile(part.file, bundle.chunkBytes, signal)
        if (identity.fingerprint !== part.fingerprint) {
          throw new Error(`分卷 ${part.file.name} 与清单校验不符，请重新导出完整目录。`)
        }
        parts.push({ ...part, chunkHashes: identity.chunkHashes })
      }
      signal.throwIfAborted()
      setPrepared({ bundle, key, settings, parts })
    })
  }

  function importFolder(selection: PreparedBundle) {
    void runTransfer(async (signal) => {
      const { bundle, key, parts } = selection
      const session = identitySession()
      const release = await acquireDraftLock(key)
      if (!release) throw new Error("另一页面正在导入此 Clip 会话。")
      let savedVolumes = 0
      try {
        signal.throwIfAborted()
        const previous = readClipImportSettings(key, bundle)
        if (previous && !selection.settings) {
          setPrepared({ ...selection, settings: previous })
          setNotice("已读回另一页面保存的导入信息，请确认后继续。")
          return
        }
        const settings = previous ?? selection.settings ?? {
          recordedAt: recordedAt ? new Date(recordedAt).getTime() : undefined,
          occasion: occasion && { id: occasion.id, title: occasion.title },
        }
        const dates = parts.map(({ startMS }) => clipVolumeTime(settings.recordedAt, startMS))
        if (!previous) saveClipImportSettings(key, bundle, settings)
        setPrepared({ ...selection, settings })
        for (const [index, part] of parts.entries()) {
          signal.throwIfAborted()
          assertCaptureSession(session)
          const active = { part: index + 1, total: parts.length }
          setProgress({ ...active, upload: { sent: 0, total: part.file.size, converting: false } })
          const result = await projectClient.importRecording({
            title: part.title, audio: part.file, key: part.uploadID, chunkHashes: part.chunkHashes,
            fingerprint: part.fingerprint, clip_archive_sha256: bundle.archiveSHA,
            occasion_id: settings.occasion?.id, recorded_at: dates[index],
          }, bundle.chunkBytes, (upload) => {
            if (!signal.aborted) setProgress({ ...active, upload })
          }, signal)
          signal.throwIfAborted()
          savedVolumes++
          setSaved((current) => [...current, result])
          onImported()
        }
        setPrepared(undefined)
        setNotice(`已核对 ${parts.length} 卷 Clip 录音。`)
      } catch (cause) {
        if (savedVolumes === 0 && cause instanceof ProjectClientError && cause.code === "recorder.file_upload_sequence_conflict") {
          localStorage.removeItem(key)
          setPrepared({ ...selection, settings: undefined })
        }
        throw cause
      } finally {
        release()
      }
    })
  }

  return <section aria-labelledby="clip-import-title" className="grid min-w-0 gap-3 border-t pt-4">
    <h3 id="clip-import-title" className="text-sm font-semibold">导入 Clip 分卷</h3>
    <div className="capture-actions">
      <Button type="button" size="sm" variant="outline" disabled={!supported || !!progress}
        onClick={() => input.current?.click()}>选择分卷目录</Button>
      {progress && <Button type="button" size="sm" variant="ghost" onClick={() => transfer.current?.abort()}>暂停导入</Button>}
      <Input ref={input} type="file" webkitdirectory="" hidden className="hidden" onChange={(event) => {
        const files = Array.from(event.currentTarget.files ?? [])
        event.currentTarget.value = ""
        selectFolder(files)
      }} />
    </div>
    {!supported && <p className="text-sm text-muted-foreground">请用 Chrome 打开本机或 HTTPS 地址导入分卷。</p>}
    {prepared && <div className="grid min-w-0 justify-items-start gap-3 text-sm">
      <p>{prepared.parts.length} 卷 · {formatDuration(prepared.parts.reduce((duration, part) => duration + part.durationMS, 0), true)}</p>
      {prepared.settings ? <div className="grid min-w-0 gap-1 text-muted-foreground [overflow-wrap:anywhere]">
        <span>标签 {prepared.settings.occasion?.title ?? "未选择"}</span>
        <span>录制开始 {formatRecordingDate(prepared.settings.recordedAt ?? 0)}</span>
      </div> : <>
        <DirectoryPicker label="选择 Clip 标签" selected={occasion} load={loadOccasions} labelFor={titleOf}
          pick={setOccasion} clear={() => setOccasion(undefined)} disabled={!!progress} />
        <div className="grid w-full min-w-0 max-w-72 gap-1">
          <div className="flex items-center gap-1">
            <label htmlFor={recordedAtID} className="text-sm font-medium">Clip 开始录制时间</label>
            <HelpTip label="Clip 开始录制时间" text="按本地时间解析，选填；系统将据此推算各分卷的录制时间。" />
          </div>
          <Input id={recordedAtID} type="datetime-local" step={1} className="min-w-0" value={recordedAt} disabled={!!progress}
            onChange={(event) => setRecordedAt(event.target.value)} />
        </div>
      </>}
      <Button type="button" size="sm" disabled={!!progress} onClick={() => importFolder(prepared)}>
        {prepared.settings ? "继续导入" : "开始导入"}
      </Button>
    </div>}
    {progress && <p className="capture-feedback" role="status">{importProgressText(progress)}</p>}
    {notice && <p className="capture-feedback" role="status">{notice}</p>}
    {error && <p className="capture-feedback" role="alert">{error}</p>}
    {saved.length > 0 && <ul aria-label="已导入的分卷" className="m-0 grid list-none gap-2 p-0">
      {saved.map((part) => <li key={part.id} className="flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2">
        <span className="min-w-0 text-sm [overflow-wrap:anywhere]">{part.title}</span>
        <Button type="button" size="sm" variant="outline" aria-label={`回放 ${part.title}`} onClick={() => onOpen(part.id)}>回放</Button>
      </li>)}
    </ul>}
  </section>
}

function importProgressText({ part, total, upload }: Progress) {
  if (!total) return "正在读取分卷清单…"
  const label = `第 ${part}/${total} 卷`
  if (!upload) return `${label} · 正在核对内容…`
  if (upload.waiting === "offline") return `${label} · 等待联网`
  if (upload.waiting === "retry") return `${label} · 稍后自动重试`
  if (upload.repairing) return `${label} · 正在补传分段…`
  if (upload.converting) return `${label} · 正在保存…`
  return `${label} · 已上传 ${Math.round(100 * upload.sent / Math.max(1, upload.total))}%`
}
