import { useEffect, useRef, useState } from "react"
import { ProjectClientError, type DeletionProgress } from "@/project-client"

const POLL_INTERVAL_MS = 2000
const MAX_TIMEOUT_MS = 2 ** 31 - 1

export function useDeletionProgress(id: string | undefined,
  read: (id: string, signal: AbortSignal) => Promise<DeletionProgress>, completed: (id: string) => void,
  resume?: (id: string, sequence: number, signal: AbortSignal) => Promise<{status: DeletionProgress["status"]}>) {
  const [status, setStatus] = useState<{ id: string; phase: "working" | "resuming" | "retry" | "unavailable" }>()
  const [refresh, setRefresh] = useState(0)
  // Only the view that received the initial deletion receipt may resume it once.
  const confirmed = useRef<string | undefined>(undefined)

  useEffect(() => {
    if (confirmed.current !== id) confirmed.current = undefined
    if (!id) return
    const target = id
    const controller = new AbortController()
    let timer = 0

    function schedule(nextPollAt: number) {
      timer = window.setTimeout(() => {
        if (Date.now() < nextPollAt) schedule(nextPollAt)
        else void poll()
      }, Math.min(MAX_TIMEOUT_MS, Math.max(0, nextPollAt - Date.now())))
    }

    async function poll() {
      let retryAfterAt = 0
      try {
        const receipt = await read(target, AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]))
        if (controller.signal.aborted) return
        if (receipt.status === "complete") {
          confirmed.current = undefined
          completed(target)
          return
        }
        const sequence = receipt.retry_sequence
        if (resume && confirmed.current === target && receipt.status === "deleting" && receipt.can_retry &&
            sequence !== undefined && Number.isSafeInteger(sequence) && sequence > 0) {
          confirmed.current = undefined
          setStatus({ id: target, phase: "resuming" })
          const result = await resume(target, sequence, AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]))
          if (controller.signal.aborted) return
          if (result.status === "complete") {
            completed(target)
            return
          }
          setStatus({ id: target, phase: "working" })
        } else {
          setStatus({ id: target, phase: receipt.can_retry ? "retry" : "working" })
        }
      } catch (error) {
        if (controller.signal.aborted) return
        if (error instanceof ProjectClientError && [401, 403, 404].includes(error.status)) confirmed.current = undefined
        if (error instanceof ProjectClientError && (error.status === 429 || error.status === 503)) {
          retryAfterAt = error.retryAfterAt ?? 0
        }
        setStatus({ id: target, phase: "unavailable" })
      }
      schedule(Math.max(Date.now() + POLL_INTERVAL_MS, retryAfterAt))
    }

    void poll()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [id, read, completed, resume, refresh])

  return {
    phase: status && status.id === id ? status.phase : "working",
    watchConfirmed: (target: string) => { confirmed.current = target },
    reload: () => { setStatus(undefined); setRefresh((current) => current + 1) },
  }
}
