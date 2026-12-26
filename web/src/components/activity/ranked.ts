import type { StatItem } from '../../api/stats'
import { peopleWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { itemLink } from '../../lib/titles'
import type { RankedItem } from './Parts'

/** What the server ranked, by time, by viewings or by how many people, as lines: each linked to its own page, its bar beside the most of them. */
export function ranked(items: readonly StatItem[], by: 'time' | 'plays' | 'people'): RankedItem[] {
  const of = (it: StatItem) => (by === 'time' ? it.playedMs : by === 'plays' ? it.plays : it.users)
  const words = by === 'time' ? watchedWords : by === 'plays' ? viewingsWords : peopleWords
  // Something with no time counted yet still has a place, and no bar.
  const most = Math.max(1, ...items.map(of))
  return items.map((it, i) => ({
    key: `${it.movieId ?? ''}-${it.showId ?? ''}-${it.userId ?? ''}-${it.deviceId ?? ''}-${i}`,
    name: it.title,
    link: it.deviceId ? undefined : it.userId ? { to: '/activity/users/$userId', params: { userId: String(it.userId) } } : itemLink({ ...it, type: it.movieId ? 'movie' : 'episode' }) ?? undefined,
    amount: words(of(it)),
    share: of(it) / most,
    poster: it.posterPath,
    person: !!it.userId && !it.deviceId,
  }))
}
