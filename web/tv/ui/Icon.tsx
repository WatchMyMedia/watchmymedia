import { ICONS, type IconName, type IconPart } from '../../src/lib/icons'

export type { IconName } from '../../src/lib/icons'

/**
 * One of the pictures the web app, this app and the Cast receiver share
 * (`src/lib/icons.ts`), named for its idea, in the text colour. Each
 * screen's styles size it; Recording's dot is always red. It is hidden from screen readers: the control or
 * the words beside it carry the name.
 */
export function Icon({ name, size, className }: { name: IconName; size?: string; className?: string }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"
    aria-hidden="true" className={name === 'record' ? `tv-icon--record ${className ?? ''}` : className} style={size ? { width: size, height: size } : undefined}>
    {(ICONS[name] as readonly IconPart[]).map((p, i) => 'text' in p
      ? <text key={i} x={p.x} y={p.y} textAnchor="middle" fontSize="7.6" fontWeight="700" fill="currentColor" stroke="none" fontFamily="inherit">{p.text}</text>
      : <path key={i} d={p.d} fill={p.fill ? 'currentColor' : undefined} stroke={p.line === false ? 'none' : undefined} strokeWidth={p.width}/>)}
  </svg>
}

/**
 * A picture alone's name, drawn beside it while it has focus, or while LG's
 * pointer is on it (`.tv-tip` in kit.css). Screen readers read the control's
 * own name, so this is hidden from them.
 */
export function Tip({ children, place = 'above' }: { children: string; place?: 'above' | 'above-start' | 'below' | 'before' }) {
  return <span className={`tv-tip tv-tip--${place}`} aria-hidden="true">{children}</span>
}

/** The reel, the app's mark: burgundy holes in a white disc. */
export function Reel() {
  return <svg viewBox="0 0 512 512" aria-hidden="true">
    <circle cx="256" cy="256" r="244" fill="var(--text)"/><circle cx="256" cy="256" r="233" fill="none" stroke="var(--brand)" strokeWidth="22"/>
    <circle cx="256" cy="120" r="64" fill="var(--brand)"/><circle cx="385.34" cy="213.97" r="64" fill="var(--brand)"/><circle cx="335.94" cy="366.03" r="64" fill="var(--brand)"/>
    <circle cx="176.06" cy="366.03" r="64" fill="var(--brand)"/><circle cx="126.66" cy="213.97" r="64" fill="var(--brand)"/>
  </svg>
}

/** The mark from the boards: the reel, with the name. */
export function Brand() {
  return <div className="tv-brand">
    <Reel/>
    <span>WatchMy<span>Media</span></span>
  </div>
}

