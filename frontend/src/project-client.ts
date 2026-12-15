import { identitySession, renewIdentitySession, sameIdentitySession, type IdentitySession } from "./auth-client"
import { readHTTPErrorResponse, retryAfterDeadline, type HTTPErrorResponse } from "./http-error"
import { friendlyErrorMessage } from "@/lib/friendly-error"
import { pcmSampleRate, type CaptureSubmission, type DraftCaptureBlock } from "@/lib/pcm-capture"
import type { CaptureTimeline } from "@/lib/capture-timeline"
import { openRecordingPlayback } from "@/lib/recording-playback"
import { isTransportFailure, uploadIsOffline, waitForUploadConnection, waitForUploadRetry } from "@/lib/upload-connection"

const API_ORIGIN = (import.meta.env.VITE_DOMAINRY_API_ORIGIN ?? "").replace(/\/$/, "")

export class ProjectClientError extends Error {
  readonly status: number
  readonly code: string
  readonly params?: Record<string, string>
  readonly requestID: string

  constructor(status: number, response: HTTPErrorResponse, readonly retryAfterAt?: number) {
    super(friendlyErrorMessage(response.message, { code: response.code, status }))
    this.name = "ProjectClientError"
    this.status = status
    this.code = response.code
    this.params = response.params
    this.requestID = response.request_id
  }
}

export class CaptureChunkReceiptError extends Error {
  constructor() {
    super("服务端的录音分段回执无法核对，本地草稿已保留。")
    this.name = "CaptureChunkReceiptError"
  }
}

class FileUploadReceiptError extends Error {}

export function assertCaptureSession(session: IdentitySession | null) {
  const current = identitySession()
  if (session ? !sameIdentitySession(current, session) : current !== null) {
    throw new ProjectClientError(401, {
      code: "frontend.capture_session_changed", message: "登录会话已变化，录音草稿已保留。", request_id: "",
    })
  }
}

async function projectResponse(path: string, init: RequestInit = {}): Promise<Response> {
  if (!path.startsWith("/")) throw new Error(`Project path must start with '/': ${path}`)
  const session = identitySession()
  let response = await sendProjectRequest(path, init, session)
  if (response.status === 401 && session && !(init.body instanceof ReadableStream)) {
    const renewed = await renewIdentitySession(session)
    init.signal?.throwIfAborted()
    if (renewed && sameIdentitySession(identitySession(), session)) {
      void response.body?.cancel().catch(() => {})
      response = await sendProjectRequest(path, init, renewed)
    }
  }
  if (!response.ok) {
    const retryAfter = retryAfterDeadline(response.headers.get("Retry-After"), Date.now())
    const failure = await readHTTPErrorResponse(response)
    throw new ProjectClientError(response.status, failure ?? {
      code: "frontend.http_error_response_invalid",
      message: `Request failed (${response.status})`,
      request_id: "",
    }, retryAfter)
  }
  return response
}

function sendProjectRequest(path: string, init: RequestInit, session: IdentitySession | null) {
  const headers = new Headers(init.headers)
  headers.set("Accept", "application/json")
  if (init.body != null && !headers.has("Content-Type")) headers.set("Content-Type", "application/json")
  if (session) {
    headers.set("Authorization", `Bearer ${session.access_token}`)
    headers.set("X-Tenant-ID", session.tenant_id)
  }
  return fetch(`${API_ORIGIN}${path}`, {
    ...init,
    headers,
    credentials: "include",
  })
}

export async function projectRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await projectResponse(path, init)
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

export type ComponentHealth = {
  status: "ready" | "loading" | "unconfigured" | "failed" | string
  detail?: string
  recovery?: string
  meta?: Record<string, unknown>
}

export type ProjectStatus = {
  project_key: string
  project_name: string
  status: "ready" | "degraded" | string
  components?: Record<string, ComponentHealth>
  effective_config?: Record<string, string>
}

export type RecordingRow = {
  id: string
  title: string
  source: "microphone" | "file"
  occasion_id?: string
  status: "queued" | "running" | "succeeded" | "failed" | "deleting"
  duration_ms: number
  saved_at: number
  recorded_at?: number
}

export type DeletionStatus = "deleting" | "complete"
export type DeletionProgress = { status: DeletionStatus; can_retry: boolean; retry_sequence?: number }
export type RecordingDeletionReceipt = { recording_id: string; status: DeletionStatus }

