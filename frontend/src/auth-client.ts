import { readHTTPErrorResponse, type HTTPErrorResponse } from "./http-error"

const API_ORIGIN = (import.meta.env.VITE_DOMAINRY_API_ORIGIN ?? "").replace(/\/$/, "")
const identityLock = "verdent-recorder:browser-identity"
const refreshTimeoutMS = 8_000

export type IdentitySession = {
  session_id: string
  tenant_id: string
  access_token: string
  expires_at?: string
  default_role: string
  permissions?: string[]
  must_change_password?: boolean
  user: {
    user_id: string
    name?: string
    email?: string
  }
}

let currentSession: IdentitySession | null = null
let restoring: Promise<IdentitySession> | undefined
let renewal: { previous: IdentitySession; pending: Promise<IdentitySession | null> } | undefined

export function identitySession() { return currentSession }

export function sameIdentitySession(current: IdentitySession | null, previous: IdentitySession) {
  return current !== null && current.session_id === previous.session_id &&
    current.tenant_id === previous.tenant_id && current.user.user_id === previous.user.user_id
}

export class IdentityError extends Error {
  readonly status: number
  readonly code: string
  readonly params?: Record<string, string>
  readonly requestID: string

  constructor(status: number, response: HTTPErrorResponse) {
    super(response.message)
    this.name = "IdentityError"
    this.status = status
    this.code = response.code
    this.params = response.params
    this.requestID = response.request_id
  }
}

async function identityRequest(path: string, init: RequestInit): Promise<IdentitySession> {
  const response = await fetch(`${API_ORIGIN}/auth/${path}`, {
    ...init,
    credentials: "include",
    cache: "no-store",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/json",
      "X-Domainry-Product-Surface": "business_workspace",
      ...init.headers,
    },
  })
  if (!response.ok) {
    const failure = await readHTTPErrorResponse(response)
    throw new IdentityError(response.status, failure ?? {
      code: "frontend.http_error_response_invalid",
      message: `身份服务请求失败（${response.status}）`,
      request_id: "",
    })
  }
  const payload: unknown = await response.json().catch(() => undefined)
  const session = payload as IdentitySession
  if (!session?.access_token || !session.session_id || !session.tenant_id || !session.user?.user_id) {
    throw new IdentityError(502, {
      code: "identity.session_response_invalid",
      message: "身份服务返回了无效会话",
      request_id: "",
    })
  }
  return session
}

function withIdentityLock<T>(run: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  return navigator.locks ? navigator.locks.request(identityLock, { signal }, run) : run()
}

function readRefreshedSession(signal: AbortSignal) {
  return identityRequest("refresh", { method: "POST", body: "{}", signal })
}

async function refreshAccess(signal: AbortSignal) {
  try {
    return await readRefreshedSession(signal)
  } catch (error) {
    if (error instanceof IdentityError && (error.status === 401 || error.status === 403)) return null
    throw error
  }
}

function rememberSession(run: () => Promise<IdentitySession>, signal?: AbortSignal) {
  return withIdentityLock(async () => {
    const session = await run()
    currentSession = session
    return session
  }, signal)
}

export function renewIdentitySession(previous: IdentitySession) {
  if (!sameIdentitySession(currentSession, previous)) return Promise.resolve(null)
  if (currentSession !== previous) return Promise.resolve(currentSession)
  if (renewal?.previous === previous) return renewal.pending
  const signal = AbortSignal.timeout(refreshTimeoutMS)
  const pending = withIdentityLock(async () => {
    if (currentSession !== previous) return sameIdentitySession(currentSession, previous) ? currentSession : null
    const next = await refreshAccess(signal)
    if (currentSession !== previous) return null
    if (!next || !sameIdentitySession(next, previous) || next.must_change_password) {
      currentSession = null
      return null
    }
    currentSession = next
    return next
  }, signal).finally(() => {
    if (renewal?.pending === pending) renewal = undefined
  })
  renewal = { previous, pending }
  return pending
}

