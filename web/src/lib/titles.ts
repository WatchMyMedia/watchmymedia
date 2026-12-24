import type { components } from '../api/schema'
import { ownTitle } from './episodeTitle'
import { episodeCode } from './newEpisodes'

// What a title is called and where its page is, for anything that names one: a
// viewing, a play, a download, a machine's work. Apart from the rest of
// Activity's words, so a page that only names titles loads no more than this.

/** What a title is called by: a viewing's, a play's or a download's. */
export type Titled = Pick<components['schemas']['ActivityItem'], 'title' | 'showTitle' | 'seasonNumber' | 'episodeNumber' | 'year'> & { type: string }

/** "Harbour Lights" and "S2 E4 · The Crossing"; a movie's line is "2019 · Movie". */
export function itemWords(it: Titled): { title: string; subtitle: string } {
  if (it.type === 'episode') {
    const code = it.seasonNumber != null && it.episodeNumber != null ? episodeCode({ season: it.seasonNumber, number: it.episodeNumber }) : ''
    return { title: it.showTitle || it.title, subtitle: [code, it.showTitle ? ownTitle(it.title, it.episodeNumber) : ''].filter(Boolean).join(' · ') }
  }
  return { title: it.title, subtitle: it.type === 'file' ? 'Not matched' : [it.year, 'Movie'].filter(Boolean).join(' · ') }
}

/** "Paper Kites, S1 E7 · Ashore", said whole: a button about one title, or a question about it. */
export function itemSaid(it: Titled): string {
  const { title, subtitle } = itemWords(it)
  return [title, subtitle].filter(Boolean).join(', ')
}

/** "Paper Kites, S1 E7", for the trail and a page's title. */
export function itemShort(it: Titled): string {
  const code = it.type === 'episode' && it.seasonNumber != null && it.episodeNumber != null ? episodeCode({ season: it.seasonNumber, number: it.episodeNumber }) : ''
  return [itemWords(it).title, code].filter(Boolean).join(', ')
}

/** What a title's page is found by: a viewing's, a play's or a download's. */
export type Linked = Pick<components['schemas']['ActivityItem'], 'movieId' | 'showId' | 'episodeId' | 'seasonNumber'> & { type: string }

/** Where an item's page is, if it has one: a movie's, or an episode's show. */
export function itemLink(it: Linked): { to: '/movies/$movieId'; params: { movieId: string } } | { to: '/shows/$showId'; params: { showId: string } } | null {
  if (it.movieId) return { to: '/movies/$movieId', params: { movieId: String(it.movieId) } }
  if (it.showId) return { to: '/shows/$showId', params: { showId: String(it.showId) } }
  return null
}

/** An episode's own page, for its "S01E02 · Title" line. */
export function episodeLink(it: Linked) {
  if (it.type !== 'episode' || !it.showId || it.seasonNumber == null || !it.episodeId) return null
  return {
    to: '/shows/$showId/seasons/$number/episodes/$episodeId' as const,
    params: { showId: String(it.showId), number: String(it.seasonNumber), episodeId: String(it.episodeId) },
  }
}
