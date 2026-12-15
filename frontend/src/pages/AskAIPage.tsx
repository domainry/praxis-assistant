import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type KeyboardEvent, type ReactNode } from "react"
import { ArrowDown, ArrowUp, AudioLines, BookOpen, ChevronDown, FileText, Image as ImageIcon, Loader2, MessageSquarePlus, Mic, Paperclip, Play, Plus, Sparkles, Square, User, Wrench, X } from "lucide-react"

import { identitySession } from "@/auth-client"
import { ChatTimelineRail } from "@/components/ChatTimelineRail"
import { SHELL_COPY, type AppLocale } from "@/lib/app-locale"
import { friendlyErrorMessage } from "@/lib/friendly-error"
import { transcribeVoiceBlob, uploadAttachmentResumable, type ParsedAttachment, type UploadProgressState } from "@/lib/ask-attachments"
import { loadAskMessages, loadSavedAskModel, saveAskMessages, saveAskModel } from "@/lib/ask-history"
import { formatDuration } from "@/lib/time"
import { projectClient, type DirectoryEntry, type RecordingRow } from "@/project-client"
import { workClient, type AssistantCitation, type ChatTurnIndexEntry, type ChatTurnRecord } from "@/work-client"

const AVAILABLE_MODELS = [
  { id: "deepseek-v4.1-flash", label: "DeepSeek V4.1 Flash", tag: "极速" },
  { id: "kimi-k3.1-pro", label: "Kimi K3.1 Pro", tag: "长文" },
  { id: "qwen4-max", label: "Qwen4 Max", tag: "旗舰" },
  { id: "glm-5.3-flash", label: "GLM-5.3 Flash", tag: "轻量" },
] as const

type MentionOption =
  | { kind: "person"; id: string; label: string; entry: DirectoryEntry }
  | { kind: "recording"; id: string; label: string; entry: RecordingRow }

type ChatMessageItem = {
  id: string
  turnId?: string
  createdAt?: number
  attachmentCount?: number
  role: "user" | "assistant"
  content: string
  streaming?: boolean
  activeTool?: string
  toolsUsed?: string[]
  citations?: AssistantCitation[]
  error?: string
}

const CHAT_SESSION_ID = "default"
const CHAT_PAGE_LIMIT = 20

function turnsToMessages(turns: ChatTurnRecord[]): ChatMessageItem[] {
  const out: ChatMessageItem[] = []
  for (const t of turns) {
    out.push({
      id: `${t.message_id}:u`,
      turnId: t.message_id,
      createdAt: t.created_at,
      attachmentCount: t.attachments?.length ?? 0,
      role: "user",
      content: t.user_text,
    })
    if (t.assistant_text) {
      out.push({
        id: `${t.message_id}:a`,
        turnId: t.message_id,
        createdAt: t.created_at,
        role: "assistant",
        content: t.assistant_text,
        toolsUsed: t.tools_used,
        citations: t.citations,
      })
    }
  }
  return out
}

function deriveLocalTurnsIndex(messages: ChatMessageItem[]): ChatTurnIndexEntry[] {
  const entries: ChatTurnIndexEntry[] = []
  let idx = 0
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i]
    if (m.role !== "user") continue
    idx += 1
    const next = messages[i + 1]?.role === "assistant" ? messages[i + 1] : undefined
    const turnId = m.turnId || m.id
    const userPreview = m.content.replace(/\s+/g, " ").trim().slice(0, 64)
    const assistantPreview = (next?.content ?? "").replace(/\s+/g, " ").trim().slice(0, 110)
    entries.push({
      turn_index: idx,
      message_id: turnId,
      created_at: m.createdAt || Date.now(),
      user_preview: userPreview,
      assistant_preview: assistantPreview,
      attachment_count: m.attachmentCount ?? 0,
    })
  }
  return entries
}

