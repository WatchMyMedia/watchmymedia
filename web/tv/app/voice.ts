import type { VoiceCard, VoiceCommands, VoiceState } from '../platform/platform'
import type { Input } from './input'
import type { Route } from './routes'

// The app's side of a TV's voice commands (Samsung's Bixby, through the
// platform's listenForVoice): what the app shows, the player's transport
// and subtitles through the file player's own actions, and the cards on
// screen, chosen by place or title and pressed as OK presses them. A
// command the app can't take answers false, so the TV does its own.

/** What a voice assistant is told the app shows, by the screen on top; the start screens are none of its states. */
export function voiceStateOf(route: Route | undefined): VoiceState {
  switch (route?.name) {
    case undefined: return 'unknown'
    case 'home': return 'home'
    case 'search': return 'search'
    case 'settings': return 'settings'
    case 'player': return 'player'
    default: return 'list'
  }
}

/** The commands the file player answers while it shows. */
export type PlayerVoice = Pick<VoiceCommands, 'play' | 'pause' | 'fastForward' | 'rewind' | 'skip' | 'seekTo' | 'restart' | 'next' | 'previous' | 'subtitles'>

let route: Route | undefined
let player: (() => PlayerVoice) | undefined

/** The screen on top of the signed-in app, or undefined while the start screens show. */
export function setVoiceRoute(top: Route | undefined) { route = top }

/** The file player answers transport and subtitles while it shows: `get` gives its commands as they are now. Returns the function that stops it. */
export function registerPlayerVoice(get: () => PlayerVoice): () => void {
  player = get
  return () => { if (player === get) player = undefined }
}

/** A card on screen, as the commands see it: what it is, its title, the row or grid it is in (in order on screen) and whether it has focus. */
export type ShownCard<E> = { el: E; title: string; group: number; focused: boolean }

/** The cards for the assistant's content context: each one's column in its row and the row's place. */
export function voiceCards<E>(shown: readonly ShownCard<E>[]): VoiceCard[] {
  const columns: number[] = []
  return shown.map((c) => {
    const x = columns[c.group] ?? 0
    columns[c.group] = x + 1
    return { title: c.title, x, y: c.group, focused: c.focused }
  })
}

/**
 * The card at a place the assistant names, in the row or grid that has
 * focus (else the first shown): 1 the first card showing, -1 the last.
 * 0, the focused one, is whatever has focus, chosen by the caller.
 */
export function cardAt<E>(shown: readonly ShownCard<E>[], position: number): E | undefined {
  if (!Number.isInteger(position) || position === 0 || position < -1) return undefined
  const group = shown.find((c) => c.focused)?.group ?? shown[0]?.group
  const cards = shown.filter((c) => c.group === group)
  return (position === -1 ? cards[cards.length - 1] : cards[position - 1])?.el
}

/** Words compared without case, accents or punctuation: "Amélie!" is "amelie". */
export function spoken(words: string): string {
  return words.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()
}

/**
 * The card whose title the assistant heard: the same title, else one that
 * starts with it, else one that holds it, a card in the focused row first
 * at each step.
 */
export function cardTitled<E>(shown: readonly ShownCard<E>[], title: string): E | undefined {
  const heard = spoken(title)
  if (!heard) return undefined
  const focusedGroup = shown.find((c) => c.focused)?.group
  const ordered = [...shown.filter((c) => c.group === focusedGroup), ...shown.filter((c) => c.group !== focusedGroup)]
  const tests: ((t: string) => boolean)[] = [(t) => t === heard, (t) => t.startsWith(`${heard} `), (t) => heard.length >= 3 && t.includes(heard)]
  for (const test of tests) {
    const found = ordered.find((c) => test(spoken(c.title)))
    if (found) return found.el
  }
  return undefined
}

/** A card's title as drawn: the card's or a person's name line, else the first part of what a screen reader reads. */
function titleOf(el: HTMLElement): string {
  const own = el.querySelector('.tv-card__title, .tv-person__name')?.textContent?.trim()
  return own || el.getAttribute('aria-label')?.split(',')[0]?.trim() || el.textContent?.trim() || ''
}

function shownCards(input: Input): ShownCard<HTMLElement>[] {
  const groups: Element[] = []
  const active = document.activeElement
  return input.focus.cardsShown().map((el) => {
    const g = el.closest('[data-group]') ?? el.parentElement ?? el
    let group = groups.indexOf(g)
    if (group < 0) group = groups.push(g) - 1
    return { el, title: titleOf(el), group, focused: el === active }
  }).filter((c) => c.title)
}

/** Focuses an element and presses it as the remote's OK does. */
function press(input: Input, el: HTMLElement): boolean {
  input.focus.focus(el)
  return input.dispatch({ action: 'ok', repeat: false })
}

/** The app's answers to voice commands, for the platform's listenForVoice. */
export function appVoice(input: Input): VoiceCommands {
  const playing = <K extends keyof PlayerVoice>(name: K, ...args: Parameters<PlayerVoice[K]>): boolean => {
    const commands = player?.()
    if (!commands || voiceStateOf(route) !== 'player') return false
    return (commands[name] as (...a: Parameters<PlayerVoice[K]>) => boolean)(...args)
  }
  return {
    state: () => voiceStateOf(route),
    play: () => playing('play'),
    pause: () => playing('pause'),
    fastForward: () => playing('fastForward'),
    rewind: () => playing('rewind'),
    skip: (seconds) => playing('skip', seconds),
    seekTo: (seconds) => playing('seekTo', seconds),
    restart: () => playing('restart'),
    next: () => playing('next'),
    previous: () => playing('previous'),
    subtitles: (on) => playing('subtitles', on),
    cards: () => voiceCards(shownCards(input)),
    select(position) {
      if (position === 0) {
        const active = document.activeElement
        return active instanceof HTMLElement && active !== document.body && active.matches('[data-focus]') && press(input, active)
      }
      const el = cardAt(shownCards(input), position)
      return !!el && press(input, el)
    },
    selectTitle(title) {
      const el = cardTitled(shownCards(input), title)
      return !!el && press(input, el)
    },
  }
}
