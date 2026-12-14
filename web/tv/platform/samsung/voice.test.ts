import { describe, expect, it, vi } from 'vitest'
import type { VoiceCommands } from '../platform'
import { listenForVoice, type VoiceCallbacks, type VoiceInteraction } from './voice'

/** Commands that record what they were asked and answer `answer`. */
function commands(answer = true, over: Partial<VoiceCommands> = {}) {
  const calls: unknown[][] = []
  const rec = (name: string) => (...args: unknown[]) => { calls.push([name, ...args]); return answer }
  const c: VoiceCommands = {
    state: () => 'player',
    play: rec('play'), pause: rec('pause'), fastForward: rec('fastForward'), rewind: rec('rewind'),
    skip: rec('skip'), seekTo: rec('seekTo'), restart: rec('restart'), next: rec('next'), previous: rec('previous'),
    subtitles: rec('subtitles'), cards: () => [], select: rec('select'), selectTitle: rec('selectTitle'),
    ...over,
  }
  return { c, calls }
}

/** Samsung's webapis.voiceinteraction, as the page describes it: the app sets its callbacks, then listens. */
function fakeTv(opts: { refuse?: boolean; builders?: boolean } = {}) {
  let callbacks: VoiceCallbacks | undefined
  const order: string[] = []
  const vi: VoiceInteraction = {
    setCallback: (cb) => { if (opts.refuse) throw new Error('SecurityError'); order.push('setCallback'); callbacks = cb },
    listen: () => { order.push('listen') },
    ...(opts.builders !== false && {
      buildVoiceInteractionContentContextItem: (positionX, positionY, title, aliasArr, bFocused) => ({ positionX, positionY, title, alias: aliasArr, bFocused }),
      buildVoiceInteractionContentContextResponse: (items) => JSON.stringify({ items }),
    }),
  }
  return { w: { webapis: { voiceinteraction: vi } }, get callbacks() { return callbacks! }, order }
}

