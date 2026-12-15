import { describe, expect, it } from "vitest"
import { clamshellSleepIntervals, matchClamshellGap } from "./macos-sleep-evidence.mjs"

const rate = 16_000
const at = (seconds) => Date.parse("2026-12-11T10:07:00+08:00") + seconds * 1000
const log = [
  "2026-12-11 10:07:43 +0800 Sleep        \tEntering Sleep state due to 'Clamshell Sleep':TCPKeepAlive=active",
  "2026-12-11 10:07:45 +0800 DarkWake     \tDarkWake from Deep Idle [CDNP] : due to maintenance",
  "2026-12-11 10:07:48 +0800 Sleep        \tEntering Sleep state due to 'Maintenance Sleep':TCPKeepAlive=active",
  "2026-12-11 10:07:55 +0800 Wake         \tWake from Deep Idle [CDNVA] : due to lid",
].join("\n")
const gap = { kind: "interruption", after_samples: 3 * rate, duration_ms: 12_300 }
const submission = { recorded_at: at(40), samples: 9 * rate, timeline: { gaps: [gap] } }
const worklet = { endedAtMS: at(61), gaps: [{ ...gap, observedAtMS: at(55) + 100 }] }

describe("MacBook sleep evidence", () => {
  it("pairs lid closure with full wake through background maintenance wakes", () => {
    expect(clamshellSleepIntervals(log, at(40), at(61))).toEqual([{ asleepAtMS: at(43), awakeAtMS: at(55) }])
    expect(matchClamshellGap(log, submission, worklet, rate)).toMatchObject({
      asleepAtMS: at(43), awakeAtMS: at(55), gap, gapObservedAtMS: at(55) + 100,
    })
  })

  it("rejects audio gaps without a lid sleep and full wake during the recording", () => {
    const incomplete = log.split("\n").slice(0, 3).join("\n")
    for (const evidence of ["", incomplete, log.replace("Clamshell Sleep", "Idle Sleep")]) {
      expect(matchClamshellGap(evidence, submission, worklet, rate)).toBeUndefined()
    }
    expect(matchClamshellGap(log, { ...submission, recorded_at: at(45) }, worklet, rate)).toBeUndefined()
  })

  it("requires the stored gap to match the actual AudioWorklet interruption and enough audio after wake", () => {
    expect(matchClamshellGap(log, submission, { ...worklet, gaps: [] }, rate)).toBeUndefined()
    expect(matchClamshellGap(log, submission, { ...worklet, gaps: [{ ...gap, observedAtMS: at(60) }] }, rate)).toBeUndefined()
    expect(matchClamshellGap(log, { ...submission, samples: 7 * rate }, worklet, rate)).toBeUndefined()
  })
})
