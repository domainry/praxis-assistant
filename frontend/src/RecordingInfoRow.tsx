import type { ReactNode } from "react"
import type { LucideIcon } from "lucide-react"

export function RecordingInfoRow({ icon: Icon, title, description, action, children }: {
  icon: LucideIcon
  title: string
  description: ReactNode
  action?: ReactNode
  children?: ReactNode
}) {
  return <section className="recording-info-row" aria-label={title}>
    <div className="recording-info-line">
      <span className="recording-info-icon"><Icon size={18} aria-hidden="true" /></span>
      <div className="min-w-0">
        <h3>{title}</h3>
        <div className="recording-info-description">{description}</div>
      </div>
      {action && <div className="recording-info-action">{action}</div>}
    </div>
    {children}
  </section>
}