export type RecordingPage = { items: RecordingRow[]; page: number; total: number; has_next: boolean }
export type RecordingLimits = { seconds: number; bytes: number; capture_seconds: number; file_chunk_bytes: number }
export type PreviewTurn = { start_ms: number; end_ms: number; temporary_id?: string }
export type PreviewChange = PreviewTurn & { text_changed: boolean; bounds_changed: boolean }
export type PreviewResult = { block: number; items: Array<PreviewTurn & { text: string }> }
export type TranscriptSegment = {
  preview?: PreviewChange[]
  id: string
  start_ms: number
  end_ms: number
  text: string
  model_text?: string
  text_sha256?: string
  speaker_local_id?: string
  model_speaker_local_id?: string
  speaker_changed?: boolean
  speaker_sha256?: string
  layout_sha256?: string
  derived?: boolean
  contact_id?: string
  contact_name?: string
  contact_status?: DirectoryEntry["status"]
  assignment_revision: number
  voice_match?: VoiceMatchView
  voice_enrollment?: VoiceEnrollmentView
}
export type TranscriptTextEdit = { segment_id: string; expected_text_sha256: string } & ({ text: string } | { restore_original: true })
export type VoiceEnrollmentView = {
  status: "needs_consent" | "queued" | "registered" | "rejected" | "failed" | "cancelled"
  failure_message?: string
  source?: {
    segment_id: string
    enrollment_id?: string
    start_ms: number
    end_ms?: number
    scene_name?: string
    occasion_title?: string
    occasion_starts_at?: number
    occasion_location?: string
  }
}
export type VoiceMatchView = {
  review_reason?: "low_score" | "small_gap" | "low_score_and_small_gap"
  id?: string
  updated_at?: number
  status: "queued" | "unknown" | "reference" | "review" | "candidate" | "failed" | "skipped"
  failure_code?: string
  failure_message?: string
  name?: string
  score?: number
  profile?: string
  enrollment_id?: string
  probe?: { segment_id: string; start_ms: number }
}
export type VoiceReviewLocation = PlaybackLocation & {
  segment_id: string
  match_id: string
  match_updated_at?: number
}
export type SpeakerInput = { segment_id: string; expected_speaker?: string; expected_revision: number; contact_id?: string; contact_name?: string; candidate_id?: string; candidate_updated_at?: number; grant_voiceprint?: boolean }
export type SegmentSpeakerChoice = { mode: "existing"; speaker_local_id: string } | { mode: "new" | "unknown" | "model" }
export type SegmentSpeakerEdit = { segment_id: string; expected_speaker_sha256: string } & SegmentSpeakerChoice
export type RecordingSpeaker = { id: string; contact_name?: string; start_ms: number }
export type TranscriptOrigin = Pick<TranscriptSegment, "id" | "start_ms" | "end_ms" | "text" | "speaker_local_id" | "model_speaker_local_id" | "derived"> & { original_text?: string }
export type TranscriptLayoutEdit = { segment_id: string; expected_layout_sha256: string } & (
  { split: { at_ms: number; left: string; right: string } } |
  { merge: { next_id: string; expected_layout_sha256: string } }
)
export type SpeechEvidence = { id: string; recording_id: string; title: string; occasion_title?: string; crosses_occasion_range?: boolean; start_ms: number; text: string }
export type PlaybackLocation = Pick<SpeechEvidence, "recording_id" | "start_ms"> & { segment_id?: string }
export type PersonMemory = PlaybackLocation & {
  id: string
  content: string
  status: "confirmed" | "edited"
  revision: number
  confirmed_at: number
  recording_title: string
  recorded_at?: number
  occasion_title?: string
  occasion_starts_at?: number
  occasion_location?: string
  scene_name?: string
  crosses_occasion_range?: boolean
  segment_id: string
  end_ms: number
  source_changed: boolean
  can_edit: boolean
  can_remove: boolean
}
export type PersonMemoryCreate = {
  recording_id: string
  segment_id: string
  contact_id: string
  expected_source_sha256: string
  expected_assignment_revision: number
  content: string
  confirmed: true
}
export type NoteKind = "discussion" | "decision" | "task"
export type NoteFields = { text: string; assignee_id?: string; due_at?: number }
export type NoteEntry = NoteFields & {
  id: string
  kind: NoteKind
  assignee_name?: string
  status: "draft" | "confirmed" | "edited"
  draft_origin?: "manual" | "model"
  draft_model?: string
  generation_attempt?: number
  revision: number
  segment_id: string
  start_ms: number
  end_ms: number
  source_changed: boolean
  can_review: boolean
  can_remove: boolean
}
export type NoteGenerationState = {
  template?: string
  status: "idle" | "queued" | "succeeded" | "failed"
  attempt: number
  count: number
  completed_batches: number
  failure_code?: string
  failure_message?: string
  model_key?: string
  configured: boolean
  can_generate: boolean
  can_resume: boolean
}
export type NoteDraft = NoteFields & {
  kind: NoteKind
  segment_id: string
  expected_text_sha256: string
  expected_speaker?: string
  expected_contact_id?: string
}
export type VoiceprintEntry = PlaybackLocation & {
  id: string
  contact_id: string
  contact_name: string
  title: string
  recording_source?: RecordingRow["source"]
  scene_name?: string
  occasion_title?: string
  occasion_starts_at?: number
  occasion_location?: string
  recorded_at?: number
  end_ms?: number
  status: "queued" | "registered" | "rejected" | "failed" | "cancelled"
  failure_code?: string
  failure_message?: string
  model_revision?: string
}
type VoicePurgeResult = { status: "queued" | "succeeded"; deleted_vectors: number }
export type VoiceprintPage = DirectoryPage<VoiceprintEntry> & {
  authorized_at?: number; consent_epoch: number; can_revoke: boolean; can_purge: boolean; purge?: VoicePurgeResult
}
type VoiceprintFilters = { contact?: string; scene?: string; occasion?: string }
export type TranscriptPage = {
  recording_title?: string
  preview_unavailable?: boolean
  status: RecordingRow["status"]
  failure_code?: string
  failure_message?: string
  can_retry: boolean
  can_label: boolean
  can_edit_text: boolean
  can_reassign_speaker: boolean
  can_edit_layout: boolean
  can_save_memory?: boolean
  can_draft_note?: boolean
  attempt: number
  items: TranscriptSegment[]
  resolved_segment_id?: string
  page: number
  has_next: boolean
}

