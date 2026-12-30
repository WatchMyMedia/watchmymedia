import { useMemo, useState, useSyncExternalStore } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { bulkDeleteRunQuery, dismissRun, runsDismissed, runsStarted, stopBulkDelete, subscribeRuns } from '../../api/bulk'
import { runFailures, runHeadline, runKept, runLeft, runLeftSome, runMeterLabel, runNow, showsRun } from '../../lib/bulk'
import { showToast } from '../../lib/toast'
import { Icon } from '../Icon'
import { useIsAdmin } from './useSelection'

/**
 * A delete of several, in the bar's place: "Deleting 6 of 9…" with Stop
 * while it runs (anyone's), then what went, or what was left and why, for
 * one this browser started, until it is dismissed. Titles leave the page
 * as their folders are scanned.
 */
export function DeleteRunLine({ className = '' }: { className?: string }) {
  const admin = useIsAdmin()
  const qc = useQueryClient()
  const run = useQuery({
    ...bulkDeleteRunQuery,
    enabled: admin,
    // The run's events move it on; this is for while they are out of reach.
    refetchInterval: (q) => (q.state.data && (q.state.data.state === 'running' || q.state.data.state === 'stopping') ? 10_000 : false),
  })
  const started = useSyncExternalStore(subscribeRuns, runsStarted, runsStarted)
  const dismissed = useSyncExternalStore(subscribeRuns, runsDismissed, runsDismissed)
  const startedIds = useMemo(() => new Set(started.keys()), [started])
  const [open, setOpen] = useState(false)
  const [stopping, setStopping] = useState(false)
  const r = run.data
  if (!admin || !r || !showsRun(r, startedIds, dismissed)) return null

  const box = `selbar mt-3 pl-4 ${className}`
  if (r.state === 'running' || r.state === 'stopping') {
    const now = runNow(r, started.get(r.id) ?? [])
    const stop = () => {
      setStopping(true)
      stopBulkDelete(qc)
        .catch((e: Error) => showToast({ text: `Couldn’t stop it: ${e.message}` }))
        .finally(() => setStopping(false))
    }
    return (
      <div role="status" className={box}>
        <span className="count">{runHeadline(r)}</span>
        <span className="meter max-w-80 flex-[1_1_160px]" role="img" aria-label={runMeterLabel(r)}>
          <i style={{ width: `${r.titles ? Math.round((r.done / r.titles) * 100) : 0}%` }} />
        </span>
        {now && <span className="text-[13.5px] text-neutral-400 max-md:hidden">{now}</span>}
        <div className="acts">
          <button type="button" disabled={stopping || r.state === 'stopping'} onClick={stop} className="btn">
            Stop
          </button>
        </div>
      </div>
    )
  }

  const left = runLeftSome(r)
  const gone = runLeft(r)
  const kept = runKept(r)
  const dismiss = () => dismissRun(r.id)
  if (!left) {
    return (
      <div role="status" className={box}>
        <Icon name="check" size={18} className="text-accent" />
        <span className="count">{runHeadline(r)}</span>
        {kept && <span className="text-sm text-neutral-400">{kept}</span>}
        <div className="acts">
          <button type="button" onClick={dismiss} className="btn btn-ghost">
            Dismiss
          </button>
        </div>
      </div>
    )
  }
  return (
    <div role="alert" className={`${box} border-orange-900`}>
      <span className="count">{runHeadline(r)}</span>
      {runFailures(r).map((f) => (
        <span key={f} className="text-sm text-orange-300">
          {f}
        </span>
      ))}
      {kept && <span className="text-sm text-neutral-400">{kept}</span>}
      <div className="acts">
        {gone.length > 0 && (
          <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="btn">
            {open ? 'Hide them' : `Show the ${gone.length}`}
          </button>
        )}
        <button type="button" onClick={dismiss} className="btn btn-ghost">
          Dismiss
        </button>
      </div>
      {open && (
        <ul className="basis-full columns-2 gap-x-[18px] px-0.5 pb-1 text-[13.5px] text-neutral-300 max-md:columns-1">
          {gone.map((t, i) => (
            <li key={`${t}-${i}`}>{t}</li>
          ))}
        </ul>
      )}
    </div>
  )
}
