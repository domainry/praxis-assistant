import { useCallback, useEffect, useState, type FormEvent } from "react"
import { BookOpen, KeyRound, Plus, RefreshCw, Search, Shield, Trash2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { showToast } from "@/components/ToastHost"

interface KnowledgeSpace {
  space_id: string
  tenant_id: string
  owner_user_id: string
  space_type: "enterprise" | "personal"
  name: string
  description: string
  created_at: string
}

interface KnowledgeSource {
  source_id: string
  space_id: string
  source_type: string
  name: string
  status: string
  created_at: string
}

interface PushCredential {
  credential_id: string
  source_id: string
  label: string
  token_prefix: string
  status: string
  created_at: string
}

interface SearchHit {
  doc_id: string
  source_id: string
  title: string
  snippet: string
  updated_at: string
}

async function apiJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: "include",
    ...init,
    headers: {
      Accept: "application/json",
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(init?.headers ?? {}),
    },
  })
  const data = await res.json().catch(() => ({})) as Record<string, unknown>
  if (!res.ok) {
    throw new Error(String(data.error || `HTTP ${res.status}`))
  }
  return data as T
}

export function KnowledgeSpacesPanel() {
  const [spaces, setSpaces] = useState<KnowledgeSpace[]>([])
  const [spacesTotal, setSpacesTotal] = useState(0)
  const [spacesPage, setSpacesPage] = useState(1)
  const [selectedSpaceId, setSelectedSpaceId] = useState("")

  const [sources, setSources] = useState<KnowledgeSource[]>([])
  const [selectedSourceId, setSelectedSourceId] = useState("")
  const [credentials, setCredentials] = useState<PushCredential[]>([])
  const [issuedToken, setIssuedToken] = useState("")

  const [newSpaceName, setNewSpaceName] = useState("")
  const [newSpaceType, setNewSpaceType] = useState<"enterprise" | "personal">("enterprise")
  const [newSpaceDesc, setNewSpaceDesc] = useState("")

  const [newSourceName, setNewSourceName] = useState("")
  const [newSourceType, setNewSourceType] = useState("api_push")
  const [credLabel, setCredLabel] = useState("")

  const [searchQuery, setSearchQuery] = useState("")
  const [searchHits, setSearchHits] = useState<SearchHit[]>([])
  const [loading, setLoading] = useState(false)

  const loadSpaces = useCallback(async () => {
    setLoading(true)
    try {
      const data = await apiJSON<{ items?: KnowledgeSpace[]; total?: number }>(
        `/api/knowledge/v1/spaces?page=${spacesPage}&page_size=20`,
      )
      const list = data.items ?? []
      setSpaces(list)
      setSpacesTotal(data.total ?? list.length)
      if (!selectedSpaceId && list.length > 0 && list[0]) {
        setSelectedSpaceId(list[0].space_id)
      }
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    } finally {
      setLoading(false)
    }
  }, [spacesPage, selectedSpaceId])

  const loadSources = useCallback(async (spaceId: string) => {
    if (!spaceId) {
      setSources([])
      return
    }
    try {
      const data = await apiJSON<{ items?: KnowledgeSource[] }>(
        `/api/knowledge/v1/sources?space_id=${encodeURIComponent(spaceId)}&page=1&page_size=50`,
      )
      const list = data.items ?? []
      setSources(list)
      if (list.length > 0 && list[0] && !list.some((s) => s.source_id === selectedSourceId)) {
        setSelectedSourceId(list[0].source_id)
      }
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }, [selectedSourceId])

  const loadCredentials = useCallback(async (sourceId: string) => {
    if (!sourceId) {
      setCredentials([])
      return
    }
    try {
      const data = await apiJSON<{ items?: PushCredential[] }>(
        `/api/knowledge/v1/sources/${encodeURIComponent(sourceId)}/push-credentials`,
      )
      setCredentials(data.items ?? [])
    } catch {
      setCredentials([])
    }
  }, [])

  useEffect(() => {
    void loadSpaces()
  }, [loadSpaces])

  useEffect(() => {
    if (selectedSpaceId) void loadSources(selectedSpaceId)
  }, [selectedSpaceId, loadSources])

  useEffect(() => {
    if (selectedSourceId) void loadCredentials(selectedSourceId)
  }, [selectedSourceId, loadCredentials])

  async function handleCreateSpace(e: FormEvent) {
    e.preventDefault()
    if (!newSpaceName.trim()) return
    try {
      const created = await apiJSON<KnowledgeSpace>("/api/knowledge/v1/spaces", {
        method: "POST",
        body: JSON.stringify({
          name: newSpaceName.trim(),
          space_type: newSpaceType,
          description: newSpaceDesc.trim(),
        }),
      })
      setNewSpaceName("")
      setNewSpaceDesc("")
      setSelectedSpaceId(created.space_id)
      showToast({ kind: "success", message: "知识空间已创建" })
      await loadSpaces()
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }

  async function handleCreateSource(e: FormEvent) {
    e.preventDefault()
    if (!selectedSpaceId || !newSourceName.trim()) return
    try {
      const created = await apiJSON<KnowledgeSource>("/api/knowledge/v1/sources", {
        method: "POST",
        body: JSON.stringify({
          space_id: selectedSpaceId,
          source_type: newSourceType,
          name: newSourceName.trim(),
        }),
      })
      setNewSourceName("")
      setSelectedSourceId(created.source_id)
      showToast({ kind: "success", message: "知识源已接入" })
      await loadSources(selectedSpaceId)
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }

  async function handleIssueCredential(e: FormEvent) {
    e.preventDefault()
    if (!selectedSourceId) return
    try {
      const res = await apiJSON<{ credential: PushCredential; plaintext_token: string }>(
        `/api/knowledge/v1/sources/${encodeURIComponent(selectedSourceId)}/push-credentials`,
        {
          method: "POST",
          body: JSON.stringify({ label: credLabel.trim() || "CI/API Push Token" }),
        },
      )
      setCredLabel("")
      setIssuedToken(res.plaintext_token)
      showToast({ kind: "success", message: "API 推送凭证已签发，请妥善保存" })
      await loadCredentials(selectedSourceId)
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }

  async function handleRevokeCredential(credentialId: string) {
    try {
      await apiJSON(`/api/knowledge/v1/push-credentials/${encodeURIComponent(credentialId)}`, {
        method: "DELETE",
      })
      showToast({ kind: "success", message: "凭证已吊销" })
      if (selectedSourceId) await loadCredentials(selectedSourceId)
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }

  async function handleSearch(e: FormEvent) {
    e.preventDefault()
    if (!searchQuery.trim()) return
    try {
      const data = await apiJSON<{ items?: SearchHit[] }>(
        `/api/knowledge/v1/search?q=${encodeURIComponent(searchQuery.trim())}&page=1&page_size=20`,
      )
      setSearchHits(data.items ?? [])
    } catch (err) {
      showToast({ kind: "error", message: err instanceof Error ? err.message : String(err) })
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-base font-semibold flex items-center gap-2">
            <BookOpen className="h-4 w-4 text-primary" />
            企业与个人知识库（K01-K05）
          </h2>
          <p className="text-xs text-muted-foreground mt-0.5">
            支持企业/个人知识空间隔离、飞书/Filez/API 推送源接入、推送凭证签发与权限过滤检索
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={() => { void loadSpaces() }} disabled={loading}>
          <RefreshCw className="h-3.5 w-3.5 mr-1.5" />
          刷新
        </Button>
      </div>

      {/* Create Space + List Spaces */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div className="rounded-lg border p-4 space-y-3">
          <div className="text-sm font-medium">知识空间（共 {spacesTotal}）</div>
          <form onSubmit={handleCreateSpace} className="space-y-2">
            <Input
              value={newSpaceName}
              onChange={(e) => setNewSpaceName(e.target.value)}
              placeholder="空间名称（如：研发架构库）"
            />
            <div className="flex gap-2">
              <select
                value={newSpaceType}
                onChange={(e) => setNewSpaceType(e.target.value as "enterprise" | "personal")}
                className="h-9 rounded-md border bg-background px-2 text-xs flex-1"
              >
                <option value="enterprise">企业空间</option>
                <option value="personal">个人空间</option>
              </select>
              <Button type="submit" size="sm" disabled={!newSpaceName.trim()}>
                <Plus className="h-3.5 w-3.5 mr-1" />新建
              </Button>
            </div>
            <Input
              value={newSpaceDesc}
              onChange={(e) => setNewSpaceDesc(e.target.value)}
              placeholder="空间描述（可选）"
            />
          </form>
          <div className="space-y-1.5 max-h-64 overflow-y-auto">
            {spaces.map((sp) => (
              <button
                key={sp.space_id}
                type="button"
                onClick={() => setSelectedSpaceId(sp.space_id)}
                className={`w-full text-left px-3 py-2 rounded-md border text-xs transition ${
                  selectedSpaceId === sp.space_id ? "border-primary bg-primary/5" : "hover:bg-muted/50"
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium truncate">{sp.name}</span>
                  <Badge variant="outline" className="text-[10px]">
                    {sp.space_type === "enterprise" ? "企业" : "个人"}
                  </Badge>
                </div>
                {sp.description ? <div className="text-muted-foreground truncate mt-0.5">{sp.description}</div> : null}
              </button>
            ))}
            {spaces.length === 0 ? <div className="text-xs text-muted-foreground py-4 text-center">暂无知识空间</div> : null}
          </div>
          {spacesTotal > 20 ? (
            <div className="flex justify-between text-xs pt-1">
              <Button variant="outline" size="sm" disabled={spacesPage <= 1} onClick={() => setSpacesPage((p) => Math.max(1, p - 1))}>上一页</Button>
              <Button variant="outline" size="sm" disabled={spacesPage * 20 >= spacesTotal} onClick={() => setSpacesPage((p) => p + 1)}>下一页</Button>
            </div>
          ) : null}
        </div>

        {/* Sources + API Push Credentials */}
        <div className="lg:col-span-2 rounded-lg border p-4 space-y-4">
          <div className="text-sm font-medium flex items-center gap-2">
            <Shield className="h-4 w-4 text-primary" />
            知识源与 API 推送凭证
          </div>
          <form onSubmit={handleCreateSource} className="flex flex-wrap gap-2">
            <select
              value={newSourceType}
              onChange={(e) => setNewSourceType(e.target.value)}
              className="h-9 rounded-md border bg-background px-2 text-xs"
            >
              <option value="api_push">API 推送源 (K04)</option>
              <option value="feishu_docs">飞书文档 (K02)</option>
              <option value="filez">Filez 企业网盘 (K02)</option>
              <option value="managed_space">托管知识库 (K05)</option>
            </select>
            <Input
              value={newSourceName}
              onChange={(e) => setNewSourceName(e.target.value)}
              placeholder="知识源名称（如：研发 Wiki 推送）"
              className="flex-1 min-w-[180px]"
            />
            <Button type="submit" size="sm" disabled={!selectedSpaceId || !newSourceName.trim()}>
              <Plus className="h-3.5 w-3.5 mr-1" />接入知识源
            </Button>
          </form>

          <div className="flex flex-wrap gap-2">
            {sources.map((src) => (
              <button
                key={src.source_id}
                type="button"
                onClick={() => setSelectedSourceId(src.source_id)}
                className={`px-3 py-1.5 rounded-md border text-xs flex items-center gap-2 ${
                  selectedSourceId === src.source_id ? "border-primary bg-primary/5 font-medium" : "hover:bg-muted/50"
                }`}
              >
                <span>{src.name}</span>
                <Badge variant="secondary" className="text-[10px]">{src.source_type}</Badge>
              </button>
            ))}
            {sources.length === 0 ? <span className="text-xs text-muted-foreground">当前空间暂无知识源</span> : null}
          </div>

          {selectedSourceId ? (
            <div className="border-t pt-3 space-y-3">
              <div className="text-xs font-medium flex items-center gap-1.5">
                <KeyRound className="h-3.5 w-3.5" />
                API 推送凭证（`POST /v1/knowledge/push`）
              </div>
              <form onSubmit={handleIssueCredential} className="flex gap-2">
                <Input
                  value={credLabel}
                  onChange={(e) => setCredLabel(e.target.value)}
                  placeholder="凭证备注（如：GitLab CI Docs Sync）"
                  className="flex-1"
                />
                <Button type="submit" size="sm">签发推送 Token</Button>
              </form>
              {issuedToken ? (
                <div className="rounded-md bg-amber-50 dark:bg-amber-950/30 border border-amber-200 p-2.5 text-xs space-y-1">
                  <div className="font-medium text-amber-800 dark:text-amber-200">新签发的推送 Token（仅展示一次）：</div>
                  <code className="block break-all select-all text-[11px]">{issuedToken}</code>
                </div>
              ) : null}
              <div className="space-y-1.5">
                {credentials.map((c) => (
                  <div key={c.credential_id} className="flex items-center justify-between rounded border px-2.5 py-1.5 text-xs">
                    <div>
                      <span className="font-medium">{c.label}</span>
                      <code className="ml-2 text-muted-foreground">{c.token_prefix}***</code>
                      <Badge variant="outline" className="ml-2 text-[10px]">{c.status}</Badge>
                    </div>
                    {c.status === "active" ? (
                      <Button variant="ghost" size="sm" onClick={() => { void handleRevokeCredential(c.credential_id) }}>
                        <Trash2 className="h-3.5 w-3.5 text-destructive" />
                      </Button>
                    ) : null}
                  </div>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      </div>

      {/* Permission-Filtered Search */}
      <div className="rounded-lg border p-4 space-y-3">
        <Label className="text-sm font-medium flex items-center gap-1.5">
          <Search className="h-4 w-4" />
          权限受控知识检索（仅返回当前用户有权访问的知识片段）
        </Label>
        <form onSubmit={handleSearch} className="flex gap-2">
          <Input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="输入关键词检索已入库知识文档..."
            className="flex-1"
          />
          <Button type="submit" size="sm">检索</Button>
        </form>
        {searchHits.length > 0 ? (
          <div className="space-y-2">
            {searchHits.map((hit) => (
              <div key={hit.doc_id} className="rounded border p-2.5 text-xs space-y-1">
                <div className="font-medium">{hit.title}</div>
                <p className="text-muted-foreground">{hit.snippet}</p>
              </div>
            ))}
          </div>
        ) : null}
      </div>
    </div>
  )
}
