import { projectRequest, type ProjectStatus } from "./project-client"

export type { ProjectStatus }

export type PageResponse<T> = {
  items: T[]
  total: number
  limit: number
  offset: number
}

export type ContextSourceKind = "external_agent" | "manual" | "automation"
export type ContextSourceStatus = "active" | "paused"

export type ContextSourceItem = {
  id: string
  source_key: string
  name: string
  kind: ContextSourceKind
  status: ContextSourceStatus
  description?: string
  last_synced_at?: number | null
  created_at: number
  updated_at: number
}

export type ContextKind = "progress" | "blocker" | "lead" | "decision" | "signal"
export type ContextStatus = "active" | "processed" | "archived"
export type PriorityLevel = "urgent" | "high" | "normal" | "low"

export type ContextEntryItem = {
  id: string
  source_id: string
  source_name?: string
  title: string
  summary: string
  kind: ContextKind
  topic?: string
  priority: PriorityLevel
  status: ContextStatus
  idempotency_key: string
  linked_todo_id?: string | null
  expires_at?: number | null
  synced_at: number
  created_at: number
  updated_at: number
}

export type TodoStatus = "inbox" | "planned" | "in_progress" | "blocked" | "done" | "cancelled"

export type TodoRecordItem = {
  id: string
  title: string
  objective?: string
  status: TodoStatus
  priority: PriorityLevel
  parent_todo_id?: string | null
  source_context_id?: string | null
  source_recording_id?: string | null
  source_action_item_id?: string | null
  source_invalidated?: boolean
  blocker_reason?: string
  due_at?: number | null
  completed_at?: number | null
  completion_summary?: string
  created_at: number
  updated_at: number
}

export type TodoProgressLogItem = {
  id: string
  todo_id: string
  actor_kind: "user" | "work_agent" | "tool" | "scheduler"
  from_status: TodoStatus
  to_status: TodoStatus
  summary: string
  recorded_at: number
}

export type TodoStatusBreakdown = {
  status: TodoStatus
  count: number
}

export type TodoSummaryResponse = {
  total: number
  active_count?: number
  blocked_count?: number
  overdue_count?: number
  by_status: TodoStatusBreakdown[]
}

function buildQuery(params: Record<string, string | number | undefined>): string {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") query.set(key, String(value))
  }
  const encoded = query.toString()
  return encoded ? `?${encoded}` : ""
}

