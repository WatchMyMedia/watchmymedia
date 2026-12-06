import { Link } from '@tanstack/react-router'
import { Poster } from './Poster'
import type { components } from '../api/schema'
import { continueBack, continueWords } from '../lib/cardFacts'
import { percentWatched } from '../lib/endTime'
import { isNextUp, playStart } from '../lib/nextUp'
import { RemoveFromContinue } from './RemoveFromContinue'
import { Icon } from './Icon'
import { NewMark } from './Marks'

type ContinueItem = components['schemas']['ContinueItem']

/**
 * 16:9 card with a progress bar; opens the player at the saved position. A
 * next episode has no bar and plays from the start. Its × removes it from the
 * row.
 */
export function ContinueCard({ item }: { item: ContinueItem }) {
  const words = continueWords(item)
  const pct = isNextUp(item) ? undefined : percentWatched(item.positionMs, item.durationMs)
  return (
    <div className="relative w-[304px] shrink-0 snap-start">
      <Link
        to="/play/$fileId"
        params={{ fileId: String(item.fileId) }}
        // Back returns to the episode just played, on top of its show's page.
        search={{ title: item.subtitle ? `${item.title} · ${item.subtitle}` : item.title, back: continueBack(item), start: playStart(item) }}
        aria-label={`${words.play} ${words.label}${words.left ? `, ${words.left}` : ''}`}
        className="card group block"
      >
        <div className="relative">
          <Poster path={item.stillPath ?? item.backdropPath ?? item.posterPath} size="w780" alt="" ratio="aspect-video" />
          <div aria-hidden="true" className="absolute inset-0 grid place-items-center text-white/0 transition group-hover:text-white/90"><Icon name="play" size={30} /></div>
          {pct !== undefined && (
            <div className="absolute inset-x-0 bottom-0 h-1 bg-black/60">
              <div className="h-full bg-accent" style={{ width: `${pct}%` }} />
            </div>
          )}
        </div>
        <div className="mt-1.5 truncate text-sm font-medium">{words.title}</div>
        <div className="flex min-w-0 items-center gap-1.5 text-xs text-neutral-500">
          {words.isNew && <NewMark />}
          <span className="truncate">{[words.line, words.left].filter(Boolean).join(' · ')}</span>
        </div>
      </Link>
      <RemoveFromContinue item={item} name={item.title} className="absolute right-2 top-2 border-white/15 bg-ground/70" />
    </div>
  )
}
