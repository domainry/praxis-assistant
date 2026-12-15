import assert from "node:assert/strict"

export function longestContinuousSamples(samples, gaps) {
  assert.ok(Number.isSafeInteger(samples) && samples > 0 && Array.isArray(gaps), "采集样本数或缺口时间轴无效。")
  let longest = 0
  let previous = 0
  for (const { after_samples: position } of gaps) {
    assert.ok(Number.isSafeInteger(position) && previous <= position && position <= samples, "采集缺口不在有效的时间轴上。")
    longest = Math.max(longest, position - previous)
    previous = position
  }
  return Math.max(longest, samples - previous)
}
