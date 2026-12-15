import { readFileSync } from "node:fs"

import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"

import { browserSession } from "../tests/enterprise-sso.mjs"
import App from "./App"

const runtimeOrigin = (process.env.DOMAINRY_RUNTIME_ORIGIN ?? "").replace(/\/$/, "")
const credentialPath = process.env.DOMAINRY_RUNTIME_CREDENTIAL ?? ""
const transcriptTitle = process.env.RECORDER_RUNTIME_TRANSCRIPT_TITLE ?? ""

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe.runIf(Boolean(runtimeOrigin && credentialPath))("real Runtime foundation journey", () => {
  it("verifies workspace boundaries, enterprise SSO, refresh, and logout with a real session", async () => {
    const credential = JSON.parse(readFileSync(credentialPath, "utf8")) as {
      tenant_id: string
      login_id: string
      initial_password: string
    }
    const signedIn = await browserSession(runtimeOrigin, credential)
    expect(signedIn.session.tenant_id).toBe(credential.tenant_id)
    const nativeFetch = globalThis.fetch
    const cookies = new Map(signedIn.cookies.map(({name, value}) => [name, value]))
    const requests: Array<{ method: string; path: string; headers: Headers }> = []
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const url = new URL(String(input), runtimeOrigin)
      const headers = new Headers(init.headers)
      if (cookies.size) headers.set("Cookie", [...cookies].map(([key, value]) => `${key}=${value}`).join("; "))
      requests.push({ method: init.method ?? "GET", path: url.pathname, headers: new Headers(headers) })
      const response = await nativeFetch(url, { ...init, headers })
      const setCookies = typeof response.headers.getSetCookie === "function"
        ? response.headers.getSetCookie()
        : (response.headers.get("set-cookie") ? [response.headers.get("set-cookie") as string] : [])
      for (const value of setCookies) {
        const [pair] = value.split(";", 1)
        const separator = pair.indexOf("=")
        if (separator > 0) cookies.set(pair.slice(0, separator).trim(), pair.slice(separator + 1).trim())
      }
      return response
    })

    const user = userEvent.setup()
    render(<App />)
    expect(await screen.findByText("服务已连接")).toBeInTheDocument()
    const statusRequest = requests.find(({ path }) => path === "/api/project/status")
    expect(statusRequest?.method).toBe("GET")
    expect(statusRequest?.headers.get("Authorization")).toMatch(/^Bearer /)
    expect(statusRequest?.headers.get("X-Tenant-ID")).toBe(credential.tenant_id)
    expect(await screen.findByRole("heading", { name: "我的录音" })).toBeInTheDocument()
    await waitFor(() => expect(requests.some(({ method, path }) => method === "GET" && path === "/api/recordings")).toBe(true))

    const authorization = statusRequest?.headers.get("Authorization") ?? ""
    const otherWorkspace = credential.tenant_id === `ws_${"a".repeat(32)}` ? `ws_${"b".repeat(32)}` : `ws_${"a".repeat(32)}`
    const paths = [
      ["GET", "/api/recordings"],
      ["GET", "/api/voiceprints"],
      ["GET", "/api/recordings/recording-scope-fixture/occasion-ranges"],
      ["PUT", "/api/contacts/contact-scope-fixture/voice-consent/revoke"],
      ["PUT", "/api/recording-captures/scope-fixture-0001/chunks/0"],
    ]
    await Promise.all(paths.map(async ([method, path]) => {
      const url = new URL(path, runtimeOrigin)
      const [anonymous, crossWorkspace] = await Promise.all([
        nativeFetch(url, { method }),
        nativeFetch(url, { method, headers: { Authorization: authorization, "X-Tenant-ID": otherWorkspace } }),
      ])
      expect(anonymous.status, `${method} ${path} without a session`).toBe(401)
      expect(await anonymous.json()).toMatchObject({ code: "auth.token_required" })
      expect(crossWorkspace.status, `${method} ${path} in another workspace`).toBe(401)
      expect(await crossWorkspace.json()).toMatchObject({ code: "identity.tenant_scope_mismatch" })
    }))
    await Promise.all(["/api/recordings", "/api/voiceprints"].map(async path => {
      const response = await nativeFetch(new URL(path, runtimeOrigin), {
        headers: { Authorization: authorization, "X-Tenant-ID": credential.tenant_id },
      })
      expect(response.status, `${path} in the current workspace`).toBe(200)
      expect(Array.isArray((await response.json()).items)).toBe(true)
    }))

    const reportURL = new URL("/api/report/recording_analysis_status/query", runtimeOrigin)
    const queryAnalysisReport = (headers: Record<string, string>) => nativeFetch(reportURL, {
      method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify({ parameters: {} }),
    })
    const [anonymousReport, crossWorkspaceReport, ownReport] = await Promise.all([
      queryAnalysisReport({}),
      queryAnalysisReport({ Authorization: authorization, "X-Tenant-ID": otherWorkspace }),
      queryAnalysisReport({ Authorization: authorization, "X-Tenant-ID": credential.tenant_id }),
    ])
    expect(anonymousReport.status).toBe(401)
    expect(crossWorkspaceReport.status).toBe(401)
    expect(ownReport.status).toBe(200)
    const report = await ownReport.json()
    expect(report.key).toBe("recording_analysis_status")
    expect(report.result_schema.map((column: { key: string }) => column.key)).toEqual([
      "status", "recordings", "measured_transcripts", "inference_ms_total",
    ])

    if (transcriptTitle) {
      const NativeURL = globalThis.URL
      vi.stubGlobal("URL", class extends NativeURL {
        static createObjectURL() { return "blob:http://localhost/runtime-recording" }
        static revokeObjectURL() {}
      })
      await user.click(await screen.findByRole("button", { name: `打开回放：${transcriptTitle}` }))
      const jumps = await screen.findAllByRole("button", { name: /跳转到/ })
      const jump = jumps[jumps.length - 1]
      await waitFor(() => expect(jump).toBeEnabled())
      const audio = await screen.findByLabelText(`${transcriptTitle}回放`) as HTMLAudioElement
      await user.click(jump)
      expect(audio.currentTime).toBeGreaterThan(0)
      expect(jump.closest("li")).toHaveAttribute("data-current", "true")
      expect(requests.some(({ method, path }) => method === "GET" && path.endsWith("/transcript"))).toBe(true)
      expect(requests.some(({ method, path }) => method === "GET" && path.endsWith("/audio"))).toBe(true)
    }

    cleanup()
    render(<App />)
    expect(await screen.findByText("服务已连接")).toBeInTheDocument()
    expect(requests.filter(({ path }) => path === "/auth/refresh").length).toBeGreaterThanOrEqual(2)

    await screen.findByText(/文件上限/)
    await user.click(screen.getByRole("button", { name: "退出登录" }))
    await screen.findByRole("heading", { name: "登录工作台" })
    cleanup()
    render(<App />)
    await screen.findByRole("heading", { name: "登录工作台" })
    await waitFor(() => expect(requests.some(({ path }) => path === "/auth/logout")).toBe(true))
  }, 45000)
})
