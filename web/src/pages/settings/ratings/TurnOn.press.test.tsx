// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { draw, fakeServer, press, type } from '../../../testing/press'
import { RatingsSettings } from '../Ratings'

// Turn on review scores pressed, against a stand-in server whose MDBList
// takes one made-up key and refuses every other.

const GOOD = 'made-up-key-3f9a'
const example = (source: string, label: string, display: string) => ({ source, label, name: label, display, spoken: `${label}, ${display}`, score: 80 })
const sources = [
  { source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', example: example('tomatoes', 'RT', '92%'), chosen: true, titles: 0 },
  { source: 'imdb', label: 'IMDb', name: 'IMDb', example: example('imdb', 'IMDb', '8.1'), chosen: true, titles: 0 },
  { source: 'letterboxd', label: 'Letterboxd', name: 'Letterboxd', example: example('letterboxd', 'Letterboxd', '4.1'), note: 'films only', chosen: false, titles: 0 },
]

type Saved = { listsMdblistConfigured?: boolean; listsMdblistKeyHint?: string; ratingsEnabled?: boolean; ratingsSources?: string[] }

async function open(path: string, start: Saved = {}, reload = false) {
  const s = fakeServer()
  let state: Saved = { ratingsSources: ['tomatoes', 'imdb'], ...start }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('GET', '/api/rating-sources', () => ({ status: 200, body: { sources, titles: 3400, titlesWithScores: 0, titlesMissing: 0, fetching: state.ratingsEnabled ?? false, requestsLeft: 1000, requestsPerDay: 1000 } }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const b = body as Saved & { listsMdblistKey?: string }
    if (b.listsMdblistKey !== undefined) {
      if (b.listsMdblistKey !== GOOD) return { status: 422, body: { title: 'Unprocessable Entity', status: 422, detail: 'MDBList refused the key' } }
      state = { ...state, listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' }
    }
    if (b.ratingsEnabled !== undefined) state = { ...state, ratingsEnabled: b.ratingsEnabled }
    if (b.ratingsSources) state = { ...state, ratingsSources: b.ratingsSources }
    return { status: 200, body: state }
  })
  const d = await draw(<RatingsSettings />, { path, reload })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body) }
}
const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const heading = () => said(document.querySelector('h2[tabindex]'))
const field = () => document.querySelector<HTMLInputElement>('input:not([type="checkbox"])')!
const box = (label: string) => [...document.querySelectorAll('label')].find((l) => said(l).startsWith(label))!.querySelector('input')!
const rows = () => [...document.querySelectorAll('[data-source]')].map((r) => r.getAttribute('data-source'))

