import { describe, expect, it } from 'vitest'
import { at, MIN, now, stopped, viewing } from '../testing/viewings'
import {
  beganAt,
  byDay,
  datesIn,
  datesWords,
  dayEntries,
  dayOf,
  dayTotals,
  entryLink,
  onePlace,
  openLabel,
  outcomeOf,
  plexSum,
  reachedPercent,
  resultWords,
  runResult,
  runSent,
  runTrouble,
  runWhere,
  runWords,
  showingWords,
  titlesWords,
  totalWords,
  troubleWords,
  whereWords,
  whose,
  type Viewing,
} from './viewings'

describe('what came of a viewing', () => {
  it('says finished with the time it took, or where it stopped', () => {
    const over = (positionMin: number, durationMin: number) => resultWords({ completed: false, positionMs: positionMin * MIN, durationMs: durationMin * MIN, playedMs: 0 }).text
    expect(resultWords(viewing({ playedMs: 112 * MIN }))).toEqual({ done: true, text: 'Finished', time: '1 h 52 min' })
    expect(resultWords(stopped)).toEqual({ done: false, text: 'Stopped at 12 of 44 min', time: '' })
    expect([over(57.8, 121), over(64, 121), over(12, 0), over(0.4, 44)]).toEqual(['Stopped at 58 min of 2 h 1 min', 'Stopped at 1 h 4 min of 2 h 1 min', 'Stopped at 12 min', 'Stopped in the first minute'])
    expect([reachedPercent(stopped), reachedPercent(viewing({ percent: 91 })), reachedPercent({ completed: false, percent: 140 })]).toEqual([27, 100, 100])
  })

  it('marks the viewings the server says had trouble, and no other whatever it waited', () => {
    expect(troubleWords({ trouble: true, waits: 1, waitedMs: 14_000 })).toBe('Waited 14 s')
    expect(troubleWords({ trouble: true, waits: 3, waitedMs: 3_000 })).toBe('Waited 3 times')
    expect(troubleWords({ trouble: true })).toBe('Had trouble')
    expect(troubleWords({ trouble: false, waits: 9, waitedMs: 90_000 })).toBeUndefined()
    expect(troubleWords({ waits: 1, waitedMs: 2_000 })).toBeUndefined()
    expect(troubleWords({})).toBeUndefined()
    expect(outcomeOf({ ...stopped, trouble: true, waits: 1, waitedMs: 14_000 })).toEqual({ done: false, text: 'Stopped at 12 of 44 min', time: '', percent: 27, trouble: 'Waited 14 s' })
  })

  it('says where, and whose', () => {
    expect([whereWords(stopped), whereWords(viewing()), whereWords({ network: 'tailnet' })]).toEqual(['Kitchen iPad · Away', 'Living Room TV', 'An unknown device · Away'])
    // Near a town where the server says so, which is where the address is and not the device.
    expect(whereWords({ ...stopped, near: 'Leeds' })).toBe('Kitchen iPad · Away · near Leeds')
    expect([whose({ id: 5, name: 'Leo' }, false), whose({ id: 5, name: 'Leo' }, true)]).toEqual(['Leo’s', 'your'])
  })
})

