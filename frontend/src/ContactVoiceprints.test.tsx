import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { ContactVoiceprints } from "./ContactVoiceprints"
import { formatRecordingDate } from "./lib/time"
import { projectClient, ProjectClientError, type VoiceprintPage } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function authorizedVoiceprints(epoch: number): VoiceprintPage {
  return { consent_epoch: epoch, authorized_at: 1, can_revoke: true, can_purge: true, items: [], page: 1, has_next: false }
}

it.each([3, 5])("resumes a purge only once while the confirmed epoch still matches %d", async (epoch) => {
  const state: VoiceprintPage = { ...authorizedVoiceprints(epoch), purge: { status: "queued", deleted_vectors: 1 } }
  const read = vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValueOnce(authorizedVoiceprints(3)).mockResolvedValue(state)
  const resume = vi.spyOn(projectClient, "resumeVoiceprintPurge").mockResolvedValue({ status: "queued", deleted_vectors: 1 })
  const purge = vi.spyOn(projectClient, "purgeRevokedVoiceprints").mockResolvedValue({ status: "queued", deleted_vectors: 0 })
  const props = { contact: "contact-a", archived: false, changed: vi.fn(), open: vi.fn() }
  const { rerender } = render(<ContactVoiceprints {...props} revision={0} />)
  fireEvent.click(await screen.findByRole("button", { name: "清除已撤权向量" }))
  fireEvent.click(screen.getByRole("button", { name: "确认清除" }))
  await screen.findByRole("button", { name: "重试清除已撤权向量" })
  expect(purge).toHaveBeenCalledOnce()
  if (epoch === 3) expect(resume).toHaveBeenCalledExactlyOnceWith("contact-a", 3, expect.any(AbortSignal))
  else expect(resume).not.toHaveBeenCalled()
  const count = read.mock.calls.length
  rerender(<ContactVoiceprints {...props} revision={1} />)
  await waitFor(() => expect(read.mock.calls.length).toBeGreaterThan(count))
  expect(resume).toHaveBeenCalledTimes(epoch === 3 ? 1 : 0)
})

it("does not resubmit a pending purge when reopening a contact", async () => {
  vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValue({
    ...authorizedVoiceprints(3), purge: { status: "queued", deleted_vectors: 1 },
  })
  const resume = vi.spyOn(projectClient, "resumeVoiceprintPurge")
  render(<ContactVoiceprints contact="contact-a" archived={false} revision={0} changed={vi.fn()} open={vi.fn()} />)
  await screen.findByRole("button", { name: "重试清除已撤权向量" })
  expect(resume).not.toHaveBeenCalled()
})

it("distinguishes occasions sharing a name and start time by location", async () => {
  const first = { id: "north", title: "产品周会", starts_at: Date.UTC(2026, 10, 30, 2), scene_id: "scene", location: "北楼会议室" }
  const second = { ...first, id: "south", location: "南楼会议室" }
  vi.spyOn(projectClient, "occasions").mockResolvedValue({ items: [first, second], page: 1, has_next: false })
  const read = vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValue({
    ...authorizedVoiceprints(3),
    items: [{ id: "sample", contact_id: "contact-a", contact_name: "阿文", title: "导入录音",
      recording_id: "recording", start_ms: 1500, scene_name: "团队例会", status: "registered",
      occasion_title: second.title, occasion_starts_at: second.starts_at, occasion_location: second.location }],
  })
  render(<ContactVoiceprints contact="contact-a" archived={false} revision={0} changed={vi.fn()} open={vi.fn()} />)
  expect(await screen.findByText(
    `团队例会 · 产品周会 · 场合开始 ${formatRecordingDate(second.starts_at)} · 地点 ${second.location} · 录制时间未知`,
  )).toBeVisible()

  fireEvent.click(screen.getByRole("button", { name: "按场合筛选声纹" }))
  const north = await screen.findByRole("button", { name: `产品周会 · ${formatRecordingDate(first.starts_at)} · ${first.location}` })
  const south = screen.getByRole("button", { name: `产品周会 · ${formatRecordingDate(second.starts_at)} · ${second.location}` })
  expect(north).toBeVisible()
  fireEvent.click(south)
  await waitFor(() => expect(read).toHaveBeenLastCalledWith("contact-a", 1, undefined, second.id, expect.any(AbortSignal)))
})

