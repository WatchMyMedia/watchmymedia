import { describe, expect, it } from 'vitest'
import {
  episodeLink,
  itemLink,
  soFarWords,
  beganAt,
  byDay,
  datesIn,
  datesWords,
  dayEntries,
  dayTotal,
  happenings,
  itemShort,
  itemWords,
  openedWords,
  openLabel,
  outcomeOf,
  personName,
  plexSum,
  reachedPercent,
  resultWords,
  runResult,
  runTrouble,
  runWhere,
  runWords,
  showingWords,
  sittingsNote,
  sittingWords,
  totalOf,
  totalWords,
  trackTicks,
  trackWords,
  troubleWords,
  viewingFigures,
  viewingSentence,
  viewingsWords,
  waitWords,
  watchedParts,
  whereWords,
  whose,
  type Viewing,
} from './viewings'

const MIN = 60_000
const now = new Date(2026, 11, 23, 18, 0)
const at = (hour: number, minute = 0, day = 23) => new Date(2026, 11, day, hour, minute).toISOString()

let id = 0
/** A viewing of an episode of Harbour Lights by Sam, over with as it says. */
function viewing(over: Partial<Omit<Viewing, 'item'>> & { season?: number; episode?: number; item?: Partial<Viewing['item']> } = {}): Viewing {
  const { season = 2, episode = 1, item, ...rest } = over
  id++
  return {
    id,
    groupId: id,
    groupCount: 1,
    groupStartedAt: rest.startedAt ?? at(15, 40),
    startedAt: at(15, 40),
    stoppedAt: at(16, 27),
    positionMs: 46 * MIN,
    durationMs: 47 * MIN,
    playedMs: 47 * MIN,
    pausedMs: 0,
    percent: 98,
    completed: true,
    endReason: 'ended',
    mode: 'direct',
    network: 'local',
    user: { id: 2, name: 'Sam' },
    device: { id: 1, name: 'Living Room TV' },
    item: { type: 'episode', title: 'Low Tide', showTitle: 'Harbour Lights', showId: 9, seasonNumber: season, episodeNumber: episode, ...item },
    ...rest,
  } as Viewing
}

const stream = (startPositionMs: number, over = {}) => ({ startPositionMs, bytesSent: 0, bufferingMs: 0, stream: { mode: 'transcode', quality: 'auto', reasons: ['bitrate 14 Mbps exceeds 8 Mbps'], step: '720', ...over } }) as unknown as Viewing['detail']

/** Paper Kites, stopped part-way in two sittings, away from home. */
const kites = { item: { title: 'Tailwind', showTitle: 'Paper Kites', showId: 4 }, season: 1, episode: 7, completed: false, durationMs: 44 * MIN, mode: 'transcode', network: 'remote', device: { name: 'Kitchen iPad' }, user: { id: 5, name: 'Leo' } } as const
const sittings = [
  viewing({ ...kites, startedAt: at(16, 48), stoppedAt: at(16, 56), positionMs: 7.66 * MIN + 400, playedMs: 8 * MIN, endReason: 'closed', detail: stream(0) }),
  viewing({ ...kites, startedAt: at(17, 2), stoppedAt: at(17, 6), positionMs: 12 * MIN + 5_000, playedMs: 3 * MIN, endReason: 'stopped', detail: stream(7 * MIN + 35_000) }),
]
const stopped = viewing({ ...kites, startedAt: at(17, 2), groupStartedAt: at(16, 48), stoppedAt: at(17, 6), positionMs: 12 * MIN + 5_000, playedMs: 11 * MIN, percent: 27.4, groupCount: 2 })

describe('titles', () => {
  it('words an episode, a movie and a file', () => {
    expect(itemWords(viewing({ season: 2, episode: 4, item: { title: 'The Crossing' } }).item)).toEqual({ title: 'Harbour Lights', subtitle: 'S2 E4 · The Crossing' })
    expect(itemWords(viewing({ episode: 4, item: { title: 'Episode 4' } }).item).subtitle).toBe('S2 E4')
    expect(itemWords({ type: 'movie', title: 'Copper Canyon', year: 2019 })).toEqual({ title: 'Copper Canyon', subtitle: '2019 · Movie' })
    expect(itemWords({ type: 'movie', title: 'Copper Canyon' }).subtitle).toBe('Movie')
    expect(itemWords({ type: 'file', title: 'clip.mkv' }).subtitle).toBe('Not matched')
    expect([itemShort(sittings[0].item), itemShort({ type: 'movie', title: 'Copper Canyon', year: 2019 })]).toEqual(['Paper Kites, S1 E7', 'Copper Canyon'])
  })
})

