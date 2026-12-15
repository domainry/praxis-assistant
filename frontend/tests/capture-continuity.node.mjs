import assert from "node:assert/strict"
import { test } from "node:test"
import { longestContinuousSamples } from "./capture-continuity.mjs"

test("does not count samples on both sides of a capture gap as uninterrupted recording", () => {
  const minute = 16_000 * 60
  const samples = 30 * minute
  assert.equal(longestContinuousSamples(samples, []), samples)
  assert.equal(longestContinuousSamples(samples, [{ after_samples: 15 * minute }]), 15 * minute)
  assert.equal(longestContinuousSamples(samples, [{ after_samples: 10 * minute }, { after_samples: 27 * minute }]), 17 * minute)
  assert.throws(() => longestContinuousSamples(samples, [{ after_samples: samples + 1 }]))
  assert.throws(() => longestContinuousSamples(samples, [{ after_samples: 2 }, { after_samples: 1 }]))
})
