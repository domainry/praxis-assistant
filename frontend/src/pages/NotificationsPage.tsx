import { Bell, CheckCircle2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { type Locale } from "@/work-i18n"

export function NotificationsPage({ locale }: { locale: Locale }) {
  const isZh = locale === "zh-CN"

  const rules = [
    {
      key: "praxis_work.todo.blocked",
      title: isZh ? "个人 Todo 进入阻塞态" : "Personal Todo Blocked",
      desc: isZh ? "当用户或 Work Agent 将任意 Todo 推进为「已阻塞」时，事务内自动暂存站内提醒（5 分钟去重窗口）。" : "Automatically stages an in-app inbox alert inside the transaction when a todo transitions to Blocked (5m dedupe window).",
      severity: isZh ? "警告" : "Warning",
    },
    {
      key: "praxis_work.todo.overdue",
      title: isZh ? "每日个人 Todo 逾期巡检" : "Daily Overdue Todo Sweep",
      desc: isZh ? "每日 09:00（Asia/Shanghai）由 Scheduler 触发巡检，对已过截止时间的未完成 Todo 发送站内提醒。" : "Triggered daily at 09:00 (Asia/Shanghai) by Scheduler for incomplete personal todos past their due time.",
      severity: isZh ? "警告" : "Warning",
    },
  ]

  return (
    <div className="grid gap-5" data-list-page="notifications">
      <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
        <div className="flex items-center justify-between border-b border-border bg-secondary/60 px-5 py-3.5">
          <div className="flex items-center gap-2">
            <Bell className="size-4 text-primary" aria-hidden="true" />
            <h2 className="text-sm font-semibold text-foreground">{isZh ? "站内通知规则与提醒收件箱" : "In-App Notification Rules & Inbox"}</h2>
          </div>
          <Badge variant="outline" className="rounded-full border-[#137A50]/25 bg-[#137A50]/10 text-xs font-semibold text-[#137A50]">
            {isZh ? "Notification 模块已启用" : "Notification Module Active"}
          </Badge>
        </div>

        <div className="divide-y divide-border">
          {rules.map((rule) => (
            <div key={rule.key} className="flex flex-col gap-2 px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
              <div className="grid gap-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold text-foreground">{rule.title}</span>
                  <code className="rounded bg-secondary px-2 py-0.5 text-xs text-muted-foreground">{rule.key}</code>
                </div>
                <p className="text-sm text-muted-foreground">{rule.desc}</p>
              </div>
              <Badge variant="outline" className="w-fit shrink-0 rounded-full border-[#A15C08]/25 bg-[#A15C08]/10 text-xs font-semibold text-[#A15C08]">
                {rule.severity}
              </Badge>
            </div>
          ))}
        </div>

        <div className="flex items-center gap-2.5 border-t border-border bg-secondary/30 px-5 py-4 text-sm text-muted-foreground">
          <CheckCircle2 className="size-4 shrink-0 text-[#137A50]" aria-hidden="true" />
          <span>{isZh ? "所有已触发的站内通知均由 Domainry Notification 模块持久化与去重投递。" : "Triggered inbox items are persisted and deduplicated by the Domainry Notification module."}</span>
        </div>
      </section>
    </div>
  )
}
