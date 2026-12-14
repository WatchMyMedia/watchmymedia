import type { VoiceCommands, VoiceState } from '../platform'

// Bixby, through Samsung's Voice Interaction API (webapis.voiceinteraction,
// the public voicecontrol privilege in config.xml, Tizen 6.0 and later;
// the content context and title selection from 6.5). The TV asks the app
// what it shows before each utterance, then calls the callback the
// utterance names. A callback that answers false, or none at all, leaves
// the TV to do its own: for play, pause, fast forward and rewind it sends
// the remote's key, which the app's keys then take.

/** The states Samsung's onupdatestate takes, by the app's own. */
const STATES: Readonly<Record<VoiceState, string>> = {
  home: 'Home',
  list: 'List',
  player: 'Player',
  search: 'Search',
  settings: 'Setting',
  unknown: 'Unknown',
}

type ContextItem = unknown

/** The parts of Samsung's VoiceInteractionManager the app uses. */
export type VoiceInteraction = {
  setCallback(callbacks: VoiceCallbacks): void
  listen(): void
  buildVoiceInteractionContentContextItem?(positionX: number, positionY: number, title: string, aliasArr: string[], bFocused: boolean): ContextItem
  buildVoiceInteractionContentContextResponse?(items: ContextItem[]): string
}

export type VoiceWindow = { webapis?: { voiceinteraction?: VoiceInteraction } }

/** The callbacks the app answers. Every other utterance stays the TV's. */
export type VoiceCallbacks = {
  onupdatestate(): string
  onplay(): boolean
  onpause(): boolean
  onfastforward(): boolean
  onrewind(): boolean
  onskipforward(offsetSeconds: number): boolean
  onskipbackward(offsetSeconds: number): boolean
  onsetplayposition(position: number): boolean
  onrestart(): boolean
  onchangenexttrack(): boolean
  onchangeprevioustrack(): boolean
  onchangesubtitlemode(mode: string): boolean
  onselection(voiceSelection: number): boolean
  ontitleselection(title: string): boolean
  onrequestcontentcontext(): string
}

const seconds = (n: unknown): number | undefined => typeof n === 'number' && Number.isFinite(n) && n >= 0 ? n : undefined

/** Whatever a command does, a throw is a false: the TV does its own. */
function guard<A extends unknown[]>(fn: (...args: A) => boolean): (...args: A) => boolean {
  return (...args) => { try { return fn(...args) === true } catch { return false } }
}

/** Samsung's callbacks, each answered by the app's command. */
export function voiceCallbacks(commands: VoiceCommands, vi: VoiceInteraction): VoiceCallbacks {
  return {
    onupdatestate() {
      try { return STATES[commands.state()] ?? STATES.unknown } catch { return STATES.unknown }
    },
    onplay: guard(() => commands.play()),
    onpause: guard(() => commands.pause()),
    onfastforward: guard(() => commands.fastForward()),
    onrewind: guard(() => commands.rewind()),
    onskipforward: guard((offset: number) => { const s = seconds(offset); return s !== undefined && commands.skip(s) }),
    onskipbackward: guard((offset: number) => { const s = seconds(offset); return s !== undefined && commands.skip(-s) }),
    onsetplayposition: guard((position: number) => { const s = seconds(position); return s !== undefined && commands.seekTo(s) }),
    onrestart: guard(() => commands.restart()),
    onchangenexttrack: guard(() => commands.next()),
    onchangeprevioustrack: guard(() => commands.previous()),
    onchangesubtitlemode: guard((mode: string) => mode === 'MEDIA_FUNCTION_ON' ? commands.subtitles(true) : mode === 'MEDIA_FUNCTION_OFF' ? commands.subtitles(false) : false),
    onselection: guard((n: number) => Number.isInteger(n) && n >= -1 && commands.select(n)),
    ontitleselection: guard((title: string) => typeof title === 'string' && !!title.trim() && commands.selectTitle(title)),
    onrequestcontentcontext() {
      const build = vi.buildVoiceInteractionContentContextItem
      const respond = vi.buildVoiceInteractionContentContextResponse
      if (!build || !respond) return ''
      try {
        const items = commands.cards().map((c) => build.call(vi, c.x, c.y, c.title, [], c.focused))
        return respond.call(vi, items)
      } catch {
        try { return respond.call(vi, []) } catch { return '' }
      }
    },
  }
}

/**
 * Starts answering Bixby. A TV without the API, or one that refuses it
 * (no privilege, an older Tizen), keeps its own voice handling: nothing
 * changes and nothing is logged.
 */
export function listenForVoice(commands: VoiceCommands, w: VoiceWindow = window as unknown as VoiceWindow): boolean {
  const vi = w.webapis?.voiceinteraction
  if (!vi) return false
  try {
    vi.setCallback(voiceCallbacks(commands, vi))
    vi.listen()
    return true
  } catch {
    return false
  }
}
