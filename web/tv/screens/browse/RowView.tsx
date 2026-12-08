import { Icon } from '../../ui/Icon'
import type { FocusEvent, ReactNode } from 'react'
import { timeOfDay } from '../../../src/lib/liveGuide'
import type { ScreenRow } from '../../../src/lib/screenRows'
import { useMediaFor } from '../../app/hooks'
import { Card, type CardVariant } from '../../ui/Card'
import { Row } from '../../ui/Row'
import { useCardActions, useNow } from './browseHooks'
import { rowGroup } from './homePages'
import { holdHint, okWords, rowHeading, rowVariant, type RowCard } from './rowCards'

/** A row's last card in words: See all (a library's grid or a list's page) or Live TV's Full guide. */
function MoreCard({ id, card, onPress }: { id: string; card: RowCard; onPress?: () => void }) {
  const more = card.more!
  return <button type="button" data-focus={id} className={`tv-card tv-card--${card.variant} browse-more`} aria-label={card.label} onClick={onPress}>
    <span className="tv-card__art browse-more__art">
      <span className="browse-more__glyph"><Icon name={more.glyph}/></span>
      <span className="browse-more__title">{more.title}</span>
      {more.detail && <span className="browse-more__detail">{more.detail}</span>}
    </span>
  </button>
}

/**
 * The end of a row filled from every server: a server still being asked,
 * which takes no focus, or one that didn't answer, with Try again.
 */
function TileCard({ id, card, onPress }: { id: string; card: RowCard; onPress?: () => void }) {
  const tile = card.tile!
  if (tile.kind === 'wait') {
    return <span className={`tv-card tv-card--${card.variant} browse-tile`} role="status">
      <span className="tv-card__art browse-tile__art"><span className="tv-spinner" aria-hidden="true"/><span className="browse-tile__text">{tile.text}</span></span>
    </span>
  }
  return <button type="button" data-focus={id} className={`tv-card tv-card--${card.variant} browse-tile browse-tile--retry`} aria-label={`${tile.text} Try again`} onClick={onPress}>
    <span className="tv-card__art browse-tile__art"><span className="browse-tile__text">{tile.text}</span><span className="tv-btn browse-tile__btn">Try again</span></span>
  </button>
}

/** One card of a row, with what OK and Hold OK do. */
export function RowCardView({ card, id, imageUrl }: { card: RowCard; id: string; imageUrl?: string }) {
  const { run } = useCardActions()
  const press = card.press && (() => run(card.press))
  if (card.tile) return <span className="browse-card"><TileCard id={id} card={card} onPress={press}/></span>
  return <span className="browse-card" data-hint={okWords(card.press)} data-hold={holdHint(card.hold)}>
    {card.more ? <MoreCard id={id} card={card} onPress={press}/>
      : <Card id={id} variant={card.variant} title={card.title} subtitle={card.subtitle} image={imageUrl} fit={card.image?.fit} progress={card.progress} count={card.count} badges={card.badges} done={card.done} live={card.live}
        label={card.label} onPress={press} onHold={card.hold && (() => run(card.hold))}/>}
  </span>
}

/**
 * Cards drawn with the kit's Row, each doing what it does on OK and Hold
 * OK, its picture from the server its title is on.
 */
export function CardRow({ id, title, subtitle, place, variant, cards, dimPast, end }: {
  id: string; title?: string; subtitle?: string; place?: string; variant: CardVariant; cards: readonly RowCard[]; dimPast?: boolean; end?: ReactNode
}) {
  const mediaFor = useMediaFor()
  return <Row id={id} title={title} subtitle={subtitle} place={place} variant={variant} items={cards} itemKey={(c) => c.key} dimPast={dimPast} end={end}
    renderItem={(c, focusId) => <RowCardView card={c} id={focusId} imageUrl={c.image && mediaFor(c.server).imageUrl(c.image.path, c.image.size)}/>}/>
}

/**
 * A server row drawn with the kit's Row: its heading and the words beside
 * it, and its cards. `place` ("Row 2 of 7") is for screen readers, `end`
 * goes at the heading's right, and `onFocusIndex` hears which card has
 * focus (Home's words follow it).
 */
export function RowView({ row, cards, place, listings, onFocusIndex, dimPast, end }: {
  row: ScreenRow; cards: readonly RowCard[]; place?: string; listings: boolean; onFocusIndex?: (index: number) => void
  /** Dims the cards before the focused one (Home's rows). */
  dimPast?: boolean
  end?: ReactNode
}) {
  const now = useNow(row.style === 'live' && listings)
  const [title, small] = rowHeading(row, listings, row.style === 'live' ? timeOfDay(now) : undefined)
  const onFocus = onFocusIndex && ((e: FocusEvent) => {
    const cell = (e.target as HTMLElement).closest?.('[data-index]')
    if (cell) onFocusIndex(Number(cell.getAttribute('data-index')))
  })
  return <div className="browse-row" data-home-row onFocus={onFocus}>
    <CardRow id={rowGroup(row)} title={title} subtitle={small} place={place} variant={rowVariant(row)} cards={cards} dimPast={dimPast} end={end}/>
  </div>
}
