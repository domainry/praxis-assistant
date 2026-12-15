import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { VoiceMatchSuggestion } from "./VoiceMatchSuggestion"
import { captureTimeRange } from "./lib/capture-timeline"
import { projectClient, ProjectClientError, type TranscriptSegment, type VoiceprintEntry } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it("distinguishes a candidate, a match that needs review, and an unknown speaker", () => {
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "0", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", updated_at: 1000, status: "candidate", name: "阿文", score: 0.87 },
  }
  const props = {
    recording: "recording-a", canConfirm: true, changed: vi.fn(), revision: 0, initiallyOpen: false, openSource: vi.fn(),
  }
  const { rerender } = render(<VoiceMatchSuggestion {...props} segment={segment} />)
  expect(screen.getByText(/待确认候选 · 阿文/)).toBeVisible()
  expect(screen.queryByText(/请回听匹配样本后再确认/)).not.toBeInTheDocument()

  rerender(<VoiceMatchSuggestion {...props}
    segment={{ ...segment, voice_match: { ...segment.voice_match!, status: "review", score: 0.41 } }} />)
  expect(screen.getByText(/声纹待复核 · 阿文/)).toBeVisible()
  expect(screen.getByText("请核对说话人身份。")).toBeVisible()
  expect(screen.queryByText(/回听匹配样本/)).not.toBeInTheDocument()
  rerender(<VoiceMatchSuggestion {...props}
    segment={{ ...segment, voice_match: { ...segment.voice_match!, status: "review", score: 0.41,
      review_reason: "low_score", enrollment_id: "sample-a" } }} />)
  expect(screen.getByText("这次发言与登记样本的声音相似度偏低。请回听匹配样本后再确认。")).toBeVisible()
  expect(screen.getByRole("button", { name: "查看匹配样本来源" })).toBeEnabled()
  expect(screen.getByRole("button", { name: "确认是阿文" })).toBeEnabled()

  rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: { status: "unknown" } }} />)
  expect(screen.getByText("未识别为已登记人物，可手动标注。")).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认是阿文" })).not.toBeInTheDocument()
})

it("explains a single leading recording before confirmation without revealing a collapsed reference", () => {
  const match = { id: "match-a", updated_at: 1000, status: "reference" as const, name: "阿文",
    failure_code: "recorder.voice_single_source_lead", failure_message: "只有一条登记录音领先。请先回听。" }
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "0", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000, voice_match: match,
  }
  const props = { recording: "a", canConfirm: true, changed: vi.fn(), revision: 0, initiallyOpen: false, openSource: vi.fn() }
  const { rerender } = render(<VoiceMatchSuggestion {...props} segment={segment} />)
  expect(screen.queryByRole("note")).not.toBeInTheDocument()
  expect(screen.queryByText(/阿文/)).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole("button", { name: "查看声纹参考" }))
  expect(screen.getByRole("note")).toHaveTextContent(match.failure_message)
  expect(screen.getByRole("button", { name: "确认是阿文" })).toBeEnabled()
  expect(props.changed).not.toHaveBeenCalled()
  const checked = { ...match, name: "小林", score: 0.472, failure_code: "recorder.voice_review_disagreement",
    failure_message: "初次比对和复核指向不同的人。" }
  rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: checked }} />)
  expect(screen.getByRole("note")).toHaveTextContent(checked.failure_message)
  expect(screen.getByText("复核参考 · 小林 · 复核相似度 0.472")).toBeVisible()
  expect(screen.queryByText(/余弦相似度/)).not.toBeInTheDocument()
  for (const status of ["candidate", "review"] as const) {
    rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: { ...match, status } }} />)
    expect(screen.getByRole("note")).toHaveTextContent(match.failure_message)
  }
})

