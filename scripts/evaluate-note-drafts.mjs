#!/usr/bin/env node
import { createHash, randomUUID } from "node:crypto"
import { constants } from "node:fs"
import { access, lstat, readFile, rename, rm, writeFile } from "node:fs/promises"
import { dirname } from "node:path"
import { parseArgs } from "node:util"
import { setTimeout as delay } from "node:timers/promises"

const origin = "http://127.0.0.1:8080"
const manifestVersion = 3
const evaluationVersion = 4
const recordingID = /^rec_[a-f0-9]{32}$/
const sha256Digest = /^[a-f0-9]{64}$/
const kinds = ["discussion", "decision", "task"]
const terminal = ["succeeded", "failed"]
const qualityCounts = ["expected", "covered", "expected_tasks", "tasks_with_correct_assignee", "duplicates", "wrong_assignee", "unexpected"]
const sha256 = (content) => createHash("sha256").update(content).digest("hex")
const readJSON = async (path) => JSON.parse(await readFile(path, "utf8"))
const normalize = (text) => text.normalize("NFKC").toLowerCase().replace(/[\p{P}\p{Z}\s]/gu, "")

function requireValue(ok, message) {
  if (!ok) throw new Error(message)
}

async function authenticate(credentialsPath) {
  const credential = await readJSON(credentialsPath)
  const surface = { "X-Domainry-Product-Surface": "business_workspace" }
  const signIn = async (path, body, cookie) => fetch(origin + path, {
    method: "POST",
    headers: { ...surface, "Content-Type": "application/json", ...(cookie ? { Cookie: cookie } : {}) },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(30_000),
    redirect: "error",
  })
  requireValue(credential.login_id && credential.initial_password, "账号文件需要 login_id 和 initial_password。")
  const response = await signIn("/api/auth/login", { login: credential.login_id, password: credential.initial_password })
  requireValue(response.ok, `本地登录失败（HTTP ${response.status}）。`)
  let session = await response.json()
  requireValue(session.access_token && session.tenant_id && !session.must_change_password, "请使用可进入本地工作台的账号。")
  const original = session
  let cookie = response.headers.getSetCookie().map((entry) => entry.split(";", 1)[0]).join("; ")

  return async function request(path, input) {
    async function send() {
      return fetch(origin + path, {
        method: input === undefined ? "GET" : "POST",
        headers: {
          ...surface, Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": session.tenant_id,
          ...(input === undefined ? {} : { "Content-Type": "application/json", "Idempotency-Key": input.key }),
        },
        body: input === undefined ? undefined : JSON.stringify(input.payload),
        signal: AbortSignal.timeout(30_000),
        redirect: "error",
      })
    }
    let result = await send()
    if (result.status === 401 && cookie) {
      const renewed = await signIn("/api/auth/refresh", {}, cookie)
      requireValue(renewed.ok, "验收过程中登录会话过期。")
      session = await renewed.json()
      requireValue(session.tenant_id === original.tenant_id && session.user?.user_id === original.user?.user_id &&
        session.access_token && !session.must_change_password, "刷新后的登录身份无效。")
      cookie = renewed.headers.getSetCookie().map((entry) => entry.split(";", 1)[0]).join("; ") || cookie
      result = await send()
    }
    const data = await result.json().catch(() => null)
    requireValue(data && typeof data === "object", `验收接口返回无法读取的响应（HTTP ${result.status}）。`)
    requireValue(result.ok, `验收请求失败（HTTP ${result.status}，${data.code ?? "unknown"}）。`)
    return data
  }
}

async function readPages(request, path, fixed = {}, validate = () => {}) {
  const rows = []
  for (let page = 1; ; page++) {
    const data = await request(`${path}?${new URLSearchParams({ ...fixed, page })}`)
    validate(data)
    requireValue(data.page === page && Array.isArray(data.items), "接口返回的分页无效。")
    rows.push(...data.items)
    if (!data.has_next) return rows
  }
}

async function readNoteEntries(request, id) {
  const path = `/api/recordings/${id}/note-entries`
  const summaries = await readPages(request, path)
  return [...summaries, ...await readPages(request, path, { group: "task" })]
}

async function snapshot(request, id) {
  requireValue(recordingID.test(id), "录音编号无效。")
  const path = `/api/recordings/${id}`
  const recording = await request(path)
  const rows = await readPages(request, `${path}/transcript`, {}, (page) =>
    requireValue(page.status === "succeeded", "录音须已完成转录。"))
  requireValue(rows.length > 0 && new Set(rows.map((row) => row.id)).size === rows.length, "转录为空或分页内含重复片段。")
  const lines = rows.map((row) => ({
    id: row.id, start_ms: row.start_ms, end_ms: row.end_ms, text_sha256: sha256(row.text),
    speaker: row.speaker_local_id ?? "", contact: row.contact_id ?? "", contact_name: row.contact_name ?? "",
    contact_status: row.contact_status ?? "",
  }))
  return {
    recording_id: id, duration_ms: recording.duration_ms,
    transcript_sha256: sha256(JSON.stringify(lines)), lines,
  }
}

