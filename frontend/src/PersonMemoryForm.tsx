import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { useDirectoryCommand } from "./DirectoryPicker"

export function PersonMemoryForm({ title, content = "", submit, saved, close }: {
  title: string
  content?: string
  submit: (content: string, key: string) => Promise<{ id: string }>
  saved: () => void
  close: () => void
}) {
  const [text, setText] = useState(content)
  const [saveCommand] = useState(() => submit)
  const [confirmed, setConfirmed] = useState(true)
  const command = useDirectoryCommand()

  async function save(event: FormEvent) {
    event.preventDefault()
    const value = text.trim()
    if (!confirmed || !value) return
    const result = await command.run(value, (key) => saveCommand(value, key))
    if (result) saved()
  }

  return <form className="directory-form" aria-label={title} onSubmit={(event) => { void save(event) }}>
    <div className="flex items-center gap-1.5">
      <h3>{title}</h3>
      <HelpTip label={title} text="长期记忆会在后续会前简报与 AI 问答中被引用，最多 800 字。" />
    </div>
    <label>记忆正文
      <Textarea value={text} maxLength={800} required rows={3} disabled={command.busy}
        onChange={(event) => setText(event.target.value)} />
    </label>
    <div className="voice-consent">
      <label><Input type="checkbox" checked={confirmed} disabled={command.busy}
        onChange={(event) => setConfirmed(event.target.checked)} />我确认将这段内容保存为长期记忆</label>
    </div>
    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
    <div className="capture-actions">
      <Button type="submit" disabled={!confirmed || !text.trim() || command.busy}>保存记忆</Button>
      <Button type="button" variant="outline" disabled={command.busy} onClick={close}>取消</Button>
    </div>
  </form>
}
