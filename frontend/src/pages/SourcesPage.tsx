import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react"
import {
  CheckCircle2,
  ExternalLink,
  KeyRound,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  Settings2,
  ShieldCheck,
  Sparkles,
  Trash2,
  Zap,
} from "lucide-react"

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
import { showToast } from "@/components/ToastHost"
import { KnowledgeSpacesPanel } from "@/components/KnowledgeSpacesPanel"
import type { AppLocale } from "@/lib/app-locale"
import {
  customPluginIcon,
  FEATURED_PLUGIN_KEYS,
  PLUGIN_HUB_COPY,
  resolvePluginVisual,
  type PluginCategory,
} from "@/lib/plugin-catalog"
import { workClient as projectClient, type ContextSourceItem, type DomainryConnectionItem, type DomainryConnectorItem, type MCPPluginItem } from "@/work-client"

const CATEGORIES: PluginCategory[] = ["all", "mail_calendar", "messaging", "docs", "tasks_dev", "crm_biz"]

function pluginKeyFromSource(src: ContextSourceItem): string | null {
  const match = src.description?.match(/^Praxis Plugin \(([^)]+)\)/)
  if (match && match[1]) return match[1].trim()
  if (src.source_key.endsWith("_primary")) return src.source_key.slice(0, -"_primary".length)
  return null
}

function connectionKeyOf(item: DomainryConnectionItem): string {
  return item.connection_key || item.key || `${item.connector_key}_primary`
}

function defaultProviderOf(conn: DomainryConnectorItem): string {
  if (conn.providers && conn.providers.length > 0 && conn.providers[0]?.key) {
    return conn.providers[0].key
  }
  return conn.key
}

