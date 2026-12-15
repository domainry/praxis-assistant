import { beforeEach, describe, expect, it } from "vitest"
import {
  addRecordingHighlight,
  loadRecordingHighlights,
  removeRecordingHighlight,
  saveRecordingHighlights,
} from "./recording-highlights"

describe("recording-highlights persistence", () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it("persists, sorts, and removes star highlights per recording", () => {
    saveRecordingHighlights("rec-1", [
      { id: "b", atMS: 90000, note: "价格底线", createdAt: 2 },
      { id: "a", atMS: 15000, note: "开场目标", createdAt: 1 },
    ])
    const loaded = loadRecordingHighlights("rec-1")
    expect(loaded.map((h) => h.atMS)).toEqual([15000, 90000])

    const added = addRecordingHighlight("rec-1", 45000, "关键承诺")
    expect(added.map((h) => h.atMS)).toEqual([15000, 45000, 90000])

    const afterRemove = removeRecordingHighlight("rec-1", "a")
    expect(afterRemove.map((h) => h.atMS)).toEqual([45000, 90000])
  })
})
