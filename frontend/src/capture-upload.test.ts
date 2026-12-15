import { afterEach, beforeEach, expect, it, vi } from "vitest"

import * as auth from "./auth-client"
import type { CaptureSubmission, DraftCaptureBlock } from "./lib/pcm-capture"
import { waitForUploadConnection } from "./lib/upload-connection"
import { completeCaptureWithRetry, createCaptureUpload } from "./lib/capture-upload"
import { CaptureChunkReceiptError, projectClient, ProjectClientError } from "./project-client"

function fixture() {
  const block: DraftCaptureBlock = {
    sequence: 0, offset: 0, samples: 2, audio: new Blob([new Int16Array([2, 3])]),
    checkpoint: { title: "录音", recorded_at: 1000, blocks: 1, samples: 2, timeline: { gaps: [] } },
  }
  let pending = true
  const storage = {
    nextBlock: vi.fn(async () => pending ? block : undefined),
    acknowledge: vi.fn(async () => {
      pending = false
      return block.samples
    }),
  }
  const waiting = vi.fn()
  const uploaded = vi.fn()
  const controller = new AbortController()
  const { signal } = controller
  const upload = createCaptureUpload(storage, "recording", signal, uploaded, waiting)
  return { upload, block, storage, controller, signal, uploaded, waiting }
}

function projectFailure(status: number, code = "recorder.capture_failure") {
  return new ProjectClientError(status, { code, message: "上传失败", request_id: "test" })
}

const submission: CaptureSubmission = {
  title: "录音", recorded_at: 1000, blocks: 1, samples: 16000, timeline: { gaps: [] },
}
const activeSession: auth.IdentitySession = {
  session_id: "session", tenant_id: "tenant", access_token: "token", default_role: "operator", user: { user_id: "operator" },
}

beforeEach(() => { vi.useFakeTimers() })
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it("waits for connectivity and can stop waiting without a later online event resuming the save", async () => {
  const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false)
  const cancelled = new AbortController()
  const resume = vi.fn()
  const active = waitForUploadConnection(new AbortController().signal).then(resume)
  const deferred = waitForUploadConnection(cancelled.signal).then(resume)
  const rejected = expect(deferred).rejects.toMatchObject({ name: "AbortError" })

  window.dispatchEvent(new Event("online"))
  await vi.advanceTimersByTimeAsync(0)
  expect(resume).not.toHaveBeenCalled()

  cancelled.abort()
  await rejected
  connection.mockReturnValue(true)
  window.dispatchEvent(new Event("online"))
  await active
  expect(resume).toHaveBeenCalledOnce()
})

it("honors successive gateway deadlines and replays the same submission after losing the receipt", async () => {
  vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const receipt = { id: "saved", capture_id: "capture", samples: 16000, title: "录音", source: "microphone", status: "queued", duration_ms: 1000, saved_at: 1000 } as const
  const save = vi.spyOn(projectClient, "completeCapture")
    .mockRejectedValueOnce(new ProjectClientError(429, { code: "proxy.busy", message: "请稍后重试", request_id: "limited" }, Date.now() + 3000))
    .mockImplementationOnce(async () => {
      throw new ProjectClientError(503, { code: "proxy.down", message: "服务暂不可用", request_id: "unavailable" }, Date.now() + 2000)
    })
    .mockRejectedValueOnce(new TypeError("response reset"))
    .mockResolvedValueOnce(receipt)
  const onWaiting = vi.fn()
  const signal = new AbortController().signal
  const completed = completeCaptureWithRetry("capture", submission, signal, onWaiting)
  void completed.catch(() => {})
  await vi.advanceTimersByTimeAsync(2999)
  expect(save).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(2000)
  expect(save).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1000)
  expect(save).toHaveBeenCalledTimes(3)
  await vi.advanceTimersByTimeAsync(1)
  await expect(completed).resolves.toBe(receipt)
  expect(save.mock.calls).toEqual(Array.from({ length: 4 }, () => ["capture", submission, signal]))
  expect(onWaiting).toHaveBeenCalledTimes(3)
})

