import { describe, expect, it } from 'vitest'
import { at, before, MIN, one, sittings, stopped, stream, told, viewing } from '../testing/viewings'
import { happenings, notKeptWords, sittingsNote, sittingTrouble, sittingWords, toldBy, trackTicks, trackWords, viewingFigures, waitedAt, watchedParts, wentWords, type Told } from './oneViewing'

const just = (sitting: Told['items'][number]): Told => ({ items: [sitting] })
const jump = (from: number, to: number) => ({ kind: 'jump', positionMs: from * MIN, toMs: to * MIN })
const wait = (position: number, waitedMs: number, afterJumpMs?: number, counted = true) => ({ kind: 'wait', positionMs: position * MIN, waitedMs, afterJumpMs, counted })

describe('how a viewing went', () => {
  it('is told on its page and, shorter, under its row', () => {
    expect(wentWords(stopped, told, 'Leo')).toBe(
      'Leo got to 12 of 44 min in 2 sittings and stopped there. The video was converted to 720p to fit the limit for watching away from home. It waited once, for 14 s, right after a jump ahead.',
    )
    expect(wentWords(stopped, told)).toBe('Got to 12 of 44 min in 2 sittings, 11 min watched. Waited once, for 14 s, right after a jump ahead.')
    expect(wentWords(viewing(), just(viewing()), 'You')).toBe('You watched it to the end. Living Room TV played the file as it is.')
    expect(wentWords(viewing(), just(viewing()))).toBe('Finished, 47 min watched.')
    expect(wentWords(viewing({ completed: false, positionMs: 20_000 }), { items: [] }, 'Leo')).toBe('Leo stopped in the first minute.')
  })

  it('says nothing of waits that weren’t kept, nor of none', () => {
    expect(wentWords(stopped, before)).toBe('Got to 12 of 44 min in 2 sittings, 11 min watched.')
    expect(wentWords(stopped, before, 'Leo')).not.toMatch(/wait/)
    expect(wentWords(viewing(), one([]))).toBe('Finished, 47 min watched.')
  })

  it('says what the waits came after only where that is so of each', () => {
    const went = (...events: Parameters<typeof one>[0]) => wentWords(viewing(), one(events)).split('. ')[1]
    expect(went(jump(20, 5), wait(5, 6_000, 300))).toBe('Waited once, for 6 s, right after a jump back.')
    expect(went(jump(5, 9), wait(9, 6_000, 300), jump(12, 30), wait(30, 5_000, 300))).toBe('Waited twice, for 11 s in all, each right after a jump.')
    expect(went(jump(5, 9), wait(9, 6_000, 300), wait(30, 5_000))).toBe('Waited twice, for 11 s in all.')
    // More waits than there are events of: nobody knows what the others came after.
    expect(wentWords(viewing(), { ...one([jump(5, 9), wait(9, 6_000, 300)]), waits: 4, waitedMs: 20_000 })).toMatch(/Waited 4 times, for 20 s in all\.$/)
  })

  it('doesn’t count a viewer’s own change, or a moment after a jump, as a wait', () => {
    const own = one([jump(5, 9), wait(9, 800, 200, false), { kind: 'switch', positionMs: 10 * MIN, waitedMs: 2_400 }])
    expect(wentWords(viewing(), own)).toBe('Finished, 47 min watched.')
    expect(viewingFigures(viewing(), own).at(-1)).toEqual({ label: 'Waited', value: 'Never', note: 'apart from jumps and changes' })
    expect(waitedAt(own)).toEqual([])
  })
})

