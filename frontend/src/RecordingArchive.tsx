import { useCallback, useEffect, useEffectEvent, useRef, useState, type Ref } from "react"
import { CalendarDays, Clock3, HardDrive, Mic, Plus, Tag, Upload } from "lucide-react"

import { Button } from "@/components/ui/button"
import { RecorderIcon } from "@/components/ui/recorder-icon"
import { RecordingList } from "./RecordingList"
import { PlaybackBar } from "./PlaybackBar"
import { usePlaybackAvailability } from "@/lib/playback-availability"
import { saveRecordingHighlights } from "@/lib/recording-highlights"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import { projectClient, ProjectClientError, type Occasion, type RecordingPage, type RecordingRow, type PreviewResult, type PlaybackLocation, type VoiceReviewLocation } from "./project-client"
import { RecordingOverlapReview } from "./RecordingOverlapReview"
import { RecordingCapture, type RecordingCaptureControls } from "./RecordingCapture"
import { RecordingTranscript } from "./RecordingTranscript"
import { RecordingGaps } from "./RecordingGaps"
import { RecordingOccasion, useRecordingTag } from "./RecordingOccasion"
import { RecordingOccasionRanges } from "./RecordingOccasionRanges"
import { OccasionWorkspace, type DirectoryView } from "./OccasionWorkspace"
import { VoiceprintLibrary } from "./VoiceprintLibrary"
import { RecordingDeletion } from "./RecordingDeletion"
import { DirectoryPagination, DirectoryPicker, loadOccasions, titleOf, useDirectoryPage } from "./DirectoryPicker"

const streamAfterMS = 5 * 60 * 1000
const loadPendingDeletions = (page: number, _search: string, signal: AbortSignal) =>
  projectClient.pendingRecordingDeletions(page, signal)

type PlaybackPosition = { id: string; milliseconds: number }

export type ClipPlaybackTarget = {
  recordingID: string
  startMS?: number
  segmentID?: string
  nonce?: number
}

