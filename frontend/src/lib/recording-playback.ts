const workerPath = "/recording-playback.js"

async function waitForPlaybackController(workers: ServiceWorkerContainer, signal: AbortSignal) {
  signal.throwIfAborted()
  if (workers.controller?.scriptURL === new URL(workerPath, location.origin).href) return
  const deadline = AbortSignal.any([signal, AbortSignal.timeout(6000)])
  await new Promise<void>((resolve, reject) => {
    function stop() {
      workers.removeEventListener("controllerchange", changed)
      deadline.removeEventListener("abort", cancel)
    }
    function changed() {
      if (workers.controller?.scriptURL !== new URL(workerPath, location.origin).href) return
      stop()
      resolve()
    }
    function cancel() { stop(); reject(deadline.reason) }
    workers.addEventListener("controllerchange", changed)
    deadline.addEventListener("abort", cancel, { once: true })
    changed()
  })
}

export async function openRecordingPlayback(
  recordingID: string, authorize: (rejectedToken?: string) => Promise<{ accessToken: string; tenantId: string } | null>,
  signal: AbortSignal,
) {
  const workers = navigator.serviceWorker
  if (!workers) throw new Error("当前浏览器无法加载长录音播放器。")
  const nonce = crypto.randomUUID()
  const authorization = async (event: MessageEvent) => {
    if (signal.aborted || event.source !== workers.controller ||
      event.data?.type !== "recording-playback-authorization" || event.data.nonce !== nonce) return
    const port = event.ports[0]
    if (!port) return
    const rejectedToken = typeof event.data.rejectedToken === "string" ? event.data.rejectedToken : undefined
    const session = await authorize(rejectedToken).catch(() => null)
    if (!signal.aborted) port.postMessage(session ? { ...session, recordingID } : null)
    port.close()
  }
  await workers.register(workerPath, { updateViaCache: "none" })
  await waitForPlaybackController(workers, signal)
  signal.throwIfAborted()
  workers.addEventListener("message", authorization, { signal })
  return `/recording-playback/${nonce}`
}
