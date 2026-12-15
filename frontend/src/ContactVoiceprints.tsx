import { useCallback, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { formatRecordingDate } from "@/lib/time"
import {
  DirectoryPagination, DirectoryPicker, loadOccasions, loadScenes, nameOf, occasionOptionLabel, useDirectoryCommand, useDirectoryPage,
} from "./DirectoryPicker"
import { ProjectClientError, projectClient, type DirectoryEntry, type Occasion, type PlaybackLocation, type VoiceprintPage } from "./project-client"

import { VoiceprintSourceRow } from "./VoiceprintSourceRow"

const followConsent = (page: VoiceprintPage) => Boolean(page.authorized_at || page.can_purge ||
  page.purge?.status === "queued" || page.items.some((row) => row.status === "queued"))

export function ContactVoiceprints({ contact, archived, revision, changed, open }: {
  contact: string; archived: boolean; revision: number; changed: () => void; open: (location: PlaybackLocation) => void
}) {
  const [page, setPage] = useState(1)
  const [scene, setScene] = useState<DirectoryEntry>()
  const [occasion, setOccasion] = useState<Occasion>()
  const [purgeEpoch, setPurgeEpoch] = useState<number>()
  const command = useDirectoryCommand()
  const confirmedPurge = useRef<{ contact: string; epoch: number } | undefined>(undefined)
  const load = useCallback(async (page: number, _search: string, signal: AbortSignal) => {
    const read = () => projectClient.contactVoiceprints(contact, page, scene?.id, occasion?.id, signal)
    const state = await read()
    const pending = confirmedPurge.current
    if (!pending || signal.aborted) return state
    if (contact !== pending.contact || state.consent_epoch !== pending.epoch || state.purge?.status !== "queued") {
      confirmedPurge.current = undefined
      return state
    }
    if (!state.can_purge) return state
    confirmedPurge.current = undefined
    await projectClient.resumeVoiceprintPurge(contact, pending.epoch, signal)
    return read()
  }, [contact, scene?.id, occasion?.id])
  const { value: data, error, reload } = useDirectoryPage(load, page, "", revision, true, { refreshWhile: followConsent })
  const reviewingPurge = purgeEpoch !== undefined
  const stalePurgeReview = reviewingPurge && data !== undefined && data.consent_epoch !== purgeEpoch
  const canConfirmPurge = reviewingPurge && data?.can_purge === true && !stalePurgeReview
  const retryingPurge = data?.purge?.status === "queued" && data.can_purge

  async function revoke() {
    if (!data?.can_revoke) return
    const result = await command.run(String(data.consent_epoch), (key) => projectClient.revokeVoiceConsent(contact, data.consent_epoch, key))
    if (result) {
      setPage(1)
      reload()
      changed()
    }
  }

  async function purge() {
    if (purgeEpoch === undefined || !canConfirmPurge) return
    const result = await command.run(`${retryingPurge ? "retry-purge" : "purge"}-${purgeEpoch}`, async (key) => {
      try {
        return await projectClient.purgeRevokedVoiceprints(contact, purgeEpoch, key)
      } catch (cause: unknown) {
        if (cause instanceof ProjectClientError && cause.code === "recorder.voice_consent_invalid") {
          reload()
          return undefined
        }
        throw cause
      }
    })
    if (result) {
      confirmedPurge.current = !retryingPurge && result.status === "queued" ? { contact, epoch: purgeEpoch } : undefined
      setPurgeEpoch(undefined)
      reload()
      changed()
    }
  }

  return <section className="directory-detail" aria-label="联系人声纹">
    <h3>声纹</h3>
    {error ? <div className="capture-feedback" role="alert"><span>{error}</span><Button variant="outline" onClick={reload}>重新读取声纹</Button></div>
      : archived ? <p className="muted">联系人已停用，声纹授权已结束。</p>
      : !data ? <p className="muted" role="status">正在读取声纹…</p>
      : !data.authorized_at ? <p className="muted">暂无声纹授权。取得授权后，可在转录标注时确认。</p>
      : <>
        <p className="muted">已授权 · {formatRecordingDate(data.authorized_at)}</p>
        <div className="capture-actions">
          <DirectoryPicker label="按场景筛选声纹" selected={scene} load={loadScenes} labelFor={nameOf} revision={revision}
            pick={(item) => { setPage(1); setScene(item) }} clear={() => { setPage(1); setScene(undefined) }} />
          <DirectoryPicker label="按场合筛选声纹" selected={occasion} load={loadOccasions} labelFor={occasionOptionLabel} revision={revision}
            pick={(item) => { setPage(1); setOccasion(item) }} clear={() => { setPage(1); setOccasion(undefined) }} />
          {data.can_revoke && <Button type="button" variant="outline" disabled={command.busy || reviewingPurge} onClick={() => { void revoke() }}>撤销声纹授权</Button>}
        </div>
        {data.items.length ? <ul className="directory-list">{data.items.map((source) => <VoiceprintSourceRow key={source.id} source={source} revision={revision} open={open} />)}</ul>
          : <p className="muted">{scene || occasion ? "这个筛选范围内没有声纹登记。" : "暂无声纹登记。"}</p>}
        <DirectoryPagination label="声纹分页" page={page} hasNext={data.has_next} change={setPage} />
      </>}
    {data?.can_purge && !reviewingPurge && <div className="capture-actions">
      <Button type="button" variant="outline" size="sm" disabled={command.busy}
        onClick={() => setPurgeEpoch(data.consent_epoch)}>{retryingPurge ? "重试清除已撤权向量" : "清除已撤权向量"}</Button>
    </div>}
    {reviewingPurge && <section className="directory-form" aria-label="确认清除已撤权向量">
      <p>此操作会永久删除已撤权的数据库声纹向量。旧版本写入的审计副本需另行清理。</p>
      {stalePurgeReview && <p className="capture-feedback" role="alert">声纹授权已变化。请取消后重新确认清除。</p>}
      <div className="capture-actions">
        <Button type="button" variant="destructive" disabled={command.busy || !canConfirmPurge}
          onClick={() => { void purge() }}>确认清除</Button>
        <Button type="button" variant="outline" disabled={command.busy} onClick={() => setPurgeEpoch(undefined)}>取消</Button>
      </div>
    </section>}
    {data?.purge && <p className="muted" role="status">
      {data.purge.status === "queued" ? <>
        {data.purge.deleted_vectors > 0 && `已清除 ${data.purge.deleted_vectors} 条数据库声纹向量。`}
        {retryingPurge ? "向量清除长时间未完成，可以重试。" : "后台正在清除已撤权向量。"}
      </>
        : data.purge.deleted_vectors > 0 ? `已清除 ${data.purge.deleted_vectors} 条数据库声纹向量。` : "没有可清除的数据库声纹向量。"}
    </p>}
    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
  </section>
}

