import { useEffect, useEffectEvent, useId, useImperativeHandle, useMemo, useRef, useState, type Ref } from "react"
import { createPortal } from "react-dom"
import * as Dialog from "@radix-ui/react-dialog"
import { Minimize2, Square, Star } from "lucide-react"

import { CapturePreview, startPreview, type PreviewFeed } from "./CapturePreview"
import type { PreviewResult } from "./project-client"
import { identitySession } from "@/auth-client"
import { Button } from "@/components/ui/button"
import { HelpTip } from "@/components/ui/HelpTip"
import { RecorderIcon } from "@/components/ui/recorder-icon"
import { Input } from "@/components/ui/input"
import { createCaptureBuffer, type CaptureBuffer } from "@/lib/capture-buffer"
import { maxCaptureGaps, type CaptureEndReason, type CaptureGap } from "@/lib/capture-timeline"
import { createCaptureUpload, type CaptureUpload } from "@/lib/capture-upload"
import { fileUploadDraftKey, identifyUploadFile, readFileUploadDraft, validFileRecordingTime, type FileUploadDraft } from "@/lib/file-upload-draft"
import { pcmBytesPerSample, pcmSampleRate } from "@/lib/pcm-capture"
import pcmWorkletURL from "@/lib/pcm-worklet.js?url&no-inline"
import { acquireCaptureLock, acquireDraftLock, durableDraftSamples, localDraftCapacity, openRecordingDrafts, type RecordingDraft, type RecordingDrafts } from "@/lib/recording-drafts"
import { isTransportFailure, waitForUploadConnection } from "@/lib/upload-connection"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import { saveRecordingHighlights, type RecordingHighlight } from "@/lib/recording-highlights"
import { assertCaptureSession, projectClient, ProjectClientError, type CaptureDraftVersion, type CaptureRecovery, type FileUploadDiscardVersion, type RecordingLimits, type RecordingRow, type UploadProgress } from "./project-client"

type Take = {
  context: AudioContext
  stream: MediaStream
  node?: AudioWorkletNode
  id: string
  buffer: CaptureBuffer
  gaps: CaptureGap[]
  upload: CaptureUpload
  preview?: ReturnType<typeof startPreview>
  release: () => void
  stopReason?: StopReason
  finishForLogout?: (safe: boolean) => void
}

export type RecordingCaptureControls = {
  checkpointBeforeLogout: () => Promise<boolean>
  startNow?: () => void
}

type RecoveryConfirmation = { draft: CaptureRecovery; action: "save" | "discard" }
type LocalDraftReview = { id: string; localSamples: number; server: CaptureDraftVersion }
type ResumeDraftSave = { waitSignal: AbortSignal; release: () => void }

type Phase = "idle" | "opening" | "recording" | "pausing" | "paused" | "finishing" | "reviewing-draft" | "discarding"
type StopReason = "stopped" | "device-ended"
type EndReason = StopReason | "limit" | "local-limit" | "capture-failed" | "storage" | "gap-limit"

const timelineEnding: Partial<Record<EndReason, CaptureEndReason>> = {
  "device-ended": "device_ended", "capture-failed": "capture_failed",
  storage: "storage_ended", "local-limit": "local_limit", "gap-limit": "gap_limit",
}
const resumeFailure = "暂时无法恢复麦克风采集。请重试继续录音，或停止并保存。"
const saveDeferred = Symbol("save deferred")
const fileUploadDeferred = Symbol("file upload deferred")
const interruptedCheckpointMS = 5000

function draftErrorMessage(error: unknown, fallback: string) {
  if (!(error instanceof ProjectClientError)) return fallback
  if (error.status < 500) return error.message
  return error.requestID ? `${fallback} 请求编号 ${error.requestID}。` : fallback
}

function uploadWaitMessage(error: unknown) {
  if (error instanceof ProjectClientError) {
    if (error.status === 401) return "登录会话已失效。待上传的音频已保存在本机，重新登录后可从本地录音草稿保存。"
    if (error.status === 429 && error.code !== "recorder.capture_draft_limit" && error.retryAfterAt !== undefined) {
      return "服务端暂时限流，待上传的音频已保存在本机。稍后将自动重试。"
    }
    return `${draftErrorMessage(error, "服务端暂时无法接收录音分段。")} 待上传的音频已保存在本机。`
  }
  return "网络暂不可用，待上传的音频已保存在本机。"
}

function fileUploadProgressText(progress: UploadProgress) {
  if (progress.waiting === "offline") return "等待联网，文件上传将自动继续。"
  if (progress.waiting === "retry") return "暂时无法上传，稍后将自动重试。"
  if (progress.checking) return "正在核对文件内容…"
  if (progress.repairing) return "正在修复服务端文件分段…"
  if (progress.converting) return "正在转换为标准 WAV…"
  return `正在上传 ${Math.round(100 * progress.sent / Math.max(1, progress.total))}%`
}

function closeTake(take: Take) {
  take.preview?.stop()
  take.upload.stopBackground()
  take.context.onstatechange = null
  take.node?.disconnect()
  take.node?.port.close()
  take.stream.getTracks().forEach((track) => track.stop())
  void take.context.close().catch(() => {})
}

function checkpointTake(take: Take, suspendedAt?: number) {
  take.buffer.checkpoint()
  take.node?.port.postMessage(suspendedAt === undefined ? "checkpoint" : { type: "context-suspended", observedAt: suspendedAt })
}

