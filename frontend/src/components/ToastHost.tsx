import { useEffect, useState } from "react"
import { AlertCircle, CheckCircle2, Info, X } from "lucide-react"

import { friendlyErrorMessage, isTechnicalErrorText } from "@/lib/friendly-error"

export type ToastKind = "error" | "success" | "info"

export type ToastPayload = {
  kind: ToastKind
  message: string
  detail?: string
  /** Auto-dismiss timeout in ms. Defaults to 2000ms (2s). */
  durationMs?: number
}

type ToastItem = ToastPayload & { id: number }

type Listener = (toast: ToastItem) => void
const listeners = new Set<Listener>()
let nextID = 1
let lastToastKey = ""
let lastToastAt = 0

export const DEFAULT_TOAST_DURATION_MS = 2000

export function showToast(payload: ToastPayload) {
  let cleanMessage = payload.message?.trim() ?? ""
  let cleanDetail = payload.detail?.trim() ?? ""

  if (payload.kind === "error") {
    // Always translate technical codes / English runtime errors into user-friendly trilingual text
    const source = isTechnicalErrorText(cleanMessage) && cleanDetail ? cleanDetail : cleanMessage || cleanDetail
    cleanMessage = friendlyErrorMessage(source)
    // Never show raw technical error codes in detail
    if (cleanDetail && (isTechnicalErrorText(cleanDetail) || cleanDetail === cleanMessage)) {
      cleanDetail = ""
    }
  } else if (isTechnicalErrorText(cleanMessage)) {
    cleanMessage = friendlyErrorMessage(cleanMessage)
  }

  if (!cleanMessage) return

  const key = `${payload.kind}:${cleanMessage}`
  const now = Date.now()
  if (key === lastToastKey && now - lastToastAt < 1200) {
    return
  }
  lastToastKey = key
  lastToastAt = now

  const item: ToastItem = {
    id: nextID++,
    kind: payload.kind,
    message: cleanMessage,
    detail: cleanDetail || undefined,
    durationMs: payload.durationMs ?? DEFAULT_TOAST_DURATION_MS,
  }
  for (const fn of listeners) fn(item)
}

export function showErrorToast(cause: unknown, fallback?: string) {
  showToast({
    kind: "error",
    message: friendlyErrorMessage(cause, { fallback }),
  })
}

export function ToastHost() {
  const [items, setItems] = useState<ToastItem[]>([])

  useEffect(() => {
    const timers = new Map<number, number>()
    const onToast: Listener = (toast) => {
      setItems((prev) => [...prev.slice(-3), toast])
      if (toast.durationMs && toast.durationMs > 0) {
        const timer = window.setTimeout(() => {
          setItems((prev) => prev.filter((it) => it.id !== toast.id))
          timers.delete(toast.id)
        }, toast.durationMs)
        timers.set(toast.id, timer)
      }
    }
    listeners.add(onToast)
    return () => {
      listeners.delete(onToast)
      for (const timer of timers.values()) window.clearTimeout(timer)
      timers.clear()
    }
  }, [])

  if (items.length === 0) return null

  return (
    <div
      className="pointer-events-none fixed bottom-5 right-5 z-[100] flex w-[360px] max-w-[calc(100vw-2rem)] flex-col gap-2"
      aria-live="polite"
      role="region"
      aria-label="Notifications"
    >
      {items.map((toast) => {
        const tone =
          toast.kind === "error"
            ? "border-rose-500/35 bg-white text-rose-950 shadow-[0_12px_32px_rgba(225,29,72,0.14)]"
            : toast.kind === "success"
              ? "border-emerald-500/35 bg-white text-emerald-950 shadow-[0_12px_32px_rgba(16,185,129,0.14)]"
              : "border-primary/30 bg-white text-foreground shadow-[0_12px_32px_rgba(15,23,42,0.12)]"
        const Icon = toast.kind === "error" ? AlertCircle : toast.kind === "success" ? CheckCircle2 : Info
        const iconTone =
          toast.kind === "error"
            ? "text-rose-600"
            : toast.kind === "success"
              ? "text-emerald-600"
              : "text-primary"
        return (
          <div
            key={toast.id}
            role={toast.kind === "error" ? "alert" : "status"}
            className={`pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-xs transition-all duration-200 ${tone}`}
          >
            <Icon className={`mt-0.5 size-4 shrink-0 ${iconTone}`} aria-hidden="true" />
            <div className="grid min-w-0 flex-1 gap-0.5">
              <strong className="font-semibold leading-snug">{toast.message}</strong>
              {toast.detail && <span className="break-words text-[11px] opacity-80">{toast.detail}</span>}
            </div>
            <button
              type="button"
              onClick={() => setItems((prev) => prev.filter((it) => it.id !== toast.id))}
              className="rounded p-0.5 opacity-60 transition-opacity hover:opacity-100"
              aria-label="Close"
            >
              <X className="size-3.5" />
            </button>
          </div>
        )
      })}
    </div>
  )
}
