// @vitest-environment node
import { expect, test, vi } from "vitest"

import * as auth from "./auth-client"
import { fileUploadDraftKey, identifyUploadFile, readFileUploadDraft } from "./lib/file-upload-draft"
import { projectClient } from "./project-client"

function savedRecording(audio: File, fingerprint: string) {
  return { id: "saved", source: "file", duration_ms: 1000, upload_id: "fixture", file_bytes: audio.size, fingerprint }
}

test("file recovery checks every chunk independently of the displayed filename", async () => {
  const original = new File(["abcdefgh"], "原文件.wav")
  const sameBytes = new File(["abcdefgh"], "另一名称.wav")
  const modifiedTail = new File(["abcdefgi"], "原文件.wav")
  const signal = new AbortController().signal

  const initial = await identifyUploadFile(original, 4, signal)
  expect(await identifyUploadFile(sameBytes, 4, signal)).toEqual(initial)
  const changed = await identifyUploadFile(modifiedTail, 4, signal)
  expect(changed.chunkHashes[0]).toBe(initial.chunkHashes[0])
  expect(changed.chunkHashes[1]).not.toBe(initial.chunkHashes[1])
  expect(changed.fingerprint).not.toBe(initial.fingerprint)
  await expect(identifyUploadFile(original, 4, AbortSignal.abort())).rejects.toThrow()
})

test("restores only the pending upload scoped to the current tenant and user", () => {
  const owner = { tenant: "enterprise", user: "recorder" }
  const draft = {
    key: "b6353fa4-b36b-4e35-baae-9c785aed9730",
    title: "会议", occasion_id: "occasion", fingerprint: "a".repeat(64),
  }
  const storage = new Map<string, string>([[fileUploadDraftKey(owner), JSON.stringify(draft)]])
  vi.stubGlobal("localStorage", { getItem: (key: string) => storage.get(key) ?? null })
  try {
    expect(readFileUploadDraft(fileUploadDraftKey(owner))).toEqual(draft)
    expect(readFileUploadDraft(fileUploadDraftKey({ ...owner, user: "another-recorder" }))).toBeUndefined()
    expect(readFileUploadDraft(fileUploadDraftKey({ ...owner, tenant: "another-enterprise" }))).toBeUndefined()
  } finally {
    vi.unstubAllGlobals()
  }
})

test.each([false, true])("replays only damaged parts and submits once more (still damaged: %s)", async (stillDamaged) => {
  const audio = new File(["abcdefghi"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const recordingReceipt = savedRecording(audio, fingerprint)
  const sent: string[] = []
  const attempts: string[] = []
  const invalid = () => Response.json({ code: "recorder.file_upload_checksum_invalid", message: "Damaged parts",
    request_id: "fixture", params: { sequences: "0,2" } }, { status: 422 })
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/complete")) {
      attempts.push(String(init.body))
      return attempts.length === 1 || stillDamaged ? invalid() : Response.json(recordingReceipt)
    }
    if (init.method === "PUT") {
      const sequence = Number(path.split("/").at(-1))
      sent.push(await (init.body as Blob).text())
      expect(new Headers(init.headers).get("X-Audio-SHA256")).toBe(chunkHashes[sequence])
      return Response.json({ upload_id: "fixture", sequence, file_bytes: audio.size, sha256: chunkHashes[sequence] })
    }
    return Response.json({ upload_id: "fixture", file_bytes: audio.size, received_bytes: audio.size,
      chunks: chunkHashes.map((sha256, sequence) => ({ sequence, sha256, file_bytes: audio.size })) })
  }))
  try {
    const saved = projectClient.importRecording({ key: "fixture", title: "original", audio, chunkHashes, fingerprint }, 4, vi.fn(), signal)
    if (stillDamaged) await expect(saved).rejects.toMatchObject({ status: 422 })
    else await expect(saved).resolves.toEqual(recordingReceipt)
    expect(sent).toEqual(["abcd", "i"])
    expect(attempts).toHaveLength(2)
    expect(attempts[0]).toBe(attempts[1])
  } finally {
    vi.unstubAllGlobals()
  }
})