describe('what came of a viewing', () => {
  it('says finished with the time it took, or where it stopped', () => {
    const over = (positionMin: number, durationMin: number) => resultWords({ completed: false, positionMs: positionMin * MIN, durationMs: durationMin * MIN, playedMs: 0 }).text
    expect(resultWords(viewing({ playedMs: 112 * MIN }))).toEqual({ done: true, text: 'Finished', time: '1 h 52 min' })
    expect(resultWords(stopped)).toEqual({ done: false, text: 'Stopped at 12 of 44 min', time: '' })
    expect([over(57.8, 121), over(64, 121), over(12, 0), over(0.4, 44)]).toEqual(['Stopped at 58 min of 2 h 1 min', 'Stopped at 1 h 4 min of 2 h 1 min', 'Stopped at 12 min', 'Stopped in the first minute'])
    expect([reachedPercent(stopped), reachedPercent(viewing({ percent: 91 })), reachedPercent({ completed: false, percent: 140 })]).toEqual([27, 100, 100])
  })

  it('marks waits worth knowing of, and says nothing where none were told', () => {
    expect(troubleWords({ waits: 1, waitedMs: 14_000 })).toBe('Waited 14 s')
    expect(troubleWords({ waits: 3, waitedMs: 3_000 })).toBe('Waited 3 times')
    expect(troubleWords({ waits: 2, waitedMs: 4_900 })).toBeUndefined()
    expect(troubleWords({ waits: 0, waitedMs: 0 })).toBeUndefined()
    expect(troubleWords({})).toBeUndefined()
    expect(outcomeOf({ ...stopped, waits: 1, waitedMs: 14_000 })).toEqual({ done: false, text: 'Stopped at 12 of 44 min', time: '', percent: 27, trouble: 'Waited 14 s' })
    expect([waitWords(3_100), waitWords(400), waitWords(14_200), waitWords(80_000), waitWords(120_000)]).toEqual(['3.1 s', '0.4 s', '14 s', '1 min 20 s', '2 min'])
  })

  it('says where, and whose', () => {
    expect([whereWords(stopped), whereWords(viewing()), whereWords({ network: 'tailnet' })]).toEqual(['Kitchen iPad · Away', 'Living Room TV', 'An unknown device · Away'])
    expect([whose({ id: 5, name: 'Leo' }, false), whose({ id: 5, name: 'Leo' }, true), personName({ id: 0, name: 'Old' })]).toEqual(['Leo’s', 'your', 'Old (deleted)'])
  })
})

describe('days and runs', () => {
  it('totals a day', () => {
    expect(totalWords(totalOf([viewing(), viewing()]))).toBe('2 viewings · 1 h 34 min')
    expect(totalWords({ viewings: 1, playedMs: 0 })).toBe('1 viewing')
    expect([viewingsWords(128), viewingsWords(1), viewingsWords(10_000, true)]).toEqual(['128 viewings', '1 viewing', '10,000+ viewings'])
  })

  it('puts a viewing under the day it is listed on, by its first sitting that day', () => {
    expect(beganAt(stopped)).toBe(at(16, 48))
    const overnight = viewing({ startedAt: at(9), groupStartedAt: at(22, 0, 21) })
    expect(beganAt(overnight)).toBe(at(9))
    expect(byDay([stopped, overnight, viewing({ startedAt: at(20, 0, 21) })], beganAt, now, 'en-US').map((d) => [d.name, d.rows.length])).toEqual([['Today', 2], ['Monday, December 21', 1]])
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
    expect([openLabel(dayEntries(run, true)[1], false), openLabel(dayEntries(run, true)[0], true, true)]).toEqual(['Open Sam’s episodes of Harbour Lights', 'Close your viewing of Harbour Lights'])
    expect(runTrouble(three)).toBeUndefined()
    expect(runTrouble([{ waits: 1, waitedMs: 14_000 }, {}])).toBe('Waited 14 s')
  })
})

