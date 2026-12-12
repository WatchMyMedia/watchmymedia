import { useState } from 'react'
import { Badge } from './Badge'
import { CardLine, CardPicture, CardTitle } from './CardParts'
import { CardFlag, CardProgress, CardReason, UnmatchedCard, WatchedTick, type BrowseItem } from './PosterCard'
import { PeekHost } from './PeekCard'
import { useSeeAsWhy } from './seeAs'
import { newFlag } from '../lib/browsePrefs'
import { posterLinks } from '../lib/cardLinks'
import { img } from '../lib/images'
import { wideCardWords, type ScreenRow } from '../lib/screenRows'

/**
 * A 304px 16:9 card for a wide row of titles, whichever row it is. Its parts
 * are links of their own, as a poster's are (lib/cardLinks.ts), and it says
 * what a poster in the same row says; only Recently released puts its date on
 * the picture (wideCardWords). A file not matched yet is the Unmatched tile,
 * 16:9.
 */
export function WideCard({ row, item }: { row: Pick<ScreenRow, 'id'>; item: BrowseItem }) {
  if (item.kind === 'unmatched') return <UnmatchedCard item={item} inRow wide />
  return <MatchedWideCard row={row} item={item} />
}

function MatchedWideCard({ row, item }: { row: Pick<ScreenRow, 'id'>; item: BrowseItem }) {
  const words = wideCardWords(row, item)
  const links = posterLinks(item, words.kind === 'row' ? words.tail : undefined)
  const flag = newFlag(item)
  const why = useSeeAsWhy(item)
  return (
    <PeekHost item={item} enabled className="w-[304px] shrink-0 snap-start">
      <CardPicture {...links.picture}>
        <WideArt item={item} />
        {flag && <CardFlag>{flag}</CardFlag>}
        {item.watched && <WatchedTick />}
        {!item.watched && item.progress ? <CardProgress pct={Math.round(item.progress * 100)} /> : null}
        {words.kind === 'released' && words.date && <Badge className="absolute bottom-1.5 left-1.5">{words.date}</Badge>}
      </CardPicture>
      <CardTitle {...links.title} />
      {words.kind === 'released' ? <CardLine segments={words.genres ? [{ text: words.genres }] : []} className="text-neutral-500" /> : <CardLine segments={links.line} />}
      {why && <CardLine segments={[{ text: why }]} className="text-accent" />}
      {item.reason && <CardReason>{item.reason}</CardReason>}
    </PeekHost>
  )
}

const frame = 'relative aspect-video w-full overflow-hidden rounded-md bg-surface-2'

/**
 * The card's picture: the backdrop; else the poster at the left, at the
 * card's full height, over a darkened, blurred copy of itself, never the
 * poster cut to 16:9, which loses faces and the poster's own title; else the
 * placeholder a card without a picture has.
 */
function WideArt({ item }: { item: BrowseItem }) {
  const [failed, setFailed] = useState<readonly string[]>([])
  const usable = (path: string | undefined) => (path && !failed.includes(path) ? path : undefined)
  const fail = (path: string) => () => setFailed((f) => [...f, path])
  const backdrop = usable(item.backdropPath)
  const poster = usable(item.posterPath)
  if (backdrop) {
    return (
      <div className={frame}>
        <img src={img(backdrop, 'w780')} alt={item.title} loading="lazy" onError={fail(backdrop)} className="h-full w-full object-cover" />
      </div>
    )
  }
  if (poster) {
    const src = img(poster, 'w342')
    return (
      <div className={frame} data-art="poster">
        <img src={src} alt="" loading="lazy" className="absolute -left-6 -top-6 h-[calc(100%+3rem)] w-[calc(100%+3rem)] max-w-none scale-[1.15] object-cover blur-[18px] brightness-[.6] saturate-[1.15]" />
        <img src={src} alt={item.title} loading="lazy" onError={fail(poster)} className="absolute inset-y-0 left-0 aspect-[2/3] h-full w-auto object-cover shadow-[8px_0_24px_rgba(0,0,0,.55)]" />
      </div>
    )
  }
  return <div className={`${frame} flex items-center justify-center p-2 text-center text-xs text-neutral-500`}>{item.title}</div>
}