it("retries temporary completion failures without a gateway deadline", async () => {
  vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const receipt = { id: "saved", capture_id: "capture", samples: 16000, title: "录音", source: "microphone", status: "queued", duration_ms: 1000, saved_at: 1000 } as const
  const save = vi.spyOn(projectClient, "completeCapture")
    .mockRejectedValueOnce(projectFailure(503))
    .mockRejectedValueOnce(new TypeError("response reset"))
    .mockResolvedValueOnce(receipt)
  const signal = new AbortController().signal
  const result = expect(completeCaptureWithRetry("capture", submission, signal, vi.fn())).resolves.toBe(receipt)
  void result.catch(() => {})
  await vi.advanceTimersByTimeAsync(2999)
  expect(save).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1)
  await result
  expect(save.mock.calls).toEqual(Array.from({ length: 3 }, () => ["capture", submission, signal]))
})

it("keeps the final block during ordinary 503 responses and drains it in the same save", async () => {
  const { upload, block, storage, signal } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock")
    .mockRejectedValueOnce(projectFailure(503))
    .mockRejectedValueOnce(projectFailure(503))
    .mockResolvedValueOnce()
  const save = expect(upload.flush()).resolves.toBeUndefined()
  void save.catch(() => {})
  await vi.advanceTimersByTimeAsync(2999)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  expect(send).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1)
  await save
  expect(send.mock.calls).toEqual(Array.from({ length: 3 }, () => ["recording", block, signal]))
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})

it("replays the same block on an unverifiable receipt while recording and acknowledges only the valid receipt", async () => {
  const { upload, block, storage, signal } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock")
    .mockRejectedValueOnce(new CaptureChunkReceiptError())
    .mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(999)
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(send.mock.calls).toEqual([["recording", block, signal], ["recording", block, signal]])
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})

it("leaves a block pending after two bad receipts and allows a later explicit save", async () => {
  const { upload, storage, waiting } = fixture()
  const failure = new CaptureChunkReceiptError()
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(failure).mockRejectedValueOnce(failure).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(10_000)
  expect(send).toHaveBeenCalledTimes(2)
  expect(waiting).toHaveBeenCalledExactlyOnceWith(failure)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await upload.flush()
  expect(send).toHaveBeenCalledTimes(3)
  expect(storage.acknowledge).toHaveBeenCalledOnce()
})

it("does not replay a block with an unverifiable receipt after the identity changes", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const { upload, storage } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(new CaptureChunkReceiptError())
  const result = expect(upload.flush()).rejects.toThrow("登录会话已变化")
  await vi.advanceTimersByTimeAsync(500)
  session.mockReturnValue({ ...activeSession, session_id: "different" })
  await vi.advanceTimersByTimeAsync(500)
  await result
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).not.toHaveBeenCalled()
})

it("keeps the recording local when the account changes during an IndexedDB read", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const { upload, block, storage, waiting } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockResolvedValue()
  let finishReading!: (value: DraftCaptureBlock) => void
  storage.nextBlock.mockReturnValueOnce(new Promise((resolve) => { finishReading = resolve }))
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(0)
  expect(storage.nextBlock).toHaveBeenCalledOnce()
  session.mockReturnValue({ ...activeSession, session_id: "other", user: { user_id: "other" } })
  finishReading(block)
  await vi.advanceTimersByTimeAsync(0)
  expect(send).not.toHaveBeenCalled()
  expect(storage.acknowledge).not.toHaveBeenCalled()
  expect(waiting).toHaveBeenCalledWith(expect.objectContaining({ message: expect.stringContaining("登录会话已变化") }))
})

it("checks the original account again after reading the PCM for its checksum", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const { block, signal } = fixture()
  const fetch = vi.fn().mockResolvedValue(Response.json({ sequence: 0, offset: 0, samples: 2, sha256: "0".repeat(64) }))
  vi.stubGlobal("fetch", fetch)
  vi.stubGlobal("crypto", { subtle: { digest: async () => new ArrayBuffer(32) } })
  let finishReading!: (value: ArrayBuffer) => void
  Object.defineProperty(block.audio, "arrayBuffer", {
    value: () => new Promise((resolve) => { finishReading = resolve }),
  })
  try {
    const request = projectClient.sendCaptureBlock("recording", block, signal)
    const saved = expect(request).rejects.toThrow("登录会话已变化")
    session.mockReturnValue({ ...activeSession, session_id: "other", user: { user_id: "other" } })
    finishReading(new ArrayBuffer(4))
    await saved
    expect(fetch).not.toHaveBeenCalled()
  } finally {
    vi.unstubAllGlobals()
  }
})

