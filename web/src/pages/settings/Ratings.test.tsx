import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeEach, describe, expect, it } from 'vitest'
import { mediaListsQuery } from '../../api/queries'
import { ratingSourcesQuery } from '../../api/ratings'
import { settingsQuery } from '../../api/settings'
import type { components } from '../../api/schema'
import { AuthContext, type AuthContextValue } from '../../authContext'
import { BrowseList } from '../../components/LibraryCard'
import { ScoresLine } from '../../components/Marks'
import { ReviewsList } from '../../components/TitleParts'
import { reviewLines } from '../../lib/reviews'
import type { Review } from '../../lib/score'
import { RatingsSettings } from './Ratings'

// What review scores draw from what is cached: the line on a title's page,
// Details › Reviews, the list view's column, and Settings › Ratings in each
// state. Nothing is fetched; every reply is in the cache before drawing.

type Settings = components['schemas']['Settings']
type Overview = components['schemas']['RatingsOverview']
type BrowseItem = components['schemas']['BrowseItem']

const rt: Review = { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92, votes: 312, votesText: '312 reviews', url: 'https://www.rottentomatoes.com/m/ninety_fathoms' }
const audience: Review = { source: 'popcorn', label: 'RT Audience', name: 'Rotten Tomatoes audience', display: '88%', spoken: 'Rotten Tomatoes audience, 88 percent', score: 88 }
const imdb: Review = { source: 'imdb', label: 'IMDb', name: 'IMDb', display: '7.8', spoken: 'IMDb, 7.8 out of 10', score: 78 }
const tmdb: Review = { source: 'tmdb', label: 'TMDB', name: 'The Movie Database', display: '7.8', spoken: 'The Movie Database, 7.8 out of 10', score: 78, votes: 3412, votesText: '3,412 votes' }

let qc: QueryClient
beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(mediaListsQuery.queryKey, { items: [] } as never)
})

const admin = { status: 'ready', user: { id: 1, name: 'Robin', isAdmin: true }, adminAllowed: true } as AuthContextValue