test.each([false, true])("resumes only the missing part after checking stored hashes (conflict: %s)", async (conflict) => {
  const audio = new File(["abcdefghi"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const recordingReceipt = savedRecording(audio, fingerprint)
  const fetchUpload = vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/complete")) return Response.json(recordingReceipt)
    if (init.method === "PUT") {
      expect(path).toMatch(/\/chunks\/1$/)
      expect(await (init.body as Blob).text()).toBe("efgh")
      return Response.json({ upload_id: "fixture", sequence: 1, file_bytes: audio.size, sha256: chunkHashes[1] })
    }
    return Response.json({ upload_id: "fixture", file_bytes: audio.size, received_bytes: 5, chunks: [
      { sequence: 0, file_bytes: audio.size, sha256: chunkHashes[0] },
      { sequence: 2, file_bytes: audio.size, sha256: conflict ? "f".repeat(64) : chunkHashes[2] },
    ] })
  })
  vi.stubGlobal("fetch", fetchUpload)
  try {
    const onProgress = vi.fn()
    const saved = projectClient.importRecording({ key: "fixture", title: "original", audio, chunkHashes, fingerprint }, 4, onProgress, signal)
    if (conflict) {
      await expect(saved).rejects.toThrow("服务端的上传进度与所选文件不一致")
      expect(fetchUpload).toHaveBeenCalledTimes(1)
    } else {
      await expect(saved).resolves.toEqual(recordingReceipt)
      expect(fetchUpload).toHaveBeenCalledTimes(3)
      expect(onProgress.mock.calls.map(([progress]) => [progress.sent, progress.converting])).toEqual([[5, false], [9, false], [9, true]])
    }
  } finally {
    vi.unstubAllGlobals()
  }
})

test("waits across disconnection and throttling, then replays a lost save receipt with the same upload", async () => {
  const audio = new File(["abcdefgh"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const recordingReceipt = savedRecording(audio, fingerprint)
  const browser = new EventTarget()
  const network = { onLine: true }
  const sent = [0, 0]
  const submissions: string[] = []
  const onProgress = vi.fn()
  vi.useFakeTimers()
  vi.stubGlobal("window", browser)
  vi.stubGlobal("navigator", network)
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/complete")) {
      submissions.push(String(init.body))
      if (submissions.length === 1) throw new TypeError("response lost")
      return Response.json(recordingReceipt)
    }
    if (init.method === "PUT") {
      const sequence = Number(path.split("/").at(-1))
      sent[sequence] += 1
      if (sequence === 1 && sent[1] === 1) {
        network.onLine = false
        throw new TypeError("offline")
      }
      if (sequence === 1 && sent[1] === 2) return new Response("<html>Busy</html>", { status: 429, headers: { "Retry-After": "3" } })
      return Response.json({ upload_id: "fixture", sequence, file_bytes: audio.size, sha256: chunkHashes[sequence] })
    }
    return Response.json({ upload_id: "fixture", file_bytes: 0, received_bytes: 0 })
  }))
  try {
    const saving = projectClient.importRecording({ key: "fixture", title: "original", audio, chunkHashes, fingerprint }, 4, onProgress, signal)
    void saving.catch(() => {})
    await vi.advanceTimersByTimeAsync(0)
    expect(onProgress.mock.lastCall?.[0]).toMatchObject({ waiting: "offline", sent: 4 })
    expect(sent).toEqual([1, 1])
    network.onLine = true
    browser.dispatchEvent(new Event("online"))
    await vi.advanceTimersByTimeAsync(2999)
    expect(onProgress.mock.lastCall?.[0]).toMatchObject({ waiting: "retry", sent: 4 })
    expect(sent).toEqual([1, 2])
    await vi.advanceTimersByTimeAsync(1)
    expect(sent).toEqual([1, 3])
    expect(submissions).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1000)
    await expect(saving).resolves.toEqual(recordingReceipt)
    expect(submissions).toHaveLength(2)
    expect(submissions[0]).toBe(submissions[1])
  } finally {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})

test.each(["deferred", "session changed"])("does not send a retry when upload is %s", async (ending) => {
  const audio = new File(["abcdefgh"], "original.wav")
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, new AbortController().signal)
  const transfer = new AbortController()
  const session = vi.spyOn(auth, "identitySession").mockReturnValue({
    session_id: "session", tenant_id: "tenant", access_token: "token", default_role: "operator", user: { user_id: "owner" },
  })
  const request = vi.fn(async () => new Response("Busy", { status: 503, headers: { "Retry-After": "3" } }))
  vi.useFakeTimers()
  vi.stubGlobal("fetch", request)
  try {
    const saving = projectClient.importRecording({ key: "fixture", title: "original", audio, chunkHashes, fingerprint }, 4, vi.fn(), transfer.signal)
    const rejected = expect(saving).rejects.toThrow(ending === "deferred" ? "deferred" : "登录会话已变化")
    await vi.advanceTimersByTimeAsync(0)
    if (ending === "deferred") transfer.abort(new Error("deferred"))
    else session.mockReturnValue(null)
    await vi.advanceTimersByTimeAsync(3000)
    await rejected
    expect(request).toHaveBeenCalledOnce()
  } finally {
    vi.unstubAllGlobals()
    vi.useRealTimers()
    session.mockRestore()
  }
})

