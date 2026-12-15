import { useCallback, useEffect, useState } from "react"
import { AudioPlayer } from "@/components/ui/audio-player"
import { Button } from "@/components/ui/button"
import { captureTimeRange, type CaptureTimeline } from "@/lib/capture-timeline"
import { usePlaybackAvailability } from "@/lib/playback-availability"
import { formatPlaybackTime, formatRecordingDate } from "@/lib/time"
import { DirectoryPagination, hasDirectoryItems, useDirectoryPage } from "./DirectoryPicker"
import { projectClient, ProjectClientError, type PlaybackLocation, type VoiceprintEntry } from "./project-client"

export function VoiceprintSourceSpeakers({ recording, enrollment, revision }: { recording: string; enrollment: string; revision: number }) {
  const [page, setPage] = useState(1)
  const load = useCallback((page: number, _search: string, signal: AbortSignal) =>
    projectClient.recordingSpeakers(recording, enrollment, page, signal), [recording, enrollment])
  const list = useDirectoryPage(load, page, "", revision, true, { refreshWhile: hasDirectoryItems })
  return <section aria-label="声纹来源场合已确认发言人" className="directory-detail">
    {list.error ? <div className="capture-feedback" role="alert"><span>{list.error}</span><Button size="sm" variant="outline" onClick={list.reload}>重新读取发言人</Button></div>
      : !list.value ? <p className="muted" role="status">正在读取发言人…</p>
      : <>
        <p className="muted">{list.value.items.map((person) => person.name).join("、") || "暂无已确认发言人"}</p>
        <DirectoryPagination page={page} hasNext={list.value.has_next} label="来源发言人分页" change={setPage} />
      </>}
  </section>
}

function voiceprintContext(
  source: Pick<VoiceprintEntry, "scene_name" | "occasion_title" | "occasion_starts_at" | "occasion_location" | "recorded_at">, pending = false,
) {
  const timestamp = source.recorded_at ? `录制时间 ${formatRecordingDate(source.recorded_at)}` : "录制时间未知"
  const occasion = source.occasion_title && pending ? `标注标签 ${source.occasion_title}` : source.occasion_title
  const occasionStart = source.occasion_starts_at && `场合开始 ${formatRecordingDate(source.occasion_starts_at)}`
  const location = source.occasion_location && `地点 ${source.occasion_location}`
  return [source.scene_name, occasion, occasionStart, location, timestamp].filter(Boolean).join(" · ")
}

const statusLabel = {
  registered: "已登记", queued: "登记中", cancelled: "登记已取消", rejected: "质检未通过", failed: "登记失败",
}

export function VoiceprintSourceRow({ source, revision, open, showContact = false }: {
  source: VoiceprintEntry; revision: number; open: (location: PlaybackLocation) => void; showContact?: boolean
}) {
  return <li>
    <div className="voiceprint-row">
      <VoiceprintSourceDetails source={source} revision={revision} open={open} showContact={showContact} />
    </div>
  </li>
}