describe('days and runs', () => {
  it('totals a day as the server does, whichever page its rows are on', () => {
    const pages = [{ days: [{ day: '2026-12-23', plays: 6, playedMs: 323 * MIN }, { day: '2026-12-22', plays: 1, playedMs: 0 }] }, { days: [{ day: '2026-12-22', plays: 1, playedMs: 0 }] }, {}]
    expect([...dayTotals(pages)]).toEqual([['2026-12-23', '6 viewings · 5 h 23 min'], ['2026-12-22', '1 viewing']])
    expect(dayTotals([{}]).get('2026-12-23')).toBeUndefined()
    expect(totalWords({ plays: 2, playedMs: 94 * MIN })).toBe('2 viewings · 1 h 34 min')
  })

  it('lists a viewing under the server’s day, or this browser’s where it gives none', () => {
    const late = viewing({ startedAt: at(23, 30, 22), day: '2026-12-23' })
    expect([dayOf(late), dayOf({ ...late, day: undefined })]).toEqual(['2026-12-23', '2026-12-22'])
    expect(byDay([late], dayOf, now, 'en-US').map((d) => [d.key, d.name])).toEqual([['2026-12-23', 'Today']])
  })

  it('puts a viewing under the day it is listed on, by its first sitting that day', () => {
    expect(beganAt(stopped)).toBe(at(16, 48))
    const overnight = viewing({ startedAt: at(9), groupStartedAt: at(22, 0, 21) })
    expect(beganAt(overnight)).toBe(at(9))
    expect(byDay([stopped, overnight, viewing({ startedAt: at(20, 0, 21) })], dayOf, now, 'en-US').map((d) => [d.name, d.rows.length])).toEqual([['Today', 2], ['Monday, December 21', 1]])
  })

  const run = [
    viewing({ episode: 3, startedAt: at(17, 13), stoppedAt: at(18, 1), playedMs: 48 * MIN }),
    viewing({ user: { id: 5, name: 'Leo' }, episode: 1, startedAt: at(16, 40), stoppedAt: at(16, 50) }),
    viewing({ episode: 2, startedAt: at(16, 27), stoppedAt: at(17, 13), playedMs: 46 * MIN }),
    viewing({ episode: 1, startedAt: at(15, 40), stoppedAt: at(16, 27) }),
  ]

  it('folds episodes one person watched back to back, whoever watched in between', () => {
    const folded = dayEntries(run, true)
    expect(folded.map((e) => e.rows.map((r) => `${r.user.name} ${r.item.episodeNumber}`))).toEqual([['Leo 1'], ['Sam 1', 'Sam 2', 'Sam 3']])
    expect(dayEntries(run, false).map((e) => e.rows.length)).toEqual([1, 1, 1, 1])
  })

  it('leaves apart an episode skipped to, a long pause and another show', () => {
    const first = viewing({ episode: 1 })
    const alone = (next: Viewing) => dayEntries([next, first], true).length
    expect(alone(viewing({ episode: 2, startedAt: at(16, 30) }))).toBe(1)
    expect(alone(viewing({ episode: 3, startedAt: at(16, 30) }))).toBe(2)
    expect(alone(viewing({ episode: 2, startedAt: at(17, 30) }))).toBe(2)
    expect(alone(viewing({ episode: 2, startedAt: at(16, 30), item: { showId: 10 } }))).toBe(2)
    expect(alone(viewing({ season: 3, episode: 1, startedAt: at(16, 30) }))).toBe(1)
  })

  it('leaves apart episodes that played at once, but for a player that stopped a little late', () => {
    const first = viewing({ episode: 1, stoppedAt: at(16, 27) })
    const lines = (startedAt: string) => dayEntries([viewing({ episode: 2, startedAt }), first], true).length
    expect(lines(at(16, 0))).toBe(2)
    expect(lines(new Date(Date.parse(at(16, 27)) - 20_000).toISOString())).toBe(1)
  })

  it('leaves apart the episodes of someone or of a show that is gone, as no list could be made of them', () => {
    const lines = (over: Parameters<typeof viewing>[0]) => dayEntries([viewing({ episode: 2, startedAt: at(16, 30), ...over }), viewing({ episode: 1, ...over })], true).length
    expect(lines({})).toBe(1)
    expect(lines({ user: { id: 0, name: 'Old' } })).toBe(2)
    expect(lines({ item: { showId: undefined } })).toBe(2)
  })

  it('knows a run by its newest episode, so an earlier page adding to it is the same run', () => {
    const [newest, ...older] = [3, 2, 1].map((e) => viewing({ episode: e, startedAt: at(14 + e), stoppedAt: at(15 + e) }))
    const before = dayEntries([newest, older[0]], true)
    const after = dayEntries([newest, ...older], true)
    expect([before.map((e) => e.rows.length), after.map((e) => e.rows.length)]).toEqual([[2], [3]])
    expect(after[0].key).toBe(before[0].key)
  })

  it('links a run to its own viewings: whose they are, for an admin, and every day it ran over', () => {
    const [entry] = dayEntries([viewing({ episode: 2, startedAt: at(0, 20), stoppedAt: at(1, 5) }), viewing({ episode: 1, startedAt: at(23, 30, 22), stoppedAt: at(0, 19) })], true)
    expect(entryLink(entry, true).search).toEqual({ user: 2, show: 9, from: '2026-12-22', to: '2026-12-23', fold: false })
    // A member's list is their own whoever it names.
    expect(entryLink(entry, false).search).toEqual({ show: 9, from: '2026-12-22', to: '2026-12-23', fold: false })
    expect(entryLink({ key: '9', rows: [stopped] }, true)).toEqual({ to: '/activity/history/$groupId', params: { groupId: String(stopped.groupId) } })
  })

  it('words a run', () => {
    const three = dayEntries(run, true)[1].rows
    expect(runWords(three)).toBe('3 episodes · S2 E1 to E3')
    expect(runWords([viewing({ season: 1, episode: 5 }), viewing({ season: 1, episode: 6 })])).toBe('2 episodes · S1 E5 and E6')
    expect(runWords([viewing({ season: 1, episode: 10 }), viewing({ season: 2, episode: 1 })])).toBe('2 episodes · S1 E10 and S2 E1')
    expect(runResult(three)).toEqual({ done: true, text: 'Finished all 3', time: '2 h 21 min' })
    expect(runResult(three.slice(0, 2)).text).toBe('Finished both')
    expect(runResult([three[0], viewing({ completed: false })]).text).toBe('Finished 1 of 2')
    expect(runResult([viewing({ completed: false }), viewing({ completed: false })])).toMatchObject({ done: false, text: 'Finished none of them' })
    expect([runWhere(three), runWhere([three[0], stopped])]).toEqual(['Living Room TV', '2 places'])
    // Two devices of one name are one place to read of, and two to open.
    const on = (id: number, network: 'local' | 'remote' = 'local') => ({ device: { id, name: 'Phone' }, network })
    expect([onePlace(three), onePlace([on(1), on(1)]), onePlace([on(1), on(2)]), onePlace([on(1), on(1, 'remote')])]).toEqual([true, true, false, false])
    // A phone given another address on the way is near another town, and in the one place all the same.
    const away = (id: number, near?: string) => ({ ...on(id, 'remote'), near })
    expect([onePlace([away(1, 'Leeds'), away(1, 'York')]), onePlace([away(1, 'Leeds'), away(2, 'Leeds')])]).toEqual([true, false])
    expect([runWhere([away(1, 'Leeds'), away(1, 'Leeds')]), runWhere([away(1, 'Leeds'), away(1, 'York')]), runWhere([away(1, 'Leeds'), away(1)]), runWhere([away(1, 'Leeds'), on(1)])]).toEqual(['Phone · Away · near Leeds', 'Phone · Away', 'Phone · Away', '2 places'])
    expect([runSent([{ mode: 'audio' }]), runSent([{ mode: 'direct' }, { mode: 'remux' }]), runSent([{ mode: 'direct' }, { mode: 'audio' }, { mode: 'transcode' }])]).toEqual(['Sound converted', 'Original quality', '2 of 3 converted'])
    expect([openLabel(dayEntries(run, true)[1], false), openLabel(dayEntries(run, true)[0], true, true)]).toEqual(['Open Sam’s episodes of Harbour Lights', 'Close your viewing of Harbour Lights'])
    expect(runTrouble(three)).toBeUndefined()
    // What an episode without trouble waited isn't part of the run's.
    expect(runTrouble([{ trouble: true, waits: 1, waitedMs: 14_000 }, { waits: 1, waitedMs: 700 }, {}])).toBe('Waited 14 s')
    expect(runTrouble([{ trouble: true, waits: 3, waitedMs: 4_000 }, { trouble: true, waits: 1, waitedMs: 9_000 }])).toBe('Waited 4 times')
  })
})

