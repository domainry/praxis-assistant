import { createHash } from "node:crypto"
import { open, readFile } from "node:fs/promises"
import { basename, resolve } from "node:path"
import { setTimeout as wait } from "node:timers/promises"
import { fileURLToPath } from "node:url"

import { createPCMChunker, pcmBytesPerSample, pcmSampleRate } from "../frontend/src/lib/pcm-capture.ts"

const origin = "http://127.0.0.1:8080"
const projectRoot = fileURLToPath(new URL("../", import.meta.url))
const credentialFile = resolve(projectRoot, process.env.INITIAL_TENANT_CREDENTIAL_FILE?.trim() || "data/postgres/initial-tenant-credential.json")
const captureUUID = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i
const captureRetryDelays = [250, 1000]
const temporaryStatuses = new Set([408, 500, 502, 503, 504])

class RecorderRequestError extends Error {
  constructor(message, retryable = false) {
    super(message)
    this.retryable = retryable
  }
}

async function request(path, { method = "GET", headers, body, timeout = 30_000 } = {}) {
  let response
  try {
    response = await fetch(new URL(path, origin), {
      method, headers, body, redirect: "error", signal: AbortSignal.timeout(timeout),
    })
  } catch {
    throw new RecorderRequestError(`${method} ${path} 未收到服务端响应。`, true)
  }
  const result = await response.json().catch(() => null)
  if (!response.ok) {
    const code = typeof result?.code === "string" ? ` ${result.code}` : ""
    throw new RecorderRequestError(`${method} ${path} 返回 ${response.status}${code}`, temporaryStatuses.has(response.status))
  }
  if (!result) throw new RecorderRequestError(`${method} ${path} 未收到完整回执。`, true)
  return result
}

async function requestCapture(path, options) {
  // The server keys chunk receipts by sequence and submission receipts by capture ID.
  for (let attempt = 0; ; attempt++) {
    try {
      return await request(path, options)
    } catch (error) {
      if (!(error instanceof RecorderRequestError) || !error.retryable || attempt === captureRetryDelays.length) throw error
      await wait(captureRetryDelays[attempt])
    }
  }
}

async function authenticate() {
  let credentials
  try {
    credentials = JSON.parse(await readFile(credentialFile, "utf8"))
  } catch {
    throw new Error(`无法读取初始化凭据文件 ${credentialFile}。请核对 INITIAL_TENANT_CREDENTIAL_FILE。`)
  }
  if (typeof credentials?.login_id !== "string" || !credentials.login_id.trim()
    || typeof credentials.initial_password !== "string" || !credentials.initial_password) {
    throw new Error("初始化凭据缺少账号或密码。")
  }
  const session = await request("/api/auth/login", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Domainry-Product-Surface": "business_workspace" },
    body: JSON.stringify({ login: credentials.login_id, password: credentials.initial_password }),
  })
  if (!session.access_token || !session.tenant_id) throw new Error("本地 Runtime 未返回可用会话。")
  if (credentials.tenant_id && credentials.tenant_id !== session.tenant_id) {
    throw new Error("初始化凭据中的租户与本地 Runtime 登录租户不一致。")
  }
  if (session.must_change_password) throw new Error("请先在 Recorder 工作台更新初始密码，再使用当前凭据运行模拟器。")
  return { Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": session.tenant_id }
}

async function replay(source, captureID, title) {
  const file = await open(source, "r")
  try {
    const info = await file.stat()
    if (!info.isFile() || !info.size || info.size % pcmBytesPerSample !== 0) {
      throw new Error("请选择包含完整样本的非空 PCM S16LE 文件。")
    }
    const auth = await authenticate()
    const { capture_seconds: limit } = await request("/api/recordings/limits", { headers: auth })
    const expectedSamples = info.size / pcmBytesPerSample
    if (!Number.isSafeInteger(limit) || limit < 1 || expectedSamples > limit * pcmSampleRate) {
      throw new Error("PCM 音频超过 Runtime 的采集时长上限。")
    }

    const path = `/api/recording-captures/${captureID}`
    const chunker = createPCMChunker()
    const ready = []
    function enqueue(block) {
      ready.push(block)
      return true
    }
    async function sendReady() {
      for (const block of ready) {
        const body = Buffer.from(await block.audio.arrayBuffer())
        const sha = createHash("sha256").update(body).digest("hex")
        const receipt = await requestCapture(`${path}/chunks/${block.sequence}`, {
          method: "PUT", body,
          headers: {
            ...auth, "Content-Type": "application/octet-stream",
            "X-Audio-Sample-Offset": String(block.offset),
            "X-Audio-Sample-Count": String(block.samples),
            "X-Audio-SHA256": sha,
          },
        })
        if (receipt.sequence !== block.sequence || receipt.offset !== block.offset ||
            receipt.samples !== block.samples || receipt.sha256 !== sha) {
          throw new Error("服务端分段回执与 PCM 文件不一致。")
        }
      }
      ready.length = 0
    }
    for await (const bytes of file.createReadStream({ highWaterMark: 64 * 1024, autoClose: false })) {
      chunker.ingest(bytes, enqueue)
      await sendReady()
    }
    const finalInfo = await file.stat()
    if (chunker.samples !== expectedSamples || finalInfo.size !== info.size || finalInfo.mtimeMs !== info.mtimeMs) {
      throw new Error("读取期间 PCM 文件发生变化，录音未提交。")
    }
    chunker.finish(enqueue)
    await sendReady()
    const row = await requestCapture(path + "/complete", {
      method: "POST", timeout: 120_000,
      headers: { ...auth, "Content-Type": "application/json" },
      body: JSON.stringify({ title, blocks: chunker.blocks, samples: chunker.samples, timeline: { gaps: [] } }),
    })
    if (typeof row.id !== "string" || !/^rec_[0-9a-f]{32}$/.test(row.id) ||
        row.capture_id !== captureID || row.samples !== chunker.samples || row.source !== "microphone" ||
        row.duration_ms !== Math.ceil(chunker.samples * 1000 / pcmSampleRate)) {
      throw new Error("Runtime 返回的保存回执与当前录音会话不一致。")
    }
    console.log(JSON.stringify({ recording_id: row.id, capture_id: captureID, blocks: chunker.blocks, samples: chunker.samples }))
  } finally {
    await file.close()
  }
}

const args = process.argv.slice(2)
const [source, captureID, label] = args
const title = (label ?? (source ? basename(source) : "")).trim()
if (args.length > 3 || !source || !captureID || !captureUUID.test(captureID) ||
    !title || Array.from(title).length > 160 || /\p{Cc}/u.test(title)) {
  console.error("用法 node scripts/replay-pcm-capture.mjs <录音.s16le> <会话UUID> [录音标题]")
  process.exitCode = 2
} else {
  try {
    await replay(source, captureID, title)
  } catch (error) {
    console.error(error.message)
    process.exitCode = 1
  }
}
