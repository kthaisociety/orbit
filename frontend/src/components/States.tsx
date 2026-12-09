import { Icon } from './Icon'

export function EmptyState({ title, description }: { title: string; description?: string }) {
  return (
    <div className="flex flex-col items-center justify-center py-10 text-center">
      <Icon name="info" className="size-6 text-muted" />
      <p className="mt-3 text-sm font-medium text-secondary">{title}</p>
      {description && <p className="mt-1 max-w-sm text-sm text-muted">{description}</p>}
    </div>
  )
}

export function ErrorState({ title, message, onRetry }: { title: string; message: string; onRetry: () => void }) {
  return (
    <div role="alert" className="mt-section rounded-lg bg-card p-card">
      <div className="flex items-start gap-4">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-icon text-heading">
          <Icon name="alert" />
        </span>
        <div>
          <h2 className="text-lg font-semibold text-heading">{title}</h2>
          <p className="mt-1 text-sm text-secondary">{message}</p>
          <button
            type="button"
            onClick={onRetry}
            className="mt-5 inline-flex items-center gap-2 rounded-md bg-ivory px-4 py-2 text-sm font-semibold text-sidebar hover:bg-heading"
          >
            <Icon name="refresh" className="size-4" />
            Try again
          </button>
        </div>
      </div>
    </div>
  )
}

export function LoadingState({ label }: { label: string }) {
  return (
    <div role="status" aria-live="polite" className="mt-section">
      <span className="sr-only">{label}</span>
      <div aria-hidden="true" className="animate-pulse motion-reduce:animate-none">
        <div className="grid gap-cards sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="h-40 rounded-lg bg-card" />
          ))}
        </div>
        <div className="mt-section h-6 w-56 rounded bg-card" />
        <div className="mt-5 grid gap-cards xl:grid-cols-2">
          {[0, 1].map((i) => (
            <div key={i} className="h-96 rounded-lg bg-card" />
          ))}
        </div>
      </div>
    </div>
  )
}