export function VoiceprintSourceDetails({ source, revision, open, matching = false, showContact = false, onSampleExpired }: {
  source: VoiceprintEntry
  revision: number
  open: (location: PlaybackLocation) => void
  matching?: boolean
  showContact?: boolean
  onSampleExpired?: () => void
}) {
  const [speakers, setSpeakers] = useState(false)
  const [sampleOpen, setSampleOpen] = useState(false)
  const registered = source.status === "registered"
  const hasRecording = !!source.recording_id
  const unavailable = usePlaybackAvailability("voiceprint", hasRecording && !matching && registered && (sampleOpen || speakers) ? source.id : undefined)
  const label = matching ? "匹配样本" : "声纹样本"
  if (unavailable) return <p role="status">{sampleOpen ? "声纹样本已不可回听。" : "声纹样本来源已不可查看。"}</p>

  return <>
    <div className="flex flex-wrap items-center gap-2">
      {showContact && <strong>{source.contact_name}</strong>}
      {!matching && <span className={`rounded-md px-2 py-1 text-xs font-medium ${registered
        ? "bg-emerald-50 text-emerald-700" : source.status === "queued" ? "bg-accent text-accent-foreground" : "bg-amber-50 text-amber-800"}`}>
        {statusLabel[source.status]}
      </span>}
      {!matching && registered && source.model_revision && <span className="text-xs text-muted-foreground">CAM++ {source.model_revision}</span>}
    </div>
    {hasRecording ? <>
      {showContact || matching ? <p>{source.title}</p> : <strong>{source.title}</strong>}
      <p className="muted">{voiceprintContext(source, !registered)}</p>
    </> : <p className="muted">原录音已删除，声纹仅用于比对。</p>}
    {!matching && !registered && source.failure_message && <p>{source.failure_message}</p>}
    {source.failure_code === "recorder.voice_sample_low_quality" && <p className="muted">建议选择一段清晰、无重叠的单人发言重新标注。</p>}
    {hasRecording && <div className="capture-actions">
      {registered && <Button type="button" variant="outline" size="sm" aria-expanded={sampleOpen} onClick={() => setSampleOpen((value) => !value)}>
        {sampleOpen ? `收起${label}` : matching ? "回听匹配样本" : "回听样本"}
      </Button>}
      <Button type="button" variant={registered ? "ghost" : "outline"} size="sm" onClick={() => open(source)}>
        {matching ? "打开匹配样本的来源录音" : "打开来源录音"}
      </Button>
      {registered && <Button type="button" variant="ghost" size="sm" aria-expanded={speakers} onClick={() => setSpeakers((value) => !value)}>同场已确认发言人</Button>}
    </div>}
    {hasRecording && registered && sampleOpen && <VoiceprintSamplePlayer key={`${source.id}:${revision}`} source={source} label={label} onExpired={onSampleExpired} />}
    {hasRecording && registered && speakers && <VoiceprintSourceSpeakers recording={source.recording_id} enrollment={source.id} revision={revision} />}
  </>
}

function VoiceprintSamplePlayer({ source, label, onExpired }: { source: VoiceprintEntry; label: string; onExpired?: () => void }) {
  const [audioURL, setAudioURL] = useState("")
  const [error, setError] = useState("")
  const [attempt, setAttempt] = useState(0)
  const [timeline, setTimeline] = useState<CaptureTimeline>()
  const recording = source.recording_id
  const hasCaptureStart = source.recording_source === "microphone" && !!source.recorded_at
  useEffect(() => {
    const controller = new AbortController()
    let url = ""
    void projectClient.voiceprintAudio(source.id, controller.signal).then((audio) => {
      if (controller.signal.aborted) return
      url = URL.createObjectURL(audio)
      setAudioURL(url)
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return
      if (onExpired && cause instanceof ProjectClientError && cause.status === 404 && cause.code === "recorder.voice_match_stale") {
        onExpired()
        return
      }
      setError(cause instanceof Error ? cause.message : "暂时无法读取声纹样本。")
    })
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [source.id, attempt, onExpired])

  useEffect(() => {
    if (!hasCaptureStart) return
    const controller = new AbortController()
    void projectClient.captureTimeline(recording, controller.signal).then((value) => {
      if (!controller.signal.aborted) setTimeline(value)
    }).catch(() => {
      if (!controller.signal.aborted) setTimeline(undefined)
    })
    return () => controller.abort()
  }, [hasCaptureStart, recording, attempt])

  const captured = timeline && hasCaptureStart && source.recorded_at && source.end_ms !== undefined
    ? captureTimeRange(source.recorded_at, source.start_ms, source.end_ms, timeline.gaps) : undefined
  return <section className="directory-detail" aria-label={`${label}播放器`}>
    {source.end_ms !== undefined && <p className="muted">原录音 {formatPlaybackTime(source.start_ms)} 至 {formatPlaybackTime(source.end_ms)}</p>}
    {captured && <p className="muted">采集时段 {sampleCaptureDate.formatRange(...captured)}</p>}
    {error ? <div className="capture-feedback" role="alert">
      <span>{error}</span><Button type="button" size="sm" variant="outline" onClick={() => {
        setError("")
        setAudioURL("")
        setAttempt((value) => value + 1)
      }}>重新读取样本</Button>
    </div> : audioURL ? <AudioPlayer source={audioURL} title={label} onError={() => setError("暂时无法播放声纹样本。")} />
      : <p className="muted" role="status">正在读取{label}…</p>}
  </section>
}

const sampleCaptureDate = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "medium" })

