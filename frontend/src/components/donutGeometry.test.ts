import { expect, test } from 'vitest'
import { ringPosition, segmentAt } from './donutGeometry'

// The live gender shape: Male 70.1, Female 24.6, Other 1.2, Not recorded 4.1 (% of 341 members).
const lengths = [239, 84, 4, 14].map((n) => (n / 341) * 100)
const arcs = lengths.map((length, i) => ({ length, start: lengths.slice(0, i).reduce((s, l) => s + l, 0) }))
const [male, female, other, notRecorded] = [0, 1, 2, 3]
const centre = (i: number) => arcs[i].start + arcs[i].length / 2

test('each segment wins at its own centre', () => {
  for (const i of [male, female, other, notRecorded]) expect(segmentAt(arcs, centre(i))).toBe(i)
})

test('a tiny segment gets a hit area of about 6% of the ring', () => {
  expect(segmentAt(arcs, centre(other) - 2.5)).toBe(other)
  expect(segmentAt(arcs, centre(other) + 1.2)).toBe(other)
})

test('neighbouring small segments split their overlap at the midpoint', () => {
  const mid = (centre(other) + centre(notRecorded)) / 2
  expect(segmentAt(arcs, mid - 0.1)).toBe(other)
  expect(segmentAt(arcs, mid + 0.1)).toBe(notRecorded)
  // Not recorded keeps at least its real size.
  const notRecordedHit = [...Array(1000).keys()].filter((k) => segmentAt(arcs, k / 10) === notRecorded).length / 10
  expect(notRecordedHit).toBeGreaterThanOrEqual(arcs[notRecorded].length)
})

test('large segments keep their own area', () => {
  expect(segmentAt(arcs, 35)).toBe(male)
  expect(segmentAt(arcs, 80)).toBe(female)
})

test('positions are clockwise from 12 o’clock, and the hole is not a hit', () => {
  const size = 42 // 1px per viewBox unit
  expect(ringPosition(0, -15.9, size)).toBeCloseTo(0)
  expect(ringPosition(15.9, 0, size)).toBeCloseTo(25)
  expect(ringPosition(0, 15.9, size)).toBeCloseTo(50)
  expect(ringPosition(-15.9, 0, size)).toBeCloseTo(75)
  expect(ringPosition(0, 0, size)).toBeNull()
  expect(ringPosition(0, -30, size)).toBeNull()
})