function transcriptSources(lines) {
  return new Map(lines.map((line, index) => [line.id, { line, index }]))
}

function validCitation(ids, sources) {
  if (!Array.isArray(ids) || !ids.length) return false
  const first = sources.get(ids[0])
  if (!first || (ids.length > 1 && !first.line.speaker)) return false
  let previous = first.line
  for (const [offset, id] of ids.entries()) {
    const source = sources.get(id)
    if (!source || source.index !== first.index + offset || source.line.speaker !== first.line.speaker ||
        source.line.contact !== first.line.contact || (offset > 0 && source.line.start_ms < previous.end_ms)) return false
    previous = source.line
  }
  return true
}

export function validateCase(sample, current) {
  requireValue(typeof sample.id === "string" && sample.id.trim(), "样本编号为空。")
  requireValue(sample.source === "synthetic" || (sample.source === "consented" &&
    typeof sample.consent_ref === "string" && sample.consent_ref.trim()), `${sample.id} 缺少真实会议的授权记录编号。`)
  requireValue(sample.transcript_sha256 === current.transcript_sha256, `${sample.id} 的转录或发言人标注已变更。`)
  requireValue(Array.isArray(sample.references) && sample.references.length > 0, `${sample.id} 缺少人工验收条目。`)
  const sources = transcriptSources(current.lines)
  const contacts = new Set(current.lines.map((line) => line.contact).filter(Boolean))
  const ids = new Set()
  for (const reference of sample.references) {
    const valid = typeof reference.id === "string" && reference.id.trim() && !ids.has(reference.id) &&
      kinds.includes(reference.kind) && Array.isArray(reference.source_citations) && reference.source_citations.length > 0 &&
      reference.source_citations.every((ids) => validCitation(ids, sources)) &&
      new Set(reference.source_citations.map((ids) => JSON.stringify(ids))).size === reference.source_citations.length &&
      Array.isArray(reference.terms) && reference.terms.length > 0 &&
      reference.terms.every((group) => Array.isArray(group) && group.length > 0 &&
        group.every((term) => typeof term === "string" && normalize(term).length > 0)) &&
      (reference.assignee_id === null || (reference.kind === "task" && contacts.has(reference.assignee_id)))
    requireValue(valid, `${sample.id} 存在无效或重复的验收条目，请核对类型、来源、关键词与负责人。`)
    ids.add(reference.id)
  }
}

export function scoreDrafts(references, drafts, lines) {
  const sources = transcriptSources(lines)
  const matched = new Map(references.map((item) => [item.id, []]))
  const unexpected = []
  for (const draft of drafts) {
    const ids = draft.source_segment_ids
    const usableSource = draft.source_changed === false && validCitation(ids, sources) && ids[0] === draft.segment_id &&
      sources.get(ids[0]).line.start_ms === draft.start_ms && sources.get(ids.at(-1)).line.end_ms === draft.end_ms
    const text = normalize(draft.text)
    const candidates = usableSource ? references.filter((reference) =>
      reference.kind === draft.kind && reference.source_citations.some((expected) =>
        expected.length === ids.length && expected.every((id, index) => id === ids[index])) &&
      reference.terms.every((group) => group.some((term) => text.includes(normalize(term))))) : []
    const brief = {
      draft_id: draft.id, kind: draft.kind, segment_id: draft.segment_id,
      source_segment_ids: ids, start_ms: draft.start_ms, end_ms: draft.end_ms, assignee_id: draft.assignee_id ?? null,
      text_sha256: sha256(draft.text),
    }
    if (candidates.length === 1) {
      matched.get(candidates[0].id).push(brief)
    } else {
      unexpected.push({ ...brief, reason: !usableSource ? "source_invalid" : candidates.length ? "ambiguous" : "no_reference" })
    }
  }
  const review = references.map((reference) => {
    const entries = matched.get(reference.id)
    return {
      reference_id: reference.id, kind: reference.kind, expected_assignee_id: reference.assignee_id,
      drafts: entries, missing: entries.length === 0, duplicates: Math.max(0, entries.length - 1),
      wrong_assignee: reference.kind === "task" ? entries.filter((draft) => draft.assignee_id !== reference.assignee_id).length : 0,
    }
  })
  return {
    references: review, unexpected,
    counts: {
      expected: references.length, covered: review.filter((item) => !item.missing).length,
      expected_tasks: references.filter((item) => item.kind === "task").length,
      tasks_with_correct_assignee: review.filter((item) => item.kind === "task" && item.drafts.length > 0 && !item.wrong_assignee).length,
      duplicates: review.reduce((sum, item) => sum + item.duplicates, 0),
      wrong_assignee: review.reduce((sum, item) => sum + item.wrong_assignee, 0),
      unexpected: unexpected.length,
    },
  }
}