describe('Turn on review scores', () => {
  it('opens on Ratings’ next step and gets the key, checks it with MDBList, then turns scores on with the ones chosen', async () => {
    const { d, puts } = await open('/settings/ratings')
    await press(d.button('Turn on review scores'))
    expect(d.path()).toBe('/settings/ratings/turn-on/get')
    expect(heading()).toBe('Get a free MDBList key')
    const link = d.button(/^mdblist\.com/) as HTMLAnchorElement
    expect([link.href, link.target]).toEqual(['https://mdblist.com/', '_blank'])

    await press(d.button('I have my key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/key')
    expect(document.activeElement).toBe(field())
    // Nothing typed asks for the key, and sends nothing.
    await press(d.button('Check and save the key'))
    expect(d.words()).toContain('Paste the key from MDBList’s API page.')
    expect(puts()).toEqual([])

    await type(field(), 'not-a-key')
    await press(d.button('Check and save the key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/key')
    expect(d.words()).toContain('MDBList didn’t accept this key')
    expect(d.words()).toContain('Nothing was saved, and review scores are still off.')
    expect(field().getAttribute('aria-invalid')).toBe('true')

    await type(field(), GOOD)
    expect(d.words()).not.toContain('MDBList didn’t accept this key')
    await press(d.button('Check and save the key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    expect(d.words()).toContain('MDBList key ending 3f9a is saved.')
    expect(rows()).toEqual(['tomatoes', 'imdb', 'letterboxd'])

    // Every score in one list: tick one, move it to the top, untick another.
    await press(box('Letterboxd'))
    await press(d.button('Move Letterboxd up'))
    await press(d.button('Move Letterboxd up'))
    expect(rows()).toEqual(['letterboxd', 'tomatoes', 'imdb'])
    // At the top, focus stays on the row, on the arrow that can still move it.
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Move Letterboxd down')
    expect(d.words()).toContain('Letterboxd, position 1 of 3')
    await press(box('RT'))
    await press(d.button('Turn on review scores'))
    expect(puts().at(-1)).toEqual({ ratingsEnabled: true, ratingsSources: ['letterboxd', 'imdb'] })
    expect(d.path()).toBe('/settings/ratings/turn-on/on')
    expect(heading()).toBe('Review scores are on')
    expect(d.words()).toContain('Scores are being fetched for 3,400 titles.')
    expect(d.words()).toContain('MDBList key saved, ending 3f9a')
    expect(d.words()).toContain('Scores to show: Letterboxd, IMDb')
    await press(d.button('Open Ratings'))
    expect(d.path()).toBe('/settings/ratings')
    expect(d.words()).toContain('Titles with scores')
  })

  it('needs one score ticked, and says so on the button', async () => {
    const { d, puts } = await open('/settings/ratings/turn-on', { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' })
    await press(box('RT'))
    await press(box('IMDb'))
    expect(d.button('Turn on review scores').hasAttribute('disabled')).toBe(true)
    expect(d.words()).toContain('Choose at least one score.')
    expect(puts()).toEqual([])
  })

  it('starts at choosing the scores with the key the server has, and offers no key steps', async () => {
    const { d } = await open('/settings/ratings/turn-on/get', { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' })
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    expect(d.words()).toContain('The server already has an MDBList key, ending 3f9a, which Lists uses too, so there is no key to enter.')
    expect(d.words()).toContain('Saved already')
    expect(d.words()).not.toContain('From Lists')
    expect(d.maybeButton(/^Enter the key$/)).toBeUndefined()
    await press(d.button('Turn on review scores'))
    expect(d.words()).toContain('Uses the MDBList key the server already had, ending 3f9a')
  })

  it('says nothing of Lists for a key these steps saved, once the task is opened again', async () => {
    const first = await open('/settings/ratings/turn-on')
    await press(first.d.button('I have my key'))
    await type(field(), GOOD)
    await press(first.d.button('Check and save the key'))
    expect(first.d.path()).toBe('/settings/ratings/turn-on/choose')
    // Opened again in a new page (a reload), the key is the server's.
    const { d } = await open('/settings/ratings/turn-on', { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' }, true)
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    expect(d.words()).not.toMatch(/Lists (has|already)|From Lists/)
    expect(d.words()).toContain('The server already has an MDBList key, ending 3f9a')
  })

  it('goes on from Enter the key without typing when the key was saved on this visit, and can still replace it', async () => {
    const { d, puts } = await open('/settings/ratings/turn-on')
    await press(d.button('I have my key'))
    await type(field(), GOOD)
    await press(d.button('Check and save the key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    await press(d.button('Enter the key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/key')
    expect(d.words()).toContain('An MDBList key ending 3f9a is saved. Continue with it, or paste another to replace it.')
    expect(field().value).toBe('')
    await press(d.button('Continue with this key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    expect(puts()).toEqual([{ listsMdblistKey: GOOD }])
    // Typing another checks and saves that one instead.
    await press(d.button('Enter the key'))
    await type(field(), 'not-a-key')
    expect(d.maybeButton('Continue with this key')).toBeUndefined()
    await press(d.button('Check and save the key'))
    expect(d.words()).toContain('MDBList didn’t accept this key')
    expect(puts().at(-1)).toEqual({ listsMdblistKey: 'not-a-key' })
  })

  it('says the key wasn’t saved when MDBList can’t be reached', async () => {
    const { d, s } = await open('/settings/ratings/turn-on')
    await press(d.button('I have my key'))
    s.on('PUT', '/api/settings', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'MDBList could not be reached' } }))
    await type(field(), GOOD)
    await press(d.button('Check and save the key'))
    expect(d.path()).toBe('/settings/ratings/turn-on/key')
    expect(d.words()).toContain('Couldn’t reach MDBList, so the key wasn’t saved')
    expect(d.words()).toContain('Nothing was saved, and review scores are still off. Check the server’s internet connection and try again.')
  })

  it('says the key is still saved and scores are still off when turning them on fails', async () => {
    const { d, s } = await open('/settings/ratings/turn-on/choose', { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' })
    s.on('PUT', '/api/settings', () => ({ status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the database is busy' } }))
    await press(d.button('Turn on review scores'))
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    expect(d.words()).toContain('Review scores weren’t turned on')
    expect(d.words()).toContain('The database is busy. The MDBList key is still saved, and review scores are still off. Try again.')
    expect(d.button('Turn on review scores').hasAttribute('disabled')).toBe(false)
  })

  it('asks before leaving Choose the scores with the list changed, and lets it go as it was', async () => {
    const { d, puts } = await open('/settings/ratings/turn-on/choose', { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a' })
    // Unchanged, Exit leaves at once.
    await press(d.button(/^Exit/))
    expect(d.path()).toBe('/settings/ratings')
    await press(d.button('Turn on review scores'))
    await press(box('Letterboxd'))
    await press(d.button(/^Exit/))
    expect(d.words()).toContain('Leave this step?')
    expect(d.words()).toContain('The scores you chose and their order aren’t saved, and review scores are still off.')
    await press(d.button('Keep editing'))
    expect(d.path()).toBe('/settings/ratings/turn-on/choose')
    // Ticked back, with only the order moved, it still asks.
    await press(box('Letterboxd'))
    await press(d.button('Move IMDb up'))
    await press(d.button(/^Exit/))
    expect(d.words()).toContain('Leave this step?')
    await press(d.button('Keep editing'))
    await press(d.button('Turn on review scores'))
    expect(d.path()).toBe('/settings/ratings/turn-on/on')
    expect(d.words()).not.toContain('Leave this step?')
    expect(puts()).toEqual([{ ratingsEnabled: true, ratingsSources: ['imdb', 'tomatoes'] }])
  })

  it('goes back to Ratings when scores are on already', async () => {
    const { d } = await open('/settings/ratings/turn-on', { listsMdblistConfigured: true, ratingsEnabled: true })
    expect(d.path()).toBe('/settings/ratings')
  })

  it('carries where it was opened from through its steps', async () => {
    const { d } = await open('/settings/ratings/turn-on?from=features')
    expect(d.path()).toBe('/settings/ratings/turn-on/get')
    expect(d.router.state.location.searchStr).toBe('?from=features')
    await press(d.button('I have my key'))
    expect(d.router.state.location.searchStr).toBe('?from=features')
  })
})
