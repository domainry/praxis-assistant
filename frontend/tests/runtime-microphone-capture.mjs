import { signInEnterprise } from "./enterprise-sso.mjs"
import assert from "node:assert/strict"
import { execFile } from "node:child_process"
import { createHash, randomUUID } from "node:crypto"
import { createReadStream } from "node:fs"
import { readFile, realpath, writeFile } from "node:fs/promises"
import { setTimeout as wait } from "node:timers/promises"
import { fileURLToPath } from "node:url"
import { promisify } from "node:util"

import { chromium } from "playwright-core"
import { observePreview } from "./capture-preview-evidence.mjs"
import { observeCaptureStreams, interruptCaptureStreams } from "./capture-stream-evidence.mjs"
import { longestContinuousSamples } from "./capture-continuity.mjs"
import { matchClamshellGap } from "./macos-sleep-evidence.mjs"

const [mode, credentialPath, reportPath, fixturePath, requestedSeconds = "65", referencePath] = process.argv.slice(2)
const testStream = mode === "stream"
const testPreview = mode === "preview"
const useFile = mode === "file" || testStream || testPreview
assert.ok(["synthetic", "file", "stream", "preview", "long", "sleep", "disconnect"].includes(mode) && credentialPath && reportPath && (!useFile || fixturePath),
  "用法 node frontend/tests/runtime-microphone-capture.mjs <synthetic|file|stream|preview|long|sleep|disconnect> <账号文件> <报告文件> [WAV 文件 [录制秒数 [公开参考清单]]]")
const synthetic = mode === "synthetic" || useFile
const verifySleep = mode === "sleep"
const verifyDisconnect = mode === "disconnect"
assert.ok(synthetic || process.platform === "darwin", "真机验收需要 macOS 上的 Chrome。")
const credential = JSON.parse(await readFile(credentialPath, "utf8"))
const origin = "http://127.0.0.1:8080"
const sampleRate = 16_000
const sampleBytes = 2
const blockSamples = 30 * sampleRate
const surface = { "X-Domainry-Product-Surface": "business_workspace" }
const report = { mode, synthetic, platform: process.platform, measurements: [] }
const receipts = new Map()
const replayedBlocks = []
const captureSeconds = useFile ? Number(requestedSeconds) : 0
const fixture = useFile ? await realpath(fixturePath) : undefined
if (fixture) {
  if (testPreview) assert.ok(captureSeconds >= 80, "预览验收至少需要 80 秒，以便处理两个完整分段。")
  if (testStream) assert.ok(captureSeconds >= 63, "断线和回执丢失验收至少需要录制 63 秒。")
  assert.ok(Number.isInteger(captureSeconds) && captureSeconds >= 35 && captureSeconds <= 3600,
    "文件模拟录制时长需为 35 到 3600 秒之间的整数。")
  const { stdout } = await promisify(execFile)("ffprobe", ["-v", "error", "-of", "json", "-show_format", "-show_streams", fixture], { timeout: 20_000 })
  const { format, streams: [stream, ...others] } = JSON.parse(stdout)
  assert.ok(format.format_name === "wav" && stream?.codec_name === "pcm_s16le" && !others.length && stream.channels === 1 &&
    Number(stream.sample_rate) === sampleRate && Number(stream.duration) >= captureSeconds + 3,
  "文件模拟需要 16 kHz 单声道 PCM S16LE WAV，音频比录制时长至少长 3 秒。")
  const hash = createHash("sha256")
  for await (const bytes of createReadStream(fixture)) hash.update(bytes)
  report.fixture = { sha256: hash.digest("hex"), sampleRate, sourceSeconds: Number(stream.duration), captureSeconds }
  if (referencePath) {
    const { cases } = JSON.parse(await readFile(referencePath, "utf8"))
    assert.ok(Array.isArray(cases) && cases.some((entry) => entry?.source_sha256 === report.fixture.sha256),
      "公开参考清单中找不到该 WAV 的指纹。")
  }
}
const deviceGuidance = {
  long: "请在工作台确认已取得参与者同意后开录，持续采集至少 30 分钟，再点停止并保存。",
  sleep: "请在工作台开录。合盖休眠后重新打开 MacBook，恢复采集至少 5 秒，再点停止并保存。",
  disconnect: "请选用可拔插的麦克风并开录。采集后拔掉麦克风，观察页面结束录音并保存。",
}

