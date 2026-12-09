import type { ValueShare } from '../api'
import { formatCount, formatPercent, plural } from '../format'
import { percentAxis } from './chartAxis'

// The axis starts at 0, so a column's height reads as its share. Below 768px, where nine labelled
// columns don't fit, the columns scroll and the axis stays put.
export function ColumnChart({ values, label }: { values: ValueShare[]; label: string }) {
  const { top, ticks } = percentAxis(Math.max(0, ...values.map((v) => v.percentage)))
  const height = (p: number) => `${(Math.min(p, top) / top) * 100}%`

  return (
    <figure>
      <figcaption className="mb-3 text-xs text-muted">
        Share of all members (%)<span className="md:hidden"> · scroll sideways for every year</span>
      </figcaption>
      <div className="flex gap-2 pt-6">
        <div aria-hidden="true" className="relative h-64 w-11 shrink-0 xl:w-9 2xl:w-11">
          {ticks.map((t) => (
            <span
              key={t}
              className="absolute right-0 translate-y-1/2 text-xs tabular-nums text-muted"
              style={{ bottom: height(t) }}
            >
              {formatPercent(t)}
            </span>
          ))}
        </div>

        <div className="relative min-w-0 flex-1">
          <div aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 h-64">
            {ticks.map((t) => (
              <div
                key={t}
                className={`absolute inset-x-0 h-px ${t === 0 ? 'bg-chart-blue-light' : 'bg-track'}`}
                style={{ bottom: height(t) }}
              />
            ))}
          </div>
          <div
            role="region"
            aria-label={`${label} chart`}
            tabIndex={0}
            className="relative -mt-6 overflow-x-auto overflow-y-hidden pt-6 md:overflow-visible"
          >
            <ul aria-label={label} className="relative flex min-w-max gap-1.5 px-1 md:min-w-0 md:gap-3 xl:gap-1.5 xl:px-0 2xl:gap-4 2xl:px-1">
              {values.map((v) => {
                const detail = `${v.value}: ${formatPercent(v.percentage)}, ${plural(v.count, 'member')}`
                return (
                  <li key={v.value} title={detail} className="flex w-14 flex-col items-center md:w-auto md:min-w-0 md:flex-1">
                    <span className="sr-only">{detail}</span>
                    <div aria-hidden="true" className="relative h-64 w-full">
                      <div
                        className={`absolute inset-x-0 bottom-0 mx-auto max-w-14 rounded-t-md bg-ivory ${v.count > 0 ? 'min-h-0.5' : ''}`}
                        style={{ height: height(v.percentage) }}
                      />
                      <span
                        className="absolute inset-x-0 text-center text-xs font-semibold tabular-nums text-heading sm:text-sm"
                        style={{ bottom: `calc(${height(v.percentage)} + 0.375rem)` }}
                      >
                        {formatPercent(v.percentage)}
                      </span>
                    </div>
                    <span aria-hidden="true" className="mt-3 w-full truncate text-center text-sm font-medium text-secondary xl:text-xs 2xl:text-sm">
                      {v.value}
                    </span>
                    <span aria-hidden="true" className="w-full truncate text-center text-xs tabular-nums text-muted">
                      {formatCount(v.count)}
                    </span>
                  </li>
                )
              })}
            </ul>
          </div>
        </div>
      </div>
      <p className="mt-4 text-xs text-muted">The number under each year is its member count.</p>
    </figure>
  )
}
