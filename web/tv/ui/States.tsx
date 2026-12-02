import { useEffect, useRef, type CSSProperties, type ReactNode } from 'react'
import { useFocus } from '../app/hooks'
import { Button, type ButtonProps } from './Button'
import { Icon, type IconName } from './Icon'
import { CARDS_IN_VIEW } from './tones'
import type { CardVariant } from './Card'

/** A grey block that pulses while something loads. */
export function Skeleton({ width, height, radius }: { width: string; height: string; radius?: string }) {
  return <span className="tv-skel" aria-hidden="true" style={{ width, height, borderRadius: radius }}/>
}

/** A line of text while it loads. */
export function SkeletonText({ width = '12rem' }: { width?: string }) {
  return <span className="tv-skel tv-skel--text" aria-hidden="true" style={{ width }}/>
}

/** A row of cards while it loads, the size of the real one. */
export function SkeletonRow({ variant, title = true, count = CARDS_IN_VIEW[variant] }: { variant: CardVariant; title?: boolean; count?: number }) {
  const poster = variant === 'poster'
  const w = poster ? 'var(--poster-w)' : 'var(--wide-w)'
  const h = poster ? 'var(--poster-h)' : 'var(--wide-h)'
  return <div className="tv-row" aria-hidden="true">
    {title && <div className="tv-row__head"><SkeletonText width="16rem"/></div>}
    <div className="tv-row__viewport"><div className="tv-row__track" style={{ '--cell-w': w } as CSSProperties}>
      {Array.from({ length: count }, (_, i) => <span key={i} style={{ display: 'flex', flexDirection: 'column', gap: '.75rem' }}>
        <Skeleton width={w} height={h}/><SkeletonText width="70%"/>
      </span>)}
    </div></div>
  </div>
}

export type ProblemAction = Omit<ButtonProps, 'autoFocus' | 'children'> & { label: string }

/** Try again carries the refresh arrows and Choose another server the server, wherever a problem offers them. */
function actionIcon(label: string): IconName | undefined {
  if (label.startsWith('Try again')) return 'refresh'
  if (label === 'Choose another server') return 'server'
  return undefined
}

/**
 * A screen that can't go on: its picture, a title, why, what to do, and the
 * first action focused. Technical detail (an address, what the TV heard back)
 * goes behind a Details action, with `foot` saying what it holds.
 */
export function ProblemScreen({ icon, title, children, actions, extra, foot }: { icon?: IconName; title: string; children?: ReactNode; actions: ProblemAction[]; extra?: ReactNode; foot?: ReactNode }) {
  const ref = useRef<HTMLElement>(null)
  const focus = useFocus()
  // Drawn in place of a page that had focus (a title that went while it was open): its first action takes it. A
  // screen arriving gets its focus from the shell, which runs first, so this finds focus taken and leaves it.
  useEffect(() => {
    const active = document.activeElement
    if (!active || active === document.body) focus.focusFirst(ref.current)
  }, [focus])
  return <section ref={ref} className="tv-problem" role="alert" aria-label={title}>
    {icon && <Icon name={icon} className="tv-problem__icon"/>}
    <h1 className="tv-problem__title">{title}</h1>
    {children && <div className="tv-problem__body">{children}</div>}
    {extra}
    <div className="tv-actions">
      {actions.map(({ label, ...a }, i) => <Button key={a.id} {...a} icon={a.icon ?? actionIcon(label)} variant={a.variant ?? (i === 0 ? 'primary' : 'ghost')} autoFocus={i === 0}>{label}</Button>)}
    </div>
    {foot && <p className="tv-problem__foot">{foot}</p>}
  </section>
}
