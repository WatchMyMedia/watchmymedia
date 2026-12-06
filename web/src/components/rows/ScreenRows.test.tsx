import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import type { components } from '../../api/schema'
import type { ScreenRow } from '../../lib/screenRows'
import { ScreenRows } from './ScreenRows'

// Home's rows as the server sends them from API level 41: built-in titles
// lead with what the row holds, and any row of titles can come as posters
// or wide cards. A wide card says what a poster in its row says.

type BrowseItem = components['schemas']['BrowseItem']

const movie = (id: number, title: string, over: Partial<BrowseItem> = {}): BrowseItem => ({
  id, kind: 'movie', title, libraryId: 2, addedAt: '2026-11-01T00:00:00Z', genres: [], hdr: false, isNew: false, overview: '', totalSize: 0, watched: false, ...over,
})
const libraries = [{ id: 2, type: 'movie' }]

const reckoning = movie(11, 'Dead Reckoning Bay', { year: 2026, runtimeMin: 112, backdropPath: '/drb-wide.jpg', posterPath: '/drb.jpg', releaseDate: '2026-09-26', genres: ['Mystery', 'Crime'], isNew: true })
const kettle = movie(12, 'Small Hours at Kettle Point', { year: 2024, runtimeMin: 86, posterPath: '/kp.jpg', releaseDate: '2024-08-08', genres: ['Drama'] })
const unseen = movie(13, 'Tin Sky', { year: 2026, runtimeMin: 93 })

async function draw(rows: ScreenRow[]): Promise<string> {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const rootRoute = createRootRoute({ component: () => <ScreenRows rows={rows} libraries={libraries} /> })
  const router = createRouter({ routeTree: rootRoute, history: createMemoryHistory({ initialEntries: ['/'] }) })
  await router.load()
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

const headings = (html: string) => [...html.matchAll(/<h2>(.*?)<\/h2>/g)].map((m) => m[1].replace(/<[^>]+>/g, ''))
const notes = (html: string) => [...html.matchAll(/<span (?:aria-hidden="true" )?class="note">(.*?)<\/span>(?=<a|<\/div>)/g)].map((m) => m[1].replace(/<[^>]+>/g, ''))
const cardLines = (html: string) => [...html.matchAll(/<div class="mt-px truncate[^"]*"><span>([^<]*)<\/span><\/div>/g)].map((m) => m[1])
const chips = (html: string) => [...html.matchAll(/absolute bottom-1\.5 left-1\.5">([^<]*)</g)].map((m) => m[1])

const added = (style: string): ScreenRow => ({ id: 'recentlyAddedMovies', style, title: 'Movies · Recently added', items: [reckoning, kettle, unseen], seeAll: { kind: 'library', libraryId: 2, sort: 'added' } })
const released: ScreenRow = { id: 'recentlyReleased', style: 'wide', title: 'Movies · Recently released', items: [reckoning, kettle] }

describe('Home’s headings', () => {
  it('lead with what the row holds in bold, the category beside it and in the heading read aloud', async () => {
    const html = await draw([added('poster'), released])
    expect(headings(html)).toEqual(['Movies, Recently added', 'Movies, Recently released'])
    expect(html).toContain('<h2>Movies<span class="sr-only">, Recently added</span></h2><span aria-hidden="true" class="note">Recently added</span>')
  })

  it('keep a list’s name whole, with its line', async () => {
    const html = await draw([{ id: 'list:4', style: 'wide', title: 'Top rated · this year', subtitle: '18 of 50', items: [reckoning] }])
    expect(headings(html)).toEqual(['Top rated · this year'])
    expect(notes(html)).toEqual(['18 of 50'])
  })
})

describe('a row of titles as wide cards', () => {
  it('says what its posters say, with no date on the picture', async () => {
    const posters = await draw([added('poster')])
    const wide = await draw([added('wide')])
    expect(cardLines(wide)).toEqual(['2026 · 1 h 52 min', '2024 · 1 h 26 min', '2026 · 1 h 33 min'])
    expect(cardLines(wide)).toEqual(cardLines(posters))
    expect(chips(wide)).toEqual([])
    // The title's marks come along.
    expect(wide).toContain('>New<')
    // Each card 16:9 and 304 wide, and the See all card the row's shape.
    expect(wide.match(/w-\[304px\] shrink-0/g)).toHaveLength(3)
    expect(wide).toMatch(/aria-label="See all movies, by date added"[^>]*class="[^"]*aspect-video/)
  })

  it('keeps Recently released’s date on the picture and its genres under the title', async () => {
    const html = await draw([released])
    expect(chips(html)).toEqual(['2026-09-26', '2024-08-08'])
    expect(cardLines(html)).toEqual(['Mystery, Crime', 'Drama'])
  })

  it('draws the backdrop, the poster beside a blurred copy of itself when there is none, and the placeholder without either', async () => {
    const html = await draw([added('wide')])
    expect(html).toContain('src="/api/images/w780/drb-wide.jpg" alt="Dead Reckoning Bay"')
    // Kettle Point has a poster alone: it stands at the left, whole, on a blurred copy.
    const kp = html.slice(html.indexOf('data-art="poster"'), html.indexOf('Small Hours at Kettle Point</div>'))
    expect(kp.match(/src="\/api\/images\/w342\/kp\.jpg"/g)).toHaveLength(2)
    expect(kp).toContain('blur-[18px]')
    expect(kp).toMatch(/alt="Small Hours at Kettle Point"[^>]*class="absolute inset-y-0 left-0 aspect-\[2\/3\] h-full/)
    // Never the poster cut to 16:9.
    expect(html).not.toMatch(/w780\/kp\.jpg/)
    // Tin Sky has no picture at all.
    expect(html).toContain('text-neutral-500">Tin Sky</div>')
  })

  it('links each part as a poster’s are, the picture out of the tab order', async () => {
    const html = await draw([added('wide')])
    expect(html).toContain('<a tabindex="-1" aria-hidden="true" title="Dead Reckoning Bay" class="card group relative block" href="/movies/11">')
    expect(html).toContain('aria-label="Dead Reckoning Bay"')
  })
})
