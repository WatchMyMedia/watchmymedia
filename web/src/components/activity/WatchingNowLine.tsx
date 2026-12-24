import { Link } from '@tanstack/react-router'
import { LiveMark } from '../Marks'
import type { WatchingNow } from './useWatchingNow'

/** What someone is watching now, on a line: the mark, the title and its page, and, with `where`, on what and how far in. */
export function WatchingNowLine({ now, where = false }: { now: WatchingNow; where?: boolean }) {
  return (
    <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5">
      {now.live ? <LiveMark /> : <span className="pill pill-gold">Watching now</span>}
      <span className="min-w-0">
        {now.link ? (
          <Link {...now.link} className="font-medium hover:text-accent">
            {now.title}
          </Link>
        ) : (
          <span className="font-medium">{now.title}</span>
        )}
        {where && now.where && <span className="text-neutral-400"> · {now.where}</span>}
      </span>
    </span>
  )
}