it.each([
  ["low_score", "这次发言与登记样本的声音相似度偏低。"],
  ["small_gap", "这次发言与两位联系人的声音相似度很接近。"],
  ["low_score_and_small_gap", "这次发言与登记样本的声音相似度偏低，前两位联系人的得分也很接近。"],
] as const)("explains %s from the original decision without exposing a runner-up", (reason, message) => {
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "0", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", status: "review", updated_at: 1000, name: "阿文", review_reason: reason },
  }
  const props = { recording: "a", canConfirm: true, changed: vi.fn(), revision: 0, initiallyOpen: false, openSource: vi.fn() }
  const { rerender } = render(<VoiceMatchSuggestion {...props} segment={segment} />)
  expect(screen.getByText(message + "请核对说话人身份。")).toBeVisible()
  expect(screen.getByRole("button", { name: "确认是阿文" })).toBeEnabled()
  expect(screen.queryByText(/回听匹配样本/)).not.toBeInTheDocument()
  const match = { ...segment.voice_match!, status: "candidate" as const }
  rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: match }} />)
  expect(screen.queryByText(message, { exact: false })).not.toBeInTheDocument()
})

it("keeps disputed evidence available without offering one-click assignment", () => {
  const match = { id: "match-a", updated_at: 1000, status: "reference" as const, name: "阿文", score: 0.3927,
    failure_code: "recorder.voice_reference_conflict", failure_message: "原音复核有分歧，请回听后手动标注。",
    probe: { segment_id: "probe", start_ms: 159430 } }
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "3", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000, voice_match: match,
  }
  const seekProbe = vi.fn()
  render(<VoiceMatchSuggestion recording="a" canConfirm changed={vi.fn()} revision={0}
    initiallyOpen={false} openSource={vi.fn()} segment={segment} seekProbe={seekProbe} />)
  expect(screen.getByRole("note")).toHaveTextContent(match.failure_message)
  expect(screen.queryByText(/阿文/)).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole("button", { name: "查看对照样本" }))
  expect(screen.getByText("对照样本 · 阿文 · 余弦相似度 0.393")).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认是阿文" })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole("button", { name: "定位比对发言" }))
  expect(seekProbe).toHaveBeenCalledExactlyOnceWith(159430, "probe")
  fireEvent.click(screen.getByRole("button", { name: "收起对照样本" }))
  expect(screen.queryByText(/阿文/)).not.toBeInTheDocument()
})

it("locates the selected probe from a different utterance without opening the enrollment", () => {
  const seekProbe = vi.fn()
  const openSource = vi.fn()
  const match = { id: "match-a", updated_at: 1000, status: "reference" as const, name: "阿文", probe: { segment_id: "segment-b", start_ms: 4200 } }
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "0", assignment_revision: 0, text: "首句", start_ms: 0, end_ms: 3000, voice_match: match,
  }
  const props = { recording: "recording-a", canConfirm: true, changed: vi.fn(), revision: 0, initiallyOpen: false, openSource, seekProbe }
  const { rerender } = render(<VoiceMatchSuggestion {...props} segment={segment} />)
  expect(screen.queryByRole("button", { name: "定位比对发言" })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole("button", { name: "查看声纹参考" }))
  fireEvent.click(screen.getByRole("button", { name: "定位比对发言" }))
  expect(seekProbe).toHaveBeenCalledExactlyOnceWith(4200, "segment-b")
  expect(openSource).not.toHaveBeenCalled()
  expect(screen.getByRole("button", { name: "确认是阿文" })).toBeEnabled()
  rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: { ...match, probe: undefined } }} />)
  expect(screen.queryByRole("button", { name: "定位比对发言" })).not.toBeInTheDocument()
})

