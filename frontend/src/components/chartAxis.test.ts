import { expect, test } from 'vitest'
import { percentAxis } from './chartAxis'

test.each([
  { max: 27, top: 30, ticks: [0, 10, 20, 30] },
  { max: 27.2, top: 30, ticks: [0, 10, 20, 30] },
  { max: 30, top: 30, ticks: [0, 10, 20, 30] },
  { max: 3.4, top: 4, ticks: [0, 1, 2, 3, 4] },
  { max: 8.2, top: 10, ticks: [0, 2, 4, 6, 8, 10] },
  { max: 52, top: 60, ticks: [0, 20, 40, 60] },
  { max: 84.5, top: 100, ticks: [0, 20, 40, 60, 80, 100] },
  { max: 100, top: 100, ticks: [0, 20, 40, 60, 80, 100] },
  { max: 0.3, top: 1, ticks: [0, 1] },
])('largest share $max% gives a 0–$top% axis', ({ max, top, ticks }) => {
  expect(percentAxis(max)).toEqual({ top, ticks })
})

test('no data still gives a usable axis', () => {
  expect(percentAxis(0)).toEqual({ top: 10, ticks: [0, 10] })
})

test('the axis never goes past 100%', () => {
  expect(percentAxis(140).top).toBe(100)
})
