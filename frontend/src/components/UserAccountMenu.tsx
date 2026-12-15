import { Check, ChevronDown, Globe, LogOut } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { SHELL_COPY, type AppLocale } from "@/lib/app-locale"

const LOCALE_OPTIONS: Array<{ id: AppLocale; label: string }> = [
  { id: "zh-CN", label: "中文" },
  { id: "en-US", label: "English" },
  { id: "ja-JP", label: "日本語" },
]

function initialsOf(name: string): string {
  const trimmed = name.trim()
  if (!trimmed) return "U"
  const parts = trimmed.split(/[\s@._-]+/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase()
}

export function UserAccountMenu({
  displayName,
  email,
  locale,
  loggingOut,
  onChangeLocale,
  onLogout,
}: {
  displayName: string
  email?: string
  locale: AppLocale
  loggingOut: boolean
  onChangeLocale: (next: AppLocale) => void
  onLogout: () => void
}) {
  const t = SHELL_COPY[locale]
  const primaryLabel = email || displayName

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label="用户账号菜单"
          className="h-9 gap-2 rounded-full pl-1.5 pr-2.5 text-xs font-medium text-foreground hover:bg-secondary"
        >
          <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-primary/12 text-[11px] font-bold text-primary">
            {initialsOf(displayName || email || "U")}
          </span>
          <span className="hidden max-w-[130px] truncate text-xs font-semibold sm:inline">{displayName}</span>
          <ChevronDown className="size-3.5 text-muted-foreground" aria-hidden="true" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" side="bottom" sideOffset={8} className="w-60 p-1.5">
        <div className="border-b border-border px-2.5 py-2">
          <p className="truncate text-sm font-semibold text-foreground">{displayName}</p>
          {primaryLabel && primaryLabel !== displayName && (
            <p className="truncate text-xs text-muted-foreground">{primaryLabel}</p>
          )}
        </div>

        <div className="border-b border-border py-1.5">
          <div className="flex items-center gap-1.5 px-2.5 pb-1 text-[11px] font-semibold text-muted-foreground">
            <Globe className="size-3" aria-hidden="true" />
            <span>{t.languageLabel}</span>
          </div>
          <div className="grid gap-0.5">
            {LOCALE_OPTIONS.map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => onChangeLocale(opt.id)}
                className={`flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-left text-xs transition-colors ${
                  locale === opt.id ? "bg-accent font-semibold text-primary" : "text-foreground hover:bg-secondary"
                }`}
              >
                <span>{opt.label}</span>
                {locale === opt.id && <Check className="size-3.5" aria-hidden="true" />}
              </button>
            ))}
          </div>
        </div>

        <div className="pt-1.5">
          <button
            type="button"
            data-product-session-control="logout"
            disabled={loggingOut}
            onClick={onLogout}
            className="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-destructive transition-colors hover:bg-destructive/8 disabled:opacity-50"
          >
            <LogOut className="size-3.5" aria-hidden="true" />
            <span>{loggingOut ? t.loggingOut : t.logout}</span>
          </button>
        </div>
      </PopoverContent>
    </Popover>
  )
}
