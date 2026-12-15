import copy from "./locales/zh-CN.json"
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { useDeletionProgress } from "@/lib/deletion-progress"
import { formatRecordingDate } from "@/lib/time"
import { ContactSpeech, OccasionSpeakers } from "./ConfirmedSpeech"
import { ContactVoiceprints } from "./ContactVoiceprints"
import { ContactMemories } from "./ContactMemories"
import {
  contactLabel, DirectoryPagination, DirectoryPicker, hasDirectoryItems, loadContactDirectory, loadContacts, loadOccasions, loadScenes, nameOf, titleOf, useDirectoryCommand, useDirectoryPage,
} from "./DirectoryPicker"
import { projectClient, ProjectClientError, type DirectoryEntry, type DirectoryKind, type Occasion, type OccasionInput, type PlaybackLocation } from "./project-client"

function localDateTime(milliseconds: number) {
  const date = new Date(milliseconds)
  const pad = (value: number) => String(value).padStart(2, "0")
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function OccasionForm({ item, revision, close, saved }: {
  item?: Occasion; revision: number; close: () => void; saved: (occasion: Occasion) => void
}) {
  const [title, setTitle] = useState(item?.title ?? "")
  const [scene, setScene] = useState<DirectoryEntry>()
  const [starts, setStarts] = useState(() => localDateTime(item?.starts_at ?? Date.now()))
  const [ends, setEnds] = useState(() => item?.ends_at ? localDateTime(item.ends_at) : "")
  const [location, setLocation] = useState(item?.location ?? "")
  const [notes, setNotes] = useState(item?.notes ?? "")
  const [error, setError] = useState("")
  const command = useDirectoryCommand()
  useEffect(() => {
    if (!item?.scene_id) return
    const controller = new AbortController()
    void projectClient.directoryEntry("scenes", item.scene_id, controller.signal).then((entry) => {
      if (!controller.signal.aborted) setScene((current) => current ?? entry)
    }).catch(() => {
      if (!controller.signal.aborted) setError("暂时无法读取场景，可重新选择。")
    })
    return () => controller.abort()
  }, [item?.scene_id])

  async function submit(event: FormEvent) {
    event.preventDefault()
    const startsAt = item && starts === localDateTime(item.starts_at) ? item.starts_at : Date.parse(starts)
    const endsAt = ends ? item?.ends_at && ends === localDateTime(item.ends_at) ? item.ends_at : Date.parse(ends) : undefined
    if (!title.trim() || !scene || !Number.isFinite(startsAt) ||
      (endsAt !== undefined && (!Number.isFinite(endsAt) || endsAt <= startsAt))) {
      setError("请填写场合、场景和开始时间。结束时间须晚于开始时间。")
      return
    }
    setError("")
    const input: OccasionInput = { title: title.trim(), scene_id: scene.id, starts_at: startsAt, ends_at: endsAt, location: location.trim(), notes: notes.trim() }
    const response = await command.run(JSON.stringify([item?.id, input]), (key) => projectClient.saveOccasion(item?.id, input, key))
    if (response) saved({ ...input, id: response.id })
  }

  return <form className="directory-form" aria-label={item ? "编辑场合" : "新建场合"} onSubmit={(event) => { void submit(event) }}>
    <h3>{item ? "编辑场合" : "新建场合"}</h3>
    <label>场合名称<Input required maxLength={160} value={title} onChange={(event) => setTitle(event.target.value)} /></label>
    <DirectoryPicker label="选择场景" selected={scene} load={loadScenes} labelFor={nameOf} pick={setScene} revision={revision} disabled={command.busy} />
    <div className="directory-form-row">
      <label>开始时间<Input type="datetime-local" required value={starts} onChange={(event) => setStarts(event.target.value)} /></label>
      <label>结束时间<Input type="datetime-local" value={ends} onChange={(event) => setEnds(event.target.value)} /></label>
    </div>
    <label>地点<Input maxLength={240} value={location} onChange={(event) => setLocation(event.target.value)} /></label>
    <label>场合备注<Textarea maxLength={4000} value={notes} onChange={(event) => setNotes(event.target.value)} /></label>
    {(error || command.error) && <p className="capture-feedback" role="alert">{error || command.error}</p>}
    <div className="capture-actions">
      <Button type="submit" disabled={command.busy}>{command.busy ? "正在保存…" : "保存场合"}</Button>
      <Button type="button" variant="outline" onClick={close} disabled={command.busy}>取消</Button>
    </div>
  </form>
}

function ParticipantList({ occasion, revision, changed }: { occasion: string; revision: number; changed: () => void }) {
  const [page, setPage] = useState(1)
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.participants(occasion, page, signal), [occasion])
  const list = useDirectoryPage(load, page, "", revision, true, { refreshWhile: hasDirectoryItems })
  const command = useDirectoryCommand()
  async function setParticipant(contact: string, present: boolean) {
    const result = await command.run(JSON.stringify([occasion, contact, present]), (key) => projectClient.setParticipant(occasion, contact, present, key))
    if (result) changed()
  }
  return <section className="directory-detail" aria-label="场合参与人">
    <h3>参与人</h3>
    <DirectoryPicker label="添加参与人" load={loadContacts} labelFor={nameOf} revision={revision} disabled={command.busy}
      pick={(contact) => { void setParticipant(contact.id, true) }} />
    {(list.error || command.error) && <p className="capture-feedback" role="alert">{list.error || command.error}</p>}
    {list.error && <Button type="button" variant="outline" onClick={list.reload}>重新读取参与人</Button>}
    {list.value && <>
      {list.value.items.length === 0 ? <p className="muted">还没有添加参与人。</p> : <ul className="directory-list">
        {list.value.items.map((participant) => <li key={participant.id}>
          <strong>{participant.name}</strong>
          <Button type="button" variant="ghost" size="sm" aria-label={`移除参与人：${participant.name}`}
            disabled={command.busy} onClick={() => { void setParticipant(participant.id, false) }}>移除</Button>
        </li>)}
      </ul>}
      <DirectoryPagination label="参与人分页" page={page} hasNext={list.value.has_next} change={setPage} />
    </>}
  </section>
}

