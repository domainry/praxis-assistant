import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { TranscriptTextForm } from "./TranscriptTextForm"
import { projectClient, type TranscriptSegment } from "./project-client"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it("keeps the version the editor opened when the transcript refreshes", async () => {
  const submit = vi.spyOn(projectClient, "editTranscriptText").mockResolvedValue({ id: "segment-a" })
  const before: TranscriptSegment = { id: "segment-a", start_ms: 500, end_ms: 1200, text: "打开时的文案", text_sha256: "before", assignment_revision: 0 }
  const handlers = { close: vi.fn(), reload: vi.fn(), saved: vi.fn() }
  const { rerender } = render(<TranscriptTextForm recording="recording-a" segment={before} {...handlers} />)
  fireEvent.change(screen.getByRole("textbox", { name: "转录文案" }), { target: { value: "本地未保存的修正" } })
  rerender(<TranscriptTextForm recording="recording-a" segment={{ ...before, text: "另一位编辑保存的文案", text_sha256: "updated" }} {...handlers} />)
  fireEvent.click(screen.getByRole("button", { name: "保存文案" }))
  await waitFor(() => expect(handlers.saved).toHaveBeenCalledOnce())
  expect(submit).toHaveBeenCalledWith("recording-a", {
    segment_id: "segment-a", expected_text_sha256: "before", text: "本地未保存的修正",
  }, expect.any(String))
})
