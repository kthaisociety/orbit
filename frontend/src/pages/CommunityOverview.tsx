import { useCallback, useEffect, useState } from 'react'
import { ApiError, fetchDemographics, type Category, type Demographics } from '../api'
import { BarList } from '../components/BarList'
import { ColumnChart } from '../components/ColumnChart'
import { ChartCard, Section } from '../components/Card'
import { donutFits } from '../components/chartPalette'
import { CoverageSummary } from '../components/CoverageSummary'
import { DonutChart } from '../components/DonutChart'
import { Icon } from '../components/Icon'
import { PageHeader } from '../components/PageHeader'
import { RefreshData } from '../components/RefreshData'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { formatDateTime, formatCount } from '../format'
import { useSession } from '../session'

type State =
  | { status: 'loading' }
  | { status: 'error'; message: string }
  | { status: 'ready'; data: Demographics; loadedAt: Date }

const span: Record<string, string> = { field: 'xl:col-span-6', university: 'xl:col-span-6', graduation: 'xl:col-span-7', gender: 'xl:col-span-5' }

const VISIBLE_VALUES = 8

// Categories the backend adds later still render, as ranked bars with the backend's label.
const copy: Record<string, { title?: string; description: string }> = {
  field: { description: "Fields are derived from members' study programmes. Some interdisciplinary programmes belong to more than one field." },
  university: { description: 'Members can be enrolled at more than one university.' },
  graduation: { title: 'Graduation years', description: 'Expected graduation year. Alumni have already graduated.' },
  gender: {
    title: 'Gender',
    description:
      "As members reported it when joining. “Not recorded” covers members who joined before the current registration form or haven't been processed by the tagging sync yet; it doesn't mean they skipped the question.",
  },
  interest: { title: 'All areas, most popular first', description: 'Members choose as many areas as they like, so shares add up to more than 100%.' },
}

export function CommunityOverview() {
  const { expired } = useSession()
  const [state, setState] = useState<State>({ status: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const reload = useCallback(() => {
    setState({ status: 'loading' })
    setAttempt((a) => a + 1)
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    fetchDemographics(controller.signal)
      .then((data) => setState({ status: 'ready', data, loadedAt: new Date() }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        // The session ended while the page was open: back to the sign-in page.
        if (err instanceof ApiError && err.status === 401) return expired()
        setState({ status: 'error', message: err instanceof Error ? err.message : String(err) })
      })
    return () => controller.abort()
  }, [attempt, expired])

  // No max-width: wide screens get wider cards, not empty margins.
  return (
    <div className="w-full px-page py-page-y">
      <PageHeader
        title="Community Overview"
        description="Who is in the KTH AI Society Community right now: their fields of study, universities, graduation years and interests."
        meta={
          // Always mounted, so a refresh keeps its progress and result while the page reloads.
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>Source: Luma member tags</span>
            <span aria-hidden="true">·</span>
            {state.status === 'ready' && <span>Loaded {formatDateTime(state.loadedAt)}</span>}
            {state.status === 'ready' && <span aria-hidden="true">·</span>}
            <RefreshData onReload={reload} />
          </span>
        }
      />

      {state.status === 'loading' && <LoadingState label="Loading community data…" />}
      {state.status === 'error' && (
        <ErrorState
          title="Community data couldn't be loaded"
          message={`Orbit couldn't reach the member data. ${state.message}.`}
          onRetry={reload}
        />
      )}
      {state.status === 'ready' && <Overview data={state.data} />}
    </div>
  )
}

function Overview({ data }: { data: Demographics }) {
  const { coverage, categories } = data.normalized
  if (data.member_count === 0) {
    return (
      <div className="mt-section rounded-lg bg-card">
        <EmptyState title="No Community members yet" description="Statistics appear here once people join the Community tier." />
      </div>
    )
  }

  const composition = categories.filter((c) => c.key !== 'interest')
  const interest = categories.find((c) => c.key === 'interest')

  return (
    <>
      <Section id="summary" title="Community summary">
        <CoverageSummary memberCount={data.member_count} coverage={coverage} />
      </Section>

      <Section
        id="composition"
        title="Community composition"
        description={`Every percentage is a share of all ${formatCount(data.member_count)} Community members.`}
      >
        <div className="grid gap-cards xl:grid-cols-12">
          {composition.map((c) => (
            <CategoryCard key={c.key} category={c} memberCount={data.member_count} className={span[c.key] ?? 'xl:col-span-6'} />
          ))}
        </div>
      </Section>

      {interest && (
        <Section id="interests" title="Areas of interest" description="What members want to explore and learn about.">
          <CategoryCard category={interest} memberCount={data.member_count} />
        </Section>
      )}

      <AboutTheNumbers />
    </>
  )
}

function CategoryCard({ category: c, memberCount, className }: { category: Category; memberCount: number; className?: string }) {
  const text = copy[c.key] ?? { description: '' }
  const title = text.title ?? c.label
  const id = `category-${c.key}`

  let chart
  if (c.values.length === 0) {
    chart = <EmptyState title="No members have this information yet" />
  } else if (c.key === 'graduation') {
    chart = <ColumnChart values={c.values} label={title} />
  } else if (!c.multi_valued && donutFits(c.values)) {
    chart = (
      <DonutChart values={c.values} recorded={c.members} total={memberCount} remainderLabel="Not recorded" label={title} />
    )
  } else {
    chart = <BarList values={c.values} limit={VISIBLE_VALUES} label={title} columns={c.key === 'interest' ? 2 : 1} />
  }

  return (
    <ChartCard id={id} title={title} description={text.description || undefined} className={className}>
      {chart}
    </ChartCard>
  )
}

function AboutTheNumbers() {
  return (
    <details className="group mt-section rounded-lg bg-card p-card">
      <summary className="flex cursor-pointer list-none items-center justify-between gap-4 rounded-md text-base font-semibold text-heading [&::-webkit-details-marker]:hidden">
        About these numbers
        <Icon name="chevronDown" className="size-5 transition-transform group-open:rotate-180" />
      </summary>
      <dl className="mt-5 grid gap-5 text-sm md:grid-cols-2">
        <div>
          <dt className="font-medium text-heading">Who is counted</dt>
          <dd className="mt-1 text-secondary">Approved members of the Luma Community tier, as of the time shown at the top of the page.</dd>
        </div>
        <div>
          <dt className="font-medium text-heading">Where the categories come from</dt>
          <dd className="mt-1 text-secondary">
            Tags that the tagging sync assigns in Luma from members' registration answers. The charts are only as current as the
            last sync.
          </dd>
        </div>
        <div>
          <dt className="font-medium text-heading">How percentages work</dt>
          <dd className="mt-1 text-secondary">
            Each is a share of all Community members. A member can have several fields, universities and interests, so those can
            add up to more than 100%.
          </dd>
        </div>
        <div>
          <dt className="font-medium text-heading">Missing registration data</dt>
          <dd className="mt-1 text-secondary">
            Members who joined before the current registration form. They are counted as members but have no profile details.
          </dd>
        </div>
      </dl>
    </details>
  )
}
