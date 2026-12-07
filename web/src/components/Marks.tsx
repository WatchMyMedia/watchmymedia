import { Icon } from './Icon'
import { reviewText, scoreText, type Fact, type Review } from '../lib/score'

/**
 * One mark for each state, drawn the same everywhere: Recording and Live are
 * the word on red with a white dot (red means those two and nothing else),
 * New is the gold word, and Watched is the tick in a circle.
 */

const red = 'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-[5px] bg-red-700 px-[7px] py-0.5 text-[11px] font-bold leading-[1.35] text-white'

/** Under way now: the word on red. In a guide's cell, where there's no room, `RecordingDot`. */
export function RecordingMark({ className = '' }: { className?: string }) {
  return (
    <span className={`${red} ${className}`}>
      <span aria-hidden="true" className="size-1.5 rounded-full bg-white" />
      Recording
    </span>
  )
}

/** The recording mark alone, for a guide's cells; it is named for screen readers unless the cell says it. */
export function RecordingDot({ label, className = '' }: { label?: string; className?: string }) {
  return <span {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })} className={`inline-block size-2 shrink-0 rounded-full bg-red-500 ${className}`} />
}

const redLarge = 'inline-flex min-h-[26px] shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md bg-red-700 px-2.5 text-xs font-bold text-white'

/**
 * At the live edge, or a live broadcast; `behind` is a play paused or rewound
 * behind it. `large` is the players' size.
 */
export function LiveMark({ behind = false, large = false, className = '' }: { behind?: boolean; large?: boolean; className?: string }) {
  if (behind)
    return (
      <span className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-[5px] bg-surface-2 px-[7px] py-0.5 text-[11px] font-bold leading-[1.35] text-neutral-300 ${className}`}>
        <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
        Behind live
      </span>
    )
  return (
    <span className={`${large ? redLarge : red} ${className}`}>
      <span aria-hidden="true" className={`${large ? 'size-[7px]' : 'size-1.5'} rounded-full bg-white`} />
      Live
    </span>
  )
}

/** A score: the gold star and the number, read as "Rated 7.2 of 10". */
export function Score({ value, size = 14 }: { value: number; size?: number }) {
  const { shown, said } = scoreText(value)
  return (
    <span role="img" aria-label={said} className="inline-flex items-center gap-1">
      <Icon name="star-on" size={size} className="shrink-0 text-accent" />
      {shown}
    </span>
  )
}

/**
 * A review site's score in words, "RT 92%": the label quiet and the number
 * bright, no logo, no colour for good or bad, the full name on hover and the
 * spoken form for screen readers. It never splits across lines.
 */
export function ReviewScore({ review }: { review: Review }) {
  const { said, name } = reviewText(review)
  return (
    <span role="img" aria-label={said} title={name} className="whitespace-nowrap">
      <span className="text-neutral-400">{review.label}</span> <span className="font-semibold text-neutral-100">{review.display}</span>
    </span>
  )
}

/**
 * Every chosen review score on a line of its own, under a title's facts and
 * at their size: "RT 92% · RT Audience 88% · IMDb 7.8". A wrap moves whole
 * scores and leaves no dot at either end of a line (`score-line`).
 */
export function ScoresLine({ ratings, className = '' }: { ratings: readonly Review[]; className?: string }) {
  if (!ratings.length) return null
  return (
    <div className={`score-line ${className}`}>
      <div role="group" aria-label="Review scores">
        {ratings.map((r) => <ReviewScore key={r.source} review={r} />)}
      </div>
    </div>
  )
}

/** One fact of a line: its words, or a score; `size` is the star's. */
export function FactText({ fact, size }: { fact: Fact; size?: number }) {
  if (typeof fact === 'string') return fact
  return 'review' in fact ? <ReviewScore review={fact.review} /> : <Score value={fact.score} size={size} />
}

/** Not watched yet and new: the gold word. */
export function NewMark({ className = '' }: { className?: string }) {
  return <span className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-[5px] bg-accent px-[7px] py-0.5 text-[11px] font-bold leading-[1.35] text-ground ${className}`}>New</span>
}

/**
 * Watched: the tick in a circle, read as the word. `withWord` adds the word
 * beside it, in a gold pill.
 */
export function WatchedMark({ size = 18, withWord = false, className = '' }: { size?: number; withWord?: boolean; className?: string }) {
  if (withWord)
    return (
      <span className={`pill pill-gold ${className}`}>
        <Icon name="watched" size={14} strokeWidth={2.4} />
        Watched
      </span>
    )
  return <Icon name="watched" size={size} label="Watched" className={`shrink-0 text-accent ${className}`} />
}
