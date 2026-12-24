import Hls from 'hls.js'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { KEPT_EVENTS, PICKED, PlayerEvents, REPORT_EVENTS, heard, hlsFault, hlsRetried, videoFault, type PlayerEventsOf, type Told } from './playerEvents'

let now = 0
let at: number | undefined = 0
beforeEach(() => { now = 1_000_000; at = 60_000 })

const of = (o: PlayerEventsOf = {}): PlayerEventsOf => ({ now: () => now, position: () => at as number, firstAt: 0, ...o })
const asks = { wants: ['events'] }

/** A play that shows its picture, whose server asks. */
function asked(o?: PlayerEventsOf): PlayerEvents {
  const events = heard(undefined, asks, undefined, () => of(o))
  if (!events) throw new Error('not made')
  return events
}
const told = (events: PlayerEvents, last?: boolean) => events.take(last)?.events
const errors = (events: PlayerEvents, last?: boolean) => told(events, last)?.filter((e) => e.kind === 'error').map((e) => [e.code, e.recovered])

describe('when events are sent', () => {
  it('makes nothing until an answer asks, so an older server is sent none', () => {
    let made = 0
    const make = () => { made++; return of() }
    for (const answer of [{}, { wants: undefined }, { wants: [] }, { wants: ['something newer'] }, undefined]) expect(heard(undefined, answer, undefined, make)).toBeUndefined()
    expect(made).toBe(0)
    expect(heard(undefined, { wants: ['something newer', 'events'] }, undefined, make)).toBeInstanceOf(PlayerEvents)
  })

  it('sends a list with every report while it is asked, empty when nothing happened', () => {
    const events = asked()
    expect(told(events)).toEqual([])
    events.track('subtitles', undefined)
    expect(heard(events, asks, undefined, of)).toBe(events)
    expect(told(events)).toHaveLength(1)
    expect(told(events)).toEqual([])
  })

  it('lets go of everything when an answer no longer asks, and starts afresh when one does again', () => {
    const events = asked()
    events.jumped(0, 5_000)
    expect(heard(events, {}, undefined, of)).toBeUndefined()
    expect(told(asked())).toEqual([])
  })

  it('takes 20 a report, the oldest first, and the rest with the next', () => {
    const events = asked()
    for (let i = 1; i <= 45; i++) { events.jumped(0, i * 10_000); now += 1_000 }
    const sizes: number[] = []
    const to: (number | undefined)[] = []
    for (let i = 0; i < 4; i++) { const sent = told(events) ?? []; sizes.push(sent.length); to.push(...sent.map((e) => e.toMs)) }
    expect(sizes).toEqual([REPORT_EVENTS, REPORT_EVENTS, 5, 0])
    expect(to).toEqual(Array.from({ length: 45 }, (_, i) => (i + 1) * 10_000))
  })

  it('keeps 60 at most, and leaves out the newest: what came first says why', () => {
    const events = asked()
    for (let i = 1; i <= KEPT_EVENTS + 30; i++) { events.jumped(0, i * 10_000); now += 1_000 }
    const to = [1, 2, 3, 4].flatMap(() => told(events) ?? []).map((e) => e.toMs)
    expect(to).toEqual(Array.from({ length: KEPT_EVENTS }, (_, i) => (i + 1) * 10_000))
  })

  it('keeps what a failed report took, and asks with a plain one before it sends events again', () => {
    let events: PlayerEvents | undefined = asked()
    events.jumped(0, 5_000)
    now += 2_000
    const lost = events.take() as Told
    events.track('subtitles', undefined)
    events = heard(events, undefined, lost, of)
    // A server put back to a version that refuses events answers the report without them.
    expect(events?.take()).toBeUndefined()
    events = heard(events, asks, undefined, of)
    now += 3_000
    expect(told(events!)).toEqual([{ kind: 'jumped', positionMs: 0, toMs: 5_000, agoMs: 5_000 }, { kind: 'track', track: 'subtitles', to: 'off', agoMs: 3_000 }])
  })

  it('puts back what failed reports took in the order it happened, whichever fails first', () => {
    const events = asked()
    const take = (to: number) => { events.jumped(0, to); now += 1_000; return events.take() as Told }
    const [first, second, third] = [take(10_000), take(20_000), take(30_000)]
    events.jumped(0, 40_000)
    now += 1_000
    first.back()
    third.back()
    second.back()
    expect(told(events)?.map((e) => [e.toMs, e.agoMs])).toEqual([[10_000, 4_000], [20_000, 3_000], [30_000, 2_000], [40_000, 1_000]])
  })

  it('holds no more than its limit when a failed report’s come back', () => {
    const events = asked()
    for (let i = 1; i <= KEPT_EVENTS; i++) { events.jumped(0, i * 10_000); now += 1_000 }
    const lost = events.take() as Told
    for (let i = 1; i <= REPORT_EVENTS; i++) { events.jumped(0, i); events.jumped(0, i * 7_000); now += 1_000 }
    lost.back()
    expect([1, 2, 3, 4].flatMap(() => told(events) ?? [])).toHaveLength(KEPT_EVENTS)
  })
})

