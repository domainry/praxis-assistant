#!/usr/bin/env node
import assert from 'node:assert/strict'
import { createHash, randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { setTimeout as sleep } from 'node:timers/promises'

const origin = 'http://127.0.0.1:8080'
const fixtureTag = `权限隔离验收 ${randomUUID().slice(0, 8)}`
const [mode, credentials, second, audioPath] = process.argv.slice(2)

async function signIn(path) {
  const login = JSON.parse(await readFile(path, 'utf8'))
  assert.ok(login.login_id && login.initial_password, '账号文件需包含 login_id 和 initial_password。')
  const result = await fetch(origin + '/api/auth/login', {
    method: 'POST',
    redirect: 'error',
    headers: { 'Content-Type': 'application/json', 'X-Domainry-Product-Surface': 'business_workspace' },
    body: JSON.stringify({ login: login.login_id, password: login.initial_password }),
  })
  assert.equal(result.status, 200, 'Recorder 登录失败。')
  const session = await result.json()
  assert.ok(session.tenant_id && session.user?.user_id && session.access_token, '账号缺少有效会话。')
  assert.equal(session.must_change_password, false, '请使用已可以进入工作台的账号。')
  for (const permission of ['recording.read', 'recording.save_audio', 'recording.edit_occasion_range',
    'recording.label_speaker', 'scene.create', 'occasion.create_context', 'contact.create_profile',
    'contact.revoke_voice_consent', 'contact.purge_revoked_voiceprints']) {
    assert.ok(session.permissions.includes(permission), `账号缺少验收权限 ${permission}。`)
  }
  return session
}

async function request(session, path, { method = 'GET', body, headers = {}, expected = [200] } = {}) {
  const response = await fetch(origin + path, {
    method,
    redirect: 'error',
    signal: AbortSignal.timeout(120_000),
    headers: { Authorization: `Bearer ${session.access_token}`, 'X-Tenant-ID': session.tenant_id,
      'Content-Type': 'application/json', 'Idempotency-Key': randomUUID(), ...headers },
    body: Buffer.isBuffer(body) || body === undefined ? body : JSON.stringify(body),
  })
  assert.ok(expected.includes(response.status), `${method} ${path.split('?')[0]} 返回 ${response.status}，预期 ${expected.join(' 或 ')}。`)
  if (response.status === 206) return response.arrayBuffer()
  return response.json()
}

async function waitFor(read, complete, description) {
  for (let i = 0; i < 180; i++) {
    const value = await read()
    if (complete(value)) return value
    await sleep(1000)
  }
  throw new Error(`${description}未在观察时间内完成。`)
}

async function prepare(session, audio, suffix, cleanup) {
  const create = (path, body) => request(session, path, { method: 'POST', body, expected: [201] })
  const put = (path, body) => request(session, path, { method: 'PUT', body })
  const title = `${fixtureTag} ${suffix}`
  const scene = await create('/api/scenes', { name: title })
  const occasion = await create('/api/occasions', { title, scene_id: scene.id, starts_at: Date.now() })
  const contact = await create('/api/contacts', { name: title })
  cleanup.push({ session, contact: contact.id })
  const upload = `/api/recording-uploads/${randomUUID()}`
  const { file_chunk_bytes: chunkBytes } = await request(session, '/api/recordings/limits')
  assert.ok(Number.isSafeInteger(chunkBytes) && chunkBytes > 0, '上传分段大小无效。')
  for (let at = 0; at < audio.length; at += chunkBytes) {
    const bytes = audio.subarray(at, at + chunkBytes)
    const sha256 = createHash('sha256').update(bytes).digest('hex')
    await request(session, `${upload}/chunks/${at / chunkBytes}`, { method: 'PUT', body: bytes,
      headers: { 'Content-Type': 'application/octet-stream', 'X-Audio-File-Bytes': String(audio.length), 'X-Audio-SHA256': sha256 } })
  }
  const recording = await create(`${upload}/complete`, { title, file_bytes: audio.length, occasion_id: occasion.id })
  const path = `/api/recordings/${recording.id}`
  const transcript = await waitFor(() => request(session, `${path}/transcript`),
    page => ['failed', 'succeeded'].includes(page.status), '合成录音转录')
  assert.equal(transcript.status, 'succeeded', '合成录音需要能成功转录。')
  const length = recording.duration_ms
  assert.ok(Number.isSafeInteger(length) && length > 0, '录音时长无效。')
  const range = await put(`${path}/occasion-ranges`, { occasion_id: occasion.id, start_ms: 0, end_ms: length })
  const segment = transcript.items.filter(row => row.speaker_local_id).sort((a, b) => (b.end_ms - b.start_ms) - (a.end_ms - a.start_ms))[0]
  assert.ok(segment, '合成样本需要有可标注的说话人。')
  await put(`${path}/speaker-label`, { segment_id: segment.id, expected_speaker: segment.speaker_local_id,
    expected_revision: segment.assignment_revision, contact_id: contact.id, grant_voiceprint: true })
  const enrolled = await waitFor(() => request(session, `/api/contacts/${contact.id}/voiceprints`),
    page => page.items.some(row => row.recording_id === recording.id && row.status !== 'queued'), '合成声纹登记')
  const voiceprint = enrolled.items.find(row => row.recording_id === recording.id)
  assert.equal(voiceprint.status, 'registered', '请使用一段足够清晰的单人合成 WAV。')
  const labeled = (await request(session, `${path}/transcript`)).items.find(row => row.id === segment.id)
  assert.equal(labeled?.contact_id, contact.id)
  return { path, recording: recording.id, length, range: range.id, occasion: occasion.id, contact: contact.id,
    voiceprint: voiceprint.id, consentEpoch: enrolled.consent_epoch, segment: labeled }
}

async function ownEvidence(session, fixture) {
  const ranges = await request(session, `${fixture.path}/occasion-ranges`)
  const recordings = await request(session, `/api/recordings?occasion_id=${fixture.occasion}`)
  const voice = await request(session, `/api/voiceprints?contact=${fixture.contact}`)
  const enrollment = await request(session, `/api/contacts/${fixture.contact}/voiceprints`)
  const speech = await request(session, `/api/contacts/${fixture.contact}/speech`)
  const speakers = await request(session, `${fixture.path}/confirmed-speakers?enrollment=${fixture.voiceprint}`)
  const transcript = await request(session, `${fixture.path}/transcript`)
  const range = ranges.items.find(item => item.id === fixture.range)
  assert.deepEqual([range?.occasion_id, range?.start_ms, range?.end_ms], [fixture.occasion, 0, fixture.length])
  assert.ok(recordings.items.some(item => item.id === fixture.recording))
  assert.ok(voice.items.some(item => item.id === fixture.voiceprint))
  assert.equal(enrollment.consent_epoch, fixture.consentEpoch)
  assert.equal(enrollment.items.find(item => item.id === fixture.voiceprint)?.status, 'registered')
  const segment = transcript.items.find(item => item.id === fixture.segment.id)
  assert.equal(segment?.contact_id, fixture.contact)
  assert.equal(segment.assignment_revision, fixture.segment.assignment_revision)
  assert.ok(speech.items.some(item => item.recording_id === fixture.recording))
  assert.ok(speakers.items.some(item => item.id === fixture.contact))
  const content = await request(session, `${fixture.path}/audio`, { headers: { Range: 'bytes=0-43' }, expected: [206] })
  assert.equal(Buffer.from(content).subarray(0, 4).toString('ascii'), 'RIFF')
}

async function mismatchedEnrollment(session, owner, other) {
  const wrongSource = await request(session, `${owner.path}/confirmed-speakers?enrollment=${other.voiceprint}`)
  assert.deepEqual(wrongSource.items, [], '声纹来源必须对应到正确的录音。')
}

async function mismatchedRange(session, owner, other) {
  const result = await request(session, `${owner.path}/occasion-ranges`, { method: 'PUT', expected: [409],
    body: { range_id: other.range, occasion_id: owner.occasion, start_ms: 0, end_ms: owner.length } })
  assert.equal(result.code, 'recorder.occasion_range_conflict', '场合区间必须对应到正确的录音。')
}

async function crossOwner(session, own, other) {
  const hidden = [403, 404]
  for (const path of [other.path, `${other.path}/audio`, `${other.path}/transcript`, `${other.path}/occasion-ranges`,
    `${other.path}/confirmed-speakers?enrollment=${other.voiceprint}`, `/api/occasions/${other.occasion}`,
    `/api/occasions/${other.occasion}/confirmed-speakers`,
    `/api/recordings?occasion_id=${other.occasion}`, `/api/contacts/${other.contact}/speech`, `/api/contacts/${other.contact}/voiceprints`]) {
    const result = await request(session, path, { expected: hidden })
    assert.equal(typeof result.code, 'string', '被拒绝的请求应返回错误码。')
    assert.ok(!('items' in result) && !('title' in result), '被拒绝的请求不得返回业务数据。')
  }
  let ownListed = false
  let hasNext = true
  for (let page = 1; hasNext; page++) {
    const recordings = await request(session, `/api/recordings?page=${page}`)
    assert.ok(!recordings.items.some(item => item.id === other.recording), '录音列表不得包含对方记录。')
    ownListed ||= recordings.items.some(item => item.id === own.recording)
    hasNext = recordings.has_next
  }
  assert.ok(ownListed, '录音列表应包含自有录音。')
  const library = await request(session, `/api/voiceprints?contact=${other.contact}`)
  assert.deepEqual(library.items, [], '声纹库的筛选结果不得包含对方记录。')
  await request(session, `${other.path}/occasion-ranges`, { method: 'PUT', expected: hidden,
    body: { range_id: other.range, occasion_id: other.occasion, start_ms: 0, end_ms: other.length } })
  await request(session, `${own.path}/occasion-ranges`, { method: 'PUT', expected: hidden,
    body: { range_id: own.range, occasion_id: other.occasion, start_ms: 0, end_ms: own.length } })
  for (const [fixture, contact] of [[other, own.contact], [own, other.contact]]) {
    await request(session, `${fixture.path}/speaker-label`, { method: 'PUT', expected: hidden,
      body: { segment_id: fixture.segment.id, expected_speaker: fixture.segment.speaker_local_id,
        expected_revision: fixture.segment.assignment_revision, contact_id: contact } })
  }
  await request(session, `/api/contacts/${other.contact}/voice-consent/revoke`, { method: 'PUT', expected: hidden,
    body: { expected_epoch: other.consentEpoch } })
  await request(session, `/api/contacts/${other.contact}/voiceprints/purge`, { method: 'PUT', expected: hidden,
    body: { expected_epoch: other.consentEpoch, confirmed: true } })
  await mismatchedEnrollment(session, own, other)
}

async function cleanVoice({ session, contact }) {
  const path = `/api/contacts/${contact}/voiceprints`
  const current = await request(session, path)
  if (current.can_revoke) await request(session, `/api/contacts/${contact}/voice-consent/revoke`, {
    method: 'PUT', body: { expected_epoch: current.consent_epoch },
  })
  const revoked = await request(session, path)
  if (revoked.can_purge) {
    await request(session, `${path}/purge`, { method: 'PUT', expected: [200, 202],
      body: { expected_epoch: revoked.consent_epoch, confirmed: true } })
    await waitFor(() => request(session, path), page => page.purge?.status === 'succeeded', '测试声纹清理')
  }
}

async function main() {
  assert.ok((mode === 'smoke' && credentials && second && !audioPath) ||
    (mode === 'verify' && credentials && second && audioPath),
  '用法：smoke <账号文件> <合成 WAV>，或 verify <账号文件 A> <账号文件 B> <合成 WAV>。')
  const a = await signIn(credentials)
  const b = mode === 'verify' ? await signIn(second) : a
  if (mode === 'verify') {
    assert.equal(a.tenant_id, b.tenant_id, '双账号验收需要同一个租户。')
    assert.notEqual(a.user.user_id, b.user.user_id, '双账号验收需要两个不同用户。')
  }
  const audio = await readFile(mode === 'verify' ? audioPath : second)
  const cleanup = []
  try {
    const first = await prepare(a, audio, 'A', cleanup)
    const secondFixture = await prepare(b, audio, 'B', cleanup)
    await ownEvidence(a, first)
    await ownEvidence(b, secondFixture)
    await mismatchedEnrollment(a, first, secondFixture)
    await mismatchedEnrollment(b, secondFixture, first)
    await mismatchedRange(a, first, secondFixture)
    await mismatchedRange(b, secondFixture, first)
    if (mode === 'verify') {
      await crossOwner(a, first, secondFixture)
      await crossOwner(b, secondFixture, first)
      await ownEvidence(a, first)
      await ownEvidence(b, secondFixture)
    }
  } finally {
    const outcomes = await Promise.allSettled(cleanup.map(cleanVoice))
    const failed = outcomes.find(outcome => outcome.status === 'rejected')
    if (failed) console.error(`测试声纹清理失败，需核对「${fixtureTag}」：${failed.reason.message}`)
    if (failed) process.exitCode = 1
  }
  console.log(JSON.stringify({ mode, own_evidence_verified: true, wrong_recording_enrollment_hidden: true, wrong_recording_range_rejected: true,
    same_tenant_owner_isolation_verified: mode === 'verify', cross_owner_voice_mutations_rejected: mode === 'verify',
    synthetic_voiceprints_cleaned: !process.exitCode }))
}

main().catch(error => {
  console.error(error.message)
  process.exitCode = 1
})
