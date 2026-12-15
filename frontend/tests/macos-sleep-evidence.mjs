const powerLogPrecisionMS = 1000
const powerEvent = /^(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}:\d{2}) ([+-]\d{4})\s+(Sleep|Wake)\s+(.*)$/

export function clamshellSleepIntervals(log, startedAtMS, endedAtMS) {
  const intervals = []
  let asleepAtMS
  for (const line of log.split("\n")) {
    const event = line.match(powerEvent)
    if (!event) continue
    const [, date, time, zone, kind, detail] = event
    const timeMS = Date.parse(`${date}T${time}${zone.slice(0, 3)}:${zone.slice(3)}`)
    if (!Number.isFinite(timeMS) || timeMS + powerLogPrecisionMS <= startedAtMS || timeMS > endedAtMS) continue
    if (kind === "Sleep" && /^Entering Sleep state due to 'Clamshell Sleep'/.test(detail)) {
      asleepAtMS = timeMS
    } else if (kind === "Wake" && /^(Wake from|DarkWake to FullWake)\b/.test(detail) && asleepAtMS !== undefined) {
      if (timeMS > asleepAtMS) intervals.push({ asleepAtMS, awakeAtMS: timeMS })
      asleepAtMS = undefined
    }
  }
  return intervals
}

export function matchClamshellGap(log, submission, worklet, sampleRate) {
  const startedAtMS = submission.recorded_at
  const endedAtMS = worklet?.endedAtMS
  if (!Number.isSafeInteger(startedAtMS) || startedAtMS <= 0 ||
      !Number.isSafeInteger(endedAtMS) || endedAtMS <= startedAtMS) return undefined
  const intervals = clamshellSleepIntervals(log, startedAtMS, endedAtMS)
  for (const gap of submission.timeline.gaps) {
    if (gap.kind !== "interruption" || gap.after_samples <= 0 ||
        submission.samples - gap.after_samples < 5 * sampleRate) continue
    for (const seen of worklet.gaps) {
      if (seen.kind !== gap.kind || seen.after_samples !== gap.after_samples || seen.duration_ms !== gap.duration_ms ||
          !Number.isSafeInteger(seen.observedAtMS) || seen.observedAtMS > endedAtMS || seen.observedAtMS < startedAtMS) continue
      // pmset only reports whole seconds. Check that the observed audio gap
      // covers the paired sleep and wake times within that resolution.
      const interval = intervals.find(({ asleepAtMS, awakeAtMS }) =>
        seen.observedAtMS - gap.duration_ms <= asleepAtMS + powerLogPrecisionMS &&
        seen.observedAtMS >= awakeAtMS - powerLogPrecisionMS &&
        gap.duration_ms >= awakeAtMS - asleepAtMS - powerLogPrecisionMS)
      if (interval) return { ...interval, gap, gapObservedAtMS: seen.observedAtMS, powerLogPrecisionMS }
    }
  }
  return undefined
}
