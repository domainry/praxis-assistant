import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import * as auth from "./auth-client"
import { PreviewChanges, startPreview, type PreviewFeed } from "./CapturePreview"
import { projectClient, type PreviewResult, type TranscriptPage } from "./project-client"
import { RecordingTranscript } from "./RecordingTranscript"

const session: auth.IdentitySession = {
  session_id: "session", tenant_id: "tenant", access_token: "access", default_role: "operator", user: { user_id: "user" },
}

function sample(block: number): PreviewResult {
  return { block, items: [{ start_ms: block * 30000 + 300, end_ms: block * 30000 + 1200, text: "旧的预览", temporary_id: `${block + 1}-1` }] }
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

it("previews only acknowledged whole blocks, skips backlog, and rejects results after stop", async () => {
  vi.spyOn(auth, "identitySession").mockReturnValue(session)
  const receive: Array<(value: PreviewResult) => void> = []
  const send = vi.spyOn(projectClient, "previewCapture").mockImplementation(() => new Promise(resolve => receive.push(resolve)))
  const show = vi.fn()
  const task = startPreview("recording", session, new AbortController().signal, show)
  task.uploaded(479999)
  expect(send).not.toHaveBeenCalled()
  for (const block of [1, 2, 2, 3]) task.uploaded(block * 480000)
  expect(send).toHaveBeenCalledOnce()
  receive[0](sample(0))
  await Promise.resolve()
  expect(send.mock.calls.map(call => call[1])).toEqual([0, 2])
  receive[1](sample(2))
  await Promise.resolve()
  expect(task.snapshot()).toEqual([sample(0), sample(2)])
  task.uploaded(4 * 480000)
  task.stop()
  show.mockClear()
  receive[2](sample(3))
  await Promise.resolve()
  expect(send.mock.calls[2][2].aborted).toBe(true)
  expect(show).not.toHaveBeenCalled()
  expect(task.snapshot()).toEqual([sample(0), sample(2)])
})

it("recovers after a busy model and refuses a wrong block or switched account", async () => {
  const account = vi.spyOn(auth, "identitySession").mockReturnValue(session)
  vi.spyOn(projectClient, "previewCapture").mockRejectedValueOnce(new Error("busy"))
    .mockResolvedValueOnce(sample(0)).mockResolvedValueOnce(sample(2)).mockResolvedValueOnce(sample(3))
  const changes: PreviewFeed[] = []
  const task = startPreview("capture", session, new AbortController().signal, value => changes.push(value))
  for (const n of [1, 2, 3, 4]) {
    task.uploaded(n * 480000)
    if (n === 4) account.mockReturnValue(null)
    await Promise.resolve()
  }
  expect(task.snapshot()).toEqual([sample(2)])
  expect(changes.map(row => row.state)).toEqual(["waiting", "working", "unavailable", "working", "unavailable", "working", "ready", "working", "unavailable"])
})

it("replaces preview once, preserves provenance after relabeling and seeks the original interval", async () => {
  const queued: TranscriptPage = { status: "queued", can_retry: false, can_label: false, can_edit_text: false,
    can_reassign_speaker: false, can_edit_layout: false, attempt: 1, items: [], page: 1, has_next: false }
  const final: TranscriptPage = { ...queued, status: "succeeded", items: [{
    id: "final", start_ms: 0, end_ms: 1800, speaker_local_id: "2", text: "整场分析的句子", assignment_revision: 1,
    contact_name: "已确认人物", contact_id: "contact", preview: [{ start_ms: 300, end_ms: 1200, temporary_id: "1-1", bounds_changed: true, text_changed: true }],
  }] }
  vi.spyOn(projectClient, "recordingTranscript").mockResolvedValueOnce(queued).mockResolvedValueOnce({ ...queued, status: "running" }).mockResolvedValue(final)
  vi.useFakeTimers()
  const seek = vi.fn()
  await act(async () => {
    render(<RecordingTranscript recordingID="example" preview={[sample(0)]} playhead={0} ready directoryRevision={0}
      onSeek={seek} onStatus={vi.fn()} onOpenVoiceSource={vi.fn()} onEvidenceChange={vi.fn()} />)
  })
  expect(screen.getByText("旧的预览")).toBeVisible()
  await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
  expect(screen.getAllByText("旧的预览")).toHaveLength(1)
  await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
  expect(screen.queryByText("旧的预览")).not.toBeInTheDocument()
  expect(screen.getAllByText("整场分析的句子")).toHaveLength(1)
  fireEvent.click(screen.getByRole("button", { name: "查看预览记录" }))
  expect(screen.getByText("临时 1-1")).toBeVisible()
  expect(screen.getByText(/完整转录 · 说话人 3/)).toHaveTextContent("已确认人物")
  fireEvent.click(screen.getByRole("button", { name: /回听预览位置/ }))
  expect(seek).toHaveBeenCalledWith(300)
})

it("keeps a matching speaker out of the comparison and collapses the preview on demand", () => {
  render(<PreviewChanges changes={[{ start_ms: 0, end_ms: 1200, temporary_id: "1-1", bounds_changed: false, text_changed: false }]}
    speaker="说话人 1" original="说话人 1" ready seek={vi.fn()} />)
  const toggle = screen.getByRole("button", { name: "查看预览记录" })
  expect(screen.queryByText("文字一致")).toBeNull()
  fireEvent.click(toggle)
  expect(screen.getByText("文字一致")).toBeVisible()
  expect(screen.queryByText(/说话人 1/)).toBeNull()
  fireEvent.click(toggle)
  expect(screen.queryByText("文字一致")).toBeNull()
})