export type TranscriptSearchPage = { page: number; keyword: string }
export type TranscriptTarget = number | PlaybackLocation | TranscriptSearchPage

export type OverlapReview = {
  start_ms: number
  end_ms: number
  intervals: { start_ms: number; end_ms: number }[]
}

export type FileRecordingInput = {
  title: string
  audio: Blob
  chunkHashes: readonly string[]
  fingerprint: string
  key: string
  occasion_id?: string
  recorded_at?: number
  clip_archive_sha256?: string
}

export type DirectoryPage<T> = { items: T[]; page: number; has_next: boolean }
export type DirectoryKind = "scenes" | "contacts"
export type DirectoryEntry = { id: string; name: string; notes?: string; status?: "active" | "archived" | "deleting"; can_archive?: boolean; can_delete?: boolean }
type ContactDeletionReceipt = { contact_id: string; status: DeletionStatus }
export type OccasionInput = { title: string; scene_id: string; starts_at: number; ends_at?: number; location?: string; notes?: string }
export type Occasion = OccasionInput & { id: string }
export type OccasionRange = { id: string; occasion_id: string; title: string; scene_name: string; start_ms: number; end_ms: number }
export type OccasionRangeEdit =
  | { range_id?: string; occasion_id: string; start_ms: number; end_ms: number }
  | { range_id: string; remove: true }
export type OccasionParticipant = { id: string; name: string; source: "manual" | "confirmed_speaker" }

function directoryQuery(page: number, search = "") {
  return new URLSearchParams({ page: String(page), ...(search ? { q: search } : {}) })
}

function directoryMutation(method: string, key: string, input?: unknown): RequestInit {
  return { method, headers: { "Idempotency-Key": key }, body: input === undefined ? undefined : JSON.stringify(input) }
}

export type UploadProgress = { sent: number; total: number; converting: boolean; checking?: boolean; repairing?: boolean; waiting?: "offline" | "retry" }
export type CaptureDraftVersion = { samples: number; revision: string; prepared?: boolean; saved?: boolean; recording_id?: string }
export type CaptureRecovery = CaptureDraftVersion & { id: string; title: string; recorded_at: number }
type CaptureRecoveryList = { items: CaptureRecovery[]; unavailable: number }

type CaptureReceipt = { sequence: number; offset: number; samples: number; sha256: string }
type CaptureSaveReceipt = RecordingRow & { capture_id: string; samples: number }
type FileUploadPart = { sequence: number; file_bytes: number; sha256: string }
type FileUploadReceipt = FileUploadPart & { upload_id: string }
type FileUploadProgress = { upload_id: string; file_bytes: number; received_bytes: number; chunks?: FileUploadPart[] }
type FileUploadSaveReceipt = RecordingRow & { upload_id: string; file_bytes: number; fingerprint: string }
export type FileUploadDiscardVersion = { upload_id: string; received_bytes: number; revision: string; prepared: boolean }

export async function audioSHA256(audio: Blob) {
  const hash = await crypto.subtle.digest("SHA-256", await audio.arrayBuffer())
  return Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, "0")).join("")
}

export function isCaptureSaveReceipt(saved: CaptureSaveReceipt | null | undefined, captureID: string, samples: number) {
  return typeof saved?.id === "string" && saved.id.length > 0 && saved.source === "microphone" &&
    saved.capture_id === captureID && saved.samples === samples &&
    saved.duration_ms === Math.ceil(samples * 1000 / pcmSampleRate)
}

