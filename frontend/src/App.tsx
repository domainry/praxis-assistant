import { useEffect, useRef, useState, type FormEvent, type MouseEvent, type ReactNode } from "react"
import {
  Activity, AudioLines, BookUser, CalendarDays, ChevronDown, ContactRound, Layers, Mic,
  Plug, Radio, Smartphone, Sparkles, SquareCheckBig, Sun, UsersRound, type LucideIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"

import { authClient, IdentityError, type IdentitySession } from "./auth-client"
import { ClipDevices } from "./ClipDevices"
import { clearAllAskHistories } from "./lib/ask-history"
import { clearAllLocalHighlights } from "./lib/recording-highlights"
import { AskAIPage } from "./pages/AskAIPage"
import { NotificationBell } from "./components/NotificationBell"
import { SystemHealthButton } from "./components/SystemHealthButton"
import { showErrorToast, ToastHost } from "./components/ToastHost"
import { UserAccountMenu } from "./components/UserAccountMenu"
import { friendlyErrorMessage } from "./lib/friendly-error"
import { loadAppLocale, saveAppLocale, SHELL_COPY, type AppLocale } from "./lib/app-locale"
import copy from "./locales/zh-CN.json"
import type { DirectoryView } from "./OccasionWorkspace"
import { PeoplePage } from "./pages/PeoplePage"
import { SignalsPage } from "./pages/SignalsPage"
import { TodayHubPage } from "./pages/TodayHubPage"
import { TodosPage } from "./pages/TodosPage"
import { WorkHubPage } from "./pages/WorkHubPage"
import { projectClient, type ProjectStatus } from "./project-client"
import { RecordingArchive } from "./RecordingArchive"
import type { RecordingCaptureControls } from "./RecordingCapture"

type AuthState =
  | { kind: "loading" }
  | { kind: "anonymous"; message?: string }
  | { kind: "authenticated"; session: IdentitySession }

function RecorderBrand() {
  return <div className="recorder-brand"><span className="recorder-brand-mark" aria-hidden="true"><i /><i /><i /><i /><i /></span><div><strong>Praxis</strong><span>Memory · Work</span></div></div>
}

function LoginPage({ initialMessage, onAuthenticated }: { initialMessage?: string; onAuthenticated: (session: IdentitySession) => void }) {
  const [mode, setMode] = useState<"sso" | "local">("sso")
  const [login, setLogin] = useState("")
  const [password, setPassword] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState(initialMessage)

  useEffect(() => {
    if (initialMessage) return
    let active = true
    void authClient.loginMode().then((next) => { if (active) setMode(next) })
    return () => { active = false }
  }, [initialMessage])

  async function begin() {
    setSubmitting(true)
    setError("")
    try {
      await authClient.beginEnterpriseSSO()
    } catch {
      setError("暂时无法连接公司登录服务，请稍后重试。")
      setSubmitting(false)
    }
  }

  async function submitLocal(event: FormEvent) {
    event.preventDefault()
    if (!login.trim() || !password) {
      setError("请输入账号和密码。")
      return
    }
    setSubmitting(true)
    setError("")
    try {
      onAuthenticated(await authClient.login(login.trim(), password))
    } catch (cause) {
      setError(friendlyErrorMessage(cause, { fallback: "登录失败，请检查账号和密码。" }))
      setSubmitting(false)
    }
  }

  return <main className="login-page">
    <aside className="login-story">
      <RecorderBrand />
      <div className="login-story-copy">
        <p className="eyebrow normal-case">Praxis · Personal Memory &amp; Work</p>
        <h1>{"听见每次对话\n推进每件要事"}</h1>
        <p>随手记录想法、访谈和讨论，整理要点与待办，随时回听原声。</p>
      </div>
      <div className="login-signal-grid"><span>三语声纹识别</span><span>AI 摘要与记忆</span><span>Todo 与 Ask AI</span></div>
    </aside>
    <section className="login-panel" aria-labelledby="login-title">
      <div className="login-card">
        <div className="login-mobile-brand">
          <RecorderBrand />
          <p className="muted text-xs">听见每次对话，推进每件要事 · 录音、声纹、记忆与个人 Todo 一体化工作台</p>
        </div>
        <div><p className="eyebrow">{mode === "local" ? "个人工作区" : "企业工作区"}</p><h2 id="login-title">{copy.loginTitle}</h2>
          <p className="muted">{mode === "local" ? "使用本地工作区账号登录 Praxis。" : copy.loginDescription}</p></div>
        {error && <p className="error-banner" role="alert">{error}</p>}
        {mode === "local" ? (
          <form className="grid gap-4" onSubmit={submitLocal}>
            <div className="grid gap-1.5">
              <Label htmlFor="local-login-id">账号</Label>
              <Input id="local-login-id" autoComplete="username" value={login} onChange={(e) => setLogin(e.target.value)} disabled={submitting} placeholder="admin" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="local-login-password">密码</Label>
              <Input id="local-login-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} disabled={submitting} />
            </div>
            <Button type="submit" className="h-12 w-full text-base" disabled={submitting}>
              {submitting ? copy.loggingIn : "登录工作台"}
            </Button>
          </form>
        ) : (
          <Button type="button" className="h-12 w-full text-base" disabled={submitting} onClick={() => void begin()}>
            {submitting ? copy.loggingIn : copy.login}
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true"><path d="M4 12h16m-7-7 7 7-7 7"/></svg>
          </Button>
        )}
      </div>
    </section>
  </main>
}

function ForcePasswordChangePage({ session, onChanged }: { session: IdentitySession; onChanged: (next: IdentitySession) => void }) {
  const [currentPassword, setCurrentPassword] = useState("")
  const [newPassword, setNewPassword] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState("")

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!currentPassword || !newPassword) {
      setError("请填写当前密码和新密码。")
      return
    }
    setSubmitting(true)
    setError("")
    try {
      onChanged(await authClient.changePassword(currentPassword, newPassword))
    } catch (cause) {
      setError(friendlyErrorMessage(cause, { fallback: "修改密码失败。" }))
      setSubmitting(false)
    }
  }

  return <main className="login-page">
    <aside className="login-story">
      <RecorderBrand />
      <div className="login-story-copy">
        <p className="eyebrow normal-case">首次登录安全设置</p>
        <h1>{"设置个人密码\n开启 Praxis"}</h1>
        <p>首次登录工作区需要修改初始密码以保护你的录音与个人记忆数据。</p>
      </div>
    </aside>
    <section className="login-panel" aria-labelledby="force-password-title">
      <div className="login-card">
        <div>
          <p className="eyebrow">{session.user.name || session.user.email || "当前用户"}</p>
          <h2 id="force-password-title">请修改初始密码</h2>
        </div>
        {error && <p className="error-banner" role="alert">{error}</p>}
        <form className="grid gap-4" onSubmit={submit}>
          <div className="grid gap-1.5">
            <Label htmlFor="current-password">当前初始密码</Label>
            <Input id="current-password" type="password" value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} disabled={submitting} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="new-password">新密码（至少 12 位）</Label>
            <Input id="new-password" type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} disabled={submitting} />
          </div>
          <Button type="submit" className="h-12 w-full text-base" disabled={submitting}>
            {submitting ? "正在保存…" : "保存新密码并进入"}
          </Button>
        </form>
      </div>
    </section>
  </main>
}

