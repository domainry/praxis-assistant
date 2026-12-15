import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { ContactMemories } from "./ContactMemories"
import { NoteReview } from "./NoteReview"
import { projectClient, type NoteEntry, type PersonMemory } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const task: NoteEntry = {
  id: "entry", kind: "task", text: "待核对的待办", status: "draft", revision: 1, assignee_id: "contact", assignee_name: "联系人",
  segment_id: "segment", start_ms: 100, end_ms: 200, source_changed: false, can_review: true, can_remove: true,
}

function setupNote(entry: NoteEntry) {
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue({
    status: "idle", attempt: 0, count: 0, completed_batches: 0, configured: true, can_generate: false, can_resume: false,
  })
  const read = vi.spyOn(projectClient, "noteEntries").mockResolvedValue({ page: 1, has_next: false, items: [entry] })
  render(<NoteReview tasks={entry.kind === "task"} recording="recording" revision={0} ready seek={vi.fn()} changed={vi.fn()} />)
  return read
}

it("requires a new deletion confirmation when an assigned task changes in another session", async () => {
  const read = setupNote(task)
  const remove = vi.spyOn(projectClient, "removeNoteEntry").mockResolvedValue({ id: task.id })
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  fireEvent.click(await screen.findByRole("button", { name: "删除条目" }))
  expect(screen.getByRole("button", { name: "确认删除" })).toBeEnabled()

  const revised: NoteEntry = { ...task, text: "另一个会话已更新", revision: 2 }
  read.mockResolvedValue({ page: 1, has_next: false, items: [revised] })
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect(await screen.findByText(revised.text)).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认删除" })).not.toBeInTheDocument()
  expect(screen.getByText("条目已更新，请重新打开后核对。")).toBeVisible()
  expect(remove).not.toHaveBeenCalled()

  fireEvent.click(screen.getByRole("button", { name: "删除条目" }))
  fireEvent.click(screen.getByRole("button", { name: "确认删除" }))
  await waitFor(() => expect(remove).toHaveBeenCalledExactlyOnceWith("recording", revised, expect.any(String)))
})

it("closes a summary review when its citation changes and keeps playback available", async () => {
  const summary: NoteEntry = { ...task, kind: "discussion", assignee_id: undefined, assignee_name: undefined }
  const read = setupNote(summary)
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  fireEvent.click(await screen.findByRole("button", { name: "核对并确认" }))
  expect(screen.getByRole("form", { name: "确认笔记草稿" })).toBeVisible()

  read.mockResolvedValue({ page: 1, has_next: false, items: [{ ...summary, source_changed: true, can_review: false }] })
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect(await screen.findByText("来源发言已变更，需重新核对。")).toBeVisible()
  expect(screen.queryByRole("form", { name: "确认笔记草稿" })).not.toBeInTheDocument()
  expect(screen.getByRole("button", { name: /回听来源/ })).toBeEnabled()
})

it("drops a stale memory deletion confirmation while retaining the revised memory", async () => {
  const memory: PersonMemory = {
    id: "memory", content: "先前记忆", status: "confirmed", revision: 1, confirmed_at: 1000,
    recording_id: "recording", recording_title: "合成录音", segment_id: "segment", start_ms: 100,
    end_ms: 200, source_changed: false, can_edit: true, can_remove: true,
    occasion_title: "项目讨论", occasion_starts_at: 1797000000000, occasion_location: "北楼会议室",
  }
  const read = vi.spyOn(projectClient, "personMemories").mockResolvedValue({ page: 1, has_next: false, items: [memory] })
  const remove = vi.spyOn(projectClient, "removePersonMemory").mockResolvedValue({ id: memory.id })
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const props = { contact: "contact", changed: vi.fn(), open: vi.fn() }
  const view = render(<ContactMemories {...props} revision={0} />)
  expect(await screen.findByText(/项目讨论.*场合开始.*地点 北楼会议室.*录制时间未知/)).toBeVisible()
  fireEvent.click(await screen.findByRole("button", { name: "删除记忆" }))
  expect(screen.getByRole("button", { name: "确认删除" })).toBeEnabled()

  const changed = { ...memory, content: "新的记忆正文", revision: 2, occasion_location: "南楼会议室", source_changed: true, can_edit: false }
  read.mockResolvedValue({ page: 1, has_next: false, items: [changed] })
  view.rerender(<ContactMemories {...props} revision={1} />)
  expect(await screen.findByText("新的记忆正文")).toBeVisible()
  expect(screen.queryByRole("button", { name: "确认删除" })).not.toBeInTheDocument()
  expect(await screen.findByText("记忆已更新，请重新打开后核对。")).toBeVisible()
  expect(screen.getByText(/地点 南楼会议室/)).toBeVisible()
  expect(screen.getByText("来源发言已变更，需重新核对。")).toBeVisible()
  expect(screen.queryByRole("button", { name: "修改记忆" })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole("button", { name: "回听来源" }))
  expect(props.open).toHaveBeenCalledExactlyOnceWith(changed)
  expect(remove).not.toHaveBeenCalled()
})
