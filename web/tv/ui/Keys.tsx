import { platform } from '../platform/current'
import { Icon, type IconName } from './Icon'

/**
 * The remote's keys as hints draw them: a key cap holding the key's picture
 * (the arrows, the Back key as the remote prints it, Play/Pause) or the word
 * OK, then what it does. A screen reader hears the key's name.
 */
export type RemoteKey = 'ok' | 'hold-ok' | 'back' | 'play-pause' | 'up' | 'down' | 'left' | 'right' | 'up-down' | 'left-right' | 'left-up-down'

const PICTURES: Record<Exclude<RemoteKey, 'ok' | 'hold-ok' | 'back'>, IconName[]> = {
  'play-pause': ['key-playpause'],
  up: ['tri-up'],
  down: ['tri-down'],
  left: ['tri-left'],
  right: ['tri-right'],
  'up-down': ['tri-up', 'tri-down'],
  'left-right': ['tri-left', 'tri-right'],
  'left-up-down': ['tri-left', 'tri-up', 'tri-down'],
}

/** A key's name, as a screen reader says its cap. */
function keyName(k: RemoteKey): string {
  switch (k) {
    case 'ok': return 'OK'
    case 'hold-ok': return 'Hold OK'
    case 'back': return platform.words.back
    case 'play-pause': return 'Play/Pause'
    case 'up': return 'Up'
    case 'down': return 'Down'
    case 'left': return 'Left'
    case 'right': return 'Right'
    case 'up-down': return 'Up and Down'
    case 'left-right': return 'Left and Right'
    case 'left-up-down': return 'Left, Up and Down'
  }
}

/** One key cap. */
export function Key({ k }: { k: RemoteKey }) {
  if (k === 'ok' || k === 'hold-ok') return <span className="tv-kbd">{keyName(k)}</span>
  const pictures = k === 'back' ? [platform.backKey] : PICTURES[k]
  return <span className={`tv-kbd tv-kbd--icon${pictures.length > 1 ? ' tv-kbd--pair' : ''}`} role="img" aria-label={keyName(k)}>
    {pictures.map((p) => <Icon key={p} name={p}/>)}
  </span>
}

/** A hint: its keys, then what they do. */
export function Hint({ keys, children }: { keys: RemoteKey | readonly RemoteKey[]; children: string }) {
  return <span className="tv-hint">{(typeof keys === 'string' ? [keys] : keys).map((k) => <Key key={k} k={k}/>)}<span>{children}</span></span>
}
