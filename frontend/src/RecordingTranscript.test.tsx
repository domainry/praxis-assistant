import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { RecordingTranscript } from "./RecordingTranscript"
import { projectClient, ProjectClientError, type TranscriptPage } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it("automatically retries a failed progress update and stops if access is lost", async () => {
  const running: TranscriptPage = { status: "running", can_retry: false, can_label: false, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, items: [], page: 1, has_next: false }
  const read = vi.spyOn(projectClient, "recordingTranscript")
    .mockResolvedValueOnce(running)
    .mockRejectedValueOnce(new ProjectClientError(503, { code: "unavailable", message: "暂时无法读取转录。", request_id: "transient" }))
    .mockResolvedValueOnce(running)
    .mockRejectedValue(new ProjectClientError(404, { code: "not_found", message: "录音已不可查看。", request_id: "unavailable" }))
  vi.useFakeTimers()
  await act(async () => {
    render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
      onSeek={vi.fn()} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  })
  expect(read).toHaveBeenCalledOnce()
  const reconnecting = "暂时无法更新转录，稍后会自动重试。"

  await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
  expect(screen.getByText("正在分析录音…")).toBeVisible()
  expect(screen.getByText(reconnecting)).toBeVisible()

  await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
  expect(screen.queryByText(reconnecting)).not.toBeInTheDocument()
  expect(screen.getByText("正在分析录音…")).toBeVisible()

  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
  expect(screen.getByRole("alert")).toHaveTextContent("录音已不可查看。")
  expect(screen.queryByText("正在分析录音…")).not.toBeInTheDocument()
  expect(read).toHaveBeenCalledTimes(4)
})

it("locates the transcript from the current playhead without seeking the audio", async () => {
  const first: TranscriptPage = { status: "succeeded", can_retry: false, can_label: false, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, page: 1, has_next: true,
    items: [{ id: "earlier", start_ms: 500, end_ms: 1000, text: "第一段发言", assignment_revision: 0 }] }
  const resolved = { ...first, page: 2, has_next: false, resolved_segment_id: "later",
    items: [{ id: "later", start_ms: 2000, end_ms: 3000, text: "第二段发言", assignment_revision: 0 }] }
  const read = vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(first).mockResolvedValue(resolved)
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  const seek = vi.fn()
  render(<RecordingTranscript recordingID="recording" playhead={2500.8} ready directoryRevision={0}
    onSeek={seek} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)

  fireEvent.click(await screen.findByRole("button", { name: "定位播放位置" }))
  await waitFor(() => expect(screen.getByText("第二段发言").closest("li")).toHaveFocus())
  expect(screen.getByText("第 2 页")).toBeVisible()
  expect(read).toHaveBeenLastCalledWith("recording", { recording_id: "recording", start_ms: 2500 }, expect.any(AbortSignal))
  expect(seek).not.toHaveBeenCalled()
})

it("submits a literal search, keeps its filter while paging, and opens a result on the full timeline", async () => {
  const ordinary: TranscriptPage = {
    status: "succeeded", can_retry: false, can_label: true, can_edit_text: true,
    can_reassign_speaker: false, can_edit_layout: true, attempt: 1, page: 1, has_next: false,
    items: [{ id: "first", start_ms: 1000, end_ms: 2000, text: "第一段发言", assignment_revision: 0 }],
  }
  const matched = { id: "match", start_ms: 61_150, end_ms: 63_200, text: "查询 10%_ 的情况", assignment_revision: 0 }
  const read = vi.spyOn(projectClient, "recordingTranscript")
    .mockResolvedValueOnce(ordinary)
    .mockResolvedValueOnce({ ...ordinary, items: [matched], has_next: true })
    .mockResolvedValueOnce({ ...ordinary, items: [matched], page: 2 })
    .mockResolvedValue({ ...ordinary, items: [matched], page: 8, resolved_segment_id: matched.id })
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  const seek = vi.fn()
  render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
    onSeek={seek} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)

  fireEvent.change(await screen.findByRole("searchbox", { name: "转录关键词" }), { target: { value: " 10%_ " } })
  expect(read).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole("button", { name: "搜索发言" }))
  expect(await screen.findByText(matched.text)).toBeVisible()
  expect(read).toHaveBeenLastCalledWith("recording", { keyword: "10%_", page: 1 }, expect.any(AbortSignal))
  fireEvent.click(screen.getByRole("button", { name: "下一页" }))
  expect(await screen.findByText("第 2 页")).toBeVisible()
  expect(read).toHaveBeenLastCalledWith("recording", { keyword: "10%_", page: 2 }, expect.any(AbortSignal))
  expect(screen.queryByRole("button", { name: /分段调整/ })).not.toBeInTheDocument()

  fireEvent.click(screen.getByRole("button", { name: "回听匹配发言 00:01:01.150" }))
  await waitFor(() => expect(screen.getByText(matched.text).closest("li")).toHaveFocus())
  expect(read).toHaveBeenLastCalledWith("recording", {
    recording_id: "recording", start_ms: matched.start_ms, segment_id: matched.id,
  }, expect.any(AbortSignal))
  expect(seek).toHaveBeenCalledExactlyOnceWith(matched.start_ms)
})

