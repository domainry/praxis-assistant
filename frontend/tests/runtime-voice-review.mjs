import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { createHash, randomUUID } from "node:crypto"
import { mkdtemp, readFile, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { setTimeout as delay } from "node:timers/promises"
import { chromium } from "playwright-core"
import { signInEnterprise } from "./enterprise-sso.mjs"

const origin = process.env.DOMAINRY_RUNTIME_ORIGIN?.replace(/\/$/, "")
const credentialPath = process.env.DOMAINRY_RUNTIME_CREDENTIAL
assert.ok(origin && credentialPath, "Use a local Enterprise test account with an empty contact list")
assert.equal(new URL(origin).hostname, "127.0.0.1")
const credential = JSON.parse(await readFile(credentialPath, "utf8"))
const tag = randomUUID().slice(0, 8)
const known = "合成样本甲 " + tag
const newcomer = "合成样本乙 " + tag
const fixtures = new Set()
const button = (scope, name) => scope.getByRole("button", { name, exact: true })

// No microphone or participant data. Separate turns force the chosen utterance
// to differ from the row where the first suggestion appears.
async function speech() {
  const dir = await mkdtemp(join(tmpdir(), "recorder-synthetic-"))
  const aiff = join(dir, "speech.aiff")
  const wav = join(dir, "speech.wav")
  function speak(voice, sentence) {
    execFileSync("say", ["-v", voice + " (Chinese (China mainland))", "-r", "180", "-o", aiff, sentence])
    return execFileSync("ffmpeg", ["-nostdin", "-v", "error", "-i", aiff, "-ar", "16000", "-ac", "1", "-f", "s16le", "pipe:1"])
  }
  async function sample(voice, text, withGreeting = false) {
    const parts = withGreeting ? [speak(voice, "大家好今天下午我们开个短会。"), Buffer.alloc(38_400)] : []
    const pcm = Buffer.concat([...parts, speak(voice, text)])
    execFileSync("ffmpeg", ["-nostdin", "-y", "-v", "error", "-f", "s16le", "-ar", "16000", "-ac", "1",
      "-i", "pipe:0", "-bitexact", wav], { input: pcm })
    const audio = await readFile(wav)
    assert.ok(audio.length <= 2 ** 20 && audio.subarray(44).equals(pcm))
    return audio
  }
  try {
    return {
      anchor: await sample("Tingting", "请大家今天下午两点准时到会议室讨论下一步的工作安排。"),
      same: await sample("Tingting", "明天上午我们先把会议记录整理好再决定下周的工作计划。", true),
      other: await sample("Eddy", "接下来我们一起讨论一下这个月的工作计划和人员安排。", true),
      next: await sample("Eddy", "周五上午我会把所有的会议资料发给大家请注意查收。"),
    }
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
}

const audio = await speech()
const browser = await chromium.launch(process.env.DOMAINRY_BROWSER_EXECUTABLE
  ? { executablePath: process.env.DOMAINRY_BROWSER_EXECUTABLE } : { channel: "chrome" })
const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
page.setDefaultTimeout(15_000)
let session

async function api(path, { method = "GET", data, headers, status = 200, binary = false } = {}) {
  const res = await page.request.fetch(origin + path, { method, data, timeout: 20_000, headers: {
    Authorization: "Bearer " + session.access_token, "X-Tenant-ID": session.tenant_id,
    "X-Domainry-Product-Surface": "business_workspace", "Idempotency-Key": randomUUID(), ...headers,
  } })
  assert.equal(res.status(), status, method + " " + path)
  return binary ? res.body() : res.json()
}

async function until(read, ready, label) {
  const deadline = performance.now() + 120_000
  do {
    const value = await read()
    if (ready(value)) return value
    await delay(400)
  } while (performance.now() < deadline)
  throw new Error("Timed out waiting for " + label)
}

async function upload(key) {
  const title = "合成语音验收 " + key + " " + tag
  const data = audio[key]
  const endpoint = "/api/recording-uploads/" + randomUUID()
  await api(endpoint + "/chunks/0", { method: "PUT", data, headers: {
    "Content-Type": "application/octet-stream", "X-Audio-File-Bytes": String(data.length),
    "X-Audio-SHA256": createHash("sha256").update(data).digest("hex"),
  } })
  const { id } = await api(endpoint + "/complete", { method: "POST", data: { title, file_bytes: data.length }, status: 201 })
  const route = "/api/recordings/" + id
  fixtures.add(route)
  const transcript = await until(() => api(route + "/transcript"), (r) => r.status === "failed" ||
    (r.status === "succeeded" && r.items.every((item) => item.voice_match?.status !== "queued")), key)
  assert.equal(transcript.status, "succeeded")
  assert.ok(transcript.items.length && transcript.items.every((item) => !item.contact_id))
  return { id, title, route, items: transcript.items, key }
}

async function registered(recording, contact) {
  const entry = await until(async () => (await api("/api/contacts/" + contact + "/voiceprints")).items
    .find((row) => row.recording_id === recording.id && row.status !== "queued"), Boolean, "automatic enrollment")
  assert.equal(entry.status, "registered", entry.failure_code)
  const played = await api("/api/voiceprints/" + entry.id + "/audio", { binary: true })
  const pcm = audio[recording.key].subarray(44 + entry.start_ms * 32, 44 + entry.end_ms * 32)
  assert.ok(pcm.length && played.subarray(44).equals(pcm))
  return entry
}

async function inspect(recording, sample, conflict) {
  const first = recording.items[0]
  const match = first.voice_match
  assert.equal(match.status, "reference")
  assert.equal(match.enrollment_id, sample.id)
  assert.equal(match.failure_code === "recorder.voice_reference_conflict", conflict)
  const probe = recording.items.find((row) => row.id === match.probe.segment_id)
  assert.ok(probe && probe.id !== first.id && probe.speaker_local_id === first.speaker_local_id)
  if (conflict) {
    const error = await api(recording.route + "/speaker-label", { method: "PUT", status: 409, data: {
      segment_id: probe.id, expected_speaker: probe.speaker_local_id, expected_revision: probe.assignment_revision,
      candidate_id: match.id, candidate_updated_at: match.updated_at,
    } })
    assert.equal(error.code, "recorder.voice_match_stale")
    assert.ok((await api(recording.route + "/transcript")).items.every((item) => !item.contact_id))
  }

  await page.reload()
  await button(page, "打开回放：" + recording.title).click()
  await button(page, conflict ? "查看对照样本" : "查看声纹参考").click()
  await button(page, "定位比对发言").click()
  const here = page.locator('.transcript-segments > li[aria-current="location"]')
  await button(here, "回听匹配样本").click()
  assert.equal(await page.locator(".voice-match-suggestion").count(), 1)
  const duration = await here.locator("audio").evaluate(async (player) => {
    await player.play()
    player.pause()
    return player.duration
  })
  assert.ok(Math.abs(duration * 1000 - (sample.end_ms - sample.start_ms)) < 10)
  await button(here, "打开匹配样本的来源录音").click()
  await button(page, "返回待确认发言").click()
  await button(here, "回听匹配样本").waitFor()
  assert.equal(await button(here, "确认是" + known).count(), conflict ? 0 : 1)
  if (conflict) await here.getByText(/原音复核有分歧/).waitFor()
  assert.ok(await here.evaluate((element) => element === document.activeElement))
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth === document.documentElement.clientWidth))

  if (conflict) {
    await here.getByRole("button", { name: /^标注/ }).click()
    const form = here.getByRole("form", { name: "标注说话人" })
    await form.getByLabel("新联系人姓名").fill(newcomer)
    await form.getByRole("checkbox", { name: "我已取得此人的声纹登记授权" }).check()
  }
  const [saved] = await Promise.all([
    page.waitForResponse((r) => r.url() === origin + recording.route + "/speaker-label" && r.request().method() === "PUT"),
    button(here, conflict ? "保存标注" : "确认是" + known).click(),
  ])
  assert.equal(saved.status(), 200)
  const body = saved.request().postDataJSON()
  const rows = (await api(recording.route + "/transcript")).items
  const expected = conflict ? newcomer : known
  assert.equal(rows.length, recording.items.length)
  assert.ok(rows.every((row) => row.contact_name === expected))
  await page.locator(".transcript-speaker").getByText(expected, { exact: true }).first().waitFor()
  assert.equal(body.segment_id, probe.id)
  assert.equal(body.candidate_id, conflict ? undefined : match.id)
  assert.ok(!("start_ms" in body) && !("end_ms" in body))
  return registered(recording, rows[0].contact_id)
}