it("leaves the block ready for a later save when server failures exhaust the retry budget", async () => {
  const { upload, storage } = fixture()
  const failure = projectFailure(503)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValue(failure)
  const saved = expect(upload.flush()).rejects.toBe(failure)
  await vi.advanceTimersByTimeAsync(7000)
  await saved
  expect(send).toHaveBeenCalledTimes(4)
  expect(storage.acknowledge).not.toHaveBeenCalled()
})

it("does not retry a final block after the identity changes during backoff", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const { upload, storage } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(projectFailure(503)).mockResolvedValueOnce()
  const saved = expect(upload.flush()).rejects.toThrow("登录会话已变化")
  await vi.advanceTimersByTimeAsync(500)
  session.mockReturnValue({ ...activeSession, session_id: "different" })
  await vi.advanceTimersByTimeAsync(1000)
  await saved
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).not.toHaveBeenCalled()
})

it("preserves an unconfirmed draft after the replay also returns an invalid receipt", async () => {
  vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const save = vi.spyOn(projectClient, "completeCapture").mockResolvedValue({
    id: "invalid", capture_id: "capture", samples: 16000, title: "录音", source: "microphone", status: "queued", duration_ms: 2000, saved_at: 1000,
  })
  const rejected = expect(completeCaptureWithRetry("capture", submission, new AbortController().signal, vi.fn()))
    .rejects.toThrow("服务端未返回可核对的录音回执")
  await vi.advanceTimersByTimeAsync(5000)
  await rejected
  expect(save).toHaveBeenCalledTimes(2)
})

it.each([
  { capture_id: "another-capture", samples: 16000 },
  { capture_id: "capture", samples: 15999 },
])("replays a save receipt that cannot identify this exact capture", async (unrelated) => {
  vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const receipt = {
    id: "saved", capture_id: "capture", samples: 16000, title: "录音", source: "microphone",
    status: "queued", duration_ms: 1000, saved_at: 1000,
  } as const
  const save = vi.spyOn(projectClient, "completeCapture")
    .mockResolvedValueOnce({ ...receipt, ...unrelated, id: "unrelated" })
    .mockResolvedValueOnce(receipt)
  const result = expect(completeCaptureWithRetry("capture", submission, new AbortController().signal, vi.fn())).resolves.toBe(receipt)
  void result.catch(() => {})
  await vi.advanceTimersByTimeAsync(1000)
  await result
  expect(save).toHaveBeenCalledTimes(2)
})

it("does not send a pending completion under a different identity session", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const save = vi.spyOn(projectClient, "completeCapture")
    .mockRejectedValueOnce(new TypeError("response reset"))
  const rejected = expect(completeCaptureWithRetry("capture", submission, new AbortController().signal, vi.fn()))
    .rejects.toThrow("登录会话已变化")
  session.mockReturnValue({ ...activeSession, session_id: "different" })
  await vi.advanceTimersByTimeAsync(2000)
  await rejected
  expect(save).toHaveBeenCalledTimes(1)
})

it("binds completion to the session that uploaded the recording", async () => {
  const session = vi.spyOn(auth, "identitySession").mockReturnValue(activeSession)
  const { upload, signal } = fixture()
  vi.spyOn(projectClient, "sendCaptureBlock").mockResolvedValue()
  const save = vi.spyOn(projectClient, "completeCapture")
  await upload.flush()

  session.mockReturnValue({ ...activeSession, session_id: "new-session" })
  await expect(upload.complete(submission, signal, vi.fn())).rejects.toThrow("登录会话已变化")
  expect(save).not.toHaveBeenCalled()
})