it("locates the selected voice sample in the actual occasion across transcript pages", async () => {
  const sample = { segment_id: "sample", enrollment_id: "selected-sample", start_ms: 23110, end_ms: 25510,
    scene_name: "项目现场", occasion_title: "下午复盘", occasion_location: "南楼复盘室" }
  const earlier = { id: "earlier", start_ms: 500, end_ms: 3000, text: "上午讨论", contact_name: "已标注联系人",
    speaker_local_id: "0", assignment_revision: 1, voice_enrollment: { status: "registered" as const, source: sample } }
  const source = { ...earlier, id: "sample", text: "实际取样发言", start_ms: 23000, end_ms: 26000 }
  const first: TranscriptPage = { status: "succeeded", can_retry: false, can_label: false, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, items: [earlier], page: 1, has_next: true }
  const resolved = { ...first, page: 2, has_next: false, resolved_segment_id: source.id,
    items: [{ ...earlier, id: "before-sample", start_ms: 20000, end_ms: 22000, text: "同页较早发言" }, source] }
  const read = vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(first).mockResolvedValue(resolved)
  const readSpeakers = vi.spyOn(projectClient, "recordingSpeakers")
    .mockResolvedValue({ items: [{ id: "contact", name: "后场同事" }], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  const seek = vi.fn()
  render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
    onSeek={seek} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)

  const context = "样本来源 · 00:00:23.110 至 00:00:25.510"
  expect(await screen.findByText(context)).toBeVisible()
  expect(screen.getByText("标签 · 下午复盘")).toBeVisible()
  expect(screen.getByText("地点 · 南楼复盘室")).toBeVisible()
  expect(readSpeakers).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "同场已确认发言人" }))
  expect(await screen.findByText("后场同事")).toBeVisible()
  expect(readSpeakers).toHaveBeenCalledWith("recording", "selected-sample", 1, expect.any(AbortSignal))
  fireEvent.click(screen.getByRole("button", { name: "定位声纹来源" }))
  const sampleLine = (await screen.findByText("实际取样发言")).closest("li")
  await waitFor(() => expect(sampleLine).toHaveFocus())
  expect(screen.getByText(context).closest("li")).toBe(sampleLine)
  expect(seek).toHaveBeenCalledWith(sample.start_ms)
  expect(read).toHaveBeenLastCalledWith("recording", { recording_id: "recording", start_ms: sample.start_ms, segment_id: sample.segment_id }, expect.any(AbortSignal))
})

it.each([false, true])("keeps the comparison at the selected utterance across a page change (%s)", async (crossPage) => {
  const match = { id: "suggestion", updated_at: 123, status: "reference" as const, name: "小林",
    probe: { segment_id: "probe", start_ms: 4100 } }
  const first = { id: "brief", start_ms: 30, end_ms: 580, text: "你好", speaker_local_id: "0",
    assignment_revision: 0, voice_match: match }
  const probe = { ...first, id: "probe", start_ms: 4100, end_ms: 8900, text: "这里是实际比对的长句" }
  const page: TranscriptPage = { status: "succeeded", can_retry: false, can_label: true, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, page: 1, has_next: crossPage,
    items: crossPage ? [first] : [first, probe] }
  const located = { ...page, has_next: false, page: crossPage ? 2 : 1, resolved_segment_id: probe.id,
    items: [crossPage ? { ...first, id: "another" } : first, probe] }
  vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(page).mockResolvedValue(located)
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  const submit = vi.spyOn(projectClient, "labelSpeaker").mockResolvedValue({ id: probe.id })
  const seek = vi.fn()
  render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
    onSeek={seek} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  fireEvent.click(await screen.findByRole("button", { name: "查看声纹参考" }))
  fireEvent.click(screen.getByRole("button", { name: "定位比对发言" }))
  const confirm = await screen.findByRole("button", { name: "确认是小林" })
  const line = screen.getByText(probe.text).closest("li")
  await waitFor(() => expect(line).toHaveFocus())
  expect(confirm.closest("li")).toBe(line)
  expect(screen.queryByRole("button", { name: "查看声纹参考" })).not.toBeInTheDocument()
  expect(seek).toHaveBeenCalledWith(4100)
  expect(submit).not.toHaveBeenCalled()
  fireEvent.click(confirm)
  await waitFor(() => expect(submit).toHaveBeenCalledOnce())
  expect(submit.mock.calls[0][1]).toEqual({ segment_id: "probe", expected_speaker: "0", expected_revision: 0,
    candidate_id: "suggestion", candidate_updated_at: 123 })
})

