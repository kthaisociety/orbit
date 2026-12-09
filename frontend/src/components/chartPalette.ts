import type { ValueShare } from '../api'

export const segmentColours = ['var(--chart-blue-light)', 'var(--chart-blue-secondary)', 'var(--chart-blue)', 'var(--accent-ivory)']

// A donut is only readable with a few segments; more go in a BarList.
export const donutFits = (values: ValueShare[]) => values.length > 0 && values.length <= segmentColours.length