async function draw(node: ReactNode): Promise<string> {
  const router = createRouter({ routeTree: createRootRoute({ component: () => node }), history: createMemoryHistory({ initialEntries: ['/settings/ratings'] }) })
  await router.load()
  return renderToStaticMarkup(
    <AuthContext.Provider value={admin}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
}

const text = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim()
/** A button's opening tag, found by its name. */
const button = (html: string, name: string) => html.match(new RegExp(`<button[^>]*aria-label="${name}"[^>]*>`))?.[0] ?? ''

describe('a title’s review scores', () => {
  it('draws each score in words, read aloud by its full name, named on hover', () => {
    const html = renderToStaticMarkup(<ScoresLine ratings={[rt, audience, imdb]} />)
    expect(html).toContain('role="group" aria-label="Review scores"')
    expect(html).toContain('role="img" aria-label="Rotten Tomatoes, 92 percent" title="Rotten Tomatoes"')
    expect(html).toContain('aria-label="IMDb, 7.8 out of 10"')
    expect(text(html)).toBe('RT 92% RT Audience 88% IMDb 7.8')
  })

  it('draws nothing without scores', () => {
    expect(renderToStaticMarkup(<ScoresLine ratings={[]} />)).toBe('')
  })

  it('links each score in Details › Reviews, with its votes, and ends with TMDB’s', () => {
    const html = renderToStaticMarkup(<ReviewsList lines={reviewLines({ ratings: [rt, imdb], tmdbRating: tmdb })} />)
    expect(html).toContain('href="https://www.rottentomatoes.com/m/ninety_fathoms" target="_blank" rel="noreferrer" aria-label="Rotten Tomatoes, 92 percent, on Rotten Tomatoes (opens in a new tab)"')
    expect(html.match(/<a /g)).toHaveLength(1)
    expect(text(html)).toBe('RT 92% Rotten Tomatoes 312 reviews IMDb 7.8 TMDB 7.8 of 10 3,412 votes')
    expect(html).toContain('role="img" aria-label="The Movie Database, 7.8 out of 10" title="The Movie Database"')
  })
})

describe('the list view', () => {
  const movie = (id: number, over: Partial<BrowseItem>): BrowseItem =>
    ({ id, kind: 'movie', tmdbId: id, title: `Title ${id}`, year: 2025, libraryId: 1, addedAt: '2026-11-01T00:00:00Z', genres: [], hdr: false, isNew: false, overview: '', totalSize: 0, ...over }) as BrowseItem

  it('heads the column Reviews and shows each title’s lead, TMDB’s star, or a dash', async () => {
    const words = text(await draw(<BrowseList type="movie" items={[movie(1, { leadRating: rt, rating: 7.1 }), movie(2, { rating: 7.1 }), movie(3, {})]} />))
    expect(words).toContain('Reviews')
    expect(words).toMatch(/Title 1 .*RT 92%/)
    expect(words).toMatch(/Title 2 .*7\.1/)
    expect(words).toMatch(/Title 3 .*—/)
  })

  it('keeps Rating while no title has a review score', async () => {
    const words = text(await draw(<BrowseList type="movie" items={[movie(1, { rating: 7.1 })]} />))
    expect(words).toContain('Rating')
    expect(words).not.toContain('Reviews')
  })
})

describe('Settings › Ratings', () => {
  const sources = [
    { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', example: rt, chosen: true, titles: 2984 },
    { source: 'imdb', label: 'IMDb', name: 'IMDb', example: imdb, chosen: true, titles: 3206 },
    { source: 'letterboxd', label: 'Letterboxd', name: 'Letterboxd', example: { source: 'letterboxd', label: 'Letterboxd', name: 'Letterboxd', display: '4.1', spoken: 'Letterboxd, 4.1 out of 5', score: 82 }, note: 'films only', chosen: false, titles: 0 },
  ]
  const soon = new Date(Date.now() + 2 * 3_600_000).toISOString()
  const page = (settings: Partial<Settings>, overview: Partial<Overview> = {}) => {
    qc.setQueryData(settingsQuery.queryKey, { ratingsSources: ['tomatoes', 'imdb'], ...settings } as Settings)
    qc.setQueryData(ratingSourcesQuery.queryKey, { sources, titles: 3400, titlesWithScores: 3212, titlesMissing: 188, fetching: false, nextFetchAt: soon, nextFetchTitles: 21, requestsLeft: 912, requestsPerDay: 1000, ...overview })
    return draw(<RatingsSettings />)
  }

  it('leads with turning scores on, which starts by getting a key where there is none', async () => {
    const html = await page({})
    const words = text(html)
    expect(words).toContain('Next step Turn on review scores')
    expect(words).toContain('The steps say where to get one, check it with MDBList and let you choose the scores.')
    expect(words).toContain('No key')
    // Off, there is no switch: scores are turned on by the steps.
    expect(button(html, 'Fetch review scores')).toBe('')
    expect(words).toContain('Turn on…')
  })

  it('is off until an admin turns it on, and says what MDBList sees', async () => {
    const html = await page({ listsMdblistConfigured: true, listsMdblistKeyHint: '••••3f9a' })
    const words = text(html)
    expect(words).toContain('Next step Turn on review scores')
    expect(words).toContain('The MDBList key is saved, so the steps start at choosing the scores to show.')
    expect(words).toMatch(/Ratings .*Off/)
    expect(words).toContain('Key saved · ••••3f9a')
    expect(words).toContain('the server sends MDBList the TMDB id of every movie and show in your libraries')
    expect(button(html, 'Fetch review scores')).toBe('')
    expect(words).not.toContain('Titles with scores')
  })

  it('shows how fetching is going while it is on', async () => {
    const words = text(await page({ listsMdblistConfigured: true, ratingsEnabled: true }))
    expect(words).toContain('Titles with scores 3,212 of 3,400 · MDBList has none for 188')
    expect(words).toContain('Next fetch In 2 h, 21 titles due again')
    expect(words).toContain('MDBList requests today 912 of 1,000 left')
  })

  it('lists the chosen scores in order with their counts, the rest under Not shown, and previews the line', async () => {
    const html = await page({ listsMdblistConfigured: true, ratingsEnabled: true, ratingsSources: ['imdb', 'tomatoes'] })
    const words = text(html)
    expect(words).toMatch(/IMDb 3,206 titles .*RT Rotten Tomatoes 2,984 titles .*Not shown Letterboxd Letterboxd · films only Not fetched yet/)
    expect(words).toMatch(/On a movie page IMDb 7\.8 RT 92%/)
    expect(html).toContain('aria-label="IMDb, 7.8 out of 10"')
    expect(button(html, 'Move IMDb up')).toContain('disabled=""')
    expect(button(html, 'Move IMDb down')).not.toContain('disabled=""')
    expect(button(html, 'Move RT down')).toContain('disabled=""')
  })

  it('says when MDBList’s day is used up or the key was refused', async () => {
    expect(text(await page({ listsMdblistConfigured: true, ratingsEnabled: true }, { requestsLeft: 0, lastError: 'MDBList’s daily limit is used up; scores are fetched again after midnight UTC', lastErrorKind: 'limit' }))).toContain('Waiting for MDBList MDBList’s daily limit is used up Scores are fetched again after midnight UTC.')
    const refused = await page({ listsMdblistConfigured: true, listsMdblistKeyRefused: true, ratingsEnabled: true })
    expect(text(refused)).toContain('Key refused MDBList refused the key')
    expect(text(refused)).toContain('Replace the key to carry on. Replace key')
  })
})