it.each([
  { status: 503, code: "recorder.audio_storage" },
  { status: 429, code: "recorder.capture_draft_limit" },
])("retries $code with backoff while no new audio arrives", async ({ status, code }) => {
  const { upload, block, storage, signal, uploaded } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock")
    .mockRejectedValueOnce(projectFailure(status, code))
    .mockRejectedValueOnce(projectFailure(status, code))
    .mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(999)
  upload.uploadInBackground()
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(send).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(2000)
  expect(send.mock.calls).toEqual([
    ["recording", block, signal], ["recording", block, signal], ["recording", block, signal],
  ])
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
  expect(uploaded).toHaveBeenCalledExactlyOnceWith(block.samples)
})

it("waits offline, then retries immediately after reconnection", async () => {
  const { upload, uploaded } = fixture()
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockResolvedValue()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(40_000)
  expect(send).not.toHaveBeenCalled()
  online.mockReturnValue(true)
  upload.uploadInBackground(true)
  await vi.advanceTimersByTimeAsync(0)
  expect(send).toHaveBeenCalledTimes(1)
  expect(uploaded).toHaveBeenCalledTimes(1)
})

it.each([429, 503])("keeps a %i retry on hold until Retry-After despite reconnection", async (status) => {
  const { upload, block, storage, signal, uploaded } = fixture()
  const gatewayFailure = new ProjectClientError(status, { code: "frontend.http_error_response_invalid", message: "Gateway busy", request_id: "" }, Date.now() + 5000)
  const send = vi.spyOn(projectClient, "sendCaptureBlock")
    .mockRejectedValueOnce(gatewayFailure)
    .mockResolvedValueOnce()
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(true)
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(1000)
  online.mockReturnValue(false)
  upload.uploadInBackground()
  online.mockReturnValue(true)
  upload.uploadInBackground(true)
  await vi.advanceTimersByTimeAsync(3999)
  expect(send).toHaveBeenCalledExactlyOnceWith("recording", block, signal)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(send.mock.calls).toEqual([["recording", block, signal], ["recording", block, signal]])
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
  expect(uploaded).toHaveBeenCalledExactlyOnceWith(block.samples)
})

it("resumes a delayed retry after the timer elapses while offline", async () => {
  const { upload, uploaded } = fixture()
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(true)
  const limited = new ProjectClientError(429, { code: "proxy.rate_limit", message: "Gateway busy", request_id: "test" }, Date.now() + 5000)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(limited).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(0)
  online.mockReturnValue(false)
  await vi.advanceTimersByTimeAsync(7500)
  expect(send).toHaveBeenCalledTimes(1)
  online.mockReturnValue(true)
  upload.uploadInBackground(true)
  await vi.advanceTimersByTimeAsync(0)
  expect(send).toHaveBeenCalledTimes(2)
  expect(uploaded).toHaveBeenCalledTimes(1)
})

it("does not turn a deadline outside the browser timer range into an immediate retry", async () => {
  const { upload } = fixture()
  const browserTimerLimit = 2 ** 31 - 1
  const limited = new ProjectClientError(503, { code: "proxy.unavailable", message: "Gateway busy", request_id: "test" }, Date.now() + browserTimerLimit + 5000)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(limited).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(browserTimerLimit + 4999)
  expect(send).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(send).toHaveBeenCalledTimes(2)
})

it.each([409, 429])("leaves a block with non-retryable status %i in storage until a foreground attempt", async (status) => {
  const { upload, storage, waiting } = fixture()
  const failure = projectFailure(status)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(failure).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(30_000)
  upload.uploadInBackground(true)
  await vi.advanceTimersByTimeAsync(30_000)
  expect(send).toHaveBeenCalledTimes(1)
  expect(waiting).toHaveBeenCalledExactlyOnceWith(failure)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await upload.flush()
  expect(send).toHaveBeenCalledTimes(2)
})

it("cancels the background timer when the recording stops", async () => {
  const { upload } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(projectFailure(503)).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(0)
  upload.stopBackground()
  await vi.advanceTimersByTimeAsync(60_000)
  expect(send).toHaveBeenCalledTimes(1)
  await upload.flush()
  expect(send).toHaveBeenCalledTimes(2)
})

