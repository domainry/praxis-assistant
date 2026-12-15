import { identitySession } from "@/auth-client"
import { assertCaptureSession, audioSHA256, CaptureChunkReceiptError, isCaptureSaveReceipt, projectClient, ProjectClientError } from "@/project-client"
import { createCaptureStreams } from "./capture-stream"
import type { CaptureSubmission, DraftCaptureBlock } from "./pcm-capture"
import type { RecordingDrafts } from "./recording-drafts"
import { isTransportFailure, maxTimerDelay, waitForUploadRetry } from "./upload-connection"

const firstRetryDelay = 1000
const maxRetryDelay = 30_000
const saveRetryLimit = 3

function retryableUploadFailure(error: unknown) {
  if (error instanceof ProjectClientError) {
    return [408, 500, 502, 503, 504].includes(error.status)
      || (error.status === 429 && (error.code === "recorder.capture_draft_limit" || error.retryAfterAt !== undefined))
  }
  return isTransportFailure(error)
}

function gatewayRetryAt(error: unknown) {
  return error instanceof ProjectClientError && retryableUploadFailure(error) ? error.retryAfterAt : undefined
}

function saveRetryAt(error: unknown, attempt: number) {
  if (attempt >= saveRetryLimit || !retryableUploadFailure(error) || (navigator.onLine === false && isTransportFailure(error))) {
    return undefined
  }
  return Date.now() + firstRetryDelay * 2 ** attempt
}

export async function completeCaptureWithRetry(
  id: string, submission: CaptureSubmission, signal: AbortSignal, onWaiting: () => void,
  session = identitySession(),
) {
  if (!session) throw new Error("登录会话已失效，请重新登录后从本地草稿保存录音。")
  const invalidReceipt = new Error("服务端未返回可核对的录音回执，本地草稿仍保留。")
  let replayedReceipt = false
  let retries = 0
  for (;;) {
    signal.throwIfAborted()
    assertCaptureSession(session)
    try {
      const saved = await projectClient.completeCapture(id, submission, signal)
      signal.throwIfAborted()
      assertCaptureSession(session)
      if (!isCaptureSaveReceipt(saved, id, submission.samples)) {
        throw invalidReceipt
      }
      return saved
    } catch (error) {
      signal.throwIfAborted()
      assertCaptureSession(session)
      let retryAt = gatewayRetryAt(error) ?? 0
      if (retryAt <= Date.now()) {
        if (error instanceof SyntaxError || error === invalidReceipt) {
          if (replayedReceipt || navigator.onLine === false) throw error
          replayedReceipt = true
          retryAt = Date.now() + firstRetryDelay
        } else {
          const next = saveRetryAt(error, retries)
          if (next === undefined) throw error
          retries++
          retryAt = next
        }
      }
      onWaiting()
      await waitForUploadRetry(retryAt, signal)
    }
  }
}