function ContactOccasions({ contact, revision, open }: { contact: string; revision: number; open?: (occasion: Occasion) => void }) {
  const [page, setPage] = useState(1)
  const load = useCallback((page: number, _search: string, signal: AbortSignal) => projectClient.contactOccasions(contact, page, signal), [contact])
  const list = useDirectoryPage(load, page, "", revision, true, { refreshOnForeground: true })
  return <section className="directory-detail" aria-label="共同场合">
    <h3>共同场合</h3>
    {list.error && <div className="capture-feedback" role="alert"><span>{list.error}</span><Button type="button" variant="outline" onClick={list.reload}>重新读取</Button></div>}
    {list.value && <>
      {list.value.items.length === 0 ? <p className="muted">还没有共同场合。</p> : <ul className="directory-list">
        {list.value.items.map((occasion) => <li key={occasion.id}>
          {open ? <Button type="button" variant="outline" onClick={() => open(occasion)}>{occasion.title}</Button> : <span>{occasion.title}</span>}
          <span className="muted">{formatRecordingDate(occasion.starts_at)}</span>
        </li>)}
      </ul>}
      <DirectoryPagination label="共同场合分页" page={page} hasNext={list.value.has_next} change={setPage} />
    </>}
  </section>
}

function DirectoryHeader({ label, children, disabled, create }: {
  label: string; children: ReactNode; disabled?: boolean; create: () => void
}) {
  return <header className="directory-header">
    <h2 id="occasion-workspace-title">{label}</h2>
    {children}
    <Button type="button" disabled={disabled} onClick={create}>新建{label}</Button>
  </header>
}

