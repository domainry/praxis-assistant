import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"

import { BookmarkPlus, FilePlus2, PencilLine, Scissors, Share2, UserRoundPen } from "lucide-react"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Button } from "@/components/ui/button"
import { RecorderIcon } from "@/components/ui/recorder-icon"
import { Input } from "@/components/ui/input"
import { copyQuoteTextToClipboard, exportAudioSegmentsWAV, exportQuoteCardPNG, totalAudioRangesMS, type QuoteSnippet } from "@/lib/quote-card-export"
import { speakerLabel } from "@/lib/speaker-label"
import { formatDuration, formatPlaybackTime } from "@/lib/time"
import { CapturePreview, PreviewChanges } from "./CapturePreview"
import { SpeakerLabelForm } from "./SpeakerLabelForm"
import { TranscriptTextForm } from "./TranscriptTextForm"
import { TranscriptSpeakerForm } from "./TranscriptSpeakerForm"
import { TranscriptLayoutForm } from "./TranscriptLayoutForm"
import { TranscriptOrigins } from "./TranscriptOrigins"
import { VoiceMatchSuggestion } from "./VoiceMatchSuggestion"
import { VoiceprintSourceSpeakers } from "./VoiceprintSourceRow"
import { PersonMemoryForm } from "./PersonMemoryForm"
import { NoteEntryForm } from "./NoteEntryForm"
import { NoteReview } from "./NoteReview"
import { projectClient, ProjectClientError, type PlaybackLocation, type PreviewResult, type RecordingRow, type TranscriptPage, type TranscriptTarget, type VoiceEnrollmentView, type VoiceReviewLocation } from "./project-client"

type DetailView = "summary" | "tasks" | "transcript"

type TranscriptSelection = { source?: PlaybackLocation; target: TranscriptTarget; locatePlayback?: boolean; review?: VoiceReviewLocation }
type TranscriptEditor = { id: string } & (
  { kind: "contact" | "memory" | "note"; contactID: string | undefined } |
  { kind: "text" | "speaker" | "layout" }
)

function voiceEnrollmentNotice({ status, failure_message: reason }: VoiceEnrollmentView) {
  if (status === "needs_consent") return "尚未取得声纹登记授权。"
  if (status === "queued") return "正在自动选段并登记声纹…"
  if (status === "registered") return "已登记声纹。"
  if (status === "cancelled" && !reason) return "声纹登记已取消。"
  return reason ? `声纹未登记。${reason}` : "声纹未登记。"
}

function voiceEnrollmentTime(source: NonNullable<VoiceEnrollmentView["source"]>) {
  const from = formatPlaybackTime(source.start_ms)
  return source.end_ms === undefined ? from : `${from} 至 ${formatPlaybackTime(source.end_ms)}`
}

