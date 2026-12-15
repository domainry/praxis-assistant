import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { useDirectoryPage } from "./DirectoryPicker"
import { ProjectClientError, type DirectoryPage } from "./project-client"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it.each([429, 503])("honors Retry-After on %s including foreground refresh", async (status) => {
  vi.useFakeTimers()
  vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const refreshWhile = () => true
  const load = vi.fn().mockResolvedValueOnce({ items: [], page: 1, has_next: false })
    .mockRejectedValueOnce(new ProjectClientError(status, { code: "unavailable", message: "等待", request_id: "test" }, Date.now() + 8500))
    .mockResolvedValue({ items: [], page: 1, has_next: false })
  renderHook(() => useDirectoryPage(load, 1, "", 0, true, { refreshWhile }))
  await act(async () => { await vi.advanceTimersByTimeAsync(4000) })
  act(() => { document.dispatchEvent(new Event("visibilitychange")) })
  await act(async () => { await vi.advanceTimersByTimeAsync(4499) })
  expect(load).toHaveBeenCalledTimes(2)
  await act(async () => { await vi.advanceTimersByTimeAsync(1) })
  expect(load).toHaveBeenCalledTimes(3)
})

it("refreshes exposed results in the foreground and stops when the results are gone", async () => {
  const visible = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const listed = { items: ["visible"], page: 1, has_next: false }
  const empty = { ...listed, items: [] }
  const load = vi.fn()
    .mockResolvedValueOnce(listed)
    .mockRejectedValueOnce(new ProjectClientError(503, { code: "unavailable", message: "暂时不可用", request_id: "retry" }))
    .mockResolvedValueOnce(empty)
  const refreshWhile = (value: DirectoryPage<string>) => value.items.length > 0
  vi.useFakeTimers()
  const { result } = renderHook(() => useDirectoryPage(load, 1, "", 0, true, { refreshWhile }))
  await act(async () => {})
  expect(result.current.value).toEqual(listed)

  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(result.current.value).toEqual(listed)
  expect(result.current.error).toBe("")

  visible.mockReturnValue(true)
  act(() => { document.dispatchEvent(new Event("visibilitychange")) })
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(load).toHaveBeenCalledTimes(2)

  visible.mockReturnValue(false)
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect(result.current.value).toEqual(empty)
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(load).toHaveBeenCalledTimes(3)
})

it("refreshes an empty page on return without polling it", async () => {
  vi.useFakeTimers()
  const visible = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const empty = { items: [], page: 2, has_next: false }
  const added = { ...empty, items: ["new occasion"] }
  const load = vi.fn().mockResolvedValueOnce(empty).mockResolvedValueOnce(added)
  const { result } = renderHook(() => useDirectoryPage(load, 2, "", 0, true, { refreshOnForeground: true }))
  await act(async () => {})
  expect(result.current.value).toEqual(empty)

  visible.mockReturnValue(true)
  act(() => { document.dispatchEvent(new Event("visibilitychange")) })
  await act(async () => { await vi.advanceTimersByTimeAsync(9000) })
  expect(load).toHaveBeenCalledTimes(1)

  visible.mockReturnValue(false)
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect(load).toHaveBeenLastCalledWith(2, "", expect.any(AbortSignal))
  expect(result.current.value).toEqual(added)
  await act(async () => { await vi.advanceTimersByTimeAsync(9000) })
  expect(load).toHaveBeenCalledTimes(2)
})
