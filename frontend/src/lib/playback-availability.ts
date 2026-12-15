import { useEffect, useState } from "react"
import { projectClient, ProjectClientError } from "@/project-client"

type AvailabilityFailure = "deleting" | "missing" | "forbidden"

export function usePlaybackAvailability(kind: "recording" | "voiceprint", id: string | undefined) {
  const [failure, setFailure] = useState<{ id: string; reason: AvailabilityFailure }>()

  useEffect(() => {
    if (!id) return
    const target = id
    const controller = new AbortController()
    let timer: number | undefined
    let reading = false
    let stopped = false
    setFailure(undefined)

    function stop(reason: AvailabilityFailure) {
      stopped = true
      setFailure({ id: target, reason })
    }

    async function check() {
      if (reading || stopped || controller.signal.aborted) return
      reading = true
      window.clearTimeout(timer)
      try {
        const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
        const read = kind === "recording" ? projectClient.recording : projectClient.voiceprint
        const row = await read(target, signal)
        if (controller.signal.aborted) return
        if (row.status === "deleting") stop("deleting")
        if (kind === "voiceprint" && "recording_id" in row && !row.recording_id) stop("missing")
      } catch (cause) {
        if (controller.signal.aborted || !(cause instanceof ProjectClientError)) return
        if (cause.status === 404) stop("missing")
        if (cause.status === 401 || cause.status === 403) stop("forbidden")
      } finally {
        reading = false
        if (!stopped && !controller.signal.aborted) timer = window.setTimeout(check, 2000)
      }
    }

    function checkWhenVisible() {
      if (!document.hidden) void check()
    }

    void check()
    document.addEventListener("visibilitychange", checkWhenVisible)
    return () => {
      controller.abort()
      window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", checkWhenVisible)
    }
  }, [id, kind])

  return failure && failure.id === id ? failure.reason : undefined
}