async function clean() {
  const errors = []
  for (const name of [known, newcomer]) {
    try {
      const contacts = await api("/api/contacts?page=1&q=" + encodeURIComponent(name))
      for (const row of contacts.items) if (row.name === name) fixtures.add("/api/contacts/" + row.id)
    } catch (error) { errors.push(error) }
  }
  for (const route of [...fixtures].reverse()) {
    try {
      await api(route, { method: "DELETE", data: { confirm: true } })
      await until(() => api(route + "/deletion"), (d) => d.status === "complete", route)
    } catch (error) { errors.push(error) }
  }
  if (errors.length) throw new AggregateError(errors, "Fixture cleanup failed")
}

const results = {}
try {
  await page.goto(origin)
  session = await signInEnterprise(page, credential)
  assert.equal(session.tenant_id, credential.tenant_id)
  assert.equal((await api("/api/contacts?page=1")).items.length, 0, "Use an empty test directory")
  const anchor = await upload("anchor")
  const first = anchor.items[0]
  await api(anchor.route + "/speaker-label", { method: "PUT", data: {
    segment_id: first.id, expected_speaker: first.speaker_local_id, expected_revision: first.assignment_revision,
    contact_name: known, grant_voiceprint: true,
  } })
  const contact = (await api(anchor.route + "/transcript")).items[0].contact_id
  const sample = await registered(anchor, contact)
  // Both comparisons must use the same single enrollment.
  const other = await upload("other")
  const same = await upload("same")
  const existing = await inspect(same, sample, false)
  const added = await inspect(other, sample, true)
  assert.equal(existing.contact_id, contact)
  assert.notEqual(added.contact_id, contact)
  const next = await upload("next")
  const suggestion = next.items[0].voice_match
  assert.equal(suggestion.status, "reference")
  assert.equal(suggestion.name, newcomer)
  assert.equal(suggestion.enrollment_id, added.id)
  assert.notEqual(suggestion.failure_code, "recorder.voice_reference_conflict")
  await page.reload()
  await button(page, "打开回放：" + next.title).click()
  await button(page, "查看声纹参考").click()
  await button(page, "确认是" + newcomer).waitFor()
  assert.equal(await button(page, "确认是" + known).count(), 0)
  results.automatic_intervals_ms = [sample, existing, added].map((row) => [row.start_ms, row.end_ms])
  results.newcomer_found_on_next_recording = true
  results.fixture_sha256 = Object.fromEntries(Object.entries(audio).map(([key, data]) =>
    [key, createHash("sha256").update(data).digest("hex")]))
} finally {
  try {
    if (session && fixtures.size) await clean()
    if (results.newcomer_found_on_next_recording) {
      await button(page, "导航").click()
      await button(page, "退出登录").click()
      await page.getByRole("heading", { name: "登录工作台" }).waitFor()
    }
  } finally {
    await browser.close()
  }
}
console.log(JSON.stringify({ ...results, removed: fixtures.size }))
