import { Activity, AlertCircle, CheckCircle2, Clock, RefreshCw, Smartphone } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { ComponentHealth, ProjectStatus } from "@/project-client"

const COMPONENT_LABELS: Record<string, string> = {
  database: "数据库",
  audio_storage: "音频存储",
  transcoder: "转码工具 (ffmpeg)",
  asr: "语音转录 (ASR)",
  diarization: "说话人分离",
  voiceprint: "三语声纹",
  note_model: "录音整理模型",
  agent: "Work Agent",
}

function StatusIcon({ status }: { status: string }) {
  if (status === "ready") return <CheckCircle2 className="size-3.5 shrink-0 text-emerald-600" aria-hidden="true" />
  if (status === "loading") return <Clock className="size-3.5 shrink-0 text-amber-600" aria-hidden="true" />
  if (status === "unconfigured") return <AlertCircle className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
  return <AlertCircle className="size-3.5 shrink-0 text-destructive" aria-hidden="true" />
}

export function SystemHealthButton({
  status,
  showDevices,
  onRefresh,
  onOpenDevices,
}: {
  status?: ProjectStatus
  showDevices: boolean
  onRefresh: () => void
  onOpenDevices: () => void
}) {
  const entries = Object.entries(status?.components ?? {}) as Array<[string, ComponentHealth]>
  const readyCount = entries.filter(([, c]) => c.status === "ready").length
  const failedCount = entries.filter(([, c]) => c.status === "failed").length

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label="系统健康状态"
          className="h-9 gap-1.5 rounded-full px-3 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
        >
          <Activity className={`size-4 shrink-0 ${failedCount > 0 ? "text-amber-600" : "text-emerald-600"}`} aria-hidden="true" />
          <span className="hidden sm:inline">状态</span>
          {entries.length > 0 && (
            <span className="text-[11px] tabular-nums text-muted-foreground">
              {readyCount}/{entries.length}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" side="bottom" sideOffset={8} className="w-80 p-0">
        <div className="flex items-center justify-between border-b border-border px-4 py-3">
          <strong className="text-xs font-bold text-foreground">系统能力状态</strong>
          <Button type="button" variant="ghost" size="icon" className="size-7" aria-label="刷新状态" onClick={onRefresh}>
            <RefreshCw className="size-3.5" />
          </Button>
        </div>
        <div className="divide-y divide-border">
          {entries.length === 0 ? (
            <p className="px-4 py-4 text-xs text-muted-foreground">正在读取分项状态…</p>
          ) : (
            entries.map(([key, item]) => (
              <div key={key} className="grid gap-0.5 px-4 py-2.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 font-semibold text-foreground">
                    <StatusIcon status={item.status} />
                    <span>{COMPONENT_LABELS[key] ?? key}</span>
                  </span>
                  <span className="text-[11px] text-muted-foreground">
                    {item.status === "ready" ? "就绪" : item.status === "loading" ? "加载中" : item.status === "unconfigured" ? "未配置" : "异常"}
                  </span>
                </div>
                {item.detail && <p className="text-[11px] text-muted-foreground">{item.detail}</p>}
                {item.status !== "ready" && item.recovery && (
                  <p className="text-[11px] text-amber-800">恢复：{item.recovery}</p>
                )}
              </div>
            ))
          )}
        </div>
        {showDevices && (
          <div className="border-t border-border p-2.5">
            <Button type="button" variant="outline" size="sm" className="h-8 w-full justify-start gap-2 rounded-lg text-xs" onClick={onOpenDevices}>
              <Smartphone className="size-3.5" aria-hidden="true" />
              <span>管理录音硬件设备</span>
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
