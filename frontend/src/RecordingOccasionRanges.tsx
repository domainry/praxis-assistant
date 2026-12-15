import { useCallback, useState, type FormEvent } from "react"
import { Scissors } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { formatDuration } from "@/lib/time"
import { DirectoryPagination, DirectoryPicker, loadOccasions, useDirectoryCommand, useDirectoryPage } from "./DirectoryPicker"
import { RecordingInfoRow } from "./RecordingInfoRow"
import { projectClient, type Occasion, type OccasionRange, type OccasionRangeEdit, type RecordingRow } from "./project-client"

type RangeForm = {
  id?: string
  occasion?: Pick<Occasion, "id" | "title">
  start: string
  end: string
}

function formatBoundary(ms: number) {
  return `${formatDuration(ms, true)}.${String(ms % 1000).padStart(3, "0")}`
}

export function RecordingOccasionRanges({ item, playhead, ready, revision, changed, seek }: {
  item: RecordingRow
  playhead: number
  ready: boolean
  revision: number
  changed: () => void
  seek: (ms: number) => void
}) {
  const [page, setPage] = useState(1)
  const [form, setForm] = useState<RangeForm>()
  const [formError, setFormError] = useState("")
  const command = useDirectoryCommand()
  const load = useCallback((page: number, _search: string, signal: AbortSignal) =>
    projectClient.occasionRanges(item.id, page, signal), [item.id])
  const list = useDirectoryPage(load, page, "", revision)

  function openForm(range?: OccasionRange) {
    setFormError("")
    setForm(range ? {
      id: range.id, occasion: { id: range.occasion_id, title: range.title },
      start: String(range.start_ms / 1000), end: String(range.end_ms / 1000),
    } : { start: String(Math.round(playhead) / 1000), end: "" })
  }

  async function save(input: OccasionRangeEdit) {
    const saved = await command.run(JSON.stringify(input), (key) => projectClient.editOccasionRange(item.id, input, key))
    if (!saved) return
    setForm(undefined)
    setFormError("")
    setPage(1)
    changed()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!form) return
    const startMS = Math.round(Number(form.start) * 1000)
    const endMS = Math.round(Number(form.end) * 1000)
    if (!form.occasion || !form.start || !form.end || !Number.isSafeInteger(startMS) || !Number.isSafeInteger(endMS) ||
        startMS < 0 || endMS <= startMS || endMS > item.duration_ms) {
      setFormError("请选择标签并填写片段的起止时间。")
      return
    }
    setFormError("")
    void save({ range_id: form.id, occasion_id: form.occasion.id, start_ms: startMS, end_ms: endMS })
  }

  return <RecordingInfoRow icon={Scissors} title="片段标签"
    description="未单独标记的片段沿用录音标签"
    action={!form && list.value && <Button size="sm" variant="outline" onClick={() => openForm()}>添加片段标签</Button>}>
    {list.error ? <p className="capture-feedback" role="alert">{list.error} <Button size="sm" variant="outline" onClick={list.reload}>重试</Button></p>
      : !list.value ? <p className="muted" role="status">正在读取片段标签…</p>
      : <>
        {list.value.items.length > 0 && <ul className="recording-range-list">
          {list.value.items.map((range) => <li key={range.id}>
            <div className="min-w-0">
              <strong>{range.title}</strong>
              <p className="text-xs tabular-nums text-muted-foreground">{formatBoundary(range.start_ms)} – {formatBoundary(range.end_ms)}</p>
            </div>
            <div className="capture-actions">
              <Button size="sm" variant="ghost" disabled={!ready} onClick={() => seek(range.start_ms)}>定位起点</Button>
              <Button size="sm" variant="ghost" disabled={command.busy} onClick={() => openForm(range)}>编辑区间</Button>
              <Button size="sm" variant="ghost" disabled={command.busy} onClick={() => { void save({ range_id: range.id, remove: true }) }}>移除区间</Button>
            </div>
          </li>)}
        </ul>}
        <DirectoryPagination page={page} hasNext={list.value.has_next} label="片段标签分页" change={setPage} />
      </>}
    {form && <form className="directory-form" onSubmit={submit}>
      <DirectoryPicker label="选择片段标签" selected={form.occasion} load={loadOccasions} labelFor={(entry) => entry.title}
        revision={revision} disabled={command.busy} pick={(occasion) => setForm({ ...form, occasion })} />
      <div className="directory-form-row">
        {(["start", "end"] as const).map((field) => <div key={field} className="grid min-w-0 gap-2">
          <label>{field === "start" ? "开始时间（秒）" : "结束时间（秒）"}
            <Input type="number" min="0" max={item.duration_ms / 1000} step="0.001" required value={form[field]} disabled={command.busy}
              onChange={(event) => setForm({ ...form, [field]: event.target.value })} />
          </label>
          <Button className="justify-self-start" type="button" size="sm" variant="ghost" disabled={!ready || command.busy}
            onClick={() => setForm({ ...form, [field]: String(Math.round(playhead) / 1000) })}>
            {field === "start" ? "用回放位置设为开始" : "用回放位置设为结束"}
          </Button>
        </div>)}
      </div>
      <div className="capture-actions">
        <Button type="submit" size="sm" disabled={command.busy}>保存区间</Button>
        <Button type="button" size="sm" variant="ghost" disabled={command.busy} onClick={() => { setForm(undefined); setFormError("") }}>取消</Button>
      </div>
    </form>}
    {(formError || command.error) && <p className="capture-feedback" role="alert">{formError || command.error}</p>}
  </RecordingInfoRow>
}
