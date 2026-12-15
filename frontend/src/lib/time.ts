const recordingDate = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" })

export function formatRecordingDate(milliseconds: number) {
  return Number.isSafeInteger(milliseconds) && milliseconds > 0 && milliseconds <= 8.64e15
    ? recordingDate.format(milliseconds)
    : "时间未知"
}

export function formatDuration(milliseconds: number, includeHours = false) {
  const seconds = Math.floor(Math.max(0, milliseconds) / 1000)
  const time = [Math.floor(seconds / 60) % 60, seconds % 60]
  if (includeHours || seconds >= 3600) time.unshift(Math.floor(seconds / 3600))
  return time.map((part) => String(part).padStart(2, "0")).join(":")
}

export function formatPlaybackTime(milliseconds: number) {
  return `${formatDuration(milliseconds, true)}.${String(milliseconds % 1000).padStart(3, "0")}`
}