export function RecordingArchive({ tenant, user, canDelete, captureRef, captureStatusTarget, directoryViews, showVoiceprints, section, clipImportRevision, clipPlayback }: {
  tenant: string; user: string; canDelete: boolean; captureRef: Ref<RecordingCaptureControls>; captureStatusTarget: HTMLDivElement | null
  directoryViews: DirectoryView[]; showVoiceprints: boolean; section: "overview" | DirectoryView | "voiceprints" | "devices"
  clipImportRevision?: number; clipPlayback?: ClipPlaybackTarget
}) {
  const [lastDirectory, setLastDirectory] = useState(directoryViews[0])
  const view = directoryViews.find(id => id === section)
  useEffect(() => {
    if (view) setLastDirectory(view)
  }, [view])
  const [page, setPage] = useState(1)
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<RecordingPage>()
  const [loading, setLoading] = useState(true)
  const [message, setMessage] = useState("")
  const [detailOpen, setDetailOpen] = useState(false)
  const [information, setInformation] = useState(false)
  const [playNotice, setPlayNotice] = useState("")
  const library = useRef<HTMLElement>(null)
  const [selected, setSelected] = useState<RecordingRow>()
  const [preview, setPreview] = useState<{ id: string; blocks: PreviewResult[] }>()
  const [audio, setAudio] = useState<{ id: string; url: string }>()
  const [playError, setPlayError] = useState("")
  const [playAttempt, setPlayAttempt] = useState(0)
  const [savedMessage, setSavedMessage] = useState("")
  const [directoryRevision, setDirectoryRevision] = useState(0)
  const refreshDirectory = useCallback(() => { setDirectoryRevision((value) => value + 1) }, [])
  const [filter, setFilter] = useState<Occasion>()
  const tags = useDirectoryPage(loadOccasions, 1, "", directoryRevision)
  const recordingTags = tags.value?.items ?? []
  const selectedTag = useRecordingTag(selected?.occasion_id, recordingTags, directoryRevision)
  const visibleTags = filter && !recordingTags.some(tag => tag.id === filter.id) ? [filter, ...recordingTags] : recordingTags
  const [addingTag, setAddingTag] = useState(false)
  const [newTagTitle, setNewTagTitle] = useState("")
  const [tagSaving, setTagSaving] = useState(false)
  const [tagError, setTagError] = useState("")
  const [speechError, setSpeechError] = useState("")
  const [voiceReview, setVoiceReview] = useState<VoiceReviewLocation>()
  const [transcriptSource, setTranscriptSource] = useState<PlaybackLocation>()
  const [deletionPage, setDeletionPage] = useState(1)
  const [deletionRevision, setDeletionRevision] = useState(0)
  const deletionQueue = useDirectoryPage(loadPendingDeletions, deletionPage, "", deletionRevision, canDelete && section === "overview", { refreshOnForeground: true })
  const pendingDeletions = deletionQueue.value?.page === deletionPage ? deletionQueue.value : undefined
  const refreshDeletions = useCallback(() => { setDeletionRevision((value) => value + 1) }, [])
  const player = useRef<HTMLAudioElement>(null)
  const playback = useRef<HTMLElement>(null)
  const evidenceRequest = useRef<AbortController>(null)
  const pendingSeek = useRef<PlaybackPosition>(null)
  const lastPosition = useRef<PlaybackPosition>(null)
  const [playhead, setPlayhead] = useState(0)
  const updateStatus = useCallback((id: string, status: RecordingRow["status"], title?: string) => {
    if (status === "succeeded" || status === "deleting") setPreview(current => current?.id === id ? undefined : current)
    function update(row: RecordingRow) {
      if (row.id !== id || row.status === "deleting") return row
      const nextTitle = title || row.title
      return row.status === status && row.title === nextTitle ? row : { ...row, status, title: nextTitle }
    }
    setSelected(current => current && update(current))
    setResult(prior => prior && { ...prior, items: prior.items.map(update) })
  }, [])
  const requestDeletion = useCallback((id: string) => {
    updateStatus(id, "deleting")
    setAudio((current) => current?.id === id ? undefined : current)
    refreshDeletions()
    refreshDirectory()
  }, [refreshDeletions, refreshDirectory, updateStatus])
  const closeRecording = useCallback((id: string) => {
    setSelected((current) => current?.id === id ? undefined : current)
    setAudio((current) => current?.id === id ? undefined : current)
    setAttempt((value) => value + 1)
    refreshDirectory()
  }, [refreshDirectory])
  const finishDeletion = useCallback((id: string) => {
    saveRecordingHighlights(id, [])
    refreshDeletions()
    closeRecording(id)
    setSavedMessage("录音及关联数据已永久删除。")
  }, [closeRecording, refreshDeletions])

  useEffect(() => {
    if (canDelete && deletionPage > 1 && pendingDeletions?.items.length === 0) {
      setDeletionPage(deletionPage - 1)
    }
  }, [canDelete, deletionPage, pendingDeletions])

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setMessage("")
    void projectClient.recordings(page, controller.signal, filter?.id)
      .then((value) => { if (!controller.signal.aborted) setResult(value) })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        setMessage(error instanceof ProjectClientError && error.status === 403 ? "当前账号无法查看录音。" : "暂时无法读取录音列表。")
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [page, attempt, filter?.id, clipImportRevision])

  const selectedID = selected?.id
  // The open recording gets its title from transcript polling. Keep other
  // pending rows current even when the user starts listening to another one.
  useEffect(() => {
    if (loading || message || !result?.items.some(row =>
      row.id !== selectedID && (row.status === "queued" || row.status === "running"))) return
    const controller = new AbortController()
    let timer = window.setTimeout(refresh, 3000)
    async function refresh() {
      try {
        const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
        const value = await projectClient.recordings(page, signal, filter?.id)
        if (!controller.signal.aborted) setResult(value)
      } catch (error) {
        if (controller.signal.aborted || (error instanceof ProjectClientError && [401, 403, 404].includes(error.status))) return
        timer = window.setTimeout(refresh, 10000)
      }
    }
    return () => {
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [result, selectedID, page, filter?.id, loading, message])

  const detachedDeletions = pendingDeletions?.items.filter((id) => id !== selectedID) ?? []
  const showingDetail = !!selected && detailOpen
  const selectedDuration = selected?.duration_ms ?? 0
  const selectedDeleting = selected?.status === "deleting"
  const unavailable = usePlaybackAvailability("recording", selectedDeleting ? undefined : selectedID)
  const playbackBlocked = selectedDeleting || Boolean(unavailable)
  useEffect(() => {
    if (!selectedID || !unavailable) return
    const id = selectedID
    if (unavailable === "deleting") {
      requestDeletion(id)
      return
    }

    const controller = new AbortController()
    function closeUnavailable() {
      closeRecording(id)
      setSavedMessage("这条录音已不可回放。")
    }
    if (unavailable === "missing" && canDelete) {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
      void projectClient.recordingDeletion(id, signal).then((receipt) => {
        if (controller.signal.aborted) return
        if (receipt.status === "complete") finishDeletion(id)
        else requestDeletion(id)
      }).catch(() => {
        if (!controller.signal.aborted) closeUnavailable()
      })
    } else {
      closeUnavailable()
    }
    return () => controller.abort()
  }, [selectedID, unavailable, canDelete, closeRecording, finishDeletion, requestDeletion])

  useEffect(() => () => { evidenceRequest.current?.abort() }, [])
  useEffect(() => {
    if (section !== "overview") {
      if (player.current && !player.current.paused) player.current.pause()
    } else if (showingDetail) {
      playback.current?.focus({ preventScroll: true })
      playback.current?.scrollIntoView?.({ block: "nearest" })
    }
  }, [selectedID, section, showingDetail])
  useEffect(() => {
    if (!selectedID || playbackBlocked) return
    const controller = new AbortController()
    let objectURL: string | undefined
    setPlayError("")
    const source = async () => {
      if (selectedDuration >= streamAfterMS) return projectClient.recordingPlayback(selectedID, controller.signal)
      const blob = await projectClient.recordingAudio(selectedID, controller.signal)
      controller.signal.throwIfAborted()
      objectURL = URL.createObjectURL(blob)
      return objectURL
    }
    void source()
      .then((url) => { if (!controller.signal.aborted) setAudio({ id: selectedID, url }) })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setPlayError(cause instanceof Error ? cause.message : "暂时无法播放音频。")
      })
    return () => {
      controller.abort()
      if (objectURL) URL.revokeObjectURL(objectURL)
    }
  }, [selectedID, selectedDuration, playAttempt, playbackBlocked])

  function onSaved(item: RecordingRow, blocks?: PreviewResult[]) {
    if (page === 1 && (!filter || item.occasion_id === filter.id)) setResult((prior) => {
      if (!prior) return { items: [item], page: 1, total: 1, has_next: false }
      const exists = prior.items.some((entry) => entry.id === item.id)
      return { ...prior, items: [item, ...prior.items.filter((entry) => entry.id !== item.id)].slice(0, 20), total: prior.total + (exists ? 0 : 1), has_next: prior.has_next || (!exists && prior.total >= 20) }
    })
    setSavedMessage("")
    if (page !== 1 || (filter && item.occasion_id !== filter.id)) {
      setFilter(undefined)
      setPage(1)
    }
    openRecording(item)
    setPreview(blocks?.length ? { id: item.id, blocks } : undefined)
  }

  function openRecording(item: RecordingRow, source?: PlaybackLocation, review?: VoiceReviewLocation) {
    evidenceRequest.current?.abort()
    setSpeechError("")
    setSavedMessage("")
    setPlayNotice("")
    setDetailOpen(true)
    setInformation(false)
    setVoiceReview(review)
    setTranscriptSource(source && { ...source })
    if (source) pendingSeek.current = { id: item.id, milliseconds: source.start_ms }
    else if (selectedID !== item.id) pendingSeek.current = null
    if (selectedID === item.id) {
      if (source) {
        playback.current?.scrollIntoView?.({ block: "start" })
        restorePlaybackPosition()
      }
      return
    }
    setAudio(undefined)
    lastPosition.current = { id: item.id, milliseconds: 0 }
    setPlayhead(0)
    setPlayError("")
    setPreview(undefined)
    setSelected(item)
  }

  async function openSpeech(speech: PlaybackLocation, review?: VoiceReviewLocation) {
    evidenceRequest.current?.abort()
    if (window.location.hash !== "#overview") window.location.hash = "overview"
    const controller = new AbortController()
    evidenceRequest.current = controller
    setSpeechError("")
    try {
      const item = await projectClient.recording(speech.recording_id, controller.signal)
      if (!controller.signal.aborted) openRecording(item, speech, review)
    } catch (cause: unknown) {
      if (!controller.signal.aborted) setSpeechError(cause instanceof Error ? cause.message : "暂时无法打开来源录音。")
    }
  }

  const openClipPlayback = useEffectEvent((target: ClipPlaybackTarget) => {
    void openSpeech({
      recording_id: target.recordingID,
      start_ms: typeof target.startMS === "number" && Number.isFinite(target.startMS) ? Math.max(0, target.startMS) : 0,
      segment_id: target.segmentID,
    })
  })
  useEffect(() => {
    if (clipPlayback) openClipPlayback(clipPlayback)
  }, [clipPlayback])

  function restorePlaybackPosition() {
    const pending = pendingSeek.current
    if (pending && pending.id === selectedID) seek(pending.milliseconds)
  }

  function recordPlayhead(milliseconds: number) {
    if (!selectedID || !Number.isFinite(milliseconds) || milliseconds < 0 || lastPosition.current?.id !== selectedID) return
    lastPosition.current = { id: selectedID, milliseconds }
    setPlayhead(milliseconds)
  }

  function seek(milliseconds: number) {
    if (!selectedID || !Number.isFinite(milliseconds) || milliseconds < 0) return
    const position = Math.min(milliseconds, selectedDuration)
    const element = player.current
    if (element && !element.error) {
      pendingSeek.current = element.readyState > 0 ? null : { id: selectedID, milliseconds: position }
      element.currentTime = position / 1000
    } else {
      pendingSeek.current = { id: selectedID, milliseconds: position }
    }
    recordPlayhead(position)
  }

  function play() {
    const audio = player.current
    if (!audio) return
    setPlayNotice("")
    void audio.play().catch((error) => {
      if (player.current === audio && error.name !== "AbortError") setPlayNotice("播放未开始，请点播放按钮重试。")
    })
  }

  function returnToList() {
    if (player.current && !player.current.paused) player.current.pause()
    setDetailOpen(false)
    requestAnimationFrame(() => {
      const element = library.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]') ?? library.current
      element?.focus({ preventScroll: true })
      element?.scrollIntoView?.({ block: "nearest" })
    })
  }

  function playbackFailed(element: HTMLAudioElement) {
    if (!selectedID || player.current !== element) return
    if (pendingSeek.current?.id !== selectedID) {
      if (element.currentTime > 0) recordPlayhead(element.currentTime * 1000)
      pendingSeek.current = lastPosition.current
    }
    setAudio(undefined)
    setPlayError("暂时无法播放音频。")
  }
  function showRecordings(occasion?: Occasion) {
    returnToList()
    setPage(1)
    setFilter(occasion)
    window.location.hash = "overview"
    requestAnimationFrame(() => document.getElementById("recording-list")?.scrollIntoView?.({ block: "start" }))
  }

  function assignOccasion(id: string, occasion: string) {
    setSelected((item) => item?.id === id ? { ...item, occasion_id: occasion || undefined } : item)
    setAttempt((value) => value + 1)
    refreshDirectory()
  }

  const returnToReview = voiceReview && voiceReview.recording_id !== selectedID ? voiceReview : undefined
  const resumedReview = voiceReview?.recording_id === selectedID ? voiceReview : undefined

  const previewTimer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(previewTimer.current), [])

  function previewSnippet(milliseconds: number, durationMS = 3000) {
    window.clearTimeout(previewTimer.current)
    seek(milliseconds)
    play()
    previewTimer.current = window.setTimeout(() => {
      player.current?.pause()
    }, durationMS)
  }

  async function createRecordingTag() {
    const title = newTagTitle.trim()
    if (!title || tagSaving) return
    setTagSaving(true)
    setTagError("")
    try {
      const scenes = await projectClient.directory("scenes", 1, "")
      let sceneID = scenes.items?.[0]?.id
      if (!sceneID) {
        const created = await projectClient.saveDirectory("scenes", undefined, { name: "录音分类" }, crypto.randomUUID())
        sceneID = created.id
      }
      await projectClient.saveOccasion(undefined, { title, scene_id: sceneID, starts_at: Date.now() }, crypto.randomUUID())
      setNewTagTitle("")
      setAddingTag(false)
      refreshDirectory()
    } catch {
      setTagError("新建标签失败，请重试。")
    } finally {
      setTagSaving(false)
    }
  }

  return <div className="recording-workspace">
    <RecordingCapture total={result?.total} tenant={tenant} user={user} onSaved={onSaved}
      onOpenSaved={(item) => { setSavedMessage(""); openRecording(item) }} ref={captureRef} statusTarget={captureStatusTarget} />
    {savedMessage && <p className="recording-notice" role="status">{savedMessage}</p>}
    {speechError && <p className="capture-feedback" role="alert">{speechError}</p>}
    <div className="recording-tag-filters" role="group" aria-label="按录音标签筛选">
      <button type="button" aria-pressed={!filter} onClick={() => showRecordings()}>全部录音</button>
      {visibleTags.map(tag => (
        <button key={tag.id} type="button" title={tag.title} aria-pressed={filter?.id === tag.id}
          onClick={() => showRecordings(filter?.id === tag.id ? undefined : tag)}>
          <Tag size={13} aria-hidden="true" /><span>{tag.title}</span>
        </button>
      ))}
      {tags.value?.has_next && <DirectoryPicker label="更多标签" load={loadOccasions} labelFor={titleOf}
        revision={directoryRevision} pick={showRecordings} />}
      {tags.error && <button type="button" onClick={tags.reload}>重新加载标签</button>}
      {addingTag ? (
        <form
          className="inline-flex flex-wrap items-center gap-1.5"
          onSubmit={(e) => { e.preventDefault(); void createRecordingTag() }}
        >
          <input
            type="text"
            autoFocus
            value={newTagTitle}
            onChange={(e) => setNewTagTitle(e.target.value)}
            placeholder="如：客户沟通、周会"
            className="h-7 w-36 rounded-full border border-primary/40 bg-card px-2.5 text-xs text-foreground focus:outline-none"
          />
          <Button type="submit" size="sm" className="h-7 rounded-full px-2.5 text-xs" disabled={tagSaving || !newTagTitle.trim()}>
            {tagSaving ? "保存中" : "确定"}
          </Button>
          <button
            type="button"
            onClick={() => { setAddingTag(false); setNewTagTitle(""); setTagError("") }}
            className="text-xs text-muted-foreground hover:text-foreground"
          >
            取消
          </button>
        </form>
      ) : (
        <button
          type="button"
          onClick={() => setAddingTag(true)}
          className="recording-tag-create"
        >
          <Plus size={14} />新建标签
        </button>
      )}
      {tagError && <span className="text-xs text-destructive">{tagError}</span>}
    </div>
    <div className="recording-browser" data-detail={showingDetail}>
    <section id="recording-list" ref={library} tabIndex={-1} className="recording-list" aria-labelledby="recording-list-title">
    {loading && <p className="archive-empty" role="status">正在读取录音…</p>}
    {message && <div className="archive-empty" role="alert"><p>{message}</p><Button type="button" variant="outline" onClick={() => setAttempt((value) => value + 1)}>重新读取</Button></div>}
    {!loading && !message && result && <RecordingList key={result.page} data={result}
      selected={selectedID} open={row => openRecording(row)} />}
    {(page > 1 || result?.has_next) && <nav className="archive-pages" aria-label="录音列表分页">
      <Button type="button" variant="outline" disabled={loading || page === 1} onClick={() => setPage((value) => Math.max(1, value - 1))}>上一页</Button>
      <span>第 {page} 页</span>
      <Button type="button" variant="outline" disabled={loading || result?.page !== page || !result.has_next} onClick={() => setPage((value) => value + 1)}>下一页</Button>
    </nav>}
    {canDelete && (deletionPage > 1 || deletionQueue.error || pendingDeletions?.has_next || detachedDeletions.length > 0) &&
      <section className="recording-archive min-w-0" aria-labelledby="recording-deletion-list-title">
        <div className="archive-heading flex-wrap">
          <h2 id="recording-deletion-list-title">录音清理进度</h2>
          <DirectoryPagination page={deletionPage} hasNext={pendingDeletions?.has_next ?? false}
            label="录音清理分页" change={setDeletionPage} />
        </div>
        {deletionQueue.error ? <div className="archive-empty" role="alert">
          <p>暂时无法读取待清理录音。</p>
          <Button type="button" variant="outline" onClick={deletionQueue.reload}>重新读取</Button>
        </div> : !pendingDeletions ? <p className="archive-empty" role="status">正在读取清理进度…</p>
          : <ul className="m-0 grid min-w-0 list-none gap-3 p-5">
            {detachedDeletions.map((id) => <li key={id} className="grid min-w-0 gap-2">
              <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">录音编号 {id}</p>
              <RecordingDeletion id={id} pending requested={requestDeletion} completed={finishDeletion} />
            </li>)}
          </ul>}
      </section>}
    </section>
    {selected && <section ref={playback} tabIndex={-1} hidden={!showingDetail} className="recording-detail" aria-label="录音回放">
      <div className="detail-heading" data-information={information}>
        <Button type="button" variant="ghost" size="icon" aria-label="返回录音列表" title="返回录音列表" onClick={returnToList}>
          <RecorderIcon name="arrow" />
        </Button>
        <div>
          <div className="recording-title-line">
            <h2 id="recording-player-title" title={selected.title}>{selected.title}</h2>
            {!information && selectedTag.title && <span title={selectedTag.title}>
              <Tag size={12} aria-hidden="true" /><span>{selectedTag.title}</span>
            </span>}
          </div>
          {!information && <p>{selected.recorded_at ? `录制于 ${formatRecordingDate(selected.recorded_at)}` : `保存于 ${formatRecordingDate(selected.saved_at)}`} · {formatDuration(selected.duration_ms)}</p>}
        </div>
        {!playbackBlocked && <Button type="button" variant="ghost" size="icon" aria-label="录音信息与管理"
          title={information ? "关闭录音信息" : "录音信息与管理"} aria-expanded={information} aria-controls="recording-info"
          onClick={() => setInformation(!information)}><RecorderIcon name={information ? "close" : "more"} /></Button>}
      </div>
      {returnToReview && <div className="detail-return">
        <Button type="button" variant="outline" size="sm" onClick={() => { void openSpeech(returnToReview, returnToReview) }}>
          返回待确认发言
        </Button>
      </div>}
      {unavailable && <p role="status">已停止回放，正在核对录音状态。</p>}
      {!canDelete && selectedDeleting && <p role="status">录音正在清理，已停止回放。</p>}
      <div id="recording-info" key={selected.id} className="recording-info" hidden={!information && !selectedDeleting}>
        {!playbackBlocked && <>
          <dl className="recording-facts" aria-label="录音信息">
            <div>
              <dt>{selected.source === "microphone" ? <Mic /> : <Upload />}录音来源</dt>
              <dd>{selected.source === "microphone" ? "麦克风" : "上传文件"}</dd>
            </div>
            <div>
              <dt><Clock3 />录音时长</dt>
              <dd>{formatDuration(selected.duration_ms)}</dd>
            </div>
            <div>
              <dt><CalendarDays />录制时间</dt>
              <dd>{selected.recorded_at ? formatRecordingDate(selected.recorded_at) : "时间未知"}</dd>
            </div>
            <div>
              <dt><HardDrive />保存时间</dt>
              <dd>{formatRecordingDate(selected.saved_at)}</dd>
            </div>
          </dl>
          <RecordingOccasion item={selected} tag={selectedTag} revision={directoryRevision} changed={assignOccasion} />
          <RecordingOccasionRanges item={selected} revision={directoryRevision} playhead={playhead}
            ready={audio?.id === selected.id} seek={seek} changed={() => { setAttempt((value) => value + 1); refreshDirectory() }} />
          <RecordingOverlapReview id={selected.id} playhead={playhead} ready={audio?.id === selected.id} seek={seek} />
        </>}
        {canDelete && !unavailable && <div className="recording-remove">
          <RecordingDeletion id={selected.id} title={selected.title} pending={selectedDeleting}
            requested={requestDeletion} completed={finishDeletion} />
        </div>}
      </div>
      {!playbackBlocked && <>
        <div className="detail-content" hidden={information}>
          <RecordingTranscript preview={preview?.id === selected.id ? preview.blocks : undefined} key={selected.id}
            recordingID={selected.id} recordingTitle={selected.title} audioURL={audio?.id === selected.id ? audio.url : undefined}
            playhead={playhead} ready={audio?.id === selected.id}
            directoryRevision={directoryRevision} source={transcriptSource} review={resumedReview} onSeek={seek} onPlay={play} onPreviewSnippet={previewSnippet} onStatus={updateStatus}
            onOpenVoiceSource={(location, review) => { void openSpeech(location, review) }} onEvidenceChange={refreshDirectory}>
            {selected.source === "microphone" && <RecordingGaps id={selected.id} duration={selected.duration_ms} ready={audio?.id === selected.id} seek={seek} />}
          </RecordingTranscript>
        </div>
        <div className="detail-footer">
          {playNotice && <p role="alert">{playNotice}</p>}
          {audio && audio.id === selected.id ? <PlaybackBar key={selected.id} recordingID={selected.id} title={selected.title} source={audio.url} player={player}
            playhead={playhead} duration={selectedDuration} seek={seek} play={play}
            onTime={milliseconds => { if (!pendingSeek.current && !player.current?.error) recordPlayhead(milliseconds) }}
            onReady={restorePlaybackPosition} onError={playbackFailed} /> : playError ? <div className="capture-feedback" role="alert">
            <span>{playError}</span><Button type="button" variant="outline" onClick={() => { setAudio(undefined); setPlayAttempt(value => value + 1) }}>重试回放</Button>
          </div> : <p role="status">正在读取音频…</p>}
        </div>
      </>}
    </section>}
    </div>
    {directoryViews.length > 0 && <OccasionWorkspace view={view ?? lastDirectory} views={directoryViews} revision={directoryRevision} onChange={refreshDirectory}
      showRecordings={showRecordings} openSpeech={(speech) => { void openSpeech(speech) }} />}
    {showVoiceprints && <VoiceprintLibrary active={section === "voiceprints"} revision={directoryRevision} open={(location) => { void openSpeech(location) }} />}
  </div>
}
