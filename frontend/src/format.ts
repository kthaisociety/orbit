
const count = new Intl.NumberFormat('en-GB')
const percent = new Intl.NumberFormat('en-GB', { maximumFractionDigits: 1 })
const dateTime = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' })

export const formatCount = (n: number) => count.format(n)

export const formatPercent = (p: number) => `${percent.format(p)}%`

export const plural = (n: number, one: string, many = `${one}s`) => `${formatCount(n)} ${n === 1 ? one : many}`

export const formatDateTime = (d: Date) => dateTime.format(d)
