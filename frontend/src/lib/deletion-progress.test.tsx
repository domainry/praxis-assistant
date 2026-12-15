import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { ProjectClientError, type DeletionProgress } from "@/project-client"
import { useDeletionProgress } from "./deletion-progress"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

function gatewayError(status: number, retryAfterAt?: number) {
  return new ProjectClientError(status, { code: "backend.busy", message: "等待重试", request_id: "test" }, retryAfterAt)
}

const deleting: DeletionProgress = { status: "deleting", can_retry: false }

it("resumes a confirmed stalled sequence only once and leaves another failure to the owner", async () => {
  vi.useFakeTimers()
  const read = vi.fn().mockResolvedValueOnce(deleting).mockResolvedValue({ ...deleting, can_retry: true, retry_sequence: 8 })
  const resume = vi.fn().mockResolvedValue(deleting)
  const completed = vi.fn()
  const { result } = renderHook(() => useDeletionProgress("entry", read, completed, resume))
  await act(async () => {})
  result.current.watchConfirmed("entry")
  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
  expect(resume).toHaveBeenCalledExactlyOnceWith("entry", 8, expect.any(AbortSignal))
  expect(result.current.phase).toBe("working")
  await act(async () => { await vi.advanceTimersByTimeAsync(10_000) })
  expect(resume).toHaveBeenCalledOnce()
  expect(result.current.phase).toBe("retry")
  expect(completed).not.toHaveBeenCalled()
})

it("only observes existing receipts and discards consent to resume when switching targets", async () => {
  vi.useFakeTimers()
  const read = vi.fn().mockResolvedValue({ ...deleting, can_retry: true, retry_sequence: 8 })
  const resume = vi.fn()
  const completed = vi.fn()
  const { result, rerender } = renderHook((id) => useDeletionProgress(id, read, completed, resume), { initialProps: "a" })
  await act(async () => {})
  expect(result.current.phase).toBe("retry")
  result.current.watchConfirmed("a")
  rerender("b")
  await act(async () => {})
  rerender("a")
  await act(async () => { await vi.advanceTimersByTimeAsync(4000) })
  expect(resume).not.toHaveBeenCalled()
})

it("rechecks the receipt after a throttled resume without sending a second mutation", async () => {
  vi.useFakeTimers()
  const read = vi.fn().mockResolvedValueOnce(deleting)
    .mockResolvedValueOnce({ ...deleting, can_retry: true, retry_sequence: 5 })
    .mockResolvedValue({ status: "complete", can_retry: false })
  const resume = vi.fn().mockRejectedValue(gatewayError(503, Date.now() + 8000))
  const completed = vi.fn()
  const { result } = renderHook(() => useDeletionProgress("a", read, completed, resume))
  await act(async () => {})
  result.current.watchConfirmed("a")
  await act(async () => { await vi.advanceTimersByTimeAsync(7999) })
  expect(read).toHaveBeenCalledTimes(2)
  await act(async () => { await vi.advanceTimersByTimeAsync(1) })
  expect(completed).toHaveBeenCalledExactlyOnceWith("a")
  expect(resume).toHaveBeenCalledOnce()
})

it.each([429, 503])("waits for Retry-After on %s and reads completion once", async (status) => {
  vi.useFakeTimers()
  const complete = vi.fn()
  const read = vi.fn<(id: string, signal: AbortSignal) => Promise<DeletionProgress>>()
    .mockRejectedValueOnce(gatewayError(status, Date.now() + 5000))
    .mockResolvedValueOnce(deleting)
    .mockResolvedValueOnce({ status: "complete", can_retry: false })
  const { result } = renderHook(() => useDeletionProgress("entry", read, complete))

  await act(async () => { await vi.advanceTimersByTimeAsync(4999) })
  expect(read).toHaveBeenCalledTimes(1)
  expect(result.current.phase).toBe("unavailable")
  expect(complete).not.toHaveBeenCalled()

  await act(async () => { await vi.advanceTimersByTimeAsync(1) })
  expect(read).toHaveBeenCalledTimes(2)
  expect(result.current.phase).toBe("working")

  await act(async () => { await vi.advanceTimersByTimeAsync(10_000) })
  expect(read).toHaveBeenCalledTimes(3)
  expect(complete).toHaveBeenCalledExactlyOnceWith("entry")
})

it("keeps the usual interval when there is no Retry-After and cancels on unmount", async () => {
  vi.useFakeTimers()
  const complete = vi.fn()
  const read = vi.fn<(id: string, signal: AbortSignal) => Promise<DeletionProgress>>()
    .mockRejectedValueOnce(gatewayError(503))
    .mockResolvedValue({ ...deleting, can_retry: true })
  const { result, unmount } = renderHook(() => useDeletionProgress("entry", read, complete))

  await act(async () => { await vi.advanceTimersByTimeAsync(1999) })
  expect(read).toHaveBeenCalledTimes(1)
  await act(async () => { await vi.advanceTimersByTimeAsync(1) })
  expect(result.current.phase).toBe("retry")
  expect(read).toHaveBeenCalledTimes(2)

  unmount()
  expect(read.mock.calls[1][1].aborted).toBe(true)
  await act(async () => { await vi.advanceTimersByTimeAsync(10_000) })
  expect(read).toHaveBeenCalledTimes(2)
  expect(complete).not.toHaveBeenCalled()
})