function renderInlineMarkdown(line: string): ReactNode[] {
  const parts = line.split(/(\*\*[^*]+\*\*|`[^`]+`)/g)
  return parts.map((part, i) => {
    if (part.startsWith("**") && part.endsWith("**") && part.length > 4) {
      return <strong key={i} className="font-semibold text-foreground">{part.slice(2, -2)}</strong>
    }
    if (part.startsWith("`") && part.endsWith("`") && part.length > 2) {
      return <code key={i} className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[12px] text-foreground">{part.slice(1, -1)}</code>
    }
    return <span key={i}>{part}</span>
  })
}

function renderMarkdownText(content: string) {
  const lines = content.split("\n")
  return (
    <div className="grid gap-1.5 text-[14px] leading-6 text-foreground/95">
      {lines.map((raw, idx) => {
        const trimmed = raw.trim()
        if (!trimmed) return <div key={idx} className="h-1.5" />
        if (trimmed.startsWith("### ")) {
          return <h4 key={idx} className="mt-1 text-sm font-bold text-foreground">{renderInlineMarkdown(trimmed.slice(4))}</h4>
        }
        if (trimmed.startsWith("## ")) {
          return <h3 key={idx} className="mt-1 text-[15px] font-bold text-foreground">{renderInlineMarkdown(trimmed.slice(3))}</h3>
        }
        if (/^[-•*]\s+/.test(trimmed)) {
          return (
            <div key={idx} className="flex items-start gap-2 pl-1">
              <span className="mt-2 size-1.5 shrink-0 rounded-full bg-primary/70" aria-hidden="true" />
              <span className="min-w-0 flex-1">{renderInlineMarkdown(trimmed.replace(/^[-•*]\s+/, ""))}</span>
            </div>
          )
        }
        return <p key={idx} className="whitespace-pre-wrap">{renderInlineMarkdown(raw)}</p>
      })}
    </div>
  )
}

export function AskAIPage({
  locale = "zh-CN",
  onOpenRecording,
  onOpenTodos,
  onOpenPeople,
  onOpenSignals,
}: {
  locale?: AppLocale
  onOpenRecording: (recordingID: string, startMS?: number, segmentID?: string) => void
  onOpenTodos?: () => void
  onOpenPeople?: (contactID?: string) => void
  onOpenSignals?: () => void
}) {
  const t = SHELL_COPY[locale]
  const session = identitySession()
  const tenantID = session?.tenant_id
  const userID = session?.user?.user_id

  const [messages, setMessages] = useState<ChatMessageItem[]>(() => loadAskMessages(tenantID, userID))
  const [turnsIndex, setTurnsIndex] = useState<ChatTurnIndexEntry[]>([])
  const [hasOlder, setHasOlder] = useState(false)
  const [hasNewer, setHasNewer] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [jumpingTurn, setJumpingTurn] = useState(false)
  const [activeTurnId, setActiveTurnId] = useState("")
  const [highlightedTurnId, setHighlightedTurnId] = useState("")
  const [input, setInput] = useState("")
  const [model, setModel] = useState<string>(() => loadSavedAskModel(AVAILABLE_MODELS[0].id))
  const [modelMenuOpen, setModelMenuOpen] = useState(false)
  const [plusMenuMode, setPlusMenuMode] = useState<"closed" | "root" | "recordings" | "people" | "templates">("closed")
  const [streaming, setStreaming] = useState(false)

  const [attachedFiles, setAttachedFiles] = useState<ParsedAttachment[]>([])
  const [uploadProgress, setUploadProgress] = useState<UploadProgressState | null>(null)
  const uploadAbortRef = useRef<AbortController | null>(null)
  const [composerNotice, setComposerNotice] = useState("")
  const [scopedRecording, setScopedRecording] = useState<RecordingRow | null>(null)
  const [scopedContact, setScopedContact] = useState<DirectoryEntry | null>(null)
  const [recentRecordings, setRecentRecordings] = useState<RecordingRow[]>([])
  const [recentContacts, setRecentContacts] = useState<DirectoryEntry[]>([])
  const [mentionDataLoaded, setMentionDataLoaded] = useState(false)
  const [mentionIndex, setMentionIndex] = useState(0)

  const [voiceState, setVoiceState] = useState<"idle" | "recording" | "transcribing">("idle")
  const [voiceSeconds, setVoiceSeconds] = useState(0)
  const mediaRecorderRef = useRef<MediaRecorder | null>(null)
  const mediaChunksRef = useRef<Blob[]>([])
  const voiceTimerRef = useRef<number | null>(null)

  const abortRef = useRef<AbortController | null>(null)
  const scrollContainerRef = useRef<HTMLDivElement | null>(null)
  const bottomRef = useRef<HTMLDivElement | null>(null)
  const turnRefs = useRef<Map<string, HTMLDivElement>>(new Map())
  const suppressAutoScrollRef = useRef(false)
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const modelMenuRef = useRef<HTMLDivElement | null>(null)
  const plusMenuRef = useRef<HTMLDivElement | null>(null)

  // Hydrate two-tier paginated chat history (lightweight full turns-index + latest 20 turns)
  useEffect(() => {
    let active = true
    void Promise.all([
      workClient.getChatTurnsIndex(CHAT_SESSION_ID).catch(() => null),
      workClient.getChatSessionMessages(CHAT_SESSION_ID, { limit: CHAT_PAGE_LIMIT }).catch(() => null),
    ]).then(([indexRes, pageRes]) => {
      if (!active) return
      if (indexRes && Array.isArray(indexRes.turns) && indexRes.turns.length > 0) {
        setTurnsIndex(indexRes.turns)
      }
      if (pageRes && Array.isArray(pageRes.turns) && pageRes.turns.length > 0) {
        suppressAutoScrollRef.current = false
        setMessages(turnsToMessages(pageRes.turns))
        setHasOlder(Boolean(pageRes.has_older))
        setHasNewer(Boolean(pageRes.has_newer))
        const lastTurn = pageRes.turns[pageRes.turns.length - 1]
        if (lastTurn?.message_id) setActiveTurnId(lastTurn.message_id)
      }
    })
    return () => {
      active = false
    }
  }, [tenantID, userID])

  const effectiveTurnsIndex = useMemo(() => {
    if (turnsIndex.length > 0) return turnsIndex
    return deriveLocalTurnsIndex(messages)
  }, [turnsIndex, messages])

  useEffect(() => {
    if (!suppressAutoScrollRef.current && !hasNewer) {
      bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" })
    }
    suppressAutoScrollRef.current = false
    if (!hasNewer) {
      saveAskMessages(messages, tenantID, userID)
    }
  }, [messages, tenantID, userID, hasNewer])

  // Track currently visible turn for Timeline Minimap Rail active indicator
  useEffect(() => {
    const container = scrollContainerRef.current
    if (!container || typeof IntersectionObserver === "undefined") return
    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((e) => e.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
        const firstId = visible[0]?.target.getAttribute("data-turn-id")
        if (firstId) setActiveTurnId(firstId)
      },
      { root: container, rootMargin: "-15% 0px -55% 0px", threshold: 0.1 },
    )
    for (const el of turnRefs.current.values()) {
      observer.observe(el)
    }
    return () => observer.disconnect()
  }, [messages])

  const flashHighlightTurn = useCallback((turnId: string) => {
    setHighlightedTurnId(turnId)
    window.setTimeout(() => {
      setHighlightedTurnId((cur) => (cur === turnId ? "" : cur))
    }, 1600)
  }, [])

  const loadOlderMessages = useCallback(async () => {
    if (loadingOlder || !hasOlder) return
    const oldestTurnId = messages.find((m) => m.role === "user")?.turnId
    if (!oldestTurnId) return
    const container = scrollContainerRef.current
    const prevScrollHeight = container?.scrollHeight ?? 0
    setLoadingOlder(true)
    try {
      const page = await workClient.getChatSessionMessages(CHAT_SESSION_ID, {
        before: oldestTurnId,
        limit: CHAT_PAGE_LIMIT,
      })
      if (page.turns.length > 0) {
        suppressAutoScrollRef.current = true
        setMessages((prev) => [...turnsToMessages(page.turns), ...prev])
        setHasOlder(Boolean(page.has_older))
        requestAnimationFrame(() => {
          if (container) {
            container.scrollTop = container.scrollHeight - prevScrollHeight
          }
        })
      } else {
        setHasOlder(false)
      }
    } finally {
      setLoadingOlder(false)
    }
  }, [hasOlder, loadingOlder, messages])

  const jumpToLatest = useCallback(async () => {
    setJumpingTurn(true)
    try {
      const page = await workClient.getChatSessionMessages(CHAT_SESSION_ID, { limit: CHAT_PAGE_LIMIT })
      suppressAutoScrollRef.current = false
      setMessages(turnsToMessages(page.turns))
      setHasOlder(Boolean(page.has_older))
      setHasNewer(false)
      const lastId = page.turns[page.turns.length - 1]?.message_id
      if (lastId) setActiveTurnId(lastId)
    } finally {
      setJumpingTurn(false)
    }
  }, [])

  const handleJumpToTurn = useCallback(async (messageId: string) => {
    const existingEl = turnRefs.current.get(messageId)
    if (existingEl) {
      existingEl.scrollIntoView({ behavior: "smooth", block: "center" })
      setActiveTurnId(messageId)
      flashHighlightTurn(messageId)
      return
    }
    // Turn is outside the current DOM window -> fetch centered window via ?around=<id>
    setJumpingTurn(true)
    try {
      const page = await workClient.getChatSessionMessages(CHAT_SESSION_ID, {
        around: messageId,
        limit: CHAT_PAGE_LIMIT,
      })
      if (page.turns.length > 0) {
        suppressAutoScrollRef.current = true
        setMessages(turnsToMessages(page.turns))
        setHasOlder(Boolean(page.has_older))
        setHasNewer(Boolean(page.has_newer))
        setActiveTurnId(messageId)
        requestAnimationFrame(() => {
          requestAnimationFrame(() => {
            const target = turnRefs.current.get(messageId)
            target?.scrollIntoView({ behavior: "smooth", block: "center" })
            flashHighlightTurn(messageId)
          })
        })
      }
    } finally {
      setJumpingTurn(false)
    }
  }, [flashHighlightTurn])

  useEffect(() => {
    saveAskModel(model)
  }, [model])

  useEffect(() => {
    const el = textareaRef.current
    if (!el) return
    el.style.height = "auto"
    el.style.height = `${Math.min(180, Math.max(44, el.scrollHeight))}px`
  }, [input])

  useEffect(() => {
    if (!modelMenuOpen && plusMenuMode === "closed") return
    function onDocClick(event: MouseEvent) {
      if (modelMenuRef.current && !modelMenuRef.current.contains(event.target as Node)) {
        setModelMenuOpen(false)
      }
      if (plusMenuRef.current && !plusMenuRef.current.contains(event.target as Node)) {
        setPlusMenuMode("closed")
      }
    }
    document.addEventListener("mousedown", onDocClick)
    return () => document.removeEventListener("mousedown", onDocClick)
  }, [modelMenuOpen, plusMenuMode])

  function stopStreaming() {
    abortRef.current?.abort()
    abortRef.current = null
    setStreaming(false)
    setMessages((prev) =>
      prev.map((m) => (m.streaming ? { ...m, streaming: false, activeTool: undefined } : m)),
    )
  }

  function startNewChat() {
    stopStreaming()
    setMessages([])
    setTurnsIndex([])
    setHasOlder(false)
    setHasNewer(false)
    setActiveTurnId("")
    saveAskMessages([], tenantID, userID)
    void workClient.clearChatSession(CHAT_SESSION_ID).catch(() => {})
    setAttachedFiles([])
    setScopedRecording(null)
    setScopedContact(null)
    setInput("")
    setPlusMenuMode("closed")
    textareaRef.current?.focus()
  }

  async function ensureContextCatalog() {
    if (mentionDataLoaded) return
    setMentionDataLoaded(true)
    const [recs, people] = await Promise.allSettled([
      projectClient.recordings(1),
      projectClient.directory("contacts", 1, ""),
    ])
    if (recs.status === "fulfilled") setRecentRecordings((recs.value.items ?? []).slice(0, 12))
    if (people.status === "fulfilled") setRecentContacts((people.value.items ?? []).slice(0, 12))
  }

  async function openRecordingsPicker() {
    setPlusMenuMode("recordings")
    try {
      const page = await projectClient.recordings(1)
      setRecentRecordings((page.items ?? []).slice(0, 12))
      setMentionDataLoaded(true)
    } catch {
      setRecentRecordings([])
    }
  }

  async function openPeoplePicker() {
    setPlusMenuMode("people")
    try {
      const page = await projectClient.directory("contacts", 1, "")
      setRecentContacts((page.items ?? []).slice(0, 12))
      setMentionDataLoaded(true)
    } catch {
      setRecentContacts([])
    }
  }

  async function handleFileSelected(event: ChangeEvent<HTMLInputElement>) {
    const files = Array.from(event.target.files ?? [])
    event.target.value = ""
    if (files.length === 0) return
    setComposerNotice("")
    const controller = new AbortController()
    uploadAbortRef.current = controller
    const next: ParsedAttachment[] = []
    const errors: string[] = []
    for (const file of files.slice(0, 3)) {
      if (file.size > 100 * 1024 * 1024) {
        errors.push(`${file.name} 超过 100MB 上限`)
        continue
      }
      try {
        const parsed = await uploadAttachmentResumable(file, {
          signal: controller.signal,
          onProgress: (state) => setUploadProgress(state),
        })
        next.push(parsed)
      } catch (cause) {
        if ((cause as { name?: string })?.name === "AbortError") {
          setComposerNotice("已暂停上传，再次选择同一文件可断点续传")
          break
        }
        errors.push(cause instanceof Error ? cause.message : `上传 ${file.name} 失败`)
      }
    }
    uploadAbortRef.current = null
    setUploadProgress(null)
    if (next.length > 0) {
      setAttachedFiles((prev) => [...prev, ...next].slice(0, 3))
    }
    if (errors.length > 0) {
      setComposerNotice(errors.join("；"))
    }
  }

  async function toggleVoiceInput() {
    setComposerNotice("")
    if (voiceState === "transcribing") return
    if (voiceState === "recording") {
      mediaRecorderRef.current?.stop()
      return
    }
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined") {
      setComposerNotice("当前浏览器不支持直接麦克风录音，可通过 + 上传音频文件转写")
      return
    }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      const preferredMime = MediaRecorder.isTypeSupported("audio/webm;codecs=opus")
        ? "audio/webm;codecs=opus"
        : MediaRecorder.isTypeSupported("audio/webm")
          ? "audio/webm"
          : ""
      const recorder = preferredMime ? new MediaRecorder(stream, { mimeType: preferredMime }) : new MediaRecorder(stream)
      mediaChunksRef.current = []
      recorder.ondataavailable = (e) => {
        if (e.data.size > 0) mediaChunksRef.current.push(e.data)
      }
      recorder.onstop = async () => {
        stream.getTracks().forEach((tr) => tr.stop())
        if (voiceTimerRef.current) {
          window.clearInterval(voiceTimerRef.current)
          voiceTimerRef.current = null
        }
        const blob = new Blob(mediaChunksRef.current, { type: recorder.mimeType || "audio/webm" })
        mediaChunksRef.current = []
        if (blob.size < 200) {
          setVoiceState("idle")
          setVoiceSeconds(0)
          return
        }
        setVoiceState("transcribing")
        try {
          const ext = blob.type.includes("mp4") ? "m4a" : blob.type.includes("ogg") ? "ogg" : "webm"
          const res = await transcribeVoiceBlob(blob, `voice.${ext}`)
          if (res.text) {
            setInput((prev) => (prev.trim() ? `${prev.trim()} ${res.text}` : res.text))
            textareaRef.current?.focus()
          }
        } catch (cause) {
          setComposerNotice(cause instanceof Error ? cause.message : "语音转写失败")
        } finally {
          setVoiceState("idle")
          setVoiceSeconds(0)
        }
      }
      mediaRecorderRef.current = recorder
      recorder.start()
      setVoiceState("recording")
      setVoiceSeconds(0)
      voiceTimerRef.current = window.setInterval(() => {
        setVoiceSeconds((s) => {
          if (s >= 119) {
            recorder.stop()
            return s
          }
          return s + 1
        })
      }, 1000)
    } catch {
      setComposerNotice("未能获取麦克风权限，请检查浏览器权限设置")
    }
  }

  useEffect(() => {
    return () => {
      if (voiceTimerRef.current) window.clearInterval(voiceTimerRef.current)
      if (mediaRecorderRef.current && mediaRecorderRef.current.state !== "inactive") {
        mediaRecorderRef.current.stop()
      }
    }
  }, [])

  const mentionMatch = useMemo(() => {
    const m = input.match(/(?:^|\s)@([^\s@]{0,24})$/)
    return m ? { raw: m[0], query: m[1].toLowerCase() } : null
  }, [input])

  useEffect(() => {
    if (mentionMatch) {
      void ensureContextCatalog()
      setMentionIndex(0)
    }
  }, [mentionMatch?.query])

  const mentionOptions = useMemo<MentionOption[]>(() => {
    if (!mentionMatch) return []
    const q = mentionMatch.query
    const items: MentionOption[] = []
    for (const person of recentContacts) {
      if (!q || person.name.toLowerCase().includes(q)) {
        items.push({ kind: "person", id: person.id, label: person.name, entry: person })
      }
    }
    for (const rec of recentRecordings) {
      if (!q || rec.title.toLowerCase().includes(q)) {
        items.push({ kind: "recording", id: rec.id, label: rec.title, entry: rec })
      }
    }
    return items.slice(0, 6)
  }, [mentionMatch, recentContacts, recentRecordings])

  function applyMention(option: MentionOption) {
    if (option.kind === "person") {
      setScopedContact(option.entry)
    } else {
      setScopedRecording(option.entry)
    }
    setInput((prev) => prev.replace(/(?:^|\s)@[^\s@]{0,24}$/, (m) => (m.startsWith(" ") ? " " : "")))
    textareaRef.current?.focus()
  }

  async function sendMessage(rawText: string) {
    const text = rawText.trim()
    if (!text || streaming) return

    const contextTags: string[] = []
    if (scopedContact) contextTags.push(`@${scopedContact.name}`)
    if (scopedRecording) contextTags.push(`🎙 ${scopedRecording.title}`)
    const fileNote = attachedFiles.length > 0 ? `📎 ${attachedFiles.map((f) => f.name).join("、")}` : ""
    const prefix = contextTags.length > 0 ? `${contextTags.join(" ")} ` : ""
    const displayUserText = fileNote ? `${prefix}${text}\n\n${fileNote}` : `${prefix}${text}`

    const turnId = `turn_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`
    const turnCreatedAt = Date.now()
    const attachmentMeta = attachedFiles.map((f) => ({ id: f.documentId, name: f.name, kind: f.kind }))
    const userMsg: ChatMessageItem = {
      id: `${turnId}:u`,
      turnId,
      createdAt: turnCreatedAt,
      attachmentCount: attachmentMeta.length,
      role: "user",
      content: displayUserText,
    }
    const assistantId = `${turnId}:a`
    const assistantPlaceholder: ChatMessageItem = {
      id: assistantId,
      turnId,
      createdAt: turnCreatedAt,
      role: "assistant",
      content: "",
      streaming: true,
    }
    let accAssistantText = ""
    let accCitations: AssistantCitation[] = []
    let accToolsUsed: string[] = []

    const historyPayload = messages
      .filter((m) => !m.error && m.content.trim())
      .slice(-12)
      .map((m) => ({ role: m.role, content: m.content }))

    const filesToSend = attachedFiles.map((f) => ({
      document_id: f.documentId,
      name: f.name,
      kind: f.kind,
      mime_type: f.mimeType,
      content: f.content,
      image_data_url: f.imageDataUrl,
      total_chars: f.originalChars,
      chunk_count: f.chunkCount,
      indexed: f.indexed,
      outline: f.outline,
    }))
    const recID = scopedRecording?.id
    const contactID = scopedContact?.id

    setMessages((prev) => [...prev, userMsg, assistantPlaceholder])
    setInput("")
    setAttachedFiles([])
    setScopedContact(null)
    setScopedRecording(null)
    setStreaming(true)

    const controller = new AbortController()
    abortRef.current = controller

    try {
      const current = identitySession()
      const headers: Record<string, string> = {
        "Content-Type": "application/json",
        Accept: "text/event-stream",
      }
      if (current?.access_token) headers.Authorization = `Bearer ${current.access_token}`
      if (current?.tenant_id) headers["X-Tenant-ID"] = current.tenant_id

      const response = await fetch("/api/assistant/ask/stream", {
        method: "POST",
        headers,
        body: JSON.stringify({
          question: text,
          model,
          recording_id: recID || undefined,
          contact_id: contactID || undefined,
          attachments: filesToSend.length > 0 ? filesToSend : undefined,
          history: historyPayload,
        }),
        signal: controller.signal,
      })

      if (!response.ok || !response.body) {
        throw new Error(`服务返回异常（HTTP ${response.status}）`)
      }

      const reader = response.body.getReader()
      const decoder = new TextDecoder("utf-8")
      let buffer = ""

      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const events = buffer.split("\n\n")
        buffer = events.pop() ?? ""

        for (const chunk of events) {
          const line = chunk
            .split("\n")
            .find((l) => l.startsWith("data:"))
          if (!line) continue
          const jsonText = line.slice(5).trim()
          if (!jsonText) continue
          try {
            const payload = JSON.parse(jsonText) as {
              type: "delta" | "tool" | "done" | "error"
              text?: string
              label?: string
              citations?: AssistantCitation[]
              tools_used?: string[]
              message?: string
            }
            if (payload.type === "delta" && payload.text) {
              accAssistantText += payload.text
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantId
                    ? { ...m, content: m.content + payload.text, activeTool: undefined }
                    : m,
                ),
              )
            } else if (payload.type === "tool") {
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantId
                    ? { ...m, activeTool: payload.label || "正在调用工作区工具…" }
                    : m,
                ),
              )
            } else if (payload.type === "done") {
              accCitations = payload.citations ?? []
              accToolsUsed = payload.tools_used ?? []
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantId
                    ? {
                        ...m,
                        streaming: false,
                        activeTool: undefined,
                        citations: accCitations,
                        toolsUsed: accToolsUsed,
                      }
                    : m,
                ),
              )
            } else if (payload.type === "error") {
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantId
                    ? { ...m, streaming: false, activeTool: undefined, error: payload.message || "回答生成失败" }
                    : m,
                ),
              )
            }
          } catch {
            // Ignore malformed SSE chunk
          }
        }
      }
    } catch (cause) {
      if ((cause as { name?: string })?.name !== "AbortError") {
        setMessages((prev) =>
          prev.map((m) =>
            m.id === assistantId
              ? {
                  ...m,
                  streaming: false,
                  activeTool: undefined,
                  error: cause instanceof Error ? cause.message : "连接中断，请重试。",
                }
              : m,
          ),
        )
      }
    } finally {
      abortRef.current = null
      setStreaming(false)
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, streaming: false, activeTool: undefined } : m)),
      )
      setActiveTurnId(turnId)
      if (accAssistantText.trim()) {
        void workClient
          .saveChatSessionTurn(CHAT_SESSION_ID, {
            message_id: turnId,
            created_at: turnCreatedAt,
            user_text: displayUserText,
            assistant_text: accAssistantText,
            attachments: attachmentMeta.length > 0 ? attachmentMeta : undefined,
            tools_used: accToolsUsed.length > 0 ? accToolsUsed : undefined,
            citations: accCitations.length > 0 ? accCitations : undefined,
            model,
          })
          .then((saved) => {
            setTurnsIndex((prev) => {
              const entry: ChatTurnIndexEntry = {
                turn_index: saved.turn.turn_index,
                message_id: saved.turn.message_id,
                created_at: saved.turn.created_at,
                user_preview: displayUserText.replace(/\s+/g, " ").trim().slice(0, 64),
                assistant_preview: accAssistantText.replace(/\s+/g, " ").trim().slice(0, 110),
                attachment_count: attachmentMeta.length,
              }
              const exists = prev.some((e) => e.message_id === entry.message_id)
              return exists ? prev.map((e) => (e.message_id === entry.message_id ? entry : e)) : [...prev, entry]
            })
          })
          .catch(() => {})
      }
    }
  }

  function handleKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (mentionOptions.length > 0) {
      if (event.key === "ArrowDown") {
        event.preventDefault()
        setMentionIndex((i) => (i + 1) % mentionOptions.length)
        return
      }
      if (event.key === "ArrowUp") {
        event.preventDefault()
        setMentionIndex((i) => (i - 1 + mentionOptions.length) % mentionOptions.length)
        return
      }
      if (event.key === "Enter" && !event.nativeEvent.isComposing) {
        event.preventDefault()
        applyMention(mentionOptions[mentionIndex] ?? mentionOptions[0])
        return
      }
      if (event.key === "Escape") {
        event.preventDefault()
        setInput((prev) => prev.replace(/@([^\s@]{0,24})$/, "$1"))
        return
      }
    }
    if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      void sendMessage(input)
    }
  }

  const activeModel = AVAILABLE_MODELS.find((m) => m.id === model) ?? AVAILABLE_MODELS[0]
  const hasAttachments = attachedFiles.length > 0 || Boolean(scopedRecording) || Boolean(scopedContact)

  return (
    <div id="ask" className="relative flex h-[calc(100vh-112px)] w-full flex-col">
      <input
        ref={fileInputRef}
        type="file"
        accept=".pdf,.docx,.xlsx,.txt,.md,.csv,.json,.log,.xml,.yaml,.yml,.png,.jpg,.jpeg,.webp,.gif,.wav,.mp3,.m4a,.webm,.ogg,image/*,audio/*"
        multiple
        className="hidden"
        onChange={(e) => void handleFileSelected(e)}
      />

      {/* Left-Edge Timeline Minimap Rail + Chat thread */}
      <div className="relative flex min-h-0 flex-1">
        <ChatTimelineRail
          turns={effectiveTurnsIndex}
          activeMessageId={activeTurnId || effectiveTurnsIndex[effectiveTurnsIndex.length - 1]?.message_id || ""}
          locale={locale}
          onSelectTurn={(messageId) => void handleJumpToTurn(messageId)}
        />

        <div
          ref={scrollContainerRef}
          onScroll={(e) => {
            if (e.currentTarget.scrollTop < 120 && hasOlder && !loadingOlder) {
              void loadOlderMessages()
            }
          }}
          className="flex-1 overflow-y-auto px-2 pb-6 pt-4 sm:px-4"
        >
        {messages.length === 0 ? (
          <div className="mx-auto flex h-full max-w-2xl flex-col items-center justify-center gap-6 text-center">
            <div className="inline-flex size-12 items-center justify-center rounded-2xl bg-primary/10 text-primary shadow-sm">
              <Sparkles className="size-6" aria-hidden="true" />
            </div>
            <div className="grid gap-1.5">
              <h2 className="text-2xl font-bold tracking-tight text-foreground">{t.askGreeting}</h2>
              <p className="text-sm text-muted-foreground">{t.askSubtitle}</p>
            </div>
            <div className="flex flex-wrap justify-center gap-2">
              {t.quickPrompts.map((prompt) => (
                <button
                  key={prompt}
                  type="button"
                  onClick={() => void sendMessage(prompt)}
                  className="rounded-full border border-border bg-card px-4 py-2 text-xs font-medium text-foreground shadow-xs transition-colors hover:border-primary/40 hover:bg-accent hover:text-primary"
                >
                  {prompt}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className="mx-auto grid max-w-3xl gap-6">
            {hasOlder && (
              <div className="flex justify-center">
                <button
                  type="button"
                  disabled={loadingOlder}
                  onClick={() => void loadOlderMessages()}
                  className="inline-flex items-center gap-1.5 rounded-full border border-border bg-card px-3.5 py-1 text-xs text-muted-foreground shadow-xs transition hover:border-primary/35 hover:text-primary disabled:opacity-60"
                >
                  {loadingOlder && <Loader2 className="size-3 animate-spin" aria-hidden="true" />}
                  <span>
                    {loadingOlder
                      ? locale === "zh-CN" ? "正在加载更早消息…" : "Loading earlier…"
                      : locale === "zh-CN" ? "加载更早消息" : "Load earlier messages"}
                  </span>
                </button>
              </div>
            )}
            {messages.map((msg) =>
              msg.role === "user" ? (
                <div
                  key={msg.id}
                  data-turn-id={msg.turnId || msg.id}
                  ref={(el) => {
                    const tid = msg.turnId || msg.id
                    if (el) turnRefs.current.set(tid, el)
                    else turnRefs.current.delete(tid)
                  }}
                  className={`flex justify-end rounded-2xl transition-all duration-500 ${
                    highlightedTurnId && highlightedTurnId === (msg.turnId || msg.id)
                      ? "bg-primary/10 p-2 ring-2 ring-primary/35"
                      : ""
                  }`}
                >
                  <div className="max-w-[82%] rounded-2xl rounded-br-sm bg-primary px-4 py-2.5 text-[14px] leading-6 text-primary-foreground shadow-xs">
                    <p className="whitespace-pre-wrap">{msg.content}</p>
                  </div>
                </div>
              ) : (
                <div key={msg.id} className="flex items-start gap-3">
                  <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-primary/20 bg-primary/10 text-primary">
                    <Sparkles className="size-3.5" aria-hidden="true" />
                  </span>
                  <div className="grid min-w-0 flex-1 gap-2 pt-0.5">
                    {msg.activeTool && (
                      <div className="inline-flex w-fit items-center gap-1.5 rounded-full border border-border bg-secondary/70 px-3 py-1 text-xs text-muted-foreground">
                        <Wrench className="size-3 animate-pulse text-primary" aria-hidden="true" />
                        <span>{msg.activeTool}</span>
                      </div>
                    )}

                    {msg.content ? (
                      <div className="min-w-0">
                        {renderMarkdownText(msg.content)}
                        {msg.streaming && (
                          <span className="ml-0.5 inline-block h-4 w-1.5 animate-pulse rounded-xs bg-primary align-middle" aria-hidden="true" />
                        )}
                      </div>
                    ) : msg.streaming && !msg.activeTool ? (
                      <div className="flex items-center gap-1.5 py-1.5 text-xs text-muted-foreground">
                        <span className="size-1.5 animate-bounce rounded-full bg-primary/70 [animation-delay:0ms]" />
                        <span className="size-1.5 animate-bounce rounded-full bg-primary/70 [animation-delay:150ms]" />
                        <span className="size-1.5 animate-bounce rounded-full bg-primary/70 [animation-delay:300ms]" />
                      </div>
                    ) : null}

                    {msg.error && (
                      <p className="rounded-lg border border-destructive/25 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
                        {friendlyErrorMessage(msg.error, { locale })}
                      </p>
                    )}

                    {!msg.streaming && msg.citations && msg.citations.length > 0 && (
                      <div className="flex flex-wrap gap-1.5 pt-1">
                        {msg.citations.slice(0, 6).map((cite) => {
                          const canJump = Boolean(cite.recording_id || cite.kind === "todo" || cite.kind === "contact" || cite.kind === "context")
                          return (
                            <button
                              key={`${cite.kind}-${cite.id}`}
                              type="button"
                              disabled={!canJump}
                              onClick={() => {
                                if (cite.recording_id) {
                                  onOpenRecording(cite.recording_id, cite.start_ms, cite.segment_id)
                                } else if (cite.kind === "todo") {
                                  onOpenTodos?.()
                                } else if (cite.kind === "contact") {
                                  onOpenPeople?.(cite.id)
                                } else if (cite.kind === "context") {
                                  onOpenSignals?.()
                                }
                              }}
                              className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1 text-left text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5 disabled:cursor-default disabled:opacity-75"
                            >
                              {cite.start_ms && cite.start_ms > 0 ? (
                                <span className="inline-flex shrink-0 items-center gap-1 font-mono font-semibold text-primary">
                                  <Play className="size-3" aria-hidden="true" />
                                  {formatDuration(cite.start_ms, true)}
                                </span>
                              ) : null}
                              <span className="truncate font-medium">{cite.title}</span>
                            </button>
                          )
                        })}
                      </div>
                    )}
                  </div>
                </div>
              ),
            )}
            <div ref={bottomRef} />
          </div>
        )}
        </div>

        {(hasNewer || jumpingTurn) && (
          <div className="pointer-events-none absolute bottom-3 left-0 right-0 flex justify-center">
            <button
              type="button"
              disabled={jumpingTurn}
              onClick={() => void jumpToLatest()}
              className="pointer-events-auto inline-flex items-center gap-1.5 rounded-full border border-primary/30 bg-card/95 px-3.5 py-1.5 text-xs font-medium text-primary shadow-md backdrop-blur transition hover:bg-primary hover:text-primary-foreground"
            >
              {jumpingTurn ? <Loader2 className="size-3.5 animate-spin" /> : <ArrowDown className="size-3.5" />}
              <span>{locale === "zh-CN" ? "回到最新消息" : locale === "ja-JP" ? "最新へ戻る" : "Jump to latest"}</span>
            </button>
          </div>
        )}
      </div>

      {/* Modern floating chat composer */}
      <div className="shrink-0 px-2 pb-3 pt-2 sm:px-4">
        <div className="relative mx-auto max-w-3xl rounded-[20px] border border-border/90 bg-card shadow-[0_4px_20px_rgba(15,23,42,0.06)] transition-all focus-within:border-primary/45 focus-within:ring-2 focus-within:ring-primary/10">
          {/* @ Quick mention autocomplete */}
          {mentionOptions.length > 0 && (
            <div className="absolute bottom-full left-3 right-3 z-30 mb-2 rounded-xl border border-border bg-card p-1.5 shadow-xl">
              <div className="px-2.5 py-1 text-[11px] font-medium text-muted-foreground">{t.mentionHint}</div>
              <div className="grid gap-0.5">
                {mentionOptions.map((opt, idx) => (
                  <button
                    key={`${opt.kind}-${opt.id}`}
                    type="button"
                    onMouseDown={(e) => { e.preventDefault(); applyMention(opt) }}
                    className={`flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
                      idx === mentionIndex ? "bg-accent font-semibold text-primary" : "text-foreground hover:bg-secondary"
                    }`}
                  >
                    {opt.kind === "person" ? (
                      <User className="size-3.5 shrink-0 text-primary" aria-hidden="true" />
                    ) : (
                      <Mic className="size-3.5 shrink-0 text-primary" aria-hidden="true" />
                    )}
                    <span className="truncate">{opt.label}</span>
                    <span className="ml-auto shrink-0 rounded bg-secondary px-1.5 py-0.5 text-[10px] text-muted-foreground">
                      {opt.kind === "person" ? t.people : t.recordings}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {/* Attached office context chips (files / images / audio / recording / person) */}
          {(hasAttachments || uploadProgress || composerNotice) && (
            <div className="flex flex-wrap items-center gap-2 border-b border-border/60 px-4 pb-2.5 pt-3">
              {attachedFiles.map((file) => (
                <span
                  key={file.id}
                  title={file.note || file.name}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-secondary/60 px-2.5 py-1 text-xs font-medium text-foreground"
                >
                  {file.kind === "image" && file.imageDataUrl ? (
                    <img src={file.imageDataUrl} alt={file.name} className="size-5 rounded object-cover" />
                  ) : file.kind === "image" ? (
                    <ImageIcon className="size-3.5 text-primary" aria-hidden="true" />
                  ) : file.kind === "audio" ? (
                    <AudioLines className="size-3.5 text-primary" aria-hidden="true" />
                  ) : (
                    <FileText className="size-3.5 text-primary" aria-hidden="true" />
                  )}
                  <span className="max-w-[150px] truncate">{file.name}</span>
                  {file.kind === "audio" && file.durationMs ? (
                    <span className="rounded bg-card px-1 text-[10px] text-muted-foreground">{formatDuration(file.durationMs, true)}</span>
                  ) : null}
                  {file.indexed && file.chunkCount ? (
                    <span className="rounded bg-emerald-500/12 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700">
                      全文索引 · {file.chunkCount}段
                    </span>
                  ) : null}
                  <button
                    type="button"
                    aria-label={`移除 ${file.name}`}
                    onClick={() => setAttachedFiles((prev) => prev.filter((f) => f.id !== file.id))}
                    className="rounded-full p-0.5 text-muted-foreground hover:bg-card hover:text-foreground"
                  >
                    <X className="size-3" />
                  </button>
                </span>
              ))}
              {uploadProgress && (
                <div className="flex min-w-[220px] max-w-xs flex-1 items-center gap-2.5 rounded-lg border border-primary/25 bg-primary/5 px-3 py-1.5 text-xs">
                  <Loader2 className="size-3.5 shrink-0 animate-spin text-primary" aria-hidden="true" />
                  <div className="grid min-w-0 flex-1 gap-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-foreground">{uploadProgress.fileName}</span>
                      <span className="shrink-0 font-mono text-[11px] font-semibold text-primary">
                        {uploadProgress.stage === "indexing"
                          ? "建索引中…"
                          : `${uploadProgress.resumed ? "断点续传 " : ""}${uploadProgress.percent}%`}
                      </span>
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-secondary">
                      <div
                        className="h-full rounded-full bg-primary transition-all duration-200"
                        style={{ width: `${uploadProgress.percent}%` }}
                      />
                    </div>
                  </div>
                  <button
                    type="button"
                    title="暂停上传（支持断点续传）"
                    aria-label="暂停上传"
                    onClick={() => uploadAbortRef.current?.abort()}
                    className="rounded-full p-0.5 text-muted-foreground hover:bg-card hover:text-foreground"
                  >
                    <X className="size-3.5" />
                  </button>
                </div>
              )}
              {composerNotice && (
                <span className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-xs text-amber-900">
                  <span>{composerNotice}</span>
                  <button type="button" onClick={() => setComposerNotice("")} className="rounded-full p-0.5 hover:bg-card">
                    <X className="size-3" />
                  </button>
                </span>
              )}
              {scopedRecording && (
                <span className="inline-flex items-center gap-1.5 rounded-lg border border-primary/25 bg-primary/8 px-2.5 py-1 text-xs font-medium text-primary">
                  <Mic className="size-3.5" aria-hidden="true" />
                  <span className="max-w-[180px] truncate">{scopedRecording.title}</span>
                  <button
                    type="button"
                    aria-label="取消录音范围"
                    onClick={() => setScopedRecording(null)}
                    className="rounded-full p-0.5 hover:bg-card"
                  >
                    <X className="size-3" />
                  </button>
                </span>
              )}
              {scopedContact && (
                <span className="inline-flex items-center gap-1.5 rounded-lg border border-primary/25 bg-primary/8 px-2.5 py-1 text-xs font-medium text-primary">
                  <User className="size-3.5" aria-hidden="true" />
                  <span className="max-w-[140px] truncate">{scopedContact.name}</span>
                  <button
                    type="button"
                    aria-label="取消人物范围"
                    onClick={() => setScopedContact(null)}
                    className="rounded-full p-0.5 hover:bg-card"
                  >
                    <X className="size-3" />
                  </button>
                </span>
              )}
            </div>
          )}

          <textarea
            ref={textareaRef}
            rows={1}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={handleKeyDown}
            placeholder={t.askPlaceholder}
            className="block max-h-[180px] w-full resize-none bg-transparent px-4 pb-1.5 pt-3.5 text-[14px] leading-6 text-foreground placeholder:text-muted-foreground/70 focus:outline-none"
          />
          <div className="flex items-center justify-between gap-2 px-3 pb-2.5 pt-1">
            <div className="flex items-center gap-1">
              {/* + Office context & attachment menu */}
              <div className="relative" ref={plusMenuRef}>
                <button
                  type="button"
                  title="添加附件或引用上下文"
                  aria-label="添加附件或引用上下文"
                  onClick={() => setPlusMenuMode((m) => (m === "closed" ? "root" : "closed"))}
                  className="inline-flex size-8 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground"
                >
                  <Plus className="size-[17px] stroke-[1.75]" />
                </button>
                {plusMenuMode !== "closed" && (
                  <div className="absolute bottom-10 left-0 z-30 w-60 rounded-xl border border-border bg-card p-1.5 shadow-xl">
                    {plusMenuMode === "root" && (
                      <div className="grid gap-0.5">
                        <button
                          type="button"
                          onClick={() => { setPlusMenuMode("closed"); fileInputRef.current?.click() }}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-foreground hover:bg-secondary"
                        >
                          <Paperclip className="size-3.5 text-primary" aria-hidden="true" />
                          <span>{t.attachFile}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => void openRecordingsPicker()}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-foreground hover:bg-secondary"
                        >
                          <Mic className="size-3.5 text-primary" aria-hidden="true" />
                          <span>{t.attachRecording}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => void openPeoplePicker()}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-foreground hover:bg-secondary"
                        >
                          <User className="size-3.5 text-primary" aria-hidden="true" />
                          <span>{t.attachPerson}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => setPlusMenuMode("templates")}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-foreground hover:bg-secondary"
                        >
                          <BookOpen className="size-3.5 text-primary" aria-hidden="true" />
                          <span>{t.promptTemplatesLabel}</span>
                        </button>
                        <div className="my-1 h-px bg-border" />
                        <button
                          type="button"
                          onClick={startNewChat}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
                        >
                          <MessageSquarePlus className="size-3.5" aria-hidden="true" />
                          <span>{t.newChat}</span>
                        </button>
                      </div>
                    )}
                    {plusMenuMode === "recordings" && (
                      <div className="grid gap-1">
                        <div className="flex items-center justify-between px-2 py-1 text-[11px] font-semibold text-muted-foreground">
                          <span>选择录音作为上下文</span>
                          <button type="button" className="text-primary hover:underline" onClick={() => setPlusMenuMode("root")}>返回</button>
                        </div>
                        {recentRecordings.length === 0 ? (
                          <p className="px-2 py-3 text-center text-xs text-muted-foreground">暂无录音</p>
                        ) : (
                          recentRecordings.map((rec) => (
                            <button
                              key={rec.id}
                              type="button"
                              onClick={() => { setScopedRecording(rec); setPlusMenuMode("closed") }}
                              className="truncate rounded-lg px-2.5 py-1.5 text-left text-xs text-foreground hover:bg-secondary"
                            >
                              {rec.title}
                            </button>
                          ))
                        )}
                      </div>
                    )}
                    {plusMenuMode === "templates" && (
                      <div className="grid gap-1">
                        <div className="flex items-center justify-between px-2 py-1 text-[11px] font-semibold text-muted-foreground">
                          <span>{t.promptTemplatesLabel}</span>
                          <button type="button" className="text-primary hover:underline" onClick={() => setPlusMenuMode("root")}>返回</button>
                        </div>
                        {t.officeTemplates.map((tpl) => (
                          <button
                            key={tpl.id}
                            type="button"
                            onClick={() => {
                              setInput(tpl.prompt)
                              setPlusMenuMode("closed")
                              textareaRef.current?.focus()
                            }}
                            className="grid gap-0.5 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-secondary"
                          >
                            <span className="text-xs font-medium text-foreground">{tpl.title}</span>
                            <span className="line-clamp-1 text-[11px] text-muted-foreground">{tpl.desc}</span>
                          </button>
                        ))}
                      </div>
                    )}
                    {plusMenuMode === "people" && (
                      <div className="grid gap-1">
                        <div className="flex items-center justify-between px-2 py-1 text-[11px] font-semibold text-muted-foreground">
                          <span>选择人物作为上下文</span>
                          <button type="button" className="text-primary hover:underline" onClick={() => setPlusMenuMode("root")}>返回</button>
                        </div>
                        {recentContacts.length === 0 ? (
                          <p className="px-2 py-3 text-center text-xs text-muted-foreground">暂无人物档案</p>
                        ) : (
                          recentContacts.map((person) => (
                            <button
                              key={person.id}
                              type="button"
                              onClick={() => { setScopedContact(person); setPlusMenuMode("closed") }}
                              className="truncate rounded-lg px-2.5 py-1.5 text-left text-xs text-foreground hover:bg-secondary"
                            >
                              {person.name}
                            </button>
                          ))
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* Model selector */}
              <div className="relative" ref={modelMenuRef}>
                <button
                  type="button"
                  onClick={() => setModelMenuOpen((v) => !v)}
                  className="inline-flex h-8 items-center gap-1.5 rounded-full px-2.5 text-[13px] font-medium text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground"
                >
                  <Sparkles className="size-3.5 text-primary" aria-hidden="true" />
                  <span>{activeModel.label}</span>
                  <ChevronDown className="size-3.5 opacity-65" aria-hidden="true" />
                </button>
                {modelMenuOpen && (
                  <div className="absolute bottom-10 left-0 z-30 w-56 rounded-xl border border-border bg-card p-1.5 shadow-xl">
                    {AVAILABLE_MODELS.map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => {
                          setModel(item.id)
                          setModelMenuOpen(false)
                        }}
                        className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                          item.id === model ? "bg-accent font-semibold text-primary" : "text-foreground hover:bg-secondary"
                        }`}
                      >
                        <span>{item.label}</span>
                        <span className="rounded bg-secondary px-1.5 py-0.5 text-[10px] text-muted-foreground">{item.tag}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            </div>

            <div className="flex items-center gap-1.5">
              {/* Voice input button (local SenseVoiceSmall ASR) */}
              <button
                type="button"
                disabled={streaming || voiceState === "transcribing"}
                onClick={() => void toggleVoiceInput()}
                title={voiceState === "recording" ? t.voiceRecording : voiceState === "transcribing" ? t.voiceTranscribing : t.voiceInput}
                aria-label={voiceState === "recording" ? t.voiceRecording : t.voiceInput}
                className={`inline-flex h-8 items-center justify-center gap-1.5 rounded-full text-xs font-medium transition-colors ${
                  voiceState === "recording"
                    ? "bg-destructive/12 px-2.5 text-destructive ring-1 ring-destructive/30"
                    : "size-8 text-muted-foreground hover:bg-secondary hover:text-foreground disabled:opacity-50"
                }`}
              >
                {voiceState === "transcribing" ? (
                  <Loader2 className="size-4 animate-spin text-primary" aria-hidden="true" />
                ) : voiceState === "recording" ? (
                  <>
                    <span className="size-2 animate-pulse rounded-full bg-destructive" aria-hidden="true" />
                    <span className="font-mono text-[11px]">{Math.floor(voiceSeconds / 60)}:{String(voiceSeconds % 60).padStart(2, "0")}</span>
                  </>
                ) : (
                  <Mic className="size-[17px] stroke-[1.75]" aria-hidden="true" />
                )}
              </button>

              {streaming ? (
                <button
                  type="button"
                  onClick={stopStreaming}
                  aria-label="停止生成"
                  className="inline-flex size-8 items-center justify-center rounded-full bg-foreground text-background transition-transform hover:scale-105"
                >
                  <Square className="size-3 fill-current" />
                </button>
              ) : (
                <button
                  type="button"
                  disabled={!input.trim() || Boolean(uploadProgress)}
                  onClick={() => void sendMessage(input)}
                  aria-label="发送消息"
                  className="inline-flex size-8 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-xs transition-all hover:bg-primary/90 disabled:cursor-not-allowed disabled:bg-secondary disabled:text-muted-foreground/70 disabled:shadow-none"
                >
                  <ArrowUp className="size-4 stroke-[2.25]" />
                </button>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
