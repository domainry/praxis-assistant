import { buildPseudonymMap, redactText, sanitizeExportFilename, type RedactionOptions } from "./redaction"
import { formatDuration } from "./time"

export type QuoteSnippet = {
  speaker: string
  text: string
  startMS: number
  endMS: number
}

export type AudioRange = {
  startMS: number
  endMS: number
}

export const MAX_EXPORT_AUDIO_DURATION_MS = 30_000

function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement("a")
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function wrapText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string[] {
  const lines: string[] = []
  let current = ""
  for (const ch of text) {
    const next = current + ch
    if (ctx.measureText(next).width > maxWidth && current) {
      lines.push(current)
      current = ch
    } else {
      current = next
    }
  }
  if (current) lines.push(current)
  return lines
}

/**
 * Produces one single processed representation shared by preview, clipboard copy, and PNG card export (B02/B04).
 */
export function prepareQuoteExport(title: string, quotes: QuoteSnippet[], options: RedactionOptions) {
  const speakerNames = quotes.map((q) => q.speaker)
  const mergedNames = [...(options.personNames ?? []), ...speakerNames]
  const pseudonyms = buildPseudonymMap(mergedNames)
  const processedTitle = redactText(title, { ...options, personNames: mergedNames }, pseudonyms).text
  const processedQuotes = quotes.map((q) => ({
    ...q,
    speaker: redactText(q.speaker, { ...options, personNames: mergedNames }, pseudonyms).text,
    text: redactText(q.text, { ...options, personNames: mergedNames }, pseudonyms).text,
  }))
  const footer = options.enabled
    ? "由 Praxis 导出 · 已执行文本规则脱敏（仅处理文字）"
    : "由 Praxis 导出 · 原文内容（未脱敏，分享前请核对隐私）"
  const plainText = [
    `## ${processedTitle}`,
    "",
    ...processedQuotes.map((q) => `- ${q.speaker} [${formatDuration(q.startMS, true)}]: “${q.text}”`),
    "",
    footer,
  ].join("\n")

  return {
    title: processedTitle,
    quotes: processedQuotes,
    plainText,
    footer,
    redacted: options.enabled,
    filenameBase: sanitizeExportFilename(title, { ...options, personNames: mergedNames }, "praxis-quote"),
  }
}

export async function copyQuoteTextToClipboard(
  title: string,
  quotes: QuoteSnippet[],
  options: RedactionOptions,
): Promise<{ plainText: string }> {
  if (quotes.length === 0) throw new Error("请先选择至少一句发言")
  if (!navigator.clipboard?.writeText) {
    throw new Error("当前浏览器不支持剪贴板写入，请检查站点权限后重试")
  }
  const prepared = prepareQuoteExport(title, quotes, options)
  await navigator.clipboard.writeText(prepared.plainText)
  return { plainText: prepared.plainText }
}

export async function exportQuoteCardPNG(
  title: string,
  quotes: QuoteSnippet[],
  options: RedactionOptions = { enabled: false },
): Promise<void> {
  if (quotes.length === 0) throw new Error("请先选择至少一句发言")
  const prepared = prepareQuoteExport(title, quotes, options)
  const width = 1080
  const padding = 64
  const cardWidth = width - padding * 2
  const canvas = document.createElement("canvas")
  const ctx = canvas.getContext("2d")
  if (!ctx) throw new Error("浏览器不支持 Canvas 卡片渲染")

  ctx.font = '500 28px "PingFang SC", Inter, sans-serif'
  const blocks = prepared.quotes.map((q) => ({
    ...q,
    lines: wrapText(ctx, `“${q.text}”`, cardWidth - 64),
  }))

  let height = 220
  for (const b of blocks) {
    height += 46 + b.lines.length * 42 + 44
  }
  height += 90

  canvas.width = width
  canvas.height = Math.max(520, height)

  const bg = ctx.createLinearGradient(0, 0, width, canvas.height)
  bg.addColorStop(0, "#f8fafc")
  bg.addColorStop(1, "#eef2ff")
  ctx.fillStyle = bg
  ctx.fillRect(0, 0, width, canvas.height)

  ctx.fillStyle = "#2457d6"
  ctx.font = '700 20px "PingFang SC", Inter, sans-serif'
  ctx.fillText(prepared.redacted ? "PRAXIS · 录音原声摘录（已脱敏文本）" : "PRAXIS · 录音原声摘录（原文）", padding, 76)

  ctx.fillStyle = "#0f172a"
  ctx.font = '700 34px "PingFang SC", Inter, sans-serif'
  ctx.fillText(prepared.title.slice(0, 34), padding, 128)

  let y = 176
  for (const block of blocks) {
    const boxHeight = 46 + block.lines.length * 42 + 28
    ctx.fillStyle = "#ffffff"
    ctx.beginPath()
    ctx.roundRect(padding, y, cardWidth, boxHeight, 20)
    ctx.fill()
    ctx.strokeStyle = "#e2e8f0"
    ctx.lineWidth = 2
    ctx.stroke()

    ctx.fillStyle = "#475569"
    ctx.font = '600 20px "PingFang SC", Inter, sans-serif'
    ctx.fillText(`${block.speaker}  ·  ${formatDuration(block.startMS, true)}`, padding + 32, y + 40)

    ctx.fillStyle = "#0f172a"
    ctx.font = '500 28px "PingFang SC", Inter, sans-serif'
    let lineY = y + 84
    for (const line of block.lines) {
      ctx.fillText(line, padding + 32, lineY)
      lineY += 42
    }
    y += boxHeight + 24
  }

  ctx.fillStyle = "#64748b"
  ctx.font = '500 18px "PingFang SC", Inter, sans-serif'
  ctx.fillText(prepared.footer, padding, canvas.height - 40)

  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"))
  if (!blob) throw new Error("无法导出卡片图片，请重试")
  triggerDownload(blob, `${prepared.filenameBase}-card.png`)
}

