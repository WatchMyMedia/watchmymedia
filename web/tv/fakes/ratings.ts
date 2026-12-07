import type { components } from '../../src/api/schema'

// Review scores on the fake server (`?fakes=ratings`, API level 43): an
// admin has turned ratings on and chosen RT, RT Audience, IMDb, Metacritic
// and Letterboxd, in that order. Each title has scores of its own, so the
// pages and Home's panels show every case: five (Letterboxd scores films
// only), the usual four, IMDb's alone (its lead is IMDb's), and none, where
// TMDB's star shows as before. The server words each score; these word them
// as it does. Every number is made up.

type TitleRating = components['schemas']['TitleRating']
type ScreenRow = components['schemas']['ScreenRow']

/** The API level of a server that sends review scores. */
export const RATINGS_LEVEL = 43

type Has = 'five' | 'four' | 'imdb' | 'none'

// The titles the pages are checked on: Dead Reckoning Bay and Harbor Lights with the boards' numbers.
const HAS: Record<number, Has> = { 50_101: 'five', 50_102: 'four', 50_103: 'imdb', 50_104: 'none', 60_201: 'four', 60_202: 'imdb', 60_203: 'none' }
const NUMBERS: Record<number, [number, number, number, number, number]> = { 50_102: [92, 88, 7.8, 73, 4.1], 60_201: [96, 91, 8.4, 81, 0] }

function has(kind: 'movie' | 'show', tmdbId: number): Has {
  const picked = HAS[tmdbId]
  if (picked) return picked
  if (tmdbId % 6 === 0) return 'none'
  if (tmdbId % 6 === 1) return 'imdb'
  return kind === 'movie' && tmdbId % 3 === 2 ? 'five' : 'four'
}

const count = (n: number) => n.toLocaleString('en-US')

function score(source: string, label: string, name: string, display: string, spoken: string, of100: number, votes: number, per: string): TitleRating {
  return { source, label, name, display, spoken: `${name}, ${spoken}`, score: Math.round(of100), votes, votesText: `${count(votes)} ${per}` }
}

/** A title's review scores, as a movie's or a show's page gets them: the chosen ones it has, in the admin's order. */
export function titleRatings(kind: 'movie' | 'show', tmdbId: number | undefined): TitleRating[] {
  if (!tmdbId) return []
  const which = has(kind, tmdbId)
  if (which === 'none') return []
  const t = tmdbId
  const [rt, audience, imdb, meta, boxd] = NUMBERS[t] ?? [58 + (t * 7) % 41, 52 + (t * 11) % 45, 5.6 + ((t * 3) % 31) / 10, 48 + (t * 13) % 47, 2.6 + ((t * 5) % 19) / 10]
  const imdbScore = score('imdb', 'IMDb', 'IMDb', imdb.toFixed(1), `${imdb.toFixed(1)} out of 10`, imdb * 10, 40_000 + (t * 37) % 160_000, 'votes')
  if (which === 'imdb') return [imdbScore]
  return [
    score('tomatoes', 'RT', 'Rotten Tomatoes', `${rt}%`, `${rt} percent`, rt, 90 + t % 300, 'reviews'),
    score('popcorn', 'RT Audience', 'Rotten Tomatoes audience', `${audience}%`, `${audience} percent`, audience, 2_000 + (t * 17) % 9_000, 'ratings'),
    imdbScore,
    score('metacritic', 'Metacritic', 'Metacritic', String(meta), `${meta} out of 100`, meta, 20 + t % 40, 'reviews'),
    ...(which === 'five' ? [score('letterboxd', 'Letterboxd', 'Letterboxd', boxd.toFixed(1), `${boxd.toFixed(1)} out of 5`, boxd * 20, 8_000 + (t * 23) % 40_000, 'ratings')] : []),
  ]
}

/** A movie's or a show's page with its scores; none sent when it has none, as the server leaves them out. */
export function withRatings<T extends { tmdbId?: number }>(kind: 'movie' | 'show', page: T): T {
  const ratings = titleRatings(kind, page.tmdbId)
  return ratings.length ? { ...page, ratings } : page
}

/** A score as a lead: without its votes or link. */
const lead = ({ source, label, name, display, spoken, score }: TitleRating): TitleRating => ({ source, label, name, display, spoken, score })

/** Rows of titles with each title's lead: the first chosen score it has. */
export function withLeads(rows: ScreenRow[]): ScreenRow[] {
  return rows.map((row) => (!row.items ? row : {
    ...row,
    items: row.items.map((item) => {
      const first = item.kind === 'movie' || item.kind === 'show' ? titleRatings(item.kind, item.tmdbId)[0] : undefined
      return first ? { ...item, leadRating: lead(first) } : item
    }),
  }))
}