const navIcons = {
  today: Sun, overview: Mic, todos: SquareCheckBig, people: ContactRound, voiceprints: AudioLines,
  context: Activity, sources: Plug, ask: Sparkles, occasions: CalendarDays, scenes: Layers,
  contacts: ContactRound, devices: Smartphone,
}

function NavigationGroup({ id, icon: Icon, label, expanded, active, onToggle, children }: {
  id: string
  icon: LucideIcon
  label: string
  expanded: boolean
  active: boolean
  onToggle: () => void
  children: ReactNode
}) {
  return <div>
    <button type="button" className="directory-toggle" aria-expanded={expanded}
      aria-controls={id} data-active={active} onClick={onToggle}>
      <Icon aria-hidden="true" />
      <span>{label}</span>
      <ChevronDown aria-hidden="true" />
    </button>
    <div id={id} className="sidebar-submenu" hidden={!expanded}>{children}</div>
  </div>
}

const directoryReadGrants: Record<DirectoryView, string> = {
  occasions: "occasion.read", scenes: "scene.read", contacts: "contact.read",
}
const shellDestinations = [
  { id: "overview", label: copy.overview },
  { id: "directory", label: copy.directory },
  { id: "voiceprints", label: copy.voiceprints },
  { id: "devices", label: copy.devices },
] as const
type WorkDestinationID = "today" | "todos" | "people" | "voiceprints" | "context" | "sources" | "ask" | "work-agent"
type DestinationID = Exclude<(typeof shellDestinations)[number]["id"], "directory"> | DirectoryView | WorkDestinationID

