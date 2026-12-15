import { signInEnterprise } from "./enterprise-sso.mjs"
import assert from "node:assert/strict"
import { createHash, randomUUID } from "node:crypto"
import { readFile } from "node:fs/promises"
import { setTimeout as delay } from "node:timers/promises"

import { chromium } from "playwright-core"

const origin = process.env.DOMAINRY_RUNTIME_ORIGIN?.replace(/\/$/, "")
const credentialPath = process.env.DOMAINRY_RUNTIME_CREDENTIAL
const audioPath = process.env.RECORDER_CONTACT_TEST_AUDIO
assert.ok(origin && credentialPath && audioPath, "Runtime origin, credential and a synthetic speech WAV are required")
const credential = JSON.parse(await readFile(credentialPath, "utf8"))
const password = credential.must_change_password ? process.env.DOMAINRY_RUNTIME_NEW_PASSWORD : credential.initial_password
assert.ok(password, "The browser test needs the current Runtime password")
const audio = await readFile(audioPath)
assert.ok(audio.length > 44 && audio.length <= 2 ** 20, "The one-block WAV fixture must be at most 1 MiB")

const tag = randomUUID().slice(0, 8)
const name = `联系人同步验收 ${tag}`
const note = `联系人备注 ${tag}`
const memory = `人物记忆 ${tag}`
const executablePath = process.env.DOMAINRY_BROWSER_EXECUTABLE
const browser = await chromium.launch(executablePath ? { executablePath } : { channel: "chrome" })
const fixtures = []
let actor, session, pausedPage

function button(scope, name) {
  return scope.getByRole("button", { name, exact: true })
}

async function signIn(page) {
  await page.goto(origin)
  return signInEnterprise(page, credential)
}

async function api(path, { method = "GET", data, statuses = [200], headers = {} } = {}) {
  const response = await actor.request.fetch(origin + path, { method, data, timeout: 20_000, headers: {
    Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": session.tenant_id,
    "X-Domainry-Product-Surface": "business_workspace", "Idempotency-Key": randomUUID(), ...headers,
  } })
  assert.ok(statuses.includes(response.status()), `${method} ${path}: HTTP ${response.status()}`)
  return response.status() === 204 ? undefined : response.json()
}

async function until(read, ready, description, timeout = 120_000) {
  const deadline = performance.now() + timeout
  do {
    const value = await read()
    if (ready(value)) return value
    await delay(250)
  } while (performance.now() < deadline)
  throw new Error(`Timed out waiting for ${description}`)
}

async function uploadRecording(title) {
  const upload = `/api/recording-uploads/${randomUUID()}`
  await api(upload + "/chunks/0", { method: "PUT", data: audio, headers: {
    "Content-Type": "application/octet-stream", "X-Audio-File-Bytes": String(audio.length),
    "X-Audio-SHA256": createHash("sha256").update(audio).digest("hex"),
  } })
  const saved = await api(upload + "/complete", { method: "POST", data: { title, file_bytes: audio.length }, statuses: [201] })
  const route = `/api/recordings/${saved.id}`
  fixtures.push(route)
  const transcript = await until(() => api(route + "/transcript"), ({ status }) => ["succeeded", "failed"].includes(status), "fixture transcript")
  assert.equal(transcript.status, "succeeded")
  return { route, transcript }
}

async function openContact(page) {
  await page.evaluate(() => { location.hash = "contacts" })
  const panel = page.getByRole("region", { name: "联系人", exact: true })
  await button(panel, "选择联系人").click()
  const picker = page.getByRole("dialog", { name: "选择联系人" })
  await picker.getByRole("textbox", { name: "搜索选择联系人" }).fill(name)
  await button(picker, name).click()
  await panel.getByText(note, { exact: true }).waitFor()
  await panel.getByText(memory, { exact: true }).waitFor()
  return panel
}

async function expectPrivateDetailsHidden(panel) {
  await panel.getByText(note, { exact: true }).waitFor({ state: "hidden" })
  await panel.getByText(memory, { exact: true }).waitFor({ state: "hidden" })
  await button(panel, "编辑联系人").waitFor({ state: "hidden" })
}

