import type { HistoryFilters } from '../../api/activity'
import { dayFrom } from '../../lib/days'
import type { HistorySearch } from './shared'

// What History's address means to the server. Apart from shared, which the
// router reads before any page: only History asks these.

/** What the server is asked for: a preset as its first day, and nothing of how the page folds it. */
export function toFilters(s: HistorySearch): HistoryFilters {
  const { days, ...rest } = s
  const filters: HistoryFilters & Pick<HistorySearch, 'fold'> = days ? { ...rest, from: dayFrom(1 - days), to: undefined } : rest
  delete filters.fold
  return filters
}
