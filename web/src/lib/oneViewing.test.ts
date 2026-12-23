import { describe, expect, it } from 'vitest'
import { at, MIN, sittings, stopped, stream, viewing } from '../testing/viewings'
import { happenings, openedWords, sittingsNote, sittingWords, toldBy, trackTicks, trackWords, viewingFigures, viewingSentence, watchedParts } from './oneViewing'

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
    // The second jumped ahead: four and a half minutes along the title, and three watched.
    expect(parts.map((p) => p.playedMs)).toEqual([undefined, 3 * MIN])
    expect(trackWords(parts)).toBe('Watched from the start to 7:40. Started at 7:35 and stopped at 12:05, with 3 min watched.')
    expect(trackWords(parts.map(({ fromMs, toMs }) => ({ fromMs, toMs })), [550_000])).toBe('Watched from the start to 7:40, then from 7:35 to 12:05. One wait at 9:10.')
    expect(trackWords([])).toBe('Nothing watched.')
    expect(trackTicks(44 * MIN)).toEqual(['0:00', '11:00', '22:00', '33:00', '44:00'])
    // One that went back past where it started is drawn from what it played.
    expect(watchedParts([{ positionMs: 10 * MIN, playedMs: 4 * MIN, detail: stream(20 * MIN) }])).toEqual([{ fromMs: 6 * MIN, toMs: 10 * MIN }])
  })

  it('says no more was watched than was, where something was jumped over', () => {
    // Three minutes from the start, then a jump to the credits.
    const [part] = watchedParts([{ positionMs: 44 * MIN, playedMs: 3 * MIN, detail: stream(0) }])
    expect(part).toEqual({ fromMs: 0, toMs: 44 * MIN, playedMs: 3 * MIN })
    expect(trackWords([part])).toBe('Started from the beginning and stopped at 44:00, with 3 min watched.')
    // A few seconds skipped here and there aren't a jump.
    expect(watchedParts([{ positionMs: 44 * MIN, playedMs: 43.5 * MIN, detail: stream(0) }])).toEqual([{ fromMs: 0, toMs: 44 * MIN }])
  })

  it('tells of one sitting, the one most was done to', () => {
    const plain = viewing({ detail: stream(0, { mode: 'direct', reasons: [] }) })
    const [first, second] = sittings
    expect(toldBy([first, plain])).toBe(first)
    expect(toldBy([plain, first])).toBe(first)
    // Of two alike it is the newest, and one that kept nothing of its stream is passed over.
    expect(toldBy([first, second])).toBe(second)
    expect(toldBy([first, viewing({ mode: 'transcode' })])).toBe(first)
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