describe('the clock', () => {
  it('only goes forward: setting the computer’s changes nothing', () => {
    vi.useFakeTimers({ now: 1_000_000, toFake: ['Date', 'performance'] })
    try {
      const events = heard(undefined, asks, undefined, () => ({ firstAt: 0 })) as PlayerEvents
      events.waiting()
      vi.advanceTimersByTime(2_000)
      vi.setSystemTime(9_000_000)
      events.playing()
      vi.setSystemTime(10)
      vi.advanceTimersByTime(500)
      expect(told(events)).toEqual([{ kind: 'waited', tookMs: 2_000, agoMs: 500 }])
    } finally { vi.useRealTimers() }
  })
})

describe('the six events', () => {
  it('Started: how long the first picture took, once', () => {
    const events = asked({ firstAt: undefined })
    events.waiting()
    now += 900
    events.playing(3_100)
    now += 200
    events.playing(3_100)
    expect(told(events)).toEqual([{ kind: 'started', tookMs: 3_100, agoMs: 200 }])
  })

  it('Started: also when the server first asks just after the picture came, but not long after', () => {
    expect(told(asked({ firstAt: now - 9_000, tookMs: 2_400 }))).toEqual([{ kind: 'started', tookMs: 2_400, agoMs: 9_000 }])
    expect(told(asked({ firstAt: now - 60_000, tookMs: 2_400 }))).toEqual([])
    // Playback waited on the viewer: it wasn't timed.
    expect(told(asked({ firstAt: now - 100, tookMs: 0 }))).toEqual([])
  })

  it('Waited: where and for how long, once it carries on, and nothing under half a second', () => {
    const events = asked()
    events.waiting()
    now += 499
    events.playing()
    events.waiting()
    at = 61_000
    now += 300
    events.waiting() // still the same one
    now += 700
    expect(told(events)).toEqual([])
    events.playing()
    now += 50
    expect(told(events)).toEqual([{ kind: 'waited', tookMs: 1_000, positionMs: 60_000, agoMs: 50 }])
  })

  it('Waited: says when it was for a jump, and not when the picture had moved since', () => {
    const events = asked()
    events.jumped(60_000, 90_000)
    now += 100
    events.waiting()
    now += 2_000
    events.playing()
    now += 1_000
    events.waiting()
    now += 800
    events.playing()
    expect(told(events)?.filter((e) => e.kind === 'waited').map((e) => [e.tookMs, e.afterJump])).toEqual([[2_000, true], [800, undefined]])
  })

  it('Waited: for a jump is where that went, though the player still says where it left', () => {
    const where = () => {
      events.waiting()
      now += 1_000
      events.error({ code: 'x' }, 'retried')
      events.playing()
      return told(events)?.filter((e) => e.kind !== 'jumped').map((e) => e.positionMs)
    }
    const events = asked()
    events.jumped(60_000, 90_000)
    now += 200
    expect(where()).toEqual([90_000, 90_000])
    // Moving again, the player is asked: first where it went, then just before a jump back.
    at = 91_000
    now += 1_000
    expect(where()).toEqual([91_000, 91_000])
    events.jumped(91_000, 40_000)
    now += 200
    expect(where()).toEqual([40_000, 40_000])
    // Landed, and played on for some seconds with nothing said of it.
    events.jumped(41_000, 70_000)
    now += 4_000
    at = 73_800
    expect(where()).toEqual([73_800, 73_800])
  })

  it('Waited: for quick presses is where the last one went, as the jump says', () => {
    const events = asked()
    events.jumped(60_000, 70_000)
    now += 200
    events.waiting()
    for (const to of [80_000, 90_000]) {
      now += 300
      events.jumped(to - 10_000, to)
    }
    now += 1_500
    at = 90_000
    events.playing()
    now += 2_000
    expect(told(events)?.map((e) => [e.kind, e.positionMs, e.toMs, e.afterJump])).toEqual([['jumped', 60_000, 90_000, undefined], ['waited', 90_000, undefined, true]])
    // One that began by itself stays where it began, whatever is pressed during it.
    at = 95_000
    now += 20_000
    events.waiting()
    now += 1_000
    events.jumped(95_000, 30_000)
    now += 1_000
    events.playing()
    now += 2_000
    expect(told(events)?.filter((e) => e.kind === 'waited').map((e) => [e.positionMs, e.afterJump])).toEqual([[95_000, undefined]])
  })

  it('Waited: a jump explains one that begins within ten seconds', () => {
    const after = (ms: number) => {
      const events = asked()
      events.jumped(60_000, 90_000)
      now += ms
      events.waiting()
      now += 700
      return told(events, true)?.at(-1)
    }
    expect(after(9_999)).toMatchObject({ kind: 'waited', afterJump: true })
    expect(after(10_000)).toEqual({ kind: 'waited', tookMs: 700, positionMs: 60_000, agoMs: 0 })
  })

  it('Waited: ends when playback stops on an error, and none begins while the message is up', () => {
    let up = false
    const events = asked({ failed: () => up })
    events.waiting()
    now += 2_000
    events.error({ code: 'x' }, 'stopped')
    up = true
    now += 1_000
    events.waiting()
    now += 300_000
    expect(told(events, true)?.map((e) => [e.kind, e.tookMs])).toEqual([['waited', 2_000], ['error', undefined]])
    // Asked for again.
    up = false
    events.waiting()
    now += 900
    events.playing()
    expect(told(events)?.map((e) => [e.kind, e.tookMs])).toEqual([['waited', 900]])
  })

  it('Waited: ends at a pause and at the play’s last report', () => {
    const events = asked()
    events.waiting()
    now += 700
    events.paused()
    events.waiting()
    now += 600
    expect(told(events, true)?.map((e) => [e.kind, e.tookMs])).toEqual([['waited', 700], ['waited', 600]])
  })

  it('Jumped: quick presses are one jump, and one that goes nowhere is none', () => {
    const events = asked()
    events.jumped(60_000, 60_400)
    now += 5_000
    events.jumped(60_000, 70_000)
    now += 300
    events.jumped(60_000, 80_000)
    now += 300
    events.jumped(80_000, 90_000)
    now += 5_000
    events.jumped(95_000, 20_000)
    now += 1_000
    expect(told(events)).toEqual([{ kind: 'jumped', positionMs: 60_000, toMs: 90_000, agoMs: 6_000 }, { kind: 'jumped', positionMs: 95_000, toMs: 20_000, agoMs: 1_000 }])
  })

  it('Jumped: one just made waits for the next report, as another press may be part of it, unless that was the last', () => {
    const events = asked()
    events.track('subtitles', undefined)
    events.jumped(60_000, 70_000)
    // A seek is reported at once.
    expect(told(events)?.map((e) => e.kind)).toEqual(['track'])
    now += 300
    events.jumped(70_000, 80_000)
    expect(told(events)).toEqual([])
    now += 1_000
    expect(told(events)).toEqual([{ kind: 'jumped', positionMs: 60_000, toMs: 80_000, agoMs: 1_000 }])
    events.jumped(80_000, 90_000)
    expect(events.take(true)?.events).toEqual([{ kind: 'jumped', positionMs: 80_000, toMs: 90_000, agoMs: 0 }])
  })

  it('Jumped: a channel only goes back to live, and has no places', () => {
    const events = asked({ position: undefined })
    events.jumped()
    events.jumped()
    events.waiting()
    now += 1_500
    events.playing()
    expect(told(events)).toEqual([{ kind: 'jumped', agoMs: 1_500 }, { kind: 'waited', tookMs: 1_500, afterJump: true, agoMs: 0 }])
  })

  it('Changed quality: in the menu’s words, with why when it is known, and only when it changed', () => {
    const events = asked()
    events.quality('auto', '720', PICKED)
    events.quality('original', '2160', 'Raised to 4K for your connection.')
    events.quality(480, 720)
    events.quality('720', '720')
    events.quality(undefined, '720')
    events.quality(720, undefined)
    expect(told(events)).toEqual([
      { kind: 'quality', from: 'Automatic', to: '720p', why: PICKED, agoMs: 0 },
      { kind: 'quality', from: 'Original', to: '4K', why: 'Raised to 4K for your connection.', agoMs: 0 },
      { kind: 'quality', from: '480p', to: '720p', agoMs: 0 },
    ])
  })

  it('Changed track: the menu’s words, the web’s and the TV’s, and off', () => {
    const events = asked()
    events.track('sound', { title: 'French', detail: '5.1 surround' })
    events.track('subtitles', { label: 'English', detail: undefined })
    events.track('subtitles', undefined)
    expect(told(events)).toEqual([
      { kind: 'track', track: 'sound', to: 'French · 5.1 surround', agoMs: 0 },
      { kind: 'track', track: 'subtitles', to: 'English', agoMs: 0 },
      { kind: 'track', track: 'subtitles', to: 'off', agoMs: 0 },
    ])
  })

  it('Error: the player’s code and words, and where playback stopped', () => {
    const events = asked()
    events.error({ code: 'MEDIA_ERR_DECODE', message: 'no frame' }, 'stopped')
    events.error(undefined, 'stopped')
    expect(told(events)).toEqual([{ kind: 'error', code: 'MEDIA_ERR_DECODE', message: 'no frame', positionMs: 60_000, recovered: false, agoMs: 0 }])
  })

  it('Error: told once however often the player tries again, and as got past only once that is known', () => {
    const events = asked()
    expect(events.error({ code: 'fragLoadError', message: 'HTTP 500' }, 'retried')).toBe(true)
    now += 1_000
    expect(told(events)).toEqual([{ kind: 'error', code: 'fragLoadError', message: 'HTTP 500', positionMs: 60_000, agoMs: 1_000 }])
    for (let i = 0; i < 18; i++) { now += 5_000; expect(events.error({ code: 'fragLoadError' }, 'retried')).toBe(false) }
    expect(told(events)).toEqual([])
    // Got past, the next is another. That one is known to be got past before it is sent.
    events.gotPast('fragLoadError')
    events.error({ code: 'fragLoadError' }, 'retried')
    events.error({ code: 'levelLoadError' }, 'retried')
    events.gotPast('fragLoadError')
    expect(errors(events)).toEqual([['fragLoadError', true], ['levelLoadError', undefined]])
  })

  it('Error: known to be got past after its report failed, it is told so with the next', () => {
    const events = asked()
    events.error({ code: 'fragLoadError' }, 'retried')
    const lost = events.take() as Told
    events.gotPast('fragLoadError')
    lost.back()
    expect(errors(events)).toEqual([['fragLoadError', true]])
  })

  it('Error: the player’s own tries begin no wait, and the picture moving again is what gets past them', () => {
    const events = asked()
    events.playing()
    events.error({ code: 'fragLoadError' }, 'retried')
    now += 3_000
    events.playing() // as it goes on with what it has
    expect(told(events)).toEqual([{ kind: 'error', code: 'fragLoadError', positionMs: 60_000, agoMs: 3_000 }])
    events.error({ code: 'fragParsingError' }, 'retried')
    events.waiting()
    now += 2_000
    events.playing()
    expect(told(events)?.map((e) => [e.kind, e.tookMs, e.recovered])).toEqual([['error', undefined, true], ['waited', 2_000, undefined]])
    // It is a new one from here.
    expect(events.error({ code: 'fragLoadError' }, 'retried')).toBe(true)
  })

  it('Error: jumping away from one isn’t getting past it', () => {
    const events = asked()
    events.error({ code: 'fragLoadError' }, 'retried')
    events.waiting()
    now += 2_000
    events.jumped(60_000, 5_000)
    now += 100
    events.playing()
    expect(told(events, true)?.map((e) => [e.kind, e.recovered])).toEqual([['error', undefined], ['jumped', undefined], ['waited', undefined]])
    // Where it went, the same error is another, though the picture hasn't moved since.
    events.error({ code: 'fragLoadError' }, 'retried')
    events.jumped(5_000, 90_000)
    events.error({ code: 'fragLoadError' }, 'retried')
    expect(told(events, true)?.map((e) => [e.kind, e.positionMs])).toEqual([['error', 60_000], ['jumped', 5_000], ['error', 90_000]])
  })

  it('Error: while the app loads the stream again the picture waits, and it is got past once that plays', () => {
    const events = asked()
    events.playing()
    events.error({ code: 'PLAYER_ERROR_CONNECTION_FAILED' }, 'reloaded')
    now += 4_000
    events.playing()
    expect(told(events)).toEqual([
      { kind: 'error', code: 'PLAYER_ERROR_CONNECTION_FAILED', positionMs: 60_000, recovered: true, agoMs: 4_000 },
      { kind: 'waited', tookMs: 4_000, positionMs: 60_000, agoMs: 0 },
    ])
  })

  it('Error: loading the stream again under a pause is no wait, however long the pause, and playing on after is', () => {
    const events = asked()
    events.playing()
    events.paused()
    events.error({ code: 'PLAYER_ERROR_CONNECTION_FAILED' }, 'reloaded')
    now += 300_000
    // The person plays again, the player waits a moment, and the picture moves.
    events.waiting()
    now += 900
    events.playing()
    expect(told(events)?.map((e) => [e.kind, e.tookMs, e.recovered])).toEqual([['error', undefined, true], ['waited', 900, undefined]])
  })

  it('Error: before the first picture, that one coming is getting past it', () => {
    const events = asked({ firstAt: undefined })
    events.error({ code: 'levelLoadError' }, 'reloaded')
    now += 1_000
    events.playing(4_000)
    expect(told(events)?.map((e) => [e.kind, e.recovered])).toEqual([['error', true], ['started', undefined]])
  })

  it('Error: one that playback stops on in the end is told as that, once unless it was sent before', () => {
    const events = asked()
    events.error({ code: 'fragLoadError' }, 'retried')
    now += 9_000
    events.error({ code: 'fragLoadError' }, 'stopped')
    expect(told(events)).toEqual([{ kind: 'error', code: 'fragLoadError', positionMs: 60_000, recovered: false, agoMs: 0 }])
    events.error({ code: 'fragLoadError' }, 'reloaded')
    expect(errors(events)).toEqual([['fragLoadError', undefined]])
    events.error({ code: 'fragLoadError' }, 'stopped')
    expect(errors(events)).toEqual([['fragLoadError', false]])
  })

  it('Error: the app giving up on loading the stream again stops playback on the error it was for', () => {
    const events = asked()
    events.error({ code: 'levelLoadError' }, 'retried')
    events.error({ code: 'PLAYER_ERROR_CONNECTION_FAILED' }, 'reloaded')
    now += 3_000
    events.gaveUp()
    now += 1_000
    const all = told(events)
    expect(all?.map((e) => [e.kind, e.code, e.recovered, e.tookMs, e.agoMs])).toEqual([
      ['error', 'levelLoadError', undefined, undefined, 4_000], ['waited', undefined, undefined, 3_000, 1_000], ['error', 'PLAYER_ERROR_CONNECTION_FAILED', false, undefined, 1_000]])
    // Once is enough, and with nothing being loaded again it was no player's error.
    events.gaveUp()
    expect(told(events)).toEqual([])
  })

  it('Error: long words are cut between words, so the server can clean each whole', () => {
    const events = asked()
    events.error({ code: 'x', message: `${'word '.repeat(98)}https://films.example/a/${'b'.repeat(400)}` }, 'stopped')
    events.error({ code: 'y'.repeat(300), message: 'z'.repeat(900) }, 'stopped')
    const [first, second] = told(events) ?? []
    expect(first.message).toBe('word '.repeat(98).trim())
    expect([second.code?.length, second.message?.length]).toEqual([100, 500])
  })
})

