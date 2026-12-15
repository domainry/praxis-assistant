import { cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { VoiceprintLibrary } from "./VoiceprintLibrary"
import { projectClient, type VoiceprintEntry } from "./project-client"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const source: VoiceprintEntry = {
  id: "voice", contact_id: "a", contact_name: "小周", title: "周会", recording_id: "r", start_ms: 1200, status: "registered",
}

it("distinguishes retained, playable, processing and rejected voiceprints", async () => {
  const open = vi.fn()
  vi.spyOn(projectClient, "voiceprints").mockResolvedValue({
    items: [
      source,
      { ...source, id: "retained", recording_id: "", title: "", start_ms: 0 },
      { ...source, id: "pending", status: "queued" },
      { ...source, id: "rejected", status: "rejected", failure_code: "recorder.voice_sample_low_quality", failure_message: "有效语音不足。" },
    ], page: 1, has_next: false,
  })
  render(<VoiceprintLibrary active revision={0} open={open} />)
  const [playable, retained, pending, rejected] = await screen.findAllByRole("listitem")
  expect(within(playable).getByRole("button", { name: "回听样本" })).toBeVisible()
  expect(retained).toHaveTextContent("已登记")
  expect(retained).toHaveTextContent("原录音已删除")
  expect(within(retained).queryByRole("button")).toBeNull()
  expect(pending).toHaveTextContent("登记中")
  expect(rejected).toHaveTextContent("质检未通过")
  expect(rejected).toHaveTextContent("有效语音不足。")
  expect(within(rejected).queryByRole("button", { name: "回听样本" })).toBeNull()
  fireEvent.click(within(rejected).getByRole("button", { name: "打开来源录音" }))
  expect(open).toHaveBeenCalledWith(expect.objectContaining({ recording_id: "r", start_ms: 1200 }))
})

it("opens the person filter outside an empty archive and applies the selection", async () => {
  const load = vi.spyOn(projectClient, "voiceprints").mockResolvedValueOnce({ items: [], page: 1, has_next: false })
    .mockResolvedValue({ items: [source], page: 1, has_next: false })
  vi.spyOn(projectClient, "directory").mockResolvedValue({ items: [{ id: "a", name: "小周" }], page: 1, has_next: false })
  render(<VoiceprintLibrary active revision={0} open={vi.fn()} />)
  await screen.findByText(/暂无声纹登记记录/)
  fireEvent.click(screen.getByRole("button", { name: "按人物筛选" }))
  const option = await screen.findByRole("button", { name: "小周" })
  expect(option.closest(".recording-archive")).toBeNull()
  fireEvent.click(option)
  await screen.findByText("已登记")
  expect(load).toHaveBeenLastCalledWith(1, { contact: "a" }, expect.any(AbortSignal))
})
