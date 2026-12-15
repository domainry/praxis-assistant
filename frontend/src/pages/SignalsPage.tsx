import type { AppLocale } from "@/lib/app-locale"
import { PLUGIN_HUB_COPY } from "@/lib/plugin-catalog"
import { ContextInboxPage } from "./ContextInboxPage"
import { SourcesPage } from "./SourcesPage"

export function SignalsPage({
  view,
  locale = "zh-CN",
  onConvertedToTodo,
}: {
  view: "inbox" | "sources"
  locale?: AppLocale
  onConvertedToTodo: () => void
}) {
  const t = PLUGIN_HUB_COPY[locale] ?? PLUGIN_HUB_COPY["zh-CN"]
  const inboxLocale = locale === "en-US" ? "en-US" : "zh-CN"
  return (
    <div className="grid gap-5">
      <div className="library-header">
        <div>
          <h2>{view === "sources" ? t.pageTitle : t.signalsTitle}</h2>
          <span>{view === "sources" ? t.pageSubtitle : t.signalsSubtitle}</span>
        </div>
      </div>
      {view === "sources" ? (
        <SourcesPage locale={locale} />
      ) : (
        <ContextInboxPage locale={inboxLocale} onConvertedToTodo={onConvertedToTodo} />
      )}
    </div>
  )
}
