import type { ReactNode } from 'react'
import { Icon, Tip, type IconName } from '../../ui/Icon'
import { showNote } from '../../ui/notes'
import './controls.css'

/**
 * A control over the video, in both players: its picture and two lines, its
 * name and what it is set to, straight on the shade with no box. On a TV
 * nothing is pressed before focus is on it, so at rest a control only has to
 * be read; the ring (ring.ts) says which has focus. `main` is the answer that
 * comes and goes (Skip, Play now, a prompt's first) and Pause, where focus
 * starts: burgundy at rest too, so they are seen without focus. One that
 * can't be used is dimmed and still takes focus, so OK can say why.
 */
export function Control({ id, icon, name, value, label, tip, look, main, end, open, onPress, disabled, why, autoFocus, children }: {
  /** The data-focus id: stable, unique on the screen. */
  id: string
  icon?: IconName
  name?: string
  /** What it is set to, or what it will do ("Automatic", "Season 3"). */
  value?: string
  /** Its name for a screen reader, where only the picture is drawn. */
  label?: string
  /** Shows `label` above it while it has focus. */
  tip?: boolean
  /** A picture alone; Pause's larger disc; one short line (the questions). */
  look?: 'coin' | 'disc' | 'line'
  main?: boolean
  /** The picture after the words: what goes forward. */
  end?: boolean
  /** Its menu or panel is open: a gold tint, as the ring is only ever focus. */
  open?: boolean
  onPress(): void
  disabled?: boolean
  why?: string
  autoFocus?: boolean
  /** Under the words (Skip's wash). */
  children?: ReactNode
}) {
  const press = disabled ? () => { if (why) showNote(why, 'info') } : onPress
  return <button type="button" data-focus={id} data-autofocus={autoFocus || undefined} aria-disabled={disabled || undefined} aria-label={label}
    aria-expanded={open === undefined ? undefined : open}
    className={`pc${look ? ` pc--${look}` : ''}${main ? ' pc--main' : ''}${end ? ' pc--end' : ''}${open ? ' pc--open' : ''}`} onClick={press}>
    {children}
    {icon && <Icon name={icon}/>}
    {name && <span className="pc__text"><span className="pc__name">{name}</span>{value && <> <span className="pc__value">{value}</span></>}</span>}
    {tip && label && <Tip place="above-start">{label}</Tip>}
  </button>
}

/** Where the ring is drawn for the controls beside this: under their words, last among them. */
export function RingSpot() {
  return <span className="pc-spot" aria-hidden="true"/>
}

/** Back for the remote's pointer (LG), before the title. The arrows never stop on it: the remote's own Back works as ever. */
export function PointerBack({ onPress }: { onPress(): void }) {
  return <button type="button" className="pc pc--coin pc--back tv-pointer-only" aria-label="Back" tabIndex={-1} onClick={onPress}><Icon name="arrow-left"/><Tip place="below">Back</Tip></button>
}
