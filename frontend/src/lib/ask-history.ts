import type { AssistantCitation } from "@/work-client"

export type PersistedChatMessage = {
  id: string
  role: "user" | "assistant"
  content: string
  toolsUsed?: string[]
  citations?: AssistantCitation[]
  error?: string
}

const PREFIX = "praxis.ask.chat.v1:"
const MODEL_KEY = "praxis.ask.model.v1"

function storageKey(tenantID?: string, userID?: string): string {
  return `${PREFIX}${tenantID || "local"}:${userID || "user"}`
}

export function loadAskMessages(tenantID?: string, userID?: string): PersistedChatMessage[] {
  if (typeof window === "undefined") return []
  try {
    const raw = window.localStorage.getItem(storageKey(tenantID, userID))
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter(
      (m): m is PersistedChatMessage =>
        Boolean(m && typeof m.id === "string" && (m.role === "user" || m.role === "assistant") && typeof m.content === "string"),
    )
  } catch {
    return []
  }
}

export function saveAskMessages(messages: PersistedChatMessage[], tenantID?: string, userID?: string): void {
  if (typeof window === "undefined") return
  try {
    const clean = messages
      .filter((m) => m.content.trim().length > 0 || Boolean(m.error))
      .slice(-40)
      .map(({ id, role, content, toolsUsed, citations, error }) => ({
        id,
        role,
        content,
        toolsUsed,
        citations,
        error,
      }))
    if (clean.length === 0) {
      window.localStorage.removeItem(storageKey(tenantID, userID))
    } else {
      window.localStorage.setItem(storageKey(tenantID, userID), JSON.stringify(clean))
    }
  } catch {
    // Ignore storage quota errors
  }
}

export function clearAllAskHistories(): void {
  if (typeof window === "undefined") return
  try {
    const keys: string[] = []
    for (let i = 0; i < window.localStorage.length; i++) {
      const k = window.localStorage.key(i)
      if (k && k.startsWith(PREFIX)) keys.push(k)
    }
    for (const k of keys) window.localStorage.removeItem(k)
  } catch {
    // Ignore storage errors
  }
}

export function loadSavedAskModel(fallback: string): string {
  if (typeof window === "undefined") return fallback
  try {
    return window.localStorage.getItem(MODEL_KEY) || fallback
  } catch {
    return fallback
  }
}

export function saveAskModel(model: string): void {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(MODEL_KEY, model)
  } catch {
    // Ignore storage errors
  }
}