it("refreshes the source occasion without restarting an open matching sample", async () => {
  const first: VoiceprintEntry = {
    id: "sample-a", recording_id: "source-a", title: "来源录音", contact_id: "a", contact_name: "阿文",
    status: "registered", start_ms: 1100, end_ms: 3800, scene_name: "原场景", occasion_title: "原场合",
    recording_source: "file", recorded_at: Date.UTC(2026, 11, 13, 15),
  }
  const second = { ...first, scene_name: "新场景", occasion_title: "新场合" }
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {})
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:matching-sample" }
    static revokeObjectURL() {}
  })
  const read = vi.spyOn(projectClient, "voiceprint").mockResolvedValue(first)
  const audio = vi.spyOn(projectClient, "voiceprintAudio").mockResolvedValue(new Blob())
  const timeline = vi.spyOn(projectClient, "captureTimeline")
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "speaker-a", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", updated_at: 1000, status: "reference", name: "阿文", score: 0.87, enrollment_id: first.id,
      failure_message: "当前只有一位可比对的联系人，请通过回放确认身份。" },
  }
  vi.useFakeTimers()
  const changed = vi.fn()
  render(<VoiceMatchSuggestion recording="recording-a" segment={segment} canConfirm changed={changed}
    revision={0} initiallyOpen openSource={vi.fn()} />)
  await act(async () => {})
  await act(async () => { fireEvent.click(screen.getByRole("button", { name: "回听匹配样本" })) })
  const player = screen.getByLabelText("匹配样本回放")
  expect(player.getAttribute("src")).toBe("blob:matching-sample")
  expect(screen.getByText("当前只有一位可比对的联系人，请通过回放确认身份。")).toBeVisible()
  expect(screen.getByText(/原场景 · 原场合/)).toBeVisible()

  read.mockResolvedValue(second)
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(screen.getByText(/新场景 · 新场合/)).toBeVisible()
  expect(screen.getByLabelText("匹配样本回放")).toBe(player)
  expect(read).toHaveBeenCalledTimes(2)
  expect(audio).toHaveBeenCalledOnce()
  expect(timeline).not.toHaveBeenCalled()

  read.mockRejectedValue(new ProjectClientError(404, { code: "recorder.voice_match_stale", message: "样本已失效。", request_id: "expired" }))
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(player).not.toBeInTheDocument()
  expect(screen.getByText("声纹候选已失效，可手动标注。")).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认是阿文" })).not.toBeInTheDocument()
  expect(changed).toHaveBeenCalledOnce()
})

it("shows a microphone sample's capture time while seeking with the original audio offsets", async () => {
  const recordedAt = Date.UTC(2026, 11, 13, 15, 58, 55)
  const source: VoiceprintEntry = {
    id: "sample-a", recording_id: "source-a", title: "长录音", contact_id: "a", contact_name: "阿文",
    status: "registered", start_ms: 3000, end_ms: 5500, recording_source: "microphone", recorded_at: recordedAt,
  }
  const gaps = [
    { after_samples: 16_000, duration_ms: 5000, kind: "interruption" as const },
    { after_samples: 48_000, duration_ms: 120_000, kind: "pause" as const },
    { after_samples: 88_000, duration_ms: 600_000, kind: "pause" as const },
  ]
  expect(captureTimeRange(recordedAt, 3000, 5500, gaps)).toEqual([recordedAt + 128_000, recordedAt + 130_500])
  expect(captureTimeRange(recordedAt, 2990, 5500, gaps)).toBeUndefined()
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {})
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:captured-sample" }
    static revokeObjectURL() {}
  })
  vi.spyOn(projectClient, "voiceprint").mockResolvedValue(source)
  vi.spyOn(projectClient, "voiceprintAudio").mockResolvedValue(new Blob())
  const timeline = vi.spyOn(projectClient, "captureTimeline").mockResolvedValue({ gaps })
  const open = vi.fn()
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "speaker-a", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", updated_at: 1000, status: "reference", name: "阿文", enrollment_id: source.id },
  }
  render(<VoiceMatchSuggestion recording="recording-a" segment={segment} canConfirm changed={vi.fn()}
    revision={0} initiallyOpen openSource={open} />)
  const listen = await screen.findByRole("button", { name: "回听匹配样本" })
  expect(timeline).not.toHaveBeenCalled()
  fireEvent.click(listen)
  const date = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "medium" })
  expect(await screen.findByText(`采集时段 ${date.formatRange(recordedAt + 128_000, recordedAt + 130_500)}`)).toBeVisible()
  expect(screen.getByText("原录音 00:00:03.000 至 00:00:05.500")).toBeVisible()
  expect(timeline).toHaveBeenCalledExactlyOnceWith(source.recording_id, expect.any(AbortSignal))
  fireEvent.click(screen.getByRole("button", { name: "打开匹配样本的来源录音" }))
  expect(open).toHaveBeenCalledExactlyOnceWith(source)
})

