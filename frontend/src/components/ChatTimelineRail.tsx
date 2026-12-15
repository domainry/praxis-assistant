import { useMemo, useRef, useState } from "react"
import type { AppLocale } from "@/lib/app-locale"
import type { ChatTurnIndexEntry } from "@/work-client"

const RECENT_DOT_COUNT = 16
const MAX_BUCKET_SIZE = 16
const BUCKET_TIME_GAP_MS = 2 * 60 * 60 * 1000 // 2 hours

type RailNode =
  | { kind: "dot"; id: string; turn: ChatTurnIndexEntry }
  | { kind: "group"; id: string; turns: ChatTurnIndexEntry[] }

function formatClock(ms: number, locale: AppLocale): string {
  if (!ms) return ""
  const d = new Date(ms)
  return d.toLocaleTimeString(locale === "en-US" ? "en-US" : locale === "ja-JP" ? "ja-JP" : "zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: locale === "en-US",
  })
}

function formatRangeHeader(turns: ChatTurnIndexEntry[], locale: AppLocale): string {
  if (turns.length === 0) return ""
  const first = turns[0]
  const last = turns[turns.length - 1]
  const startDate = new Date(first.created_at)
  const endDate = new Date(last.created_at)
  const datePart = startDate.toLocaleDateString(locale === "en-US" ? "en-US" : locale === "ja-JP" ? "ja-JP" : "zh-CN", {
    month: "short",
    day: "numeric",
    weekday: "short",
  })
  const startTime = formatClock(first.created_at, locale)
  const endTime = formatClock(last.created_at, locale)
  if (startDate.toDateString() === endDate.toDateString()) {
    return startTime === endTime ? `${datePart}, ${startTime}` : `${datePart}, ${startTime} – ${endTime}`
  }
  const endDatePart = endDate.toLocaleDateString(locale === "en-US" ? "en-US" : locale === "ja-JP" ? "ja-JP" : "zh-CN", {
    month: "short",
    day: "numeric",
  })
  return `${datePart} ${startTime} – ${endDatePart} ${endTime}`
}

function buildRailNodes(turns: ChatTurnIndexEntry[]): RailNode[] {
  if (turns.length <= RECENT_DOT_COUNT) {
    return turns.map((turn) => ({ kind: "dot", id: turn.message_id, turn }))
  }
  const older = turns.slice(0, turns.length - RECENT_DOT_COUNT)
  const recent = turns.slice(turns.length - RECENT_DOT_COUNT)

  const groups: ChatTurnIndexEntry[][] = []
  for (const turn of older) {
    const cur = groups[groups.length - 1]
    if (
      !cur ||
      cur.length >= MAX_BUCKET_SIZE ||
      Math.abs(turn.created_at - cur[cur.length - 1].created_at) > BUCKET_TIME_GAP_MS
    ) {
      groups.push([turn])
    } else {
      cur.push(turn)
    }
  }

  const nodes: RailNode[] = groups.map((bucket, idx) => ({
    kind: "group",
    id: `grp-${idx}-${bucket[0].message_id}`,
    turns: bucket,
  }))
  for (const turn of recent) {
    nodes.push({ kind: "dot", id: turn.message_id, turn })
  }
  return nodes
}

