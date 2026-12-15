import { describe, expect, it } from "vitest"

import { parseHTTPErrorResponse, readHTTPErrorResponse, retryAfterDeadline } from "./http-error"

describe("HTTP error response", () => {
  it("requires the canonical fields and ignores additive fields", () => {
    expect(parseHTTPErrorResponse({
      code: "project.record_changed",
      message: "Record changed",
      params: { revision: "7" },
      request_id: "request-7",
      future_field: { enabled: true },
    })).toEqual({
      code: "project.record_changed",
      message: "Record changed",
      params: { revision: "7" },
      request_id: "request-7",
    })
    expect(parseHTTPErrorResponse({ code: "legacy.error", detail: "old" })).toBeNull()
    expect(parseHTTPErrorResponse({
      code: "project.record_changed",
      message: "Record changed",
      params: { revision: 7 },
      request_id: "request-7",
    })).toBeNull()
  })

  it("shows a localized gateway failure and retains its support request ID", async () => {
    const failure = { code: "recorder.gateway_runtime_unavailable", message: "Bad Gateway", request_id: "gateway-request" }
    const response = Response.json(failure, { status: 502 })
    await expect(readHTTPErrorResponse(response)).resolves.toEqual({
      ...failure,
      message: "暂时无法连接录音服务，请稍后重试。",
    })
  })
})

describe("Retry-After", () => {
  const receivedAt = Date.UTC(2026, 11, 12, 8, 0, 0)

  it.each(["4", "Sat, 12 Dec 2026 08:00:04 GMT", "Saturday, 12-Dec-26 08:00:04 GMT", "Sat Dec 12 08:00:04 2026"])("reads %s as a precise deadline", (value) => {
    expect(retryAfterDeadline(value, receivedAt)).toBe(receivedAt + 4000)
  })

  it.each([null, "-1", "1.5", "5, 10", "Mon 12", "unknown", "9007199254740991"])("ignores an unusable header %s", value => {
    expect(retryAfterDeadline(value, receivedAt)).toBeUndefined()
  })
})
