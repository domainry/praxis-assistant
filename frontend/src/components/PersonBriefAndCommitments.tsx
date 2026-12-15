import { useCallback, useEffect, useState, type FormEvent } from "react"
import { ArrowUpRight, Check, CheckCircle2, Clock, Handshake, Play, Plus, Sparkles, X } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { showErrorToast, showToast } from "@/components/ToastHost"
import type { PlaybackLocation } from "@/project-client"
import { workClient, type PersonBriefResponse } from "@/work-client"

function formatTime(ms?: number): string {
  const sec = Math.max(0, Math.floor((ms ?? 0) / 1000))
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`
}

const DIRECTION_LABEL: Record<string, string> = {
  i_promised: "我承诺的",
  they_promised: "对方承诺",
  mutual: "双方约定",
}

const CATEGORY_LABEL: Record<string, string> = {
  preference: "沟通偏好",
  commitment: "承诺事项",
  decision: "关键决策",
  key_fact: "重要事实",
}

export function PersonBriefAndCommitments({
  contactID,
  contactName,
  revision,
  onChanged,
  onOpenPlayback,
}: {
  contactID: string
  contactName: string
  revision: number
  onChanged: () => void
  onOpenPlayback: (location: PlaybackLocation) => void
}) {
  const [brief, setBrief] = useState<PersonBriefResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [busyID, setBusyID] = useState<string | null>(null)
  const [addingCommitment, setAddingCommitment] = useState(false)
  const [newTitle, setNewTitle] = useState("")
  const [newDirection, setNewDirection] = useState<"i_promised" | "they_promised" | "mutual">("i_promised")

  const load = useCallback(async () => {
    if (!contactID) return
    setLoading(true)
    try {
      const res = await workClient.getPersonBrief(contactID)
      setBrief(res)
    } catch {
      setBrief(null)
    } finally {
      setLoading(false)
    }
  }, [contactID])

  useEffect(() => {
    void load()
  }, [load, revision])

  async function handleAcceptCandidate(id: string) {
    setBusyID(id)
    try {
      await workClient.acceptMemoryCandidate(id, { contact_id: contactID })
      showToast({ kind: "success", message: "已采纳为正式人物记忆" })
      await load()
      onChanged()
    } catch (err) {
      showErrorToast(err, "采纳失败")
    } finally {
      setBusyID(null)
    }
  }

  async function handleDismissCandidate(id: string) {
    setBusyID(id)
    try {
      await workClient.dismissMemoryCandidate(id)
      showToast({ kind: "info", message: "已忽略该候选记忆" })
      await load()
    } catch (err) {
      showErrorToast(err, "忽略失败")
    } finally {
      setBusyID(null)
    }
  }

  async function handleFulfillCommitment(id: string) {
    setBusyID(id)
    try {
      await workClient.updateCommitment(id, { status: "fulfilled" })
      showToast({ kind: "success", message: "已标记为履约完成" })
      await load()
    } catch (err) {
      showErrorToast(err, "更新失败")
    } finally {
      setBusyID(null)
    }
  }

  async function handleConvertCommitmentToTodo(id: string) {
    setBusyID(id)
    try {
      const res = await workClient.convertCommitmentToTodo(id)
      showToast({ kind: "success", message: res.already_linked ? "该承诺已关联推进待办" : "已转为个人推进待办" })
      await load()
    } catch (err) {
      showErrorToast(err, "转为待办失败")
    } finally {
      setBusyID(null)
    }
  }

  async function handleCreateCommitment(e: FormEvent) {
    e.preventDefault()
    const title = newTitle.trim()
    if (!title) return
    setBusyID("create-commitment")
    try {
      await workClient.createCommitment({
        contact_id: contactID,
        direction: newDirection,
        title,
      })
      setNewTitle("")
      setAddingCommitment(false)
      showToast({ kind: "success", message: "已记录结构化承诺" })
      await load()
    } catch (err) {
      showErrorToast(err, "创建承诺失败")
    } finally {
      setBusyID(null)
    }
  }

  if (loading && !brief) {
    return (
      <div className="rounded-[16px] border border-border bg-card p-5 text-xs text-muted-foreground">
        正在聚合 {contactName} 的会前 30 秒简报与承诺台账…
      </div>
    )
  }

  if (!brief) return null

  return (
    <div className="grid gap-4">
      {/* 30-second Pre-Meeting Brief */}
      <section className="rounded-[16px] border border-primary/20 bg-gradient-to-br from-primary/[0.04] via-card to-card p-5 shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Sparkles className="size-4 text-primary" aria-hidden="true" />
            <h4 className="text-sm font-bold text-foreground">会前 30 秒简报</h4>
            <Badge variant="outline" className="rounded-full text-[11px] font-medium">
              {brief.recent_recordings.length} 场相关录音 · {brief.open_commitments.length} 项未履约承诺
            </Badge>
          </div>
          {brief.fulfilled_commitment_count > 0 && (
            <span className="text-xs text-emerald-700">已履约 {brief.fulfilled_commitment_count} 项</span>
          )}
        </div>

        <div className="mt-3.5 grid gap-3 md:grid-cols-3">
          <div className="rounded-xl border border-border/70 bg-background/80 p-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">上次聊了啥</div>
            {brief.recent_recordings.length === 0 ? (
              <p className="mt-1.5 text-xs text-muted-foreground">暂无标注到 {contactName} 的录音</p>
            ) : (
              <ul className="mt-1.5 grid gap-1.5">
                {brief.recent_recordings.slice(0, 3).map((r) => (
                  <li key={r.id}>
                    <button
                      type="button"
                      onClick={() => onOpenPlayback({ recording_id: r.id, start_ms: 0 })}
                      className="flex w-full items-center justify-between gap-2 text-left text-xs font-medium text-foreground hover:text-primary"
                    >
                      <span className="truncate">{r.title || "未命名录音"}</span>
                      <ArrowUpRight className="size-3 shrink-0 text-muted-foreground" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="rounded-xl border border-border/70 bg-background/80 p-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">沟通偏好与背景</div>
            {brief.communication_preferences.length === 0 ? (
              <p className="mt-1.5 text-xs text-muted-foreground">暂无记录，可在编辑备注或录音记忆中补充</p>
            ) : (
              <ul className="mt-1.5 grid gap-1 text-xs text-foreground">
                {brief.communication_preferences.slice(0, 3).map((p, idx) => (
                  <li key={idx} className="line-clamp-2">• {p}</li>
                ))}
              </ul>
            )}
          </div>

          <div className="rounded-xl border border-border/70 bg-background/80 p-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">关联推进待办</div>
            {brief.related_todos.length === 0 ? (
              <p className="mt-1.5 text-xs text-muted-foreground">当前无进行中的关联待办</p>
            ) : (
              <ul className="mt-1.5 grid gap-1.5 text-xs text-foreground">
                {brief.related_todos.slice(0, 3).map((t) => (
                  <li key={t.id} className="flex items-start justify-between gap-2">
                    <span className="line-clamp-1 font-medium">{t.title}</span>
                    {t.status === "blocked" && (
                      <Badge variant="outline" className="shrink-0 border-amber-500/40 bg-amber-500/10 text-[10px] text-amber-800">阻塞</Badge>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </section>

      {/* Structured Commitments & Fulfillment Ledger */}
      <section className="rounded-[16px] border border-border bg-card p-5 shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Handshake className="size-4 text-primary" aria-hidden="true" />
            <h4 className="text-sm font-bold text-foreground">承诺与履约跟踪</h4>
            <Badge variant="secondary" className="rounded-full text-[11px]">{brief.open_commitments.length} 项待履约</Badge>
          </div>
          <Button type="button" variant="outline" size="sm" className="h-7 gap-1 rounded-lg text-xs" onClick={() => setAddingCommitment((v) => !v)}>
            <Plus className="size-3.5" />
            <span>记录承诺</span>
          </Button>
        </div>

        {addingCommitment && (
          <form onSubmit={handleCreateCommitment} className="mt-3 flex flex-wrap items-center gap-2 rounded-xl border border-border bg-secondary/30 p-3">
            <select
              value={newDirection}
              onChange={(e) => setNewDirection(e.target.value as "i_promised" | "they_promised" | "mutual")}
              className="h-8 rounded-lg border border-input bg-background px-2 text-xs"
            >
              <option value="i_promised">我承诺的</option>
              <option value="they_promised">对方承诺</option>
              <option value="mutual">双方约定</option>
            </select>
            <Input
              value={newTitle}
              onChange={(e) => setNewTitle(e.target.value)}
              placeholder={`输入与 ${contactName} 的具体承诺事项…`}
              className="h-8 min-w-[220px] flex-1 text-xs"
            />
            <Button type="submit" size="sm" className="h-8 rounded-lg text-xs" disabled={busyID === "create-commitment" || !newTitle.trim()}>
              保存
            </Button>
          </form>
        )}

        {brief.open_commitments.length === 0 ? (
          <p className="mt-3 text-xs text-muted-foreground">当前没有未履约承诺；在录音标注说话人或点击「记录承诺」后会自动沉淀到此台账。</p>
        ) : (
          <ul className="mt-3 grid gap-2.5">
            {brief.open_commitments.map((c) => (
              <li key={c.id} className="flex flex-wrap items-start justify-between gap-3 rounded-xl border border-border/80 bg-secondary/20 px-3.5 py-3">
                <div className="grid min-w-0 flex-1 gap-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant="outline" className="rounded-full text-[10px]">
                      {DIRECTION_LABEL[c.direction] ?? c.direction}
                    </Badge>
                    {c.is_overdue && (
                      <Badge variant="outline" className="rounded-full border-rose-500/40 bg-rose-500/10 text-[10px] text-rose-700">
                        <Clock className="mr-0.5 size-2.5" />
                        已逾期
                      </Badge>
                    )}
                    <span className="text-sm font-medium text-foreground">{c.title}</span>
                  </div>
                  {c.quote && c.quote !== c.title && (
                    <p className="text-xs text-muted-foreground">原话：“{c.quote}”</p>
                  )}
                  {c.recording_id && (
                    <button
                      type="button"
                      onClick={() => onOpenPlayback({ recording_id: c.recording_id!, start_ms: c.start_ms ?? 0, segment_id: c.segment_id })}
                      className="inline-flex w-fit items-center gap-1 text-[11px] font-medium text-primary hover:underline"
                    >
                      <Play className="size-3" />
                      <span>{c.recording_title || "原声证据"} · {formatTime(c.start_ms)}</span>
                    </button>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  {!c.linked_todo_id && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="h-7 rounded-lg text-xs"
                      disabled={busyID === c.id}
                      onClick={() => void handleConvertCommitmentToTodo(c.id)}
                    >
                      转为推进
                    </Button>
                  )}
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-7 gap-1 rounded-lg border-emerald-600/30 text-xs text-emerald-700 hover:bg-emerald-50"
                    disabled={busyID === c.id}
                    onClick={() => void handleFulfillCommitment(c.id)}
                  >
                    <CheckCircle2 className="size-3.5" />
                    <span>已履约</span>
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* Persisted Pending Candidate Memories (only shown when there are pending items) */}
      {brief.pending_candidates.length > 0 && (
        <section className="rounded-[16px] border border-amber-500/30 bg-amber-500/[0.04] p-5">
          <div className="flex items-center justify-between gap-2">
            <h4 className="text-sm font-bold text-foreground">待确认候选记忆（自动沉淀）</h4>
            <Badge variant="outline" className="rounded-full border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-800">
              {brief.pending_candidates.length} 条待确认
            </Badge>
          </div>
          <ul className="mt-3 grid gap-2">
            {brief.pending_candidates.map((cand) => (
              <li key={cand.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border/70 bg-card px-3.5 py-2.5">
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <div className="flex items-center gap-1.5">
                    <Badge variant="secondary" className="rounded-full text-[10px]">
                      {CATEGORY_LABEL[cand.category] ?? cand.category}
                    </Badge>
                    <span className="text-xs font-medium text-foreground">{cand.content}</span>
                  </div>
                  {cand.recording_id && (
                    <button
                      type="button"
                      onClick={() => onOpenPlayback({ recording_id: cand.recording_id, start_ms: cand.start_ms, segment_id: cand.segment_id })}
                      className="inline-flex w-fit items-center gap-1 text-[11px] text-primary hover:underline"
                    >
                      <Play className="size-2.5" />
                      <span>{cand.recording_title || "回放原声"} · {formatTime(cand.start_ms)}</span>
                    </button>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <Button type="button" size="sm" className="h-7 gap-1 rounded-lg text-xs" disabled={busyID === cand.id} onClick={() => void handleAcceptCandidate(cand.id)}>
                    <Check className="size-3.5" />
                    <span>采纳</span>
                  </Button>
                  <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 rounded-lg text-xs text-muted-foreground" disabled={busyID === cand.id} onClick={() => void handleDismissCandidate(cand.id)}>
                    <X className="size-3.5" />
                    <span>忽略</span>
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