export function createCaptureUpload(
  storage: Pick<RecordingDrafts, "nextBlock" | "acknowledge">, id: string,
  signal: AbortSignal, onUploaded: (samples: number) => void, onWaiting?: (error: unknown) => void,
  session = identitySession(),
) {
  const streams = createCaptureStreams(id, (connectSignal) => projectClient.openCaptureStream(id, connectSignal), signal)
  function offer(offset: number, audio: Uint8Array) {
    try {
      assertCaptureSession(session)
      streams.offer(offset, audio)
    } catch { streams.close() }
  }
  let running: Promise<void> | undefined
  let requested = false
  let observed: Promise<void> | undefined
  let retryTimer: number | undefined
  let retryDelay = firstRetryDelay
  let gatewayHold: ProjectClientError | undefined
  let stopped = false
  let blocked = false

  function requestFlush() {
    requested = true
    if (!running) {
      running = Promise.resolve().then(drain)
    }
    return running
  }

  async function flush(onWait?: (reason: "gateway" | "temporary") => void) {
    // A foreground save can inherit a failure from an upload already in flight.
    let retries = 0
    for (;;) {
      const retryAt = gatewayHold?.retryAfterAt ?? 0
      if (retryAt > Date.now()) {
        onWait?.("gateway")
        await waitForUploadRetry(retryAt, signal)
      }
      signal.throwIfAborted()
      assertCaptureSession(session)
      try {
        await requestFlush()
        return
      } catch (error) {
        if (error === gatewayHold && (gatewayHold?.retryAfterAt ?? 0) > Date.now()) continue
        const next = saveRetryAt(error, retries)
        if (next === undefined) throw error
        retries++
        onWait?.("temporary")
        await waitForUploadRetry(next, signal)
      }
    }
  }

  function uploadInBackground(reconnected = false) {
    if (stopped || blocked || signal.aborted) return
    const serverDelay = (gatewayHold?.retryAfterAt ?? 0) - Date.now()
    if (serverDelay > 0) {
      if (retryTimer === undefined && navigator.onLine) scheduleRetry(serverDelay)
      return
    }
    if (reconnected) clearRetry()
    if (retryTimer !== undefined) return
    const upload = requestFlush()
    if (observed === upload) return
    observed = upload
    void upload.then(() => {
      retryDelay = firstRetryDelay
    }, (error: unknown) => {
      if (stopped || signal.aborted) return
      onWaiting?.(error)
      if (!navigator.onLine) return
      if (!retryableUploadFailure(error)) {
        blocked = true
        return
      }
      scheduleRetry(Math.max(retryDelay, (gatewayHold?.retryAfterAt ?? 0) - Date.now()))
      retryDelay = Math.min(retryDelay * 2, maxRetryDelay)
    })
  }

  function stopBackground() {
    stopped = true
    clearRetry()
  }

  function scheduleRetry(delay: number) {
    retryTimer = window.setTimeout(() => {
      retryTimer = undefined
      uploadInBackground()
    }, Math.min(delay, maxTimerDelay))
  }

  function clearRetry() {
    window.clearTimeout(retryTimer)
    retryTimer = undefined
  }

  async function sendBlock(block: DraftCaptureBlock) {
    assertCaptureSession(session)
    const stream = streams.forBlock(block.sequence)
    if (stream) {
      const digest = await audioSHA256(block.audio)
      signal.throwIfAborted()
      assertCaptureSession(session)
      if (await stream.confirm(block, digest)) return
      signal.throwIfAborted()
      assertCaptureSession(session)
    }
    try {
      await projectClient.sendCaptureBlock(id, block, signal)
      return
    } catch (error) {
      if (!(error instanceof CaptureChunkReceiptError)) throw error
    }
    // The server may already have the block. Replay the same PCM and checkpoint
    // and keep the local copy until the returned checksum can be verified.
    await waitForUploadRetry(Date.now() + firstRetryDelay, signal)
    signal.throwIfAborted()
    assertCaptureSession(session)
    if (!navigator.onLine) throw new DOMException("当前离线，联网后可重试保存。", "NetworkError")
    await projectClient.sendCaptureBlock(id, block, signal)
  }

  async function drain() {
    try {
      do {
        requested = false
        signal.throwIfAborted()
        assertCaptureSession(session)
        for (let block = await storage.nextBlock(id); block; block = await storage.nextBlock(id)) {
          signal.throwIfAborted()
          if (!navigator.onLine) throw new DOMException("当前离线，联网后可重试保存。", "NetworkError")
          await sendBlock(block)
          signal.throwIfAborted()
          assertCaptureSession(session)
          gatewayHold = undefined
          const samples = await storage.acknowledge(id, block)
          if (!signal.aborted) onUploaded(samples)
        }
      } while (requested)
    } catch (error) {
      if (error instanceof ProjectClientError && gatewayRetryAt(error) !== undefined) {
        gatewayHold = error
      }
      throw error
    } finally {
      running = undefined
    }
  }

  function complete(submission: CaptureSubmission, saveSignal: AbortSignal, onWaiting: () => void) {
    return completeCaptureWithRetry(id, submission, saveSignal, onWaiting, session)
  }

  return { flush, complete, uploadInBackground, stopBackground, offer, closeStreams: streams.close }
}

export type CaptureUpload = ReturnType<typeof createCaptureUpload>