export function ChatTimelineRail({
  turns,
  activeMessageId,
  locale,
  onSelectTurn,
}: {
  turns: ChatTurnIndexEntry[]
  activeMessageId: string
  locale: AppLocale
  onSelectTurn: (messageId: string) => void
}) {
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [popoverTop, setPopoverTop] = useState<number>(0)
  const railRef = useRef<HTMLDivElement>(null)
  const hideTimerRef = useRef<number | null>(null)

  const nodes = useMemo(() => buildRailNodes(turns), [turns])
  const hoveredNode = useMemo(() => nodes.find((n) => n.id === hoveredId) ?? null, [nodes, hoveredId])

  if (turns.length < 2) return null

  const cancelHide = () => {
    if (hideTimerRef.current !== null) {
      window.clearTimeout(hideTimerRef.current)
      hideTimerRef.current = null
    }
  }

  const scheduleHide = () => {
    cancelHide()
    hideTimerRef.current = window.setTimeout(() => {
      setHoveredId(null)
    }, 160)
  }

  const handleEnterNode = (node: RailNode, el: HTMLElement) => {
    cancelHide()
    setHoveredId(node.id)
    if (railRef.current) {
      const railRect = railRef.current.getBoundingClientRect()
      const elRect = el.getBoundingClientRect()
      const relativeCenter = elRect.top - railRect.top + elRect.height / 2
      setPopoverTop(Math.max(16, Math.min(railRect.height - 16, relativeCenter)))
    }
  }

  const turnsCountLabel = (n: number) =>
    locale === "zh-CN" ? `${n} 轮对话` : locale === "ja-JP" ? `${n} ターン` : `${n} turns`

  const attachBadge = (n: number) =>
    locale === "zh-CN" ? `（${n} 个附件）` : locale === "ja-JP" ? `（添付 ${n} 件）` : ` (${n} attachment${n > 1 ? "s" : ""})`

  const totalTurns = turns.length

  return (
    <aside
      ref={railRef}
      aria-label={locale === "zh-CN" ? "历史对话时间轴" : "Conversation timeline"}
      className="pointer-events-auto relative hidden shrink-0 select-none flex-col items-center justify-center py-4 pl-1.5 pr-2 md:flex"
      style={{ width: "26px" }}
    >
      <div className="flex max-h-[calc(100vh-14rem)] flex-col items-center gap-1.5 overflow-y-auto py-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        {nodes.map((node) => {
          const isActive =
            node.kind === "dot"
              ? node.turn.message_id === activeMessageId
              : node.turns.some((t) => t.message_id === activeMessageId)
          const isHovered = hoveredId === node.id

          if (node.kind === "group") {
            return (
              <button
                key={node.id}
                type="button"
                aria-label={formatRangeHeader(node.turns, locale)}
                onMouseEnter={(e) => handleEnterNode(node, e.currentTarget)}
                onMouseLeave={scheduleHide}
                onClick={() => onSelectTurn(node.turns[0].message_id)}
                className="group flex h-4 w-4 items-center justify-center rounded-full focus:outline-none"
              >
                <span
                  className={`block w-[3px] rounded-full transition-all duration-150 ${
                    isActive
                      ? "h-3.5 bg-primary shadow-[0_0_6px_rgba(37,99,235,0.45)]"
                      : isHovered
                        ? "h-3.5 bg-foreground/70"
                        : "h-2.5 bg-muted-foreground/35 group-hover:bg-foreground/60"
                  }`}
                />
              </button>
            )
          }

          return (
            <button
              key={node.id}
              type="button"
              aria-label={`Turn ${node.turn.turn_index}: ${node.turn.user_preview}`}
              onMouseEnter={(e) => handleEnterNode(node, e.currentTarget)}
              onMouseLeave={scheduleHide}
              onClick={() => onSelectTurn(node.turn.message_id)}
              className="group flex h-3.5 w-4 items-center justify-center rounded-full focus:outline-none"
            >
              <span
                className={`block rounded-full transition-all duration-150 ${
                  isActive
                    ? "size-2 bg-primary shadow-[0_0_6px_rgba(37,99,235,0.5)]"
                    : isHovered
                      ? "size-2 bg-foreground/75"
                      : "size-1.5 bg-muted-foreground/35 group-hover:size-2 group-hover:bg-foreground/65"
                }`}
              />
            </button>
          )
        })}
      </div>

      {/* Floating Preview Popover (Single Turn or Grouped Bucket) */}
      {hoveredNode && (
        <div
          onMouseEnter={cancelHide}
          onMouseLeave={scheduleHide}
          style={{ top: `${popoverTop}px` }}
          className="absolute left-[32px] z-40 -translate-y-1/2 animate-in fade-in-0 zoom-in-95 duration-100"
        >
          {hoveredNode.kind === "dot" ? (
            <button
              type="button"
              onClick={() => {
                onSelectTurn(hoveredNode.turn.message_id)
                setHoveredId(null)
              }}
              className="block w-[300px] rounded-2xl border border-border/90 bg-card/95 p-3.5 text-left shadow-[0_14px_36px_rgba(15,23,42,0.14)] backdrop-blur-md transition hover:border-primary/40"
            >
              <p className="line-clamp-2 text-[13px] font-semibold leading-snug text-foreground">
                {hoveredNode.turn.user_preview || "…"}
                {hoveredNode.turn.attachment_count > 0 && (
                  <span className="ml-1 font-normal text-primary">{attachBadge(hoveredNode.turn.attachment_count)}</span>
                )}
              </p>
              {hoveredNode.turn.assistant_preview && (
                <p className="mt-1.5 line-clamp-3 text-xs leading-relaxed text-muted-foreground">
                  {hoveredNode.turn.assistant_preview}
                </p>
              )}
              <div className="mt-2.5 flex items-center justify-between text-[11px] text-muted-foreground/80">
                <span className="font-mono">
                  {hoveredNode.turn.turn_index} / {totalTurns}
                </span>
                <span>{formatClock(hoveredNode.turn.created_at, locale)}</span>
              </div>
            </button>
          ) : (
            <div className="w-[330px] overflow-hidden rounded-2xl border border-border/90 bg-card/95 shadow-[0_16px_40px_rgba(15,23,42,0.16)] backdrop-blur-md">
              <div className="border-b border-border/70 px-3.5 py-2.5">
                <p className="text-[13px] font-semibold text-foreground">
                  {formatRangeHeader(hoveredNode.turns, locale)}
                </p>
                <p className="mt-0.5 text-[11px] text-muted-foreground">
                  {turnsCountLabel(hoveredNode.turns.length)}
                </p>
              </div>
              <div className="max-h-72 overflow-y-auto py-1.5">
                {hoveredNode.turns.map((turn) => {
                  const rowActive = turn.message_id === activeMessageId
                  return (
                    <button
                      key={turn.message_id}
                      type="button"
                      onClick={() => {
                        onSelectTurn(turn.message_id)
                        setHoveredId(null)
                      }}
                      className={`flex w-full items-baseline gap-2.5 px-3.5 py-1.5 text-left text-xs transition ${
                        rowActive
                          ? "bg-primary/10 font-medium text-primary"
                          : "text-foreground/85 hover:bg-secondary/70"
                      }`}
                    >
                      <span className="w-12 shrink-0 font-mono text-[11px] text-muted-foreground">
                        {formatClock(turn.created_at, locale)}
                      </span>
                      <span className="min-w-0 flex-1 truncate">
                        {turn.user_preview || "…"}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      )}
    </aside>
  )
}
