import assert from "node:assert/strict"
import { test } from "node:test"

import { scoreDrafts, validateCase, verifyNoteGenerationReceipt } from "./evaluate-note-drafts.mjs"

const snapshot = {
  transcript_sha256: "frozen",
  lines: [
    { id: "first-line", speaker: "speaker_0", contact: "first-contact", start_ms: 1200, end_ms: 2500 },
    { id: "second-line", speaker: "speaker_1", contact: "second-contact", start_ms: 1200, end_ms: 2500 },
  ],
}
const reference = {
  id: "follow-up", kind: "task", source_citations: [["first-line"]], terms: [["测试清单"]], assignee_id: "first-contact",
}
const draft = {
  id: "draft", kind: "task", start_ms: 1200, end_ms: 2500, text: "明天核对测试清单。", assignee_id: "first-contact", source_changed: false,
}

test("verifies current draft IDs and rejects an equally sized list from another generation", () => {
  const id = (digit) => `rec_${digit.repeat(32)}`
  const published = (draftID, attempt = 2) => ({
    id: draftID, draft_origin: "model", status: "draft", revision: 1, generation_attempt: attempt,
  })
  const generation = { status: "succeeded", attempt: 2, count: 2, model_key: "8".repeat(64) }
  const drafts = [published(id("b")), published(id("a"))]
  assert.equal(verifyNoteGenerationReceipt(generation, drafts), "f353e84f6fb32a8b8ba000c4f321d7a0847f0233b06051b01bbe3318e19b3bef")
  assert.equal(drafts[0].id, id("b"))
  assert.throws(() => verifyNoteGenerationReceipt(generation, [published(id("a")), published(id("c"), 1)]), /本轮生成回执不一致/)
  assert.throws(() => verifyNoteGenerationReceipt(generation, [published(id("a")), published(id("c"), null)]), /本轮生成回执不一致/)
  assert.throws(() => verifyNoteGenerationReceipt({ ...generation, attempt: 1 }, drafts), /本轮生成回执不一致/)
  assert.throws(() => verifyNoteGenerationReceipt(generation, [published(id("a")), published(id("a"))]), /模型草稿无效/)
  assert.throws(() => verifyNoteGenerationReceipt({ ...generation, model_key: "" }, drafts), /模型草稿无效/)
  assert.throws(() => verifyNoteGenerationReceipt({ ...generation, status: "queued" }, drafts), /模型草稿无效/)
})

test("scores the designated source separately from another speaker at the same start time", () => {
  const wrong = scoreDrafts([reference], [{ ...draft, segment_id: "second-line", source_segment_ids: ["second-line"] }], snapshot.lines)
  assert.equal(wrong.counts.covered, 0)
  assert.equal(wrong.counts.tasks_with_correct_assignee, 0)
  assert.equal(wrong.references[0].missing, true)
  assert.equal(wrong.unexpected[0].segment_id, "second-line")
  assert.equal(wrong.unexpected[0].reason, "no_reference")

  const correct = scoreDrafts([reference], [{ ...draft, segment_id: "first-line", source_segment_ids: ["first-line"] }], snapshot.lines)
  assert.equal(correct.counts.covered, 1)
  assert.equal(correct.counts.tasks_with_correct_assignee, 1)
  assert.equal(correct.references[0].drafts[0].segment_id, "first-line")
})

test("validates alternate citations against the frozen transcript", () => {
  const sample = { id: "fixture", source: "synthetic", transcript_sha256: snapshot.transcript_sha256 }
  const validate = reference => validateCase({ ...sample, references: [reference] }, snapshot)
  assert.doesNotThrow(() => validate({ ...reference, source_citations: [["first-line"], ["second-line"]] }))
  assert.throws(() => validate({ ...reference, source_citations: [["first-line"], ["foreign-line"]] }), /无效或重复/)
  assert.throws(() => validate({ ...reference, source_citations: [["first-line"], ["first-line"]] }), /无效或重复/)
  assert.throws(() => validate({ ...reference, source_citations: [["first-line", "second-line"]] }), /无效或重复/)
  assert.throws(() => validate({ ...reference, source_citations: undefined, source_segment_ids: ["first-line"] }), /无效或重复/)
})

test("scores the whole ordered citation and requires its full time range", () => {
  const lines = [snapshot.lines[0], { ...snapshot.lines[0], id: "continuation", start_ms: 2500, end_ms: 3600 }]
  const cited = { ...draft, segment_id: "first-line", source_segment_ids: ["first-line", "continuation"], end_ms: 3600 }
  const expected = { ...reference, source_citations: [["first-line", "continuation"]] }
  const sample = { id: "fixture", source: "synthetic", transcript_sha256: snapshot.transcript_sha256, references: [expected] }
  const frozen = { ...snapshot, lines }
  assert.doesNotThrow(() => validateCase(sample, frozen))
  assert.throws(() => validateCase({ ...sample, references: [{ ...expected, source_citations: [["continuation", "first-line"]] }] }, frozen), /无效或重复/)
  assert.equal(scoreDrafts([reference], [cited], lines).unexpected[0].reason, "no_reference")
  const correct = scoreDrafts([expected], [cited], lines)
  assert.equal(correct.counts.covered, 1)
  assert.deepEqual(correct.references[0].drafts[0].source_segment_ids, ["first-line", "continuation"])
  for (const invalid of [
    { source_segment_ids: undefined }, { source_segment_ids: ["first-line", "first-line"] }, { end_ms: 2500 },
  ]) {
    assert.equal(scoreDrafts([expected], [{ ...cited, ...invalid }], lines).unexpected[0].reason, "source_invalid")
  }
})
