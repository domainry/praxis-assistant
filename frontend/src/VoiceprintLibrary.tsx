import { useCallback, useState } from "react"
import { Button } from "@/components/ui/button"
import {
  DirectoryPagination, DirectoryPicker, loadContacts, nameOf, useDirectoryPage,
} from "./DirectoryPicker"
import { projectClient, ProjectClientError, type DirectoryEntry, type DirectoryPage, type PlaybackLocation, type VoiceprintEntry } from "./project-client"
import { VoiceprintSourceRow } from "./VoiceprintSourceRow"

export function VoiceprintLibrary({ active, revision, open }: {
  active: boolean; revision: number; open: (location: PlaybackLocation) => void
}) {
  const [page, setPage] = useState(1)
  const [contact, setContact] = useState<DirectoryEntry>()
  const contactID = contact?.id
  const load = useCallback(async (page: number, _search: string, signal: AbortSignal) => {
    const result = await projectClient.voiceprints(page, { contact: contactID }, signal)
    if (!contactID || result.items.length > 0) return result
    try {
      const selected = await projectClient.directoryEntry("contacts", contactID, signal)
      if (selected.status === "active") return result
    } catch (cause: unknown) {
      if (!(cause instanceof ProjectClientError) || ![403, 404].includes(cause.status)) throw cause
    }
    signal.throwIfAborted()
    setContact(undefined)
    setPage(1)
    return result
  }, [contactID])
  const refreshWhile = useCallback((value: DirectoryPage<VoiceprintEntry>) => !!contactID || value.items.length > 0, [contactID])
  const { value, error, reload } = useDirectoryPage(load, page, "", revision, active, { refreshWhile })

  return <section id="voiceprints" tabIndex={-1} className="recording-archive" aria-labelledby="voiceprint-library-title">
    <div className="archive-heading">
      <h2 id="voiceprint-library-title">声纹库</h2>
      <Button type="button" size="sm" variant="outline" onClick={reload} disabled={!value && !error}>刷新声纹库</Button>
    </div>
    <div className="capture-actions" role="group" aria-label="声纹库筛选">
      <DirectoryPicker label="按人物筛选" selected={contact} load={loadContacts} labelFor={nameOf} revision={revision}
        pick={(entry) => { setPage(1); setContact(entry) }}
        clear={() => { setPage(1); setContact(undefined) }} clearLabel="清除人物筛选" />
    </div>
    {error ? <p className="capture-feedback" role="alert">{error}</p>
      : !value ? <p className="muted" role="status">正在读取声纹库…</p>
      : <>
        {value.items.length ? <ul className="directory-list" aria-label="声纹登记记录">
          {value.items.map((source) => <VoiceprintSourceRow key={source.id} source={source} revision={revision} open={open} showContact />)}
        </ul> : <p className="muted">{contact ? "该人物暂无声纹登记记录。" : "暂无声纹登记记录。可在录音转录中标注说话人并确认声纹授权。"}</p>}
        <DirectoryPagination page={page} hasNext={value.has_next} change={setPage} label="声纹库分页" />
      </>}
  </section>
}

