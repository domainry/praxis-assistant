import { useEffect, useState } from "react"
import { Tag, X } from "lucide-react"
import { DirectoryPicker, loadOccasions, titleOf, useDirectoryCommand } from "./DirectoryPicker"
import { RecordingInfoRow } from "./RecordingInfoRow"
import { projectClient, type Occasion, type RecordingRow } from "./project-client"

export function useRecordingTag(id: string | undefined, tags: Occasion[], revision: number) {
  const listed = tags.find(tag => tag.id === id)
  const [extra, setExtra] = useState<Occasion>()
  const [loadError, setLoadError] = useState("")
  useEffect(() => {
    setLoadError("")
    if (!id || listed) return
    const controller = new AbortController()
    void projectClient.occasion(id, controller.signal)
      .then(value => { if (!controller.signal.aborted) setExtra(value) })
      .catch(() => { if (!controller.signal.aborted) setLoadError("暂时无法读取录音标签。") })
    return () => controller.abort()
  }, [id, listed, revision])
  return { title: listed?.title ?? (id && extra?.id === id ? extra.title : undefined), loadError }
}

export function RecordingOccasion({ item, tag, revision, changed }: {
  item: RecordingRow; tag: ReturnType<typeof useRecordingTag>; revision: number; changed: (recording: string, occasion: string) => void
}) {
  const command = useDirectoryCommand()

  async function assign(id: string) {
    const saved = await command.run(JSON.stringify([item.id, id]), (key) => projectClient.assignOccasion(item.id, id, key))
    if (saved) changed(item.id, id)
  }

  return <RecordingInfoRow icon={Tag} title="录音标签"
    description={item.occasion_id ? <span className="recording-info-tag">
      <span role="status">{tag.title ?? (tag.loadError || "正在读取标签…")}</span>
      <button type="button" aria-label="移除标签" title="移除标签" disabled={command.busy} onClick={() => { void assign("") }}>
        <X size={14} aria-hidden="true" />
      </button>
    </span> : <span role="status">暂无标签</span>}
    action={<DirectoryPicker label="选择标签" load={loadOccasions} labelFor={titleOf}
      revision={revision} disabled={command.busy} pick={(value) => { void assign(value.id) }} />}>
    {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
  </RecordingInfoRow>
}