describe('one viewing', () => {
  it('says how it went', () => {
    expect(viewingSentence(stopped, sittings, 'Leo')).toBe('Leo got to 12 of 44 min in 2 sittings and stopped there. The video was converted to 720p to fit the limit for watching away from home.')
    expect(viewingSentence(viewing(), [viewing()], 'You')).toBe('You watched it to the end. Living Room TV played the file as it is.')
    expect(viewingSentence(viewing({ completed: false, positionMs: 20_000 }), [], 'Leo')).toBe('Leo stopped in the first minute.')
    const waited = [{ ...sittings[0], waits: 0, waitedMs: 0 }, { ...sittings[1], waits: 1, waitedMs: 14_000 }]
    expect(viewingSentence(stopped, waited, 'Leo', 'right after a jump ahead')).toMatch(/ It waited once, for 14 s, right after a jump ahead\.$/)
    expect(openedWords(stopped, sittings)).toBe('Got to 12 of 44 min in 2 sittings, 11 min watched.')
    expect(openedWords(stopped, waited)).toBe('Got to 12 of 44 min in 2 sittings, 11 min watched. Waited once, for 14 s.')
    expect(openedWords(viewing(), [viewing()])).toBe('Finished, 47 min watched.')
  })

  it('gives the figures it has, and the player’s own only when it told them', () => {
    expect(viewingFigures(stopped, sittings)).toEqual([
      { label: 'Watched', value: '11 min', note: 'of 44 min' },
      { label: 'Got to', value: '12:05', note: '27% of the episode' },
    ])
    expect(viewingFigures(stopped, [{ startupMs: 3_100, waits: 0, waitedMs: 0 }, { waits: 1, waitedMs: 14_000 }], 'after a jump').slice(2)).toEqual([
      { label: 'Started in', value: '3.1 s', note: 'to the first picture' },
      { label: 'Waited', value: 'Once', note: '14 s, after a jump' },
    ])
    expect(viewingFigures(viewing(), [{ waits: 0 }]).slice(1)).toEqual([{ label: 'Got to', value: 'The end', note: undefined }, { label: 'Waited', value: 'Never', note: 'it played without stopping' }])
  })

  it('draws and says where along the title it was watched', () => {
    const parts = watchedParts(sittings)
    expect(parts.map((p) => [Math.round(p.fromMs / 1000), Math.round(p.toMs / 1000)])).toEqual([[0, 460], [455, 725]])
    expect(trackWords(parts, [550_000])).toBe('Watched from the start to 7:40, then from 7:35 to 12:05. One wait at 9:10.')
    expect(trackWords([])).toBe('Nothing watched.')
    expect(trackTicks(44 * MIN)).toEqual(['0:00', '11:00', '22:00', '33:00', '44:00'])
    // One that went back past where it started is drawn from what it played.
    expect(watchedParts([{ positionMs: 10 * MIN, playedMs: 4 * MIN, detail: stream(20 * MIN) }])).toEqual([{ fromMs: 6 * MIN, toMs: 10 * MIN }])
  })

  it('lists what happened, with what its players told among it', () => {
    expect(happenings(sittings).map((h) => [h.what, h.note])).toEqual([
      ['Started from the beginning', undefined],
      ['Stopped at 7:40', 'the app or the page was closed'],
      ['Came back at 7:35', '5 s before where it stopped'],
      ['Stopped at 12:05', undefined],
    ])
    const told = [{ at: at(17, 3), what: 'Jumped ahead to 9:10' }, { at: at(17, 3), what: 'Waited 14 s', waited: true }]
    expect(happenings(sittings, told).map((h) => h.what)).toEqual(['Started from the beginning', 'Stopped at 7:40', 'Came back at 7:35', 'Jumped ahead to 9:10', 'Waited 14 s', 'Stopped at 12:05'])
    expect(happenings([viewing({ detail: stream(20 * MIN), startupMs: 3_100 }), viewing({ detail: stream(0) })]).map((h) => [h.what, h.note])).toEqual([
      ['Started from 20:00', 'the picture came up in 3.1 s'],
      ['Finished', undefined],
      ['Started again from the beginning', undefined],
      ['Finished', undefined],
    ])
  })

  it('says how its sittings lie', () => {
    const gap = (minutes: number) => sittingsNote([{ startedAt: at(10), stoppedAt: at(11) }, { startedAt: new Date(Date.parse(at(11)) + minutes * MIN).toISOString(), stoppedAt: at(23) }])
    expect(sittingsNote(sittings)).toBe('2, six minutes apart')
    expect([gap(0), gap(1), gap(180), gap(3 * 1440)]).toEqual(['2, one right after the other', '2, one minute apart', '2, three hours apart', '2, three days apart'])
    expect([sittingsNote([sittings[0]]), sittingsNote([...sittings, sittings[1]])]).toEqual(['', '3'])
    expect(sittings.map(sittingWords)).toEqual(['8 min, from the start', '3 min, from 7:35'])
  })
})

