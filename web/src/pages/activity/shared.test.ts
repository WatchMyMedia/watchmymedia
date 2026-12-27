import { defaultParseSearch, defaultStringifySearch } from '@tanstack/react-router'
import { describe, expect, it } from 'vitest'
import { PARTS } from '../../lib/logWords'
import { REASONS } from '../../lib/reasons'
import { columnsOf, daysSaid, inHistory, onlyTitle, PERIODS, positive, titleKind, validateHistorySearch, validateLogSearch, validatePersonSearch, validatePlexSearch, validateStatsSearch } from './shared'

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

  it('names what Stats shows only where it isn’t what it shows unasked', () => {
    const stats = (s: Record<string, unknown>) => said(validateStatsSearch(s))
    expect(stats({ view: 'playback', by: 'plays', order: 'people', user: '2', library: '4', days: '90' })).toEqual({ view: 'playback', by: 'plays', order: 'people', user: 2, library: 4, days: 90 })
    expect(stats({ view: 'watching', by: 'time', order: 'most', user: 'me', library: 'all', days: '' })).toEqual({})
    // Which of the library's titles, and their order: those watched, in the list's own order, are what it shows unasked.
    expect(stats({ view: 'library', kind: 'show', filter: 'never', q: 'kites', sort: 'last', direction: 'asc' })).toEqual({ view: 'library', kind: 'show', filter: 'never', q: 'kites', sort: 'last', direction: 'asc' })
    expect(stats({ view: 'titles', kind: 'episode', filter: 'watched', q: '', sort: 'year', direction: 'up' })).toEqual({})
    expect([0, 7, 90, 365].map(columnsOf)).toEqual(['month', 'day', 'day', 'month'])
  })

  it('opens in History the viewings Stats counted', () => {
    const which = { days: 7, user: 2, library: 4 }
    expect(inHistory(which, { trouble: true })).toEqual({ user: 2, library: 4, days: 7, trouble: true })
    // A day has its own dates, and all time none.
    expect(inHistory(which, { from: '2026-12-22', to: '2026-12-22' })).toEqual({ user: 2, library: 4, from: '2026-12-22', to: '2026-12-22' })
    expect(inHistory({ days: 0 }, {})).toEqual({})
    expect([onlyTitle({ kind: 'movie', id: 51 }), onlyTitle({ kind: 'show', id: 61 })]).toEqual([{ movie: 51 }, { show: 61 }])
    expect(['movie', 'show', 'episode', undefined].map(titleKind)).toEqual(['movie', 'show', undefined, undefined])
    expect(set(inHistory(which, { trouble: true }))).toEqual({ user: 2, library: 4, days: 7, trouble: true })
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

  it('takes a day of the calendar for a date and nothing else, and two the wrong way round as the days between', () => {
    for (const from of ['abc', '2026-13-45', '2026-1-5', '2026-02-31', '0202-12-01', '20261201', ' 2026-12-01', '2026-12-01T10:00', 20261201]) expect(set({ from }), String(from)).toEqual({})
    expect(set({ from: '2028-02-29', to: 'abc' })).toEqual({ from: '2028-02-29' })
    expect(set({ from: '2026-12-10', to: '2026-12-02' })).toEqual({ from: '2026-12-02', to: '2026-12-10' })
    expect(said(validatePlexSearch({ from: '2026-13-45', to: '2026-12-02' }))).toEqual({ to: '2026-12-02' })
  })

  it('asks for no more days, and no longer a search, than the server takes', () => {
    expect([set({ days: 36_500 }), set({ days: 36_501 }), set({ days: '99999999999' })]).toEqual([{ days: 36_500 }, {}, {}])
    // A period it can't be is none: the dates beside it count.
    expect(set({ days: '99999999999', from: '2026-12-01' })).toEqual({ from: '2026-12-01' })
    expect(set({ q: 'x'.repeat(300) }).q).toBe('x'.repeat(200))
    // By letters, as the server counts, and never through the middle of one.
    expect(set({ q: '🎬'.repeat(201) }).q).toBe('🎬'.repeat(200))
  })

  it('takes a search for the words typed, though they look like something else', () => {
    // As the app's router hands them on from an address: a value it can read as one is no longer a string.
    const read = (address: string) => defaultParseSearch(address)
    expect(read('?q=1917')).toEqual({ q: 1917 })
    for (const typed of ['1917', '0', '-1', 'true', 'false', 'null', '[1,2]', '007', 'kites 2', '"kites']) {
      const address = read(`?q=${encodeURIComponent(typed)}`)
      expect([validateHistorySearch, validatePlexSearch, validateStatsSearch].map((v) => v(address).q), typed).toEqual([typed, typed, typed])
    }
    expect([read('?q='), read('?')].map((s) => validateHistorySearch(s).q)).toEqual([undefined, undefined])
    // Written back by the app itself, it stays what it is.
    expect(validateStatsSearch(read(defaultStringifySearch({ q: '1917' }))).q).toBe('1917')
  })

  it('leaves out of Stats’ address the period it shows unasked', () => {
    expect(PERIODS.map(daysSaid)).toEqual([7, undefined, 90, 365, 0])
    expect(PERIODS.map((d) => validateStatsSearch({ days: daysSaid(d) }).days ?? 30)).toEqual([...PERIODS])
  })

  it('narrows the log to every part there is a chip for, or to one found thing alone', () => {
    const log = (s: Record<string, unknown>) => said(validateLogSearch(s))
    expect(PARTS.map(([part]) => log({ part }))).toEqual([{}, { part: 'playback' }, { part: 'live-tv' }, { part: 'library' }, { part: 'sign-in' }, { part: 'workers' }])
    expect([log({ part: 'moon' }), log({ part: 'constructor' }), log({ found: '7' }), log({ found: '7', part: 'library' }), log({ found: 'x', part: 'library' })]).toEqual([{}, {}, { found: 7 }, { found: 7 }, { part: 'library' }])
  })

  it('narrows what came from Plex by what its list can be narrowed by', () => {
    const plex = (s: Record<string, unknown>) => said(validatePlexSearch(s))
    expect(plex({ user: '2', q: 'kites', type: 'episode', days: '30', mode: 'transcode', trouble: 'true' })).toEqual({ user: 2, q: 'kites', type: 'episode', days: 30 })
    expect(plex({ type: 'file', from: '2026-12-01' })).toEqual({ from: '2026-12-01' })
  })
})
