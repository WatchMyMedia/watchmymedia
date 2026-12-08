import { useRef, useState, type CSSProperties } from 'react'
import { useHold } from '../app/hooks'
import { Icon, Tip } from './Icon'
import { placeholderTone } from './tones'
import { platform } from '../platform/current'
import { countClass } from './cardCount'

export type CardVariant = 'poster' | 'wide' | 'episode' | 'continue' | 'live'

/** Words on a card's picture: New in gold, Live in red, or the row a card is from (More to watch), with a red dot for Live TV's. */
export type CardBadge = { label: string; tone?: 'gold' | 'live'; dot?: boolean }

export type CardProps = {
  /** The data-focus id: stable across redraws (a row uses `<row>/<item>`). */
  id: string
  variant: CardVariant
  title: string
  subtitle?: string
  /** The server the title is on, when that isn't the one the app is on (Search): a line under the title. */
  server?: string
  /** A full address from useMediaUrls().imageUrl (w342 for posters, w780 for wide cards). */
  image?: string
  /**
   * `poster`: the image is a poster on a wide card (a title with no
   * backdrop), drawn at the left at full height over a darkened, blurred
   * copy of itself, never cropped to the card.
   */
  fit?: 'poster'

  /** How far through, 0–1: the gold bar along the bottom. */
  progress?: number
  /**
   * A show's episodes left: a round gold count at the top right, a pill for
   * wider numbers, shown as it is (142, never 99+). Hidden from screen
   * readers: the card's label says it. Beside the pointer's More, it moves
   * to More's left.
   */
  count?: number
  badges?: CardBadge[]
  /** Watched all the way: a white tick in the corner. */
  done?: boolean
  /** The chosen one of a row (the episode on top of a show's page): a gold bar above it, never a ring. */
  selected?: boolean
  /** A live channel's card: its number (a chip on the picture), name, and what is on (the title under it). */
  live?: { number: string; name: string; now?: string }
  /** Names the whole target for screen readers ("Harbor Lights, season 3 episode 7"). */
  label?: string
  onPress?: () => void
  onHold?: () => void
}

/** A picture that falls back to the card's placeholder when it doesn't load. */
function Picture({ src }: { src: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return null
  return <img className="tv-card__img" src={src} alt="" decoding="async" loading="lazy" draggable={false} onError={() => setFailed(true)}/>
}

/** A poster on a wide card: the poster at the left over a darkened, blurred copy of it; the placeholder when it doesn't load. */
function PosterOnWide({ src }: { src: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return null
  return <>
    <img className="tv-card__blur" src={src} alt="" decoding="async" loading="lazy" draggable={false} onError={() => setFailed(true)}/>
    <span className="tv-card__poster"><img src={src} alt="" decoding="async" loading="lazy" draggable={false}/></span>
  </>
}

/**
 * The cards rows and grids are made of: poster (2:3), wide (16:9), episode,
 * continue (with a play mark and progress) and live (a channel). Focus
 * draws the gold ring around the picture and grows it; the title and line
 * under it stay put.
 */
export function Card({ id, variant, title, subtitle, server, image, fit, progress, count, badges, done, selected, live, label, onPress, onHold }: CardProps) {
  const ref = useRef<HTMLButtonElement>(null)
  useHold(ref, onHold)
  const tone = placeholderTone(title)
  const more = !!onHold && platform.pointer
  return <button ref={ref} type="button" data-focus={id} className={`tv-card tv-card--${variant}${selected ? ' tv-card--selected' : ''}`} aria-current={selected || undefined} aria-label={label ?? [title, server && `on ${server}`, subtitle].filter(Boolean).join(', ')} onClick={onPress}>
    <span className="tv-card__art" style={{ '--ph-a': tone[0], '--ph-b': tone[1] } as CSSProperties}>
      {live ? <>
        <span className="tv-card__placeholder" aria-hidden="true"/>
        {image && <Picture key={image} src={image}/>}
        <span className="tv-card__chip">{live.number}</span>
        <span className="tv-card__station">{live.name}</span>
      </> : <>
        <span className="tv-card__placeholder" aria-hidden="true"/>
        {image && (fit === 'poster' && variant !== 'poster' ? <PosterOnWide key={image} src={image}/> : <Picture key={image} src={image}/>)}
      </>}
      {done && <span className="tv-card__done" aria-hidden="true"><Icon name="check"/></span>}
      {!!count && <span className={countClass(more)} aria-hidden="true">{count}</span>}
      {!!badges?.length && <span className="tv-card__badges">{badges.map((b) => <span key={b.label} className={`tv-badge${b.tone ? ` tv-badge--${b.tone}` : ''}${b.dot ? ' tv-badge--dot' : ''}`}>{b.label}</span>)}</span>}
      {progress !== undefined && progress > 0 && <span className="tv-card__progress"><span style={{ width: `${Math.min(100, Math.round(progress * 100))}%` }}/></span>}
    </span>
    <span className="tv-card__title">{live ? live.now ?? title : title}</span>
    {!live && server && <span className="tv-card__server"><Icon name="server"/><span>{server}</span></span>}
    {subtitle && <span className="tv-card__sub">{subtitle}</span>}
    {/* Hold OK's actions for the pointer, on the card under it: a held wheel may not repeat. */}
    {more && <span className="tv-card__more tv-pointer-only" role="button" aria-label={`More for ${title}`}
      onMouseDown={(e) => e.preventDefault()} onClick={(e) => { e.stopPropagation(); onHold() }}><Icon name="more"/><Tip place="below">More</Tip></span>}
  </button>
}
