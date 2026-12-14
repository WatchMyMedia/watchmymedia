import { afterEach, describe, expect, it } from 'vitest'
import type { Input } from './input'
import type { Route } from './routes'
import { appVoice, cardAt, cardTitled, registerPlayerVoice, setVoiceRoute, spoken, voiceCards, voiceStateOf, type PlayerVoice, type ShownCard } from './voice'

const card = (el: string, title: string, group: number, focused = false): ShownCard<string> => ({ el, title, group, focused })

// Home with Continue watching focused on its second card, and the row below it.
const home = [
  card('cw/1', 'Harbor Lights', 0), card('cw/2', 'Dead Reckoning Bay', 0, true), card('cw/3', 'The Long Field', 0),
  card('added/1', 'Amélie’s Garden', 1), card('added/2', 'Night Ferry', 1),
]

afterEach(() => { setVoiceRoute(undefined) })

describe('voice commands', () => {
  it('names what the app shows by the screen on top', () => {
    const states: [Route | undefined, string][] = [
      [undefined, 'unknown'], [{ name: 'home' }, 'home'], [{ name: 'search' }, 'search'], [{ name: 'settings' }, 'settings'],
      [{ name: 'player', play: { kind: 'file', fileId: 1 } }, 'player'], [{ name: 'player', play: { kind: 'live', channelId: '2' } }, 'player'],
      [{ name: 'library', type: 'movie' }, 'list'], [{ name: 'show', id: 4 }, 'list'], [{ name: 'liveGuide' }, 'list'], [{ name: 'watchlists' }, 'list'],
    ]
    for (const [route, state] of states) expect(voiceStateOf(route)).toBe(state)
  })

  it('places each card in its row for the assistant', () => {
    expect(voiceCards(home)).toEqual([
      { title: 'Harbor Lights', x: 0, y: 0, focused: false }, { title: 'Dead Reckoning Bay', x: 1, y: 0, focused: true },
      { title: 'The Long Field', x: 2, y: 0, focused: false }, { title: 'Amélie’s Garden', x: 0, y: 1, focused: false },
      { title: 'Night Ferry', x: 1, y: 1, focused: false },
    ])
  })

  it('counts places in the focused row: the first is 1, the last -1', () => {
    expect(cardAt(home, 1)).toBe('cw/1')
    expect(cardAt(home, 3)).toBe('cw/3')
    expect(cardAt(home, -1)).toBe('cw/3')
    expect(cardAt(home, 4)).toBeUndefined()
    expect(cardAt(home, 0)).toBeUndefined()
    expect(cardAt(home, -2)).toBeUndefined()
    // Nothing focused among the cards: the first row shown.
    expect(cardAt(home.map((c) => ({ ...c, focused: false })), 2)).toBe('cw/2')
    expect(cardAt([], 1)).toBeUndefined()
  })

  it('finds a title as heard, without case, accents or punctuation, the focused row first', () => {
    expect(spoken('Amélie’s Garden!')).toBe('amelie s garden')
    expect(cardTitled(home, 'night ferry')).toBe('added/2')
    expect(cardTitled(home, 'Amelie’s Garden')).toBe('added/1')
    expect(cardTitled(home, 'dead reckoning')).toBe('cw/2')
    expect(cardTitled(home, 'long field')).toBe('cw/3')
    expect(cardTitled(home, 'no such title')).toBeUndefined()
    expect(cardTitled(home, 'a')).toBeUndefined()
    const twice = [card('a/1', 'Night Ferry', 0), card('b/1', 'Night Ferry', 1, true)]
    expect(cardTitled(twice, 'Night Ferry')).toBe('b/1')
  })

  it('sends the transport to the file player only while it shows', () => {
    const asked: string[] = []
    const player: PlayerVoice = {
      play: () => { asked.push('play'); return true }, pause: () => true, fastForward: () => true, rewind: () => true,
      skip: (s) => { asked.push(`skip ${s}`); return true }, seekTo: () => true, restart: () => true, next: () => false, previous: () => true, subtitles: () => true,
    }
    const voice = appVoice({} as Input)
    const stop = registerPlayerVoice(() => player)
    setVoiceRoute({ name: 'home' })
    expect(voice.play()).toBe(false)
    setVoiceRoute({ name: 'player', play: { kind: 'file', fileId: 1 } })
    expect(voice.state()).toBe('player')
    expect(voice.play()).toBe(true)
    expect(voice.skip(-10)).toBe(true)
    expect(voice.next()).toBe(false)
    stop()
    expect(voice.play()).toBe(false)
    expect(asked).toEqual(['play', 'skip -10'])
  })

  it('keeps a newer player’s commands when an older one stops', () => {
    const one = { play: () => true } as unknown as PlayerVoice
    const two = { play: () => false } as unknown as PlayerVoice
    const stopOne = registerPlayerVoice(() => one)
    const stopTwo = registerPlayerVoice(() => two)
    stopOne()
    setVoiceRoute({ name: 'player', play: { kind: 'file', fileId: 1 } })
    expect(appVoice({} as Input).play()).toBe(false)
    stopTwo()
  })
})