describe('what the players say', () => {
  it('hls.js: its details and words, or the status it met', () => {
    expect(hlsFault({ details: 'fragLoadError' as never, fatal: false, error: { message: 'HTTP Error 503 Service Unavailable' }, response: { code: 503 } })).toEqual({ code: 'fragLoadError', message: 'HTTP Error 503 Service Unavailable' })
    expect(hlsFault({ details: 'levelLoadError' as never, fatal: true, response: { code: 403 } })).toEqual({ code: 'levelLoadError', message: 'HTTP 403' })
    expect(hlsFault({ details: 'levelParsingError' as never, fatal: true, reason: 'no EXTM3U delimiter' })).toEqual({ code: 'levelParsingError', message: 'no EXTM3U delimiter' })
  })

  it('hls.js: a stall it plays on from is a wait, a full buffer it trims nothing, and what it gives up on an error', () => {
    for (const details of ['bufferStalledError', 'bufferNudgeOnStall', 'bufferSeekOverHole', 'bufferFullError', 'aborted']) {
      expect(hlsFault({ details: details as never, fatal: false }), details).toBeUndefined()
    }
    expect(hlsFault({ details: 'bufferStalledError' as never, fatal: true })?.code).toBe('bufferStalledError')
    expect(hlsFault({ details: 'bufferFullError' as never, fatal: true })?.code).toBe('bufferFullError')
  })

  it('hls.js: got past an error once what failed comes, and listened to only until then', () => {
    const listening = new Map<string, Set<(event: string, data: object) => void>>()
    const on = (event: string, listener: (event: string, data: object) => void) => { listening.set(event, (listening.get(event) ?? new Set()).add(listener)) }
    const hls = { on, off: (event: string, listener: (event: string, data: object) => void) => { listening.get(event)?.delete(listener) } } as unknown as Hls
    const comes = (event: string, data: object) => { for (const listener of [...(listening.get(event) ?? [])]) listener(event, data) }
    const fails = (details: string, more: object = {}) => hlsRetried(events, hls, Hls.Events, { details, fatal: false, ...more } as never)
    const listeners = () => [...listening.values()].reduce((n, l) => n + l.size, 0)
    const { FRAG_BUFFERED, LEVEL_LOADED } = Hls.Events

    hlsRetried(undefined, hls, Hls.Events, { details: 'fragLoadError', fatal: false } as never)
    expect(listeners()).toBe(0)
    const events = asked()
    // A piece of the picture; the sound that goes on loading says nothing of it.
    for (let i = 0; i < 5; i++) fails('fragLoadError', { frag: { type: 'main' } })
    fails('bufferAppendError', { parent: 'main' })
    expect(listeners()).toBe(2)
    comes(FRAG_BUFFERED, { frag: { type: 'audio' } })
    comes(LEVEL_LOADED, {})
    expect(errors(events)).toEqual([['fragLoadError', undefined], ['bufferAppendError', undefined]])
    comes(FRAG_BUFFERED, { frag: { type: 'main' } })
    expect(listeners()).toBe(0)
    fails('fragLoadError', { frag: { type: 'main' } })
    comes(FRAG_BUFFERED, { frag: { type: 'main' } })
    // A list of pieces, which the pieces already in it say nothing of.
    fails('levelLoadError', { parent: 'main' })
    comes(FRAG_BUFFERED, { frag: { type: 'main' } })
    expect(errors(events)).toEqual([['fragLoadError', true], ['levelLoadError', undefined]])
    fails('manifestLoadError')
    comes(LEVEL_LOADED, {})
    expect(errors(events)).toEqual([['manifestLoadError', true]])
    fails('bufferFullError', { parent: 'main' })
    expect(listeners()).toBe(0)
    expect(errors(events)).toEqual([])
  })

  it('a video element: its code’s name and the browser’s words', () => {
    expect(videoFault({ code: 3, message: 'PIPELINE_ERROR_DECODE' } as MediaError)).toEqual({ code: 'MEDIA_ERR_DECODE', message: 'PIPELINE_ERROR_DECODE' })
    expect(videoFault(null)).toBeUndefined()
  })
})
