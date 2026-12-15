import { fireEvent, render, screen } from "@testing-library/react"
import { expect, test, vi } from "vitest"

import { RecordingOverlapReview } from "./RecordingOverlapReview"
import { projectClient } from "./project-client"

test("checks one captured playhead and jumps to the detected interval", async () => {
  const result = { start_ms: 1000, end_ms: 13_000, intervals: [{ start_ms: 7400, end_ms: 7900 }] }
  const review = vi.spyOn(projectClient, "reviewOverlap").mockResolvedValue(result)
  const seek = vi.fn()
  try {
    render(<RecordingOverlapReview id="recording" playhead={7000.8} ready seek={seek} />)
    fireEvent.click(screen.getByRole("button", { name: "检查当前播放位置的同时讲话" }))
    expect(review).toHaveBeenCalledExactlyOnceWith("recording", 7000, expect.any(AbortSignal))
    expect((screen.getByRole("button", { name: "正在检查…" }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(await screen.findByRole("button", { name: "跳到可能同时讲话处 00:00:07.400" }))
    expect(seek).toHaveBeenCalledExactlyOnceWith(7400)
  } finally {
    review.mockRestore()
  }
})
