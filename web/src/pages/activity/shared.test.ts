import { afterEach, describe, expect, it, vi } from 'vitest'
import { toFilters } from './filters'
import { positive, validateHistorySearch, validatePersonSearch, validateStatsSearch } from './shared'

afterEach(() => vi.useRealTimers())

describe('Activity’s addresses', () => {
  it('reads an id or a number of days only where there is one', () => {
    expect(['3', 3, 'abc', '', undefined, '0', '-1', '1.5', 'NaN', true].map(positive)).toEqual([3, 3, undefined, undefined, undefined, undefined, undefined, undefined, undefined, undefined])
  })

  it('takes nothing that isn’t a filter for one', () => {
    const set = (s: Record<string, unknown>) => Object.fromEntries(Object.entries(validateHistorySearch(s)).filter(([, v]) => v !== undefined))
    expect(set({ days: '0' })).toEqual({})
    expect(set({ days: '-1', user: 'x', mode: 'fast', q: '' })).toEqual({})
    expect(set({ days: '90', user: '2', mode: 'transcode', fold: 'false' })).toEqual({ days: 90, user: 2, mode: 'transcode', fold: false })
    // An older address asked for sittings one by one; what it lists is the same.
    expect(set({ grouped: 'false', completed: 'true' })).toEqual({ completed: 'true' })
    expect([validatePersonSearch({ user: '2' }), validatePersonSearch({ user: 'me' })]).toEqual([{ user: 2 }, { user: undefined }])
  })

  it('keeps all time apart from a period nobody chose', () => {
    expect([validateStatsSearch({ days: '0' }).days, validateStatsSearch({}).days, validateStatsSearch({ days: '5' }).days]).toEqual([0, undefined, undefined])
  })

  it('asks the server for a period by its first day, and never how the page folds it', () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 11, 23, 18, 0) })
    expect(toFilters({ days: 7, fold: false, user: 2 })).toEqual({ user: 2, from: '2026-12-17', to: undefined })
    expect(toFilters({ from: '2026-12-01', to: '2026-12-02' })).toEqual({ from: '2026-12-01', to: '2026-12-02' })
  })
})
