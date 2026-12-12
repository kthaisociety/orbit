import { useEffect, useId, useRef, type ReactNode } from 'react'
import { Icon } from './Icon'

const focusable = 'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled])'

// Dialog is a modal like the mobile menu: focus moves in and is trapped, Escape or the backdrop closes it
// (not while busy), and focus returns to whatever opened it.
export function Dialog({
  title,
  description,
  children,
  onClose,
  busy = false,
}: {
  title: string
  description?: ReactNode
  children: ReactNode
  onClose: () => void
  busy?: boolean
}) {
  const panel = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const descriptionId = useId()
  const close = useRef(onClose)
  const busyRef = useRef(busy)
  useEffect(() => {
    close.current = onClose
    busyRef.current = busy
  }, [onClose, busy])

  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    const first = panel.current?.querySelector<HTMLElement>('input, select, textarea') ?? panel.current?.querySelector<HTMLElement>(focusable)
    first?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busyRef.current) close.current()
      if (e.key !== 'Tab' || !panel.current) return
      const items = [...panel.current.querySelectorAll<HTMLElement>(focusable)]
      if (items.length === 0) return
      const [head, tail] = [items[0], items[items.length - 1]]
      if (e.shiftKey && document.activeElement === head) {
        e.preventDefault()
        tail.focus()
      } else if (!e.shiftKey && document.activeElement === tail) {
        e.preventDefault()
        head.focus()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      opener?.focus()
    }
  }, [])

  return (
    <div className="fixed inset-0 z-40 flex items-center justify-center px-4">
      <div className="absolute inset-0 bg-sidebar/70" aria-hidden="true" onClick={() => !busy && onClose()} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        className="relative w-full max-w-lg rounded-lg bg-sidebar p-card shadow-xl"
      >
        <div className="flex items-start justify-between gap-4">
          <h2 id={titleId} className="text-lg font-semibold text-heading">
            {title}
          </h2>
          <button
            type="button"
            onClick={onClose}
            disabled={busy}
            className="-mr-2 -mt-2 flex size-10 shrink-0 items-center justify-center rounded-md text-heading hover:bg-nav-active disabled:opacity-60"
          >
            <Icon name="close" />
            <span className="sr-only">Close</span>
          </button>
        </div>
        {description && (
          <div id={descriptionId} className="mt-2 text-sm text-secondary">
            {description}
          </div>
        )}
        <div className="mt-5">{children}</div>
      </div>
    </div>
  )
}

// Buttons and fields shared by Orbit's dialogs and forms.
export const primaryButton =
  'inline-flex items-center justify-center gap-2 rounded-md bg-ivory px-4 py-2 text-sm font-semibold text-sidebar hover:bg-heading disabled:cursor-wait disabled:opacity-70'
export const secondaryButton =
  'inline-flex items-center justify-center gap-2 rounded-md border border-icon px-4 py-2 text-sm font-medium text-secondary hover:bg-nav-active hover:text-heading disabled:opacity-60'
export const fieldClass = 'mt-1.5 w-full rounded-md border border-icon bg-card px-3 py-2 text-sm text-heading'

// FormError is an error in words with an ivory accent: Orbit has no red.
export function FormError({ message }: { message: string }) {
  if (!message) return null
  return (
    <p role="alert" className="mt-4 flex items-start gap-2 border-l-2 border-ivory pl-3 text-sm text-secondary">
      <Icon name="alert" className="mt-0.5 size-4 shrink-0" />
      {message}
    </p>
  )
}

export function DialogActions({ children }: { children: ReactNode }) {
  return <div className="mt-6 flex flex-wrap justify-end gap-3">{children}</div>
}
