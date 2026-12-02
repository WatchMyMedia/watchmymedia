import { Link, type LinkProps } from '@tanstack/react-router'
import type { SeeAllWords } from '../../lib/screenRows'
import { Icon } from '../Icon'

/**
 * A row's last card: the size of the row's pictures, with no
 * title under it, a grid glyph for a library or the list glyph for a list,
 * and the card's two lines. It goes where the heading's See all goes.
 */
export function SeeAllCard({ link, words, shape, list }: { link: LinkProps; words: SeeAllWords; shape: 'poster' | 'wide'; list: boolean }) {
  const size = shape === 'poster' ? 'aspect-[2/3] w-[168px]' : 'aspect-video w-[304px]'
  return (
    <Link
      {...link}
      aria-label={words.label}
      className={`card flex shrink-0 snap-start flex-col items-center justify-center gap-1.5 self-start border border-line-2 bg-surface-2 px-2.5 text-center ${size}`}
    >
      <span className="grid h-9 w-9 place-items-center rounded-full bg-accent/20 text-accent"><Icon name={list ? 'list' : 'grid'} size={20} /></span>
      <span className="text-[15px] font-semibold leading-tight text-balance">{words.title}</span>
      {words.detail && <span className="text-[13px] leading-tight text-neutral-400">{words.detail}</span>}
    </Link>
  )
}