it("hides an open list of source speakers when the voiceprint becomes unavailable", async () => {
  const sample = { id: "sample", contact_id: "contact-a", contact_name: "阿文", title: "导入录音",
    recording_id: "recording", start_ms: 1500, occasion_title: "产品周会", status: "registered" as const }
  vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValue({ ...authorizedVoiceprints(3), items: [sample] })
  const read = vi.spyOn(projectClient, "voiceprint").mockResolvedValueOnce(sample).mockRejectedValue(new ProjectClientError(404, {
    code: "recorder.voice_match_stale", message: "声纹样本已失效或不可查看。", request_id: "revoked-sample",
  }))
  vi.spyOn(projectClient, "recordingSpeakers").mockResolvedValue({ items: [{ id: "contact-b", name: "阿宁" }], page: 1, has_next: false })
  render(<ContactVoiceprints contact="contact-a" archived={false} revision={0} changed={vi.fn()} open={vi.fn()} />)
  const toggle = await screen.findByRole("button", { name: "同场已确认发言人" })
  expect(read).not.toHaveBeenCalled()

  vi.useFakeTimers()
  await act(async () => { fireEvent.click(toggle) })
  expect(screen.getByText("阿宁")).toBeVisible()
  expect(read).toHaveBeenCalledOnce()
  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })

  expect(screen.getByRole("status")).toHaveTextContent("声纹样本来源已不可查看。")
  expect(screen.queryByText("阿宁")).not.toBeInTheDocument()
  expect(screen.queryByText("导入录音")).not.toBeInTheDocument()
  expect(screen.queryByRole("button", { name: "打开来源录音" })).not.toBeInTheDocument()
  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
  expect(read).toHaveBeenCalledTimes(2)
})

it("refreshes authorization in the foreground and removes expired sample actions", async () => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const sample = { id: "sample", contact_id: "contact-a", contact_name: "阿文", title: "导入录音",
    recording_id: "recording", start_ms: 1500, status: "registered" as const }
  const read = vi.spyOn(projectClient, "contactVoiceprints")
    .mockResolvedValueOnce({ ...authorizedVoiceprints(3), items: [sample] })
    .mockRejectedValueOnce(new ProjectClientError(503, { code: "unavailable", message: "暂时不可用", request_id: "retry" }))
    .mockResolvedValue({ ...authorizedVoiceprints(4), authorized_at: undefined, can_revoke: false, can_purge: false })
  vi.useFakeTimers()
  render(<ContactVoiceprints contact="contact-a" archived={false} revision={0} changed={vi.fn()} open={vi.fn()} />)
  await act(async () => {})
  expect(screen.getByText("导入录音")).toBeVisible()
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(screen.getByText("导入录音")).toBeVisible()

  hidden.mockReturnValue(true)
  act(() => { document.dispatchEvent(new Event("visibilitychange")) })
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(read).toHaveBeenCalledTimes(2)

  hidden.mockReturnValue(false)
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect(screen.getByText(/暂无声纹授权/)).toBeVisible()
  expect(screen.queryByText("导入录音")).not.toBeInTheDocument()
  expect(screen.queryByRole("button", { name: "撤销声纹授权" })).not.toBeInTheDocument()
  expect(screen.queryByRole("button", { name: "回听样本" })).not.toBeInTheDocument()
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(read).toHaveBeenCalledTimes(3)
})

