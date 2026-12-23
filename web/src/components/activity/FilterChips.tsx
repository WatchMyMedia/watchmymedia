import type { HistoryFilters } from '../../api/activity'
import { dayFrom } from '../../lib/days'
import { datesWords } from '../../lib/viewings'
import { FilterChip } from './Parts'
import { choices } from './choices'

// The filters both of History's sources have: when, and movies or shows.

type Dates = Pick<HistoryFilters, 'days' | 'from' | 'to'>

/** The periods counted back from today; one an address brings that isn't here is offered beside them. */
const PERIODS: readonly [number | undefined, string][] = [
  [undefined, 'All time'],
  [1, 'Today'],
  [7, 'Last 7 days'],
  [30, 'Last 30 days'],
  [90, 'Last 90 days'],
  [365, 'Last 12 months'],
]

/** When: a period counted back from today, or a first and a last day of one's own. */
export function WhenChip({ search, now, onPick }: { search: Dates; now: Date; onPick: (dates: Dates) => void }) {
  const { days, from, to } = search
  const custom = !!(from || to)
  const periods = days && !PERIODS.some(([d]) => d === days) ? [...PERIODS, [days, datesWords(search, now)] as const] : PERIODS
  return (
    <>
      <FilterChip
        name="When"
        value={datesWords(search, now)}
        set={!!days || custom}
        items={[
          ...choices(periods, custom ? null : days, (d) => onPick({ days: d ?? undefined, from: undefined, to: undefined })),
          { label: 'Dates…', one: true, checked: custom, onSelect: () => onPick({ days: undefined, from: from ?? dayFrom(-6, now), to: to ?? dayFrom(0, now) }) },
        ]}
      />
      {custom && (
        <span className="flex items-center gap-1.5 text-[13px] text-neutral-400">
          <DateBox label="From" value={from} onChange={(day) => onPick({ from: day })} />
          to
          <DateBox label="To" value={to} onChange={(day) => onPick({ to: day })} />
        </span>
      )}
    </>
  )
}

function DateBox({ label, value, onChange }: { label: string; value: string | undefined; onChange: (value: string | undefined) => void }) {
  return <input type="date" aria-label={label} value={value ?? ''} onChange={(e) => onChange(e.target.value || undefined)} className="min-h-[34px] rounded-lg border border-line-2 bg-surface px-2.5 text-[13px] text-neutral-200 max-md:min-h-11" />
}

const WHAT = [
  [undefined, 'Movies and shows'],
  ['movie', 'Movies'],
  ['episode', 'Shows'],
] as const

/** Movies, shows or both; `other` names a kind chosen somewhere else. */
export function WhatChip({ type, other = '', onPick }: { type: HistoryFilters['type']; other?: string; onPick: (type: 'movie' | 'episode' | undefined) => void }) {
  return <FilterChip name="What" value={WHAT.find(([t]) => t === type)?.[1] ?? other} set={!!type} items={choices<HistoryFilters['type']>(WHAT, type, (t) => onPick(t === 'file' ? undefined : t))} />
}