export const projectClient = {
  status() {
    return projectRequest<ProjectStatus>("/api/project/status")
  },

  listSources(params: { search?: string; status?: ContextSourceStatus | ""; limit?: number; offset?: number } = {}) {
    return projectRequest<PageResponse<ContextSourceItem>>(`/api/context-sources${buildQuery(params)}`)
  },
  createSource(input: { source_key: string; name: string; kind: ContextSourceKind; description?: string }) {
    return projectRequest<ContextSourceItem>("/api/context-sources", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  updateSource(id: string, input: { name?: string; kind?: ContextSourceKind; status?: ContextSourceStatus; description?: string }) {
    return projectRequest<ContextSourceItem>(`/api/context-sources/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    })
  },

  listContexts(params: { search?: string; status?: ContextStatus | ""; source_id?: string; kind?: ContextKind | ""; limit?: number; offset?: number } = {}) {
    return projectRequest<PageResponse<ContextEntryItem>>(`/api/contexts${buildQuery(params)}`)
  },
  ingestContext(input: {
    source_key: string
    idempotency_key: string
    title: string
    summary: string
    kind: ContextKind
    topic?: string
    priority?: PriorityLevel
    expires_at?: number | null
  }) {
    return projectRequest<ContextEntryItem>("/api/contexts/ingest", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  processContext(id: string, status: "processed" | "archived") {
    return projectRequest<ContextEntryItem>(`/api/contexts/${encodeURIComponent(id)}/status`, {
      method: "POST",
      body: JSON.stringify({ status }),
    })
  },
  convertContextToTodo(id: string, input: { title?: string; objective?: string; priority?: PriorityLevel; due_at?: number | null }) {
    return projectRequest<{ context: ContextEntryItem; todo: TodoRecordItem }>(
      `/api/contexts/${encodeURIComponent(id)}/convert-todo`,
      {
        method: "POST",
        body: JSON.stringify(input),
      },
    )
  },

  listTodos(params: { search?: string; status?: TodoStatus | ""; priority?: PriorityLevel | ""; limit?: number; offset?: number } = {}) {
    return projectRequest<PageResponse<TodoRecordItem>>(`/api/todos${buildQuery(params)}`)
  },
  getTodoSummary() {
    return projectRequest<TodoSummaryResponse>("/api/todos/summary")
  },
  createTodo(input: {
    title: string
    objective?: string
    priority: PriorityLevel
    status?: TodoStatus
    parent_todo_id?: string | null
    source_context_id?: string | null
    source_recording_id?: string | null
    source_action_item_id?: string | null
    due_at?: number | null
  }) {
    return projectRequest<TodoRecordItem>("/api/todos", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  updateTodo(
    id: string,
    input: {
      title?: string
      objective?: string
      priority?: PriorityLevel
      due_at?: number | null
      blocker_reason?: string
    },
  ) {
    return projectRequest<TodoRecordItem>(`/api/todos/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    })
  },
  advanceTodo(
    id: string,
    input: {
      to_status: TodoStatus
      summary: string
      blocker_reason?: string
      completion_summary?: string
    },
  ) {
    return projectRequest<{ todo: TodoRecordItem; log: TodoProgressLogItem }>(
      `/api/todos/${encodeURIComponent(id)}/advance`,
      {
        method: "POST",
        body: JSON.stringify(input),
      },
    )
  },
  listTodoProgressLogs(todoId: string, params: { limit?: number; offset?: number } = {}) {
    return projectRequest<PageResponse<TodoProgressLogItem>>(
      `/api/todos/${encodeURIComponent(todoId)}/progress-logs${buildQuery(params)}`,
    )
  },
  sweepOverdueTodos() {
    return projectRequest<{ overdue_count: number; notified_ids: string[] }>("/api/todos/sweep-overdue", {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  askAssistant(input: {
    question: string
    recording_id?: string
    contact_id?: string
    history?: Array<{ role: "user" | "assistant"; content: string }>
  }) {
    return projectRequest<AssistantAskResponse>("/api/assistant/ask", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  listNotificationInbox() {
    return projectRequest<{ items: NotificationInboxItem[]; unread_count: number; total?: number }>("/api/notifications/inbox")
  },
  markNotificationInboxRead(ids: string[]) {
    return projectRequest<{ marked: number }>("/api/notifications/inbox/read", {
      method: "POST",
      body: JSON.stringify({ ids }),
    })
  },
  listIntegrationCatalog() {
    return projectRequest<{
      count: number
      connectors: DomainryConnectorItem[]
      connections?: Array<Record<string, unknown>>
    }>("/integration/catalog")
  },
  listConnectorCatalog() {
    return projectRequest<{ items: ConnectorCatalogItem[]; total: number }>("/api/context-sources/connectors")
  },
  listIntegrationConnections() {
    return projectRequest<{ items?: DomainryConnectionItem[]; connections?: DomainryConnectionItem[] }>("/integration/connections")
  },
  listIntegrationConnectionAccounts() {
    return projectRequest<{ items?: Array<Record<string, unknown>>; accounts?: Array<Record<string, unknown>> }>("/integration/connection-accounts")
  },
  upsertIntegrationSecret(secretKey: string, body: { kind: string; description?: string; value: string }) {
    return projectRequest<Record<string, unknown>>(`/integration/secrets/${encodeURIComponent(secretKey)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    })
  },
  upsertIntegrationConnection(key: string, body: {
    connector_key: string
    provider_key: string
    name?: string
    status?: string
    config?: Record<string, unknown>
    secret_refs?: Record<string, string>
  }) {
    return projectRequest<DomainryConnectionItem>(`/integration/connections/${encodeURIComponent(key)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    })
  },
  deleteIntegrationConnection(key: string) {
    return projectRequest<Record<string, unknown>>(`/integration/connections/${encodeURIComponent(key)}`, {
      method: "DELETE",
    })
  },
  testIntegrationConnection(key: string) {
    return projectRequest<Record<string, unknown>>(`/integration/connections/${encodeURIComponent(key)}/test`, {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  verifySource(id: string, body: { endpoint_url?: string; imap_host?: string; imap_port?: number } = {}) {
    return projectRequest<{ source_id: string; ok: boolean; message: string; checked_at?: number }>(
      `/api/context-sources/${encodeURIComponent(id)}/verify`,
      { method: "POST", body: JSON.stringify(body) },
    )
  },
  syncCalendar(id: string, body: { ics_url?: string; ics_content?: string }) {
    return projectRequest<{ events: number; ingested: number; cancelled: number; duplicates: number }>(
      `/api/context-sources/${encodeURIComponent(id)}/sync-calendar`,
      { method: "POST", body: JSON.stringify(body) },
    )
  },
  syncEmail(id: string, rawMessages: string[]) {
    return projectRequest<{ ingested: number; duplicates: number }>(
      `/api/context-sources/${encodeURIComponent(id)}/sync-email`,
      { method: "POST", body: JSON.stringify({ raw_messages: rawMessages }) },
    )
  },
  generateDailyPlan() {
    return projectRequest<DailyPlanResponse>("/api/assistant/daily-plan", {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  executePlannedAction(input: {
    idempotency_key: string
    action_kind: "create_todo" | "advance_todo" | "cancel"
    title: string
    objective?: string
    priority?: string
    target_id?: string
    target_status?: string
    confirmed: boolean
  }) {
    return projectRequest<ExecutionReceiptItem>("/api/assistant/actions/execute", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  extractRecordingMemories(recordingID: string) {
    return projectRequest<{ recording_id: string; title: string; candidates: Array<{ speaker_label: string; category: string; content: string; quote: string; segment_id: string; start_ms: number; end_ms: number; status: string }> }>(
      `/api/assistant/recordings/${encodeURIComponent(recordingID)}/extract-memories`,
      { method: "POST", body: JSON.stringify({}) },
    )
  },
  listMCPPlugins() {
    return projectRequest<{ items: MCPPluginItem[]; total: number }>("/api/plugins/mcp")
  },
  connectMCPPlugin(input: { url: string; name?: string; auth_header?: string }) {
    return projectRequest<MCPPluginItem>("/api/plugins/mcp/connect", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  updateMCPPlugin(id: string, input: { enabled?: boolean; disabled_tools?: string[]; name?: string }) {
    return projectRequest<MCPPluginItem>(`/api/plugins/mcp/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    })
  },
  refreshMCPPlugin(id: string) {
    return projectRequest<MCPPluginItem>(`/api/plugins/mcp/${encodeURIComponent(id)}/refresh`, {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  deleteMCPPlugin(id: string) {
    return projectRequest<{ deleted: string }>(`/api/plugins/mcp/${encodeURIComponent(id)}`, {
      method: "DELETE",
    })
  },
  getPersonBrief(contactID: string) {
    return projectRequest<PersonBriefResponse>(`/api/people/${encodeURIComponent(contactID)}/brief`)
  },
  listCommitments(params?: { contact_id?: string; recording_id?: string; status?: string }) {
    const query = new URLSearchParams()
    if (params?.contact_id) query.set("contact_id", params.contact_id)
    if (params?.recording_id) query.set("recording_id", params.recording_id)
    if (params?.status) query.set("status", params.status)
    const suffix = query.toString() ? `?${query.toString()}` : ""
    return projectRequest<{ items: CommitmentItem[]; total: number; open_count: number; overdue_count: number; fulfilled_count: number }>(`/api/commitments${suffix}`)
  },
  createCommitment(input: { contact_id?: string; recording_id?: string; direction?: "i_promised" | "they_promised" | "mutual"; title: string; quote?: string; due_at?: number }) {
    return projectRequest<CommitmentItem>("/api/commitments", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  updateCommitment(id: string, input: { status?: "open" | "fulfilled" | "overdue" | "cancelled"; evidence_note?: string; due_at?: number }) {
    return projectRequest<CommitmentItem>(`/api/commitments/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    })
  },
  convertCommitmentToTodo(id: string) {
    return projectRequest<{ todo_id: string; commitment_id?: string; already_linked?: boolean }>(`/api/commitments/${encodeURIComponent(id)}/convert-to-todo`, {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  acceptMemoryCandidate(id: string, input?: { content?: string; contact_id?: string }) {
    return projectRequest<{ candidate: MemoryCandidateItem; confirmed_memory: string }>(`/api/memories/candidates/${encodeURIComponent(id)}/accept`, {
      method: "POST",
      body: JSON.stringify(input ?? {}),
    })
  },
  dismissMemoryCandidate(id: string) {
    return projectRequest<{ candidate: MemoryCandidateItem }>(`/api/memories/candidates/${encodeURIComponent(id)}/dismiss`, {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  ingestWebhookEvent(input: {
    provider: string
    event_id?: string
    event_type?: string
    title?: string
    summary?: string
    sender?: string
    topic?: string
    priority?: string
    raw_rfc822?: string
    raw_ics?: string
  }) {
    return projectRequest<{ accepted: boolean; delivery_mode: string; provider: string; source_key: string; idempotency_key: string }>("/api/contexts/events/webhook", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  syncActiveSession() {
    return projectRequest<{ mode: string; per_user_timers: number; webhook_ingress: string; active_sources: string[]; synced_at: number }>("/api/contexts/sync/active", {
      method: "POST",
      body: JSON.stringify({}),
    })
  },
  getChatTurnsIndex(sessionId = "default") {
    return projectRequest<{ session_id: string; total_turns: number; turns: ChatTurnIndexEntry[] }>(
      `/api/assistant/sessions/${encodeURIComponent(sessionId)}/turns-index`,
    )
  },
  getChatSessionMessages(sessionId = "default", params?: { limit?: number; before?: string; after?: string; around?: string }) {
    const query = new URLSearchParams()
    if (params?.limit) query.set("limit", String(params.limit))
    if (params?.before) query.set("before", params.before)
    if (params?.after) query.set("after", params.after)
    if (params?.around) query.set("around", params.around)
    const suffix = query.toString() ? `?${query.toString()}` : ""
    return projectRequest<ChatMessagesPageResponse>(
      `/api/assistant/sessions/${encodeURIComponent(sessionId)}/messages${suffix}`,
    )
  },
  saveChatSessionTurn(sessionId: string, turn: Omit<ChatTurnRecord, "turn_index">) {
    return projectRequest<{ session_id: string; total_turns: number; turn: ChatTurnRecord }>(
      `/api/assistant/sessions/${encodeURIComponent(sessionId)}/turns`,
      {
        method: "POST",
        body: JSON.stringify(turn),
      },
    )
  },
  clearChatSession(sessionId = "default") {
    return projectRequest<{ session_id: string; cleared: boolean }>(
      `/api/assistant/sessions/${encodeURIComponent(sessionId)}`,
      { method: "DELETE" },
    )
  },
  listOAuthOptions() {
    return projectRequest<{ items?: Array<{ application_key?: string; key?: string; provider_key?: string; connector_key?: string; scopes?: string[] }> }>("/integration/oauth-authorizations/options")
  },
  startOAuthAuthorization(input: { application_key: string; name?: string; scope?: string; scopes?: string[] }) {
    return projectRequest<{ session_id?: string; authorize_url?: string; authorization_url?: string }>("/integration/oauth-authorizations", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
  getEnterpriseApprovedPlugins() {
    return projectRequest<{
      enforced: boolean
      policy: {
        strict_allowlist: boolean
        allow_member_custom_mcp: boolean
        require_oauth_for_saas: boolean
        default_tool_mode: string
      }
      items: Array<{
        plugin_key: string
        kind: "saas" | "mcp" | "skill" | string
        name: string
        description?: string
        icon_url?: string
        endpoint_url?: string
        oauth_app_key?: string
        status: string
        risk_tier: string
        allowed_tools?: string[]
      }>
      total: number
    }>("/api/plugins/catalog")
  },
  submitPluginAccessRequest(input: { plugin_key?: string; kind?: string; name: string; endpoint_url?: string; justification: string; requested_capabilities?: string[] }) {
    return projectRequest<{ id: string; status: string }>("/api/plugins/governance/requests", {
      method: "POST",
      body: JSON.stringify(input),
    })
  },
}

export type MCPToolItem = {
  name: string
  description?: string
}

export type MemoryCandidateItem = {
  id: string
  contact_id?: string
  contact_name?: string
  recording_id: string
  recording_title?: string
  segment_id: string
  speaker_label?: string
  category: "preference" | "commitment" | "decision" | "key_fact" | string
  content: string
  quote?: string
  start_ms: number
  end_ms: number
  confidence: number
  status: "pending" | "accepted" | "dismissed" | string
  confirmed_memory?: string
  created_at?: string
}

export type CommitmentItem = {
  id: string
  contact_id?: string
  contact_name?: string
  recording_id?: string
  recording_title?: string
  segment_id?: string
  linked_todo_id?: string
  direction: "i_promised" | "they_promised" | "mutual" | string
  title: string
  quote?: string
  speaker_label?: string
  start_ms?: number
  end_ms?: number
  due_at?: number
  status: "open" | "fulfilled" | "overdue" | "cancelled" | string
  is_overdue: boolean
  fulfilled_at?: number
  evidence_note?: string
  created_at?: string
  updated_at?: string
}

export type PersonBriefResponse = {
  contact: { id: string; name: string; notes?: string; status: string }
  recent_recordings: Array<{ id: string; title: string; duration_ms: number; created_at: string }>
  confirmed_memories: Array<{
    id: string
    content: string
    status: string
    recording_id?: string
    recording_title?: string
    segment_id?: string
    start_ms?: number
    end_ms?: number
  }>
  pending_candidates: MemoryCandidateItem[]
  open_commitments: CommitmentItem[]
  fulfilled_commitment_count: number
  related_todos: Array<{ id: string; title: string; status: string; priority: string; blocker_reason?: string; due_at?: number }>
  communication_preferences: string[]
  generated_at: number
}

export type MCPPluginItem = {
  id: string
  name: string
  url: string
  has_auth: boolean
  enabled: boolean
  tools: MCPToolItem[]
  disabled_tools?: string[]
  status: string
  last_error?: string
  updated_at: number
}

export type PlannedActionItem = {
  action_id: string
  action_kind: "create_todo" | "advance_todo" | "follow_up"
  title: string
  reason: string
  target_id?: string
  target_status?: string
  priority?: string
  requires_confirmation: boolean
  status: string
}

export type DailyPlanResponse = {
  generated_at: number
  source: "llm" | "structured"
  summary: string
  open_count: number
  blocked_count: number
  overdue_count: number
  signal_count: number
  actions: PlannedActionItem[]
}

export type ExecutionReceiptItem = {
  receipt_id: string
  idempotency_key: string
  action_kind: string
  title: string
  status: string
  executed_by: string
  before_status?: string
  after_status?: string
  result_id?: string
  error_message?: string
  timestamp: number
}

export type DomainryConnectionItem = {
  key?: string
  connection_key?: string
  connector_key: string
  provider_key: string
  name?: string
  status?: string
  config?: Record<string, unknown>
  secret_refs?: Record<string, string>
  updated_at?: string | number
}

export type DomainryConnectorItem = {
  key: string
  name: string
  description?: string
  adapter_ready?: boolean
  capabilities?: string[]
  providers?: Array<{ key: string; name?: string }>
  config?: {
    default_connection_key?: string
    config_fields?: string[]
    secret_refs?: string[]
  }
}

export type ConnectorCatalogItem = {
  key: string
  name: string
  category: string
  description?: string
  auth_mode?: string
}

export type NotificationInboxItem = {
  id: string
  kind: "todo_blocked" | "todo_overdue" | "external_signal"
  severity: "warning" | "info"
  title: string
  body: string
  target_type: "todo" | "context"
  target_id: string
  updated_at: number
  read?: boolean
}

export type AssistantCitation = {
  kind: "transcript" | "summary" | "action_item" | "person_memory" | "contact" | "todo" | "context"
  id: string
  title: string
  excerpt: string
  recording_id?: string
  segment_id?: string
  start_ms?: number
  status?: string
}

export type AssistantAskResponse = {
  question: string
  answer: string
  answer_source?: "llm" | "retrieval"
  citations: AssistantCitation[]
  tools_used?: string[]
  matched_counts: {
    transcripts: number
    summaries: number
    memories: number
    contacts?: number
    todos: number
    contexts: number
  }
}

export type ChatTurnIndexEntry = {
  turn_index: number
  message_id: string
  created_at: number
  user_preview: string
  assistant_preview: string
  attachment_count: number
}

export type ChatTurnRecord = {
  turn_index: number
  message_id: string
  created_at: number
  user_text: string
  assistant_text: string
  attachments?: Array<{ id?: string; name: string; kind?: string }>
  mentions?: Array<{ kind: "person" | "recording"; id: string; label: string }>
  tools_used?: string[]
  citations?: AssistantCitation[]
  model?: string
}

export type ChatMessagesPageResponse = {
  session_id: string
  total_turns: number
  has_older: boolean
  has_newer: boolean
  anchor_id?: string
  turns: ChatTurnRecord[]
}

export const workClient = projectClient