async function discardFixture(path) {
  const receipt = await api(path + "/deletion", { statuses: [200, 404] })
  if (receipt.status === "complete") return
  if (receipt.status !== "deleting") await api(path, { method: "DELETE", data: { confirm: true } })
  await until(() => api(path + "/deletion"), (result) => result.status === "complete", "fixture cleanup")
}

async function pausePage(page) {
  const client = await page.context().newCDPSession(page)
  const timer = new AbortController()
  try {
    await client.send("Debugger.enable")
    const paused = new Promise((resolve) => client.once("Debugger.paused", resolve))
    // The observer's polling timer gives the debugger a task to pause.
    const waiting = Promise.race([
      paused,
      delay(10_000, undefined, { signal: timer.signal }).then(() => { throw new Error("Timed out pausing the second contact observer") }),
    ])
    await Promise.all([client.send("Debugger.pause"), waiting])
  } catch (error) {
    await client.detach()
    throw error
  } finally {
    timer.abort()
  }
  return async () => {
    try {
      await client.send("Debugger.resume")
    } finally {
      await client.detach()
    }
  }
}

try {
  const viewport = { width: 1280, height: 840 }
  actor = await browser.newPage({ viewport })
  session = await signIn(actor)

  const { route: recording, transcript } = await uploadRecording(`跨页删除验收 ${tag}`)
  const utterances = transcript.items.filter((item) => item.speaker_local_id)
    .sort((a, b) => (b.end_ms - b.start_ms) - (a.end_ms - a.start_ms))
  const speech = utterances[0]
  assert.ok(speech, "Synthetic WAV must produce recognized speech")
  const otherSpeech = utterances.find((item) => item.speaker_local_id !== speech.speaker_local_id)
  assert.ok(otherSpeech, "Synthetic WAV must contain two recognized speakers")

  const target = await api("/api/contacts", { method: "POST", data: { name, notes: note }, statuses: [201] })
  const contact = `/api/contacts/${target.id}`
  fixtures.unshift(contact)
  const control = await api("/api/contacts", { method: "POST", data: { name: `保留联系人 ${tag}` }, statuses: [201] })
  fixtures.unshift(`/api/contacts/${control.id}`)
  for (const [item, contactId, grant] of [[speech, target.id, true], [otherSpeech, control.id, false]]) {
    await api(recording + "/speaker-label", { method: "PUT", data: {
      segment_id: item.id, expected_revision: item.assignment_revision, expected_speaker: item.speaker_local_id,
      contact_id: contactId, grant_voiceprint: grant,
    } })
  }
  const labelled = (await api(recording + "/transcript")).items.find(({ id }) => id === speech.id)
  const recordingId = recording.split("/").at(-1)
  await api("/api/person-memories", { method: "POST", statuses: [201], data: {
    recording_id: recordingId, segment_id: speech.id, contact_id: target.id, content: memory,
    expected_source_sha256: labelled.text_sha256, expected_assignment_revision: labelled.assignment_revision, confirmed: true,
  } })
  const taskText = `保留录音待办正文 ${tag}`
  const task = await api(recording + "/note-entries", { method: "POST", statuses: [201], data: {
    kind: "task", segment_id: speech.id, text: taskText, expected_text_sha256: labelled.text_sha256,
    expected_speaker: labelled.speaker_local_id, expected_contact_id: target.id, assignee_id: target.id,
  } })
  const enrollment = await until(async () => (await api(contact + "/voiceprints")).items.find((item) =>
    item.recording_id === recordingId && item.status !== "queued"), Boolean, "automatic voiceprint selection")
  assert.equal(enrollment.status, "registered", enrollment.failure_code)
  assert.ok(enrollment.end_ms > enrollment.start_ms)
  const { route: probeRecording } = await uploadRecording(`跨录音声纹删除验收 ${tag}`)
  const probe = await until(async () => (await api(probeRecording + "/transcript")).items.find((item) =>
    item.voice_match?.enrollment_id === enrollment.id && item.voice_match.name === name), Boolean, "cross-recording match")
  assert.ok(Number.isFinite(probe.voice_match.score))

  const progressObserver = await browser.newPage({ viewport })
  const completionObserver = await browser.newPage({ viewport })
  const progressSession = await signIn(progressObserver)
  const completionSession = await signIn(completionObserver)
  assert.equal(progressSession.user.user_id, session.user.user_id)
  assert.equal(completionSession.user.user_id, session.user.user_id)
  assert.equal(new Set([session.access_token, progressSession.access_token, completionSession.access_token]).size, 3)
  const actorPanel = await openContact(actor)
  const progressPanel = await openContact(progressObserver)
  const completionPanel = await openContact(completionObserver)
  pausedPage = await pausePage(completionObserver)

  const progressRead = progressObserver.waitForResponse(async (response) => response.url() === origin + contact &&
    response.request().method() === "GET" && response.ok() && (await response.json()).status === "deleting")
  void progressRead.catch(() => {})
  const accepted = actor.waitForResponse((response) => response.url() === origin + contact && response.request().method() === "DELETE")
  await button(actorPanel, "永久删除联系人").click()
  await button(actorPanel, "确认永久删除").click()
  const deletion = await accepted
  assert.equal(deletion.status(), 200)
  assert.equal((await deletion.json()).status, "deleting")

  await progressObserver.bringToFront()
  await progressObserver.evaluate(() => document.dispatchEvent(new Event("visibilitychange")))
  await progressRead
  await Promise.all([
    progressPanel.getByText("正在清理联系人和关联数据。", { exact: true }).waitFor(),
    expectPrivateDetailsHidden(progressPanel),
  ])
  await until(() => api(contact + "/deletion"), ({ status }) => status === "complete", "contact deletion receipt")

  const afterDeletionRead = completionObserver.waitForResponse((response) => response.url() === origin + contact &&
    response.request().method() === "GET" && response.status() === 404)
  void afterDeletionRead.catch(() => {})
  await pausedPage()
  pausedPage = undefined
  await completionObserver.bringToFront()
  await completionObserver.evaluate(() => document.dispatchEvent(new Event("visibilitychange")))
  await afterDeletionRead
  await completionPanel.getByText("联系人及关联人物数据已清理。", { exact: true }).waitFor()
  await expectPrivateDetailsHidden(completionPanel)

  const remaining = (await api(recording + "/transcript")).items.find(({ id }) => id === speech.id)
  assert.equal(remaining.text, labelled.text)
  assert.equal(remaining.contact_id, undefined)
  const survivor = (await api(recording + "/transcript")).items.find(({ id }) => id === otherSpeech.id)
  assert.equal(survivor.contact_id, control.id)
  const taskAfter = (await api(recording + "/note-entries?group=task")).items.find(({ id }) => id === task.id)
  assert.equal(taskAfter.text, taskText)
  assert.equal(taskAfter.assignee_id, undefined)
  await api(`/api/voiceprints/${enrollment.id}/audio`, { statuses: [404] })
  const unlinked = (await api(probeRecording + "/transcript")).items.find(({ id }) => id === probe.id)
  assert.equal(unlinked.text, probe.text)
  assert.equal(unlinked.voice_match?.status, "unknown")
  for (const field of ["name", "score", "enrollment_id"]) assert.equal(unlinked.voice_match[field], undefined)
  const playback = await actor.request.get(origin + recording + "/audio", { headers: {
    Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": session.tenant_id,
    "X-Domainry-Product-Surface": "business_workspace", Range: "bytes=0-43",
  } })
  assert.equal(playback.status(), 206)
  assert.equal((await playback.body()).subarray(0, 4).toString(), "RIFF")
} finally {
  try {
    await pausedPage?.()
  } finally {
    try {
      const failures = []
      for (const path of fixtures) {
        try { await discardFixture(path) } catch (error) { failures.push(error) }
      }
      if (failures.length) throw new AggregateError(failures, "Fixture cleanup failed")
    } finally {
      await browser.close()
    }
  }
}
console.log(JSON.stringify({ status: "passed", deleting_contact_read: true, completed_contact_read: true,
  voice_sample_removed: true, cross_recording_match_cleared: true, other_speaker_preserved: true,
  task_preserved_without_assignee: true, source_audio_playable: true, fixture_cleanup_complete: true }))