describe('Bixby on Samsung', () => {
  it('sets its callbacks, then listens', () => {
    const tv = fakeTv()
    expect(listenForVoice(commands().c, tv.w)).toBe(true)
    expect(tv.order).toEqual(['setCallback', 'listen'])
  })

  it('does nothing where the TV has no voice API or refuses it', () => {
    expect(listenForVoice(commands().c, {})).toBe(false)
    expect(listenForVoice(commands().c, { webapis: {} })).toBe(false)
    expect(listenForVoice(commands().c, fakeTv({ refuse: true }).w)).toBe(false)
  })

  it('tells the TV what the app shows, in Samsung’s words', () => {
    const states = { home: 'Home', list: 'List', player: 'Player', search: 'Search', settings: 'Setting', unknown: 'Unknown' } as const
    for (const [state, word] of Object.entries(states)) {
      const tv = fakeTv()
      listenForVoice(commands(true, { state: () => state as keyof typeof states }).c, tv.w)
      expect(tv.callbacks.onupdatestate()).toBe(word)
    }
    const tv = fakeTv()
    listenForVoice(commands(true, { state: () => { throw new Error('gone') } }).c, tv.w)
    expect(tv.callbacks.onupdatestate()).toBe('Unknown')
  })

  it('maps the transport onto the app’s commands, in seconds', () => {
    const tv = fakeTv()
    const { c, calls } = commands()
    listenForVoice(c, tv.w)
    const cb = tv.callbacks
    expect([cb.onplay(), cb.onpause(), cb.onfastforward(), cb.onrewind(), cb.onrestart()]).toEqual([true, true, true, true, true])
    expect(cb.onskipforward(30)).toBe(true)
    expect(cb.onskipbackward(10)).toBe(true)
    expect(cb.onsetplayposition(600)).toBe(true)
    expect(cb.onchangenexttrack()).toBe(true)
    expect(cb.onchangeprevioustrack()).toBe(true)
    expect(calls).toEqual([['play'], ['pause'], ['fastForward'], ['rewind'], ['restart'], ['skip', 30], ['skip', -10], ['seekTo', 600], ['next'], ['previous']])
  })

  it('turns subtitles on and off, and leaves other modes to the TV', () => {
    const tv = fakeTv()
    const { c, calls } = commands()
    listenForVoice(c, tv.w)
    expect(tv.callbacks.onchangesubtitlemode('MEDIA_FUNCTION_ON')).toBe(true)
    expect(tv.callbacks.onchangesubtitlemode('MEDIA_FUNCTION_OFF')).toBe(true)
    expect(tv.callbacks.onchangesubtitlemode('MEDIA_ZOOM_IN')).toBe(false)
    expect(calls).toEqual([['subtitles', true], ['subtitles', false]])
  })

  it('answers false for what the app doesn’t take, so the TV does its own', () => {
    const tv = fakeTv()
    listenForVoice(commands(false).c, tv.w)
    const cb = tv.callbacks
    expect([cb.onplay(), cb.onpause(), cb.onfastforward(), cb.onrewind(), cb.onskipforward(30), cb.onchangenexttrack(), cb.onselection(2)]).toEqual([false, false, false, false, false, false, false])
  })

  it('answers false for a command that throws, and for numbers that make no sense', () => {
    const tv = fakeTv()
    const { c, calls } = commands(true, { play: () => { throw new Error('no') } })
    listenForVoice(c, tv.w)
    const cb = tv.callbacks
    expect(cb.onplay()).toBe(false)
    expect(cb.onskipforward(-5)).toBe(false)
    expect(cb.onskipforward(Number.NaN)).toBe(false)
    expect(cb.onsetplayposition(undefined as unknown as number)).toBe(false)
    expect(cb.onselection(-2)).toBe(false)
    expect(cb.onselection(1.5)).toBe(false)
    expect(cb.ontitleselection('  ')).toBe(false)
    expect(calls).toEqual([])
  })

  it('chooses a card by place, from the last (-1) through the focused one (0) to the first (1) and on', () => {
    const tv = fakeTv()
    const { c, calls } = commands()
    listenForVoice(c, tv.w)
    expect([tv.callbacks.onselection(-1), tv.callbacks.onselection(0), tv.callbacks.onselection(1), tv.callbacks.onselection(3)]).toEqual([true, true, true, true])
    expect(calls).toEqual([['select', -1], ['select', 0], ['select', 1], ['select', 3]])
  })

  it('describes the cards on screen with Samsung’s builders, and chooses one by title', () => {
    const tv = fakeTv()
    const { c, calls } = commands(true, { cards: () => [{ title: 'Harbor Lights', x: 0, y: 0, focused: true }, { title: 'Dead Reckoning Bay', x: 1, y: 0, focused: false }] })
    listenForVoice(c, tv.w)
    expect(JSON.parse(tv.callbacks.onrequestcontentcontext())).toEqual({ items: [
      { positionX: 0, positionY: 0, title: 'Harbor Lights', alias: [], bFocused: true },
      { positionX: 1, positionY: 0, title: 'Dead Reckoning Bay', alias: [], bFocused: false },
    ] })
    expect(tv.callbacks.ontitleselection('Dead Reckoning Bay')).toBe(true)
    expect(calls).toEqual([['selectTitle', 'Dead Reckoning Bay']])
  })

  it('describes no cards where the builders are missing or reading the screen fails', () => {
    const bare = fakeTv({ builders: false })
    listenForVoice(commands().c, bare.w)
    expect(bare.callbacks.onrequestcontentcontext()).toBe('')
    const failing = fakeTv()
    listenForVoice(commands(true, { cards: () => { throw new Error('no DOM') } }).c, failing.w)
    expect(JSON.parse(failing.callbacks.onrequestcontentcontext())).toEqual({ items: [] })
  })

  it('builds each item through the TV’s own object', () => {
    const tv = fakeTv()
    const build = vi.spyOn(tv.w.webapis.voiceinteraction, 'buildVoiceInteractionContentContextItem')
    listenForVoice(commands(true, { cards: () => [{ title: 'Harbor Lights', x: 2, y: 1, focused: false }] }).c, tv.w)
    tv.callbacks.onrequestcontentcontext()
    expect(build).toHaveBeenCalledWith(2, 1, 'Harbor Lights', [], false)
    expect(build.mock.contexts[0]).toBe(tv.w.webapis.voiceinteraction)
  })
})