it("restores a disputed comparison after source playback and closes it when the suggestion changes", async () => {
  const review = { recording_id: "recording", start_ms: 4210, segment_id: "probe", match_id: "same-id", match_updated_at: 123 }
  const match = { id: "same-id", updated_at: 123, status: "reference" as const, name: "小林",
    failure_code: "recorder.voice_reference_conflict" }
  const brief = { id: "brief", start_ms: 50, end_ms: 510, text: "大家好", speaker_local_id: "0",
    assignment_revision: 0, voice_match: match }
  const probe = { ...brief, id: "probe", start_ms: 4210, end_ms: 7200, text: "今天讨论一下安排" }
  const page: TranscriptPage = { status: "succeeded", can_retry: false, can_label: true, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, page: 1, has_next: false,
    resolved_segment_id: "probe", items: [brief, probe] }
  const replacement = { ...match, updated_at: 456, name: "小李", failure_code: undefined }
  vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(page).mockResolvedValue({
    ...page, items: page.items.map((item) => ({ ...item, voice_match: replacement })),
  })
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  render(<RecordingTranscript recordingID="recording" playhead={4210} ready directoryRevision={0}
    source={review} review={review} onSeek={vi.fn()} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  const line = (await screen.findByText(probe.text)).closest("li")
  expect(screen.getByText("对照样本 · 小林").closest("li")).toBe(line)
  expect(screen.queryByRole("button", { name: "确认是小林" })).not.toBeInTheDocument()
  fireEvent(document, new Event("visibilitychange"))
  await screen.findByRole("button", { name: "查看声纹参考" })
  expect(screen.queryByText(/小林|小李/)).not.toBeInTheDocument()
})

it("refreshes an idle transcript after returning and repeats a read already in flight", async () => {
  const first: TranscriptPage = { status: "succeeded", can_retry: false, can_label: true, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, page: 1, has_next: false,
    items: [{ id: "utterance", start_ms: 500, end_ms: 3000, text: "发言", contact_name: "首次标注",
      speaker_local_id: "0", assignment_revision: 1, voice_enrollment: { status: "needs_consent" } }] }
  const corrected: TranscriptPage = { ...first, items: [
    { ...first.items[0], contact_name: "更正标注的联系人", assignment_revision: 2, voice_enrollment: { status: "registered" } },
  ] }
  let completeRead!: (page: TranscriptPage) => void
  const pending = new Promise<TranscriptPage>((resolve) => { completeRead = resolve })
  const read = vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(first).mockReturnValueOnce(pending).mockResolvedValue(corrected)
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  const hidden = vi.spyOn(document, "hidden", "get")
  function visibility(isHidden: boolean) {
    hidden.mockReturnValue(isHidden)
    fireEvent(document, new Event("visibilitychange"))
  }
  render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
    onSeek={vi.fn()} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  expect(await screen.findByText("首次标注")).toBeVisible()
  visibility(true)
  expect(read).toHaveBeenCalledTimes(1)
  visibility(false)
  expect(read).toHaveBeenCalledTimes(2)
  visibility(true)
  visibility(false)
  expect(read).toHaveBeenCalledTimes(2)

  await act(async () => { completeRead(first) })
  expect(read).toHaveBeenCalledTimes(3)
  expect(screen.getByText("更正标注的联系人")).toBeVisible()
  expect(screen.getByText("已登记声纹。")).toBeVisible()
})

it("removes a disappeared contact from the transcript and closes the editor using that contact", async () => {
  const speech = { id: "utterance", start_ms: 500, end_ms: 3000, text: "保留原发言", speaker_local_id: "0", assignment_revision: 1 }
  const labelled: TranscriptPage = { status: "succeeded", can_retry: false, can_label: true, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, page: 1, has_next: false,
    items: [{ ...speech, contact_id: "contact", contact_name: "待删除联系人", contact_status: "active",
      voice_enrollment: { status: "needs_consent" } }] }
  const removed = { ...labelled, items: [{ ...speech, assignment_revision: 2 }] }
  const read = vi.spyOn(projectClient, "recordingTranscript")
    .mockResolvedValueOnce(labelled).mockResolvedValueOnce(labelled).mockResolvedValue(removed)
  vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ items: [], page: 1, has_next: false })
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({ status: "idle", attempt: 0, count: 0, completed_batches: 0,
    configured: false, can_generate: false, can_resume: false })
  vi.useFakeTimers()
  await act(async () => {
    render(<RecordingTranscript recordingID="recording" playhead={0} ready directoryRevision={0}
      onSeek={vi.fn()} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  })

  const edit = screen.getByRole("button", { name: "标注说话人 1" })
  fireEvent.click(edit)
  expect(screen.getAllByText("待删除联系人")).toHaveLength(2)
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(screen.getByRole("form", { name: "标注说话人" })).toBeVisible()

  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(screen.queryByText("待删除联系人")).not.toBeInTheDocument()
  expect(screen.queryByRole("form", { name: "标注说话人" })).not.toBeInTheDocument()
  expect(screen.getByText("保留原发言")).toBeVisible()

  fireEvent.click(screen.getByRole("button", { name: "标注说话人 1" }))
  expect(screen.getByRole("textbox", { name: "新联系人姓名" })).toBeVisible()
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(read).toHaveBeenCalledTimes(3)
})
