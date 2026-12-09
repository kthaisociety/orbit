import { useId, useState } from 'react'
import type { ValueShare } from '../api'
import { formatCount, formatPercent } from '../format'

// The track is always 0–100% of all members, so a bar fills exactly its percentage, never a share of the
// largest value. A value with members gets at least a sliver, so it's visible.
export function BarList({
  values,
  limit,
  label,
  columns = 1,
}: {
  values: ValueShare[]
  limit?: number
  label: string
  columns?: 1 | 2
}) {
  const [expanded, setExpanded] = useState(false)
  const listId = useId()
  const hidden = limit !== undefined && !expanded ? Math.max(0, values.length - limit) : 0
  const shown = hidden > 0 ? values.slice(0, limit) : values

  return (
    <>
      <ul id={listId} aria-label={label} className={`-mb-5 ${columns === 2 ? 'gap-x-14 lg:columns-2' : ''}`}>
        {shown.map((v) => (
          <li key={v.value} className="break-inside-avoid pb-5">
            <div className="flex items-baseline justify-between gap-4 text-sm">
              <span className="min-w-0 truncate text-secondary" title={v.value}>
                {v.value}
              </span>
              <span className="shrink-0 tabular-nums">
                <span className="font-semibold text-heading">{formatPercent(v.percentage)}</span>
                <span className="text-muted"> · {formatCount(v.count)}</span>
              </span>
            </div>
            <div className="mt-2 h-2.5 rounded-full bg-track" aria-hidden="true">
              <div
                className={`h-2.5 rounded-full bg-ivory ${v.count > 0 ? 'min-w-1' : ''}`}
                style={{ width: `${Math.min(100, Math.max(0, v.percentage))}%` }}
              />
            </div>
          </li>
        ))}
      </ul>
      {limit !== undefined && values.length > limit && (
        <button
          type="button"
          aria-expanded={expanded}
          aria-controls={listId}
          onClick={() => setExpanded(!expanded)}
          className="mt-6 rounded-md border border-icon px-3.5 py-2 text-sm font-medium text-secondary hover:bg-nav-active hover:text-heading"
        >
          {expanded ? 'Show fewer' : `Show ${hidden} more`}
        </button>
      )}
    </>
  )
}
