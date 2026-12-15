import { useState } from "react"
import { Button } from "@/components/ui/button"
import { RecorderIcon } from "@/components/ui/recorder-icon"
import { formatDuration, formatRecordingDate } from "@/lib/time"
import type { RecordingPage, RecordingRow } from "./project-client"

const statuses: Record<RecordingRow["status"], string> = {
  queued: "待分析", running: "分析中", succeeded: "已转录", failed: "分析失败", deleting: "删除中",
}

const dayFormat = new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "long", day: "numeric", weekday: "short" })
const clockFormat = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })

export function RecordingList({ data, selected, open }: {
  data: RecordingPage
  selected?: string
  open: (item: RecordingRow) => void
}) {
  const [search, setSearch] = useState("")
  const keyword = search.trim().toLocaleLowerCase()
  const groups = new Map<string, RecordingRow[]>()
  for (const row of data.items) {
    if (!row.title.toLocaleLowerCase().includes(keyword)) continue
    const day = dayFormat.format(row.saved_at)
    const items = groups.get(day) ?? []
    items.push(row)
    groups.set(day, items)
  }
  const today = dayFormat.format(new Date())
  const searchLabel = data.has_next || data.page > 1 ? "搜索本页录音标题" : "搜索录音标题"
  return <>
    <div className="library-tools">
      <label className="library-search">
        <RecorderIcon name="search" />
        <input type="search" aria-label={searchLabel} placeholder={searchLabel} value={search}
          onChange={event => setSearch(event.target.value)} />
      </label>
      <span>按保存时间排序</span>
    </div>
    {groups.size === 0 && <div className="archive-empty" role="status">
      {keyword ? <><p>没有匹配的录音标题</p><Button variant="outline" size="sm" onClick={() => setSearch("")}>清除搜索</Button></>
        : <><RecorderIcon name="audio" size={32} /><p>暂无录音。开始录音或上传音频后，可在这里回听和查看转录。</p></>}
    </div>}
    {Array.from(groups, ([day, items]) => <div className="library-day" key={day}>
      <h3>{day === today ? "今天" : day}</h3>
      <ul>{items.map(row => <li key={row.id}>
        <button type="button" className="library-row" aria-pressed={row.id === selected}
          aria-label={`${row.status === "deleting" ? "查看删除进度" : "打开回放"}：${row.title}`}
          onClick={() => open(row)}>
          <span className="library-symbol"><RecorderIcon name={row.source === "microphone" ? "microphone" : "audio"} size={20} /></span>
          <span className="library-file">
            <strong title={row.title}>{row.title}</strong>
            <span className="library-meta">
              <time title={`保存于 ${formatRecordingDate(row.saved_at)}`}>{clockFormat.format(row.saved_at)}</time>
              <span>{row.source === "microphone" ? "麦克风" : "上传文件"}</span>
              <span>{formatDuration(row.duration_ms)}</span>
            </span>
          </span>
          <span className="library-status" data-status={row.status}>{statuses[row.status]}</span>
          <RecorderIcon name="right" size={16} />
        </button>
      </li>)}</ul>
    </div>)}
  </>
}
