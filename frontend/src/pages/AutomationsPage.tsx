import { useState } from "react"
import { Clock, Play, Plug } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { workClient } from "@/work-client"
import { type Locale } from "@/work-i18n"

export function AutomationsPage({ locale }: { locale: Locale }) {
  const isZh = locale === "zh-CN"
  const [sweeping, setSweeping] = useState(false)
  const [sweepResult, setSweepResult] = useState("")

  async function runSweepNow() {
    setSweeping(true)
    setSweepResult("")
    try {
      const res = await workClient.sweepOverdueTodos()
      setSweepResult(isZh ? `巡检完成：发现 ${res.overdue_count} 条逾期个人待办。` : `Sweep done: ${res.overdue_count} overdue todos found.`)
    } catch (cause) {
      setSweepResult(cause instanceof Error ? cause.message : (isZh ? "巡检触发失败" : "Sweep failed"))
    } finally {
      setSweeping(false)
    }
  }

  return (
    <div className="grid gap-5" data-list-page="automations">
      <Tabs defaultValue="schedules" className="grid gap-4">
        <TabsList className="w-fit rounded-[10px] bg-card p-1 border border-border">
          <TabsTrigger value="schedules" className="rounded-lg gap-1.5 text-sm">
            <Clock className="size-4" aria-hidden="true" />
            <span>{isZh ? "定时推进 (Scheduler)" : "Schedules"}</span>
          </TabsTrigger>
          <TabsTrigger value="integrations" className="rounded-lg gap-1.5 text-sm">
            <Plug className="size-4" aria-hidden="true" />
            <span>{isZh ? "外部工具集成 (Integration)" : "Integrations"}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="schedules">
          <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
            <div className="flex items-center justify-between border-b border-border bg-secondary/60 px-5 py-3.5 text-xs font-semibold text-muted-foreground">
              <span>{isZh ? "已注册的周期任务" : "Registered Recurring Schedules"}</span>
              <span>Asia/Shanghai</span>
            </div>
            <div className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
              <div className="grid gap-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold text-foreground">
                    {isZh ? "每日逾期个人 Todo 巡检" : "Daily Overdue Personal Todo Sweep"}
                  </span>
                  <code className="rounded bg-secondary px-2 py-0.5 text-xs text-muted-foreground">
                    praxis_work.todo.daily_overdue_sweep
                  </code>
                </div>
                <p className="text-sm text-muted-foreground">
                  {isZh
                    ? "每天 09:00 执行 todo_item.sweep_overdue，检查所有已过截止时间的活跃 Todo 并写入站内通知队列（跳过重叠、错过窗口补跑 1 次）。"
                    : "Runs todo_item.sweep_overdue daily at 09:00 to scan active past-due todos and stage inbox reminders (overlap: skip, misfire: catch_up_one)."}
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <Button type="button" size="sm" variant="outline" disabled={sweeping} onClick={() => void runSweepNow()} className="gap-1.5 rounded-[10px]">
                  <Play className="size-3.5" aria-hidden="true" />
                  <span>{sweeping ? (isZh ? "巡检中…" : "Running…") : (isZh ? "立即巡检" : "Run Now")}</span>
                </Button>
                <Badge variant="outline" className="w-fit shrink-0 rounded-full border-[#137A50]/25 bg-[#137A50]/10 text-xs font-semibold text-[#137A50]">
                  {isZh ? "已启用" : "Enabled"}
                </Badge>
              </div>
            </div>
            {sweepResult && <p className="border-t border-border bg-secondary/30 px-5 py-3 text-sm text-foreground" role="status">{sweepResult}</p>}
          </section>
        </TabsContent>

        <TabsContent value="integrations">
          <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
            <div className="flex items-center justify-between border-b border-border bg-secondary/60 px-5 py-3.5 text-xs font-semibold text-muted-foreground">
              <span>{isZh ? "外部工具与 Connector 边界" : "External Tools & Connector Boundary"}</span>
              <Badge variant="outline" className="rounded-full border-[#137A50]/25 bg-[#137A50]/10 text-xs font-semibold text-[#137A50]">
                {isZh ? "Integration 模块已挂载" : "Integration Module Active"}
              </Badge>
            </div>
            <div className="grid gap-2 px-5 py-5 text-sm text-muted-foreground">
              <p className="font-semibold text-foreground">
                {isZh ? "租户级外部工具凭据与连接由 Domainry Integration 模块隔离托管" : "Tenant-scoped external tool credentials are isolated in Domainry Integration"}
              </p>
              <p>
                {isZh
                  ? "所有外部工具（Webhook、邮件、协作通知等）连接配置与 OAuth/API Key 均存储在 Integration 租户表中，先提交本地 Todo 事务再异步可靠派发并保留回执，绝不硬编码进环境变量或 model.json。"
                  : "External tool connections, OAuth tokens, and API keys live in Integration's tenant-scoped tables. Local todo state commits first before reliable async dispatch with durable receipts."}
              </p>
            </div>
          </section>
        </TabsContent>
      </Tabs>
    </div>
  )
}
