import { useEffectEvent, useLayoutEffect, type ReactNode, type Ref } from 'react'
import { createPortal } from 'react-dom'
import { LayerContext, useBack, useFocus, useKeys } from '../app/hooks'
import { Button, type ButtonProps } from './Button'
import { Icon, type IconName } from './Icon'
import { ReadArea } from './ReadArea'

/**
 * Holds focus inside a modal while it is open (data-scope="modal") and puts
 * it back on what the screen had when it closes, or where `returnFocus`
 * puts it (the rail's button that opened a panel). Its keys come first.
 */
function useModalFocus(returnFocus?: () => boolean) {
  const focus = useFocus()
  const elsewhere = useEffectEvent(() => returnFocus?.() === true)
  useLayoutEffect(() => {
    focus.restore([], 'modal')
    return () => queueMicrotask(() => { if (!focus.scope('modal') && !elsewhere()) focus.focusContent() })
  }, [focus])
}

function Modal({ children, onClose, className, returnFocus, hostRef }: {
  children: ReactNode
  onClose(): void
  className: string
  /** The outermost element it draws, for a screen that slides it in and out. */
  hostRef?: Ref<HTMLDivElement>
  /** Where focus goes when this closes, when that isn't the screen: return true once it is there. */
  returnFocus?: () => boolean
}) {
  useModalFocus(returnFocus)
  useBack(() => { onClose(); return true }, true, 'modal')
  return createPortal(<LayerContext.Provider value="modal">
    <div ref={hostRef} className={`tv-scrim ${className}`} data-scope="modal">{children}</div>
  </LayerContext.Provider>, document.getElementById('root') ?? document.body)
}

export type DialogAction = Omit<ButtonProps, 'autoFocus'> & {
  label: string
  safe?: boolean
  /** Focus starts here though Return chooses another: a question about what the last press asked for, which loses nothing. */
  start?: boolean
}

/**
 * A centred confirmation: a title, a few lines, and its buttons. Focus
 * starts on the safe one (Stay, Keep, Cancel), which Return also chooses,
 * or on the one marked `start`.
 * Lines that run past the screen scroll between the title and the
 * buttons (`ReadArea`); `foot` is under the buttons.
 */
export function Dialog({ icon, title, children, actions, onCancel, narrow, foot }: { icon?: IconName; title: string; children?: ReactNode; actions: DialogAction[]; onCancel(): void; narrow?: boolean; foot?: ReactNode }) {
  return <Modal onClose={onCancel} className="tv-dialog-host">
    <section role="alertdialog" aria-modal="true" aria-label={title} className={`tv-dialog${narrow ? ' tv-dialog--narrow' : ''}`}>
      {icon && <Icon name={icon} className="tv-problem__icon"/>}
      <h2 className="tv-dialog__title">{title}</h2>
      {children && <ReadArea id="dialog/read" label={title} className="tv-dialog__read" viewClass="tv-dialog__body">{children}</ReadArea>}
      <div className="tv-dialog__actions">
        {actions.map(({ label, safe, start, ...a }) => <Button key={a.id} {...a} autoFocus={start || safe}>{label}</Button>)}
      </div>
      {foot}
    </section>
  </Modal>
}

/**
 * The panel a choice opens over a screen (More, Audio and subtitles,
 * Quality, a setting's choices): from the right, 760px wide (960 for File
 * details), or from the left (Servers). Its title, a line under it, the
 * rows, and what is at its foot. Return closes it; focus goes back to what
 * opened it. `className` sizes a screen's own kind of panel. The title,
 * `above` and `foot` stay where they are; the body between them scrolls
 * when it runs past the panel (`ReadArea`), so actions in `foot` stay in
 * view under long words.
 */
