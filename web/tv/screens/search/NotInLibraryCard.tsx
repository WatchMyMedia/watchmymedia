import type { CSSProperties } from 'react'
import type { Requestable } from '../../../src/api/requests'
import { useMediaUrls } from '../../app/hooks'
import { Icon } from '../../ui/Icon'
import { placeholderTone } from '../../ui/tones'
import { requestableSub, requestBadge } from './searchResults'

function tone(title: string): CSSProperties {
  const [a, b] = placeholderTone(title)
  return { '--ph-a': a, '--ph-b': b } as CSSProperties
}

/** A title the library lacks, as Search's and Ask's Not in your library show it: its poster, what it is, and where its request stands. */
export function NotInLibraryCard({ item, focusId, onPress }: { item: Requestable; focusId: string; onPress(): void }) {
  const media = useMediaUrls()
  const badge = requestBadge(item.state)
  const image = media.imageUrl(item.posterPath, 'w342')
  return <button type="button" data-focus={focusId} className="tv-card tv-card--poster" onClick={onPress} aria-label={`${item.title}, ${requestableSub(item)}, ${badge.label}`}>
    <span className="tv-card__art" style={tone(item.title)}>
      <span className="tv-card__placeholder" aria-hidden="true"/>
      {image && <img className="tv-card__img" src={image} alt="" decoding="async" loading="lazy"/>}
      <span className={`search-nil__badge${badge.gold ? ' search-nil__badge--gold' : ''}`}>{badge.icon && <Icon name={badge.icon}/>}{badge.label}</span>
    </span>
    <span className="tv-card__title">{item.title}</span>
    <span className="tv-card__sub">{requestableSub(item)}</span>
  </button>
}