describe('what History is showing', () => {
  it('says which dates', () => {
    const words = (dates: Parameters<typeof datesWords>[0]) => [datesWords(dates, now, 'en-US'), datesIn(dates, now, 'en-US')]
    expect(words({})).toEqual(['All time', ''])
    expect(words({ days: 1 })).toEqual(['Today', 'today'])
    expect(words({ days: 30 })).toEqual(['Last 30 days', 'in the last 30 days'])
    expect(words({ days: 365 })).toEqual(['Last 12 months', 'in the last 12 months'])
    expect(words({ from: '2026-12-01', to: '2026-12-22' })).toEqual(['December 1 to Yesterday', 'from December 1 to yesterday'])
    expect(words({ from: '2026-12-01', to: '2026-12-01' })).toEqual(['December 1', 'on December 1'])
    expect(words({ from: '2026-12-23', to: '2026-12-23' })).toEqual(['Today', 'today'])
    expect(words({ from: '2026-12-01' })).toEqual(['Since December 1', 'since December 1'])
    expect(words({ to: '2026-12-01' })).toEqual(['Until December 1', 'until December 1'])
  })

  it('totals a day once it is all here, or as the server says', () => {
    expect(dayTotal([{ playedMs: 5 }, { playedMs: 6 }], true)).toEqual({ viewings: 2, playedMs: 11 })
    expect(dayTotal([{ playedMs: 5 }], false)).toBeUndefined()
    expect(dayTotal([{ playedMs: 5 }], false, { viewings: 9, playedMs: 99 })).toEqual({ viewings: 9, playedMs: 99 })
    expect([showingWords(14, 128), showingWords(3, 3), showingWords(1, 1), showingWords(50, 10_000, true)]).toEqual(['Showing 14 of 128 viewings', 'All 3 viewings', '1 viewing', 'Showing 50 of 10,000+ viewings'])
  })

  it('says what came from Plex and when', () => {
    const items = [{ importedAt: at(9, 0, 1) }, { importedAt: at(11, 0, 1) }]
    expect(plexSum(items, false, now, 'en-US')).toEqual({ count: '2 titles', brought: 'brought here on December 1' })
    expect(plexSum([...items, { importedAt: at(9) }], true, now, 'en-US')).toEqual({ count: 'More than 3 titles', brought: 'last brought here today' })
  })
})

it('says how far in somebody is', () => {
  expect(soFarWords(18 * 60_000, 48 * 60_000)).toBe('18 of 48 min in')
  expect(soFarWords(5_000, 48 * 60_000)).toBe('just started')
})

const linked = { type: 'episode', title: 'Double Shift', showTitle: 'Night Shift Diner', showId: 5, seasonNumber: 2, episodeNumber: 2, episodeId: 77 }

describe('links to titles', () => {
  it('sends an episode’s line to its own page and its show’s name to the show', () => {
    expect(episodeLink(linked)).toEqual({ to: '/shows/$showId/seasons/$number/episodes/$episodeId', params: { showId: '5', number: '2', episodeId: '77' } })
    expect(itemLink(linked)).toEqual({ to: '/shows/$showId', params: { showId: '5' } })
  })

  it('keeps specials, season 0', () => {
    expect(episodeLink({ ...linked, seasonNumber: 0 })?.params.number).toBe('0')
  })

  it('has no episode page for a movie, an unmatched file or an episode it can’t place', () => {
    expect(episodeLink({ type: 'movie', movieId: 3 })).toBeNull()
    expect(episodeLink({ type: 'file' })).toBeNull()
    expect(episodeLink({ ...linked, episodeId: undefined })).toBeNull()
    expect(episodeLink({ ...linked, seasonNumber: undefined })).toBeNull()
  })
})