function button(page, name) { return page.getByRole("button", { name, exact: true }) }

async function until(read, ready, timeout, label) {
  const deadline = Date.now() + timeout
  do {
    const result = await read()
    if (ready(result)) return result
    await wait(350)
  } while (Date.now() < deadline)
  throw new Error(`等待${label}超时。`)
}

async function signIn(page) {
  await page.goto(origin + "/#overview")
  const session = await signInEnterprise(page, credential)
  await button(page, "新建录音").waitFor()
  return session
}

async function observeWorklet(context) {
  await context.addInitScript(({ collectSleepEvidence, collectDeviceEnding }) => {
    const nativeWorklet = window.AudioWorkletNode
    const evidence = { nodes: [], resources: [], samples: 0, batches: 0, completeFrames: 0, tailBatches: 0,
      replayedSamples: 0, malformedBatches: 0, legacyCalls: 0, microphoneRequests: 0 }
    window.recorderWorkletEvidence = evidence
    const sleepEvidence = collectSleepEvidence ? { gaps: [], endedAtMS: 0 } : undefined
    if (sleepEvidence) window.recorderSleepEvidence = sleepEvidence
    const getUserMedia = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
    navigator.mediaDevices.getUserMedia = (...args) => {
      evidence.microphoneRequests++
      const pending = getUserMedia(...args)
      if (!collectDeviceEnding) return pending
      return pending.then((stream) => {
        const track = stream.getAudioTracks()[0]
        track?.addEventListener("ended", (event) => {
          if (event.isTrusted && track.readyState === "ended") window.recorderDeviceEndedAtMS = Date.now()
        }, { once: true })
        return stream
      })
    }
    AudioContext.prototype.createScriptProcessor = () => {
      evidence.legacyCalls++
      throw new Error("ScriptProcessor is not a Recorder capture path")
    }
    const workletProperty = Object.getOwnPropertyDescriptor(BaseAudioContext.prototype, "audioWorklet")
    const instrumented = new WeakSet()
    Object.defineProperty(BaseAudioContext.prototype, "audioWorklet", {
      ...workletProperty,
      get() {
        const worklet = workletProperty.get.call(this)
        if (!instrumented.has(worklet)) {
          instrumented.add(worklet)
          const addModule = worklet.addModule.bind(worklet)
          worklet.addModule = async (url, options) => {
            await addModule(url, options)
            evidence.resources.push(new URL(url, location.href).href)
          }
        }
        return worklet
      },
    })
    const instrumentedNode = new Proxy(nativeWorklet, {
      construct(target, args, newTarget) {
        const node = Reflect.construct(target, args, newTarget)
        evidence.nodes.push({ name: args[1], inputSampleRate: args[0].sampleRate, channels: node.channelCount,
          channelCountMode: node.channelCountMode })
        node.port.addEventListener("message", ({ data }) => {
          if (sleepEvidence && data.type === "gap") sleepEvidence.gaps.push({ ...data.gap, observedAtMS: Date.now() })
          if (sleepEvidence && data.type === "end") sleepEvidence.endedAtMS = Date.now()
          if (data.type !== "samples") return
          const { frames, tail, offset } = data
          if (!(frames instanceof Uint8Array) || !(tail instanceof Uint8Array) ||
            !Number.isSafeInteger(offset) || offset < 0 || offset > evidence.samples ||
            frames.byteLength % 640 !== 0 || tail.byteLength % 2 !== 0 || tail.byteLength >= 640 ||
            frames.buffer !== tail.buffer || tail.byteOffset !== frames.byteOffset + frames.byteLength) {
            evidence.malformedBatches++
            return
          }
          const length = (frames.byteLength + tail.byteLength) / 2
          evidence.batches++
          evidence.completeFrames += frames.byteLength / 640
          if (tail.byteLength) evidence.tailBatches++
          evidence.replayedSamples += Math.min(length, evidence.samples - offset)
          evidence.samples = Math.max(evidence.samples, offset + length)
        })
        return node
      },
    })
    window.AudioWorkletNode = instrumentedNode
    window.recorderRestoreWorklet = () => { window.AudioWorkletNode = instrumentedNode }
  }, { collectSleepEvidence: verifySleep, collectDeviceEnding: verifyDisconnect })
}

