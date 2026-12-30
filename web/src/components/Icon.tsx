import { useEffect, useRef, type ButtonHTMLAttributes, type Ref } from 'react'
import { ICONS, type IconName, type IconPart } from '../lib/icons'
import { menuShift } from '../lib/menuShift'

export type { IconName } from '../lib/icons'

/**
 * One of the shared pictures (`lib/icons.ts`), in the text colour. It is
 * hidden from screen readers: the button, link or words it sits in carry the
 * name. Pass `label` only for a picture that is a mark on its own, such as the
 * watched tick on a poster.
 */
export function Icon({ name, size = 18, className, label, strokeWidth = 2 }: { name: IconName; size?: number; className?: string; label?: string; strokeWidth?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    >
      {(ICONS[name] as readonly IconPart[]).map((p, i) =>
        'text' in p ? (
          <text key={i} x={p.x} y={p.y} textAnchor="middle" fontSize="7.6" fontWeight="700" fill="currentColor" stroke="none" fontFamily="inherit">
            {p.text}
          </text>
        ) : (
          <path key={i} d={p.d} fill={p.fill ? 'currentColor' : undefined} stroke={p.line === false ? 'none' : undefined} strokeWidth={p.width} />
        ),
      )}
    </svg>
  )
}

/** The chevron after a link's words that opens a page: See all, Guide, Full history. */
export function PageChevron({ size = 14 }: { size?: number }) {
  return <Icon name="chev" size={size} strokeWidth={2.4} className="ml-1 inline-block shrink-0 align-[-0.18em]" />
}

/** The tick before words that say something is done: Saved, Copied, Added. */
export function DoneTick({ size = 15 }: { size?: number }) {
  return <Icon name="check" size={size} strokeWidth={2.6} className="mr-1.5 inline-block shrink-0 align-[-0.18em]" />
}

/**
 * The mark after a link that opens another site or a new tab, and the words
 * a screen reader says for it in its place.
 */
export function OpensElsewhere({ where = 'in a new tab' }: { where?: string }) {
  return (
    <>
      <Icon name="external" size={14} strokeWidth={2.4} className="ml-1 inline-block shrink-0 align-[-0.15em]" />
      <span className="sr-only"> (opens {where})</span>
    </>
  )
}

/** Where a picture-only control shows its name: under it by default, above it on a bar at the foot of the screen. */
export type TipPlace = 'below' | 'above' | 'below-start' | 'below-end' | 'above-start' | 'above-end'

/**
 * A picture-only control's name, drawn beside it on hover and on keyboard
 * focus (`.tip` in `index.css`). Screen readers read the control's own
 * `aria-label`, so this is hidden from them. Its parent needs the `tip-host`
 * class; `IconButton` adds both. A control whose words hide at phone width
 * shows it there only (`className="sm:hidden"`). One that would run off
 * either side of the window is moved back inside it, as a menu is, or it
 * would be cut off, or widen the page while it shows.
 */
export function Tip({ children, place = 'below', className = '' }: { children: string; place?: TipPlace; className?: string }) {
  const tip = useRef<HTMLSpanElement>(null)

  useEffect(() => {
    const el = tip.current
    const host = el?.parentElement
    if (!el || !host) return
    // Measured whether or not it shows yet: focus given back by a menu that is
    // closing comes before the button says it is closed. Nothing is painted in between.
    const fit = () => {
      el.style.removeProperty('--tip-shift')
      el.style.display = 'block'
      const shift = menuShift(el.getBoundingClientRect(), document.documentElement.clientWidth)
      el.style.display = ''
      if (shift) el.style.setProperty('--tip-shift', `${shift}px`)
    }
    host.addEventListener('pointerenter', fit)
    host.addEventListener('focus', fit)
    return () => {
      host.removeEventListener('pointerenter', fit)
      host.removeEventListener('focus', fit)
    }
  }, [])

  return (
    <span ref={tip} aria-hidden="true" className={`tip tip-${place} ${className}`}>
      {children}
    </span>
  )
}

type ButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'aria-label' | 'title'>

/**
 * A button that is a picture alone. It can't be drawn without `label`, its
 * name: screen readers read it, and it shows beside the button on hover and
 * keyboard focus. The picture is `icon` from the shared set, or `children`
 * for the few drawn elsewhere (Cast, AirPlay, the account's letter).
 */
export function IconButton({
  label,
  icon,
  children,
  tip = 'below',
  className = 'ib',
  size,
  ref,
  type = 'button',
  ...rest
}: ButtonProps & {
  label: string
  icon?: IconName
  tip?: TipPlace
  /** The picture's size, with `icon`. */
  size?: number
  ref?: Ref<HTMLButtonElement>
}) {
  return (
    <button ref={ref} type={type} aria-label={label} className={`tip-host ${className}`} {...rest}>
      {icon ? <Icon name={icon} size={size} /> : children}
      <Tip place={tip}>{label}</Tip>
    </button>
  )
}