export function RecordingCapture({ tenant, user, onSaved, onOpenSaved, ref, statusTarget, total }: {
  tenant: string; user: string; onSaved: (recording: RecordingRow, preview?: PreviewResult[]) => void
  onOpenSaved: (recording: RecordingRow) => void
  total?: number; ref?: Ref<RecordingCaptureControls>; statusTarget?: HTMLDivElement | null
}) {
  const owner = useMemo(() => ({ tenant, user }), [tenant, user])
  const fileDraftKey = fileUploadDraftKey(owner)
  const [limits, setLimits] = useState<RecordingLimits>()
  const [panel, setPanel] = useState<"mic" | "file">()
  const micButton = useRef<HTMLButtonElement>(null)
  const importButton = useRef<HTMLButtonElement>(null)
  const [phase, setPhase] = useState<Phase>("idle")
  const [audioSuspended, setAudioSuspended] = useState(false)
  const [inputMissing, setInputMissing] = useState(false)
  const [pageStalled, setPageStalled] = useState(false)
  const captureUnavailable = inputMissing || pageStalled
  const interrupted = phase === "recording" && (audioSuspended || captureUnavailable)
  const [previewEnabled, setPreviewEnabled] = useState(true)
  const [previewFeed, setPreviewFeed] = useState<PreviewFeed>()
  const [consent, setConsent] = useState(true)
  const [elapsed, setElapsed] = useState(0)
  const [highlights, setHighlights] = useState<RecordingHighlight[]>([])
  const [highlightNote, setHighlightNote] = useState("")
  const highlightsRef = useRef<RecordingHighlight[]>([])
  const [savedMS, setSavedMS] = useState(0)
  const [uploadedMS, setUploadedMS] = useState(0)
  const [uploadWaitingMessage, setUploadWaitingMessage] = useState("")
  const [waitingForNetwork, setWaitingForNetwork] = useState(false)
  const [level, setLevel] = useState(0)
  const [device, setDevice] = useState("默认麦克风")
  const [progress, setProgress] = useState<UploadProgress>()
  const [fileTimeOpen, setFileTimeOpen] = useState(false)
  const fileTimeID = useId()
  const fileTimeInputID = useId()
  const [fileRecordedAt, setFileRecordedAt] = useState("")
  const [fileDraft, setFileDraft] = useState<FileUploadDraft>()
  const [pending, setPending] = useState<{ key: string; audio: File }>()
  const [fileError, setFileError] = useState("")
  const [discardingFile, setDiscardingFile] = useState(false)
  const [fileDiscard, setFileDiscard] = useState<{ key: string; version: FileUploadDiscardVersion }>()
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const [drafts, setDrafts] = useState<RecordingDraft[]>()
  const [recoveries, setRecoveries] = useState<CaptureRecovery[]>([])
  const [unavailableRecoveries, setUnavailableRecoveries] = useState(0)
  const [recoveryError, setRecoveryError] = useState("")
  const [confirmRecovery, setConfirmRecovery] = useState<RecoveryConfirmation>()
  const [storageError, setStorageError] = useState("")
  const [confirmDiscard, setConfirmDiscard] = useState<LocalDraftReview>()
  const [savedDraft, setSavedDraft] = useState<LocalDraftReview>()
  const input = useRef<HTMLInputElement>(null)
  const selectedUpload = useRef<string | undefined>(undefined)
  const active = useRef<Take | null>(null)
  const openingCapture = useRef<{ cancel: AbortController; finished: Promise<void> }>(null)
  const localCheckpoint = useRef<Promise<{ complete: boolean; storageFailed: boolean }>>(undefined)
  const waitingSave = useRef<AbortController>(undefined)
  const fileTransfer = useRef<AbortController>(undefined)
  const storage = useRef<RecordingDrafts>(null)
  const lifetime = useRef<AbortController>(null)
  const busy = useRef(false)
  const attemptedResumes = useRef(new Set<string>())
  const watchdog = useRef<number | undefined>(undefined)
  const bytesPerSecond = pcmSampleRate * pcmBytesPerSample
  const limitSeconds = limits?.capture_seconds ?? 0
  const reviewedFile = fileDiscard?.key === fileDraft?.key ? fileDiscard?.version : undefined
  const remainingBytes = localDraftCapacity - (drafts ?? []).reduce((total, draft) => total + (durableDraftSamples(draft) - (draft.uploadedSamples ?? 0)) * pcmBytesPerSample, 0)
  const draftsWithAudio = drafts?.filter((draft) => durableDraftSamples(draft) > 0) ?? []
  const serverOnly = drafts || storageError
    ? recoveries.filter((recovery) => !drafts?.some((draft) => draft.id === recovery.id))
    : []

  useImperativeHandle(ref, () => ({
    async checkpointBeforeLogout() {
      fileTransfer.current?.abort(fileUploadDeferred)
      const opening = openingCapture.current
      if (opening) {
        opening.cancel.abort()
        await opening.finished
      }
      const take = active.current
      if (take) {
        return new Promise<boolean>((resolve) => {
          take.finishForLogout = resolve
          requestStop(take)
        })
      }
      try {
        return !(await localCheckpoint.current)?.storageFailed
      } catch {
        return false
      }
    },
    startNow() {
      if (progress && !live) return
      openPanel("mic")
    },
  }))

  useEffect(() => {
    const controller = new AbortController()
    lifetime.current = controller
    let database: RecordingDrafts | undefined
    void projectClient.recordingLimits(controller.signal)
      .then((value) => { if (!controller.signal.aborted) setLimits(value) })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setError(cause instanceof ProjectClientError && cause.status === 403 ? "当前账号没有录音上传权限。" : "无法读取录音配置，请刷新后重试。")
      })
    void refreshRecoveries(controller.signal)
    void openRecordingDrafts(owner).then(async (value) => {
      if (controller.signal.aborted) {
        value.close()
        return
      }
      database = value
      storage.current = value
      const items = await value.list()
      if (!controller.signal.aborted) setDrafts(items)
    }).catch(() => {
      if (!controller.signal.aborted) setStorageError("无法打开浏览器本地录音存储。")
    })
    function resumeUpload() {
      active.current?.upload.uploadInBackground(true)
    }
    let foregroundDraftRead: AbortController | undefined
    function onVisibilityChange() {
      foregroundDraftRead?.abort()
      const take = active.current
      if (document.visibilityState === "hidden") {
        if (take && !take.stopReason) checkpointTake(take)
        return
      }
      if (take || openingCapture.current || localCheckpoint.current || busy.current) return
      foregroundDraftRead = new AbortController()
      const signal = AbortSignal.any([controller.signal, foregroundDraftRead.signal])
      if (database) void refreshDrafts(database, signal)
      void refreshRecoveries(signal)
    }
    function refreshFileDraft(event?: StorageEvent) {
      if (event?.key != null && event.key !== fileDraftKey) return
      try {
        setFileDraft(readFileUploadDraft(fileDraftKey))
      } catch {
        setFileError("无法读取浏览器保存的文件上传进度。")
      }
    }
    refreshFileDraft()
    document.addEventListener("visibilitychange", onVisibilityChange)
    window.addEventListener("online", resumeUpload)
    window.addEventListener("storage", refreshFileDraft)
    return () => {
      document.removeEventListener("visibilitychange", onVisibilityChange)
      window.removeEventListener("online", resumeUpload)
      window.removeEventListener("storage", refreshFileDraft)
      controller.abort()
      const take = active.current
      active.current = null
      storage.current = null
      window.clearTimeout(watchdog.current)
      if (take) {
        closeTake(take)
        void take.buffer.finish().then(async (complete) => {
          if (take.buffer.savedSamples) await database?.seal(take.id, { gaps: take.gaps, end_reason: complete ? "draft_ended" : "storage_ended" })
        }).catch(() => {}).finally(() => { take.release(); database?.close() })
        return
      }
      database?.close()
    }
  }, [owner, fileDraftKey])

  useEffect(() => {
    if (phase !== "paused" && !interrupted) return
    const timer = window.setInterval(() => {
      const take = active.current
      if (take && !take.stopReason) checkpointTake(take)
    }, interruptedCheckpointMS)
    return () => window.clearInterval(timer)
  }, [phase, interrupted])

  const pendingSave = drafts?.find(draft => draft.resumeSave && draft.sealed && !attemptedResumes.current.has(draft.id))?.id
  const resumePendingSave = useEffectEvent(async (id: string, waitSignal: AbortSignal) => {
    try {
      const release = await acquireCaptureLock(owner, waitSignal)
      if (release) await manageDraft(id, undefined, { waitSignal, release })
    } catch {
      if (!waitSignal.aborted) setError("暂时无法继续保存录音，本地草稿仍保留。")
    }
  })
  useEffect(() => {
    if (!pendingSave || phase !== "idle" || !limits) return
    const waiting = new AbortController()
    void resumePendingSave(pendingSave, waiting.signal)
    return () => waiting.abort()
  }, [pendingSave, phase, limits, owner])

  function chooseFile(draft?: FileUploadDraft) {
    if (!draft && fileRecordedAt && !validFileRecordingTime(new Date(fileRecordedAt).getTime())) {
      setFileError("文件录制时间无效，请修改或留空。")
      return
    }
    selectedUpload.current = draft?.key
    input.current?.click()
  }

  async function uploadFile(audio: File, expectedDraft?: string) {
    const pageSignal = lifetime.current?.signal
    if (!pageSignal || pageSignal.aborted || busy.current || !limits) return
    if (audio.size === 0 || audio.size > limits.bytes) {
      setFileError(audio.size === 0 ? "所选音频文件为空。" : `所选音频超过 ${limits.bytes / 2 ** 20} MiB 上传上限。`)
      return
    }
    busy.current = true
    const transfer = new AbortController()
    fileTransfer.current = transfer
    const signal = AbortSignal.any([pageSignal, transfer.signal])
    setNotice("")
    setFileError("")
    setFileDiscard(undefined)
    setFileTimeOpen(false)
    setProgress({ sent: 0, total: audio.size, converting: false, checking: true })
    let release: (() => void) | undefined
    try {
      release = await acquireDraftLock(fileDraftKey)
      signal.throwIfAborted()
      if (!release) throw new Error("此账号正在另一个页面上传文件。")
      const saved = readFileUploadDraft(fileDraftKey)
      setFileDraft(saved)
      if (expectedDraft && saved?.key !== expectedDraft) throw new Error("这次上传已在其他页面完成或丢弃。")
      const { fingerprint, chunkHashes } = await identifyUploadFile(audio, limits.file_chunk_bytes, signal)
      signal.throwIfAborted()
      if (saved && saved.fingerprint !== fingerprint) throw new Error("所选文件与原上传文件的内容不一致，请选择原文件。")
      const draft = saved ?? {
        key: crypto.randomUUID(), fingerprint,
        title: Array.from(audio.name.replace(/\.[^.]+$/, "").trim()).slice(0, 160).join("") || "上传录音",
        recorded_at: fileRecordedAt ? new Date(fileRecordedAt).getTime() : undefined,
      }
      if (!saved) {
        localStorage.setItem(fileDraftKey, JSON.stringify(draft))
        setFileRecordedAt("")
      }
      setFileDraft(draft)
      setPending({ key: draft.key, audio })
      const item = await projectClient.importRecording({ ...draft, audio, chunkHashes }, limits.file_chunk_bytes, (update) => {
        if (!signal.aborted) setProgress(update)
      }, signal)
      signal.throwIfAborted()
      localStorage.removeItem(fileDraftKey)
      setPending(undefined)
      setFileDraft(undefined)
      setPanel(undefined)
      onSaved(item)
    } catch (cause) {
      if (!pageSignal.aborted) setPanel(undefined)
      if (!pageSignal.aborted && signal.reason === fileUploadDeferred) {
        setNotice("上传已暂停，待续传记录已保留。")
      } else if (!signal.aborted) {
        if (cause instanceof TypeError || (cause instanceof DOMException && cause.name === "TimeoutError")) {
          setFileError("连接中断或超时，重试时会从已上传的位置继续。")
        } else {
          setFileError(cause instanceof ProjectClientError
            ? draftErrorMessage(cause, "暂时无法上传或保存文件，待续传记录已保留。")
            : cause instanceof Error ? cause.message : "音频保存失败。")
        }
      }
    } finally {
      if (!pageSignal.aborted) setProgress(undefined)
      fileTransfer.current = undefined
      release?.()
      busy.current = false
    }
  }

  async function discardFile(draft: FileUploadDraft, version?: FileUploadDiscardVersion) {
    const signal = lifetime.current?.signal
    if (!signal || signal.aborted || busy.current) return
    busy.current = true
    setDiscardingFile(true)
    setFileError("")
    setNotice("")
    let release: (() => void) | undefined
    try {
      release = await acquireDraftLock(fileDraftKey)
      signal.throwIfAborted()
      if (!release) {
        setFileError("此账号正在另一个页面上传文件。")
        return
      }
      const current = readFileUploadDraft(fileDraftKey)
      if (current?.key !== draft.key) {
        setFileDraft(current)
        setFileDiscard(undefined)
        setPending(undefined)
        return
      }
      if (!version) {
        const reviewed = await projectClient.reviewFileUploadDiscard(draft.key, signal)
        if (!signal.aborted) setFileDiscard({ key: draft.key, version: reviewed })
        return
      }
      await projectClient.discardFileUpload(draft.key, version.revision, signal)
      if (!signal.aborted) {
        localStorage.removeItem(fileDraftKey)
        setFileDraft(undefined)
        setPending(undefined)
        setNotice(version.prepared ? "已结束续传，服务端保留已处理的音频。" : "已丢弃这次上传。")
      }
    } catch (cause) {
      if (!signal.aborted) setFileError(draftErrorMessage(cause, version
        ? "暂时无法完成丢弃，待续传记录已保留。"
        : "暂时无法核对上传进度，待续传记录已保留。"))
    } finally {
      if (!signal.aborted) {
        if (version) setFileDiscard(undefined)
        setDiscardingFile(false)
      }
      release?.()
      busy.current = false
    }
  }

  async function waitForSaveConnection(signal: AbortSignal) {
    if (navigator.onLine !== false) return
    const postponed = new AbortController()
    waitingSave.current = postponed
    setProgress(undefined)
    setWaitingForNetwork(true)
    setUploadWaitingMessage("已保留录音草稿，恢复网络后将继续保存。")
    try {
      await waitForUploadConnection(AbortSignal.any([signal, postponed.signal]))
    } finally {
      waitingSave.current = undefined
      if (!signal.aborted) {
        setWaitingForNetwork(false)
        setUploadWaitingMessage("")
      }
    }
  }

  async function submitDraft(database: RecordingDrafts, id: string, signal: AbortSignal,
    { upload, resumeSave = true, preview }: { upload?: CaptureUpload; resumeSave?: boolean; preview?: PreviewResult[] } = {},
  ) {
    const sync = upload ?? createCaptureUpload(database, id, signal, () => {})
    await database.seal(id, undefined, { resumeSave })
    let item: RecordingRow
    try {
      for (;;) {
        signal.throwIfAborted()
        await waitForSaveConnection(signal)
        try {
          await sync.flush((reason) => {
            if (!signal.aborted) setUploadWaitingMessage(reason === "gateway"
              ? "待上传的音频已保存在本机。到服务端指定的重试时间后会继续保存。"
              : "连接暂不可用，音频已保存在本机，正在重试上传。")
          })
          signal.throwIfAborted()
          if (navigator.onLine === false) continue
          const draft = await database.get(id)
          if (!draft?.blocks || draft.uploadedBlocks !== draft.blocks || draft.uploadedSamples !== draft.samples) {
            throw new Error("录音仍有分段待上传，请重试保存。")
          }
          const bytes = draft.samples * pcmBytesPerSample
          setUploadWaitingMessage("")
          setProgress({ sent: bytes, total: bytes, converting: true })
          item = await sync.complete({
            title: draft.title, blocks: draft.blocks, samples: draft.samples, occasion_id: draft.occasionID,
            recorded_at: draft.createdAt, timeline: draft.timeline ?? { gaps: [] },
          }, signal, () => {
            setProgress(undefined)
            setUploadWaitingMessage("录音分段已上传，正在等待服务端确认保存。")
          })
          break
        } catch (cause) {
          if (signal.aborted || navigator.onLine !== false || !isTransportFailure(cause)) throw cause
        }
      }
    } catch (cause) {
      if (!signal.aborted && resumeSave) await database.seal(id, undefined, { resumeSave: false })
      if (cause === saveDeferred) {
        if (!signal.aborted) setNotice("已保留本地录音草稿。")
        return
      }
      if (!signal.aborted && cause instanceof ProjectClientError && cause.code === "recorder.capture_sequence_conflict") {
        const server = await projectClient.captureDraftVersion(id, signal).catch(() => undefined)
        const local = await database.get(id)
        if (!signal.aborted && server?.saved && local?.uploadedSamples === server.samples &&
          (local.samples > server.samples || (local.samples === server.samples && server.recording_id))) {
          setSavedDraft({ id, localSamples: local.samples, server })
          return
        }
      }
      throw cause
    } finally {
      if (!signal.aborted) {
        setProgress(undefined)
        setUploadWaitingMessage("")
      }
    }
    if (!signal.aborted) {
      setRecoveries((items) => items.filter((recovery) => recovery.id !== id))
      setPanel(undefined)
      if (highlightsRef.current.length > 0) {
        saveRecordingHighlights(item.id, highlightsRef.current)
        highlightsRef.current = []
        setHighlights([])
      }
      onSaved(item, preview)
    }
    await database.remove(id)
  }

  async function finish(take: Take, reason: EndReason) {
    const signal = lifetime.current?.signal
    const database = storage.current
    if (active.current !== take || !signal || !database) return
    window.clearTimeout(watchdog.current)
    active.current = null
    closeTake(take)
    setPreviewFeed(undefined)
    setPhase("finishing")
    setPreviewEnabled(true)
    setLevel(0)
    setUploadWaitingMessage("")
    const resumeSave = !take.finishForLogout
    const checkpoint = (async () => {
      const complete = await take.buffer.finish()
      const storageFailed = !complete || reason === "storage"
      if (take.buffer.savedSamples) {
        const endReason = reason === "stopped" && take.finishForLogout ? "draft_ended" : timelineEnding[reason]
        await database.seal(take.id, { gaps: take.gaps, end_reason: complete ? endReason : "storage_ended" },
          { resumeSave: resumeSave && !storageFailed })
      } else {
        await database.remove(take.id)
      }
      return { complete, storageFailed }
    })()
    localCheckpoint.current = checkpoint
    let safeToLogout = false
    try {
      const { complete, storageFailed } = await checkpoint
      safeToLogout = !storageFailed
      if (signal.aborted) return
      if (!take.buffer.savedSamples) {
        setError(take.buffer.samples ? "浏览器未能保存录音，请检查设备存储空间。" : "没有采集到音频，请检查麦克风后重试。")
        return
      }
      if (reason === "device-ended") setNotice("麦克风采集已中断，音频截止于中断前。")
      if (reason === "capture-failed") setNotice("录音采集异常，已保存此前的音频。")
      if (reason === "limit") setNotice("已达到单次录音上限，采集自动停止。")
      if (reason === "local-limit") setNotice("待上传音频已用完本地草稿空间，采集自动停止。")
      if (reason === "gap-limit") setNotice("录音缺口记录已达上限，已保存此前的音频。")
      if (storageFailed) {
        setError(complete ? "浏览器未能继续保存录音，已停止采集。已保存的音频可在本地草稿中找回。" : "本地存储写入失败，已停止采集。之前保存的音频可在本地草稿中找回。")
        return
      }
      if (!take.finishForLogout) await submitDraft(database, take.id, signal, { upload: take.upload, resumeSave, preview: take.preview?.snapshot() })
    } catch (cause) {
      if (!signal.aborted) setError(cause instanceof ProjectClientError
        ? draftErrorMessage(cause, "暂时无法保存录音，本地草稿仍保留。")
        : cause instanceof Error ? cause.message : "音频保存失败，本地草稿可重试。")
    } finally {
      take.upload.closeStreams()
      if (localCheckpoint.current === checkpoint) localCheckpoint.current = undefined
      if (!signal.aborted) {
        await refreshDrafts(database, signal)
        if (take.buffer.savedSamples) setPanel(undefined)
        setPhase("idle")
      }
      take.release()
      take.finishForLogout?.(safeToLogout)
    }
  }

  async function refreshDrafts(database: RecordingDrafts, signal: AbortSignal) {
    try {
      const items = await database.list()
      if (!signal.aborted) {
        setDrafts(items)
        setStorageError("")
      }
    } catch {
      if (!signal.aborted) setStorageError("暂时无法读取本地录音草稿。")
    }
  }

  async function refreshRecoveries(signal: AbortSignal) {
    try {
      const { items, unavailable } = await projectClient.captureRecoveries(signal)
      if (!signal.aborted) {
        setRecoveries(items)
        setUnavailableRecoveries(unavailable)
        setRecoveryError("")
      }
    } catch (cause) {
      if (!signal.aborted && !(cause instanceof ProjectClientError && cause.status === 403)) {
        setRecoveryError(draftErrorMessage(cause, "暂时无法读取服务端录音草稿。"))
      }
    }
  }

  function retryRecoveries() {
    const signal = lifetime.current?.signal
    if (signal && !signal.aborted) void refreshRecoveries(signal)
  }

  async function manageServerDraft({ draft, action }: RecoveryConfirmation) {
    const signal = lifetime.current?.signal
    if (!signal || signal.aborted || phase !== "idle" || busy.current) return
    busy.current = true
    setPhase(action === "discard" ? "discarding" : "finishing")
    setNotice("")
    setRecoveryError("")
    let release: (() => void) | undefined
    try {
      release = await acquireCaptureLock(owner)
      signal.throwIfAborted()
      if (!release) throw new Error("此账号正在另一个页面录音或保存草稿。")
      const database = storage.current
      if (database && await database.get(draft.id)) {
        await refreshDrafts(database, signal)
        throw new Error("这条录音在本机还有草稿，请从本地录音草稿处理。")
      }
      if (action === "discard") {
        await projectClient.discardCapture(draft.id, draft.revision, signal)
        if (!signal.aborted) setNotice("已丢弃服务端录音草稿。")
      } else {
        const item = await projectClient.recoverCapture(draft, signal)
        if (!signal.aborted) {
          setNotice("已找回服务端保存的音频。")
          setPanel(undefined)
          onSaved(item)
        }
      }
      if (!signal.aborted) setRecoveries((items) => items.filter(({ id }) => id !== draft.id))
    } catch (cause) {
      if (signal.aborted) return
      if (cause instanceof ProjectClientError && [404, 409].includes(cause.status)) {
        await refreshRecoveries(signal)
      }
      if (!signal.aborted) setRecoveryError(cause instanceof ProjectClientError
        ? draftErrorMessage(cause, "暂时无法处理服务端录音草稿，请稍后重试。")
        : cause instanceof Error ? cause.message : "暂时无法处理服务端录音草稿。")
    } finally {
      release?.()
      busy.current = false
      if (!signal.aborted) {
        setConfirmRecovery(undefined)
        setPhase("idle")
      }
    }
  }

  async function reviewDraftDiscard(draft: RecordingDraft) {
    const signal = lifetime.current?.signal
    if (!signal || signal.aborted || phase !== "idle" || busy.current) return
    busy.current = true
    setPhase("reviewing-draft")
    setConfirmDiscard(undefined)
    setConfirmRecovery(undefined)
    setError("")
    setNotice("")
    try {
      const server = await projectClient.captureDraftVersion(draft.id, signal)
      if (server.prepared && !server.saved) throw new Error("服务端仍在保存这条录音。请先完成保存，再处理本地草稿。")
      if (!signal.aborted) setConfirmDiscard({ id: draft.id, localSamples: durableDraftSamples(draft), server })
    } catch (cause) {
      if (!signal.aborted) setError(cause instanceof ProjectClientError
        ? draftErrorMessage(cause, "无法核对服务端草稿，本地音频仍保留。请联网后重试。")
        : cause instanceof Error ? cause.message : "无法核对服务端草稿。")
    } finally {
      busy.current = false
      if (!signal.aborted) setPhase("idle")
    }
  }

  async function manageDraft(id: string, action?: { kind: "discard" | "continue" | "use-saved"; review: LocalDraftReview }, resume?: ResumeDraftSave) {
    const signal = lifetime.current?.signal
    const database = storage.current
    if (!signal || signal.aborted || !database || phase !== "idle" || busy.current || openingCapture.current || resume?.waitSignal.aborted) {
      resume?.release()
      return
    }
    busy.current = true
    const discarding = action?.kind === "discard"
    setPhase(discarding ? "discarding" : "finishing")
    setError("")
    setNotice("")
    let release = resume?.release
    try {
      release ??= await acquireCaptureLock(owner)
      if (signal.aborted) return
      if (!release) throw new Error("此账号正在另一个页面录音或保存草稿。")
      if (resume) {
        attemptedResumes.current.add(id)
        if (!(await database.get(id))?.resumeSave) return
      }
      if (action) {
        const { review } = action
        const current = await database.get(id)
        if (!current || durableDraftSamples(current) !== review.localSamples) {
          throw new Error("本地草稿已变化，请核对最新录音后重新确认。")
        }
        if (review.server.saved) {
          const latest = await projectClient.captureDraftVersion(id, signal)
          if (!latest.saved || latest.revision !== review.server.revision || latest.recording_id !== review.server.recording_id) {
            setSavedDraft((value) => value?.id === id ? undefined : value)
            throw new Error("服务端录音状态已变化，请重新核对。")
          }
        }
        signal.throwIfAborted()
        if (action.kind === "continue") {
          const newID = crypto.randomUUID()
          await database.moveUnuploadedAudio(id, newID, review.server.samples, review.localSamples)
          if (signal.aborted) return
          setSavedDraft(undefined)
          await submitDraft(database, newID, signal)
          return
        }
        let item: RecordingRow | undefined
        if (action.kind === "use-saved") {
          const recordingID = review.server.recording_id
          if (!recordingID || current.uploadedSamples !== review.server.samples || current.samples !== review.server.samples) {
            throw new Error("本地草稿与服务端录音进度已变化，请重新核对。")
          }
          item = await projectClient.recording(recordingID, signal)
          if (item.status === "deleting") throw new Error("服务端录音状态已变化，请重新核对。")
        } else if (!review.server.saved) {
          await projectClient.discardCapture(id, review.server.revision, signal)
        }
        signal.throwIfAborted()
        await database.remove(id)
        if (signal.aborted) return
        setSavedDraft((value) => value?.id === id ? undefined : value)
        setRecoveries((items) => items.filter((recovery) => recovery.id !== id))
        if (item) {
          setNotice("已打开服务端保存的录音，并清除本地重复草稿。")
          onOpenSaved(item)
        } else {
          setNotice(review.server.saved ? "已删除本地草稿，服务端已保存的录音仍可回放。" : "已删除本地录音草稿及服务端已上传的分段。")
        }
      } else await submitDraft(database, id, signal)
    } catch (cause) {
      if (!signal.aborted) setError(cause instanceof ProjectClientError
        ? draftErrorMessage(cause, discarding ? "暂时无法完成删除，本地音频仍保留。" : "暂时无法保存录音，本地草稿仍保留。")
        : cause instanceof Error ? cause.message : "无法处理本地录音草稿。")
    } finally {
      if (!signal.aborted) {
        setConfirmDiscard(undefined)
        await refreshDrafts(database, signal)
        setPhase("idle")
      }
      release?.()
      busy.current = false
    }
  }

  function start() {
    const database = storage.current
    const signal = lifetime.current?.signal
    if (!database || !signal || signal.aborted || limitSeconds <= 0 || !consent || phase !== "idle" || busy.current || openingCapture.current) return
    setError("")
    setNotice("")
    if (!navigator.mediaDevices?.getUserMedia || !window.AudioWorkletNode) {
      setError("录音需要支持麦克风的浏览器，并通过 localhost 或 HTTPS 访问。")
      return
    }
    setElapsed(0)
    setHighlightNote("")
    highlightsRef.current = []
    setHighlights([])
    setSavedMS(0)
    setUploadedMS(0)
    setAudioSuspended(false)
    setInputMissing(false)
    setPageStalled(false)
    setUploadWaitingMessage("")
    setPhase("opening")
    const cancel = new AbortController()
    const finished = openCapture(database, signal, AbortSignal.any([signal, cancel.signal])).finally(() => {
      if (openingCapture.current?.cancel === cancel) openingCapture.current = null
    })
    openingCapture.current = { cancel, finished }
  }

  async function openCapture(database: RecordingDrafts, signal: AbortSignal, openingSignal: AbortSignal) {
    const session = identitySession()
    let context: AudioContext | undefined
    let stream: MediaStream | undefined
    let release: (() => void) | undefined
    let draftID: string | undefined
    let rejectOnCancel: (() => void) | undefined
    try {
      context = new AudioContext()
      const resumed = context.resume()
      // Safari requires resume to happen in the original click handler.
      void resumed.catch(() => {})
      release = await acquireCaptureLock(owner)
      openingSignal.throwIfAborted()
      if (!release) throw new Error("此账号正在另一个页面录音或保存草稿。")
      const saved = await database.list()
      const bytesAvailable = localDraftCapacity - saved.reduce((total, draft) => total + (durableDraftSamples(draft) - (draft.uploadedSamples ?? 0)) * pcmBytesPerSample, 0)
      const localSamples = Math.floor(bytesAvailable / pcmBytesPerSample)
      if (localSamples < pcmSampleRate) throw new Error("本地草稿空间已满，请先保存或删除已有草稿。")
      openingSignal.throwIfAborted()
      const permission = navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
          autoGainControl: true,
        },
      }).then((requested) => {
        // The browser permission prompt can outlive this recording attempt.
        if (openingSignal.aborted) {
          requested.getTracks().forEach((track) => track.stop())
          openingSignal.throwIfAborted()
        }
        stream = requested
        return requested
      })
      const cancelled = new Promise<never>((_, reject) => {
        rejectOnCancel = () => reject(openingSignal.reason)
        openingSignal.addEventListener("abort", rejectOnCancel, { once: true })
      })
      const microphone = await Promise.race([permission, cancelled])
      await Promise.race([resumed, cancelled])
      await Promise.race([context.audioWorklet.addModule(pcmWorkletURL), cancelled])
      openingSignal.throwIfAborted()
      const id = crypto.randomUUID()
      const now = Date.now()
      await database.begin(id, `录音 ${formatRecordingDate(now)}`, now)
      draftID = id
      openingSignal.throwIfAborted()
      assertCaptureSession(session)
      const track = microphone.getAudioTracks()[0]
      if (track?.readyState !== "live") throw new Error("麦克风在开录前已断开，请重新连接后重试。")
      let uploadedSamples = 0
      const take: Take = {
        id, context, stream: microphone, release,
        gaps: [],
        upload: createCaptureUpload(database, id, signal, (samples) => {
          uploadedSamples = samples
          if (active.current === take) take.preview?.uploaded(samples)
          setUploadedMS(samples * 1000 / pcmSampleRate)
          setUploadWaitingMessage("")
        }, (error) => {
          if (!signal.aborted && active.current === take) setUploadWaitingMessage(uploadWaitMessage(error))
        }, session),
        buffer: createCaptureBuffer(
          {
            block: ({ sequence, offset, audio }) => database.append(id, sequence, offset, audio, take.gaps),
            tail: (tail) => database.checkpointTail(id, tail, take.gaps),
          },
          (samples, canUpload) => {
            if (signal.aborted) return
            setSavedMS(samples * 1000 / pcmSampleRate)
            if (canUpload) take.upload.uploadInBackground()
          },
          () => { void finish(take, "storage") },
        ),
      }
      const node = new AudioWorkletNode(context, "recorder-pcm", {
        channelCount: 1, channelCountMode: "explicit", processorOptions: { limit: limitSeconds },
      })
      take.node = node
      active.current = take
      function reflectAudioState() {
        if (active.current !== take || take.stopReason) return
        if (take.context.state === "closed") {
          void finish(take, "capture-failed")
          return
        }
        const suspended = take.context.state !== "running"
        setAudioSuspended(suspended)
        if (suspended) {
          checkpointTake(take, Date.now())
          setLevel(0)
        } else {
          setError((current) => current === resumeFailure ? "" : current)
        }
      }
      context.onstatechange = reflectAudioState
      node.port.onmessage = ({ data }) => {
        if (active.current !== take) return
        if (data.type === "end") {
          const reason = take.stopReason === "device-ended" ? "device-ended"
            : data.reason === "limit" ? "limit" : data.reason === "stopped" ? "stopped" : "capture-failed"
          void finish(take, reason)
          return
        }
        if (data.type === "input-missing" || data.type === "muted") setInputMissing(true)
        if (data.type === "input-restored" && !track.muted) setInputMissing(false)
        if (data.type === "page-stalled") setPageStalled(true)
        if (data.type === "page-restored") setPageStalled(false)
        if (data.type === "checkpointed" || data.type === "paused" || data.type === "muted" ||
          data.type === "input-missing" || data.type === "page-stalled") {
          if (data.type !== "checkpointed") setLevel(0)
          const gap = data.type === "checkpointed" ? data.gap as CaptureGap | undefined : undefined
          const closedGaps = take.gaps.length
          void take.buffer.checkpointFlushedTail().then(() => {
            if (active.current !== take || take.stopReason) return
            if (data.type === "paused") setPhase("paused")
            if (gap && closedGaps === take.gaps.length) return database.checkpointOpenGap(id, gap, closedGaps)
          }).catch(() => { void finish(take, "storage") })
        }
        if (data.type === "gap") {
          take.gaps.push(data.gap as CaptureGap)
          if (take.gaps.length >= maxCaptureGaps) void finish(take, "gap-limit")
          else {
            take.buffer.checkpoint()
            void database.checkpointGaps(id, take.gaps).catch(() => { void finish(take, "storage") })
          }
        }
        if (data.type === "samples") {
          const { offset, frames, tail } = data as { offset: number; frames: Uint8Array<ArrayBuffer>; tail: Uint8Array<ArrayBuffer> }
          if (offset > take.buffer.samples) {
            void finish(take, "capture-failed")
            return
          }
          const batch = new Uint8Array(frames.buffer, frames.byteOffset, frames.byteLength + tail.byteLength)
          const audio = batch.subarray((take.buffer.samples - offset) * pcmBytesPerSample)
          const available = Math.max(0, localSamples - (take.buffer.samples - uploadedSamples)) * pcmBytesPerSample
          const accepted = audio.subarray(0, available)
          const startSample = take.buffer.samples
          const canContinue = take.buffer.ingest(accepted)
          if (canContinue) take.upload.offer(startSample, accepted)
          setElapsed(take.buffer.samples * 1000 / pcmSampleRate)
          if (!track.muted && take.context.state === "running") setLevel(data.peak)
          node.port.postMessage("samples-received")
          if (!canContinue) void finish(take, "storage")
          else if (available <= audio.byteLength) void finish(take, "local-limit")
        }
      }
      node.onprocessorerror = () => { void finish(take, take.stopReason === "device-ended" ? "device-ended" : "capture-failed") }
      function reflectMicrophoneState() {
        if (active.current !== take || take.stopReason) return
        if (track.muted) {
          setInputMissing(true)
          setLevel(0)
        }
        node.port.postMessage(track.muted ? "mute" : "unmute")
      }
      track.addEventListener("ended", () => { requestStop(take, "device-ended") }, { once: true })
      track.addEventListener("mute", reflectMicrophoneState)
      track.addEventListener("unmute", reflectMicrophoneState)
      if (track.muted) reflectMicrophoneState()
      setDevice(track.label || "默认麦克风")
      context.createMediaStreamSource(microphone).connect(node).connect(context.destination)
      if (previewEnabled) take.preview = startPreview(id, session, signal, setPreviewFeed)
      setAudioSuspended(context.state !== "running")
      setPhase("recording")
    } catch (cause) {
      if (active.current) {
        closeTake(active.current)
        active.current = null
      }
      if (signal.aborted) return
      if (openingSignal.aborted) return
      const type = cause instanceof DOMException ? cause.name : ""
      if (type === "NotAllowedError") setError("麦克风权限未开启，请允许访问后重试。")
      else if (type === "NotFoundError") setError("未找到可用的麦克风。")
      else setError(type ? "无法开始录音，请检查麦克风和浏览器存储空间。" : cause instanceof Error ? cause.message : "无法开始录音。")
    } finally {
      if (rejectOnCancel) openingSignal.removeEventListener("abort", rejectOnCancel)
      if (!active.current) {
        stream?.getTracks().forEach((track) => track.stop())
        if (context?.state !== "closed") void context?.close().catch(() => {})
        if (draftID && !signal.aborted) await database.remove(draftID).catch(() => {})
        release?.()
        if (!signal.aborted) setPhase("idle")
      }
    }
  }

  function pauseOrResume() {
    const take = active.current
    if (!take?.node || take.stopReason || phase === "pausing") return
    if (phase === "paused" || audioSuspended || take.context.state !== "running") {
      void resumeCapture(take, phase === "paused")
      return
    }
    if (pageStalled || inputMissing || take.stream.getAudioTracks()[0]?.muted) return
    take.node.port.postMessage("pause")
    setPhase("pausing")
    setLevel(0)
  }

  async function resumeCapture(take: Take, manuallyPaused: boolean) {
    setError("")
    try {
      if (take.context.state !== "running") await take.context.resume()
      if (active.current !== take || take.stopReason) return
      if (manuallyPaused) take.node?.port.postMessage("resume")
      setAudioSuspended(false)
      setPhase("recording")
      setLevel(0)
    } catch {
      if (active.current === take && !take.stopReason) setError(resumeFailure)
    }
  }

  function markHighlight() {
    const atMS = Math.max(0, Math.round(elapsed))
    const note = highlightNote.trim()
    setHighlights((prev) => {
      const next = [...prev, { id: `${atMS}-${prev.length}-${Date.now()}`, atMS, note, createdAt: Date.now() }]
      highlightsRef.current = next
      return next
    })
    setHighlightNote("")
  }

  function stop() {
    const take = active.current
    if (take) requestStop(take)
  }

  function requestStop(take: Take, reason: StopReason = "stopped") {
    if (active.current !== take || !take.node || take.stopReason) return
    take.stopReason = reason
    setPhase("finishing")
    take.node.port.postMessage(reason === "device-ended" ? "interrupt" : "stop")
    watchdog.current = window.setTimeout(() => { void finish(take, reason === "device-ended" ? reason : "capture-failed") }, 1000)
  }

  const state = interrupted ? "interrupted" : phase
  const stateLabel = { idle: "就绪", opening: "正在连接", recording: "录音中", pausing: "正在暂停", paused: "已暂停", interrupted: "采集中断", finishing: waitingForNetwork ? "等待联网保存" : "正在保存录音", "reviewing-draft": "正在核对草稿", discarding: "正在丢弃草稿" }[state]
  const recordingNow = phase === "recording" || phase === "pausing" || phase === "paused"
  const elapsedLabel = formatDuration(elapsed, true)
  const live = recordingNow || phase === "opening" || phase === "finishing"
  const dialogOpen = !!panel && !statusTarget
  function openPanel(next: "mic" | "file") {
    if (next === "mic" && !live) {
      setConsent(true)
      setPreviewEnabled(true)
    }
    setPanel(next)
  }

  function closePanel() {
    if (phase === "opening") openingCapture.current?.cancel.abort()
    setPanel(undefined)
  }

  const feedback = <>
    {progress?.waiting && <Button type="button" variant="outline" onClick={() => fileTransfer.current?.abort(fileUploadDeferred)}>稍后上传</Button>}
    {waitingForNetwork && <Button type="button" variant="outline" onClick={() => waitingSave.current?.abort(saveDeferred)}>稍后保存</Button>}
    {notice && <p className="capture-feedback" role="status">{notice}</p>}
    {progress && <p className="capture-feedback" role="status">{fileUploadProgressText(progress)}</p>}
    {storageError && <p className="capture-feedback" role="alert">{storageError}</p>}
    {(recoveryError || unavailableRecoveries > 0) && <div className="capture-feedback">
      <p role="alert">{recoveryError || `有 ${unavailableRecoveries} 条服务端录音草稿暂时无法读取。`}</p>
      <Button type="button" size="sm" variant="outline" disabled={phase !== "idle"} onClick={retryRecoveries}>重试读取草稿</Button>
    </div>}
    {error && <p className="capture-feedback" role="alert">{error}</p>}
    {fileError && <p className="capture-feedback" role="alert">{fileError}</p>}
  </>
  return <section className="recording-capture" aria-label="录音与上传">
    <div className="library-header">
      <div><h2 id="recording-list-title">我的录音</h2>{total !== undefined && <span>{total} 条</span>}</div>
      <div>
        {live && !dialogOpen ? (
          <Button ref={micButton} type="button" variant="outline" className="capture-restore" data-state={state}
            aria-haspopup="dialog" aria-label={`展开录音窗口，${stateLabel}`} onClick={() => openPanel("mic")}>
            <RecorderIcon name={state === "paused" ? "pause" : "microphone"} />
            {stateLabel}<span className="capture-status-time">{elapsedLabel}</span>
          </Button>
        ) : <>
          {!fileDraft && <Button ref={importButton} type="button" variant="outline" aria-haspopup="dialog"
            disabled={phase !== "idle" || !!progress} onClick={() => openPanel("file")}>
            <RecorderIcon name="upload" />导入音频
          </Button>}
          <Button ref={micButton} type="button" aria-haspopup="dialog" disabled={phase !== "idle" || !!progress}
            onClick={() => openPanel("mic")}><RecorderIcon name="microphone" />新建录音</Button>
        </>}
      </div>
    </div>
    {statusTarget && live && createPortal(
      <a href="#overview" className="capture-status-link" data-state={state} aria-label={`返回录音控制，${stateLabel}`}
        onClick={() => openPanel("mic")}>
        <span>{stateLabel}</span><span className="capture-status-time">{elapsedLabel}</span>
      </a>, statusTarget,
    )}
    <Dialog.Root open={dialogOpen} onOpenChange={(open) => { if (!open) closePanel() }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-slate-950/30 backdrop-blur-[2px]" />
        <Dialog.Content className="capture-surface" aria-describedby={undefined} onCloseAutoFocus={(event) => {
          event.preventDefault()
          const trigger = panel === "file" ? importButton.current : micButton.current
          trigger?.focus({ preventScroll: true })
        }}>
          <div className="capture-heading">
            <span className="capture-icon"><RecorderIcon name={panel === "mic" ? "microphone" : "upload"} size={20} /></span>
            <Dialog.Title>{panel === "mic" ? "麦克风录音" : "导入音频"}</Dialog.Title>
            {panel === "file" && limits && (
              <HelpTip
                label="导入音频"
                text={`支持 WAV、MP3、M4A 等格式 · 文件上限 ${limits.bytes / 2 ** 20} MiB · ${formatDuration(limits.seconds * 1000)}`}
              />
            )}
            {panel === "mic" && <span className="capture-state" data-state={state} aria-live="polite">{stateLabel}</span>}
            <Dialog.Close asChild>
              {recordingNow || phase === "finishing"
                ? <Button type="button" size="sm" variant="ghost" className="ml-auto text-muted-foreground" aria-label="收起录音窗口"><Minimize2 />收起</Button>
                : <Button type="button" size="icon" variant="ghost" className="ml-auto" aria-label={panel === "mic" ? "关闭录音设置" : "关闭导入音频"}><RecorderIcon name="close" /></Button>}
            </Dialog.Close>
          </div>
          {panel === "mic" && <div className="capture-info" data-live={live}>
            {live && <div className="capture-time">{elapsedLabel}</div>}
            <div className="capture-metadata"><span>{device}</span>{limitSeconds > 0 && <span>单次上限 {formatDuration(limitSeconds * 1000)}</span>}</div>
            {recordingNow && <p className="capture-metadata">已保存 {formatDuration(savedMS, true)} · 已上传 {formatDuration(uploadedMS, true)}</p>}
            {recordingNow && inputMissing && <p className="capture-metadata">麦克风暂时没有输入。请检查设备，或停止并保存。</p>}
            {recordingNow && pageStalled && <p className="capture-metadata">录音页面正在处理积压音频，恢复后会自动继续录音。</p>}
            {(recordingNow || phase === "finishing") && uploadWaitingMessage && <p className="capture-metadata" role="status">{uploadWaitingMessage}</p>}
            {recordingNow && <meter className="capture-level" aria-label="麦克风电平" value={Math.min(1, level)} min={0} max={1} />}
          </div>}
          {panel === "mic" && <div hidden={live} className="capture-options">
              <label className="capture-consent"><Input type="checkbox" checked={consent} disabled={phase !== "idle"} onChange={(event) => setConsent(event.target.checked)} />我已告知参与者并取得同意</label>
              <label className="capture-consent"><Input type="checkbox" checked={previewEnabled} disabled={phase !== "idle"}
                onChange={(event) => setPreviewEnabled(event.target.checked)} />录制中预览转录</label>
            </div>}
          {panel === "file" && !progress && !fileDraft && <div className="grid min-w-0 justify-items-start gap-2 border-t pt-4 text-sm">
            <Button type="button" variant="outline" aria-expanded={fileTimeOpen} aria-controls={fileTimeID}
              onClick={() => setFileTimeOpen((open) => !open)}>填写文件录制时间（选填）</Button>
            <div id={fileTimeID} hidden={!fileTimeOpen} className="w-full min-w-0 max-w-72">
              <div className="grid gap-1">
                <div className="flex items-center gap-1">
                  <label htmlFor={fileTimeInputID} className="text-sm font-medium">文件录制时间</label>
                  <HelpTip label="文件录制时间" text="按本地时间解析，选填；留空时默认使用上传时间。" />
                </div>
                <Input id={fileTimeInputID} type="datetime-local" className="min-w-0" value={fileRecordedAt} onChange={(event) => {
                  setFileRecordedAt(event.target.value)
                  setFileError("")
                }} />
              </div>
            </div>
          </div>}
          {recordingNow && <div className="highlight-bookmark-bar" aria-label="实时重点标记">
            <div className="flex min-w-0 items-center gap-2">
              <Input type="text" maxLength={60} className="min-w-0" placeholder="重点备注（选填）" aria-label="重点备注"
                value={highlightNote} onChange={(event) => setHighlightNote(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                    event.preventDefault()
                    markHighlight()
                  }
                }} />
              <Button type="button" variant="outline" onClick={markHighlight}><Star className="text-amber-600" />标重点</Button>
            </div>
            {highlights.length > 0 && <div className="flex max-h-20 flex-wrap gap-2 overflow-y-auto">
              {highlights.map((item) => (
                <span key={item.id} className="highlight-bookmark-pill">
                  ★ {formatDuration(item.atMS, true)}{item.note ? ` · ${item.note}` : ""}
                </span>
              ))}
            </div>}
          </div>}
          {recordingNow && previewFeed && <CapturePreview {...previewFeed} />}
          {feedback}
          {recordingNow ? <div className="capture-controls">
            <Button type="button" variant="outline" disabled={phase === "pausing" || (phase === "recording" && captureUnavailable && !audioSuspended)} onClick={pauseOrResume}>
              {state === "paused" || state === "interrupted" ? <><RecorderIcon name="play" />继续录音</> : <><RecorderIcon name="pause" />暂停录音</>}
            </Button>
            <Button type="button" variant="destructive" onClick={stop}><Square className="fill-current" />停止并保存</Button>
          </div> : <>
            {panel === "file" && !fileDraft && <Button type="button" disabled={phase !== "idle" || !!progress || !limits} onClick={() => chooseFile()}><RecorderIcon name="upload" />上传音频</Button>}
            {panel === "mic" && phase === "opening" && <Button type="button" variant="outline" onClick={() => openingCapture.current?.cancel.abort()}>取消开录</Button>}
            {panel === "mic" && phase === "idle" && <Button type="button" disabled={!consent || !!progress || limitSeconds <= 0 || !drafts || remainingBytes < bytesPerSecond} onClick={start}><RecorderIcon name="microphone" />开始录音</Button>}
          </>}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
    <Input ref={input} type="file" className="hidden" hidden accept="audio/*,.wav,.mp3,.m4a,.aac,.ogg,.opus,.webm,.flac" onChange={(event) => {
      const file = event.target.files?.[0]
      if (file) {
        setNotice("")
        void uploadFile(file, selectedUpload.current)
      }
      event.target.value = ""
    }} />
    {!dialogOpen && feedback}
    {fileDraft && !progress && phase === "idle" && <section className="capture-drafts" aria-label="待续传文件">
      <h3>待续传文件</h3>
      <ul><li>
        <div className="min-w-0 [overflow-wrap:anywhere]">
          <strong>{fileDraft.title}</strong>
          {fileDraft.recorded_at && <p>录制于 {formatRecordingDate(fileDraft.recorded_at)}</p>}
          {reviewedFile && <p>{reviewedFile.prepared
            ? "文件已由服务端处理。确认后结束续传，保留已处理的音频。"
            : reviewedFile.received_bytes > 0
              ? `服务端已收到 ${reviewedFile.received_bytes.toLocaleString("zh-CN")} 字节。确认后将清除已上传分段并停止接收这次上传。`
              : "服务端当前没有可续传的分段。确认后将结束这次上传。"}</p>}
        </div>
        <div className="capture-actions">
          {reviewedFile ? <>
            <Button type="button" variant="outline" disabled={discardingFile} onClick={() => setFileDiscard(undefined)}>取消</Button>
            <Button type="button" variant="destructive" disabled={discardingFile} onClick={() => { void discardFile(fileDraft, reviewedFile) }}>{reviewedFile.prepared ? "确认结束续传" : "确认丢弃上传"}</Button>
          </> : <>
            {pending?.key === fileDraft.key
              ? <Button type="button" variant="outline" disabled={discardingFile || !limits} onClick={() => { void uploadFile(pending.audio, pending.key) }}>重试上传文件</Button>
              : <Button type="button" variant="outline" disabled={discardingFile || !limits} onClick={() => chooseFile(fileDraft)}>选择原文件继续</Button>}
            <Button type="button" variant="ghost" disabled={discardingFile} onClick={() => { void discardFile(fileDraft) }}>{discardingFile ? "正在核对上传进度…" : "丢弃上传"}</Button>
          </>}
        </div>
      </li></ul>
    </section>}
    {draftsWithAudio.length > 0 && <section className="capture-drafts" aria-label="本地录音草稿">
      <h3>本地录音草稿</h3>
      <ul>{draftsWithAudio.map((draft) => {
        const discard = confirmDiscard?.id === draft.id ? confirmDiscard : undefined
        const saved = savedDraft?.id === draft.id ? savedDraft : undefined
        const hasRemaining = saved && saved.localSamples > saved.server.samples
        return <li key={draft.id}>
          <div><strong>{draft.title}</strong><p>{draft.sealed ? "待提交" : "已恢复的录音"} · {formatDuration(durableDraftSamples(draft) * 1000 / pcmSampleRate)} · 已上传 {formatDuration((draft.uploadedSamples ?? 0) * 1000 / pcmSampleRate)}</p>
            {discard ? <p>{discard.server.saved ? "确认后将永久删除本地草稿。服务端已保存的录音会保留。"
              : discard.server.samples > 0
                ? `服务端已收到 ${formatDuration(discard.server.samples * 1000 / pcmSampleRate, true)} 音频。确认后将同时删除这些分段和本地草稿，无法恢复。`
                : "服务端尚无音频分段。确认后将永久删除本地草稿，并停止接收这条录音的分段。"}</p>
              : saved && (hasRemaining
                ? <p>已上传部分已保存为录音。本机剩余 {formatDuration((saved.localSamples - saved.server.samples) * 1000 / pcmSampleRate, true)} 音频可单独保存。</p>
                : <p>服务端已保存全部音频。使用该录音会清除本地草稿，并沿用服务端的结束信息。</p>)}
          </div>
          <div className="capture-actions">
            {discard ? <>
              <Button type="button" variant="outline" disabled={phase !== "idle"} onClick={() => setConfirmDiscard(undefined)}>取消</Button>
              <Button type="button" variant="destructive" disabled={phase !== "idle" || !!progress} onClick={() => { void manageDraft(draft.id, { kind: "discard", review: discard }) }}>确认删除本地草稿</Button>
            </> : <>
              {saved
                ? <Button type="button" variant="outline" disabled={!limits || phase !== "idle" || !!progress}
                  onClick={() => { void manageDraft(draft.id, { kind: hasRemaining ? "continue" : "use-saved", review: saved }) }}>
                  {hasRemaining ? "另存剩余音频" : "使用已保存录音"}
                </Button>
                : <Button type="button" variant="outline" disabled={!limits || phase !== "idle" || !!progress} onClick={() => { void manageDraft(draft.id) }}>保存到工作台</Button>}
              <Button type="button" variant="ghost" disabled={phase !== "idle" || !!progress} onClick={() => { void reviewDraftDiscard(draft) }}>删除草稿</Button>
            </>}
          </div>
        </li>
      })}</ul>
    </section>}
    {phase === "idle" && serverOnly.length > 0 && <section className="capture-drafts" aria-label="服务端录音草稿">
      <h3>服务端录音草稿</h3>
      <ul>{serverOnly.map((recovery) => {
        const confirmation = confirmRecovery?.draft.id === recovery.id ? confirmRecovery : undefined
        return <li key={recovery.id}>
          <div className="min-w-0 [overflow-wrap:anywhere]">
            <strong>{recovery.title}</strong>
            <p>已上传 {formatDuration(recovery.samples * 1000 / pcmSampleRate, true)}</p>
            {confirmation && <p>{confirmation.action === "discard"
              ? "请确认原设备已停止录音。丢弃后，服务端已上传的音频无法恢复，原录音编号也将停止接收分段。"
              : "请确认原设备已停止录音。找回时只保存上述已上传音频。如果原设备还有本地草稿，请在原设备上保存完整录音。"}</p>}
          </div>
          <div className="capture-actions">
            {confirmation ? <>
              <Button type="button" variant="outline" onClick={() => setConfirmRecovery(undefined)}>取消</Button>
              <Button type="button" variant={confirmation.action === "discard" ? "destructive" : "default"} disabled={!!progress}
                onClick={() => { void manageServerDraft(confirmation) }}>{confirmation.action === "discard" ? "确认丢弃服务端草稿" : "确认保存已上传音频"}</Button>
            </> : <>
              <Button type="button" variant="outline" disabled={!!progress} onClick={() => setConfirmRecovery({ draft: recovery, action: "save" })}>找回录音</Button>
              {!recovery.prepared && <Button type="button" variant="ghost" disabled={!!progress} onClick={() => setConfirmRecovery({ draft: recovery, action: "discard" })}>丢弃草稿</Button>}
            </>}
          </div>
        </li>
      })}</ul>
    </section>}
  </section>
}
