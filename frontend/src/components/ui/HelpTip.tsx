import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react"

import { cn } from "@/lib/utils"

let activeTipClose: (() => void) | null = null

export interface HelpTipProps {
  label: string
  text: string
  id?: string
  className?: string
}

export function HelpTip({ label, text, id, className }: HelpTipProps) {
  const autoId = useId()
  const tipId = id ?? `help-tip-${autoId}`
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)
  const wrapperRef = useRef<HTMLSpanElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const tooltipRef = useRef<HTMLSpanElement>(null)
  const closeTimerRef = useRef<number | undefined>(undefined)

  const clearCloseTimer = useCallback(() => {
    if (closeTimerRef.current !== undefined) {
      window.clearTimeout(closeTimerRef.current)
      closeTimerRef.current = undefined
    }
  }, [])

  const close = useCallback(() => {
    clearCloseTimer()
    setOpen(false)
    if (activeTipClose === close) {
      activeTipClose = null
    }
  }, [clearCloseTimer])

  const show = useCallback(() => {
    clearCloseTimer()
    if (activeTipClose && activeTipClose !== close) {
      activeTipClose()
    }
    activeTipClose = close
    setOpen(true)
  }, [clearCloseTimer, close])

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current
    const tooltip = tooltipRef.current
    if (!trigger || !tooltip) return

    const rect = trigger.getBoundingClientRect()
    const tipRect = tooltip.getBoundingClientRect()
    const margin = 8
    const gap = 6
    const vw = window.innerWidth
    const vh = window.innerHeight

    let top = rect.top - tipRect.height - gap
    if (top < margin) {
      top = rect.bottom + gap
    }
    top = Math.max(margin, Math.min(top, vh - tipRect.height - margin))

    let left = rect.left + rect.width / 2 - tipRect.width / 2
    left = Math.max(margin, Math.min(left, vw - tipRect.width - margin))

    setPos({ left, top })
  }, [])

  useLayoutEffect(() => {
    if (!open) {
      setPos(null)
      return
    }
    updatePosition()
  }, [open, text, updatePosition])

  useEffect(() => {
    if (!open) return

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return
      event.preventDefault()
      event.stopPropagation()
      close()
    }

    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null
      if (target && wrapperRef.current?.contains(target)) return
      close()
    }

    const onReposition = () => updatePosition()

    window.addEventListener("keydown", onKeyDown, true)
    document.addEventListener("pointerdown", onPointerDown, true)
    window.addEventListener("scroll", onReposition, true)
    window.addEventListener("resize", onReposition)

    return () => {
      window.removeEventListener("keydown", onKeyDown, true)
      document.removeEventListener("pointerdown", onPointerDown, true)
      window.removeEventListener("scroll", onReposition, true)
      window.removeEventListener("resize", onReposition)
    }
  }, [open, close, updatePosition])

  useEffect(() => {
    return () => {
      clearCloseTimer()
      if (activeTipClose === close) {
        activeTipClose = null
      }
    }
  }, [clearCloseTimer, close])

  const ariaLabel = /[\u4e00-\u9fff\u3040-\u30ff]/.test(label) ? `关于${label}` : `About ${label}`

  return (
    <span
      ref={wrapperRef}
      className={cn("inline-flex flex-none align-middle", className)}
      onPointerEnter={(event) => {
        if (event.pointerType !== "touch") show()
      }}
      onPointerLeave={() => {
        const isFocusVisible = (() => {
          try {
            return Boolean(triggerRef.current?.matches(":focus-visible"))
          } catch {
            return false
          }
        })()
        if (!isFocusVisible) {
          clearCloseTimer()
          closeTimerRef.current = window.setTimeout(close, 120)
        }
      }}
    >
      <button
        ref={triggerRef}
        type="button"
        aria-label={ariaLabel}
        aria-describedby={open ? tipId : undefined}
        aria-expanded={open}
        onFocus={() => {
          const isFocusVisible = (() => {
            try {
              return Boolean(triggerRef.current?.matches(":focus-visible"))
            } catch {
              return true
            }
          })()
          if (isFocusVisible) show()
        }}
        onBlur={() => close()}
        onClick={(event) => {
          event.preventDefault()
          event.stopPropagation()
          if (open) close()
          else show()
        }}
        className={cn(
          "inline-grid size-5 min-h-0 cursor-help place-items-center rounded-full border-0 bg-transparent p-0 text-muted-foreground transition-colors",
          "hover:bg-accent hover:text-primary focus-visible:bg-accent focus-visible:text-primary focus-visible:outline-2 focus-visible:outline-ring focus-visible:outline-offset-[1px]",
          "[@media(pointer:coarse)]:relative [@media(pointer:coarse)]:after:absolute [@media(pointer:coarse)]:after:-inset-1.5 [@media(pointer:coarse)]:after:content-['']",
          open && "bg-accent text-primary",
        )}
      >
        <span
          aria-hidden="true"
          className="grid size-[15px] place-items-center rounded-full border-[1.5px] border-current text-[11px] font-semibold leading-none"
        >
          ?
        </span>
      </button>
      {open ? (
        <span
          ref={tooltipRef}
          id={tipId}
          role="tooltip"
          style={pos ? { left: `${pos.left}px`, top: `${pos.top}px` } : { left: "-9999px", top: "-9999px" }}
          className="fixed z-50 m-0 max-h-[calc(100dvh-16px)] w-max max-w-[min(22rem,calc(100vw-16px))] overflow-y-auto rounded-[8px] border-0 bg-[#17243b] px-3 py-2 text-start text-[13px] font-normal leading-[20px] tracking-normal text-white whitespace-pre-line break-words shadow-[0_4px_16px_rgba(23,36,59,0.15)]"
        >
          {text}
        </span>
      ) : null}
    </span>
  )
}
