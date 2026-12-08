import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <div className={`rounded-lg bg-card p-card ${className}`}>{children}</div>
}

export function StatCard({ label, value, detail, icon }: { label: string; value: string; detail: string; icon: IconName }) {
  return (
    <Card className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-sm font-medium text-secondary">{label}</h3>
        <span className="flex size-9 items-center justify-center rounded-full bg-icon text-heading">
          <Icon name={icon} className="size-[18px]" />
        </span>
      </div>
      <p className="text-3xl font-semibold tabular-nums tracking-tight text-heading">{value}</p>
      <p className="text-sm text-muted">{detail}</p>
    </Card>
  )
}

// `id` names the region for assistive technology.
export function ChartCard({
  id,
  title,
  description,
  children,
  className = '',
}: {
  id: string
  title: string
  description?: string
  children: ReactNode
  className?: string
}) {
  return (
    <section aria-labelledby={id} className={`min-w-0 rounded-lg bg-card p-card ${className}`}>
      <h3 id={id} className="text-lg font-semibold text-heading">
        {title}
      </h3>
      {description && <p className="mt-1.5 max-w-prose text-sm text-muted">{description}</p>}
      <div className="mt-6">{children}</div>
    </section>
  )
}

export function Section({ id, title, description, children }: { id: string; title: string; description?: string; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className="mt-section">
      <h2 id={id} className="text-xl font-semibold tracking-tight text-heading">
        {title}
      </h2>
      {description && <p className="mt-1.5 max-w-3xl text-base text-primary">{description}</p>}
      <div className="mt-5">{children}</div>
    </section>
  )
}
