import { describe, expect, it } from "vitest"
import { MAX_EXPORT_AUDIO_DURATION_MS, mergeAudioRanges, prepareQuoteExport, totalAudioRangesMS } from "./quote-card-export"

describe("quote card & exact audio export (B04/B05)", () => {
  it("merges overlapping intervals and excludes unselected middle segments (segment 1 & 3 never include segment 2)", () => {
    const merged = mergeAudioRanges([
      { startMS: 10000, endMS: 13000 },
      { startMS: 1000, endMS: 3500 },
      { startMS: 3000, endMS: 4200 },
    ])
    expect(merged).toEqual([
      { startMS: 1000, endMS: 4200 },
      { startMS: 10000, endMS: 13000 },
    ])
    // Exact duration: 3200 + 3000 = 6200ms (no padding, no gap 4200..10000)
    expect(totalAudioRangesMS(merged)).toBe(6200)
  })

  it("enforces max duration limit and keeps short clips exact without outward padding", () => {
    expect(totalAudioRangesMS([{ startMS: 500, endMS: 900 }])).toBe(400)
    expect(totalAudioRangesMS([{ startMS: 0, endMS: MAX_EXPORT_AUDIO_DURATION_MS + 1000 }])).toBeGreaterThan(MAX_EXPORT_AUDIO_DURATION_MS)
  })

  it("uses one identical redacted representation for preview, clipboard text, and PNG card", () => {
    const prepared = prepareQuoteExport(
      "Kenji Sato 东京报价评审",
      [
        { speaker: "Kenji Sato", text: "请联系 kenji@example.jp 或 +81-90-1111-2222，底线 120 美元。", startMS: 12000, endMS: 16000 },
        { speaker: "Tiger", text: "好的 Kenji Sato，我按 $120 准备报价。", startMS: 20000, endMS: 23000 },
      ],
      { enabled: true },
    )
    expect(prepared.title).toContain("[参会人A]")
    expect(prepared.title).not.toContain("Kenji")
    expect(prepared.quotes[0].speaker).toBe("[参会人A]")
    expect(prepared.quotes[1].speaker).toBe("[参会人B]")
    expect(prepared.plainText).toContain("[邮箱已遮蔽]")
    expect(prepared.plainText).toContain("[电话已遮蔽]")
    expect(prepared.plainText).toContain("[金额已遮蔽]")
    expect(prepared.plainText).not.toContain("Kenji")
    expect(prepared.plainText).not.toContain("120")
    expect(prepared.footer).toContain("已执行文本规则脱敏")
  })
})