const APPLICATION_KEY = "verdent-recorder"
const BROWSER_SSO_CONFIG_PATH = "/recorder/browser-sso"
const SSO_TRANSACTION_KEY = "verdent.recorder.sso.pkce"

type SSOTransaction = { state: string; verifier: string; returnURL: string; returnPath: string }

let enterpriseOriginInFlight: Promise<string> | undefined

function runtimeURL(path: string) {
  const base = new URL(API_ORIGIN || globalThis.location.origin, globalThis.location.origin)
  const result = new URL(path, `${base.href.replace(/\/$/, "")}/`)
  if (result.origin !== base.origin) throw new IdentityError(400, { code: "auth.origin_invalid", message: "登录请求地址无效", request_id: "" })
  return result
}

async function authError(response: Response) {
  const failure = await readHTTPErrorResponse(response)
  return new IdentityError(response.status, failure ?? {
    code: "auth.request_failed",
    message: response.status === 401 ? "企业登录已失效，请重新登录" : "企业单点登录暂时不可用",
    request_id: "",
  })
}

function configuredEnterpriseOrigin(payload: unknown) {
  const raw = typeof payload === "object" && payload !== null
    ? (payload as { enterprise_identity_origin?: unknown }).enterprise_identity_origin
    : undefined
  if (typeof raw !== "string" || !raw.trim()) throw new Error("企业登录地址未配置")
  const value = new URL(raw.trim())
  if ((value.protocol !== "http:" && value.protocol !== "https:") || value.username || value.password ||
      (value.pathname !== "/" && value.pathname !== "") || value.search || value.hash) throw new Error("企业登录地址配置无效")
  return value.origin
}

async function enterpriseOrigin() {
  enterpriseOriginInFlight ??= fetch(runtimeURL(BROWSER_SSO_CONFIG_PATH), {
    method: "GET", headers: { Accept: "application/json" }, credentials: "include", cache: "no-store",
  }).then(async (response) => {
    if (!response.ok) throw await authError(response)
    try {
      return configuredEnterpriseOrigin(await response.json())
    } catch (cause) {
      throw new IdentityError(502, { code: "auth.browser_config_invalid", message: cause instanceof Error ? cause.message : "企业登录配置无效", request_id: "" })
    }
  }).catch((cause) => {
    enterpriseOriginInFlight = undefined
    throw cause
  })
  return enterpriseOriginInFlight
}

function base64URL(bytes: Uint8Array) {
  let binary = ""
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")
}

function randomToken() {
  return base64URL(crypto.getRandomValues(new Uint8Array(32)))
}

async function pkceChallenge(verifier: string) {
  if (!crypto.subtle) throw new IdentityError(500, { code: "auth.pkce_unavailable", message: "当前浏览器不支持安全登录", request_id: "" })
  return base64URL(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier))))
}

function currentReturnPath() {
  const current = new URL(globalThis.location.href)
  if (current.origin !== globalThis.location.origin || current.pathname === "/auth/callback") return "/"
  return current.pathname + current.search + current.hash
}

function safeReturnPath(raw: string) {
  if (typeof raw !== "string" || !raw.startsWith("/") || raw.startsWith("//")) return "/"
  const resolved = new URL(raw, globalThis.location.origin)
  if (resolved.origin !== globalThis.location.origin || resolved.pathname === "/auth/callback") return "/"
  return resolved.pathname + resolved.search + resolved.hash
}

async function restoreSession(signal: AbortSignal) {
  if (location.pathname !== "/auth/callback") return readRefreshedSession(signal)
  const current = new URL(globalThis.location.href)
  globalThis.history.replaceState({}, "", "/")
  const code = current.searchParams.get("code")
  const state = current.searchParams.get("state")
  const stored = globalThis.sessionStorage.getItem(SSO_TRANSACTION_KEY)
  globalThis.sessionStorage.removeItem(SSO_TRANSACTION_KEY)
  let transaction: SSOTransaction | undefined
  try {
    transaction = stored ? JSON.parse(stored) as SSOTransaction : undefined
  } catch {
    transaction = undefined
  }
  if (!code || !transaction || transaction.returnURL !== new URL("/auth/callback", location.origin).href || !transaction.verifier || !state || state !== transaction.state) {
    throw new IdentityError(400, { code: "auth.authorization_state_invalid", message: "企业登录状态校验失败，请重新登录", request_id: "" })
  }
  const session = await identityRequest("code/exchange", {
    method: "POST",
    body: JSON.stringify({ code, return_url: transaction.returnURL, code_verifier: transaction.verifier }),
    signal,
  })
  globalThis.history.replaceState({}, "", safeReturnPath(transaction.returnPath))
  return session
}