describe('what History is showing', () => {
  it('says which dates', () => {
    const words = (dates: Parameters<typeof datesWords>[0]) => [datesWords(dates, now, 'en-US'), datesIn(dates, now, 'en-US')]
    expect(words({})).toEqual(['All time', ''])
    expect(words({ days: 1 })).toEqual(['Today', 'today'])
    expect(words({ days: 30 })).toEqual(['Last 30 days', 'in the last 30 days'])
    expect(words({ days: 365 })).toEqual(['Last 12 months', 'in the last 12 months'])
    expect(words({ from: '2026-12-01', to: '2026-12-01' })).toEqual(['December 1', 'on December 1'])
    expect(words({ from: '2026-12-23', to: '2026-12-23' })).toEqual(['Today', 'today'])
    expect(words({ from: '2026-12-01' })).toEqual(['Since December 1', 'since December 1'])
    expect(words({ from: '2026-12-22' })).toEqual(['Since Yesterday', 'since yesterday'])
    expect(words({ to: '2026-12-01' })).toEqual(['Until December 1', 'until December 1'])
  })

  it('names both ends of a range by their dates, however near, and a year that isn’t this one', () => {
    const range = (from: string, to: string) => datesWords({ from, to }, now, 'en-US')
    expect(range('2026-12-01', '2026-12-20')).toBe('December 1 to December 20')
    expect(range('2026-12-22', '2026-12-23')).toBe('December 22 to December 23')
    expect(range('2025-12-30', '2026-12-20')).toBe('December 30, 2025 to December 20')
    expect(datesIn({ from: '2026-12-01', to: '2026-12-20' }, now, 'en-US')).toBe('from December 1 to December 20')
    // One recent day alone keeps its name.
    expect(range('2026-12-20', '2026-12-20')).toBe('Sunday')
  })

  it('says how much of what there is shows', () => {
    expect([showingWords(50, 2_416, false, titlesWords), showingWords(100, 10_000, true, titlesWords)]).toEqual(['Showing 50 of 2,416 titles', 'Showing 100 of more than 10,000 titles'])
    expect([showingWords(14, 128), showingWords(3, 3), showingWords(1, 1), showingWords(50, 10_000, true)]).toEqual(['Showing 14 of 128 viewings', 'All 3 viewings', '1 viewing', 'Showing 50 of 10,000+ viewings'])
  })

  it('says what came from Plex and when', () => {
    const items = [{ importedAt: at(9, 0, 1) }, { importedAt: at(11, 0, 1) }]
    const page = (p: object) => p as Parameters<typeof plexSum>[0]
    expect(plexSum(page({ items, total: 389 }), now, 'en-US')).toEqual({ total: 389, capped: false, count: '389 titles', brought: 'brought here on December 1' })
    expect(plexSum(page({ items, next: 5, total: 10_000, totalCapped: true }), now, 'en-US')).toMatchObject({ capped: true, count: 'More than 10,000 titles' })
    // Not counted: what is here, and that there is more.
    expect(plexSum(page({ items: [...items, { importedAt: at(9) }], next: 5 }), now, 'en-US')).toEqual({ total: 3, capped: true, count: 'More than 3 titles', brought: 'last brought here today' })
    expect(plexSum(page({ items: [], total: 0 }), now, 'en-US')).toMatchObject({ total: 0, count: '0 titles', brought: '' })
  })
})