it.each([429, 503])("keeps the %i gateway hold when saving from an active take", async (status) => {
  const { upload, block, storage, signal } = fixture()
  const gatewayFailure = new ProjectClientError(status, { code: "proxy.busy", message: "Gateway busy", request_id: "" }, Date.now() + 5000)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(gatewayFailure).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(0)
  upload.stopBackground()
  const saved = upload.flush()
  await vi.advanceTimersByTimeAsync(4999)
  expect(send).toHaveBeenCalledExactlyOnceWith("recording", block, signal)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  await saved
  expect(send.mock.calls).toEqual([["recording", block, signal], ["recording", block, signal]])
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})

it("honors a deadline reported by the background request after saving starts", async () => {
  const { upload, block, storage, signal } = fixture()
  let reportFailure!: (reason: Error) => void
  const response = new Promise<void>((_, reject) => { reportFailure = reject })
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockReturnValueOnce(response).mockResolvedValueOnce()
  upload.uploadInBackground()
  await vi.advanceTimersByTimeAsync(0)
  upload.stopBackground()
  const waiting = vi.fn()
  const saved = upload.flush(waiting)
  reportFailure(new ProjectClientError(503, { code: "proxy.busy", message: "Gateway busy", request_id: "" }, Date.now() + 5000))
  await vi.advanceTimersByTimeAsync(4999)
  expect(waiting).toHaveBeenCalledTimes(1)
  expect(send).toHaveBeenCalledExactlyOnceWith("recording", block, signal)
  await vi.advanceTimersByTimeAsync(1)
  await saved
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})

it("continues the same save through consecutive gateway holds", async () => {
  const { upload, block, storage, signal } = fixture()
  const send = vi.spyOn(projectClient, "sendCaptureBlock")
    .mockRejectedValueOnce(new ProjectClientError(429, {
      code: "proxy.busy", message: "Gateway busy", request_id: "limited",
    }, Date.now() + 3000))
    .mockImplementationOnce(async () => {
      throw new ProjectClientError(503, {
        code: "proxy.unavailable", message: "Gateway unavailable", request_id: "unavailable",
      }, Date.now() + 2000)
    })
    .mockResolvedValueOnce()
  const onWait = vi.fn()
  const saved = upload.flush(onWait)
  void saved.catch(() => {})
  await vi.advanceTimersByTimeAsync(2999)
  expect(send).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(2000)
  expect(send).toHaveBeenCalledTimes(2)
  expect(onWait).toHaveBeenCalledTimes(2)
  expect(storage.acknowledge).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  await saved
  expect(send.mock.calls).toEqual(Array.from({ length: 3 }, () => ["recording", block, signal]))
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})

it("cancels a waiting save when leaving the workbench and keeps the stored block", async () => {
  const { upload, controller, storage } = fixture()
  const gatewayFailure = new ProjectClientError(429, { code: "proxy.busy", message: "Gateway busy", request_id: "" }, Date.now() + 5000)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockRejectedValueOnce(gatewayFailure)
  const rejected = expect(upload.flush()).rejects.toMatchObject({ name: "AbortError" })
  await vi.advanceTimersByTimeAsync(1000)
  controller.abort()
  await rejected
  await vi.advanceTimersByTimeAsync(5000)
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).not.toHaveBeenCalled()
})

it("drains a newly saved block when the previous upload has just exhausted its queue", async () => {
  const { block, storage } = fixture()
  let finishLookup!: (value: undefined) => void
  const empty = new Promise<undefined>(resolve => { finishLookup = resolve })
  storage.nextBlock.mockReturnValueOnce(empty)
  const send = vi.spyOn(projectClient, "sendCaptureBlock").mockResolvedValue()
  const upload = createCaptureUpload(storage, "recording", new AbortController().signal, vi.fn())
  const first = upload.flush()
  await Promise.resolve()
  finishLookup(undefined)
  const next = Promise.resolve().then(() => upload.flush())
  await Promise.all([first, next])
  expect(send).toHaveBeenCalledTimes(1)
  expect(storage.acknowledge).toHaveBeenCalledExactlyOnceWith("recording", block)
})
