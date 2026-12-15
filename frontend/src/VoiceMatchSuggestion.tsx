import { useCallback, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { hasDirectoryItems, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { VoiceprintSourceDetails } from "./VoiceprintSourceRow"
import { projectClient, ProjectClientError, type PlaybackLocation, type TranscriptSegment } from "./project-client"

const reviewReasons = {
  low_score: "这次发言与登记样本的声音相似度偏低。",
  small_gap: "这次发言与两位联系人的声音相似度很接近。",
  low_score_and_small_gap: "这次发言与登记样本的声音相似度偏低，前两位联系人的得分也很接近。",
}

export function VoiceMatchSuggestion({ recording, segment, canConfirm, changed, revision, initiallyOpen, openSource, seekProbe }: {
  recording: string
  segment: TranscriptSegment
  canConfirm: boolean
  changed: () => void
  revision: number
  initiallyOpen: boolean
  openSource: (source: PlaybackLocation) => void
  seekProbe?: (startMS: number, segmentID: string) => void
}) {
  const [open, setOpen] = useState(initiallyOpen)
  const [evidenceOpen, setEvidenceOpen] = useState(initiallyOpen)
  const [expired, setExpired] = useState<string>()
  const lastExpired = useRef<string>(undefined)
  const command = useDirectoryCommand()
  const match = segment.voice_match
  const candidate = match?.id
  const updatedAt = match?.updated_at
  const evidence = candidate && `${candidate}:${updatedAt}`
  const expire = useCallback(() => {
    if (!evidence || lastExpired.current === evidence) return
    lastExpired.current = evidence
    setExpired(evidence)
    changed()
  }, [evidence, changed])
  if (!match || match.status === "skipped") return null
  if (match.status === "queued") return <p className="muted" role="status">正在比对声纹…</p>
  if (!candidate || !match.name) {
    const message = match.status === "unknown" ? "未识别为已登记人物，可手动标注。" : "尚未找到符合条件的声纹候选。"
    return <p className="muted">{match.failure_message ?? message}</p>
  }
  if (expired === evidence) return <p className="muted" role="status">声纹候选已失效，可手动标注。</p>

  async function confirm() {
    if (!segment.speaker_local_id || !updatedAt) return
    const input = { segment_id: segment.id, expected_speaker: segment.speaker_local_id, candidate_id: candidate,
      candidate_updated_at: updatedAt, expected_revision: segment.assignment_revision }
    const result = await command.run(JSON.stringify(input), async (key) => {
      try {
        return await projectClient.labelSpeaker(recording, input, key)
      } catch (cause) {
        if (!(cause instanceof ProjectClientError) || cause.status !== 409 || cause.code !== "recorder.voice_match_stale") throw cause
        expire()
      }
    })
    if (result) changed()
  }
  const reference = match.status === "reference"
  const needsReview = match.status === "review"
  const singleSourceLead = match.failure_code === "recorder.voice_single_source_lead"
  const disagreement = reference && match.failure_code === "recorder.voice_review_disagreement"
  const probe = match.probe
  const conflict = reference && match.failure_code === "recorder.voice_reference_conflict"
  const heading = conflict ? "对照样本" : disagreement ? "复核参考" : reference ? "声纹参考" : needsReview ? "声纹待复核" : "待确认候选"
  return <div className="voice-match-suggestion">
    {conflict && <p role="note">{match.failure_message ?? "原音复核有分歧，请回听后手动标注。"}</p>}
    {reference && <Button type="button" size="sm" variant="ghost" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
      {conflict ? (open ? "收起对照样本" : "查看对照样本") : (open ? "收起声纹参考" : "查看声纹参考")}
    </Button>}
    {(!reference || open) && <>
      <p>{heading} · {match.name}
        {match.score !== undefined && ` · ${disagreement ? "复核相似度" : "余弦相似度"} ${match.score.toFixed(3)}`}
      </p>
      {singleSourceLead && <p role="note">{match.failure_message ?? "仅一条登记录音领先，建议回听。"}</p>}
      {disagreement && <p role="note">{match.failure_message ?? "初次比对和复核结果不一致，请先回听。"}</p>}
      {reference && !singleSourceLead && !disagreement && !conflict && <p className="muted">{match.failure_message ?? "请通过回放确认身份。"}</p>}
      {needsReview && (match.review_reason || !singleSourceLead) && <p className="muted">
        {match.review_reason && reviewReasons[match.review_reason]}
        {!singleSourceLead && (match.enrollment_id ? "请回听匹配样本后再确认。" : "请核对说话人身份。")}
      </p>}
      {probe && seekProbe && <Button type="button" size="sm" variant="ghost"
        onClick={() => seekProbe(probe.start_ms, probe.segment_id)}>定位比对发言</Button>}
      {!reference && match.enrollment_id && <Button type="button" size="sm" variant="ghost"
        aria-expanded={evidenceOpen} onClick={() => setEvidenceOpen((value) => !value)}>查看匹配样本来源</Button>}
      {match.enrollment_id && (reference || evidenceOpen) && <VoiceMatchEvidence
        key={match.enrollment_id} enrollment={match.enrollment_id} revision={revision} open={openSource} expire={expire} />}
      {canConfirm && !conflict && <Button type="button" size="sm" variant="outline" disabled={command.busy || !updatedAt} onClick={() => { void confirm() }}>
        确认是{match.name}
      </Button>}
      {command.error && <div className="capture-feedback" role="alert">
        <span>{command.error}</span><Button type="button" size="sm" variant="outline" onClick={changed}>重新读取声纹参考</Button>
      </div>}
    </>}
  </div>
}

function VoiceMatchEvidence({ enrollment, revision, open, expire }: {
  enrollment: string; revision: number; open: (source: PlaybackLocation) => void; expire: () => void
}) {
  const load = useCallback(async (page: number, _search: string, signal: AbortSignal) => {
    try {
      return { items: [await projectClient.voiceprint(enrollment, signal)], page, has_next: false }
    } catch (cause) {
      if (!signal.aborted && cause instanceof ProjectClientError && cause.status === 404 && cause.code === "recorder.voice_match_stale") expire()
      throw cause
    }
  }, [enrollment, expire])
  const { value, error, reload } = useDirectoryPage(load, 1, "", revision, true, { refreshWhile: hasDirectoryItems })
  const source = value?.items[0]

  return <section className="directory-detail" aria-label="匹配样本来源">
    {error ? <div className="capture-feedback" role="alert">
      <span>{error}</span><Button type="button" size="sm" variant="outline" onClick={reload}>重新读取样本来源</Button>
    </div> : !source ? <p className="muted" role="status">正在读取样本来源…</p>
      : <VoiceprintSourceDetails source={source} revision={revision} open={open} matching onSampleExpired={expire} />}
  </section>
}