export function SourcesPage({ locale }: { locale: AppLocale }) {
  const t = PLUGIN_HUB_COPY[locale] ?? PLUGIN_HUB_COPY["zh-CN"]
  const [installedConnectors, setInstalledConnectors] = useState<DomainryConnectionItem[]>([])
  const [contextSources, setContextSources] = useState<ContextSourceItem[]>([])
  const [mcpPlugins, setMcpPlugins] = useState<MCPPluginItem[]>([])
  const [catalog, setCatalog] = useState<DomainryConnectorItem[]>([])
  const [oauthApps, setOauthApps] = useState<Array<{ application_key?: string; key?: string; provider_key?: string; connector_key?: string; scopes?: string[] }>>([])
  const [govEnforced, setGovEnforced] = useState(false)
  const [govStrict, setGovStrict] = useState(false)
  const [allowCustomMCP, setAllowCustomMCP] = useState(true)
  const [approvedSkills, setApprovedSkills] = useState<Array<{ plugin_key: string; name: string; description?: string; kind: string }>>([])
  const [loading, setLoading] = useState(true)

  const [category, setCategory] = useState<PluginCategory>("all")
  const [showAll, setShowAll] = useState(false)
  const [query, setQuery] = useState("")
  const [busyKey, setBusyKey] = useState("")
  const [pageSection, setPageSection] = useState<"plugins" | "knowledge">("plugins")
  const [statusNote, setStatusNote] = useState<Record<string, string>>({})
  const [syncNotice, setSyncNotice] = useState("")
  const [syncingActive, setSyncingActive] = useState(false)

  // Optional credential drawer (ONLY opened if user explicitly clicks the gear icon on an already-installed plugin)
  const [configTarget, setConfigTarget] = useState<{ item: DomainryConnectionItem; connector?: DomainryConnectorItem } | null>(null)
  const [tokenInput, setTokenInput] = useState("")
  const [savingConfig, setSavingConfig] = useState(false)
  const [configError, setConfigError] = useState("")

  // Minimal 1-step Custom Plugin dialog (zero protocol jargon)
  const [customOpen, setCustomOpen] = useState(false)
  const [customUrl, setCustomUrl] = useState("")
  const [customName, setCustomName] = useState("")
  const [customToken, setCustomToken] = useState("")
  const [customJustification, setCustomJustification] = useState("")
  const [customCapabilities, setCustomCapabilities] = useState("")
  const [customConnecting, setCustomConnecting] = useState(false)
  const [customError, setCustomError] = useState("")

  const loadAll = useCallback(async () => {
    setLoading(true)
    try {
      // Single authoritative plugin catalog from praxis-plugins (zero unapproved items sent to browser!)
      const [govRes, connRes, srcRes, mcpRes, oauthRes] = await Promise.all([
        projectClient.getEnterpriseApprovedPlugins(),
        projectClient.listIntegrationConnections().catch(() => ({ items: [] as DomainryConnectionItem[] })),
        projectClient.listSources({ limit: 100 }).catch(() => ({ items: [] as ContextSourceItem[], total: 0 })),
        projectClient.listMCPPlugins().catch(() => ({ items: [] as MCPPluginItem[], total: 0 })),
        projectClient.listOAuthOptions().catch(() => ({ items: [] })),
      ])
      setInstalledConnectors(connRes.items ?? [])
      setContextSources(srcRes.items ?? [])
      setMcpPlugins(mcpRes.items ?? [])
      setOauthApps(oauthRes.items ?? [])
      setGovEnforced(Boolean(govRes.enforced))
      setGovStrict(Boolean(govRes.policy?.strict_allowlist))
      setAllowCustomMCP(Boolean(govRes.policy?.allow_member_custom_mcp))

      if (govRes.enforced) {
        const connectable: DomainryConnectorItem[] = []
        const skills: Array<{ plugin_key: string; name: string; description?: string; kind: string }> = []
        for (const item of govRes.items ?? []) {
          if (item.kind === "skill") {
            skills.push(item)
          } else {
            connectable.push({
              key: item.plugin_key,
              name: item.name,
              description: item.description,
              capabilities: item.allowed_tools,
              providers: item.oauth_app_key ? [{ key: item.oauth_app_key, name: item.name }] : [{ key: item.plugin_key, name: item.name }],
              ...(item.icon_url ? { icon_url: item.icon_url } : {}),
            } as DomainryConnectorItem & { icon_url?: string })
          }
        }
        setCatalog(connectable)
        setApprovedSkills(skills)
      } else {
        // Fallback only when praxis-plugins governance is explicitly disabled
        const catRes = await projectClient.listIntegrationCatalog().catch(() => ({ count: 0, connectors: [] as DomainryConnectorItem[] }))
        setCatalog(catRes.connectors ?? [])
        setApprovedSkills([])
      }
    } catch (cause) {
      const msg = cause instanceof Error ? cause.message : t.loadError
      showToast({ kind: "error", message: t.loadError, detail: msg })
    } finally {
      setLoading(false)
    }
  }, [t.loadError])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const catalogByKey = useMemo(() => {
    const map = new Map<string, DomainryConnectorItem>()
    for (const c of catalog) map.set(c.key, c)
    return map
  }, [catalog])

  const connectorKeysSet = useMemo(
    () => new Set(installedConnectors.map((c) => c.connector_key)),
    [installedConnectors],
  )

  const enabledPluginSources = useMemo(() => {
    return contextSources.filter((src) => {
      if (src.status !== "active") return false
      const key = pluginKeyFromSource(src)
      return Boolean(key && !connectorKeysSet.has(key))
    })
  }, [connectorKeysSet, contextSources])

  const installedKeys = useMemo(() => {
    const keys = new Set<string>(connectorKeysSet)
    for (const src of enabledPluginSources) {
      const k = pluginKeyFromSource(src)
      if (k) keys.add(k)
    }
    return keys
  }, [connectorKeysSet, enabledPluginSources])

  // TRUE 1-click install:
  // 1. If a platform OAuth app is registered for this plugin, immediately open the official OAuth consent popup.
  // 2. Otherwise activate immediately with zero configuration form!
  async function handleOneClickConnect(conn: DomainryConnectorItem) {
    const defKey = conn.config?.default_connection_key || `${conn.key}_primary`
    const prov = defaultProviderOf(conn)
    setBusyKey(conn.key)
    try {
      const matchedOAuth = oauthApps.find((app) => {
        const keys = [app.application_key, app.key, app.connector_key, app.provider_key].filter(Boolean).map((s) => s!.toLowerCase())
        return keys.some((k) => k === conn.key.toLowerCase() || k === prov.toLowerCase() || conn.key.toLowerCase().includes(k))
      })
      if (matchedOAuth && (matchedOAuth.application_key || matchedOAuth.key)) {
        const started = await projectClient.startOAuthAuthorization({
          application_key: (matchedOAuth.application_key || matchedOAuth.key)!,
          name: conn.name,
          scope: "personal",
          scopes: matchedOAuth.scopes,
        })
        const authURL = started.authorize_url || started.authorization_url
        if (authURL && typeof window !== "undefined") {
          window.open(authURL, "praxis_oauth", "width=540,height=680,menubar=no,toolbar=no,location=yes")
        }
      }
      let connectedViaIntegration = false
      try {
        await projectClient.upsertIntegrationConnection(defKey, {
          connector_key: conn.key,
          provider_key: prov,
          name: conn.name,
          status: "active",
        })
        connectedViaIntegration = true
      } catch {
        // Enterprise catalog plugin may use event-driven source registration without a pre-registered low-level provider key
      }
      const existingSource = contextSources.find((s) => s.source_key === defKey || pluginKeyFromSource(s) === conn.key)
      if (existingSource) {
        if (existingSource.status !== "active") {
          await projectClient.updateSource(existingSource.id, { status: "active" })
        }
      } else {
        await projectClient.createSource({
          source_key: defKey,
          name: conn.name,
          kind: "external_agent",
          description: `Praxis Plugin (${conn.key})`,
        })
      }
      const visualName = resolvePluginVisual(conn.key, conn.name, conn.capabilities).name[locale]
      showToast({
        kind: "success",
        message: locale === "zh-CN"
          ? `已接入 ${visualName}`
          : locale === "ja-JP"
            ? `${visualName} を接続しました`
            : `Connected ${visualName}`,
        detail: !connectedViaIntegration
          ? (locale === "zh-CN" ? "已按企业事件订阅模式启用，可在右上角设置补充 OAuth 凭证。" : locale === "ja-JP" ? "イベント駆動モードで有効化されました。" : "Activated in event-driven mode.")
          : undefined,
      })
      await loadAll()
    } catch (cause) {
      const msg = cause instanceof Error ? cause.message : t.installError
      showToast({ kind: "error", message: t.installError, detail: msg })
    } finally {
      setBusyKey("")
    }
  }

  async function handleSaveCredential(event: FormEvent) {
    event.preventDefault()
    if (!configTarget) return
    const key = connectionKeyOf(configTarget.item)
    setSavingConfig(true)
    setConfigError("")
    try {
      const secretRefs: Record<string, string> = { ...(configTarget.item.secret_refs ?? {}) }
      const firstSecret = configTarget.connector?.config?.secret_refs?.[0] || "api_token"
      if (tokenInput.trim()) {
        const secretKey = `${key}_${firstSecret}`.replace(/[^a-zA-Z0-9_.-]/g, "_")
        await projectClient.upsertIntegrationSecret(secretKey, {
          kind: "api_token",
          description: `${configTarget.item.name || configTarget.item.connector_key} credential`,
          value: tokenInput.trim(),
        })
        secretRefs[firstSecret] = secretKey
      }
      await projectClient.upsertIntegrationConnection(key, {
        connector_key: configTarget.item.connector_key,
        provider_key: configTarget.item.provider_key,
        name: configTarget.item.name || configTarget.item.connector_key,
        status: "active",
        secret_refs: Object.keys(secretRefs).length > 0 ? secretRefs : undefined,
      })
      setConfigTarget(null)
      setTokenInput("")
      await loadAll()
    } catch (cause) {
      setConfigError(cause instanceof Error ? cause.message : t.installError)
    } finally {
      setSavingConfig(false)
    }
  }

  async function handleConnectCustomPlugin(event: FormEvent) {
    event.preventDefault()
    const url = customUrl.trim()
    if (!url && allowCustomMCP) {
      setCustomError(t.customUrlRequired)
      return
    }
    setCustomConnecting(true)
    setCustomError("")
    try {
      if (!allowCustomMCP && govEnforced) {
        const justification = customJustification.trim()
        if (!justification) {
          setCustomError(locale === "zh-CN" ? "请填写业务用途说明（请勿填写任何密钥或令牌）" : "Please enter a business justification (do not include tokens or API keys).")
          setCustomConnecting(false)
          return
        }
        const caps = customCapabilities.split(",").map((s) => s.trim()).filter(Boolean)
        await projectClient.submitPluginAccessRequest({
          name: customName.trim() || url || "Custom Plugin",
          endpoint_url: url,
          kind: "mcp",
          justification,
          ...(caps.length > 0 ? { requested_capabilities: caps } : {}),
        })
        setSyncNotice(locale === "zh-CN" ? "已提交企业管理员审批，审核通过后将自动出现在白名单目录中。" : locale === "ja-JP" ? "企業管理者へ利用申請を送信しました。" : "Access request submitted for enterprise admin review.")
      } else {
        await projectClient.connectMCPPlugin({
          url,
          name: customName.trim() || undefined,
          auth_header: customToken.trim() ? `Bearer ${customToken.trim()}` : undefined,
        })
      }
      setCustomUrl("")
      setCustomName("")
      setCustomToken("")
      setCustomJustification("")
      setCustomCapabilities("")
      setCustomOpen(false)
      await loadAll()
    } catch (cause) {
      setCustomError(cause instanceof Error ? cause.message : t.installError)
    } finally {
      setCustomConnecting(false)
    }
  }

  async function handleTestConnector(item: DomainryConnectionItem) {
    const key = connectionKeyOf(item)
    setBusyKey(key)
    setStatusNote((prev) => ({ ...prev, [key]: t.testing }))
    try {
      const res = await projectClient.testIntegrationConnection(key)
      const msg = typeof res.message === "string" && res.message ? res.message : t.testPassed
      setStatusNote((prev) => ({ ...prev, [key]: msg }))
      showToast({ kind: "success", message: msg })
    } catch (cause) {
      const msg = cause instanceof Error ? cause.message : t.testFailed
      setStatusNote((prev) => ({ ...prev, [key]: msg }))
      showToast({ kind: "error", message: t.testFailed, detail: msg })
    } finally {
      setBusyKey("")
    }
  }

  async function handleDisconnectConnector(item: DomainryConnectionItem) {
    const key = connectionKeyOf(item)
    setBusyKey(key)
    try {
      await projectClient.deleteIntegrationConnection(key)
      await loadAll()
    } finally {
      setBusyKey("")
    }
  }

  async function handleToggleCustomPlugin(plugin: MCPPluginItem) {
    setBusyKey(plugin.id)
    try {
      const updated = await projectClient.updateMCPPlugin(plugin.id, { enabled: !plugin.enabled })
      setMcpPlugins((prev) => prev.map((p) => (p.id === plugin.id ? updated : p)))
    } finally {
      setBusyKey("")
    }
  }

  async function handleDeleteCustomPlugin(plugin: MCPPluginItem) {
    setBusyKey(plugin.id)
    try {
      await projectClient.deleteMCPPlugin(plugin.id)
      setMcpPlugins((prev) => prev.filter((p) => p.id !== plugin.id))
    } finally {
      setBusyKey("")
    }
  }

  async function handleActiveSessionSync() {
    setSyncingActive(true)
    setSyncNotice("")
    try {
      const res = await projectClient.syncActiveSession()
      const msg = t.syncedMsg(res.active_sources.length)
      setSyncNotice(msg)
      showToast({ kind: "success", message: msg })
      await loadAll()
    } catch (cause) {
      const msg = cause instanceof Error ? cause.message : t.testFailed
      setSyncNotice(msg)
      showToast({ kind: "error", message: t.testFailed, detail: msg })
    } finally {
      setSyncingActive(false)
    }
  }

  async function handleDisablePluginSource(src: ContextSourceItem) {
    setBusyKey(src.id)
    try {
      await projectClient.updateSource(src.id, { status: "paused" })
      showToast({
        kind: "info",
        message: locale === "zh-CN" ? `已移除 ${src.name}` : locale === "ja-JP" ? `${src.name} を解除しました` : `Disconnected ${src.name}`,
      })
      await loadAll()
    } catch (cause) {
      showToast({ kind: "error", message: t.installError, detail: cause instanceof Error ? cause.message : "" })
    } finally {
      setBusyKey("")
    }
  }

  const totalConnected = installedConnectors.length + enabledPluginSources.length + mcpPlugins.length

  const visibleCatalog = useMemo(() => {
    const q = query.trim().toLowerCase()
    const featuredRank = new Map(FEATURED_PLUGIN_KEYS.map((k, idx) => [k, idx]))
    const list = catalog.filter((conn) => {
      if (installedKeys.has(conn.key)) return false
      const visual = resolvePluginVisual(conn.key, conn.name, conn.capabilities)
      if (category !== "all" && visual.category !== category) return false
      if (q) {
        return (
          conn.key.toLowerCase().includes(q) ||
          conn.name.toLowerCase().includes(q) ||
          visual.name[locale].toLowerCase().includes(q) ||
          visual.summary[locale].toLowerCase().includes(q)
        )
      }
      if (!govEnforced && !showAll && category === "all") {
        return featuredRank.has(conn.key) || FEATURED_PLUGIN_KEYS.some((fk) => conn.key.toLowerCase().includes(fk))
      }
      return true
    })
    return list.sort((a, b) => {
      const ra = featuredRank.get(a.key) ?? 999
      const rb = featuredRank.get(b.key) ?? 999
      if (ra !== rb) return ra - rb
      return a.name.localeCompare(b.name)
    })
  }, [catalog, category, govEnforced, installedKeys, locale, query, showAll])

  return (
    <div className="grid gap-5">
      <div className="flex items-center gap-2 border-b pb-3">
        <Button
          size="sm"
          variant={pageSection === "plugins" ? "default" : "outline"}
          onClick={() => setPageSection("plugins")}
        >
          {locale === "zh-CN" ? "插件与外部连接" : "Plugins & Connections"}
        </Button>
        <Button
          size="sm"
          variant={pageSection === "knowledge" ? "default" : "outline"}
          onClick={() => setPageSection("knowledge")}
        >
          {locale === "zh-CN" ? "企业与个人知识库" : "Knowledge Spaces"}
        </Button>
      </div>
      {pageSection === "knowledge" ? (
        <KnowledgeSpacesPanel />
      ) : (
      <>
      {/* Event-Driven Sync Status Strip (Zero per-user timers) */}
      <section className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-emerald-600/20 bg-emerald-500/[0.04] px-5 py-3.5">
        <div className="grid gap-0.5">
          <div className="flex items-center gap-2">
            <span className="inline-block size-2 rounded-full bg-emerald-500" aria-hidden="true" />
            <strong className="text-xs font-semibold text-foreground">{t.eventBannerTitle}</strong>
            <HelpTip label={t.eventBannerTitle} text={t.eventBannerDesc} />
          </div>
          {syncNotice ? <p className="text-xs text-muted-foreground">{syncNotice}</p> : null}
        </div>
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={syncingActive}
            onClick={() => void handleActiveSessionSync()}
            className="h-8 gap-1.5 rounded-lg text-xs"
          >
            <RefreshCw className={`size-3.5 ${syncingActive ? "animate-spin" : ""}`} aria-hidden="true" />
            <span>{t.syncActiveBtn}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={() => { setCustomError(""); setCustomOpen(true) }}
            className="h-8 gap-1.5 rounded-lg text-xs"
          >
            {allowCustomMCP ? <Plus className="size-3.5" aria-hidden="true" /> : <ShieldCheck className="size-3.5" aria-hidden="true" />}
            <span>
              {allowCustomMCP
                ? t.addCustomBtn
                : locale === "zh-CN"
                  ? "申请新插件"
                  : locale === "ja-JP"
                    ? "プラグインを申請"
                    : "Request Plugin"}
            </span>
          </Button>
        </div>
      </section>

      {/* Unified Connected Plugins (Zero distinction between SaaS Connector vs Custom/MCP) */}
      <section className="overflow-hidden rounded-2xl border border-border bg-card shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
        <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
          <div className="flex items-center gap-2">
            <Zap className="size-4 text-primary" aria-hidden="true" />
            <h3 className="text-sm font-bold text-foreground">{t.connectedSection(totalConnected)}</h3>
            <HelpTip label={t.connectedSection(totalConnected)} text={t.connectedHint} />
          </div>
          <Button type="button" variant="ghost" size="sm" onClick={() => void loadAll()} className="h-7 gap-1.5 rounded-lg text-xs">
            <RefreshCw className={`size-3.5 ${loading ? "animate-spin" : ""}`} aria-hidden="true" />
            <span>{t.refreshBtn}</span>
          </Button>
        </div>

        {loading ? (
          <div className="grid gap-3 p-5">
            <Skeleton className="h-14 w-full rounded-xl" />
            <Skeleton className="h-14 w-full rounded-xl" />
          </div>
        ) : totalConnected === 0 ? (
          <div className="grid justify-items-center gap-2 px-6 py-8 text-center">
            <Sparkles className="size-7 text-primary/60" aria-hidden="true" />
            <p className="text-sm font-semibold text-foreground">{t.emptyConnectedTitle}</p>
            <p className="max-w-md text-xs text-muted-foreground">{t.emptyConnectedDesc}</p>
          </div>
        ) : (
          <div className="divide-y divide-border">
            {installedConnectors.map((item) => {
              const key = connectionKeyOf(item)
              const catEntry = catalogByKey.get(item.connector_key)
              const visual = resolvePluginVisual(item.connector_key, item.name || item.connector_key, catEntry?.capabilities)
              const note = statusNote[key]
              return (
                <div key={key} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                  <div className="flex min-w-0 items-center gap-3.5">
                    <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-xl border ${visual.bg} ${visual.fg} ${visual.border}`}>
                      {visual.mark}
                    </span>
                    <div className="grid min-w-0 gap-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <strong className="truncate text-sm font-semibold text-foreground">{visual.name[locale]}</strong>
                        <Badge variant="outline" className="gap-1 rounded-full border-emerald-600/30 bg-emerald-500/10 text-[11px] font-medium text-emerald-700">
                          <CheckCircle2 className="size-3" />
                          {t.statusConnected}
                        </Badge>
                      </div>
                      <p className="truncate text-xs text-muted-foreground">{note || visual.summary[locale]}</p>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busyKey === key}
                      onClick={() => void handleTestConnector(item)}
                      className="h-8 rounded-lg text-xs"
                    >
                      {t.testBtn}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      title={t.authTokenLabel}
                      onClick={() => {
                        setConfigTarget({ item, connector: catEntry })
                        setTokenInput("")
                        setConfigError("")
                      }}
                      className="size-8 rounded-lg text-muted-foreground hover:text-foreground"
                    >
                      <Settings2 className="size-4" />
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      title={t.disconnectBtn}
                      disabled={busyKey === key}
                      onClick={() => void handleDisconnectConnector(item)}
                      className="size-8 rounded-lg text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </div>
              )
            })}

            {enabledPluginSources.map((src) => {
              const pKey = pluginKeyFromSource(src) || src.source_key
              const catEntry = catalogByKey.get(pKey)
              const visual = resolvePluginVisual(pKey, src.name || pKey, catEntry?.capabilities)
              return (
                <div key={src.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                  <div className="flex min-w-0 items-center gap-3.5">
                    <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-xl border ${visual.bg} ${visual.fg} ${visual.border}`}>
                      {visual.mark}
                    </span>
                    <div className="grid min-w-0 gap-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <strong className="truncate text-sm font-semibold text-foreground">{visual.name[locale]}</strong>
                        <Badge variant="outline" className="gap-1 rounded-full border-emerald-600/30 bg-emerald-500/10 text-[11px] font-medium text-emerald-700">
                          <CheckCircle2 className="size-3" aria-hidden="true" />
                          {t.statusConnected}
                        </Badge>
                      </div>
                      <p className="truncate text-xs text-muted-foreground">{visual.summary[locale]}</p>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      title={t.disconnectBtn}
                      disabled={busyKey === src.id}
                      onClick={() => void handleDisablePluginSource(src)}
                      className="size-8 rounded-lg text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </div>
              )
            })}

            {mcpPlugins.map((plugin) => {
              const disabledSet = new Set(plugin.disabled_tools ?? [])
              const activeCount = Math.max(0, (plugin.tools?.length ?? 0) - disabledSet.size)
              return (
                <div key={plugin.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                  <div className="flex min-w-0 items-center gap-3.5">
                    {customPluginIcon()}
                    <div className="grid min-w-0 gap-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <strong className="truncate text-sm font-semibold text-foreground">{plugin.name}</strong>
                        <Badge
                          variant="outline"
                          className={`gap-1 rounded-full text-[11px] font-medium ${
                            plugin.enabled
                              ? "border-emerald-600/30 bg-emerald-500/10 text-emerald-700"
                              : "border-border bg-secondary text-muted-foreground"
                          }`}
                        >
                          {plugin.enabled ? t.statusConnected : t.statusPaused}
                        </Badge>
                        {(plugin.tools?.length ?? 0) > 0 && (
                          <span className="text-[11px] text-muted-foreground">
                            {t.toolsLabel(activeCount, plugin.tools.length)}
                          </span>
                        )}
                      </div>
                      <p className="truncate text-xs text-muted-foreground">{plugin.url}</p>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busyKey === plugin.id}
                      onClick={() => void handleToggleCustomPlugin(plugin)}
                      className="h-8 gap-1 rounded-lg text-xs"
                    >
                      {plugin.enabled ? <Pause className="size-3.5" /> : <Play className="size-3.5" />}
                      <span>{plugin.enabled ? t.pauseBtn : t.enableBtn}</span>
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      title={t.disconnectBtn}
                      disabled={busyKey === plugin.id}
                      onClick={() => void handleDeleteCustomPlugin(plugin)}
                      className="size-8 rounded-lg text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </section>

      {/* Unified Integration Discovery Grid (Scenario-based, Brand Icons, True 1-Click Connect) */}
      <section className="grid gap-4 rounded-2xl border border-border bg-card p-5 shadow-[0_6px_20px_rgba(23,25,28,0.04)]">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-bold text-foreground">{t.catalogTitle}</h3>
            {govEnforced && govStrict && (
              <Badge variant="outline" className="gap-1 rounded-full border-emerald-600/30 bg-emerald-500/10 text-[11px] font-medium text-emerald-700">
                <ShieldCheck className="size-3" />
                {locale === "zh-CN" ? "仅展示企业安全白名单" : locale === "ja-JP" ? "企業承認済みのみ表示" : "Enterprise Allowlist Only"}
              </Badge>
            )}
          </div>
          <div className="relative w-full sm:w-72">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t.searchPlaceholder}
              className="h-8 rounded-lg pl-8 text-xs"
            />
          </div>
        </div>

        {/* Work-scenario category pills */}
        <div className="flex flex-wrap items-center gap-1.5">
          {CATEGORIES.map((cat) => (
            <button
              key={cat}
              type="button"
              onClick={() => setCategory(cat)}
              className={`rounded-full px-3 py-1 text-xs font-medium transition-colors ${
                category === cat
                  ? "bg-primary text-primary-foreground shadow-xs"
                  : "bg-secondary/70 text-muted-foreground hover:bg-secondary hover:text-foreground"
              }`}
            >
              {t.categories[cat]}
            </button>
          ))}
        </div>

        {visibleCatalog.length === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">{t.noMatches}</p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {visibleCatalog.map((conn) => {
              const visual = resolvePluginVisual(conn.key, conn.name, conn.capabilities)
              const isConnected = installedKeys.has(conn.key)
              const isBusy = busyKey === conn.key
              return (
                <div
                  key={conn.key}
                  className="flex flex-col justify-between gap-3 rounded-xl border border-border/80 bg-background/60 p-4 transition-all hover:border-primary/35 hover:shadow-xs"
                >
                  <div className="flex items-start gap-3">
                    <span className={`inline-flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-xl border ${visual.bg} ${visual.fg} ${visual.border}`}>
                      {(conn as DomainryConnectorItem & { icon_url?: string }).icon_url ? (
                        <img
                          src={(conn as DomainryConnectorItem & { icon_url?: string }).icon_url}
                          alt={visual.name[locale]}
                          className="size-6 object-contain"
                          loading="lazy"
                        />
                      ) : (
                        visual.mark
                      )}
                    </span>
                    <div className="grid min-w-0 gap-1">
                      <div className="flex items-center gap-1.5">
                        <strong className="truncate text-sm font-semibold text-foreground">{visual.name[locale]}</strong>
                      </div>
                      <p className="line-clamp-2 text-xs leading-relaxed text-muted-foreground">
                        {visual.summary[locale]}
                      </p>
                    </div>
                  </div>

                  <div className="flex items-center justify-between pt-1">
                    <span className="text-[11px] text-muted-foreground">{t.categories[visual.category]}</span>
                    {isConnected ? (
                      <Badge variant="outline" className="gap-1 rounded-full border-emerald-600/30 bg-emerald-500/10 text-[11px] font-medium text-emerald-700">
                        <CheckCircle2 className="size-3" />
                        {t.connectedBadge}
                      </Badge>
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void handleOneClickConnect(conn)}
                        className="h-7 rounded-lg px-3 text-xs"
                      >
                        {isBusy ? t.connectingBtn : t.connectBtn}
                      </Button>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}

        {approvedSkills.length > 0 && (
          <div className="grid gap-2.5 border-t border-border/70 pt-4">
            <div className="flex items-center gap-2">
              <ShieldCheck className="size-4 text-emerald-600" aria-hidden="true" />
              <strong className="text-xs font-semibold text-foreground">
                {locale === "zh-CN" ? "企业已授权安全 Skill" : locale === "ja-JP" ? "企業承認済み安全スキル" : "Enterprise Approved Skills"}
              </strong>
            </div>
            <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
              {approvedSkills.map((sk) => (
                <div key={sk.plugin_key} className="flex items-start justify-between gap-3 rounded-xl border border-emerald-600/20 bg-emerald-500/[0.03] p-3.5">
                  <div className="grid gap-0.5">
                    <strong className="text-xs font-semibold text-foreground">{sk.name}</strong>
                    <p className="text-[11px] text-muted-foreground">{sk.description}</p>
                  </div>
                  <Badge variant="outline" className="shrink-0 rounded-full border-emerald-600/30 bg-emerald-500/10 text-[10px] text-emerald-700">
                    {t.connectedBadge}
                  </Badge>
                </div>
              ))}
            </div>
          </div>
        )}

        {!query.trim() && category === "all" && catalog.length > visibleCatalog.length && (
          <div className="flex justify-center pt-1">
            <Button type="button" variant="outline" size="sm" onClick={() => setShowAll(true)} className="h-8 rounded-lg text-xs">
              {t.showAllBtn(catalog.length)}
            </Button>
          </div>
        )}
        {!query.trim() && category === "all" && showAll && (
          <div className="flex justify-center pt-1">
            <Button type="button" variant="ghost" size="sm" onClick={() => setShowAll(false)} className="h-8 rounded-lg text-xs">
              {t.showFeaturedBtn}
            </Button>
          </div>
        )}
      </section>

      {/* Optional Credential Update Dialog (only opened when clicking gear icon on an installed plugin) */}
      <Dialog open={!!configTarget} onOpenChange={(open) => { if (!open) setConfigTarget(null) }}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <KeyRound className="size-4 text-primary" />
              <span>
                {configTarget
                  ? t.connectModalTitle(resolvePluginVisual(configTarget.item.connector_key, configTarget.item.name || configTarget.item.connector_key).name[locale])
                  : ""}
              </span>
              <HelpTip label={t.authTokenLabel} text={t.connectModalDesc} />
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={handleSaveCredential} className="grid gap-4">
            <div className="grid gap-1.5">
              <Label htmlFor="plugin-token">{t.authTokenLabel}</Label>
              <Input
                id="plugin-token"
                type="password"
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                placeholder={t.authTokenPlaceholder}
                autoFocus
              />
            </div>
            {configError && <p className="text-xs text-destructive" role="alert">{configError}</p>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setConfigTarget(null)}>{t.cancelBtn}</Button>
              <Button type="submit" disabled={savingConfig}>{savingConfig ? t.connectingBtn : t.confirmConnectBtn}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Minimal Custom Plugin Dialog (zero MCP/protocol jargon) */}
      <Dialog open={customOpen} onOpenChange={setCustomOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ExternalLink className="size-4 text-primary" />
              <span>{t.customModalTitle}</span>
              <HelpTip label={t.customModalTitle} text={t.customModalDesc} />
            </DialogTitle>
          </DialogHeader>
          <form onSubmit={handleConnectCustomPlugin} className="grid gap-3.5">
            <div className="grid gap-1.5">
              <Label htmlFor="custom-plugin-url">{t.customUrlLabel}</Label>
              <Input
                id="custom-plugin-url"
                value={customUrl}
                onChange={(e) => setCustomUrl(e.target.value)}
                placeholder={t.customUrlPlaceholder}
                autoFocus
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="custom-plugin-name">{t.customNameLabel}</Label>
              <Input
                id="custom-plugin-name"
                value={customName}
                onChange={(e) => setCustomName(e.target.value)}
                placeholder={t.customNamePlaceholder}
              />
            </div>
            {!allowCustomMCP && govEnforced ? (
              <>
                <div className="grid gap-1.5">
                  <Label htmlFor="custom-plugin-justification">
                    {locale === "zh-CN" ? "用途说明" : locale === "ja-JP" ? "利用目的" : "Business justification"}
                  </Label>
                  <Input
                    id="custom-plugin-justification"
                    value={customJustification}
                    onChange={(e) => setCustomJustification(e.target.value)}
                    placeholder={locale === "zh-CN" ? "说明业务场景与预期用途（请勿填写密钥或访问令牌）" : "Describe intended business use (never include API keys or tokens)"}
                    required
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="custom-plugin-capabilities">
                    {locale === "zh-CN" ? "所需能力 / 工具（可选，逗号分隔）" : locale === "ja-JP" ? "必要な機能・ツール（任意）" : "Requested capabilities / tools (optional, comma-separated)"}
                  </Label>
                  <Input
                    id="custom-plugin-capabilities"
                    value={customCapabilities}
                    onChange={(e) => setCustomCapabilities(e.target.value)}
                    placeholder="search_docs, list_issues"
                  />
                </div>
                <p className="text-xs text-muted-foreground">
                  {locale === "zh-CN"
                    ? "安全提示：接入申请不包含任何凭据。管理员批准后，再在个人连接中单独配置凭据并由 Secret 托管。"
                    : "Security note: Access requests never store credentials. Configure credentials separately after admin approval."}
                </p>
              </>
            ) : (
              <div className="grid gap-1.5">
                <Label htmlFor="custom-plugin-token">{t.customTokenLabel}</Label>
                <Input
                  id="custom-plugin-token"
                  type="password"
                  value={customToken}
                  onChange={(e) => setCustomToken(e.target.value)}
                  placeholder={t.customTokenPlaceholder}
                />
              </div>
            )}
            {customError && <p className="text-xs text-destructive" role="alert">{customError}</p>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCustomOpen(false)}>{t.cancelBtn}</Button>
              <Button type="submit" disabled={customConnecting || !customUrl.trim()}>
                {customConnecting ? t.connectingBtn : t.customSubmitBtn}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      </>
      )}
    </div>
  )
}