/**
 * Sorts and merges overlapping/adjacent audio ranges without including unselected gaps (B05).
 */
export function mergeAudioRanges(ranges: AudioRange[]): AudioRange[] {
  const valid = ranges
    .map((r) => ({ startMS: Math.max(0, Math.round(r.startMS)), endMS: Math.max(0, Math.round(r.endMS)) }))
    .filter((r) => r.endMS > r.startMS)
    .sort((a, b) => a.startMS - b.startMS || a.endMS - b.endMS)

  const merged: AudioRange[] = []
  for (const cur of valid) {
    const prev = merged[merged.length - 1]
    if (prev && cur.startMS <= prev.endMS) {
      prev.endMS = Math.max(prev.endMS, cur.endMS)
    } else {
      merged.push({ ...cur })
    }
  }
  return merged
}

export function totalAudioRangesMS(ranges: AudioRange[]): number {
  return mergeAudioRanges(ranges).reduce((sum, r) => sum + (r.endMS - r.startMS), 0)
}

function encodeMonoWav(samples: Float32Array, sampleRate: number): Blob {
  const numSamples = samples.length
  const buffer = new ArrayBuffer(44 + numSamples * 2)
  const view = new DataView(buffer)
  const writeString = (offset: number, str: string) => {
    for (let i = 0; i < str.length; i++) view.setUint8(offset + i, str.charCodeAt(i))
  }
  writeString(0, "RIFF")
  view.setUint32(4, 36 + numSamples * 2, true)
  writeString(8, "WAVE")
  writeString(12, "fmt ")
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  writeString(36, "data")
  view.setUint32(40, numSamples * 2, true)
  let offset = 44
  for (let i = 0; i < numSamples; i++) {
    const s = Math.max(-1, Math.min(1, samples[i]))
    view.setInt16(offset, s < 0 ? s * 0x8000 : s * 0x7fff, true)
    offset += 2
  }
  return new Blob([buffer], { type: "audio/wav" })
}

/**
 * Slices exact selected audio intervals (merging overlaps, never pulling unselected middle segments, never padding short clips) (B05).
 */
export async function exportAudioSegmentsWAV(
  audioURL: string,
  ranges: AudioRange[],
  title: string,
  redactionOptions: RedactionOptions = { enabled: false },
): Promise<{ totalMS: number; segmentCount: number }> {
  const merged = mergeAudioRanges(ranges)
  if (merged.length === 0) throw new Error("请先选择有效的发言时间区间")
  const totalMS = merged.reduce((sum, r) => sum + (r.endMS - r.startMS), 0)
  if (totalMS > MAX_EXPORT_AUDIO_DURATION_MS) {
    throw new Error(`所选片段总时长 ${(totalMS / 1000).toFixed(1)} 秒超过 ${MAX_EXPORT_AUDIO_DURATION_MS / 1000} 秒上限，请精简选句后再导出。`)
  }

  const response = await fetch(audioURL)
  if (!response.ok) throw new Error("无法读取录音音频以截取片段")
  const arrayBuffer = await response.arrayBuffer()
  const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext
  const ctx = new AudioCtx()
  try {
    const decoded = await ctx.decodeAudioData(arrayBuffer)
    const sliceFrames = merged.map((r) => {
      const startFrame = Math.min(decoded.length, Math.max(0, Math.floor((r.startMS / 1000) * decoded.sampleRate)))
      const endFrame = Math.min(decoded.length, Math.max(startFrame, Math.ceil((r.endMS / 1000) * decoded.sampleRate)))
      return { startFrame, endFrame, length: endFrame - startFrame }
    }).filter((s) => s.length > 0)

    const totalFrames = sliceFrames.reduce((sum, s) => sum + s.length, 0)
    if (totalFrames <= 0) throw new Error("所选时间区间超出音频实际范围")

    const mono = new Float32Array(totalFrames)
    let writeOffset = 0
    for (const slice of sliceFrames) {
      for (let ch = 0; ch < decoded.numberOfChannels; ch++) {
        const data = decoded.getChannelData(ch)
        for (let i = 0; i < slice.length; i++) {
          mono[writeOffset + i] += data[slice.startFrame + i] / decoded.numberOfChannels
        }
      }
      writeOffset += slice.length
    }
    const wav = encodeMonoWav(mono, decoded.sampleRate)
    const fileBase = sanitizeExportFilename(title, redactionOptions, "praxis-clip")
    triggerDownload(wav, `${fileBase}-${formatDuration(merged[0].startMS, true).replace(/:/g, "-")}.wav`)
    return { totalMS, segmentCount: merged.length }
  } finally {
    await ctx.close().catch(() => {})
  }
}

export async function exportAudioClipWAV(audioURL: string, startMS: number, endMS: number, title: string): Promise<void> {
  await exportAudioSegmentsWAV(audioURL, [{ startMS, endMS }], title)
}
