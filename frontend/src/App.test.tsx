import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"

import App from "./App"

const session = {
  session_id: "session-1",
  tenant_id: "tenant-1",
  access_token: "token-1",
  default_role: "administrator",
  user: { user_id: "user-1", name: "测试管理员" },
}

afterEach(() => {
  cleanup()
  window.history.replaceState(null, "", "/")
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("runnable frontend foundation", () => {
  it("logs in through Identity and exposes working shell controls", async () => {
    sessionStorage.setItem("verdent.recorder.sso.pkce", JSON.stringify({state:"one", verifier:"verifier",returnURL:location.origin+"/auth/callback", returnPath:"/#voiceprints"}))
    window.history.replaceState(null, "", "/auth/callback?code=once&state=one")
    const requests: string[] = []
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      requests.push(url)
      if (url.endsWith("/auth/refresh")) return new Response("{}", { status: 401 })
      if (url.endsWith("/auth/code/exchange")) return Response.json(session)
      if (url.endsWith("/api/project/status")) return Response.json({ project_key: "service_desk", project_name: "服务台", status: "ready" })
      if (url.endsWith("/api/recordings?page=1")) return Response.json({ items: [], page: 1, total: 0, has_next: false })
      if (url.endsWith("/auth/logout")) return new Response(null, { status: 204 })
      return new Response("{}", { status: 404 })
    }))
    const user = userEvent.setup()
    render(<App />)

    expect(await screen.findByRole("heading", { name: "录音工作台" })).toBeInTheDocument()
    expect(await screen.findByText("服务已连接")).toBeInTheDocument()
    const navigation = screen.getByRole("button", { name: "导航" })
    await user.click(navigation)
    expect(navigation).toHaveAttribute("aria-expanded", "true")
    const primary = screen.getByRole("navigation", { name: "主导航" })
    expect(primary.querySelector('[aria-current="page"]')).toHaveTextContent("录音工作台")
    expect(primary.querySelectorAll("a")).toHaveLength(1)
    expect(document.getElementById("voiceprints")).toBeNull()
    expect(requests.some((url) => url.startsWith("/api/voiceprints"))).toBe(false)
    await user.click(screen.getByRole("button", { name: "用户账号菜单" }))
    await user.click(screen.getByRole("button", { name: "退出登录" }))
    await waitFor(() => expect(screen.getByRole("heading", { name: "登录工作台" })).toBeInTheDocument())
    expect(requests).toEqual(expect.arrayContaining(["/auth/code/exchange", "/api/project/status", "/auth/logout"]))
  })

  it("keeps the directory toggle accessible and lists only permitted views", async () => {
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith("/auth/refresh")) return Response.json({ ...session, permissions: ["occasion.read"] })
      if (url.endsWith("/api/project/status")) return Response.json({ status: "ready" })
      return Response.json({ items: [], page: 1, total: 0, has_next: false })
    }))
    const user = userEvent.setup()
    render(<App />)
    const navigation = within(await screen.findByRole("navigation", { name: "主导航" }))
    const toggle = navigation.getByRole("button", { name: "场合与联系人" })
    expect(toggle).toHaveAttribute("aria-controls", "directory-menu")
    expect(navigation.getByRole("link", { name: "场合" })).toHaveAttribute("href", "#occasions")
    expect(navigation.queryByRole("link", { name: "联系人" })).toBeNull()
    await user.click(toggle)
    expect(toggle).toHaveAttribute("aria-expanded", "false")
    expect(navigation.queryByRole("link", { name: "场合" })).toBeNull()
    await user.keyboard("{Enter}")
    expect(toggle).toHaveAttribute("aria-expanded", "true")
    expect(navigation.getByRole("link", { name: "场合" })).toBeVisible()
  })

  it("rejects an invalid callback without exchanging the code", async () => {
    window.history.replaceState(null, "", "/auth/callback?code=once&state=bad")
    const fetch = vi.fn()
    vi.stubGlobal("fetch",fetch)
    render(<App />)
    expect(await screen.findByRole("alert")).toHaveTextContent("重新登录")
    expect(location.search).toBe("")
    expect(fetch).not.toHaveBeenCalled()
    expect(screen.queryByLabelText("密码")).toBeNull()
  })

  it("shows a recoverable Runtime connection failure and retries from the rendered control", async () => {
    let statusAttempts = 0
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith("/auth/refresh")) return Response.json(session)
      if (url.endsWith("/api/project/status")) {
        statusAttempts += 1
        if (statusAttempts === 1) return Response.json({
          code: "runtime.unavailable",
          message: "Runtime 暂不可用",
          request_id: "request-runtime-1",
        }, { status: 503 })
        return Response.json({ project_key: "service_desk", project_name: "服务台", status: "ready" })
      }
      return new Response("{}", { status: 404 })
    }))
    const user = userEvent.setup()
    render(<App />)

    expect(await screen.findByRole("alert")).toHaveTextContent("Runtime 暂不可用")
    await user.click(screen.getByRole("button", { name: "重试连接" }))
    expect(await screen.findByText("服务已连接")).toBeInTheDocument()
    expect(statusAttempts).toBe(2)
  })

  it("recovers pending deletions beyond the first page after their recordings have disappeared", async () => {
    const firstPage = Array.from({ length: 20 }, (_, index) => `pending-${index + 1}`)
    let retried = false
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === "/auth/refresh") return Response.json({ ...session, permissions: ["recording.delete_session"] })
      if (url === "/api/project/status") return Response.json({ project_key: "recorder", project_name: "录音", status: "ready" })
      if (url === "/api/recordings?page=1") return Response.json({ items: [], total: 0, page: 1, has_next: false })
      if (url === "/api/recording-deletions") return Response.json(firstPage)
      if (url === "/api/recording-deletions?page=1") return Response.json({ items: firstPage, page: 1, has_next: !retried })
      if (url === "/api/recording-deletions?page=2") return Response.json({ items: retried ? [] : ["pending-21"], page: 2, has_next: false })
      if (url.endsWith("/deletion")) return Response.json({ status: "deleting", can_retry: true })
      if (url === "/api/recordings/pending-21" && init?.method === "DELETE") {
        retried = true
        return Response.json({ recording_id: "pending-21", status: "complete" })
      }
      return new Response("{}", { status: 404 })
    }))
    const user = userEvent.setup()
    render(<App />)

    const queue = await screen.findByRole("region", { name: "录音清理进度" })
    expect(within(queue).queryByText("录音编号 pending-21")).not.toBeInTheDocument()
    const queuePager = within(queue).getByRole("navigation", { name: "录音清理分页" })
    await user.click(within(queuePager).getByRole("button", { name: "下一页" }))
    const task = await within(queue).findByText("录音编号 pending-21")
    const taskRow = within(task.closest("li")!)
    await user.click(await taskRow.findByRole("button", { name: "重试清理" }))
    await screen.findByText("录音及关联数据已永久删除。")
    await screen.findByText("录音编号 pending-1")
    expect(retried).toBe(true)
    expect(screen.queryByText("录音编号 pending-21")).not.toBeInTheDocument()
  })

  it("updates the recording list and detail together when the transcript supplies a title", async () => {
    const initial = { id: "new", title: "录音 2026年12月15日 11:33", source: "microphone", status: "running", duration_ms: 32000, saved_at: 1 }
    const title = "客户报价和交付计划"
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith("/auth/refresh")) return Response.json(session)
      if (url.endsWith("/api/project/status")) return Response.json({ status: "ready" })
      if (url.endsWith("/api/recordings?page=1")) return Response.json({ items: [initial], page: 1, total: 1, has_next: false })
      if (url.endsWith("/api/recordings/new")) return Response.json(initial)
      if (url.includes("/api/recordings/new/transcript?")) return Response.json({
        status: "succeeded", recording_title: title, items: [], page: 1, has_next: false,
      })
      return new Response("{}", { status: 404 })
    }))
    const user = userEvent.setup()
    render(<App />)
    await user.click(await screen.findByRole("button", { name: "打开回放：" + initial.title }))
    expect(await screen.findByRole("heading", { name: title })).toBeVisible()
    expect(screen.getByRole("button", { name: "打开回放：" + title })).toHaveAttribute("aria-pressed", "true")
    expect(screen.queryByText(initial.title)).toBeNull()
  })

  it("restores playback after a media error, resets it between recordings, and stops it when the recording is deleted", async () => {
    const recordings = [
      { id: "first", title: "第一条录音", source: "microphone", status: "succeeded", duration_ms: 60000, saved_at: 1 },
      { id: "second", title: "第二条录音", source: "microphone", status: "succeeded", duration_ms: 60000, saved_at: 2 },
    ]
    let secondDeleted = false
    const revoke = vi.fn()
    const pause = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {})
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {})
    const NativeURL = globalThis.URL
    vi.stubGlobal("URL", class extends NativeURL {
      static createObjectURL() { return "blob:recording" }
      static revokeObjectURL(url: string) { revoke(url) }
    })
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith("/auth/refresh")) return Response.json(session)
      if (url.endsWith("/api/project/status")) return Response.json({ project_key: "recorder", project_name: "录音", status: "ready" })
      if (url.endsWith("/api/recordings?page=1")) return Response.json({ items: recordings, page: 1, total: 2, has_next: false })
      const detail = recordings.find(({ id }) => url.endsWith(`/api/recordings/${id}`))
      if (detail) return Response.json(detail.id === "second" && secondDeleted ? { ...detail, status: "deleting" } : detail)
      if (url.endsWith("/audio")) return new Response("audio", { headers: { "Content-Type": "audio/wav" } })
      const item = recordings.find(({ id }) => url.includes(`/api/recordings/${id}/`))
      if (item && url.endsWith("/capture-timeline")) return Response.json({
        gaps: [{ after_samples: 16000, duration_ms: item.saved_at * 1000, kind: "pause" }],
      })
      if (item && url.includes("/transcript?")) return Response.json({
        status: "succeeded", page: 1, has_next: false,
        items: [{ id: item.id, start_ms: 100, end_ms: 1000, text: `${item.title}的转录` }],
      })
      return new Response("{}", { status: 404 })
    }))
    const user = userEvent.setup()
    render(<App />)

    await user.click(await screen.findByRole("button", { name: "打开回放：第一条录音" }))
    await screen.findByText("手动暂停 · 1 秒")
    await screen.findByText("第一条录音的转录")
    const firstPlayer = await screen.findByLabelText<HTMLAudioElement>("第一条录音回放")
    firstPlayer.currentTime = 52.321
    fireEvent.timeUpdate(firstPlayer)
    firstPlayer.currentTime = 0
    fireEvent.error(firstPlayer)
    await user.click(screen.getByRole("button", { name: "重试回放" }))
    fireEvent.error(await screen.findByLabelText("第一条录音回放"))
    await user.click(screen.getByRole("button", { name: "重试回放" }))
    const recovered = await screen.findByLabelText<HTMLAudioElement>("第一条录音回放")
    Object.defineProperty(recovered, "readyState", { value: 1 })
    fireEvent.loadedMetadata(recovered)
    expect(recovered.currentTime).toBe(52.321)

    await user.click(screen.getByRole("button", { name: "打开回放：第二条录音" }))
    await screen.findByText("手动暂停 · 2 秒")
    await screen.findByText("第二条录音的转录")
    const secondPlayer = await screen.findByLabelText<HTMLAudioElement>("第二条录音回放")
    expect(secondPlayer.currentTime).toBe(0)

    expect(screen.getAllByRole("region", { name: "录音缺口" })).toHaveLength(1)
    expect(screen.queryByText("手动暂停 · 1 秒")).not.toBeInTheDocument()
    expect(screen.queryByText("第一条录音的转录")).not.toBeInTheDocument()

    Object.defineProperty(secondPlayer, "paused", { value: false })
    revoke.mockClear()
    secondDeleted = true
    fireEvent(document, new Event("visibilitychange"))
    await screen.findByText("录音正在清理，已停止回放。")
    expect(screen.queryByLabelText("第二条录音回放")).not.toBeInTheDocument()
    expect(screen.queryByText("第二条录音的转录")).not.toBeInTheDocument()
    expect(secondPlayer).not.toHaveAttribute("src")
    expect(pause.mock.instances).toContain(secondPlayer)
    expect(revoke).toHaveBeenCalledWith("blob:recording")
  })
})
