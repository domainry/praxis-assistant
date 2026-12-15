const prefix = "/recording-playback/"

self.addEventListener("install", (event) => event.waitUntil(self.skipWaiting()))
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()))

self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url)
  if (url.origin !== self.location.origin || !url.pathname.startsWith(prefix)) return
  event.respondWith(playRange(event, url.pathname.slice(prefix.length)))
})

async function playRange(event, nonce) {
  if (!/^[a-f0-9-]{36}$/.test(nonce) || event.request.method !== "GET" || !event.clientId) {
    return new Response(null, { status: 404 })
  }
  const client = await self.clients.get(event.clientId)
  if (!client) return new Response(null, { status: 401 })

  const permission = await requestPermission(client, nonce)
  if (!permission) return new Response(null, { status: 401 })
  const response = await fetchRange(event.request, permission)
  if (response.status !== 401) return response
  const renewed = await requestPermission(client, nonce, permission.accessToken)
  return renewed?.recordingID === permission.recordingID && renewed.tenantId === permission.tenantId &&
    renewed.accessToken !== permission.accessToken ? fetchRange(event.request, renewed) : response
}

async function requestPermission(client, nonce, rejectedToken) {
  const permission = await new Promise((resolve) => {
    const channel = new MessageChannel()
    const finish = (value) => { clearTimeout(timeout); channel.port1.close(); resolve(value) }
    const timeout = setTimeout(() => finish(null), rejectedToken ? 10_000 : 2_000)
    channel.port1.onmessage = ({ data }) => finish(data)
    client.postMessage({ type: "recording-playback-authorization", nonce, rejectedToken }, [channel.port2])
  })
  return permission && /^[a-zA-Z0-9_-]{1,160}$/.test(permission.recordingID) ? permission : null
}

function fetchRange(request, permission) {
  const headers = new Headers({ Accept: "audio/wav", Authorization: `Bearer ${permission.accessToken}`, "X-Tenant-ID": permission.tenantId })
  const range = request.headers.get("Range")
  if (range) headers.set("Range", range)
  return fetch(`/api/recordings/${permission.recordingID}/audio`, { headers, cache: "no-store", redirect: "error", signal: request.signal })
}
