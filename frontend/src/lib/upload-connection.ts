export const maxTimerDelay = 2 ** 31 - 1

export function isTransportFailure(error: unknown) {
  return error instanceof TypeError || (error instanceof DOMException && ["NetworkError", "TimeoutError"].includes(error.name))
}

export function uploadIsOffline() {
  return navigator.onLine === false
}

export async function waitForUploadRetry(at: number, signal: AbortSignal) {
  for (let delay = at - Date.now(); delay > 0; delay = at - Date.now()) {
    signal.throwIfAborted()
    await new Promise<void>((resolve, reject) => {
      const timer = globalThis.setTimeout(() => {
        signal.removeEventListener("abort", cancel)
        resolve()
      }, Math.min(delay, maxTimerDelay))
      function cancel() {
        globalThis.clearTimeout(timer)
        reject(signal.reason)
      }
      signal.addEventListener("abort", cancel, { once: true })
    })
  }
}

export async function waitForUploadConnection(signal: AbortSignal) {
  signal.throwIfAborted()
  if (!uploadIsOffline()) return
  await new Promise<void>((resolve, reject) => {
    function cleanup() {
      window.removeEventListener("online", online)
      signal.removeEventListener("abort", cancelled)
    }
    function online() {
      if (uploadIsOffline()) return
      cleanup()
      resolve()
    }
    function cancelled() {
      cleanup()
      reject(signal.reason)
    }
    window.addEventListener("online", online)
    signal.addEventListener("abort", cancelled, { once: true })
    online()
  })
}