it("retires the candidate when the audio request is the first to see revocation", async () => {
  const source: VoiceprintEntry = {
    id: "sample-a", recording_id: "source-a", title: "来源录音", contact_id: "a", contact_name: "阿文",
    status: "registered", start_ms: 0, end_ms: 3000,
  }
  vi.spyOn(projectClient, "voiceprint").mockResolvedValue(source)
  vi.spyOn(projectClient, "voiceprintAudio")
    .mockRejectedValueOnce(new ProjectClientError(503, { code: "test_unavailable", message: "暂时无法读取。", request_id: "temporary" }))
    .mockRejectedValueOnce(new ProjectClientError(404, { code: "recorder.voice_match_stale", message: "样本已失效。", request_id: "expired" }))
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "speaker-a", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", updated_at: 1000, status: "reference", name: "阿文", score: 0.87, enrollment_id: source.id },
  }
  const changed = vi.fn()
  render(<VoiceMatchSuggestion recording="recording-a" segment={segment} canConfirm changed={changed}
    revision={0} initiallyOpen openSource={vi.fn()} />)
  fireEvent.click(await screen.findByRole("button", { name: "回听匹配样本" }))
  expect(await screen.findByRole("alert")).toHaveTextContent("暂时无法读取。")
  expect(screen.getByRole("button", { name: "确认是阿文" })).toBeEnabled()
  expect(changed).not.toHaveBeenCalled()

  fireEvent.click(screen.getByRole("button", { name: "重新读取样本" }))
  expect(await screen.findByText("声纹候选已失效，可手动标注。")).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认是阿文" })).not.toBeInTheDocument()
  expect(changed).toHaveBeenCalledOnce()
})

it("retires an explicitly expired match while letting a temporary failure retry", async () => {
  const submit = vi.spyOn(projectClient, "labelSpeaker")
    .mockRejectedValueOnce(new ProjectClientError(503, { code: "test_unavailable", message: "暂时无法保存。", request_id: "temporary" }))
    .mockRejectedValueOnce(new ProjectClientError(409, { code: "recorder.voice_match_stale", message: "声纹候选已失效。", request_id: "expired" }))
  const segment: TranscriptSegment = {
    id: "segment-a", speaker_local_id: "speaker-a", assignment_revision: 0, text: "发言", start_ms: 0, end_ms: 3000,
    voice_match: { id: "match-a", updated_at: 1000, status: "reference", name: "阿文", score: 0.87 },
  }
  const props = { recording: "recording-a", canConfirm: true, changed: vi.fn(), revision: 0, initiallyOpen: true, openSource: vi.fn() }
  const { rerender } = render(<VoiceMatchSuggestion {...props} segment={segment} />)

  const confirm = screen.getByRole("button", { name: "确认是阿文" })
  fireEvent.click(confirm)
  await screen.findByRole("alert")
  expect(confirm).toBeEnabled()
  expect(props.changed).not.toHaveBeenCalled()

  fireEvent.click(confirm)
  await screen.findByText("声纹候选已失效，可手动标注。")
  expect(props.changed).toHaveBeenCalledOnce()
  expect(submit.mock.calls[0][1]).toMatchObject({ candidate_id: "match-a", candidate_updated_at: 1000 })
  expect(submit.mock.calls[1]).toEqual(submit.mock.calls[0])
  expect(confirm).not.toBeInTheDocument()
  expect(screen.queryByText(/阿文|余弦相似度/)).not.toBeInTheDocument()

  rerender(<VoiceMatchSuggestion {...props} segment={{ ...segment, voice_match: { ...segment.voice_match!, updated_at: 2000, name: "小林" } }} />)
  expect(screen.getByRole("button", { name: "确认是小林" })).toBeEnabled()
})
