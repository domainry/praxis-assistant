import { describe, expect, it } from "vitest"
import { DEFAULT_TOAST_DURATION_MS } from "@/components/ToastHost"
import { friendlyErrorMessage, isTechnicalErrorText } from "./friendly-error"

describe("trilingual friendlyErrorMessage & 2s Toast defaults", () => {
  it("uses 2000ms auto-dismiss as default toast duration", () => {
    expect(DEFAULT_TOAST_DURATION_MS).toBe(2000)
  })

  it("translates backend.integration.management_failed into plain zh-CN / en-US / ja-JP", () => {
    const zh = friendlyErrorMessage("backend.integration.management_failed", { locale: "zh-CN" })
    const en = friendlyErrorMessage("backend.integration.management_failed", { locale: "en-US" })
    const ja = friendlyErrorMessage("backend.integration.management_failed", { locale: "ja-JP" })

    expect(zh).not.toContain("backend.")
    expect(zh).toContain("插件")
    expect(en).not.toContain("backend.")
    expect(en.toLowerCase()).toContain("integration")
    expect(ja).not.toContain("backend.")
    expect(ja).toContain("連携")
  })

  it("translates auth, governance, network, and 5xx errors without leaking raw codes", () => {
    expect(friendlyErrorMessage("auth.token_required", { locale: "zh-CN" })).toContain("登录")
    expect(friendlyErrorMessage("auth.token_required", { locale: "en-US" })).toContain("session")
    expect(friendlyErrorMessage("auth.token_required", { locale: "ja-JP" })).toContain("ログイン")

    expect(friendlyErrorMessage("praxis.governance.custom_plugin_forbidden", { locale: "zh-CN" })).toContain("企业安全策略")
    expect(friendlyErrorMessage("Failed to fetch", { locale: "zh-CN" })).toContain("网络")
    expect(friendlyErrorMessage("Request failed (503)", { status: 503, locale: "en-US" })).toContain("unavailable")
    expect(friendlyErrorMessage("TypeError: Cannot read properties of undefined", { locale: "ja-JP" })).not.toContain("TypeError")
  })

  it("preserves already human-friendly messages", () => {
    expect(isTechnicalErrorText("请填写联系人姓名")).toBe(false)
    expect(friendlyErrorMessage("请填写联系人姓名", { locale: "zh-CN" })).toBe("请填写联系人姓名")
  })
})
