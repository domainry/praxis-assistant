import { useEffect, useMemo, useRef, useState, type MouseEvent, type RefObject } from "react"

import { AudioPlayer } from "@/components/ui/audio-player"
import { RecorderIcon } from "@/components/ui/recorder-icon"
import {
  addRecordingHighlight,
  loadRecordingHighlights,
  removeRecordingHighlight,
  subscribeRecordingHighlights,
  syncRecordingHighlightsFromServer,
  type RecordingHighlight,
} from "@/lib/recording-highlights"
import { formatDuration } from "@/lib/time"
import { showToast } from "@/components/ToastHost"
import { projectClient, type TranscriptSegment } from "@/project-client"

const SPEAKER_COLORS = ["#2563eb", "#10b981", "#f59e0b", "#8b5cf6", "#ec4899", "#06b6d4"]
const QUICK_HIGHLIGHT_TAGS = ["决定", "待办", "风险", "报价", "金句"] as const

function speakerDisplayName(seg: TranscriptSegment): string {
  const local = (seg.speaker_local_id ?? "").trim()
  if (local && /^\d+$/.test(local)) {
    return `说话人 ${Number(local) + 1}`
  }
  return local || "说话人 1"
}

function speakerColorFor(label: string, order: string[]): string {
  const idx = order.indexOf(label)
  return SPEAKER_COLORS[(idx >= 0 ? idx : 0) % SPEAKER_COLORS.length]
}