test("does not treat an incomplete success response as a saved recording", async () => {
  const audio = new File(["abcd"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const request = vi.fn(async (path: string) => path.endsWith("/complete")
    ? Response.json({ id: "saved" }, { status: 201 })
    : Response.json({ upload_id: "fixture", file_bytes: 4, received_bytes: 4, chunks: [{ sequence: 0, file_bytes: 4, sha256: chunkHashes[0] }] }))
  vi.stubGlobal("fetch", request)
  try {
    await expect(projectClient.importRecording({ key: "fixture", title: "original", audio, chunkHashes, fingerprint }, 4, vi.fn(), signal))
      .rejects.toThrow("待续传文件已保留")
    expect(request).toHaveBeenCalledTimes(3)
  } finally {
    vi.unstubAllGlobals()
  }
})

test.each(["upload_id", "file_bytes", "fingerprint", "recorded_at"] as const)("replays a completion receipt with mismatched %s", async (field) => {
  const audio = new File(["abcd"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const recordedAt = Date.UTC(2026, 11, 10, 1, 30)
  const correct = field === "recorded_at" ? { ...savedRecording(audio, fingerprint), recorded_at: recordedAt } : savedRecording(audio, fingerprint)
  const wrong = { ...correct, id: "unrelated", [field]: field === "file_bytes" ? audio.size + 1 : field === "recorded_at" ? recordedAt + 60_000 : "different" }
  let completionCalls = 0
  const request = vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/complete")) {
      expect(JSON.parse(String(init.body)).recorded_at).toBe(field === "recorded_at" ? recordedAt : undefined)
      return Response.json(++completionCalls === 1 ? wrong : correct, { status: 201 })
    }
    return Response.json({ upload_id: "fixture", file_bytes: 4, received_bytes: 4, chunks: [{ sequence: 0, file_bytes: 4, sha256: chunkHashes[0] }] })
  })
  vi.useFakeTimers()
  vi.stubGlobal("fetch", request)
  try {
    const input = { key: "fixture", title: "original", audio, chunkHashes, fingerprint, recorded_at: field === "recorded_at" ? recordedAt : undefined }
    const saving = expect(projectClient.importRecording(input, 4, vi.fn(), signal)).resolves.toEqual(correct)
    void saving.catch(() => {})
    await vi.advanceTimersByTimeAsync(1000)
    await saving
    expect(completionCalls).toBe(2)
  } finally {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})

test("replays progress and part receipts that belong to another upload", async () => {
  const audio = new File(["abcd"], "original.wav")
  const signal = new AbortController().signal
  const { chunkHashes, fingerprint } = await identifyUploadFile(audio, 4, signal)
  const correct = savedRecording(audio, fingerprint)
  const progressKey = vi.fn().mockReturnValueOnce("other").mockReturnValue("fixture")
  const partKey = vi.fn().mockReturnValueOnce("other").mockReturnValue("fixture")
  const request = vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/complete")) return Response.json(correct, { status: 201 })
    if (init.method === "PUT") {
      return Response.json({ upload_id: partKey(), sequence: 0, file_bytes: audio.size, sha256: chunkHashes[0] })
    }
    return Response.json({ upload_id: progressKey(), file_bytes: 0, received_bytes: 0 })
  })
  vi.useFakeTimers()
  vi.stubGlobal("fetch", request)
  try {
    const input = { key: "fixture", title: "original", audio, chunkHashes, fingerprint }
    const saving = expect(projectClient.importRecording(input, 4, vi.fn(), signal)).resolves.toEqual(correct)
    void saving.catch(() => {})
    await vi.advanceTimersByTimeAsync(2000)
    await saving
    expect(progressKey).toHaveBeenCalledTimes(2)
    expect(partKey).toHaveBeenCalledTimes(2)
    expect(request).toHaveBeenCalledTimes(5)
  } finally {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})
