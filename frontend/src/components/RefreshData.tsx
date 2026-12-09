import { useEffect, useRef, useState } from 'react'
import { ApiError, fetchSyncStatus, startSync, type SyncRun, type SyncStatus } from '../api'
import { formatCount, formatDateTime, plural } from '../format'
import { useSession } from '../session'
import { Icon } from './Icon'

export const POLL_MS = 1500

const phases: Record<string, string> = {
  starting: 'Starting…',
  fetching: 'Reading the Community from Luma…',
  applying: 'Adding tags',
  removing: 'Removing old tags',
  verifying: 'Checking the result…',
}

// Only people on ORBIT_SYNC_EMAILS get Refresh data; everyone else gets a plain reload.
export function RefreshData({ onReload }: { onReload: () => void }) {
  const { user, expired } = useSession()
  const [status, setStatus] = useState<SyncStatus | null>(null)
  const [error, setError] = useState('')
  // Polls while any run is in progress, this browser's or someone else's.
  const [polling, setPolling] = useState(true)
  const [following, setFollowing] = useState(false)
  const followingRef = useRef(false)
  const reloadRef = useRef(onReload)
  useEffect(() => {
    reloadRef.current = onReload
  }, [onReload])

  useEffect(() => {
    if (!polling) return
    let cancelled = false
    let timer: number | undefined
    const tick = () => {
      fetchSyncStatus().then(
        (s) => {
          if (cancelled) return
          setStatus(s)
          if (s.latest?.status === 'running') {
            timer = window.setTimeout(tick, POLL_MS)
            return
          }
          setPolling(false)
          if (followingRef.current) {
            followingRef.current = false
            reloadRef.current()
          }
        },
        (err: unknown) => {
          if (cancelled) return
          setPolling(false)
          if (err instanceof ApiError && err.status === 401) expired()
        },
      )
    }
    tick()
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [polling, expired])

  const refresh = async () => {
    setError('')
    if (!user.can_sync) {
      onReload()
      return
    }
    try {
      await startSync()
      followingRef.current = true
      setFollowing(true)
      setPolling(true)
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return expired()
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  const run = status?.latest ?? null
  const running = run?.status === 'running'
  return (
    <>
      {status?.last_succeeded_at && <span>Tags last synchronised {formatDateTime(new Date(status.last_succeeded_at))}</span>}
      {status?.last_succeeded_at && <span aria-hidden="true">·</span>}
      <button
        type="button"
        onClick={refresh}
        disabled={running}
        title={user.can_sync ? 'Update the Luma tags from members’ registration answers, then reload' : 'Reload the dashboard'}
        className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 font-medium underline-offset-4 hover:underline disabled:cursor-wait disabled:no-underline disabled:opacity-70"
      >
        <Icon name="refresh" className={`size-4 ${running ? 'animate-spin motion-reduce:animate-none' : ''}`} />
        {user.can_sync ? 'Refresh data' : 'Reload'}
      </button>
      <div role="status" aria-live="polite" className="w-full">
        {running && <Progress run={run} />}
        {!running && following && run && <Result run={run} />}
        {error && <p className="mt-3 text-sm text-primary">{error}</p>}
      </div>
    </>
  )
}

function Progress({ run }: { run: SyncRun }) {
  const label = phases[run.phase] ?? 'Refreshing…'
  const counted = (run.phase === 'applying' || run.phase === 'removing') && run.progress_total > 0
  return (
    <p className="mt-3 flex items-center gap-2 text-sm text-primary">
      {label}
      {counted && ` (${formatCount(run.progress_done)} of ${formatCount(run.progress_total)} batches)`}
    </p>
  )
}

function Result({ run }: { run: SyncRun }) {
  const add = run.planned_additions ?? 0
  const remove = run.planned_removals ?? 0
  let title: string
  let body = ''
  let ok = true
  switch (run.status) {
    case 'succeeded':
      title =
        run.applied_additions + run.applied_removals === 0
          ? 'Tags were already up to date.'
          : `Tags updated: ${formatCount(run.applied_additions)} added, ${formatCount(run.applied_removals)} removed.`
      break
    case 'dry_run':
      title = `Dry run: ${plural(add, 'tag')} to add, ${plural(remove, 'tag')} to remove. Nothing was changed in Luma.`
      body = 'Orbit is in dry-run mode, so it only works out what Refresh data would change.'
      break
    case 'blocked':
      ok = false
      title = 'Refresh stopped before changing anything.'
      body = run.error ?? ''
      break
    case 'partial':
      ok = false
      title = 'Refresh stopped partway. Running it again finishes the job.'
      body = run.error ?? ''
      break
    case 'interrupted':
      ok = false
      title = 'Refresh was interrupted. Running it again finishes the job.'
      body = run.error ?? ''
      break
    default:
      ok = false
      title = 'Refresh failed.'
      body = run.error ?? ''
  }
  const changes = Object.entries(run.plan ?? {}).sort(([a], [b]) => a.localeCompare(b))
  return (
    <div className={`mt-3 rounded-lg bg-card p-4 text-sm ${ok ? '' : 'border-l-4 border-ivory'}`}>
      <p className="flex items-start gap-2 font-medium text-heading">
        <Icon name={ok ? 'info' : 'alert'} className="mt-0.5 size-4 shrink-0 text-ivory" />
        {title}
      </p>
      {body && <p className="mt-1 pl-6 text-secondary">{body}</p>}
      {changes.length > 0 && (
        <details className="mt-2 pl-6">
          <summary className="cursor-pointer text-secondary hover:text-heading">Changes by tag</summary>
          <ul aria-label="Changes by tag" className="mt-2 space-y-1 text-secondary">
            {changes.map(([tag, c]) => (
              <li key={tag} className="flex justify-between gap-4 tabular-nums">
                <span className="min-w-0 truncate">{tag}</span>
                <span className="shrink-0 text-muted">
                  {c.add > 0 && `+${formatCount(c.add)}`}
                  {c.add > 0 && c.remove > 0 && ' '}
                  {c.remove > 0 && `−${formatCount(c.remove)}`}
                </span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}
