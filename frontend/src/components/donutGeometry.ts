// Positions are percentages of the ring, clockwise from 12 o'clock.

export type Arc = { start: number; length: number }

// Small segments are hit-tested as if this long, so "Other" at 1.2% can still be hovered or tapped.
export const MIN_HIT = 6

const wrap = (d: number) => Math.min(Math.abs(d), Math.abs(d + 100), Math.abs(d - 100))

// Nearest centre wins, so an enlarged small segment never swallows a neighbouring small one.
export function segmentAt(arcs: Arc[], p: number): number {
  let best = -1
  let bestDistance = Infinity
  arcs.forEach((a, i) => {
    if (a.length <= 0) return
    const half = Math.max(a.length, MIN_HIT) / 2
    const distance = wrap(p - (a.start + a.length / 2))
    if (distance <= half && distance < bestDistance) {
      best = i
      bestDistance = distance
    }
  })
  return best
}

export function ringPosition(dx: number, dy: number, size: number): number | null {
  const r = Math.hypot(dx, dy) / (size / 42) // in viewBox units
  if (r < 15.915 - 6 || r > 15.915 + 6) return null
  const fromTop = Math.atan2(dy, dx) + Math.PI / 2
  return (((fromTop / (2 * Math.PI)) * 100) % 100 + 100) % 100
}
