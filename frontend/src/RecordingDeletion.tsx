import { useState } from "react"
import { Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useDeletionProgress } from "@/lib/deletion-progress"
import { useDirectoryCommand } from "./DirectoryPicker"
import { projectClient } from "./project-client"

export function RecordingDeletion({ id, title, pending, requested, completed }: {
  id: string
  title?: string
  pending: boolean
  requested: (id: string) => void
  completed: (id: string) => void
}) {
  const [confirming, setConfirming] = useState(false)
  const command = useDirectoryCommand()
  const progress = useDeletionProgress(pending ? id : undefined, projectClient.recordingDeletion, completed, projectClient.resumeRecordingDeletion)

  async function remove() {
    const receipt = await command.run(id, (key) => projectClient.deleteRecording(id, key))
    if (receipt?.status === "complete") completed(id)
    else if (receipt?.status === "deleting") {
      if (!pending && receipt.recording_id === id) progress.watchConfirmed(id)
      requested(id)
      if (pending) progress.reload()
    }
  }

  if (pending) return <div className="capture-feedback">
    <p role="status">{progress.phase === "unavailable" ? "暂时无法读取录音的清理进度。" :
      progress.phase === "resuming" ? "录音清理暂时停滞，正在自动重试。" :
      progress.phase === "retry" ? "录音清理长时间未完成，可以重试。" : "正在清理录音和关联数据。"}</p>
    {command.error && <p role="alert">{command.error}</p>}
    {progress.phase === "retry" &&
      <Button type="button" variant="outline" size="sm" disabled={command.busy} onClick={() => { void remove() }}>重试清理</Button>}
  </div>
  if (!confirming) return <Button type="button" variant="ghost" size="sm"
    className="text-destructive hover:bg-destructive/5 hover:text-destructive" onClick={() => setConfirming(true)}>
    <Trash2 aria-hidden="true" />删除录音
  </Button>

  return <section className="directory-form border-destructive/20 bg-destructive/5" aria-label="确认删除录音">
    <h3 className="flex items-center gap-2 text-destructive"><Trash2 size={16} aria-hidden="true" />确认删除录音？</h3>
    <p>永久删除「{title}」的音频、转录、分析任务和关联的记忆与笔记条目。已登记且授权有效的声纹会保留用于比对，无法再回听原音。删除后无法恢复。</p>
    {command.error && <p role="alert">{command.error}</p>}
    <div className="capture-actions">
      <Button type="button" variant="outline" size="sm" disabled={command.busy} onClick={() => setConfirming(false)}>取消</Button>
      <Button type="button" variant="destructive" size="sm" disabled={command.busy} onClick={() => { void remove() }}>确认永久删除</Button>
    </div>
  </section>
}
