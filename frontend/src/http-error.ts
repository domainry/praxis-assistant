export type HTTPErrorResponse = {
  code: string
  message: string
  params?: Record<string, string>
  request_id: string
}

export function parseHTTPErrorResponse(value: unknown): HTTPErrorResponse | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null
  const record = value as Record<string, unknown>
  if (
    typeof record.code !== "string" || !record.code.trim() ||
    typeof record.message !== "string" || !record.message.trim() ||
    typeof record.request_id !== "string"
  ) return null
  if (
    record.params !== undefined &&
    (!record.params || typeof record.params !== "object" || Array.isArray(record.params) ||
      Object.values(record.params).some((item) => typeof item !== "string"))
  ) return null
  return {
    code: record.code,
    message: record.message,
    ...(record.params === undefined ? {} : { params: record.params as Record<string, string> }),
    request_id: record.request_id,
  }
}

export async function readHTTPErrorResponse(response: Response): Promise<HTTPErrorResponse | null> {
  const failure = parseHTTPErrorResponse(await response.json().catch(() => undefined))
  if (failure?.code === "recorder.gateway_runtime_unavailable") {
    return { ...failure, message: "暂时无法连接录音服务，请稍后重试。" }
  }
  return failure
}

export function retryAfterDeadline(header: string | null, receivedAt: number): number | undefined {
  const value = header?.trim()
  if (!value) return undefined
  if (/^\d+$/.test(value)) {
    const deadline = receivedAt + Number(value) * 1000
    return Number.isSafeInteger(deadline) ? deadline : undefined
  }
  const withTimeZone = /^(?:[a-z]{3}, \d{2} [a-z]{3} \d{4}|[a-z]+, \d{2}-[a-z]{3}-\d{2}) \d{2}:\d{2}:\d{2} GMT$/i
  const asctime = /^[a-z]{3} [a-z]{3} [ \d]\d \d{2}:\d{2}:\d{2} \d{4}$/i.test(value)
  if (!asctime && !withTimeZone.test(value)) return undefined
  const deadline = Date.parse(asctime ? `${value} GMT` : value)
  return Number.isFinite(deadline) ? deadline : undefined
}
