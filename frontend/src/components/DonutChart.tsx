import { useEffect, useId, useRef, useState } from 'react'
import type { Share, ValueShare } from '../api'
import { formatCount, formatPercent, plural } from '../format'
import { segmentColours } from './chartPalette'
import { ringPosition, segmentAt } from './donutGeometry'

type Segment = { name: string; colour: string; count: number; percentage: number }

// Arcs on a circle of circumference 100, so dash lengths are percentages of the ring.
const R = 15.915
// Only for single-valued categories: segments and the "not recorded" remainder add up to 100%. Pointers
// are resolved by angle, so tiny segments stay hoverable; tooltip and legend read the same list.
export function DonutChart({
  values,
  recorded,
  total,
  remainderLabel,
  label,
}: {
  values: ValueShare[]
  recorded: Share
  total: number
  remainderLabel: string
  label: string
}) {
  const segments: Segment[] = values.map((v, i) => ({ name: v.value, colour: segmentColours[i], count: v.count, percentage: v.percentage }))
  const remainder = Math.max(0, total - recorded.count)
  if (remainder > 0) {
    segments.push({
      name: remainderLabel,
      colour: 'var(--bar-track)',
      count: remainder,
      percentage: Math.round((100 - recorded.percentage) * 10) / 10,
    })
  }

  const [active, setActive] = useState<{ index: number; pinned: boolean } | null>(null)
  const chart = useRef<HTMLDivElement>(null)
  const tooltipId = useId()

  useEffect(() => {
    if (!active?.pinned) return
    const onPointerDown = (e: PointerEvent) => {
      if (!chart.current?.contains(e.target as Node)) setActive(null)
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setActive(null)
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [active?.pinned])

  const shown = active ? segments[active.index] : null
  const hitTest = (e: { clientX: number; clientY: number; currentTarget: Element }) => {
    const box = e.currentTarget.getBoundingClientRect()
    // The SVG is rotated -90° so arcs start at 12 o'clock; measure in the unrotated screen frame.
    const p = ringPosition(e.clientX - (box.left + box.width / 2), e.clientY - (box.top + box.height / 2), box.width)
    return p === null ? -1 : segmentAt(arcs, p)
  }
  const lengths = segments.map((s) => (total > 0 ? (s.count / total) * 100 : 0))
  const arcs = segments.map((s, i) => ({
    ...s,
    length: lengths[i],
    start: lengths.slice(0, i).reduce((sum, l) => sum + l, 0),
  }))

  return (
    <div className="flex flex-col items-center gap-8 sm:flex-row xl:gap-6 2xl:gap-8">
      <div ref={chart} className="relative size-52 shrink-0 xl:size-48 2xl:size-52">
        <svg
          viewBox="0 0 42 42"
          className="size-full -rotate-90 cursor-pointer"
          role="group"
          aria-label={`${label} chart`}
          onPointerMove={(e) => {
            if (e.pointerType !== 'mouse') return
            const i = hitTest(e)
            setActive((cur) => (cur?.pinned ? cur : i < 0 ? null : { index: i, pinned: false }))
          }}
          onPointerLeave={() => setActive((cur) => (cur?.pinned ? cur : null))}
          onClick={(e) => {
            const i = hitTest(e)
            setActive(i < 0 ? null : { index: i, pinned: true })
          }}
        >
          <circle cx="21" cy="21" r={R} fill="none" stroke="var(--bar-track)" strokeWidth="6" aria-hidden="true" />
          {arcs.map((a, i) => (
            <circle
              key={`arc-${a.name}`}
              aria-hidden="true"
              cx="21"
              cy="21"
              r={R}
              fill="none"
              stroke={a.colour}
              strokeWidth={active?.index === i ? 7.5 : 6}
              strokeDasharray={`${a.length} ${100 - a.length}`}
              strokeDashoffset={-a.start}
              className="pointer-events-none transition-[stroke-width] motion-reduce:transition-none"
            />
          ))}
          {active && arcs[active.index].length > 0 && (
            <circle
              aria-hidden="true"
              cx="21"
              cy="21"
              r={R + 4.6}
              fill="none"
              stroke="var(--accent-ivory)"
              strokeWidth="0.9"
              strokeLinecap="round"
              pathLength={100}
              strokeDasharray={`${arcs[active.index].length} ${100 - arcs[active.index].length}`}
              strokeDashoffset={-arcs[active.index].start}
              className="pointer-events-none"
            />
          )}
          {/* One focusable element per segment, in legend order, for keyboard and screen readers.
              They have no pointer events: the <svg> resolves pointers by angle. */}
          {arcs.map((a, i) =>
            a.length <= 0 ? null : (
              <circle
                key={`focus-${a.name}`}
                data-segment={a.name}
                role="img"
                aria-label={`${a.name}: ${plural(a.count, 'member')}, ${formatPercent(a.percentage)} of all approved Community members`}
                aria-describedby={active?.index === i ? tooltipId : undefined}
                tabIndex={0}
                cx="21"
                cy="21"
                r={R}
                fill="none"
                stroke="transparent"
                strokeWidth="6"
                pointerEvents="none"
                strokeDasharray={`${a.length} ${100 - a.length}`}
                strokeDashoffset={-a.start}
                className="outline-none"
                onFocus={() => setActive({ index: i, pinned: false })}
                onBlur={() => setActive((cur) => (cur?.pinned ? cur : null))}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') setActive(null)
                  else if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    setActive({ index: i, pinned: true })
                  }
                }}
              />
            ),
          )}
        </svg>

        {/* The tooltip sits in the hole of the ring: always readable, never over the segments. */}
        {shown && (
          <div
            id={tooltipId}
            role="tooltip"
            className="pointer-events-none absolute inset-0 flex items-center justify-center"
          >
            <div className="flex max-w-[52%] flex-col items-center text-center leading-tight">
              <span className="flex items-center gap-1.5 text-xs font-medium text-secondary">
                <span className="size-2.5 shrink-0 rounded-sm" style={{ backgroundColor: shown.colour }} aria-hidden="true" />
                {shown.name}
              </span>
              <span className="my-1 text-xl font-semibold tabular-nums text-heading">{formatPercent(shown.percentage)}</span>
              {/* "of 341": the share is of all approved members, not of those with a recorded value. */}
              <span className="text-xs tabular-nums text-muted">
                {formatCount(shown.count)} of {formatCount(total)}{' '}
                <span className="block">{total === 1 ? 'member' : 'members'}</span>
              </span>
            </div>
          </div>
        )}
      </div>

      <ul aria-label={label} className="w-full max-w-md space-y-4 text-sm">
        {segments.map((s, i) => (
          <li
            key={s.name}
            className={`flex items-center gap-3 rounded-sm transition-opacity motion-reduce:transition-none ${
              active && active.index !== i ? 'opacity-60' : ''
            }`}
          >
            <span className="size-3 shrink-0 rounded-sm" style={{ backgroundColor: s.colour }} aria-hidden="true" />
            <span className="min-w-0 flex-1 text-secondary">{s.name}</span>
            <span className="shrink-0 tabular-nums">
              <span className="font-semibold text-heading">{formatPercent(s.percentage)}</span>
              <span className="text-muted"> · {formatCount(s.count)}</span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