it("requires a new cleanup confirmation when the authorization changes during review", async () => {
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const read = vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValue(authorizedVoiceprints(3))
  const purge = vi.spyOn(projectClient, "purgeRevokedVoiceprints").mockResolvedValue({ status: "queued", deleted_vectors: 0 })
  const props = { contact: "contact-a", archived: false, changed: vi.fn(), open: vi.fn() }
  render(<ContactVoiceprints {...props} revision={0} />)
  fireEvent.click(await screen.findByRole("button", { name: "清除已撤权向量" }))
  const review = within(screen.getByRole("region", { name: "确认清除已撤权向量" }))

  read.mockResolvedValue(authorizedVoiceprints(5))
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  await screen.findByText("声纹授权已变化。请取消后重新确认清除。")
  const staleConfirmation = review.getByRole("button", { name: "确认清除" })
  expect(staleConfirmation).toBeDisabled()
  fireEvent.click(staleConfirmation)
  expect(purge).not.toHaveBeenCalled()

  fireEvent.click(review.getByRole("button", { name: "取消" }))
  fireEvent.click(screen.getByRole("button", { name: "清除已撤权向量" }))
  fireEvent.click(screen.getByRole("button", { name: "确认清除" }))
  await waitFor(() => expect(props.changed).toHaveBeenCalledOnce())
  expect(purge).toHaveBeenCalledExactlyOnceWith("contact-a", 5, expect.any(String))
})

it("refreshes a stale cleanup review after a server conflict without resubmitting", async () => {
  const read = vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValueOnce(authorizedVoiceprints(3))
    .mockResolvedValue(authorizedVoiceprints(5))
  const purge = vi.spyOn(projectClient, "purgeRevokedVoiceprints").mockRejectedValue(new ProjectClientError(409, {
    code: "recorder.voice_consent_invalid", message: "声纹授权状态已变化，请重新读取。", request_id: "stale-review",
  }))
  render(<ContactVoiceprints contact="contact-a" archived={false} revision={0} changed={vi.fn()} open={vi.fn()} />)
  fireEvent.click(await screen.findByRole("button", { name: "清除已撤权向量" }))
  fireEvent.click(screen.getByRole("button", { name: "确认清除" }))

  await screen.findByText("声纹授权已变化。请取消后重新确认清除。")
  expect(read).toHaveBeenCalledTimes(2)
  expect(purge).toHaveBeenCalledExactlyOnceWith("contact-a", 3, expect.any(String))
  expect(screen.getByRole("button", { name: "确认清除" })).toBeDisabled()
})

it("confirms a stalled cleanup with the same authorization epoch and a fresh request", async () => {
  const reading = authorizedVoiceprints(3)
  // Reload starts as soon as the first command succeeds, before the parent
  // necessarily increments its revision. Supply both states up front.
  vi.spyOn(projectClient, "contactVoiceprints").mockResolvedValueOnce(reading)
    .mockResolvedValue({ ...reading, purge: { status: "queued", deleted_vectors: 0 } })
  const resume = vi.spyOn(projectClient, "resumeVoiceprintPurge").mockResolvedValue({ status: "queued", deleted_vectors: 0 })
  const purge = vi.spyOn(projectClient, "purgeRevokedVoiceprints").mockResolvedValue({ status: "queued", deleted_vectors: 0 })
  const props = { contact: "contact-a", archived: false, changed: vi.fn(), open: vi.fn() }
  const { rerender } = render(<ContactVoiceprints {...props} revision={0} />)
  fireEvent.click(await screen.findByRole("button", { name: "清除已撤权向量" }))
  fireEvent.click(screen.getByRole("button", { name: "确认清除" }))
  await waitFor(() => expect(props.changed).toHaveBeenCalledOnce())

  await waitFor(() => expect(resume).toHaveBeenCalledExactlyOnceWith("contact-a", 3, expect.any(AbortSignal)))
  rerender(<ContactVoiceprints {...props} revision={1} />)
  await screen.findByText("向量清除长时间未完成，可以重试。")
  fireEvent.click(screen.getByRole("button", { name: "重试清除已撤权向量" }))
  fireEvent.click(screen.getByRole("button", { name: "确认清除" }))
  await waitFor(() => expect(props.changed).toHaveBeenCalledTimes(2))
  expect(resume).toHaveBeenCalledOnce()
  expect(purge).toHaveBeenCalledTimes(2)
  expect(purge.mock.calls[1].slice(0, 2)).toEqual(["contact-a", 3])
  expect(purge.mock.calls[1][2]).not.toBe(purge.mock.calls[0][2])
})