async function checkpointSyntheticFrame(page) {
  return until(() => page.evaluate(() => {
    const visibility = Object.getOwnPropertyDescriptor(document, "visibilityState")
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" })
    try {
      document.dispatchEvent(new Event("visibilitychange"))
    } finally {
      if (visibility) Object.defineProperty(document, "visibilityState", visibility)
      else delete document.visibilityState
    }
    return window.recorderWorkletEvidence
  }), row => row.tailBatches > 0 && row.replayedSamples > 0, 5000, "中间暂存的 PCM 尾帧及其后续补齐")
}

async function verifyMissingWorklet(page) {
  await page.evaluate(() => { window.AudioWorkletNode = undefined })
  try {
    await button(page, "开始录音").click()
    await page.getByText("录音需要支持麦克风的浏览器，并通过 localhost 或 HTTPS 访问。", { exact: true }).waitFor()
    const observed = await page.evaluate(() => window.recorderWorkletEvidence)
    assert.equal(observed.microphoneRequests, 0, "缺少 AudioWorklet 时不应请求麦克风权限。")
    assert.equal(observed.legacyCalls, 0)
  } finally {
    await page.evaluate(() => window.recorderRestoreWorklet())
  }
}

async function measure(page, cdp, owner, elapsed) {
  const [local, heap] = await Promise.all([
    page.evaluate(async (ownerKey) => {
      const database = await new Promise((resolve, reject) => {
        const open = indexedDB.open("verdent-recorder", 1)
        open.onsuccess = () => resolve(open.result)
        open.onerror = () => reject(open.error)
      })
      try {
        const rows = await new Promise((resolve, reject) => {
          const query = database.transaction("drafts").objectStore("drafts").index("owner").getAll(ownerKey)
          query.onsuccess = () => resolve(query.result)
          query.onerror = () => reject(query.error)
        })
        if (rows.length > 1) throw new Error("验收需要一个录音草稿。")
        const draft = rows[0]
        const storage = await navigator.storage.estimate()
        const durableSamples = (draft?.samples ?? 0) + (draft?.tail?.size ?? 0) / 2
        const uploadedSamples = draft?.uploadedSamples ?? 0
        return { durableSamples, uploadedSamples, online: navigator.onLine,
          state: document.querySelector(".capture-state")?.textContent.trim(),
          storageUsageBytes: storage.usage ?? null, storageQuotaBytes: storage.quota ?? null }
      } finally {
        database.close()
      }
    }, owner),
    cdp.send("Runtime.getHeapUsage"),
  ])
  assert.ok(local.durableSamples >= local.uploadedSamples, "草稿时长少于服务器已确认的时长。")
  const item = { elapsedMs: elapsed, ...local, pendingPCMBytes: (local.durableSamples - local.uploadedSamples) * sampleBytes,
    jsHeapBytes: heap.usedSize, backingStorageBytes: heap.backingStorageSize ?? null }
  report.measurements.push(item)
  return item
}

async function request(path, headers, options = {}) {
  return fetch(origin + path, { ...options, headers: { ...headers, ...options.headers },
    redirect: "error", signal: AbortSignal.timeout(20_000) })
}

