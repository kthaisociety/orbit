import { fireEvent, render, screen, within } from '@testing-library/react'
import { expect, test } from 'vitest'
import { DonutChart } from './DonutChart'

// The live shape: 341 members, 327 with a gender, two small segments.
const values = [
  { value: 'Male', count: 239, percentage: 70.1 },
  { value: 'Female', count: 84, percentage: 24.6 },
  { value: 'Other', count: 4, percentage: 1.2 },
]

function renderDonut() {
  return render(
    <>
      <DonutChart values={values} recorded={{ count: 327, percentage: 95.9 }} total={341} remainderLabel="Not recorded" label="Gender" />
      <button type="button">Elsewhere</button>
    </>,
  )
}

const segment = (name: string) => document.querySelector(`[data-segment="${name}"]`) as SVGElement
const svg = () => screen.getByRole('group', { name: 'Gender chart' })

// jsdom has no layout: give the chart a 210px box at the origin, so 5px per viewBox unit.
function layOut() {
  svg().getBoundingClientRect = () => ({ left: 0, top: 0, width: 210, height: 210, right: 210, bottom: 210, x: 0, y: 0, toJSON() {} })
}

// Screen point on the ring at `p` % clockwise from 12 o'clock.
function at(p: number) {
  const a = (p / 100) * 2 * Math.PI - Math.PI / 2
  const r = 15.915 * 5
  return { clientX: 105 + r * Math.cos(a), clientY: 105 + r * Math.sin(a) }
}
// Segment centres (% of the ring) for 239 / 84 / 4 / 14 of 341.
const centres = { Male: 35.04, Female: 82.4, Other: 95.31, 'Not recorded': 97.95 }
const hover = (name: keyof typeof centres) => fireEvent.pointerMove(svg(), { pointerType: 'mouse', ...at(centres[name]) })
const tap = (name: keyof typeof centres) => fireEvent.click(svg(), at(centres[name]))

test('every segment, small ones included, is focusable and named with its details', () => {
  renderDonut()

  const segments = screen.getAllByRole('img')
  expect(segments.map((s) => s.getAttribute('aria-label'))).toEqual([
    'Male: 239 members, 70.1% of all approved Community members',
    'Female: 84 members, 24.6% of all approved Community members',
    'Other: 4 members, 1.2% of all approved Community members',
    'Not recorded: 14 members, 4.1% of all approved Community members',
  ])
  for (const s of segments) expect(s).toHaveAttribute('tabindex', '0')
})

test('hovering a segment shows its tooltip, in its colour; leaving hides it', () => {
  renderDonut()
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()

  layOut()
  hover('Female')

  const tooltip = screen.getByRole('tooltip')
  expect(tooltip).toHaveTextContent('Female')
  expect(tooltip).toHaveTextContent('24.6%')
  expect(tooltip).toHaveTextContent('84 of 341 members')
  expect((tooltip.querySelector('[style]') as HTMLElement).style.backgroundColor).toBe('var(--chart-blue-secondary)')
  expect(segment('Female')).toHaveAttribute('aria-describedby', tooltip.id)

  fireEvent.pointerLeave(svg())
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})

test('the small segments can each be hovered', () => {
  renderDonut()
  layOut()

  hover('Other')
  expect(screen.getByRole('tooltip')).toHaveTextContent('Other1.2%')
  hover('Not recorded')
  expect(screen.getByRole('tooltip')).toHaveTextContent('Not recorded4.1%')
  // Just beside the 1.2% arc still counts as Other.
  fireEvent.pointerMove(svg(), { pointerType: 'mouse', ...at(centres.Other - 2.5) })
  expect(screen.getByRole('tooltip')).toHaveTextContent('Other')
})

test('the hole and the outside of the ring are not segments', () => {
  renderDonut()
  layOut()

  hover('Male')
  fireEvent.pointerMove(svg(), { pointerType: 'mouse', clientX: 105, clientY: 105 })
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})

test('the tooltip agrees with the legend', () => {
  renderDonut()
  const legend = within(screen.getByRole('list', { name: 'Gender' }))

  layOut()
  for (const name of ['Male', 'Female', 'Other', 'Not recorded'] as const) {
    hover(name)
    const item = legend.getByText(name).closest('li')!
    const [pct, count] = item.querySelector('.tabular-nums')!.textContent!.split(' · ')
    expect(screen.getByRole('tooltip')).toHaveTextContent(pct)
    expect(screen.getByRole('tooltip')).toHaveTextContent(`${count} of 341 members`)
  }
})

test('keyboard focus shows the tooltip, and Escape hides it', () => {
  renderDonut()

  // jsdom can't move focus to SVG elements, so dispatch the focus event; real Chrome is checked by hand.
  fireEvent.focus(segment('Not recorded'))
  expect(screen.getByRole('tooltip')).toHaveTextContent('Not recorded')
  expect(screen.getByRole('tooltip')).toHaveTextContent('4.1%')
  expect(screen.getByRole('tooltip')).toHaveTextContent('14 of 341 members')

  fireEvent.keyDown(segment('Not recorded'), { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})

test('blurring an unpinned segment hides its tooltip', () => {
  renderDonut()

  fireEvent.focus(segment('Male'))
  fireEvent.blur(segment('Male'))

  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})

test('a tap (or click) pins the tooltip until tapping elsewhere', () => {
  renderDonut()

  layOut()
  tap('Other')
  fireEvent.pointerLeave(svg())
  expect(screen.getByRole('tooltip')).toHaveTextContent('Other')
  expect(screen.getByRole('tooltip')).toHaveTextContent('4 of 341 members')

  tap('Male')
  expect(screen.getByRole('tooltip')).toHaveTextContent('Male')

  fireEvent.pointerDown(screen.getByRole('button', { name: 'Elsewhere' }))
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})

test('Enter pins a focused segment, and Escape anywhere clears it', () => {
  renderDonut()

  fireEvent.focus(segment('Female'))
  fireEvent.keyDown(segment('Female'), { key: 'Enter' })
  fireEvent.blur(segment('Female'))
  expect(screen.getByRole('tooltip')).toHaveTextContent('Female')

  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
})
