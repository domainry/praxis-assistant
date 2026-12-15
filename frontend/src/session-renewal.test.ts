import { afterEach, expect, it, vi } from "vitest"

import { authClient, identitySession } from "./auth-client"
import { projectRequest } from "./project-client"

const session = {
  session_id: "browser-session",
  tenant_id: "workspace",
  access_token: "original",
  default_role: "administrator",
  user: { user_id: "recorder" },
}

function rejectedAccess() {
  return Response.json({ code: "auth.token_invalid", message: "登录会话已失效", request_id: "auth-request" }, { status: 401 })
}

afterEach(async () => {
  if (identitySession()) await authClient.logout(identitySession())
  vi.unstubAllGlobals()
})

it("coalesces rejected requests and retries the same mutations with the renewed access token", async () => {
  const uploads: { path: string; token: string | null; key: string | null; body: BodyInit | null | undefined }[] = []
  let refreshes = 0
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/refresh") && !identitySession()) return Response.json(session)
    if (path.endsWith("/logout")) return new Response(null, { status: 204 })
    if (path.endsWith("/refresh")) {
      refreshes++
      return Response.json({ ...session, access_token: "renewed" })
    }
    const headers = new Headers(init.headers)
    uploads.push({ path, token: headers.get("Authorization"), key: headers.get("Idempotency-Key"), body: init.body })
    return headers.get("Authorization") === "Bearer renewed" ? Response.json({ ok: true }) : rejectedAccess()
  }))
  await authClient.refresh()
  const body = new Blob(["synthetic PCM"])
  await Promise.all(["/api/part-0", "/api/part-1"].map(path => projectRequest(path, {
    method: "PUT", body, headers: { "Idempotency-Key": path },
  })))
  expect(refreshes).toBe(1)
  for (const path of ["/api/part-0", "/api/part-1"]) {
    expect(uploads.filter(upload => upload.path === path)).toEqual([
      { path, token: "Bearer original", key: path, body },
      { path, token: "Bearer renewed", key: path, body },
    ])
  }
})

it("keeps capture requests scoped to the login that started them when the cookie changes", async () => {
  let attempts = 0
  let logoutRequests = 0
  vi.stubGlobal("fetch", vi.fn(async (path: string) => {
    if (path.endsWith("/refresh") && !identitySession()) return Response.json(session)
    if (path.endsWith("/refresh")) return Response.json({ ...session, session_id: "new-login", access_token: "unrelated" })
    if (path.endsWith("/logout")) {
      logoutRequests++
      return new Response(null, { status: 204 })
    }
    attempts++
    return rejectedAccess()
  }))
  const opening = await authClient.refresh()
  await expect(projectRequest("/api/part-0", { method: "PUT" })).rejects.toMatchObject({ status: 401 })
  expect(attempts).toBe(1)
  expect(identitySession()).toBeNull()
  await authClient.logout(opening)
  expect(logoutRequests).toBe(0)
})

it("does not restore a session or retry an upload after logout starts during renewal", async () => {
  let resolveRefresh!: (value: Response) => void
  let refreshStarted!: () => void
  const started = new Promise<void>(resolve => { refreshStarted = resolve })
  const refresh = new Promise<Response>(resolve => { resolveRefresh = resolve })
  let attempts = 0
  vi.stubGlobal("fetch", vi.fn(async (path: string) => {
    if (path.endsWith("/refresh") && !identitySession()) return Response.json(session)
    if (path.endsWith("/refresh")) {
      refreshStarted()
      return refresh
    }
    if (path.endsWith("/logout")) return new Response(null, { status: 204 })
    attempts++
    return rejectedAccess()
  }))
  const opening = await authClient.refresh()
  const transfer = projectRequest("/api/part-0", { method: "PUT" })
  await started
  const logout = authClient.logout(opening)
  resolveRefresh(Response.json({ ...session, access_token: "renewed" }))
  await logout
  await expect(transfer).rejects.toMatchObject({ status: 401 })
  expect(identitySession()).toBeNull()
  expect(attempts).toBe(1)
})

it("can retry logout after the identity server rejects the first attempt", async () => {
  const attemptedTokens: Array<string | null> = []
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (path.endsWith("/refresh") && !identitySession()) return Response.json(session)
    expect(path).toMatch(/\/logout$/)
    attemptedTokens.push(new Headers(init.headers).get("Authorization"))
    expect(identitySession()).toBeNull()
    return attemptedTokens.length === 1 ? new Response(null, { status: 503 }) : new Response(null, { status: 204 })
  }))
  const opening = await authClient.refresh()
  await expect(authClient.logout(opening)).rejects.toMatchObject({ status: 503 })
  expect(identitySession()).toEqual(opening)
  await authClient.logout(opening)
  expect(identitySession()).toBeNull()
  expect(attemptedTokens).toEqual(["Bearer original", "Bearer original"])
})