async function verifyWAV(path, auth, submission, chunks) {
  const wavLength = 44 + submission.samples * sampleBytes
  async function range(start, end) {
    const response = await request(path, auth, { headers: { Range: `bytes=${start}-${end}` } })
    assert.equal(response.status, 206, "回放接口未返回预期的字节范围。")
    assert.equal(response.headers.get("content-range"), `bytes ${start}-${end}/${wavLength}`)
    return Buffer.from(await response.arrayBuffer())
  }
  const header = await range(0, 43)
  assert.equal(header.toString("ascii", 0, 4), "RIFF")
  assert.equal(header.toString("ascii", 8, 12), "WAVE")
  assert.equal(header.toString("ascii", 36, 40), "data")
  assert.deepEqual([header.readUInt16LE(20), header.readUInt16LE(22), header.readUInt32LE(24), header.readUInt16LE(34)], [1, 1, sampleRate, 16])
  assert.equal(header.readUInt32LE(40), submission.samples * sampleBytes)
  let offset = 0
  let nonSilentChunks = 0
  for (let sequence = 0; sequence < submission.blocks; sequence++) {
    const chunk = chunks.get(sequence)
    assert.ok(chunk && chunk.sequence === sequence && chunk.offset === offset && chunk.samples > 0,
      "浏览器收到的分段回执不连续。")
    const start = 44 + offset * sampleBytes
    const end = start + chunk.samples * sampleBytes - 1
    const pcm = await range(start, end)
    assert.equal(pcm.length, chunk.samples * sampleBytes)
    assert.equal(createHash("sha256").update(pcm).digest("hex"), chunk.sha256, "WAV 与浏览器分段回执的校验和不同。")
    if (useFile && pcm.some((byte, index) => index % sampleBytes === 1 && byte > 1 && byte < 254)) nonSilentChunks++
    offset += chunk.samples
  }
  assert.equal(offset, submission.samples)
  if (useFile) {
    assert.ok(nonSilentChunks > 0, "浏览器保存的文件音频电平过低。")
    report.fixture.nonSilentChunks = nonSilentChunks
  }
}

async function verifyPlayback(page) {
  const audio = page.getByRole("region", { name: "录音回放", exact: true }).locator("audio")
  await audio.waitFor({ state: "attached" })
  await page.waitForFunction(() => document.querySelector("audio")?.readyState >= 1)
  const position = await audio.evaluate((element) => {
    element.currentTime = Math.max(0, element.duration - 3)
    return element.currentTime
  })
  await page.waitForFunction((position) => [...document.querySelectorAll("audio")]
    .some((element) => !element.seeking && element.readyState > 1 && Math.abs(element.currentTime - position) < .15), position)
  return position
}

async function verifyScenario(page, submission) {
  if (synthetic) {
    assert.ok(submission.samples >= (useFile ? captureSeconds * sampleRate : blockSamples))
    assert.deepEqual(submission.timeline.gaps, [])
    if (useFile) {
      assert.ok(submission.samples <= Math.floor(report.fixture.sourceSeconds * sampleRate), "采集样本多于模拟输入文件的长度。")
    }
  } else if (mode === "long") {
    assert.ok(longestContinuousSamples(submission.samples, submission.timeline.gaps) >= 30 * 60 * sampleRate,
      "真机长录音需要一段连续 30 分钟的有效采集。")
  } else if (verifyDisconnect) {
    assert.equal(submission.timeline.end_reason, "device_ended", "录音未保留设备断开结束原因。")
    const endedAtMS = await page.evaluate(() => window.recorderDeviceEndedAtMS)
    assert.ok(Number.isSafeInteger(endedAtMS) && endedAtMS >= submission.recorded_at,
      "没有观测到本次采集音轨的原生结束事件。")
    report.deviceEndedAtMS = endedAtMS
  } else {
    const worklet = await page.evaluate(() => window.recorderSleepEvidence)
    const { stdout } = await promisify(execFile)("/usr/bin/pmset", ["-g", "log"], {
      timeout: 20_000, maxBuffer: 32 * 1024 * 1024,
    })
    report.clamshellSleep = matchClamshellGap(stdout, submission, worklet, sampleRate)
    assert.ok(report.clamshellSleep, "需要同一次录音内的 macOS 合盖休眠、完全唤醒和对应的断采记录，恢复后需采集至少 5 秒。")
  }
}