export function PlaybackBar({ recordingID, title, source, player, onTime, onReady, onError, playhead, duration, seek, play }: {
  recordingID?: string
  title: string
  source: string
  player: RefObject<HTMLAudioElement | null>
  onTime: (ms: number) => void
  onReady: () => void
  onError: (audio: HTMLAudioElement) => void
  playhead: number
  duration: number
  seek: (ms: number) => void
  play: () => void
}) {
  const [playing, setPlaying] = useState(false)
  const [rate, setRate] = useState(1)
  const [highlights, setHighlights] = useState<RecordingHighlight[]>(() => recordingID ? loadRecordingHighlights(recordingID) : [])
  const [segments, setSegments] = useState<TranscriptSegment[]>([])
  const [hoverMS, setHoverMS] = useState<number | null>(null)
  const [hoverPct, setHoverPct] = useState<number>(0)
  const [starPopoverOpen, setStarPopoverOpen] = useState(false)
  const [selectedTag, setSelectedTag] = useState<string>("决定")
  const [highlightNote, setHighlightNote] = useState("")
  const scrubberRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!recordingID) {
      setHighlights([])
      setSegments([])
      return
    }
    setHighlights(loadRecordingHighlights(recordingID))
    void syncRecordingHighlightsFromServer(recordingID).then(setHighlights)
    const unsub = subscribeRecordingHighlights(recordingID, () => setHighlights(loadRecordingHighlights(recordingID)))

    let active = true
    const controller = new AbortController()
    if (typeof projectClient.recordingTranscript === "function") {
      void projectClient.recordingTranscript(recordingID, { page: 1, keyword: "" }, controller.signal).then((page) => {
        if (!active || !page || !Array.isArray(page.items)) return
        setSegments(page.items)
      }).catch(() => {
        // Non-blocking: timeline still works without transcript segments
      })
    }
    return () => {
      active = false
      controller.abort()
      unsub()
    }
  }, [recordingID])

  const speakerOrder = useMemo(() => {
    const seen: string[] = []
    for (const seg of segments) {
      const label = speakerDisplayName(seg)
      if (!seen.includes(label)) seen.push(label)
    }
    return seen
  }, [segments])

  const hoveredSegment = useMemo(() => {
    if (hoverMS === null || segments.length === 0) return null
    return segments.find((seg) => hoverMS >= seg.start_ms && hoverMS <= seg.end_ms) ?? null
  }, [hoverMS, segments])

  const hoveredHighlight = useMemo(() => {
    if (hoverMS === null || duration <= 0 || highlights.length === 0) return null
    const tolerance = Math.max(800, duration * 0.025)
    return highlights.find((h) => Math.abs(h.atMS - hoverMS) <= tolerance) ?? null
  }, [hoverMS, duration, highlights])

  const handleScrubberMove = (event: MouseEvent<HTMLDivElement>) => {
    if (duration <= 0 || !scrubberRef.current) return
    const rect = scrubberRef.current.getBoundingClientRect()
    if (rect.width <= 0) return
    const pct = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
    setHoverPct(pct * 100)
    setHoverMS(Math.round(pct * duration))
  }

  const handleSaveHighlight = (overrideTag?: string) => {
    if (!recordingID) return
    const tag = (overrideTag ?? selectedTag).trim()
    const trimmed = highlightNote.trim()
    const currentSeg = segments.find((s) => playhead >= s.start_ms && playhead <= s.end_ms)
    const fallbackSnippet = currentSeg?.text ? currentSeg.text.slice(0, 28) : ""
    const composed = trimmed
      ? (tag ? `[${tag}] ${trimmed}` : trimmed)
      : (tag ? `[${tag}]${fallbackSnippet ? ` ${fallbackSnippet}` : ""}` : fallbackSnippet || "重点标注")
    setHighlights(addRecordingHighlight(recordingID, playhead, composed))
    setHighlightNote("")
    setStarPopoverOpen(false)
    showToast({ kind: "success", message: `已标重点 · ${formatDuration(playhead)}` })
  }

  const jumpToSpeakerNext = (label: string) => {
    const matches = segments.filter((s) => speakerDisplayName(s) === label)
    if (matches.length === 0) return
    const next = matches.find((s) => s.start_ms > playhead + 300) ?? matches[0]
    seek(next.start_ms)
    play()
  }

  const progressPct = duration > 0 ? Math.min(100, Math.max(0, (playhead / duration) * 100)) : 0

  return (
    <div className="playback-shell">
      {(speakerOrder.length > 0 || highlights.length > 0) && (
        <div className="playback-meta-strip">
          {speakerOrder.length > 0 && (
            <div className="playback-speaker-legend" aria-label="说话人分布">
              {speakerOrder.map((label) => (
                <button
                  key={label}
                  type="button"
                  className="playback-speaker-pill"
                  title={`跳转到 ${label} 的下一句`}
                  onClick={() => jumpToSpeakerNext(label)}
                >
                  <span className="playback-speaker-dot" style={{ background: speakerColorFor(label, speakerOrder) }} />
                  <span>{label}</span>
                </button>
              ))}
            </div>
          )}
          {highlights.length > 0 && (
            <div className="playback-highlight-chips" aria-label="已标注重点">
              {highlights.map((item) => (
                <span key={item.id} className="playback-highlight-chip">
                  <button
                    type="button"
                    className="playback-highlight-jump"
                    onClick={() => { seek(item.atMS); play() }}
                    title={item.note || `重点 ${formatDuration(item.atMS)}`}
                  >
                    <span className="playback-highlight-star">★</span>
                    <span>{formatDuration(item.atMS)}</span>
                    {item.note && <span className="playback-highlight-note">{item.note}</span>}
                  </button>
                  {recordingID && (
                    <button
                      type="button"
                      className="playback-highlight-del"
                      aria-label={`移除重点 ${formatDuration(item.atMS)}`}
                      onClick={() => setHighlights(removeRecordingHighlight(recordingID, item.id))}
                    >
                      ×
                    </button>
                  )}
                </span>
              ))}
            </div>
          )}
        </div>
      )}

      <div
        className="playback-bar"
        role="group"
        aria-label="播放控制"
        onPlayCapture={() => setPlaying(true)}
        onPauseCapture={() => setPlaying(false)}
      >
        <AudioPlayer title={title} source={source} player={player} onTime={onTime} onReady={onReady} onError={onError} />
        <div className="playback-buttons">
          <button type="button" title="后退 10 秒" aria-label="后退 10 秒" onClick={() => seek(Math.max(0, playhead - 10000))}>
            <RecorderIcon name="back" size={21} /><span>10</span>
          </button>
          <button
            type="button"
            className="player-toggle"
            aria-label={playing ? "暂停播放" : "播放录音"}
            onClick={() => playing ? player.current?.pause() : play()}
          >
            <RecorderIcon name={playing ? "pause" : "play"} size={20} />
          </button>
          <button type="button" title="前进 10 秒" aria-label="前进 10 秒" onClick={() => seek(Math.min(duration, playhead + 10000))}>
            <RecorderIcon name="forward" size={21} /><span>10</span>
          </button>
          {recordingID && (
            <div className="playback-star-wrap">
              <button
                type="button"
                className="playback-star-btn"
                title="在当前时间点标重点 / 加标签"
                aria-label="在当前时间点标重点"
                aria-expanded={starPopoverOpen}
                onClick={() => setStarPopoverOpen((open) => !open)}
              >
                ★
              </button>
              {starPopoverOpen && (
                <div className="playback-star-popover" role="dialog" aria-label="添加重点标注">
                  <div className="playback-star-popover-head">
                    <span>★ 标重点 · {formatDuration(playhead)}</span>
                    <button type="button" className="playback-star-close" onClick={() => setStarPopoverOpen(false)}>×</button>
                  </div>
                  <div className="playback-star-tags">
                    {QUICK_HIGHLIGHT_TAGS.map((tag) => (
                      <button
                        key={tag}
                        type="button"
                        className={`playback-star-tag ${selectedTag === tag ? "active" : ""}`}
                        onClick={() => setSelectedTag(tag)}
                      >
                        {tag}
                      </button>
                    ))}
                  </div>
                  <div className="playback-star-input-row">
                    <input
                      type="text"
                      value={highlightNote}
                      onChange={(e) => setHighlightNote(e.target.value)}
                      placeholder="输入标注摘要（可选，回车保存）"
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault()
                          handleSaveHighlight()
                        } else if (e.key === "Escape") {
                          setStarPopoverOpen(false)
                        }
                      }}
                    />
                    <button type="button" className="playback-star-save" onClick={() => handleSaveHighlight()}>
                      保存
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="playback-time">
          <span>{formatDuration(playhead)}</span>
          <div
            ref={scrubberRef}
            className="playback-scrubber"
            onMouseMove={handleScrubberMove}
            onMouseLeave={() => setHoverMS(null)}
          >
            {duration > 0 && segments.length > 0 && (
              <div className="playback-segment-track" aria-hidden="true">
                {segments.map((seg) => {
                  const left = Math.min(100, Math.max(0, (seg.start_ms / duration) * 100))
                  const width = Math.min(100 - left, Math.max(0.8, ((seg.end_ms - seg.start_ms) / duration) * 100))
                  const label = speakerDisplayName(seg)
                  const color = speakerColorFor(label, speakerOrder)
                  const played = seg.end_ms <= playhead
                  return (
                    <span
                      key={seg.id}
                      className="playback-segment-bar"
                      style={{
                        left: `${left}%`,
                        width: `${width}%`,
                        background: color,
                        opacity: played ? 0.9 : 0.35,
                      }}
                    />
                  )
                })}
              </div>
            )}

            <input
              aria-label="播放进度"
              aria-valuetext={formatDuration(playhead)}
              type="range"
              min="0"
              max={duration}
              step="1"
              value={Math.min(duration, playhead)}
              onChange={(event) => seek(event.target.valueAsNumber)}
              style={{ backgroundSize: `${progressPct}% 4px, 100% 4px` }}
            />

            {duration > 0 && highlights.map((item) => {
              const leftPct = Math.min(100, Math.max(0, (item.atMS / duration) * 100))
              return (
                <button
                  key={item.id}
                  type="button"
                  className="playback-star-marker"
                  style={{ left: `${leftPct}%` }}
                  title={`★ ${formatDuration(item.atMS, true)}${item.note ? ` · ${item.note}` : ""}`}
                  aria-label={`跳转到重点 ${formatDuration(item.atMS, true)}`}
                  onClick={() => { seek(item.atMS); play() }}
                >
                  ★
                </button>
              )
            })}

            {hoverMS !== null && duration > 0 && (
              <div
                className="playback-hover-tooltip"
                style={{ left: `${Math.min(92, Math.max(8, hoverPct))}%` }}
              >
                <div className="playback-hover-meta">
                  <span className="playback-hover-time">{formatDuration(hoverMS)}</span>
                  {hoveredHighlight && <span className="playback-hover-badge">★ 重点</span>}
                  {hoveredSegment && (
                    <span className="playback-hover-spk">
                      <span
                        className="playback-speaker-dot"
                        style={{ background: speakerColorFor(speakerDisplayName(hoveredSegment), speakerOrder) }}
                      />
                      {speakerDisplayName(hoveredSegment)}
                    </span>
                  )}
                </div>
                {(hoveredHighlight?.note || hoveredSegment?.text) && (
                  <p className="playback-hover-text">
                    {hoveredHighlight?.note || hoveredSegment?.text}
                  </p>
                )}
              </div>
            )}
          </div>
          <span>{formatDuration(duration)}</span>
        </div>

        <label className="player-rate">
          <select
            aria-label="播放速度"
            value={rate}
            onChange={(event) => {
              const speed = Number(event.target.value)
              if (player.current) player.current.playbackRate = speed
              setRate(speed)
            }}
          >
            {[0.75, 1, 1.25, 1.5, 1.75, 2].map((speed) => <option key={speed} value={speed}>{speed}×</option>)}
          </select>
        </label>
      </div>
    </div>
  )
}