export const authClient = {
  async loginMode(): Promise<"local" | "sso"> {
    try {
      const response = await fetch(runtimeURL(BROWSER_SSO_CONFIG_PATH), {
        method: "GET",
        headers: { Accept: "application/json" },
        credentials: "include",
        cache: "no-store",
      })
      if (!response.ok) return "sso"
      const payload = (await response.json().catch(() => null)) as { mode?: string } | null
      return payload?.mode === "local" ? "local" : "sso"
    } catch {
      return "sso"
    }
  },

  async login(login: string, password: string): Promise<IdentitySession> {
    const session = await identityRequest("login", {
      method: "POST",
      body: JSON.stringify({ login, password }),
    })
    currentSession = session
    return session
  },

  async changePassword(currentPassword: string, newPassword: string): Promise<IdentitySession> {
    const headers: Record<string, string> = {}
    if (currentSession) {
      headers.Authorization = `Bearer ${currentSession.access_token}`
      headers["X-Tenant-ID"] = currentSession.tenant_id
    }
    const session = await identityRequest("password/change", {
      method: "POST",
      headers,
      body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
    })
    currentSession = session
    return session
  },

  async beginEnterpriseSSO() {
    const returnURL = new URL("/auth/callback", globalThis.location.origin).href
    const state = randomToken()
    const verifier = randomToken()
    const authorize = new URL("/auth/authorize", await enterpriseOrigin())
    authorize.searchParams.set("client_id", APPLICATION_KEY)
    authorize.searchParams.set("redirect_uri", returnURL)
    authorize.searchParams.set("state", state)
    authorize.searchParams.set("code_challenge", await pkceChallenge(verifier))
    authorize.searchParams.set("code_challenge_method", "S256")
    globalThis.sessionStorage.setItem(SSO_TRANSACTION_KEY, JSON.stringify({ state, verifier, returnURL, returnPath: currentReturnPath() } satisfies SSOTransaction))
    globalThis.location.assign(authorize.href)
  },

  refresh() {
    if (!restoring) {
      const signal = AbortSignal.timeout(refreshTimeoutMS)
      restoring = rememberSession(() => restoreSession(signal), signal).finally(() => { restoring = undefined })
    }
    return restoring
  },
  async logout(session: IdentitySession | null) {
    const current = currentSession
    if (session && !sameIdentitySession(current, session)) return
    const target = current ?? session
    const headers: Record<string, string> = {}
    if (target?.access_token) headers.Authorization = `Bearer ${target.access_token}`
    if (target?.tenant_id) headers["X-Tenant-ID"] = target.tenant_id
    const signal = AbortSignal.timeout(refreshTimeoutMS)
    currentSession = null
    try {
      await withIdentityLock(async () => {
        const response = await fetch(`${API_ORIGIN}/auth/logout`, {
          method: "POST",
          credentials: "include",
          cache: "no-store",
          keepalive: true,
          signal,
          headers: {
            Accept: "application/json",
            "Content-Type": "application/json",
            "X-Domainry-Product-Surface": "business_workspace",
            ...headers,
          },
          body: "{}",
        })
        if (!response.ok) {
          const failure = await readHTTPErrorResponse(response)
          throw new IdentityError(response.status, failure ?? {
            code: "frontend.http_error_response_invalid",
            message: `退出身份会话失败（${response.status}）`,
            request_id: "",
          })
        }
      }, signal)
    } catch (error) {
      currentSession ??= current
      throw error
    }
  },
}