describe('one viewing', () => {
  it('gives the figures it has, and its start and waits only where they were kept', () => {
    expect(viewingFigures(stopped, before)).toEqual([
      { label: 'Watched', value: '11 min', note: 'of 44 min' },
      { label: 'Got to', value: '12:05', note: '27% of the episode' },
    ])
    // The first picture is the first sitting's, not every sitting's together.
    expect(viewingFigures(stopped, told).slice(2)).toEqual([
      { label: 'Started in', value: '3.1 s', note: 'to the first picture' },
      { label: 'Waited', value: 'Once', note: '14 s, right after a jump ahead' },
    ])
    expect(viewingFigures(viewing(), one([])).slice(1)).toEqual([{ label: 'Got to', value: 'The end', note: undefined }, { label: 'Waited', value: 'Never', note: 'for the picture' }])
    // Two sittings and a pause between them aren't playing without a stop: it says only what it knows of.
    const twice: Told = { ...told, items: told.items.map((s) => ({ ...s, waits: 0, waitedMs: 0 })), waits: 0, waitedMs: 0, events: [] }
    expect(viewingFigures(stopped, twice).find((f) => f.label === 'Waited')).toEqual({ label: 'Waited', value: 'Never', note: 'for the picture' })
  })

  it('draws where along the title it was watched from the jumps themselves', () => {
    expect(watchedParts(told).map((p) => [p.fromMs / 1000, p.toMs / 1000])).toEqual([[0, 480], [550, 725]])
    expect(trackWords(watchedParts(told), waitedAt(told))).toBe('Watched from the start to 8:00, then from 9:10 to 12:05. One wait at 9:10.')
    // A stretch gone over twice, or back to, is one stretch.
    const back = one([jump(20, 5), jump(30, 40)], { completed: false, positionMs: 44 * MIN })
    expect(watchedParts(back).map((p) => [p.fromMs / MIN, p.toMs / MIN])).toEqual([[0, 30], [40, 44]])
  })

  it('counts the parts and the waits where there are too many to name', () => {
    const many = one([1, 2, 3, 4, 5, 6].flatMap((i) => [jump(i * 6, i * 6 + 3), wait(i * 6 + 3, 5_000, 100)]))
    expect(trackWords(watchedParts(many), waitedAt(many))).toBe('Watched in 7 parts, between the start and 46:00. 6 waits.')
  })

  it('draws one whose jumps weren’t kept from its sittings', () => {
    const parts = watchedParts(before)
    expect(parts.map((p) => [Math.round(p.fromMs / 1000), Math.round(p.toMs / 1000)])).toEqual([[0, 460], [455, 725]])
    // The second jumped ahead: four and a half minutes along the title, and three watched.
    expect(parts.map((p) => p.playedMs)).toEqual([undefined, 3 * MIN])
    expect(trackWords(parts)).toBe('Watched from the start to 7:40. Started at 7:35 and stopped at 12:05, with 3 min watched.')
    expect(trackWords([])).toBe('Nothing watched.')
    expect(trackTicks(44 * MIN)).toEqual(['0:00', '11:00', '22:00', '33:00', '44:00'])
    // One that went back past where it started is drawn from what it played.
    expect(watchedParts(just(viewing({ positionMs: 10 * MIN, playedMs: 4 * MIN, detail: stream(20 * MIN) })))).toEqual([{ fromMs: 6 * MIN, toMs: 10 * MIN }])
  })

  it('says no more was watched than was, where something was jumped over', () => {
    // Three minutes from the start, then a jump to the credits.
    const [part] = watchedParts(just(viewing({ positionMs: 44 * MIN, playedMs: 3 * MIN, detail: stream(0) })))
    expect(part).toEqual({ fromMs: 0, toMs: 44 * MIN, playedMs: 3 * MIN })
    expect(trackWords([part])).toBe('Started from the beginning and stopped at 44:00, with 3 min watched.')
    // A few seconds skipped here and there aren't a jump.
    expect(watchedParts(just(viewing({ positionMs: 44 * MIN, playedMs: 43.5 * MIN, detail: stream(0) })))).toEqual([{ fromMs: 0, toMs: 44 * MIN }])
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

  it('lists what happened, each sitting between its start and its stop', () => {
    expect(happenings(told).map((h) => [h.what, h.note])).toEqual([
      ['Started from the beginning', 'the picture came up in 3.1 s'],
      ['Stopped at 7:40', 'the app or the page was closed'],
      ['Came back at 7:35', '5 s before where it stopped'],
      ['Jumped ahead to 9:10', undefined],
      ['Waited 14 s', 'right after the jump'],
      ['Stopped at 12:05', undefined],
    ])
    expect(happenings(told).filter((h) => h.waited).map((h) => h.what)).toEqual(['Waited 14 s'])
    const again: Told = { items: [viewing({ detail: stream(20 * MIN), startupMs: 3_100 }), viewing({ detail: stream(0) })] }
    expect(happenings(again).map((h) => [h.what, h.note])).toEqual([
      ['Started from 20:00', 'the picture came up in 3.1 s'],
      ['Finished', undefined],
      ['Started again from the beginning', undefined],
      ['Finished', undefined],
    ])
  })

  it('tells a viewer’s own jumps and changes with how soon the picture was back', () => {
    const own = one([jump(20, 5), wait(5, 800, 200, false), { kind: 'switch', positionMs: 10 * MIN, waitedMs: 2_400 }, { kind: 'switch', positionMs: 11 * MIN }, wait(30, 6_000)])
    expect(happenings(own).slice(1, -1)).toMatchObject([
      { what: 'Jumped back to 5:00', note: 'the picture was back in 0.8 s' },
      { what: 'Changed the sound, subtitles or quality', note: 'the picture was back in 2.4 s' },
      { what: 'Changed the sound, subtitles or quality', note: undefined },
      { what: 'Waited 6 s', note: 'at 30:00', waited: true },
    ])
  })

  it('gives a jump the first short wait after it, and none that came after a later jump', () => {
    const own = one([jump(5, 20), jump(21, 40), wait(40, 900, 100, false), wait(41, 700, 200, false), jump(42, 10), wait(10, 6_000, 300)], { positionMs: 12 * MIN })
    expect(happenings(own).slice(1, -1).map((h) => [h.what, h.note])).toEqual([
      ['Jumped ahead to 20:00', undefined],
      ['Jumped ahead to 40:00', 'the picture was back in 0.9 s'],
      ['Jumped back to 10:00', undefined],
      ['Waited 6 s', 'right after the jump'],
    ])
    // The one wait that counts came after the last jump, which went back.
    expect(viewingFigures(viewing(), own).find((f) => f.label === 'Waited')?.note).toBe('6 s, right after a jump back')
  })

  it('reads as many events as a sitting keeps a few times each, not each for every other', () => {
    let reads = 0
    const many = one(Array.from({ length: 250 }, (_, i) => [jump(i % 40, (i % 40) + 1), wait((i % 40) + 1, 800, 100, false)]).flat())
    const events = many.events!.map(({ kind, ...e }) => ({ ...e, get kind() { reads++; return kind } }))
    expect(happenings({ ...many, events })).toHaveLength(252)
    expect(reads).toBeLessThan(500 * 10)
  })

  it('says a start and a stop alone are all that was kept, and of which sittings', () => {
    expect(notKeptWords(told)).toBe('')
    expect(notKeptWords(one([]))).toBe('')
    expect(notKeptWords(before)).toBe('This viewing is from before the server kept jumps and waits, so all it knows is where it started and stopped.')
    expect(notKeptWords(just(viewing()))).toBe(notKeptWords(before))
    const half: Told = { items: [sittings[0], told.items[1]], events: told.events }
    expect(notKeptWords(half)).toBe('One of its sittings is from before the server kept jumps and waits, so all it knows is where it started and stopped.')
    // What was kept of the other is still told, but not as the whole viewing's.
    expect(happenings(half).map((h) => h.what)).toContain('Waited 14 s')
    expect(wentWords(stopped, half)).toBe('Got to 12 of 44 min in 2 sittings, 11 min watched.')
    expect(viewingFigures(stopped, half).map((f) => f.label)).toEqual(['Watched', 'Got to'])
  })

  it('says so where more happened than was kept, and draws no stretch it can’t vouch for', () => {
    const events = [jump(5, 20), wait(20, 6_000, 300), jump(30, 10)]
    const whole = one(events, { positionMs: 40 * MIN, playedMs: 17 * MIN })
    const cut: Told = { ...whole, eventsCut: true }
    // The start and the stop, which every sitting has, aren't among those kept.
    const ends: Told = { ...cut, events: ['start', ...cut.events!, 'stop'].map((e) => (typeof e === 'string' ? { ...cut.events![0], kind: e, toMs: undefined } : e)) }
    expect(notKeptWords(whole)).toBe('')
    expect(notKeptWords(cut)).toBe('Only the first 3 events of this viewing were kept, so the last of its jumps, waits and changes aren’t here.')
    expect(notKeptWords(ends)).toBe(notKeptWords(cut))
    expect(notKeptWords({ ...told, eventsCut: true })).toBe('Only the first 2 events of a sitting were kept, so the last of its jumps, waits and changes aren’t here.')
    expect(notKeptWords({ ...told, items: [sittings[0], told.items[1]], eventsCut: true })).toMatch(/^One of its sittings is from before .* Only the first 2 events of a sitting were kept/)
    // Two minutes were played after the last jump kept: not the half hour from there to where it stopped.
    expect(watchedParts(cut)).toEqual([{ fromMs: 0, toMs: 5 * MIN }, { fromMs: 20 * MIN, toMs: 30 * MIN }])
    expect(watchedParts({ ...told, eventsCut: true })).toEqual(watchedParts(told))
  })

  it('says what trouble a sitting had, none, or that nobody knows', () => {
    expect(told.items.map(sittingTrouble)).toEqual([{ text: 'None', warn: false }, { text: 'Waited 14 s', warn: true }])
    expect(sittingTrouble({ waits: 1, waitedMs: 1_200 })).toEqual({ text: 'Waited 1.2 s', warn: false })
    expect(sittingTrouble({})).toEqual({ text: 'Not kept', warn: false })
  })

  it('says how its sittings lie', () => {
    const gap = (minutes: number) => sittingsNote([{ startedAt: at(10), stoppedAt: at(11) }, { startedAt: new Date(Date.parse(at(11)) + minutes * MIN).toISOString(), stoppedAt: at(23) }])
    expect(sittingsNote(sittings)).toBe('2, six minutes apart')
    expect([gap(0), gap(1), gap(180), gap(3 * 1440)]).toEqual(['2, one right after the other', '2, one minute apart', '2, three hours apart', '2, three days apart'])
    expect([sittingsNote([sittings[0]]), sittingsNote([...sittings, sittings[1]])]).toEqual(['', '3'])
    expect(sittings.map(sittingWords)).toEqual(['8 min, from the start', '3 min, from 7:35'])
  })
})
