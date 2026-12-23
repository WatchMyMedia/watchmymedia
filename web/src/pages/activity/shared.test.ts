import { describe, expect, it } from 'vitest'
import { REASONS } from '../../lib/reasons'
import { positive, validateHistorySearch, validatePersonSearch, validatePlexSearch, validateStatsSearch } from './shared'

describe('Activity’s addresses', () => {
  it('reads an id or a number of days only where there is one', () => {
    expect(['3', 3, 'abc', '', undefined, '0', '-1', '1.5', 'NaN', true].map(positive)).toEqual([3, 3, undefined, undefined, undefined, undefined, undefined, undefined, undefined, undefined])
  })

  const said = (search: object) => Object.fromEntries(Object.entries(search).filter(([, v]) => v !== undefined))
  const set = (s: Record<string, unknown>) => said(validateHistorySearch(s))

  it('takes nothing that isn’t a filter for one', () => {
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

  it('keeps to viewings that had trouble, and to every reason there are words for', () => {
    expect([set({ trouble: 'true' }), set({ trouble: true }), set({ trouble: 'false' }), set({ trouble: 'some' })]).toEqual([{ trouble: true }, { trouble: true }, {}, {}])
    expect(Object.keys(REASONS).map((reason) => set({ reason }).reason)).toEqual(Object.keys(REASONS))
    expect(set({ reason: 'teleport' })).toEqual({})
  })

  it('holds a period or its own dates, never both', () => {
    expect(set({ days: 7, from: '2026-12-01', to: '2026-12-02' })).toEqual({ days: 7 })
    expect(set({ from: '2026-12-01', to: '2026-12-02' })).toEqual({ from: '2026-12-01', to: '2026-12-02' })
  })

  it('narrows what came from Plex by what its list can be narrowed by', () => {
    const plex = (s: Record<string, unknown>) => said(validatePlexSearch(s))
    expect(plex({ user: '2', q: 'kites', type: 'episode', days: '30', mode: 'transcode', trouble: 'true' })).toEqual({ user: 2, q: 'kites', type: 'episode', days: 30 })
    expect(plex({ type: 'file', from: '2026-12-01' })).toEqual({ from: '2026-12-01' })
  })
})
