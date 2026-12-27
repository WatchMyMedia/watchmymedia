import type { HistoryFilters } from '../../api/activity'
import { thumb } from '../thumb'
import { FilterChip } from './Parts'
import { choices } from './choices'
import { toFilters } from './focus'
import { quietLink } from './styles'

// The filters both of History's sources and Stats' library have: movies or
// shows; and the way out of them all.

/** Drops every filter, itself with them: focus stays among the filters. */
export function ClearFilters({ onClear }: { onClear: () => void }) {
  return (
    <button
      type="button"
      onClick={(e) => {
        toFilters(e.currentTarget)
        onClear()
      }}
      className={`${quietLink} px-1 text-[13px] ${thumb}`}
    >
      Clear filters
    </button>
  )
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
