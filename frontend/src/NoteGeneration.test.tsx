import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { NoteGeneration } from "./NoteGeneration"
import { projectClient } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it("reports persisted batch progress while a note is generating and after a recoverable failure", async () => {
  vi.useFakeTimers()
  const queued = { status: "queued", attempt: 1, count: 0, completed_batches: 0, configured: true, can_generate: true, can_resume: false } as const
  vi.spyOn(projectClient, "noteGeneration")
    .mockResolvedValueOnce(queued)
    .mockResolvedValueOnce({ ...queued, completed_batches: 1 })
    .mockResolvedValue({ ...queued, status: "failed", template: "memo", completed_batches: 2, can_resume: true, failure_message: "录音整理模型请求超时。" })
  await act(async () => { render(<NoteGeneration recording="recording" completed={vi.fn()} />) })
  expect(screen.getByRole("status")).toHaveTextContent("正在生成笔记草稿…")

  await act(async () => { await vi.advanceTimersByTimeAsync(1800) })
  expect(screen.getByRole("status")).toHaveTextContent("已完成 1 批。正在生成笔记草稿…")

  await act(async () => { await vi.advanceTimersByTimeAsync(1800) })
  expect(screen.getByRole("alert")).toHaveTextContent("录音整理模型请求超时。已完成 2 批。")
  expect(screen.getByRole("button", { name: "继续生成 AI 草稿" })).toBeEnabled()
  const format = screen.getByRole("combobox", { name: "整理格式" })
  expect(format).toHaveValue("memo")
  expect(format).toBeDisabled()
})

it("starts with automatic notes and sends the selected format only after confirmation", async () => {
  const idle = { status: "idle", attempt: 0, count: 0, completed_batches: 0, configured: true, can_generate: true, can_resume: false } as const
  vi.spyOn(projectClient, "noteGeneration").mockResolvedValue(idle)
  const generate = vi.spyOn(projectClient, "generateNoteDrafts").mockResolvedValue({ ...idle, status: "queued", attempt: 1 })
  render(<NoteGeneration recording="example" completed={vi.fn()} />)
  const format = await screen.findByRole("combobox", { name: "整理格式" })
  expect(format).toHaveValue("general")
  expect(screen.getByRole("option", { name: "会议纪要" })).toHaveValue("minutes")
  fireEvent.change(format, { target: { value: "conversation" } })
  fireEvent.click(screen.getByRole("button", { name: "生成 AI 草稿" }))
  expect(generate).not.toHaveBeenCalled()
  expect(format).toBeDisabled()
  fireEvent.click(screen.getByRole("button", { name: "确认生成" }))
  await waitFor(() => expect(generate).toHaveBeenCalledWith("example", 0, false, expect.any(String), "conversation"))
})