// Add one typed method per visible project-owned intent. Keep Domainry module
// clients owned by their installed public packages rather than wrapping them here.
export const projectClient = {
  status() {
    return projectRequest<ProjectStatus>("/api/project/status")
  },
  deleteRecording(recordingID: string, key: string) {
    return projectRequest<RecordingDeletionReceipt>(`/api/recordings/${encodeURIComponent(recordingID)}`, directoryMutation("DELETE", key, { confirm: true }))
  },
  resumeRecordingDeletion(id: string, sequence: number, signal: AbortSignal) {
    return projectRequest<RecordingDeletionReceipt>(`/api/recordings/${encodeURIComponent(id)}`,
      { ...directoryMutation("DELETE", crypto.randomUUID(), { retry_sequence: sequence }), signal })
  },
  recordingDeletion(recordingID: string, signal: AbortSignal) {
    return projectRequest<DeletionProgress & { recording_id: string }>(`/api/recordings/${encodeURIComponent(recordingID)}/deletion`, { signal, cache: "no-store" })
  },
  pendingRecordingDeletions(page: number, signal: AbortSignal) {
    return projectRequest<DirectoryPage<string>>(`/api/recording-deletions?${directoryQuery(page)}`, { signal, cache: "no-store" })
  },
  recordings(page: number, signal?: AbortSignal, occasionID?: string) {
    const query = directoryQuery(page)
    if (occasionID) query.set("occasion_id", occasionID)
    return projectRequest<RecordingPage>(`/api/recordings?${query}`, { signal })
  },
  recording(id: string, signal?: AbortSignal) {
    return projectRequest<RecordingRow>(`/api/recordings/${encodeURIComponent(id)}`, { signal, cache: "no-store" })
  },
  directory(kind: DirectoryKind, page: number, search: string, signal?: AbortSignal, activeOnly = false) {
    const query = directoryQuery(page, search)
    if (activeOnly) query.set("active_only", "true")
    return projectRequest<DirectoryPage<DirectoryEntry>>(`/api/${kind}?${query}`, { signal })
  },
  directoryEntry(kind: DirectoryKind, id: string, signal?: AbortSignal) {
    return projectRequest<DirectoryEntry>(`/api/${kind}/${encodeURIComponent(id)}`, { signal, cache: "no-store" })
  },
  saveDirectory(kind: DirectoryKind, id: string | undefined, input: Pick<DirectoryEntry, "name" | "notes">, key: string) {
    const path = id ? `/api/${kind}/${encodeURIComponent(id)}` : `/api/${kind}`
    return projectRequest<DirectoryEntry>(path, directoryMutation(id ? "PUT" : "POST", key, input))
  },
  archiveContact(id: string, key: string) {
    return projectRequest<{ id: string }>(`/api/contacts/${encodeURIComponent(id)}/archive`, directoryMutation("PUT", key, { confirmed: true }))
  },
  deleteContact(id: string, key: string) {
    return projectRequest<ContactDeletionReceipt>(`/api/contacts/${encodeURIComponent(id)}`, directoryMutation("DELETE", key, { confirm: true }))
  },
  resumeContactDeletion(id: string, sequence: number, signal: AbortSignal) {
    return projectRequest<ContactDeletionReceipt>(`/api/contacts/${encodeURIComponent(id)}`,
      { ...directoryMutation("DELETE", crypto.randomUUID(), { retry_sequence: sequence }), signal })
  },
  contactDeletion(id: string, signal: AbortSignal) {
    return projectRequest<DeletionProgress & { contact_id: string }>(`/api/contacts/${encodeURIComponent(id)}/deletion`, { signal, cache: "no-store" })
  },
  occasions(page: number, search: string, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<Occasion>>(`/api/occasions?${directoryQuery(page, search)}`, { signal })
  },
  occasion(id: string, signal?: AbortSignal) {
    return projectRequest<Occasion>(`/api/occasions/${encodeURIComponent(id)}`, { signal })
  },
  saveOccasion(id: string | undefined, input: OccasionInput, key: string) {
    const path = id ? `/api/occasions/${encodeURIComponent(id)}` : "/api/occasions"
    return projectRequest<{ id: string }>(path, directoryMutation(id ? "PUT" : "POST", key, input))
  },
  participants(occasion: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<OccasionParticipant>>(`/api/occasions/${encodeURIComponent(occasion)}/participants?${directoryQuery(page)}`, { signal })
  },
  contactOccasions(contact: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<Occasion>>(`/api/contacts/${encodeURIComponent(contact)}/occasions?${directoryQuery(page)}`, { signal })
  },
  occasionSpeakers(occasion: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<DirectoryEntry>>(`/api/occasions/${encodeURIComponent(occasion)}/confirmed-speakers?${directoryQuery(page)}`, { signal })
  },
  recordingSpeakers(recording: string, enrollment: string, page: number, signal?: AbortSignal) {
    const query = directoryQuery(page)
    query.set("enrollment", enrollment)
    return projectRequest<DirectoryPage<DirectoryEntry>>(`/api/recordings/${encodeURIComponent(recording)}/confirmed-speakers?${query}`, { signal })
  },
  contactSpeech(contact: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<SpeechEvidence>>(`/api/contacts/${encodeURIComponent(contact)}/speech?${directoryQuery(page)}`, { signal })
  },
  personMemories(contact: string, page: number, search: string, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<PersonMemory>>(`/api/contacts/${encodeURIComponent(contact)}/person-memories?${directoryQuery(page, search)}`, { signal, cache: "no-store" })
  },
  createPersonMemory(input: PersonMemoryCreate, key: string) {
    return projectRequest<{ id: string }>("/api/person-memories", directoryMutation("POST", key, input))
  },
  editPersonMemory(id: string, revision: number, content: string, key: string) {
    return projectRequest<{ id: string }>(`/api/person-memories/${encodeURIComponent(id)}`,
      directoryMutation("PUT", key, { expected_revision: revision, content, confirmed: true }))
  },
  removePersonMemory(id: string, revision: number, key: string) {
    return projectRequest<{ id: string }>(`/api/person-memories/${encodeURIComponent(id)}`,
      directoryMutation("DELETE", key, { expected_revision: revision, confirmed: true }))
  },
  noteEntries(recording: string, tasks: boolean, page: number, signal?: AbortSignal) {
    const query = directoryQuery(page)
    if (tasks) query.set("group", "task")
    return projectRequest<DirectoryPage<NoteEntry>>(`/api/recordings/${encodeURIComponent(recording)}/note-entries?${query}`, { signal })
  },
  noteGeneration(recording: string, signal?: AbortSignal) {
    return projectRequest<NoteGenerationState>(`/api/recordings/${encodeURIComponent(recording)}/note-generation`, { signal, cache: "no-store" })
  },
  generateNoteDrafts(recording: string, attempt: number, resume: boolean, key: string, template = "general") {
    return projectRequest<NoteGenerationState>(`/api/recordings/${encodeURIComponent(recording)}/note-generation`,
      directoryMutation("POST", key, { expected_attempt: attempt, confirmed: true, resume, template }))
  },
  noteAssignees(recording: string, page: number, search: string, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<DirectoryEntry>>(`/api/recordings/${encodeURIComponent(recording)}/note-assignees?${directoryQuery(page, search)}`, { signal })
  },
  draftNoteEntry(recording: string, input: NoteDraft, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/note-entries`, directoryMutation("POST", key, input))
  },
  reviewNoteEntry(recording: string, entry: NoteEntry, fields: NoteFields, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/note-entries/${encodeURIComponent(entry.id)}`,
      directoryMutation("PUT", key, { kind: entry.kind, expected_revision: entry.revision, ...fields, confirmed: true }))
  },
  removeNoteEntry(recording: string, entry: NoteEntry, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/note-entries/${encodeURIComponent(entry.id)}`,
      directoryMutation("DELETE", key, { kind: entry.kind, expected_revision: entry.revision, confirmed: true }))
  },
  contactVoiceConsent(contact: string, signal: AbortSignal) {
    return projectRequest<VoiceprintPage>(`/api/contacts/${encodeURIComponent(contact)}/voiceprints?consent_only=true`, { signal, cache: "no-store" })
  },
  contactVoiceprints(contact: string, page: number, scene?: string, occasion?: string, signal?: AbortSignal) {
    const query = directoryQuery(page)
    if (scene) query.set("scene", scene)
    if (occasion) query.set("occasion", occasion)
    return projectRequest<VoiceprintPage>(`/api/contacts/${encodeURIComponent(contact)}/voiceprints?${query}`, { signal })
  },
  voiceprints(page: number, filters: VoiceprintFilters, signal?: AbortSignal) {
    const query = directoryQuery(page)
    if (filters.contact) query.set("contact", filters.contact)
    if (filters.scene) query.set("scene", filters.scene)
    if (filters.occasion) query.set("occasion", filters.occasion)
    return projectRequest<DirectoryPage<VoiceprintEntry>>(`/api/voiceprints?${query}`, { signal, cache: "no-store" })
  },
  voiceprint(id: string, signal: AbortSignal) {
    return projectRequest<VoiceprintEntry>(`/api/voiceprints/${encodeURIComponent(id)}`, { signal, cache: "no-store" })
  },
  async voiceprintAudio(id: string, signal: AbortSignal) {
    const response = await projectResponse(`/api/voiceprints/${encodeURIComponent(id)}/audio`, {
      headers: { Accept: "audio/wav" }, signal, cache: "no-store",
    })
    return response.blob()
  },
  revokeVoiceConsent(contact: string, epoch: number, key: string) {
    return projectRequest<{ id: string }>(`/api/contacts/${encodeURIComponent(contact)}/voice-consent/revoke`,
      directoryMutation("PUT", key, { expected_epoch: epoch }))
  },
  purgeRevokedVoiceprints(contact: string, epoch: number, key: string) {
    return projectRequest<VoicePurgeResult>(`/api/contacts/${encodeURIComponent(contact)}/voiceprints/purge`,
      directoryMutation("PUT", key, { expected_epoch: epoch, confirmed: true }))
  },
  resumeVoiceprintPurge(contact: string, epoch: number, signal: AbortSignal) {
    return projectRequest<VoicePurgeResult>(`/api/contacts/${encodeURIComponent(contact)}/voiceprints/purge`,
      { ...directoryMutation("PUT", crypto.randomUUID(), { expected_epoch: epoch, retry_only: true }), signal })
  },
  labelSpeaker(recording: string, input: SpeakerInput, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/speaker-label`, directoryMutation("PUT", key, input))
  },
  setParticipant(occasion: string, contact: string, present: boolean, key: string) {
    return projectRequest<{ id: string }>(`/api/occasions/${encodeURIComponent(occasion)}/participants/${encodeURIComponent(contact)}`,
      directoryMutation(present ? "PUT" : "DELETE", key))
  },
  assignOccasion(recording: string, occasion: string, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/occasion`,
      directoryMutation("PUT", key, { occasion_id: occasion }))
  },
  occasionRanges(recording: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<OccasionRange>>(`/api/recordings/${encodeURIComponent(recording)}/occasion-ranges?${directoryQuery(page)}`, { signal })
  },
  editOccasionRange(recording: string, input: OccasionRangeEdit, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recording)}/occasion-ranges`, directoryMutation("PUT", key, input))
  },
  async importRecording(input: FileRecordingInput, chunkBytes: number, onProgress: (progress: UploadProgress) => void, signal: AbortSignal) {
    const path = `/api/recording-uploads/${encodeURIComponent(input.key)}`
    const total = input.audio.size
    const session = identitySession()
    function checkSession() {
      signal.throwIfAborted()
      const current = identitySession()
      if (session ? !sameIdentitySession(current, session) : current !== null) {
        throw new Error("登录会话已变化，待续传文件已保留。")
      }
    }
    // These endpoints replay safely with the same upload key, chunk bytes, and completion body.
    async function requestWithRecovery<T>(request: () => Promise<T>, progress: UploadProgress): Promise<T> {
      let retries = 0
      let waiting = false
      let replayedReceipt = false
      for (;;) {
        checkSession()
        if (uploadIsOffline()) {
          waiting = true
          onProgress({ ...progress, waiting: "offline" })
          await waitForUploadConnection(signal)
          continue
        }
        if (waiting) onProgress(progress)
        try {
          const result = await request()
          checkSession()
          return result
        } catch (error) {
          checkSession()
          const transport = isTransportFailure(error)
          if (transport && uploadIsOffline()) continue
          const retryAt = error instanceof ProjectClientError ? error.retryAfterAt : undefined
          const transientStatus = error instanceof ProjectClientError &&
            ([408, 500, 502, 503, 504].includes(error.status) || (error.status === 429 && retryAt !== undefined))
          const invalidReceipt = error instanceof FileUploadReceiptError
          if (invalidReceipt && replayedReceipt) throw error
          if (invalidReceipt) replayedReceipt = true
          if (!transport && !transientStatus && !invalidReceipt && !(error instanceof SyntaxError)) throw error
          let deadline = retryAt ?? 0
          if (deadline <= Date.now()) {
            if (retries >= 2) throw error
            deadline = Date.now() + 1000 * 2 ** retries
            retries += 1
          }
          waiting = true
          onProgress({ ...progress, waiting: "retry" })
          await waitForUploadRetry(deadline, signal)
        }
      }
    }
    const progressMismatch = "服务端的上传进度与所选文件不一致。"
    const { file_bytes: fileBytes, received_bytes: received, chunks = [] } = await requestWithRecovery(async () => {
      const progress = await projectRequest<FileUploadProgress>(path, {
        signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]), cache: "no-store",
      })
      if (progress?.upload_id !== input.key) throw new FileUploadReceiptError(progressMismatch)
      return progress
    }, { sent: 0, total, converting: false })
    if (!Number.isSafeInteger(chunkBytes) || chunkBytes <= 0 || !Array.isArray(chunks) ||
        (chunks.length === 0 ? fileBytes !== 0 : fileBytes !== total)) {
      throw new Error(progressMismatch)
    }
    const chunkCount = Math.ceil(total / chunkBytes)
    const uploaded = new Set<number>()
    let sent = 0
    for (const chunk of chunks) {
      if (!chunk || !Number.isSafeInteger(chunk.sequence) || chunk.sequence < 0 || chunk.sequence >= chunkCount ||
          chunk.file_bytes !== total || !input.chunkHashes[chunk.sequence] || chunk.sha256 !== input.chunkHashes[chunk.sequence] || uploaded.has(chunk.sequence)) {
        throw new Error(progressMismatch)
      }
      uploaded.add(chunk.sequence)
      sent += Math.min(chunkBytes, total - chunk.sequence * chunkBytes)
    }
    if (sent !== received) {
      throw new Error(progressMismatch)
    }
    const sendChunk = async (sequence: number, progress: UploadProgress) => {
      const offset = sequence * chunkBytes
      const body = input.audio.slice(offset, offset + chunkBytes)
      const sha256 = input.chunkHashes[sequence]
      await requestWithRecovery(async () => {
        const receipt = await projectRequest<FileUploadReceipt>(`${path}/chunks/${sequence}`, {
          method: "PUT", signal: AbortSignal.any([signal, AbortSignal.timeout(60_000)]), body,
          headers: { "Content-Type": "application/octet-stream", "X-Audio-File-Bytes": String(total), "X-Audio-SHA256": sha256 },
        })
        if (receipt?.upload_id !== input.key || receipt.sequence !== sequence || receipt.file_bytes !== total || receipt.sha256 !== sha256) {
          throw new FileUploadReceiptError("服务端的文件分段回执与所选文件不一致。")
        }
      }, progress)
      return body.size
    }
    onProgress({ sent, total, converting: false })
    for (let sequence = 0; sequence < chunkCount; sequence += 1) {
      if (uploaded.has(sequence)) continue
      sent += await sendChunk(sequence, { sent, total, converting: false })
      onProgress({ sent, total, converting: false })
    }
    const converting = { sent: total, total, converting: true }
    const submission = JSON.stringify({
      title: input.title, occasion_id: input.occasion_id, recorded_at: input.recorded_at,
      clip_archive_sha256: input.clip_archive_sha256, file_bytes: total,
    })
    function complete() {
      return requestWithRecovery(async () => {
        const saved = await projectRequest<FileUploadSaveReceipt>(`${path}/complete`, {
          method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(120_000)]), body: submission,
        })
        if (typeof saved?.id !== "string" || !saved.id || saved.source !== "file" ||
            saved.upload_id !== input.key || saved.file_bytes !== total || saved.fingerprint !== input.fingerprint ||
            (saved.recorded_at ?? 0) !== (input.recorded_at ?? 0) ||
            !Number.isSafeInteger(saved.duration_ms) || saved.duration_ms <= 0) {
          throw new FileUploadReceiptError("服务端未返回可核对的文件录音回执，待续传文件已保留。")
        }
        return saved
      }, converting)
    }
    onProgress(converting)
    try {
      return await complete()
    } catch (cause) {
      if (!(cause instanceof ProjectClientError) || cause.status !== 422 || cause.code !== "recorder.file_upload_checksum_invalid") throw cause
      const damaged = cause.params?.sequences
      if (!damaged || !/^\d+(,\d+)*$/.test(damaged)) throw cause
      const sequences = new Set(damaged.split(",").map(Number))
      if ([...sequences].some((sequence) => !Number.isSafeInteger(sequence) || sequence >= chunkCount)) throw cause
      const repairing = { sent: total, total, converting: false, repairing: true }
      onProgress(repairing)
      for (const sequence of sequences) await sendChunk(sequence, repairing)
      onProgress(converting)
      return complete()
    }
  },
  async reviewFileUploadDiscard(id: string, signal: AbortSignal) {
    const review = await projectRequest<FileUploadDiscardVersion>(`/api/recording-uploads/${encodeURIComponent(id)}/discard`, {
      cache: "no-store", signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]),
    })
    if (review?.upload_id !== id) throw new FileUploadReceiptError("服务端的丢弃核对回执与当前上传不一致。")
    return review
  },
  discardFileUpload(id: string, revision: string, signal: AbortSignal) {
    return projectRequest<void>(`/api/recording-uploads/${encodeURIComponent(id)}/discard`, {
      method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]),
      body: JSON.stringify({ revision, confirm: true }),
    })
  },
  previewCapture(id: string, block: number, signal: AbortSignal) {
    return projectRequest<PreviewResult>(`/api/recording-captures/${encodeURIComponent(id)}/preview`, {
      method: "POST", body: JSON.stringify({ block }), signal: AbortSignal.any([signal, AbortSignal.timeout(26_000)]), cache: "no-store",
    })
  },
  async openCaptureStream(id: string, signal: AbortSignal) {
    const session = identitySession()
    const path = `/api/recording-captures/${encodeURIComponent(id)}`
    const endpoint = new URL(`${API_ORIGIN}${path}/stream`, location.origin)
    if (!session || endpoint.origin !== location.origin) throw new Error("录音连接需要同源登录。")
    const grant = await projectRequest<{ ticket: string }>(`${path}/stream-ticket`, { method: "POST", signal, cache: "no-store" })
    signal.throwIfAborted()
    assertCaptureSession(session)
    if (!/^ticket\.[A-Z2-7]{26}$/.test(grant.ticket)) throw new Error("录音连接凭据无效。")
    endpoint.protocol = endpoint.protocol === "https:" ? "wss:" : "ws:"
    return new WebSocket(endpoint, ["recorder.pcm.v1", grant.ticket])
  },
  async sendCaptureBlock(id: string, block: DraftCaptureBlock, signal: AbortSignal) {
    const session = identitySession()
    const sha256 = await audioSHA256(block.audio)
    signal.throwIfAborted()
    assertCaptureSession(session)
    const receipt = await projectRequest<CaptureReceipt>(`/api/recording-captures/${encodeURIComponent(id)}/chunks/${block.sequence}`, {
      method: "PUT", signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]), body: new Blob([block.audio, JSON.stringify(block.checkpoint)]), headers: {
        "Content-Type": "application/vnd.recorder.pcm-checkpoint", "X-Audio-Sample-Offset": String(block.offset), "X-Audio-Sample-Count": String(block.samples), "X-Audio-SHA256": sha256,
      },
    }).catch((error: unknown) => {
      if (error instanceof SyntaxError) throw new CaptureChunkReceiptError()
      throw error
    })
    signal.throwIfAborted()
    assertCaptureSession(session)
    if (receipt?.sequence !== block.sequence || receipt.offset !== block.offset || receipt.samples !== block.samples || receipt.sha256 !== sha256) {
      throw new CaptureChunkReceiptError()
    }
  },
  completeCapture(id: string, input: CaptureSubmission, signal: AbortSignal) {
    return projectRequest<CaptureSaveReceipt>(`/api/recording-captures/${encodeURIComponent(id)}/complete`, {
      method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(120_000)]), body: JSON.stringify(input),
    })
  },
  async captureRecoveries(signal: AbortSignal) {
    const result = await projectRequest<CaptureRecoveryList>("/api/recording-captures", { signal, cache: "no-store" })
    if (!Array.isArray(result?.items) || !Number.isSafeInteger(result.unavailable) || result.unavailable < 0) {
      throw new Error("无法核对服务端录音草稿列表。")
    }
    return result
  },
  async recoverCapture(recovery: CaptureRecovery, signal: AbortSignal) {
    const saved = await projectRequest<CaptureSaveReceipt>(`/api/recording-captures/${encodeURIComponent(recovery.id)}/recover`, {
      method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(120_000)]),
      body: JSON.stringify({ revision: recovery.revision }),
    })
    if (!isCaptureSaveReceipt(saved, recovery.id, recovery.samples)) {
      throw new Error("服务端未返回可核对的录音回执，请重新核对草稿。")
    }
    return saved
  },
  captureDraftVersion(id: string, signal: AbortSignal) {
    return projectRequest<CaptureDraftVersion>(`/api/recording-captures/${encodeURIComponent(id)}`, {
      cache: "no-store", signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]),
    })
  },
  discardCapture(id: string, revision: string, signal: AbortSignal) {
    return projectRequest<void>(`/api/recording-captures/${encodeURIComponent(id)}/discard`, {
      method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]),
      body: JSON.stringify({ revision, confirm: true }),
    })
  },
  recordingLimits(signal?: AbortSignal) {
    return projectRequest<RecordingLimits>("/api/recordings/limits", { signal })
  },
  captureTimeline(recordingID: string, signal: AbortSignal) {
    return projectRequest<CaptureTimeline>(`/api/recordings/${encodeURIComponent(recordingID)}/capture-timeline`, { signal, cache: "no-store" })
  },
  reviewOverlap(recordingID: string, atMS: number, signal: AbortSignal) {
    return projectRequest<OverlapReview>(`/api/recordings/${encodeURIComponent(recordingID)}/overlap-review`, {
      method: "POST", signal: AbortSignal.any([signal, AbortSignal.timeout(35_000)]),
      body: JSON.stringify({ at_ms: atMS }),
    })
  },
  recordingTranscript(recordingID: string, target: TranscriptTarget, signal?: AbortSignal) {
    const query = new URLSearchParams()
    if (typeof target === "number") query.set("page", String(target))
    else if ("keyword" in target) {
      query.set("q", target.keyword)
      query.set("page", String(target.page))
    } else {
      query.set("at_ms", String(target.start_ms))
      if (target.segment_id) query.set("segment_id", target.segment_id)
    }
    return projectRequest<TranscriptPage>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript?${query}`, { signal, cache: "no-store" })
  },
  editTranscriptText(recordingID: string, input: TranscriptTextEdit, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/text`, directoryMutation("PUT", key, input))
  },
  transcriptSpeakers(recordingID: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<RecordingSpeaker>>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/speakers?${directoryQuery(page)}`, { signal, cache: "no-store" })
  },
  reassignSegmentSpeaker(recordingID: string, input: SegmentSpeakerEdit, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/speaker`, directoryMutation("PUT", key, input))
  },
  editTranscriptLayout(recordingID: string, input: TranscriptLayoutEdit, key: string) {
    return projectRequest<{ id: string }>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/layout`, directoryMutation("PUT", key, input))
  },
  transcriptOrigins(recordingID: string, segmentID: string, page: number, signal?: AbortSignal) {
    return projectRequest<DirectoryPage<TranscriptOrigin>>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/${encodeURIComponent(segmentID)}/origins?${directoryQuery(page)}`, { signal, cache: "no-store" })
  },
  retryTranscript(recordingID: string, attempt: number) {
    return projectRequest<{ status: "queued" }>(`/api/recordings/${encodeURIComponent(recordingID)}/transcript/retry`, {
      method: "POST", body: JSON.stringify({ expected_attempt: attempt }),
    })
  },
  async recordingAudio(recordingID: string, signal?: AbortSignal) {
    const response = await projectResponse(`/api/recordings/${encodeURIComponent(recordingID)}/audio`, {
      headers: { Accept: "audio/wav" }, signal, cache: "no-store",
    })
    return response.blob()
  },
  recordingPlayback(recordingID: string, signal: AbortSignal) {
    if (API_ORIGIN && API_ORIGIN !== location.origin) throw new Error("长录音需要通过工作台所在的地址回放。")
    const opener = identitySession()
    return openRecordingPlayback(recordingID, async (rejectedToken) => {
      const current = identitySession()
      if (!opener || !current || !sameIdentitySession(current, opener)) return null
      const session = current.access_token === rejectedToken ? await renewIdentitySession(current) : current
      return session && sameIdentitySession(identitySession(), opener) ? { accessToken: session.access_token, tenantId: session.tenant_id } : null
    }, signal)
  },
}