export function RecordingTranscript({ recordingID, recordingTitle, audioURL, preview, playhead, ready, directoryRevision, source, review, onSeek, onPlay, onPreviewSnippet, onStatus, onOpenVoiceSource, onEvidenceChange, children }: {
  children?: ReactNode
  onPlay?: () => void
  onPreviewSnippet?: (milliseconds: number, durationMS?: number) => void
  recordingID: string
  recordingTitle?: string
  audioURL?: string
  preview?: PreviewResult[]
  playhead: number
  ready: boolean
  directoryRevision: number
  source?: PlaybackLocation
  review?: VoiceReviewLocation
  onSeek(milliseconds: number): void
  onStatus(id: string, status: RecordingRow["status"], title?: string): void
  onOpenVoiceSource(source: PlaybackLocation, review: VoiceReviewLocation): void
  onEvidenceChange(): void
}) {
  const [view, setView] = useState<DetailView>()
  const [selection, setSelection] = useState<TranscriptSelection>()
  const currentSelection = selection?.source === source ? selection : undefined
  const target = currentSelection?.target ?? source ?? 1
  const requestedReview = currentSelection ? currentSelection.review : review
  const playbackLocation = requestedReview ?? (!currentSelection ? source : undefined) ??
    (currentSelection?.locatePlayback && typeof target !== "number" && "start_ms" in target ? target : undefined)
  const search = typeof target !== "number" && "keyword" in target ? target : undefined
  const [searchDraft, setSearchDraft] = useState("")
  const [searchError, setSearchError] = useState("")
  const [attempt, setAttempt] = useState(0)
  const [loaded, setLoaded] = useState<{ target: TranscriptTarget; value: TranscriptPage }>()
  const result = loaded?.target === target ? loaded.value : undefined
  const [error, setError] = useState("")
  const [retryError, setRetryError] = useState("")
  const [retrying, setRetrying] = useState(false)
  const [editing, setEditing] = useState<TranscriptEditor>()
  const [recentlyLabeled, setRecentlyLabeled] = useState<string>()
  const [expandedSample, setExpandedSample] = useState<string>()
  const [memoryNotice, setMemoryNotice] = useState("")
  const [noteRevision, setNoteRevision] = useState(0)
  const [noteNotice, setNoteNotice] = useState("")
  const [selectedQuotes, setSelectedQuotes] = useState<Array<{ id: string; speaker: string; text: string; startMS: number; endMS: number }>>([])
  const [exportingCard, setExportingCard] = useState(false)
  const [exportNotice, setExportNotice] = useState("")
  const complete = loaded?.value.status === "succeeded" && !loaded.value.can_retry
  const activeView = complete ? view ?? "transcript" : "transcript"
  const summaryReady = useCallback((available: boolean) => {
    setView(current => current ?? (available && !source ? "summary" : "transcript"))
  }, [source])
  const playbackSegment = useRef<HTMLLIElement>(null)
  const resolvedPlayback = playbackLocation && result?.resolved_segment_id

  useEffect(() => {
    if (!playbackLocation || !resolvedPlayback) return
    const segment = playbackSegment.current
    segment?.focus({ preventScroll: true })
    segment?.scrollIntoView?.({ block: "center" })
  }, [playbackLocation, resolvedPlayback])

  useEffect(() => {
    const controller = new AbortController()
    let timer: number | undefined
    let delay = 0
    let reading = false
    let refreshPending = false
    let lastStatus: RecordingRow["status"] | undefined

    async function load() {
      if (reading || controller.signal.aborted) return
      reading = true
      refreshPending = false
      try {
        const signal = lastStatus ? AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]) : controller.signal
        const next = await projectClient.recordingTranscript(recordingID, target, signal)
        if (controller.signal.aborted) return
        setError("")
        setLoaded({ target, value: next })
        setEditing((current) => {
          if (!current || !("contactID" in current)) return current
          const segment = next.items.find((item) => item.id === current.id)
          return segment && segment.contact_id === current.contactID ? current : undefined
        })
        if (next.status !== lastStatus) onStatus(recordingID, next.status, next.recording_title)
        lastStatus = next.status
        const analyzing = next.status === "queued" || next.status === "running"
        const hasLiveIdentities = !search && next.items.some((item) => item.contact_id || item.voice_match?.id ||
          item.voice_match?.status === "queued" || (item.voice_enrollment && item.voice_enrollment.status !== "needs_consent"))
        delay = analyzing ? 1000 : hasLiveIdentities ? 3000 : 0
      } catch (cause: unknown) {
        if (controller.signal.aborted) return
        const unavailable = cause instanceof ProjectClientError && [401, 403, 404].includes(cause.status)
        if (delay && !unavailable) {
          setError("暂时无法更新转录，稍后会自动重试。")
          return
        }
        delay = 0
        setEditing(undefined)
        setLoaded(undefined)
        setError(cause instanceof Error ? cause.message : "暂时无法读取转录。")
      } finally {
        reading = false
        if (!document.hidden && !controller.signal.aborted) {
          if (refreshPending) void load()
          else if (delay) timer = window.setTimeout(() => { void load() }, delay)
        }
      }
    }

    function refreshWhenVisible() {
      window.clearTimeout(timer)
      if (document.hidden) return
      if (reading) refreshPending = true
      else void load()
    }

    setError("")
    void load()
    document.addEventListener("visibilitychange", refreshWhenVisible)
    return () => {
      controller.abort()
      window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", refreshWhenVisible)
    }
  }, [recordingID, target, search, attempt, directoryRevision, onStatus])

  useEffect(() => {
    setEditing(undefined)
  }, [target])
  useEffect(() => { if (source) setView("transcript") }, [source])
  useEffect(() => {
    setSearchDraft("")
    setSearchError("")
  }, [source])

  function reload() {
    setEditing(undefined)
    setAttempt((value) => value + 1)
  }

  function evidenceChanged() {
    setEditing(undefined)
    onEvidenceChange()
  }

  function seekSource(startMS: number, segmentID: string, locatePlayback = false) {
    setSelection({ source, target: { recording_id: recordingID, start_ms: startMS, segment_id: segmentID }, locatePlayback })
    onSeek(startMS)
  }

  function seekProbe(location: VoiceReviewLocation) {
    const { recording_id, start_ms, segment_id } = location
    setSelection({ source, target: { recording_id, start_ms, segment_id }, review: location })
    onSeek(start_ms)
  }

  function locatePlayback() {
    setSelection({ source, target: { recording_id: recordingID, start_ms: Math.floor(playhead) }, locatePlayback: true })
  }

  function clearSearch() {
    setSearchDraft("")
    setSearchError("")
    setSelection({ source, target: 1 })
  }

  function submitSearch() {
    const keyword = searchDraft.trim()
    if (!keyword) {
      if (search) clearSearch()
      return
    }
    if (Array.from(keyword).length > 120) {
      setSearchError("关键词最多 120 个字符。")
      return
    }
    setSearchError("")
    if (search?.keyword === keyword && search.page === 1 && result) return
    setSelection({ source, target: { keyword, page: 1 } })
  }

  async function retry() {
    if (!result?.can_retry || retrying) return
    setRetryError("")
    setRetrying(true)
    try {
      await projectClient.retryTranscript(recordingID, result.attempt)
      setLoaded(undefined)
      onStatus(recordingID, "queued")
      setAttempt((value) => value + 1)
    } catch (cause: unknown) {
      setRetryError(cause instanceof Error ? cause.message : "暂时无法继续转录。")
      setAttempt((value) => value + 1)
    } finally {
      setRetrying(false)
    }
  }

  const page = result?.page ?? 1
  const recentlyLabeledSpeaker = result?.items.find((item) => item.id === recentlyLabeled)?.speaker_local_id
  const located = playbackLocation && result?.items.find((item) => item.id === resolvedPlayback)
  // A probe can be several pages past the first turn. Only reopen the
  // suggestion the user inspected, even if the same speaker was rescored.
  const reviewed = requestedReview && result?.items.find((item) => item.id === requestedReview.segment_id &&
    item.voice_match?.id === requestedReview.match_id && item.voice_match.updated_at === requestedReview.match_updated_at)
  const noSpeechHere = playbackLocation && (!located || playbackLocation.start_ms < located.start_ms || playbackLocation.start_ms >= located.end_ms)
  return <section className="recording-transcript" aria-label="录音转录">
    <div className="detail-tabs" role="group" aria-label="录音内容">
      {complete && <>
        <button type="button" aria-pressed={activeView === "summary"} onClick={() => setView("summary")}>录音摘要</button>
        <button type="button" aria-pressed={activeView === "tasks"} onClick={() => setView("tasks")}>待办事项</button>
      </>}
      <button type="button" aria-pressed={activeView === "transcript"} onClick={() => setView("transcript")}>转录</button>
    </div>
    <div className="transcript-body" hidden={activeView !== "transcript"}
      onFocusCapture={() => { if (!view) setView("transcript") }} onPointerDown={() => { if (!view) setView("transcript") }}>
    {children}
    <div className="transcript-heading">
      {!search && loaded?.value.status === "succeeded" && loaded.value.items.length > 0 &&
        <Button type="button" variant="ghost" size="icon" disabled={!ready} title="定位播放位置" aria-label="定位播放位置"
          onClick={locatePlayback}><RecorderIcon name="locate" /></Button>}
    {(search || loaded?.value.status === "succeeded") && <form role="search" aria-label="搜索这条录音的发言"
      className="transcript-search"
      onSubmit={(event) => { event.preventDefault(); submitSearch() }}>
      <Input type="search" aria-label="转录关键词" placeholder="搜索转录内容" value={searchDraft}
        className="min-w-0 flex-1" maxLength={240}
        onChange={(event) => { setSearchDraft(event.target.value); setSearchError("") }} />
      <Button type="submit" size="icon" variant="ghost" title="搜索发言" aria-label="搜索发言" disabled={!searchDraft.trim() && !search}>
        <RecorderIcon name="search" />
      </Button>
      {search && <Button type="button" variant="ghost" onClick={clearSearch}>清除搜索</Button>}
    </form>}
    </div>
    {preview?.length && (result?.status === "queued" || result?.status === "running" || result?.status === "failed") ?
      <CapturePreview blocks={preview} /> : null}
    {result?.preview_unavailable && <p className="muted" role="status">暂时无法核对预览记录，以下为完整转录。</p>}
    {searchError && <p className="capture-feedback" role="alert">{searchError}</p>}
    {memoryNotice && <p className="muted" role="status">{memoryNotice}</p>}
    {noteNotice && <p className="muted" role="status">{noteNotice}</p>}
    {retryError && <p className="capture-feedback" role="alert">{retryError}</p>}
    {result && error && <p className="muted" role="status">{error}</p>}
    {!result && error ? <div className="capture-feedback" role="alert"><span>{error}</span><Button variant="outline" onClick={() => setAttempt((value) => value + 1)}>重新读取</Button></div>
      : !result ? <p role="status">正在读取转录…</p>
      : result.can_retry ? <div className="capture-feedback">
        <p role="status">{result.status === "failed" ? result.failure_message ?? "转录失败，请重试。"
          : "可以从上次保存的转录进度继续。"}</p>
        <Button type="button" variant="outline" disabled={retrying} onClick={() => { void retry() }}>
          {retrying ? "正在提交…" : "继续转录"}
        </Button>
      </div>
      : result.status === "queued" ? <p role="status">等待语音分析…</p>
      : result.status === "running" ? <p role="status">正在分析录音…</p>
      : result.status === "failed" ? <p role="status">{result.failure_message ?? "语音分析失败，录音仍可回放。"}</p>
      : search ? <>
        {result.items.length ? <ol className="transcript-segments" aria-label="匹配发言">{result.items.map((segment) => {
          const time = formatPlaybackTime(segment.start_ms)
          return <li key={segment.id}>
            <Button type="button" variant="ghost" size="sm" disabled={!ready} aria-label={`回听匹配发言 ${time}`}
              onClick={() => { setSearchDraft(""); seekSource(segment.start_ms, segment.id, true); onPlay?.() }}>{time}</Button>
            <div><strong>{segment.contact_name || speakerLabel(segment.speaker_local_id)}</strong><p>{segment.text}</p></div>
          </li>
        })}</ol> : <p role="status">没有匹配的发言。</p>}
        {(page > 1 || result.has_next) && <nav className="archive-pages" aria-label="匹配发言分页">
          <Button variant="outline" disabled={page === 1}
            onClick={() => setSelection({ source, target: { ...search, page: page - 1 } })}>上一页</Button>
          <span>第 {page} 页</span>
          <Button variant="outline" disabled={!result.has_next}
            onClick={() => setSelection({ source, target: { ...search, page: page + 1 } })}>下一页</Button>
        </nav>}
      </>
      : <>
        {noSpeechHere && <p role="status">{located ? "播放位置没有发言，已定位到前一段。" : "播放位置没有发言。"}</p>}
        {result.items.length > 0 ? <ol className="transcript-segments">{result.items.map((segment, index) => {
          const playing = ready && playhead >= segment.start_ms && playhead < segment.end_ms
          const label = segment.speaker_local_id
          const speaker = speakerLabel(label)
          const firstForSpeaker = label !== undefined && result.items.findIndex((item) => item.speaker_local_id === label) === index
          const showMatch = reviewed && reviewed.speaker_local_id === label ? reviewed.id === segment.id : firstForSpeaker
          const match = segment.voice_match
          const matchVersion = match?.id ? { match_id: match.id, match_updated_at: match.updated_at } : undefined
          const enrollment = segment.voice_enrollment
          const enrollmentSource = enrollment?.source
          const registeredSample = enrollment?.status === "registered" ? enrollmentSource?.enrollment_id : undefined
          const sourceOnPage = enrollmentSource && result.items.some((item) => item.id === enrollmentSource.segment_id && item.speaker_local_id === label)
          const showEnrollment = label && label === recentlyLabeledSpeaker ? segment.id === recentlyLabeled
            : sourceOnPage ? segment.id === enrollmentSource.segment_id : firstForSpeaker
          const canLabel = result.can_label
          const memorySource = result.can_save_memory && segment.contact_status === "active" && segment.contact_id && segment.text_sha256 ? {
            recording_id: recordingID, segment_id: segment.id, contact_id: segment.contact_id,
            expected_source_sha256: segment.text_sha256, expected_assignment_revision: segment.assignment_revision,
          } : undefined
          const noteSource = result.can_draft_note && segment.text_sha256 ? {
            segment_id: segment.id, expected_text_sha256: segment.text_sha256,
            expected_speaker: segment.speaker_local_id, expected_contact_id: segment.contact_id,
          } : undefined
          const editingKind = editing?.id === segment.id ? editing.kind : undefined
          const time = formatDuration(segment.start_ms, true)
          const next = result.items[index + 1]
          const canAdjustLayout = result.can_edit_layout && segment.layout_sha256 && (segment.end_ms - segment.start_ms >= 2 || next || result.has_next)
          const canEdit = (result.can_edit_text && segment.text_sha256) || result.can_reassign_speaker || canAdjustLayout
          const hasActions = canEdit || memorySource || noteSource
          const showVoiceMatch = showMatch && !segment.contact_name && !editingKind
          const hasMatchDetail = match?.id || match?.status === "queued" || match?.status === "failed"
          const displayTime = [result.items[index - 1], next].some(other => other && formatDuration(other.start_ms, true) === time)
            ? formatPlaybackTime(segment.start_ms) : formatDuration(segment.start_ms)
          const nextPage = !next && result.has_next ? page + 1 : undefined
          const resolvedSource = segment.id === result.resolved_segment_id
          return <li key={segment.id} aria-current={resolvedSource ? "location" : undefined}
            ref={segment.id === resolvedPlayback ? playbackSegment : undefined} tabIndex={segment.id === resolvedPlayback ? -1 : undefined}
            data-current={playing ? "true" : undefined} data-source={resolvedSource ? "true" : undefined}>
            <div>
              <div className="transcript-speaker">
                <span className="speaker-dot" data-speaker={Number(label) % 5 || 0} />
                {canLabel && editingKind !== "contact" ? <button type="button" className="speaker-name"
                  title={segment.contact_name ? "更正标注" : "标注说话人"}
                  onClick={() => { setEditing({ id: segment.id, kind: "contact", contactID: segment.contact_id }) }}
                  aria-label={`标注${speaker}${firstForSpeaker ? "" : " " + formatPlaybackTime(segment.start_ms)}`}>
                  <strong>{segment.contact_name || speaker}</strong><RecorderIcon name="down" size={14} />
                </button> : <strong>{segment.contact_name || speaker}</strong>}
                {segment.contact_status === "archived" && <span className="muted">联系人已停用</span>}
                <button type="button" className="speech-time" disabled={!ready} onClick={() => onSeek(segment.start_ms)}
                  aria-label={`跳转到 ${time}`} title={formatPlaybackTime(segment.start_ms)}>{displayTime}</button>
                {hasActions && !editingKind && <DropdownMenu modal={false}>
                  <DropdownMenuTrigger asChild>
                    <button type="button" className="speech-more" aria-label={`更多操作 ${time}`} title="更多">
                      <RecorderIcon name="more" />
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" sideOffset={5} collisionPadding={12} className="speech-actions" aria-label="发言操作">
                    {result.can_edit_text && segment.text_sha256 && <DropdownMenuItem aria-label={`修正文案 ${time}`}
                      onSelect={() => setEditing({ id: segment.id, kind: "text" })}><PencilLine />修正文案</DropdownMenuItem>}
                    {result.can_reassign_speaker && <DropdownMenuItem aria-label={`调整说话人 ${time}`}
                      onSelect={() => setEditing({ id: segment.id, kind: "speaker" })}><UserRoundPen />调整说话人</DropdownMenuItem>}
                    {canAdjustLayout && <DropdownMenuItem aria-label={`分段调整 ${time}`}
                      onSelect={() => setEditing({ id: segment.id, kind: "layout" })}><Scissors />分段调整</DropdownMenuItem>}
                    {canEdit && <DropdownMenuSeparator />}
                    {noteSource && <DropdownMenuItem aria-label={`添加笔记草稿 ${time}`}
                      onSelect={() => { setNoteNotice(""); setEditing({ id: segment.id, kind: "note", contactID: segment.contact_id }) }}>
                      <FilePlus2 />添加笔记草稿
                    </DropdownMenuItem>}
                    {memorySource && <DropdownMenuItem aria-label={`添加记忆 ${time}`}
                      onSelect={() => { setMemoryNotice(""); setEditing({ id: segment.id, kind: "memory", contactID: segment.contact_id }) }}>
                      <BookmarkPlus />添加记忆
                    </DropdownMenuItem>}
                    <DropdownMenuItem onSelect={() => {
                      setSelectedQuotes((prev) =>
                        prev.some((q) => q.id === segment.id)
                          ? prev.filter((q) => q.id !== segment.id)
                          : [...prev.slice(-2), {
                            id: segment.id,
                            speaker: segment.contact_name || speaker,
                            text: segment.text,
                            startMS: segment.start_ms,
                            endMS: segment.end_ms,
                          }],
                      )
                    }}>
                      <Share2 />{selectedQuotes.some((q) => q.id === segment.id) ? "移出分享卡" : "加入分享卡"}
                    </DropdownMenuItem>
                    {showVoiceMatch && match && !hasMatchDetail && match.status !== "skipped" && <>
                      <DropdownMenuSeparator />
                      <div className="speech-voice-hint">{match.failure_message ?? "未匹配到声纹，可手动标注说话人。"}</div>
                    </>}
                  </DropdownMenuContent>
                </DropdownMenu>}
              </div>
              <button className="speech-text" type="button" disabled={!ready} title="回听这句发言"
                onClick={() => { onSeek(segment.start_ms); onPlay?.() }}>{segment.text}</button>
              {showEnrollment && enrollment && <>
                <p className="muted" role="status">{voiceEnrollmentNotice(enrollment)}</p>
                {enrollmentSource && <>
                  <p className="muted">{enrollment.status === "registered" ? "样本来源" : "标注位置"} · {voiceEnrollmentTime(enrollmentSource)}</p>
                  {enrollmentSource.occasion_title && <p className="muted transcript-voice-title" title={enrollmentSource.occasion_title}>标签 · {enrollmentSource.occasion_title}</p>}
                  {enrollmentSource.occasion_location && <p className="muted transcript-voice-title" title={enrollmentSource.occasion_location}>地点 · {enrollmentSource.occasion_location}</p>}
                  <div className="capture-actions">
                    <Button type="button" size="sm" variant="ghost" disabled={!ready}
                      onClick={() => seekSource(enrollmentSource.start_ms, enrollmentSource.segment_id, true)}>
                      {enrollment.status === "registered" ? "定位声纹来源" : "定位标注发言"}
                    </Button>
                    {registeredSample && <Button type="button" size="sm" variant="ghost" aria-expanded={expandedSample === registeredSample}
                      onClick={() => setExpandedSample((current) => current === registeredSample ? undefined : registeredSample)}>
                      同场已确认发言人
                    </Button>}
                  </div>
                  {registeredSample && expandedSample === registeredSample && <VoiceprintSourceSpeakers
                    key={registeredSample} recording={recordingID} enrollment={registeredSample} revision={directoryRevision} />}
                </>}
              </>}
              {segment.model_text !== undefined && <p className="transcript-original"><strong>{segment.derived ? "调整时文案" : "模型原文"}</strong> {segment.model_text}</p>}
              {segment.speaker_changed && <p className="transcript-original">{segment.derived ? "调整时标记为" : "模型标记为"}{speakerLabel(segment.model_speaker_local_id)}</p>}
              {segment.preview?.length ? <PreviewChanges changes={segment.preview} speaker={segment.contact_name || speaker}
                original={segment.speaker_changed ? speakerLabel(segment.model_speaker_local_id) : speaker}
                derived={segment.derived} ready={ready} seek={onSeek} /> : null}
              {segment.derived && <TranscriptOrigins recording={recordingID} segment={segment.id} ready={ready} seek={onSeek} />}
              {result.can_edit_text && editingKind === "text" && <TranscriptTextForm recording={recordingID} segment={segment}
                close={() => setEditing(undefined)} saved={evidenceChanged} reload={reload} />}
              {result.can_reassign_speaker && editingKind === "speaker" && <TranscriptSpeakerForm recording={recordingID} segment={segment}
                close={() => setEditing(undefined)} saved={evidenceChanged} reload={reload} />}
              {result.can_edit_layout && editingKind === "layout" && <TranscriptLayoutForm recording={recordingID} segment={segment}
                next={next} nextPage={nextPage} playhead={playhead} close={() => setEditing(undefined)}
                saved={evidenceChanged} reload={reload} />}
              {showVoiceMatch && hasMatchDetail && <VoiceMatchSuggestion
                key={`${match?.id}:${match?.updated_at}`}
                recording={recordingID} segment={segment} canConfirm={canLabel} changed={onEvidenceChange}
                revision={directoryRevision} initiallyOpen={reviewed?.id === segment.id}
                seekProbe={ready && matchVersion ? (startMS, id) => seekProbe({
                  ...matchVersion, recording_id: recordingID, start_ms: startMS, segment_id: id,
                }) : undefined}
                openSource={(location) => {
                  if (matchVersion) onOpenVoiceSource(location, {
                    ...matchVersion, recording_id: recordingID, start_ms: segment.start_ms, segment_id: segment.id,
                  })
                }} />}
              {canLabel && editingKind === "contact" && <SpeakerLabelForm recording={recordingID} segment={segment} revision={directoryRevision}
                onPreview={ready ? () => {
                  if (onPreviewSnippet) onPreviewSnippet(segment.start_ms, Math.min(3000, Math.max(1500, segment.end_ms - segment.start_ms)))
                  else { onSeek(segment.start_ms); onPlay?.() }
                } : undefined}
                close={() => setEditing(undefined)} reload={reload} saved={() => { setRecentlyLabeled(segment.id); evidenceChanged() }} />}
              {memorySource && editingKind === "memory" && <PersonMemoryForm title={`为 ${segment.contact_name} 添加记忆`}
                submit={(content, key) => projectClient.createPersonMemory({ ...memorySource, content, confirmed: true }, key)}
                saved={() => { setMemoryNotice("已保存，可在联系人详情查看。"); evidenceChanged() }}
                close={() => setEditing(undefined)} />}
              {noteSource && editingKind === "note" && <NoteEntryForm recording={recordingID} revision={directoryRevision}
                submit={(kind, fields, key) => projectClient.draftNoteEntry(recordingID, { ...noteSource, ...fields, kind }, key)}
                saved={() => {
                  setEditing(undefined)
                  setNoteNotice("草稿已保存，可在录音摘要或待办事项中确认。")
                  setNoteRevision((revision) => revision + 1)
                }}
                close={() => setEditing(undefined)} />}
            </div>
          </li>
        })}</ol> : <p>这一页没有转录片段。</p>}
        {selectedQuotes.length > 0 && (
          <div className="quote-export-bar" role="region" aria-label="原声分享卡导出">
            <div className="grid gap-1">
              <span className="text-xs font-semibold text-foreground">
                已选 {selectedQuotes.length} 句（精确原声共 {(totalAudioRangesMS(selectedQuotes) / 1000).toFixed(1)} 秒 · 仅导出所选片段）
              </span>
              <span className="text-[11px] text-amber-800">
                提示：导出文本/图片默认执行规则脱敏；音频导出保留原始人声，文字脱敏不会处理声音特征。
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={exportingCard}
                onClick={async () => {
                  setExportingCard(true)
                  setExportNotice("")
                  try {
                    await copyQuoteTextToClipboard(recordingTitle || "录音原声摘录", selectedQuotes as QuoteSnippet[], { enabled: true })
                    setExportNotice("已复制脱敏摘录文本")
                  } catch (cause) {
                    setExportNotice(cause instanceof Error ? cause.message : "复制失败，请重试")
                  } finally {
                    setExportingCard(false)
                  }
                }}
              >
                复制脱敏文本
              </Button>
              <Button
                type="button"
                size="sm"
                variant="default"
                disabled={exportingCard}
                onClick={async () => {
                  setExportingCard(true)
                  setExportNotice("")
                  try {
                    await exportQuoteCardPNG(recordingTitle || "录音原声卡片", selectedQuotes as QuoteSnippet[], { enabled: true })
                    setExportNotice("已导出脱敏文字卡片 PNG")
                  } catch (cause) {
                    setExportNotice(cause instanceof Error ? cause.message : "导出卡片失败，请重试")
                  } finally {
                    setExportingCard(false)
                  }
                }}
              >
                导出脱敏卡片 (PNG)
              </Button>
              {audioURL && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={exportingCard}
                  onClick={async () => {
                    setExportingCard(true)
                    setExportNotice("")
                    try {
                      const res = await exportAudioSegmentsWAV(
                        audioURL,
                        selectedQuotes.map((q) => ({ startMS: q.startMS, endMS: q.endMS })),
                        recordingTitle || "praxis-clip",
                        { enabled: true },
                      )
                      setExportNotice(`已精确导出 ${res.segmentCount} 段原声 WAV（共 ${(res.totalMS / 1000).toFixed(1)} 秒，原声未变声）`)
                    } catch (cause) {
                      setExportNotice(cause instanceof Error ? cause.message : "导出音频失败，请重试")
                    } finally {
                      setExportingCard(false)
                    }
                  }}
                >
                  精确导出原声 (WAV)
                </Button>
              )}
              <Button type="button" size="sm" variant="ghost" onClick={() => { setSelectedQuotes([]); setExportNotice("") }}>清空</Button>
              {exportNotice && <span className="muted text-xs" role="status">{exportNotice}</span>}
            </div>
          </div>
        )}
        {(page > 1 || result.has_next) && <nav className="archive-pages" aria-label="转录分页">
          <Button variant="outline" disabled={page === 1} onClick={() => setSelection({ source, target: page - 1 })}>上一页</Button>
          <span>第 {page} 页</span>
          <Button variant="outline" disabled={!result.has_next} onClick={() => setSelection({ source, target: page + 1 })}>下一页</Button>
        </nav>}
      </>}
    </div>
    {complete && <div className="note-body" hidden={activeView === "transcript"}>
      <NoteReview recording={recordingID} revision={directoryRevision + noteRevision} ready={ready}
        tasks={activeView === "tasks"} key={activeView === "tasks" ? "tasks" : "summary"} onSummaryReady={summaryReady}
        seek={(ms, segment) => { setView("transcript"); seekSource(ms, segment, true); onPlay?.() }}
        changed={() => setNoteRevision(revision => revision + 1)} />
    </div>}
  </section>
}
