import { projectRequest } from "@/project-client"

export type RecordingHighlight = {
  id: string
  atMS: number
  note: string
  createdAt: number
  syncState?: "synced" | "pending" | "failed"
}

type ServerHighlightDTO = {
  id: string
  at_ms: number
  note: string
  created_at?: number
}

const STORAGE_PREFIX = "praxis.recording.highlights.v1:"
const EVENT_NAME = "praxis:highlights-changed"

export function loadRecordingHighlights(recordingID: string): RecordingHighlight[] {
  if (!recordingID || typeof window === "undefined") return []
  try {
    const raw = window.localStorage.getItem(STORAGE_PREFIX + recordingID)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item): item is RecordingHighlight =>
        Boolean(item && typeof item.id === "string" && typeof item.atMS === "number"),
      )
      .sort((a, b) => a.atMS - b.atMS)
  } catch {
    return []
  }
}

export function clearAllLocalHighlights(): void {
  if (typeof window === "undefined") return
  try {
    const keys: string[] = []
    for (let i = 0; i < window.localStorage.length; i++) {
      const k = window.localStorage.key(i)
      if (k && k.startsWith(STORAGE_PREFIX)) keys.push(k)
    }
    for (const k of keys) window.localStorage.removeItem(k)
  } catch {
    // Ignore storage errors
  }
}

function writeLocalHighlights(recordingID: string, items: RecordingHighlight[]): RecordingHighlight[] {
  const sorted = [...items].sort((a, b) => a.atMS - b.atMS)
  if (!recordingID || typeof window === "undefined") return sorted
  try {
    if (sorted.length === 0) {
      window.localStorage.removeItem(STORAGE_PREFIX + recordingID)
    } else {
      window.localStorage.setItem(STORAGE_PREFIX + recordingID, JSON.stringify(sorted))
    }
    window.dispatchEvent(new CustomEvent(EVENT_NAME, { detail: { recordingID } }))
  } catch {
    // Ignore storage quota errors
  }
  return sorted
}

export function saveRecordingHighlights(recordingID: string, items: RecordingHighlight[]): RecordingHighlight[] {
  const marked = items.map((item) => ({ ...item, syncState: item.syncState ?? ("pending" as const) }))
  const saved = writeLocalHighlights(recordingID, marked)
  if (recordingID && typeof fetch === "function") {
    for (const item of saved) {
      if (item.syncState === "synced") continue
      void projectRequest<ServerHighlightDTO>(`/api/recordings/${encodeURIComponent(recordingID)}/highlights`, {
        method: "POST",
        body: JSON.stringify({ at_ms: item.atMS, note: item.note }),
      }).then((created) => {
        if (!created?.id) return
        const current = loadRecordingHighlights(recordingID)
        writeLocalHighlights(
          recordingID,
          current.map((entry) => (entry.id === item.id ? { ...entry, id: created.id, syncState: "synced" } : entry)),
        )
      }).catch(() => {
        const current = loadRecordingHighlights(recordingID)
        writeLocalHighlights(
          recordingID,
          current.map((entry) => (entry.id === item.id ? { ...entry, syncState: "failed" } : entry)),
        )
      })
    }
  }
  return saved
}

export async function syncRecordingHighlightsFromServer(recordingID: string): Promise<RecordingHighlight[]> {
  if (!recordingID) return []
  try {
    const res = await projectRequest<{ items: ServerHighlightDTO[] }>(
      `/api/recordings/${encodeURIComponent(recordingID)}/highlights`,
    )
    if (Array.isArray(res.items)) {
      const serverMapped: RecordingHighlight[] = res.items.map((dto) => ({
        id: dto.id,
        atMS: dto.at_ms,
        note: dto.note ?? "",
        createdAt: dto.created_at ?? Date.now(),
        syncState: "synced",
      }))
      // Keep only genuinely unsynced local pending items; clear stale synced cache when server returns [] (D06)
      const localPending = loadRecordingHighlights(recordingID).filter((item) => item.syncState === "pending" || item.syncState === "failed")
      const merged = [...serverMapped, ...localPending]
      return writeLocalHighlights(recordingID, merged)
    }
  } catch {
    // Keep local cache when offline or unauthenticated
  }
  return loadRecordingHighlights(recordingID)
}

export function addRecordingHighlight(recordingID: string, atMS: number, note = ""): RecordingHighlight[] {
  const existing = loadRecordingHighlights(recordingID)
  const optimisticId = `${Math.max(0, Math.round(atMS))}-${Date.now()}`
  const item: RecordingHighlight = {
    id: optimisticId,
    atMS: Math.max(0, Math.round(atMS)),
    note: note.trim(),
    createdAt: Date.now(),
    syncState: "pending",
  }
  const next = writeLocalHighlights(recordingID, [...existing, item])
  if (recordingID && typeof fetch === "function") {
    void projectRequest<ServerHighlightDTO>(`/api/recordings/${encodeURIComponent(recordingID)}/highlights`, {
      method: "POST",
      body: JSON.stringify({ at_ms: item.atMS, note: item.note }),
    }).then((created) => {
      if (!created?.id) return
      const current = loadRecordingHighlights(recordingID)
      writeLocalHighlights(
        recordingID,
        current.map((entry) => (entry.id === optimisticId ? { ...entry, id: created.id, syncState: "synced" } : entry)),
      )
    }).catch(() => {
      const current = loadRecordingHighlights(recordingID)
      writeLocalHighlights(
        recordingID,
        current.map((entry) => (entry.id === optimisticId ? { ...entry, syncState: "failed" } : entry)),
      )
    })
  }
  return next
}

export function removeRecordingHighlight(recordingID: string, id: string): RecordingHighlight[] {
  const existing = loadRecordingHighlights(recordingID)
  const next = writeLocalHighlights(recordingID, existing.filter((item) => item.id !== id))
  if (recordingID && id && typeof fetch === "function") {
    void projectRequest<void>(`/api/recordings/${encodeURIComponent(recordingID)}/highlights/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }).catch(() => {})
  }
  return next
}

export function subscribeRecordingHighlights(recordingID: string, listener: () => void): () => void {
  if (typeof window === "undefined") return () => {}
  const handler = (event: Event) => {
    const detail = (event as CustomEvent<{ recordingID?: string }>).detail
    if (!detail?.recordingID || detail.recordingID === recordingID) listener()
  }
  window.addEventListener(EVENT_NAME, handler)
  return () => window.removeEventListener(EVENT_NAME, handler)
}