export function verifyNoteGenerationReceipt(generation, drafts) {
  const ids = drafts.map((draft) => draft.id)
  requireValue(generation.status === "succeeded" && Number.isSafeInteger(generation.attempt) && generation.attempt > 0 &&
    generation.count === drafts.length && new Set(ids).size === ids.length &&
    drafts.every((draft) => typeof draft.id === "string" && recordingID.test(draft.id) &&
      draft.draft_origin === "model" && draft.status === "draft" && draft.revision === 1) &&
    typeof generation.model_key === "string" && sha256Digest.test(generation.model_key),
  "生成回执或待验收的模型草稿无效。")
  requireValue(drafts.every((draft) => draft.generation_attempt === generation.attempt), "读到的摘要草稿与本轮生成回执不一致。")
  return sha256(`${generation.attempt}\n${ids.sort().join("\n")}`)
}

async function generate(request, sample, before) {
  const root = `/api/recordings/${before.recording_id}`
  const generation = `${root}/note-generation`
  const current = await request(generation)
  requireValue(current.can_generate && current.status !== "queued", `${sample.id} 尚无法发起新的模型生成。`)
  const started = performance.now()
  const queued = await request(generation, { key: randomUUID(), payload: { expected_attempt: current.attempt, confirmed: true } })
  requireValue(queued.status === "queued" && queued.attempt === current.attempt + 1, `${sample.id} 的生成次数发生并发变更。`)
  let status
  do {
    await delay(1500)
    status = await request(generation)
    requireValue(status.attempt === queued.attempt, `${sample.id} 的生成任务被覆盖。`)
    requireValue(status.status === "queued" || terminal.includes(status.status), `${sample.id} 的生成状态无效。`)
    // Runtime applies an independent wait window to each queued batch.
  } while (status.status === "queued" && !status.can_resume)
  const result = {
    id: sample.id, recording_id: before.recording_id, transcript_sha256: before.transcript_sha256,
    duration_ms: before.duration_ms, transcript_lines: before.lines.length,
    attempt: status.attempt, status: status.status, latency_ms: Math.round(performance.now() - started),
  }
  if (status.status === "queued") return { ...result, needs_resume: true }
  if (status.status === "failed") return { ...result, failure_code: status.failure_code }
  const drafts = await readNoteEntries(request, before.recording_id)
  const after = await snapshot(request, before.recording_id)
  const final = await request(generation)
  requireValue(after.transcript_sha256 === before.transcript_sha256 && final.attempt === result.attempt &&
    final.status === "succeeded" && final.count === status.count &&
    final.model_key === status.model_key,
  `${sample.id} 的转录、草稿或生成任务已变更。`)
  const draftsSHA = verifyNoteGenerationReceipt(final, drafts)
  return { ...result, model_key: final.model_key, drafts_sha256: draftsSHA,
    models: [...new Set(drafts.map((draft) => draft.draft_model))], ...scoreDrafts(sample.references, drafts, before.lines) }
}

function compareRuns(report, baseline) {
  return report.cases.map((current) => {
    const prior = baseline.cases.find((item) => item.id === current.id)
    const comparable = current.status === "succeeded" && prior.status === "succeeded"
    const quality = comparable ?
      Object.fromEntries(qualityCounts.map((key) => [key, current.counts[key] - prior.counts[key]])) : null
    return {
      id: current.id, before: prior.status, after: current.status,
      model_configuration_changed: comparable ? current.model_key !== prior.model_key : null,
      baseline_model_key: prior.model_key ?? null,
      latency_delta_ms: comparable ? current.latency_ms - prior.latency_ms : null, counts_delta: quality,
    }
  })
}

async function checkpointReport(path, report) {
  const staging = `${path}.${randomUUID()}.tmp`
  try {
    await writeFile(staging, JSON.stringify(report, null, 2) + "\n", { flag: "wx", mode: 0o600 })
    await rename(staging, path)
  } finally {
    await rm(staging, { force: true })
  }
}

