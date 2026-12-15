import { useCallback, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { formatRecordingDate } from "@/lib/time"
import { contactLabel, DirectoryPicker, loadContacts, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { projectClient, type DirectoryEntry, type SpeakerInput, type TranscriptSegment, type VoiceprintPage } from "./project-client"

const authorized = (page: VoiceprintPage) => (page.authorized_at ?? 0) > 0

function ConsentCheckbox({ disabled }: { disabled: boolean }) {
  return <label><Input type="checkbox" name="grant_voiceprint" defaultChecked disabled={disabled} />
    我已取得此人的声纹登记授权</label>
}

function ExistingConsent({ contact, revision, disabled }: { contact: string; revision: number; disabled: boolean }) {
  const load = useCallback((_page: number, _search: string, signal: AbortSignal) =>
    projectClient.contactVoiceConsent(contact, signal), [contact])
  const { value, error, reload } = useDirectoryPage(load, 1, "", revision, true, { refreshWhile: authorized })
  if (error) return <div className="capture-feedback" role="alert">
    <span>暂时无法读取声纹授权，仍可保存人物标注。</span>
    <Button type="button" variant="outline" disabled={disabled} onClick={reload}>重新读取授权</Button>
  </div>
  if (!value) return <p className="muted" role="status">正在核对声纹授权…</p>
  if (value.authorized_at && value.authorized_at > 0) {
    return <p role="status">声纹已授权 · {formatRecordingDate(value.authorized_at)}</p>
  }
  return <ConsentCheckbox key={value.consent_epoch} disabled={disabled} />
}

export function SpeakerLabelForm({ recording, segment, revision, close, saved, reload, onPreview }: {
  recording: string
  segment: TranscriptSegment
  revision: number
  close: () => void
  saved: () => void
  reload: () => void
  onPreview?: () => void
}) {
  const [contact, setContact] = useState<DirectoryEntry | undefined>(() => segment.contact_id && segment.contact_name
    ? { id: segment.contact_id, name: segment.contact_name, status: segment.contact_status } : undefined)
  const [name, setName] = useState("")
  const [baseline] = useState(() => ({ id: segment.id, label: segment.speaker_local_id ?? "", revision: segment.assignment_revision }))
  const command = useDirectoryCommand()
  const archived = contact?.status === "archived"

  async function save(clear: boolean, consent = false) {
    if (clear ? !baseline.label : archived) return
    const input: SpeakerInput = { segment_id: baseline.id, expected_speaker: baseline.label || undefined, expected_revision: baseline.revision }
    if (!clear) {
      if (contact) input.contact_id = contact.id
      else if (name.trim()) input.contact_name = name.trim()
      else return
      if (consent) input.grant_voiceprint = true
    }
    const result = await command.run(JSON.stringify(input), (key) => projectClient.labelSpeaker(recording, input, key))
    if (result) saved()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void save(false, new FormData(event.currentTarget).has("grant_voiceprint"))
  }

  return <form className="directory-form" aria-label="标注说话人" onSubmit={submit}>
    {onPreview && <div className="capture-actions">
      <Button type="button" size="sm" variant="outline" onClick={onPreview}>▶ 听 3 秒原声</Button>
    </div>}
    <DirectoryPicker label="选择已有联系人" selected={contact} load={loadContacts} labelFor={contactLabel} revision={revision}
      disabled={command.busy} pick={setContact} clear={() => setContact(undefined)} />
    {!contact && <label>新联系人姓名<Input maxLength={120} value={name} onChange={(event) => setName(event.target.value)} disabled={command.busy} /></label>}
    {!archived && <div className="voice-consent">
      <div className="flex flex-wrap items-center gap-1.5">
        {contact ? <ExistingConsent key={contact.id} contact={contact.id} revision={revision} disabled={command.busy} />
          : <ConsentCheckbox disabled={command.busy} />}
        <HelpTip
          label="声纹授权"
          text={`${baseline.label ? "身份标注应用于本录音的同一说话人。" : "身份只标注到当前这段发言。"}保存时如已授权，系统会从当前录音自动选段登记声纹。可在联系人详情撤销授权。`}
        />
      </div>
    </div>}
    {command.error && <div className="capture-feedback" role="alert"><span>{command.error}</span>
      <Button type="button" size="sm" variant="outline" onClick={reload}>重新读取标注</Button>
    </div>}
    <div className="capture-actions">
      <Button type="submit" disabled={command.busy || archived || (!contact && !name.trim())}>保存标注</Button>
      {segment.contact_id && <Button type="button" variant="ghost" disabled={command.busy} onClick={() => { void save(true) }}>清除标注</Button>}
      <Button type="button" variant="outline" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
