import { describe, expect, it } from "vitest"
import { buildPseudonymMap, redactText, sanitizeExportFilename } from "./redaction"

describe("redaction engine (B02)", () => {
  it("replaces emails, phones, prices, person names consistently across sentences, and custom terms", () => {
    const pseudonyms = buildPseudonymMap(["Kenji Sato", "Tiger"])
    const options = {
      enabled: true,
      personNames: ["Kenji Sato", "Tiger"],
      customTerms: ["东京秘密项目"],
    }
    const line1 = redactText("Kenji Sato (kenji@tokyo.co.jp, +81-90-1234-5678) 确认每席位 120 美元，推进东京秘密项目。", options, pseudonyms)
    const line2 = redactText("Tiger 回复 Kenji Sato：预算控制在 $50,000 以内，明天联系 13800138000。", options, pseudonyms)

    expect(line1.text).toBe("[参会人A] ([邮箱已遮蔽], [电话已遮蔽]) 确认每席位 [金额已遮蔽]，推进[已遮蔽]。")
    expect(line2.text).toBe("[参会人B] 回复 [参会人A]：预算控制在 [金额已遮蔽] 以内，明天联系 [电话已遮蔽]。")
    expect(line1.applied).toBe(true)
    expect(line1.replacements).toBeGreaterThanOrEqual(5)
  })

  it("leaves text untouched and marks applied=false when disabled", () => {
    const res = redactText("Kenji Sato 报价 $120", { enabled: false, personNames: ["Kenji Sato"] })
    expect(res.text).toBe("Kenji Sato 报价 $120")
    expect(res.applied).toBe(false)
    expect(res.replacements).toBe(0)
  })

  it("redacts sensitive names from exported filenames", () => {
    const name = sanitizeExportFilename("1-on-1 与 Kenji Sato 报价 120 美元", {
      enabled: true,
      personNames: ["Kenji Sato"],
    }, "praxis-export")
    expect(name).not.toContain("Kenji")
    expect(name).not.toContain("120")
  })

  it("redacts plain yuan quotes (7800元) and Chinese surname aliases (小张/张总) derived from known names", () => {
    const res = redactText("张三和小张确认最终报价为 7800元，张总已同意 120 USD 方案。", {
      enabled: true,
      personNames: ["张三"],
    })
    expect(res.text).not.toContain("张三")
    expect(res.text).not.toContain("小张")
    expect(res.text).not.toContain("张总")
    expect(res.text).not.toContain("7800元")
    expect(res.text).not.toContain("120 USD")
    expect(res.text).toBe("[参会人A]和[参会人A]确认最终报价为 [金额已遮蔽]，[参会人A]已同意 [金额已遮蔽] 方案。")
  })
})