async function main() {
  const { positionals: [command, credentials, input, output, ...rest], values } = parseArgs({
    allowPositionals: true, options: { baseline: { type: "string" }, label: { type: "string" } },
  })
  requireValue(credentials && input && rest.length === 0 &&
    (command === "fingerprint" && !output && !values.baseline && !values.label ||
     command === "run" && output && values.label?.trim()),
  "用法：fingerprint <账号文件> <录音ID>，或 run <账号文件> <清单> <报告> --label <运行名称> [--baseline <基线报告>]。")
  if (command === "fingerprint") {
    const saved = await snapshot(await authenticate(credentials), input)
    const lines = saved.lines.map(({ id, speaker, start_ms, end_ms }) => ({ id, speaker, start_ms, end_ms }))
    console.log(JSON.stringify({ ...saved, lines }, null, 2))
    return
  }
  const exists = await lstat(output).then(() => true).catch((error) => {
    if (error.code === "ENOENT") return false
    throw error
  })
  requireValue(!exists, "请选择尚未使用的报告路径。")
  await access(dirname(output), constants.W_OK)
  const manifest = await readJSON(input)
  requireValue(manifest.version === manifestVersion, `验收清单须使用 version: ${manifestVersion}。`)
  requireValue(Array.isArray(manifest.cases) && manifest.cases.length > 0 &&
    new Set(manifest.cases.map((sample) => sample.id)).size === manifest.cases.length &&
    new Set(manifest.cases.map((sample) => sample.recording_id)).size === manifest.cases.length, "验收清单或样本编号无效。")
  const suite = sha256(JSON.stringify(manifest))
  const baselineBytes = values.baseline ? await readFile(values.baseline) : null
  const baseline = baselineBytes ? JSON.parse(baselineBytes.toString("utf8")) : null
  if (baseline) {
    requireValue(baseline.version === evaluationVersion && baseline.complete === true && baseline.suite_sha256 === suite && Array.isArray(baseline.cases) &&
      baseline.cases.length === manifest.cases.length && manifest.cases.every((sample) => baseline.cases.some((prior) =>
        prior.id === sample.id && prior.recording_id === sample.recording_id && prior.transcript_sha256 === sample.transcript_sha256 && terminal.includes(prior.status) &&
        Number.isFinite(prior.latency_ms) && (prior.status === "failed" ||
          typeof prior.model_key === "string" && sha256Digest.test(prior.model_key) &&
          typeof prior.drafts_sha256 === "string" && sha256Digest.test(prior.drafts_sha256) &&
          qualityCounts.every((key) => Number.isFinite(prior.counts?.[key]))))), "基线版本、验收清单或生成回执不符。")
  }
  const request = await authenticate(credentials)
  const prepared = []
  for (const sample of manifest.cases) {
    const current = await snapshot(request, sample.recording_id)
    validateCase(sample, current)
    const entries = await readNoteEntries(request, sample.recording_id)
    requireValue(entries.every((entry) => entry.draft_origin === "model" && entry.status === "draft"),
      `${sample.id} 有手工或已确认的摘要条目，请使用专供验收的录音副本。`)
    prepared.push(current)
  }
  const report = { version: evaluationVersion, label: values.label, suite_sha256: suite, complete: false, cases: [] }
  await writeFile(output, JSON.stringify(report, null, 2) + "\n", { flag: "wx", mode: 0o600 })
  for (const [index, sample] of manifest.cases.entries()) {
    try {
      const previous = prepared[index]
      const current = index === 0 ? previous : await snapshot(request, sample.recording_id)
      requireValue(current.transcript_sha256 === previous.transcript_sha256, `${sample.id} 的输入在开始验收前已变更。`)
      const result = await generate(request, sample, current)
      report.cases.push(result)
      console.error(`${sample.id} · ${result.status} · ${result.latency_ms} ms`)
      if (result.needs_resume) {
        report.stopped = { case_id: sample.id, reason: "resume_required", message: `${sample.id} 的生成需要在工作台继续。` }
      }
    } catch (error) {
      report.stopped = { case_id: sample.id, reason: "verification_error", message: error.message }
    }
    if (report.stopped) break
    if (index + 1 < manifest.cases.length) await checkpointReport(output, report)
  }
  report.complete = !report.stopped && report.cases.length === manifest.cases.length
  report.completed_at = new Date().toISOString()
  if (baseline) report.comparison = { baseline: baseline.label, baseline_report_sha256: sha256(baselineBytes), cases: compareRuns(report, baseline) }
  await checkpointReport(output, report)
  if (report.stopped) console.error(report.stopped.message)
  if (!report.complete || report.cases.some((item) => item.status !== "succeeded")) process.exitCode = 1
}

if (import.meta.main) {
  main().catch((error) => {
    console.error(error.message)
    process.exitCode = 1
  })
}