function ProductShell({ session, onLogout }: { session: IdentitySession; onLogout: () => Promise<void> }) {
  const [navigationOpen, setNavigationOpen] = useState(false)
  const [expanded, setExpanded] = useState(true)
  const [hash, setHash] = useState(() => window.location.hash)
  const [status, setStatus] = useState<{ kind: "loading" } | { kind: "ready"; value: ProjectStatus } | { kind: "failed"; message: string }>({ kind: "loading" })
  const [loggingOut, setLoggingOut] = useState(false)
  const [captureStatusTarget, setCaptureStatusTarget] = useState<HTMLDivElement | null>(null)
  const [clipImportRevision, setClipImportRevision] = useState(0)
  const [clipPlayback, setClipPlayback] = useState<{ recordingID: string; startMS?: number; segmentID?: string; nonce: number }>()
  const [selectedContactID, setSelectedContactID] = useState<string>("")
  const [locale, setLocale] = useState<AppLocale>(() => loadAppLocale())
  const [peopleExpanded, setPeopleExpanded] = useState(true)
  const [signalsExpanded, setSignalsExpanded] = useState(true)
  const shellCopy = SHELL_COPY[locale]
  const workLocale = locale === "en-US" ? "en-US" : "zh-CN"

  function changeLocale(next: AppLocale) {
    setLocale(next)
    saveAppLocale(next)
  }
  const capture = useRef<RecordingCaptureControls>(null)
  const navigationToggle = useRef<HTMLButtonElement>(null)
  const navigation = useRef<HTMLElement>(null)
  const navigationBackdrop = useRef<HTMLDivElement>(null)
  const displayName = session.user.email || session.user.name || copy.currentUser
  const directoryViews = (Object.keys(directoryReadGrants) as DirectoryView[])
    .filter((view) => session.permissions?.includes(directoryReadGrants[view]))
  const showVoiceprints = directoryViews.includes("contacts")
  const showDevices = session.permissions?.includes("recording.save_audio") ?? false
  const showWork = (session.permissions?.includes("todo_item.read") || session.permissions?.includes("context_item.read")) ?? false
  const visibleDestinations = { overview: true, directory: directoryViews.length > 0, voiceprints: showVoiceprints, devices: showDevices }
  const destinations = shellDestinations.filter(({ id }) => visibleDestinations[id])
  const directoryView = !showWork ? directoryViews.find(id => "#" + id === hash) : undefined
  const workView: WorkDestinationID | undefined = showWork
    ? (hash === "" || hash === "#today" ? "today"
      : hash === "#work-agent" ? "work-agent"
      : hash === "#todos" ? "todos"
      : hash === "#context" ? "context"
      : hash === "#sources" ? "sources"
      : hash === "#ask" ? "ask"
      : hash === "#voiceprints" ? "voiceprints"
      : hash === "#people" || hash === "#contacts" ? "people"
      : undefined)
    : undefined
  const section: DestinationID = directoryView ?? workView ?? (hash === "#voiceprints" && showVoiceprints ? "voiceprints"
    : hash === "#devices" && showDevices ? "devices" : "overview")
  const pageTitle = section === "today" ? "今日概览" : section === "todos" ? "TODO" : section === "people" ? "联系人" : section === "voiceprints" ? "声纹库" : section === "context" ? "消息收件箱" : section === "sources" ? "插件与集成" : section === "ask" ? "Ask AI" : copy[section as keyof typeof copy] ?? "Praxis"

  useEffect(() => {
    if (!showWork) return
    function onShortcut(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault()
        window.location.hash = "#ask"
        setHash("#ask")
      }
    }
    window.addEventListener("keydown", onShortcut)
    return () => window.removeEventListener("keydown", onShortcut)
  }, [showWork])
  const isWorkSection = Boolean(workView)
  const recorderSection = isWorkSection ? "overview" : (section as Exclude<DestinationID, WorkDestinationID>)

  useEffect(() => {
    if (directoryView) setExpanded(true)
  }, [directoryView])

  useEffect(() => {
    document.title = pageTitle + " · Praxis"
    return () => { document.title = "Praxis" }
  }, [pageTitle])

  useEffect(() => {
    function updateSection() { setHash(window.location.hash) }
    window.addEventListener("hashchange", updateSection)
    return () => window.removeEventListener("hashchange", updateSection)
  }, [])

  useEffect(() => {
    if (!navigationOpen) return
    const desktop = window.matchMedia?.("(min-width: 48rem)")
    function close() {
      setNavigationOpen(false)
      navigationToggle.current?.focus()
    }
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape" && !event.defaultPrevented) {
        event.preventDefault()
        close()
      }
    }
    function dismissBackdrop(event: PointerEvent) {
      if (event.target === navigationBackdrop.current) {
        event.preventDefault()
        close()
      }
    }
    function resize(event: MediaQueryListEvent) {
      if (event.matches) setNavigationOpen(false)
    }
    navigation.current?.querySelector<HTMLElement>(
      '.directory-toggle[data-active="true"][aria-expanded="false"], [aria-current="page"]'
    )?.focus()
    document.addEventListener("keydown", escape)
    document.addEventListener("pointerdown", dismissBackdrop)
    desktop?.addEventListener("change", resize)
    return () => {
      document.removeEventListener("keydown", escape)
      document.removeEventListener("pointerdown", dismissBackdrop)
      desktop?.removeEventListener("change", resize)
    }
  }, [navigationOpen])

  function selectDestination(event: MouseEvent<HTMLAnchorElement>, id: DestinationID) {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    setHash("#" + id)
    setNavigationOpen(false)
    window.requestAnimationFrame(() => {
      const destination = document.getElementById(id)
      destination?.scrollIntoView?.({ block: "start" })
      destination?.focus({ preventScroll: true })
    })
  }

  function navigationLink(id: keyof typeof navIcons, label: string) {
    const Icon = navIcons[id]
    return <a key={id} href={"#" + id} data-product-navigation-item={id} data-product-navigation-kind="task"
      aria-current={section === id ? "page" : undefined} onClick={event => selectDestination(event, id)}>
      <Icon aria-hidden="true" />
      <span>{label}</span>
    </a>
  }

  function loadStatus() {
    setStatus({ kind: "loading" })
    void projectClient.status()
      .then((value) => setStatus({ kind: "ready", value }))
      .catch((cause) => setStatus({ kind: "failed", message: cause instanceof Error ? cause.message : "无法连接产品后端" }))
  }

  async function logout() {
    setLoggingOut(true)
    try {
      if (capture.current && !(await capture.current.checkpointBeforeLogout())) {
        showErrorToast("录音的最后一段未能写入本机。请检查本地草稿后再退出。")
        return
      }
      clearAllLocalHighlights()
      clearAllAskHistories()
      await onLogout()
    } catch (cause) {
      showErrorToast(cause, "暂时无法退出登录，请重试。")
    } finally {
      setLoggingOut(false)
    }
  }

  useEffect(() => {
    let active = true
    setStatus({ kind: "loading" })
    void projectClient.status()
      .then((value) => { if (active) setStatus({ kind: "ready", value }) })
      .catch((cause) => {
        if (active) setStatus({ kind: "failed", message: cause instanceof Error ? cause.message : "无法连接产品后端" })
      })
    return () => { active = false }
  }, [])

  useEffect(() => {
    // The fragment target may mount after the browser first tries to scroll to it.
    if (status.kind === "ready" && section !== "overview") {
      document.getElementById(section)?.scrollIntoView?.({ block: "start" })
    }
  }, [status.kind])

  return (
    <div className="product-shell">
      <header className="app-header">
        <Button
          ref={navigationToggle}
          className="navigation-toggle max-[380px]:px-2 md:hidden"
          type="button"
          variant="outline"
          aria-expanded={navigationOpen}
          aria-controls="primary-navigation"
          onClick={() => setNavigationOpen((open) => !open)}
        >
          {copy.navigationToggle}
        </Button>
        <strong className="truncate md:hidden">{pageTitle}</strong>
        <div className="capture-status-slot" ref={setCaptureStatusTarget} />
        <div className="ml-auto flex items-center gap-2">
          {status.kind === "ready" && (
            <SystemHealthButton
              status={status.value}
              showDevices={showDevices}
              onRefresh={loadStatus}
              onOpenDevices={() => { window.location.hash = "#devices"; setHash("#devices"); setNavigationOpen(false) }}
            />
          )}
          {showWork && <NotificationBell accountScope={`${session.tenant_id}:${session.user.user_id}`} onNavigate={(target) => { window.location.hash = "#" + target; setHash("#" + target); setNavigationOpen(false) }} />}
          <span className="hidden h-4 w-px bg-border sm:inline-block" aria-hidden="true" />
          <UserAccountMenu
            displayName={session.user.name || session.user.email || copy.currentUser}
            email={session.user.email}
            locale={locale}
            loggingOut={loggingOut}
            onChangeLocale={changeLocale}
            onLogout={() => void logout()}
          />
        </div>
      </header>
      <div className="app-frame">
        {navigationOpen && <div ref={navigationBackdrop} className="navigation-backdrop" aria-hidden="true" />}
        <nav ref={navigation} data-product-navigation id="primary-navigation"
          className={navigationOpen ? "app-navigation is-open" : "app-navigation"} aria-label={copy.navigation}>
          <RecorderBrand />
          {showWork ? (
            <>
              {navigationLink("today", shellCopy.today)}
              {navigationLink("overview", shellCopy.recordings)}
              {navigationLink("todos", shellCopy.todos)}
              <NavigationGroup id="people-menu" icon={UsersRound} label={shellCopy.people} expanded={peopleExpanded}
                active={section === "people" || section === "voiceprints"} onToggle={() => setPeopleExpanded(v => !v)}>
                {navigationLink("people", shellCopy.peopleDirectory)}
                {navigationLink("voiceprints", shellCopy.voiceprints)}
              </NavigationGroup>
              <NavigationGroup id="signals-menu" icon={Radio} label={shellCopy.signals} expanded={signalsExpanded}
                active={section === "context" || section === "sources"} onToggle={() => setSignalsExpanded(v => !v)}>
                {navigationLink("context", shellCopy.signalStream)}
                {navigationLink("sources", shellCopy.sourceManager)}
              </NavigationGroup>
              {navigationLink("ask", shellCopy.askAI)}
            </>
          ) : (
            destinations.map(({ id, label }) => id === "directory" ? (
              <NavigationGroup key={id} id="directory-menu" icon={BookUser} label={label} expanded={expanded}
                active={!!directoryView} onToggle={() => setExpanded(value => !value)}>
                {directoryViews.map(view => navigationLink(view, copy[view]))}
              </NavigationGroup>
            ) : navigationLink(id, label))
          )}
        </nav>
        <main data-page={directoryView ? "directory" : section} className="app-content" id="overview" tabIndex={-1} inert={loggingOut || navigationOpen}>
          {status.kind === "loading" && <p className="eyebrow" role="status">正在连接服务…</p>}
          {status.kind === "ready" && <p className="connected">服务已连接</p>}
          {status.kind === "ready" && status.value.components?.asr && status.value.components.asr.status !== "ready" && (
            <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/8 px-4 py-2.5 text-xs text-amber-900" role="status">
              <span>
                <strong>
                  {status.value.components.asr.status === "loading" ? "推理模型加载中：" : "语音分析服务暂不可用："}
                </strong>
                {status.value.components.asr.detail || "录音保存与回放正常可用，转录与声纹分析稍后可重试。"}
                {status.value.components.asr.recovery ? `（${status.value.components.asr.recovery}）` : ""}
              </span>
              <Button type="button" variant="outline" size="sm" className="h-7 rounded-lg text-xs" onClick={loadStatus}>重新检查</Button>
            </div>
          )}
          {status.kind === "failed" && (
            <div className="error-banner" role="alert">
              <span>{status.message}</span>
              <Button type="button" variant="outline" onClick={loadStatus}>重试连接</Button>
            </div>
          )}
          {section === "overview" && <h1>{copy.overview}</h1>}
          {status.kind === "ready" && <div hidden={isWorkSection}>
            <RecordingArchive key={session.session_id} tenant={session.tenant_id} user={session.user.user_id} captureRef={capture}
              captureStatusTarget={section === "overview" ? null : captureStatusTarget} directoryViews={directoryViews} showVoiceprints={showVoiceprints} section={recorderSection}
              clipImportRevision={clipImportRevision} clipPlayback={clipPlayback}
              canDelete={session.permissions?.includes("recording.delete_session") ?? false} />
            {showDevices && <ClipDevices key={`clip-devices-${session.session_id}`}
              owner={{ tenant: session.tenant_id, user: session.user.user_id }}
              onImported={() => setClipImportRevision((value) => value + 1)}
              onOpen={(recordingID) => setClipPlayback({ recordingID, startMS: 0, nonce: Date.now() })} />}
          </div>}
          {status.kind === "ready" && workView === "today" && <TodayHubPage
            userName={displayName}
            onStartRecording={() => {
              window.location.hash = "#overview"
              setHash("#overview")
              capture.current?.startNow?.()
            }}
            onOpenRecordings={() => {
              window.location.hash = "#overview"
              setHash("#overview")
            }}
            onOpenRecording={(recordingID, startMS, segmentID) => {
              window.location.hash = "#overview"
              setHash("#overview")
              setClipPlayback({ recordingID, startMS, segmentID, nonce: Date.now() })
            }}
            onOpenTodos={() => { window.location.hash = "#todos"; setHash("#todos") }}
            onOpenPeople={(contactID) => {
              if (contactID) setSelectedContactID(contactID)
              window.location.hash = "#people"
              setHash("#people")
            }}
            onOpenSignals={() => { window.location.hash = "#context"; setHash("#context") }}
            onOpenAskAI={() => { window.location.hash = "#ask"; setHash("#ask") }}
          />}
          {status.kind === "ready" && workView === "work-agent" && <WorkHubPage
            locale="zh-CN"
            onNavigate={(route) => { window.location.hash = "#" + route; setHash("#" + route) }}
            onOpenRecording={(recordingID) => {
              window.location.hash = "#overview"
              setHash("#overview")
              setClipPlayback({ recordingID, startMS: 0, nonce: Date.now() })
            }}
          />}
          {status.kind === "ready" && workView === "todos" && <TodosPage
            locale={workLocale}
            onOpenRecording={(recordingID) => {
              window.location.hash = "#overview"
              setHash("#overview")
              setClipPlayback({ recordingID, startMS: 0, nonce: Date.now() })
            }}
          />}
          {status.kind === "ready" && (workView === "people" || workView === "voiceprints") && <PeoplePage
            view={workView === "voiceprints" ? "voiceprints" : "people"}
            initialContactID={selectedContactID || undefined}
            onOpenPlayback={(location) => {
              window.location.hash = "#overview"
              setHash("#overview")
              setClipPlayback({
                recordingID: location.recording_id,
                startMS: location.start_ms,
                segmentID: location.segment_id,
                nonce: Date.now(),
              })
            }}
          />}
          {status.kind === "ready" && (workView === "context" || workView === "sources") && <SignalsPage
            view={workView === "sources" ? "sources" : "inbox"}
            locale={locale}
            onConvertedToTodo={() => { window.location.hash = "#todos"; setHash("#todos") }}
          />}
          {status.kind === "ready" && workView === "ask" && <AskAIPage
            locale={locale}
            onOpenRecording={(recordingID, startMS, segmentID) => {
              window.location.hash = "#overview"
              setHash("#overview")
              setClipPlayback({ recordingID, startMS, segmentID, nonce: Date.now() })
            }}
            onOpenTodos={() => { window.location.hash = "#todos"; setHash("#todos") }}
            onOpenPeople={(contactID) => {
              if (contactID) setSelectedContactID(contactID)
              window.location.hash = "#people"
              setHash("#people")
            }}
            onOpenSignals={() => { window.location.hash = "#context"; setHash("#context") }}
          />}
        </main>
      </div>
      <ToastHost />
    </div>
  )
}

export default function App() {
  const [auth, setAuth] = useState<AuthState>({ kind: "loading" })

  useEffect(() => {
    let active = true
    const returning = window.location.pathname === "/auth/callback"
    void authClient.refresh()
      .then((session) => { if (active) setAuth({ kind: "authenticated", session }) })
      .catch((error) => {
        if (!active) return
        const message = !returning && error instanceof IdentityError && [401, 403].includes(error.status)
          ? undefined : "公司登录未完成，请重新登录。"
        setAuth({ kind: "anonymous", message })
      })
    return () => { active = false }
  }, [])

  if (auth.kind === "loading") {
    return <main className="loading-screen" role="status">正在恢复会话…</main>
  }
  if (auth.kind === "anonymous") {
    return <LoginPage initialMessage={auth.message} onAuthenticated={(session) => setAuth({ kind: "authenticated", session })} />
  }
  if (auth.session.must_change_password) {
    return <ForcePasswordChangePage session={auth.session} onChanged={(session) => setAuth({ kind: "authenticated", session })} />
  }
  return (
    <ProductShell
      session={auth.session}
      onLogout={async () => {
        await authClient.logout(auth.session)
        setAuth({ kind: "anonymous" })
      }}
    />
  )
}
