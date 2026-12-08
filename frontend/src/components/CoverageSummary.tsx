import type { Coverage } from '../api'
import { formatCount, formatPercent, plural } from '../format'
import { StatCard } from './Card'
import { Icon } from './Icon'

export function CoverageSummary({ memberCount, coverage }: { memberCount: number; coverage: Coverage }) {
  const notes: string[] = []
  if (coverage.untagged.count > 0) {
    notes.push(
      `${plural(coverage.untagged.count, 'member')} ${coverage.untagged.count === 1 ? "hasn't" : "haven't"} been processed by the tagging sync yet, so the charts below don't include them.`,
    )
  }
  if (coverage.conflicting_profile > 0) {
    notes.push(
      `${plural(coverage.conflicting_profile, 'member')} ${coverage.conflicting_profile === 1 ? 'is' : 'are'} marked as missing registration data but also ${coverage.conflicting_profile === 1 ? 'has' : 'have'} profile details. The tagging sync should be checked.`,
    )
  }
  if (coverage.unrecognized_tags > 0) {
    notes.push(
      `${plural(coverage.unrecognized_tags, 'member')} ${coverage.unrecognized_tags === 1 ? 'has' : 'have'} profile tags Orbit doesn't recognise; those tags aren't counted.`,
    )
  }

  return (
    <>
      <div className="grid gap-cards sm:grid-cols-2 xl:grid-cols-4">
        <StatCard icon="community" label="Community members" value={formatCount(memberCount)} detail="Approved members of the Community tier" />
        <StatCard
          icon="profile"
          label="Demographic profiles"
          value={formatCount(coverage.demographic_profile.count)}
          detail={`${formatPercent(coverage.demographic_profile.percentage)} of members have profile details`}
        />
        <StatCard
          icon="tag"
          label="Tag coverage"
          value={formatPercent(coverage.managed_tagged.percentage)}
          detail={`${plural(coverage.managed_tagged.count, 'member')} processed by the tagging sync`}
        />
        <StatCard
          icon="history"
          label="Missing registration data"
          value={formatCount(coverage.missing_registration_data.count)}
          detail="Joined before the current registration form"
        />
      </div>
      {notes.length > 0 && (
        <div role="status" className="mt-cards rounded-lg border-l-4 border-ivory bg-card p-card">
          <div className="flex gap-3">
            <Icon name="alert" className="mt-0.5 size-5 shrink-0 text-ivory" />
            <div>
              <h3 className="text-sm font-semibold text-heading">Notes on this data</h3>
              <ul className="mt-2 space-y-1 text-sm text-secondary">
                {notes.map((n) => (
                  <li key={n}>{n}</li>
                ))}
              </ul>
            </div>
          </div>
        </div>
      )}
    </>
  )
}