export function SidePanel({ title, sub, above, children, foot, onClose, className, side = 'right', wide, bodyKey, busy, hostRef, hostClass = '' }: {
  title: string
  /** The line under the title (the movie's name, "Kept for this TV"). */
  sub?: ReactNode
  /** Above the body, outside its scroll (File details' versions). */
  above?: ReactNode
  children: ReactNode
  /** Under the rows: a note, the panel's actions, or its key hint. */
  foot?: ReactNode
  onClose(): void
  className?: string
  side?: 'right' | 'left'
  wide?: boolean
  /** Scrolls the body back to its top when this changes (another answer in the same panel). */
  bodyKey?: string | number
  /** The body is waiting for what it will hold. */
  busy?: boolean
  /** The element round the panel, which dims the screen: for the player, which slides its panels and dims the picture itself. */
  hostRef?: Ref<HTMLDivElement>
  hostClass?: string
}) {
  return <Modal onClose={onClose} className={hostClass} hostRef={hostRef}>
    <aside role="dialog" aria-modal="true" aria-label={title} className={`tv-panel${side === 'left' ? ' tv-panel--left' : ''}${wide ? ' tv-panel--wide' : ''}${className ? ` ${className}` : ''}`}>
      <h2 className="tv-panel__title">{title}</h2>
      {sub && <p className="tv-panel__sub">{sub}</p>}
      {above}
      <ReadArea id="panel/read" label={title} className="tv-panel__read" viewClass="tv-panel__body" resetKey={bodyKey} busy={busy}>{children}</ReadArea>
      {foot && <div className="tv-panel__foot">{foot}</div>}
    </aside>
  </Modal>
}

/**
 * One row in a SidePanel: its label, a line under it, and how it is marked.
 * A choice among several shows a radio, one that opens more shows a chevron
 * (`next`), a plain action shows nothing. Chosen is the gold dot, never a ring.
 */
export function Option({ id, label, detail, checked, onPress, autoFocus, next, end, mark = 'radio', disabled }: {
  id: string
  label: string
  detail?: string
  /** A choice: whether it is the chosen one. Leave out for an action. */
  checked?: boolean
  onPress(): void
  autoFocus?: boolean
  /** Opens the next panel in place: a chevron at the end. */
  next?: boolean
  /** Words at the end of the row ("English"). */
  end?: ReactNode
  /** How a choice is marked: a radio (the default) or a tick when chosen. */
  mark?: 'radio' | 'tick'
  disabled?: boolean
}) {
  const choice = checked !== undefined
  return <button type="button" role={choice ? 'menuitemradio' : 'menuitem'} aria-checked={choice ? checked : undefined} data-focus={id} data-autofocus={autoFocus || checked || undefined}
    aria-disabled={disabled || undefined} className="tv-option" onClick={disabled ? undefined : onPress}>
    {choice && mark === 'radio' && <span className={`tv-radio${checked ? ' tv-radio--on' : ''}`} aria-hidden="true"/>}
    <span className="tv-option__text"><span className="tv-option__label">{label}</span>{detail && <span className="tv-option__detail">{detail}</span>}</span>
    {(end || next) && <span className="tv-option__end">{end}{next && <Icon name="chev"/>}</span>}
    {choice && mark === 'tick' && checked && <span className="tv-option__check"><Icon name="check"/></span>}
  </button>
}

/** The line between groups of rows in a panel. */
export function PanelLine() { return <div className="tv-panel__line" aria-hidden="true"/> }

/**
 * A notice over the screen that takes no focus (a Live TV reminder, being
 * offline). Its keys come before the screen's: Return dismisses it, Hold OK
 * does its action, and every other key goes on to the screen.
 */
export function Banner({ icon = 'bell', title, children, hints, onDismiss, onHoldOk }: { icon?: IconName; title: string; children?: ReactNode; hints?: ReactNode; onDismiss?(): void; onHoldOk?(): void }) {
  useKeys((i) => {
    if (i.action === 'back' && onDismiss) { onDismiss(); return true }
    if (i.action === 'hold' && onHoldOk) { onHoldOk(); return true }
    return false
  }, true, 'overlay')
  return <div className="tv-banner" role="status">
    <span className="tv-banner__icon"><Icon name={icon}/></span>
    <span className="tv-banner__text">
      <span className="tv-banner__title">{title}</span>
      {children && <span className="tv-banner__body">{children}</span>}
      {hints && <span className="tv-banner__hints">{hints}</span>}
    </span>
  </div>
}

/**
 * A modal over the whole screen, as the request dialog is:
 * it draws its own page, takes every key while open, and Return
 * closes it, putting focus back on what opened it.
 */
export function Sheet({ label, children, onClose }: { label: string; children: ReactNode; onClose(): void }) {
  return <Modal onClose={onClose} className="tv-sheet">
    <section role="dialog" aria-modal="true" aria-label={label} className="tv-sheet__page">{children}</section>
  </Modal>
}

/** The frame Dialog and SidePanel share (focus held inside, Return closes), for a feature's own modal such as a Hold OK menu. */
export { Modal }
