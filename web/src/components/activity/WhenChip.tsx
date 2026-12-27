import { useState } from 'react'
import type { HistoryFilters } from '../../api/activity'
import { dayFrom } from '../../lib/days'
import { datesWords } from '../../lib/viewings'
import { FilterChip } from './Parts'
import { choices } from './choices'

type Dates = Pick<HistoryFilters, 'days' | 'from' | 'to'>

/** The periods counted back from today; one an address brings that isn't here is offered beside them. */
const PERIODS: readonly (number | undefined)[] = [undefined, 1, 7, 30, 90, 365]

/** When: a period counted back from today, or a first and a last day of one's own. */
export function WhenChip({ search, now, onPick }: { search: Dates; now: Date; onPick: (dates: Dates) => void }) {
  const { days, from, to } = search
  const custom = !!(from || to)
  const periods = [...PERIODS, ...(PERIODS.includes(days) ? [] : [days])].map((d) => [d, datesWords({ days: d }, now)] as const)
  const today = dayFrom(0, now)
  return (
    <>
      <FilterChip
        name="When"
        value={datesWords(search, now)}
        set={!!days || custom}
        items={[
          ...choices(periods, custom ? null : days, (d) => onPick({ days: d ?? undefined, from: undefined, to: undefined })),
          { label: 'Dates…', one: true, checked: custom, onSelect: () => onPick({ days: undefined, from: from ?? dayFrom(-6, now), to: to ?? today }) },
        ]}
      />
      {custom && (
        <span className="flex items-center gap-1.5 text-[13px] text-neutral-400">
          <DateBox label="From" value={from} max={to ?? today} onChange={(day) => onPick({ from: day })} />
          to
          <DateBox label="To" value={to} min={from} max={today} onChange={(day) => onPick({ to: day })} />
        </span>
      )}
    </>
  )
}

/**
 * A day of one's own. A browser gives a day for each figure typed (the year is
 * 0002 on its way to 2026), so one outside `min` and `max` stays in the box
 * and goes no further; an emptied box drops its day once it is left.
 */
function DateBox({ label, value = '', min = '1900-01-01', max, onChange }: { label: string; value?: string; min?: string; max: string; onChange: (day: string | undefined) => void }) {
  const [typed, setTyped] = useState(value)
  const [seen, setSeen] = useState(value)
  if (value !== seen) {
    setSeen(value)
    setTyped(value)
  }
  return (
    <input
      type="date"
      aria-label={label}
      min={min}
      max={max}
      value={typed}
      onChange={(e) => {
        const day = e.target.value
        setTyped(day)
        if (day >= min && day <= max) onChange(day)
      }}
      onBlur={() => {
        if (typed) setTyped(value)
        else if (value) onChange(undefined)
      }}
      className="min-h-[34px] rounded-lg border border-line-2 bg-surface px-2.5 text-[13px] text-neutral-200 max-md:min-h-11"
    />
  )
}
