import { useCallback, useEffect, useState, type FormEvent } from "react"
import { Archive, Pencil, Plus, RefreshCw, Search, Trash2, Users } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { HelpTip } from "@/components/ui/HelpTip"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { showErrorToast, showToast } from "@/components/ToastHost"
import { ContactMemories } from "@/ContactMemories"
import { ContactVoiceprints } from "@/ContactVoiceprints"
import { PersonBriefAndCommitments } from "@/components/PersonBriefAndCommitments"
import { projectClient, type DirectoryEntry, type PlaybackLocation } from "@/project-client"
import { VoiceprintLibrary } from "@/VoiceprintLibrary"

const AVATAR_TONES = [
  "bg-blue-600/12 text-blue-700 border-blue-600/20",
  "bg-teal-600/12 text-teal-700 border-teal-600/20",
  "bg-amber-600/12 text-amber-700 border-amber-600/20",
  "bg-violet-600/12 text-violet-700 border-violet-600/20",
  "bg-rose-600/12 text-rose-700 border-rose-600/20",
]

function initialsOf(name: string): string {
  const trimmed = name.trim()
  if (!trimmed) return "?"
  const parts = trimmed.split(/\s+/)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase()
}

export function PeoplePage({
  view = "people",
  initialContactID,
  onOpenPlayback,
}: {
  view?: "people" | "voiceprints"
  initialContactID?: string
  onOpenPlayback: (location: PlaybackLocation) => void
}) {
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [hasNext, setHasNext] = useState(false)
  const [contacts, setContacts] = useState<DirectoryEntry[]>([])
  const [selectedID, setSelectedID] = useState<string>(initialContactID ?? "")
  const [loading, setLoading] = useState(true)
  const [revision, setRevision] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [editingContact, setEditingContact] = useState<DirectoryEntry | null>(null)
  const [newName, setNewName] = useState("")
  const [newNotes, setNewNotes] = useState("")
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState("")
  const [actionBusy, setActionBusy] = useState(false)

  const loadContacts = useCallback(async (signal?: AbortSignal) => {
    setLoading(true)
    try {
      const res = await projectClient.directory("contacts", page, search.trim(), signal)
      if (signal?.aborted) return
      const items = res.items ?? []
      setContacts(items)
      setHasNext(Boolean(res.has_next))
      setSelectedID((prev) => {
        if (prev && items.some((c) => c.id === prev)) return prev
        return items[0]?.id ?? ""
      })
    } catch (cause) {
      if (!signal?.aborted) {
        showErrorToast(cause, "暂时无法读取人物列表。")
      }
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }, [page, search])

  useEffect(() => {
    if (initialContactID) setSelectedID(initialContactID)
  }, [initialContactID])

  useEffect(() => {
    const controller = new AbortController()
    void loadContacts(controller.signal)
    return () => controller.abort()
  }, [loadContacts, revision])

  const selected = contacts.find((c) => c.id === selectedID) ?? contacts[0]

  function openCreateDialog() {
    setEditingContact(null)
    setNewName("")
    setNewNotes("")
    setCreateError("")
    setCreateOpen(true)
  }

  function openEditDialog(contact: DirectoryEntry) {
    setEditingContact(contact)
    setNewName(contact.name)
    setNewNotes(contact.notes ?? "")
    setCreateError("")
    setCreateOpen(true)
  }

  async function handleArchiveContact(contact: DirectoryEntry) {
    setActionBusy(true)
    try {
      await projectClient.archiveContact(contact.id, crypto.randomUUID())
      showToast({ kind: "success", message: `已停用联系人「${contact.name}」` })
      setRevision((v) => v + 1)
    } catch (cause) {
      showErrorToast(cause, "停用联系人失败")
    } finally {
      setActionBusy(false)
    }
  }

  async function handleDeleteContact(contact: DirectoryEntry) {
    if (typeof window !== "undefined" && !window.confirm(`确定要删除联系人「${contact.name}」吗？其关联声纹与引用将同步清理。`)) {
      return
    }
    setActionBusy(true)
    try {
      await projectClient.deleteContact(contact.id, crypto.randomUUID())
      showToast({ kind: "success", message: `已提交删除联系人「${contact.name}」` })
      setSelectedID("")
      setRevision((v) => v + 1)
    } catch (cause) {
      showErrorToast(cause, "删除联系人失败")
    } finally {
      setActionBusy(false)
    }
  }

  async function handleCreateContact(event: FormEvent) {
    event.preventDefault()
    const trimmed = newName.trim()
    if (!trimmed) {
      setCreateError("请输入联系人姓名")
      return
    }
    setCreating(true)
    setCreateError("")
    try {
      const saved = await projectClient.saveDirectory(
        "contacts",
        editingContact?.id,
        { name: trimmed, notes: newNotes.trim() || undefined },
        crypto.randomUUID(),
      )
      setCreateOpen(false)
      setEditingContact(null)
      setNewName("")
      setNewNotes("")
      setSelectedID(saved.id)
      setRevision((v) => v + 1)
    } catch (cause) {
      setCreateError(cause instanceof Error ? cause.message : "保存联系人失败，请重试。")
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="grid gap-5">
      <div className="library-header">
        <div>
          <div className="flex items-center gap-1.5">
            <h2>{view === "voiceprints" ? "声纹库" : "联系人"}</h2>
            {view === "voiceprints" && <HelpTip label="声纹库" text="中英日三语声纹样本与授权管理，用于录音说话人辅助识别。" />}
          </div>
          {view !== "voiceprints" && <span>{`${contacts.length} 位联系人`}</span>}
        </div>
        <div>
          <Button type="button" variant="outline" size="sm" className="h-10 gap-1.5 rounded-[10px]" onClick={() => setRevision((v) => v + 1)}>
            <RefreshCw className="size-4" aria-hidden="true" />
            <span>刷新</span>
          </Button>
          {view === "people" && (
            <Button type="button" className="h-10 gap-1.5 rounded-[10px]" onClick={openCreateDialog}>
              <Plus className="size-4" aria-hidden="true" />
              <span>新建联系人</span>
            </Button>
          )}
        </div>
      </div>

      {view === "voiceprints" ? (
        <div className="voiceprints-shell overflow-visible rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
          <VoiceprintLibrary
            revision={revision}
            active
            open={onOpenPlayback}
          />
        </div>
      ) : (
        <>
          <div className="grid items-start gap-5 lg:grid-cols-[312px_minmax(0,1fr)]">
            <section className="overflow-hidden rounded-[16px] border border-border bg-card shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
              <div className="border-b border-border bg-secondary/40 p-3">
                <div className="relative">
                  <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
                  <Input
                    type="search"
                    aria-label="搜索人物"
                    placeholder="搜索姓名或备注…"
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                    className="h-9 rounded-full bg-card pl-9 text-sm"
                  />
                </div>
              </div>

              {loading ? (
                <div className="grid gap-2.5 p-3">
                  <Skeleton className="h-14 w-full rounded-xl" />
                  <Skeleton className="h-14 w-full rounded-xl" />
                  <Skeleton className="h-14 w-full rounded-xl" />
                </div>
              ) : contacts.length === 0 ? (
                <div className="grid justify-items-center gap-2.5 px-4 py-10 text-center">
                  <Users className="size-7 text-muted-foreground/50" aria-hidden="true" />
                  <p className="text-sm font-medium text-foreground">还没有联系人</p>
                  <p className="text-xs text-muted-foreground">新建联系人或在录音转录中直接标注说话人。</p>
                  <Button type="button" size="sm" onClick={() => setCreateOpen(true)}>新建联系人</Button>
                </div>
              ) : (
                <ul className="m-0 grid list-none gap-1.5 p-2.5">
                  {contacts.map((person, index) => {
                    const active = selected?.id === person.id
                    const tone = AVATAR_TONES[index % AVATAR_TONES.length]
                    return (
                      <li key={person.id}>
                        <button
                          type="button"
                          onClick={() => setSelectedID(person.id)}
                          aria-pressed={active}
                          className={`flex w-full items-center gap-3 rounded-xl border px-3 py-2.5 text-left transition-all ${
                            active
                              ? "border-primary/50 bg-accent/70 shadow-xs"
                              : "border-transparent hover:border-border hover:bg-secondary/50"
                          }`}
                        >
                          <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-full border text-xs font-bold ${tone}`}>
                            {initialsOf(person.name)}
                          </span>
                          <div className="grid min-w-0 flex-1 gap-0.5">
                            <div className="flex items-center justify-between gap-2">
                              <strong className="truncate text-sm font-semibold text-foreground">{person.name}</strong>
                              {person.status === "archived" && (
                                <Badge variant="outline" className="shrink-0 rounded-full text-[10px]">已停用</Badge>
                              )}
                            </div>
                            <span className="truncate text-xs text-muted-foreground">
                              {person.notes || "点击查看会前简报、记忆与声纹"}
                            </span>
                          </div>
                        </button>
                      </li>
                    )
                  })}
                </ul>
              )}
              {(page > 1 || hasNext) && (
                <div className="flex items-center justify-between border-t border-border px-3 py-2 text-xs">
                  <Button type="button" variant="outline" size="sm" className="h-7 px-2 text-xs" disabled={page <= 1} onClick={() => setPage((p) => Math.max(1, p - 1))}>上一页</Button>
                  <span className="text-muted-foreground">第 {page} 页</span>
                  <Button type="button" variant="outline" size="sm" className="h-7 px-2 text-xs" disabled={!hasNext} onClick={() => setPage((p) => p + 1)}>下一页</Button>
                </div>
              )}
            </section>

            <section className="grid gap-5">
              {selected ? (
                <>
                  <div className="flex flex-wrap items-center justify-between gap-4 rounded-[16px] border border-border bg-card px-5 py-4 shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
                    <div className="flex items-center gap-3.5">
                      <span className="inline-flex size-12 shrink-0 items-center justify-center rounded-2xl border border-primary/20 bg-primary/10 text-base font-bold text-primary">
                        {initialsOf(selected.name)}
                      </span>
                      <div className="grid gap-0.5">
                        <div className="flex items-center gap-2">
                          <h3 className="text-lg font-bold tracking-tight text-foreground">{selected.name}</h3>
                          <Badge variant="outline" className="rounded-full border-emerald-600/25 bg-emerald-600/10 text-xs font-semibold text-emerald-700">
                            {selected.status === "archived" ? "已停用" : "活跃人物"}
                          </Badge>
                        </div>
                        <p className="text-sm text-muted-foreground">{selected.notes || "三语声纹与录音记忆自动归档到此人物"}</p>
                      </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Button type="button" variant="outline" size="sm" className="h-8 gap-1 rounded-lg text-xs" disabled={actionBusy} onClick={() => openEditDialog(selected)}>
                        <Pencil className="size-3.5" aria-hidden="true" />
                        <span>编辑</span>
                      </Button>
                      {selected.status !== "archived" && selected.can_archive !== false && (
                        <Button type="button" variant="outline" size="sm" className="h-8 gap-1 rounded-lg text-xs" disabled={actionBusy} onClick={() => void handleArchiveContact(selected)}>
                          <Archive className="size-3.5" aria-hidden="true" />
                          <span>停用</span>
                        </Button>
                      )}
                      {selected.can_delete !== false && (
                        <Button type="button" variant="ghost" size="sm" className="h-8 gap-1 rounded-lg text-xs text-destructive hover:text-destructive" disabled={actionBusy} onClick={() => void handleDeleteContact(selected)}>
                          <Trash2 className="size-3.5" aria-hidden="true" />
                          <span>删除</span>
                        </Button>
                      )}
                    </div>
                  </div>

                  <PersonBriefAndCommitments
                    key={`brief-${selected.id}`}
                    contactID={selected.id}
                    contactName={selected.name}
                    revision={revision}
                    onChanged={() => setRevision((v) => v + 1)}
                    onOpenPlayback={onOpenPlayback}
                  />

                  <div className="rounded-[16px] border border-border bg-card p-5 shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
                    <ContactMemories
                      key={`mem-${selected.id}`}
                      contact={selected.id}
                      contactName={selected.name}
                      contactNotes={selected.notes}
                      revision={revision}
                      changed={() => setRevision((v) => v + 1)}
                      open={onOpenPlayback}
                    />
                  </div>

                  <div className="rounded-[16px] border border-border bg-card p-5 shadow-[0_6px_20px_rgba(15,23,42,0.04)]">
                    <ContactVoiceprints
                      key={`vp-${selected.id}`}
                      contact={selected.id}
                      archived={selected.status === "archived"}
                      revision={revision}
                      changed={() => setRevision((v) => v + 1)}
                      open={onOpenPlayback}
                    />
                  </div>
                </>
              ) : (
                <div className="grid justify-items-center gap-2 rounded-[16px] border border-border bg-card px-6 py-16 text-center text-sm text-muted-foreground">
                  <p>在左侧选择一位人物，或点击「新建联系人」开始沉淀人物记忆与声纹。</p>
                </div>
              )}
            </section>
          </div>
        </>
      )}

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-1.5">
              <span>{editingContact ? "编辑联系人" : "新建联系人"}</span>
              <HelpTip
                label={editingContact ? "编辑联系人" : "新建联系人"}
                text={editingContact ? "更新联系人姓名与手填画像备注，不影响已确认的录音原声记忆。" : "创建后即可在录音中标注说话人、登记三语声纹并沉淀人物记忆。"}
              />
            </DialogTitle>
          </DialogHeader>
          <form className="grid gap-4" onSubmit={handleCreateContact}>
            <div className="grid gap-2">
              <Label htmlFor="new-contact-name">姓名</Label>
              <Input
                id="new-contact-name"
                maxLength={120}
                placeholder="例如：Kenji Sato / 王总"
                value={newName}
                onChange={(event) => setNewName(event.target.value)}
              />
            </div>
            <div className="grid gap-2">
              <div className="flex items-center gap-1">
                <Label htmlFor="new-contact-notes">备注</Label>
                <HelpTip label="备注" text="选填，可记录公司、职位、沟通偏好或合作项目。" />
              </div>
              <Textarea
                id="new-contact-notes"
                rows={3}
                maxLength={400}
                placeholder="公司、职位、沟通偏好或合作项目…"
                value={newNotes}
                onChange={(event) => setNewNotes(event.target.value)}
              />
            </div>
            {createError && <p className="text-xs text-destructive" role="alert">{createError}</p>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>取消</Button>
              <Button type="submit" disabled={creating || !newName.trim()}>{creating ? "保存中…" : editingContact ? "保存修改" : "确认创建"}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