function NamedBook({ kind, revision, changed, openOccasion, openSpeech }: {
  kind: DirectoryKind; revision: number; changed: () => void; openOccasion?: (occasion: Occasion) => void; openSpeech: (speech: PlaybackLocation) => void
}) {
  const contacts = kind === "contacts"
  const label = copy[kind]
  const [selection, setSelection] = useState<DirectoryEntry>()
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState("")
  const [notes, setNotes] = useState("")
  const command = useDirectoryCommand()
  const [confirmArchive, setConfirmArchive] = useState(false)
  const archive = useDirectoryCommand()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [contactOutcome, setContactOutcome] = useState<"deleted" | "unavailable">()
  const deletion = useDirectoryCommand()
  const pendingDeletion = contacts && selection?.status === "deleting" ? selection.id : undefined
  const viewedContact = contacts && !pendingDeletion ? selection?.id : undefined

  const clearContactForm = useCallback(() => {
    setEditing(false)
    setConfirmArchive(false)
    setConfirmDelete(false)
    setName("")
    setNotes("")
  }, [])

  const completeDeletion = useCallback((id: string) => {
    setSelection((entry) => entry?.id === id ? undefined : entry)
    clearContactForm()
    setContactOutcome("deleted")
    changed()
  }, [changed, clearContactForm])

  const progress = useDeletionProgress(pendingDeletion, projectClient.contactDeletion, completeDeletion,
    selection?.can_delete ? projectClient.resumeContactDeletion : undefined)

  useEffect(() => {
    if (!viewedContact) return
    const id = viewedContact
    const controller = new AbortController()
    let checking = false

    async function checkContact() {
      if (checking || controller.signal.aborted || document.hidden) return
      checking = true
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
      try {
        const current = await projectClient.directoryEntry("contacts", id, signal)
        if (controller.signal.aborted || current.status !== "deleting") return
        setSelection((entry) => entry?.id === id ? current : entry)
        clearContactForm()
        changed()
      } catch (cause) {
        if (controller.signal.aborted || !(cause instanceof ProjectClientError) || ![401, 403, 404].includes(cause.status)) return
        const receipt = cause.status === 404 ? await projectClient.contactDeletion(id, signal).catch(() => undefined) : undefined
        if (controller.signal.aborted) return
        if (receipt?.status === "complete") {
          completeDeletion(id)
        } else if (receipt?.status === "deleting") {
          setSelection((entry) => entry?.id === id ? { id, name: "清理中的联系人", status: "deleting", can_delete: entry.can_delete } : entry)
          clearContactForm()
          changed()
        } else {
          setSelection((entry) => entry?.id === id ? undefined : entry)
          clearContactForm()
          setContactOutcome("unavailable")
          changed()
        }
      } finally {
        checking = false
      }
    }

    void checkContact()
    const timer = window.setInterval(checkContact, 2000)
    document.addEventListener("visibilitychange", checkContact)
    return () => {
      controller.abort()
      window.clearInterval(timer)
      document.removeEventListener("visibilitychange", checkContact)
    }
  }, [viewedContact, changed, clearContactForm, completeDeletion])

  function openForm(entry?: DirectoryEntry) {
    setSelection(entry)
    setContactOutcome(undefined)
    setName(entry?.name ?? "")
    setNotes(entry?.notes ?? "")
    setEditing(true)
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    const id = selection?.id
    const input = { name: name.trim(), ...(contacts ? { notes: notes.trim() } : {}) }
    const saved = await command.run(JSON.stringify([kind, id, input]), (key) => projectClient.saveDirectory(kind, id, input, key))
    if (saved) {
      setSelection((entry) => !id || (entry?.id === id && entry.status !== "deleting") ? saved : entry)
      setEditing(false)
      changed()
    }
  }

  async function archiveSelected() {
    if (!selection?.can_archive) return
    const target = selection
    const saved = await archive.run(target.id, (key) => projectClient.archiveContact(target.id, key))
    if (saved) {
      setSelection((entry) => entry?.id === target.id && entry.status !== "deleting" ? { ...entry, status: "archived", can_archive: false } : entry)
      setConfirmArchive(false)
      changed()
    }
  }

  async function deleteSelected() {
    if (!selection?.can_delete) return
    const target = selection
    const receipt = await deletion.run(target.id, (key) => projectClient.deleteContact(target.id, key))
    if (!receipt) return
    setConfirmDelete(false)
    if (receipt.status === "complete") {
      completeDeletion(target.id)
    } else {
      if (!pendingDeletion && receipt.status === "deleting" && receipt.contact_id === target.id) progress.watchConfirmed(target.id)
      setSelection((entry) => entry?.id === target.id ? { id: target.id, name: entry.name, status: "deleting", can_delete: entry.can_delete } : entry)
      clearContactForm()
      if (pendingDeletion === target.id) progress.reload()
      changed()
    }
  }

  const choosing = command.busy || archive.busy || deletion.busy || confirmArchive || confirmDelete
  return <>
    <DirectoryHeader label={label} disabled={choosing} create={() => openForm()}>
      <DirectoryPicker label={`选择${label}`} load={contacts ? loadContactDirectory : loadScenes} labelFor={contacts ? contactLabel : nameOf} selected={selection}
        revision={revision} disabled={choosing} pick={(item) => { setSelection(item); setEditing(false); setContactOutcome(undefined) }} />
    </DirectoryHeader>
    <div className="directory-panel">
      {!selection && !editing && !contactOutcome && <p className="muted">选择已有{label}查看详情，或新建{label}。</p>}
      {selection && !editing && <div className="capture-actions">
        <strong className="min-w-0 break-all">{contacts ? contactLabel(selection) : nameOf(selection)}</strong>
        {selection && !editing && !pendingDeletion && <Button type="button" variant="ghost" disabled={choosing} onClick={() => openForm(selection)}>{`编辑${label}`}</Button>}
        {contacts && selection?.can_archive && !editing && !choosing &&
          <Button type="button" variant="outline" onClick={() => setConfirmArchive(true)}>停用联系人</Button>}
        {contacts && selection?.can_delete && !editing && !pendingDeletion && !choosing &&
          <Button type="button" variant="outline" onClick={() => setConfirmDelete(true)}>永久删除联系人</Button>}
      </div>}
      {contactOutcome && <p className="capture-feedback" role="status">{contactOutcome === "deleted" ? "联系人及关联人物数据已清理。" : "当前联系人已不可查看。"}</p>}
      {pendingDeletion && <div className="capture-feedback">
        <p role="status">{progress.phase === "unavailable" ? "暂时无法读取联系人的清理进度。" :
          progress.phase === "resuming" ? "联系人清理暂时停滞，正在自动重试。" :
          progress.phase === "retry" ? "联系人清理长时间未完成。" : "正在清理联系人和关联数据。"}</p>
        {deletion.error && <p role="alert">{deletion.error}</p>}
        {selection?.can_delete && progress.phase === "retry" &&
          <Button type="button" size="sm" variant="outline" disabled={deletion.busy} onClick={() => { void deleteSelected() }}>重试清理</Button>}
      </div>}
      {confirmDelete && <section className="directory-form" aria-label="确认删除联系人">
        <p>永久删除「{selection?.name}」的资料、声纹、人物记忆、发言标注和场合关联，并清除笔记条目对该联系人的引用。原始录音和笔记正文仍可查看。</p>
        {deletion.error && <p className="capture-feedback" role="alert">{deletion.error}</p>}
        <div className="capture-actions">
          <Button type="button" variant="outline" disabled={deletion.busy} onClick={() => setConfirmDelete(false)}>取消</Button>
          <Button type="button" variant="destructive" disabled={deletion.busy} onClick={() => { void deleteSelected() }}>确认永久删除</Button>
        </div>
      </section>}
      {confirmArchive && <section className="directory-form" aria-label="确认停用联系人">
        <p>停用「{selection?.name}」后，此人会从新标注和添加参与人的列表移除，声纹授权会撤销。已有发言与场合记录仍可查看。</p>
        {archive.error && <p className="capture-feedback" role="alert">{archive.error}</p>}
        <div className="capture-actions">
          <Button type="button" variant="destructive" disabled={archive.busy} onClick={() => { void archiveSelected() }}>确认停用</Button>
          <Button type="button" variant="outline" disabled={archive.busy} onClick={() => setConfirmArchive(false)}>取消</Button>
        </div>
      </section>}
      {editing && <form className="directory-form" aria-label={selection ? `编辑${label}` : `新建${label}`} onSubmit={(event) => { void submit(event) }}>
        <label>{contacts ? "姓名" : "场景名称"}<Input required maxLength={contacts ? 120 : 80} value={name} onChange={(event) => setName(event.target.value)} /></label>
        {contacts && <label>联系人备注<Textarea value={notes} maxLength={4000} onChange={(event) => setNotes(event.target.value)} /></label>}
        {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
        <div className="capture-actions">
          <Button type="submit" disabled={command.busy}>{`保存${label}`}</Button>
          <Button type="button" variant="outline" disabled={command.busy} onClick={() => setEditing(false)}>取消</Button>
        </div>
      </form>}
      {contacts && selection && !editing && !pendingDeletion && <>
        {selection.notes && <p>{selection.notes}</p>}
        <ContactOccasions key={selection.id} contact={selection.id} revision={revision} open={openOccasion} />
        <ContactSpeech key={`speech-${selection.id}`} contact={selection.id} revision={revision} open={openSpeech} />
        <ContactMemories key={`memories-${selection.id}`} contact={selection.id} revision={revision} changed={changed} open={openSpeech} />
        <ContactVoiceprints key={`voice-${selection.id}`} contact={selection.id} archived={selection.status === "archived"} revision={revision} changed={changed} open={openSpeech} />
      </>}
    </div>
  </>
}

export type DirectoryView = "occasions" | DirectoryKind

export function OccasionWorkspace({ view, views, revision, onChange, showRecordings, openSpeech }: {
  view: DirectoryView
  views: DirectoryView[]
  revision: number; onChange: () => void; showRecordings: (occasion: Occasion) => void; openSpeech: (speech: PlaybackLocation) => void
}) {
  const [item, setItem] = useState<Occasion>()
  const [editing, setEditing] = useState<"create" | "edit">()
  const [sceneName, setSceneName] = useState("")

  useEffect(() => {
    const controller = new AbortController()
    setSceneName("")
    if (item) void projectClient.directoryEntry("scenes", item.scene_id, controller.signal)
      .then((entry) => { if (!controller.signal.aborted) setSceneName(entry.name) }).catch(() => {})
    return () => controller.abort()
  }, [item, revision])
  function openOccasion(occasion: Occasion) {
    if (view !== "occasions") window.location.hash = "occasions"
    setItem(occasion)
    setEditing(undefined)
  }

  return <section id={view} tabIndex={-1} className="recording-archive directory-workspace" aria-labelledby="occasion-workspace-title">
    {view === "occasions" ? <>
      <DirectoryHeader label={copy[view]} create={() => setEditing("create")}>
        <DirectoryPicker label="选择场合" selected={item} load={loadOccasions} labelFor={titleOf} pick={openOccasion} revision={revision} />
      </DirectoryHeader>
      <div className="directory-panel">
        {!item && !editing && <p className="muted">选择已有场合查看录音与参与人，或新建场合来整理相关录音。</p>}
        {editing ? <OccasionForm key={editing === "edit" ? item?.id : "new"} item={editing === "edit" ? item : undefined} revision={revision}
          close={() => setEditing(undefined)} saved={(scene) => { openOccasion(scene); onChange() }} />
          : item && <div className="directory-detail">
            <div className="directory-summary"><strong>{item.title}</strong>
              <p className="muted">{[sceneName, formatRecordingDate(item.starts_at), item.ends_at ? `至 ${formatRecordingDate(item.ends_at)}` : "", item.location].filter(Boolean).join(" · ")}</p>
              {item.notes && <p>{item.notes}</p>}
            </div>
            <div className="capture-actions">
              <Button type="button" variant="outline" onClick={() => showRecordings(item)}>查看场合录音</Button>
              <Button type="button" variant="ghost" onClick={() => setEditing("edit")}>编辑场合</Button>
            </div>
            <ParticipantList key={item.id} occasion={item.id} revision={revision} changed={onChange} />
            <OccasionSpeakers key={`speakers-${item.id}`} occasion={item.id} revision={revision} />
          </div>}
      </div>
    </> : <NamedBook key={view} kind={view} revision={revision} changed={onChange}
        openOccasion={views.includes("occasions") ? openOccasion : undefined} openSpeech={openSpeech} />}
  </section>
}
