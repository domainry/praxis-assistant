import { useCallback, useId, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { DirectoryPicker, nameOf, useDirectoryCommand } from "./DirectoryPicker"
import { projectClient, type DirectoryEntry, type NoteEntry, type NoteFields, type NoteKind } from "./project-client"

export const noteKindLabels: Record<NoteKind, string> = { discussion: "内容要点", decision: "决策", task: "待办" }

function dueField(value?: number) {
  if (!value) return ""
  const local = new Date(value)
  return new Date(value - local.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

export function NoteEntryForm({ recording, entry, revision, submit, saved, close }: {
  recording: string
  entry?: NoteEntry
  revision: number
  submit: (kind: NoteKind, fields: NoteFields, key: string) => Promise<{ id: string }>
  saved: () => void
  close: () => void
}) {
  const [kind, setKind] = useState<NoteKind>(entry?.kind ?? "discussion")
  const [text, setText] = useState(entry?.text ?? "")
  const [due, setDue] = useState(dueField(entry?.due_at))
  const [assignee, setAssignee] = useState<DirectoryEntry | undefined>(() => entry?.assignee_id && entry.assignee_name
    ? { id: entry.assignee_id, name: entry.assignee_name } : undefined)
  const [confirmed, setConfirmed] = useState(true)
  const [saveCommand] = useState(() => submit)
  const dueID = useId()
  const command = useDirectoryCommand()
  const load = useCallback((page: number, search: string, signal: AbortSignal) =>
    projectClient.noteAssignees(recording, page, search, signal), [recording])
  const title = entry ? (entry.status === "draft" ? "确认笔记草稿" : "修改笔记条目") : "添加笔记草稿"

  async function save(event: FormEvent) {
    event.preventDefault()
    if (!text.trim() || (entry && !confirmed)) return
    const fields: NoteFields = { text: text.trim() }
    if (kind === "task") {
      if (assignee) fields.assignee_id = assignee.id
      if (due) fields.due_at = new Date(due).getTime()
    }
    const result = await command.run(JSON.stringify([kind, fields]), (key) => saveCommand(kind, fields, key))
    if (result) saved()
  }

  return <form className="directory-form" aria-label={title} onSubmit={(event) => { void save(event) }}>
    <h3>{title}</h3>
    {!entry && <div className="capture-actions" role="group" aria-label="条目类型">
      {(Object.entries(noteKindLabels) as [NoteKind, string][]).map(([key, label]) =>
        <Button key={key} type="button" size="sm" variant={key === kind ? "secondary" : "outline"} aria-pressed={key === kind}
          disabled={command.busy} onClick={() => setKind(key)}>{label}</Button>)}
    </div>}
    <label>条目正文
      <Textarea value={text} maxLength={1200} required rows={3} disabled={command.busy}
        onChange={(event) => setText(event.target.value)} />
    </label>
    {kind === "task" && <div className="directory-form-row">
      <DirectoryPicker label="选择负责人" load={load} labelFor={nameOf} selected={assignee} revision={revision} disabled={command.busy}
        pick={setAssignee} clear={() => setAssignee(undefined)} />
      <div className="grid min-w-0 gap-2">
        <div className="flex items-center gap-1">
          <label htmlFor={dueID} className="text-sm font-medium">截止时间</label>
          <HelpTip label="截止时间" text="按本地时区解析并保存为待办截止时间，选填。" />
        </div>
        <Input id={dueID} type="datetime-local" value={due} disabled={command.busy}
          onChange={(event) => setDue(event.target.value)} />
      </div>
    </div>}
    {entry && <div className="voice-consent">
      <label><Input type="checkbox" checked={confirmed} disabled={command.busy}
        onChange={(event) => setConfirmed(event.target.checked)} />我已核对内容和来源，确认保存</label>
    </div>}
    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
    <div className="capture-actions">
      <Button type="submit" disabled={!text.trim() || command.busy || (!!entry && !confirmed)}>{entry ? "确认保存" : "保存草稿"}</Button>
      <Button type="button" variant="outline" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