async function removeSyntheticRecording(path, auth) {
  const deletion = await request(path, auth, { method: "DELETE", headers: {
    "Content-Type": "application/json", "Idempotency-Key": randomUUID(),
  }, body: JSON.stringify({ confirm: true }) })
  assert.ok([200, 202].includes(deletion.status), "合成录音清理未受理。")
  await until(async () => (await request(path + "/deletion", auth)).json(),
    (row) => row.status === "complete", 185_000, "合成录音清理")
}

const args = synthetic ? ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"] : []
if (fixture) args.push(`--use-file-for-fake-audio-capture=${fixture}%noloop`)
const browser = await chromium.launch({ channel: "chrome", headless: synthetic, args })
report.chromeVersion = browser.version()
const previewName = "预览验收" + randomUUID().slice(0, 8)
let context, page, recordingPath, auth
try {
  context = await browser.newContext({ viewport: { width: 1280, height: 840 }, permissions: synthetic ? ["microphone"] : [] })
  if (synthetic || verifySleep || verifyDisconnect) await observeWorklet(context)
  if (testStream) await interruptCaptureStreams(context)
  page = await context.newPage()
  const cdp = await context.newCDPSession(page)
  const streamEvidence = observeCaptureStreams(page, receipts)
  const preview = testPreview ? observePreview(page, reportPath) : undefined
  if (preview) report.preview = preview.metrics
  page.on("response", (response) => {
    if (!response.ok() || !response.url().startsWith(origin + "/api/recording-captures/") || response.request().method() !== "PUT") return
    const match = new URL(response.url()).pathname.match(/^\/api\/recording-captures\/([^/]+)\/chunks\/(\d+)$/)
    if (!match) return
    void response.json().then((chunk) => {
      const [, captureID, sequence] = match
      const chunks = receipts.get(captureID) ?? new Map()
      if (testStream) replayedBlocks.push(chunk)
      chunks.set(Number(sequence), chunk)
      receipts.set(captureID, chunks)
    }).catch(() => {})
  })
  const session = await signIn(page)
  const owner = JSON.stringify([session.tenant_id, session.user.user_id])
  const completed = page.waitForResponse(
    (response) => response.status() === 201 && response.url().startsWith(origin + "/api/recording-captures/")
      && response.url().endsWith("/complete") && response.request().method() === "POST",
    { timeout: synthetic ? 120_000 + captureSeconds * 1000 : 0 },
  )
  let saved = false
  void completed.then(() => { saved = true }).catch(() => {})
  if (synthetic) {
    await button(page, "新建录音").click()
    assert.equal(await page.getByLabel("我已告知参与者并取得同意").isChecked(), true)
    await verifyMissingWorklet(page)
    await preview?.enable()
    await button(page, "开始录音").click()
  } else {
    console.error(deviceGuidance[mode])
  }
  await Promise.race([button(page, "停止并保存").waitFor({ timeout: synthetic ? 15000 : 0 }), completed])
  const started = Date.now()
  const measureProgress = () => measure(page, cdp, owner, Date.now() - started)
  if (synthetic) {
    if (testStream) {
      await checkpointSyntheticFrame(page)
    } else {
      await context.setOffline(true)
      await preview?.offline()
      await checkpointSyntheticFrame(page)
      const offline = await until(measureProgress, (row) => row.durableSamples >= blockSamples, 45000, "第一个本机分段")
      assert.equal(offline.online, false)
      assert.equal(offline.uploadedSamples, 0)
      await context.setOffline(false)
      const caughtUp = await until(measureProgress, (row) => row.uploadedSamples >= blockSamples, 30000, "联网补传")
      assert.equal(caughtUp.online, true)
      report.reconnected = { pendingBeforeBytes: offline.pendingPCMBytes, uploadedAfterSamples: caughtUp.uploadedSamples }
    }
    if (useFile) {
      const captured = page.waitForFunction((target) => window.recorderWorkletEvidence.samples >= target,
        captureSeconds * sampleRate, { polling: 250, timeout: captureSeconds * 1000 + 20_000 })
      let reachedTarget = false
      void captured.then(() => { reachedTarget = true }).catch(() => {})
      while (!reachedTarget) {
        await measureProgress()
        await Promise.race([wait(15_000, undefined, { ref: false }), captured])
      }
    }
    await preview?.live()
    await button(page, "停止并保存").click()
  } else {
    const interval = mode === "long" ? 15_000 : 1500
    while (!saved) {
      await measureProgress()
      await Promise.race([wait(interval), completed])
    }
  }
  const response = await completed
  const savedAtMS = Date.now()
  const item = await response.json()
  const submission = response.request().postDataJSON()
  const captureID = new URL(response.url()).pathname.split("/")[3]
  recordingPath = `/api/recordings/${item.id}`
  const headers = await response.request().allHeaders()
  auth = { ...surface, Authorization: headers.authorization, "X-Tenant-ID": headers["x-tenant-id"] }
  assert.ok(report.measurements.length, "未采集到浏览器内存和草稿指标。")
  await verifyScenario(page, submission)
  if (synthetic) {
    const worklet = await page.evaluate(() => window.recorderWorkletEvidence)
    assert.equal(worklet.nodes.length, 1, "应只初始化一个原生录音 AudioWorklet。")
    assert.equal(worklet.nodes[0].name, "recorder-pcm")
    assert.equal(worklet.nodes[0].channels, 1)
    assert.equal(worklet.nodes[0].channelCountMode, "explicit")
    assert.equal(worklet.malformedBatches, 0)
    assert.ok(worklet.replayedSamples > 0)
    assert.equal(worklet.completeFrames, Math.floor(submission.samples / 320))
    assert.equal(worklet.legacyCalls, 0)
    assert.equal(worklet.microphoneRequests, 1)
    assert.ok(worklet.batches > 1)
    assert.equal(worklet.samples, submission.samples, "AudioWorklet 产出的样本数与保存请求不一致。")
    assert.equal(worklet.resources.length, 1, "应成功加载一个采集模块。")
    const resource = new URL(worklet.resources[0])
    assert.equal(resource.origin, origin)
    assert.match(resource.pathname, /^\/assets\/pcm-worklet-[A-Za-z0-9_-]+\.js$/, "采集模块应带发布资源指纹。")
    const source = await request(resource.pathname, {})
    assert.equal(source.status, 200)
    assert.match(await source.text(), /registerProcessor\(['"]recorder-pcm['"]/)
    report.audioWorklet = { ...worklet, missingSupportRejected: true, resources: [resource.pathname],
      frameDurationMs: 20, frameBytes: 640, finalTailSamples: submission.samples % 320 }
  }
  report.streams = streamEvidence()
  const chunks = await until(() => receipts.get(captureID), (value) => value?.size === submission.blocks, 10000, "所有分段回执")
  if (testStream) {
    const faults = await page.evaluate(() => window.captureStreamFaults)
    assert.deepEqual(faults, { disconnected: true, receiptLost: true })
    assert.deepEqual(replayedBlocks.map(b => b.sequence), [0, 1])
    assert.deepEqual(replayedBlocks[1], streamEvidence.receipt(1))
    assert.deepEqual(report.streams.map(s => s.block), Array.from({ length: submission.blocks }, (_, i) => i))
    assert.equal(report.streams[0].frames, 25)
    assert.equal(report.streams[0].saved, false)
    assert.ok(report.streams.slice(1).every(s => s.saved))
    report.streamRecovery = { ...faults, httpBlocks: replayedBlocks.map(b => b.sequence), identicalReceipt: true }
  }
  await verifyWAV(recordingPath + "/audio", auth, submission, chunks)
  const timeline = await request(recordingPath + "/capture-timeline", auth)
  assert.equal(timeline.status, 200)
  assert.deepEqual(await timeline.json(), submission.timeline)
  const seekSeconds = await verifyPlayback(page)
  await preview?.processing()
  report.recording = { durationMs: item.duration_ms, samples: submission.samples, blocks: submission.blocks,
    longestContinuousSamples: longestContinuousSamples(submission.samples, submission.timeline.gaps),
    timeline: submission.timeline, seekSeconds, verifiedWAVBytes: 44 + submission.samples * sampleBytes }
  report.peakJSHeapBytes = Math.max(...report.measurements.map((row) => row.jsHeapBytes))
  report.peakPendingPCMBytes = Math.max(...report.measurements.map((row) => row.pendingPCMBytes))
  if (synthetic) {
    const finished = await until(async () => (await request(recordingPath + "/transcript", auth)).json(),
      (row) => ["succeeded", "failed"].includes(row.status), useFile ? 1_200_000 : 140_000, "录音分析")
    if (useFile) {
      assert.equal(finished.status, "succeeded", "文件录音未完成实际语音转录。")
      assert.ok(finished.items.some((row) => row.text.trim()), "文件录音没有产生转录正文。")
      report.transcript = { status: finished.status, firstPageItems: finished.items.length,
        saveToAnalysisObservedMS: Date.now() - savedAtMS }
      await preview?.final(finished, previewName, async () => (await request(recordingPath + "/transcript",auth)).json())
      if (referencePath) {
        const python = fileURLToPath(new URL("../../inference/.venv/bin/python", import.meta.url))
        const scorer = fileURLToPath(new URL("../../inference/evaluate_capture_reference.py", import.meta.url))
        const { stdout } = await promisify(execFile)(python, [scorer, fixture, referencePath, item.id,
          session.tenant_id, session.user.user_id, String(submission.samples)], { timeout: 60_000 }).catch((cause) => {
          throw new Error(cause.stderr?.trim() || "公开录音评分未能完成。")
        })
        report.public_reference_scoring = JSON.parse(stdout)
        await writeFile(reportPath, JSON.stringify(report, null, 2) + "\n", { mode: 0o600 })
      }
    }
  }
  report.passed = true
} catch (error) {
  report.passed = false
  report.failure = String(error.message).split("\n", 1)[0].replaceAll(credential.initial_password, "[凭据]")
  console.error(report.failure)
  if (testPreview) console.error(error.stack?.split("\n").filter(line => line.includes(".mjs:")).slice(0,3).join("\n"))
  if (!synthetic && page && !page.isClosed()) {
    console.error("请在工作台确认录音已保存后关闭验收窗口。")
    await page.waitForEvent("close", { timeout: 0 })
  }
} finally {
  try {
    if (synthetic && recordingPath) {
      try {
        if (testPreview) {
          const transcript = await (await request(recordingPath + "/transcript",auth)).json()
          const contact = transcript.items?.find(row => row.contact_name === previewName)?.contact_id
          if (contact) {
            await removeSyntheticRecording("/api/contacts/" + encodeURIComponent(contact), auth)
            report.preview.contactRemoved = true
          }
        }
      } finally { await removeSyntheticRecording(recordingPath, auth) }
      report.fixture_cleanup_complete = true
    }
  } catch (error) {
    report.passed = false
    report.cleanupFailure = String(error.message).split("\n", 1)[0]
    console.error(report.cleanupFailure)
  } finally {
    await browser.close()
    await writeFile(reportPath, JSON.stringify(report, null, 2) + "\n", { mode: 0o600 })
  }
}
console.log(`采集验收报告 ${reportPath}`)
process.exitCode = report.passed ? 0 : 1
