import { MutationObserver, QueryClient, type QueryKey } from '@tanstack/react-query'
import createClient from 'openapi-fetch'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, setApiClient } from '../api/client'
import { ratingSourcesQuery } from '../api/ratings'
import type { paths } from '../api/schema'
import { settingsMutation, settingsQuery, type SettingsChange } from '../api/settings'
import { errorText } from '../components/settings/hooks'
import { FETCH_AGAIN_MS, fetchScoresAgain, fetchingSave, orderSave } from './ratingsActions'

// Each control run as the page runs it: the save through the same mutation as
// useUpdateSettings, Fetch scores again as the More menu calls it, against a
// QueryClient holding what the pages had read and a server that answers here.

type Sent = { method: string; path: string; body?: unknown }

let sent: Sent[]
let answer: (req: Request) => Response | Promise<Response>
let qc: QueryClient
const pageClient = api

const reply = (status: number, body?: unknown, type = 'application/json') =>
  new Response(body === undefined ? null : JSON.stringify(body), { status, headers: body === undefined ? {} : { 'Content-Type': type } })
/** A refusal as the server words it. */
const problem = (status: number, detail: string) => reply(status, { title: 'Refused', status, detail }, 'application/problem+json')

/** What the pages had read: settings, the overview, a movie and a show, Home and a library. */
const titleKeys: QueryKey[] = [['movie', 7], ['show', 3], ['home'], ['browse', 'movies']]
const before = { ratingsEnabled: false, ratingsSources: ['tomatoes', 'imdb'], listsMdblistConfigured: true }

beforeEach(() => {
  sent = []
  answer = () => reply(500)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(settingsQuery.queryKey, before as never)
  qc.setQueryData(ratingSourcesQuery.queryKey, { sources: [], titles: 0, titlesWithScores: 0, titlesMissing: 0, fetching: false } as never)
  for (const key of titleKeys) qc.setQueryData(key, {})
  setApiClient(createClient<paths>({
    baseUrl: 'http://server.test',
    fetch: async (req: Request) => {
      sent.push({ method: req.method, path: new URL(req.url).pathname, ...(req.method === 'GET' ? {} : { body: await req.clone().json().catch(() => undefined) }) })
      return answer(req)
    },
  }))
})

afterEach(() => {
  setApiClient(pageClient)
  vi.useRealTimers()
})

/** Runs a save the way the page's useUpdateSettings does. */
const save = (body: SettingsChange) => new MutationObserver(qc, settingsMutation(qc)).mutate(body)
const failed = (body: SettingsChange) => save(body).then(() => { throw new Error('saved') }, (error: unknown) => errorText(error))
const stale = (key: QueryKey) => !!qc.getQueryState(key)?.isInvalidated

describe('Fetch review scores, the switch', () => {
  it('turns scores on with one PUT, keeps the server’s settings and reads the overview again', async () => {
    answer = () => reply(200, { ...before, ratingsEnabled: true })
    const on = fetchingSave(true)
    await save(on.body)
    expect(sent).toEqual([{ method: 'PUT', path: '/api/settings', body: { ratingsEnabled: true } }])
    expect(qc.getQueryData(settingsQuery.queryKey)).toMatchObject({ ratingsEnabled: true })
    expect(stale(ratingSourcesQuery.queryKey)).toBe(true)
    expect(on.saved).toBe('Scores arrive over the next hour, titles people open first.')
  })

  it('leaves pages and rows to the server’s word that they changed', async () => {
    answer = () => reply(200, { ...before, ratingsEnabled: true })
    await save(fetchingSave(true).body)
    for (const key of titleKeys) expect(stale(key)).toBe(false)
  })

  it('says what pages show once scores are off', async () => {
    answer = () => reply(200, before)
    const off = fetchingSave(false)
    await save(off.body)
    expect(sent[0].body).toEqual({ ratingsEnabled: false })
    expect(off.saved).toBe('Pages show TMDB’s score again. The scores fetched so far are kept.')
  })

  it('says why a refused save failed, in the server’s words, and keeps the settings as they were', async () => {
    answer = () => problem(422, 'add an MDBList key before turning review scores on')
    expect(await failed(fetchingSave(true).body)).toBe('Add an MDBList key before turning review scores on.')
    expect(qc.getQueryData(settingsQuery.queryKey)).toEqual(before)
    expect(stale(ratingSourcesQuery.queryKey)).toBe(false)
  })

  it('says the server didn’t answer when it can’t be reached', async () => {
    answer = () => { throw new TypeError('Failed to fetch') }
    expect(await failed(fetchingSave(true).body)).toBe('The server didn’t answer, so nothing was changed. Check the connection and try again.')
  })
})

describe('Save order, on the Unsaved changes bar', () => {
  it('sends the order as it stands, in one PUT, and reads the overview again', async () => {
    answer = () => reply(200, { ...before, ratingsSources: ['imdb', 'tomatoes', 'letterboxd'] })
    const order = ['imdb', 'tomatoes', 'letterboxd']
    const kept = orderSave(order)
    order.pop()
    await save(kept.body)
    expect(sent).toEqual([{ method: 'PUT', path: '/api/settings', body: { ratingsSources: ['imdb', 'tomatoes', 'letterboxd'] } }])
    expect(qc.getQueryData(settingsQuery.queryKey)).toMatchObject({ ratingsSources: ['imdb', 'tomatoes', 'letterboxd'] })
    expect(stale(ratingSourcesQuery.queryKey)).toBe(true)
    for (const key of titleKeys) expect(stale(key)).toBe(false)
    expect(kept.saved).toBe('Movie and show pages show these scores in this order now. Cards, the list view and search show the first one a title has.')
  })

  it('says why a refused order wasn’t kept, in the server’s words', async () => {
    answer = () => problem(422, '"rt" isn\'t a source the server knows')
    expect(await failed(orderSave(['rt']).body)).toBe('"rt" isn\'t a source the server knows.')
    expect(qc.getQueryData(settingsQuery.queryKey)).toEqual(before)
  })
})

describe('Fetch scores again, in a title’s More menu', () => {
  it('asks the server for a movie’s scores and reads its page again a minute later', async () => {
    vi.useFakeTimers()
    answer = () => reply(202)
    expect(await fetchScoresAgain(qc, 'movie', 7, 'Ninety Fathoms')).toBe('Fetching scores for Ninety Fathoms again. They show here within a minute.')
    expect(sent).toEqual([{ method: 'POST', path: '/api/movies/7/ratings/refresh' }])
    vi.advanceTimersByTime(FETCH_AGAIN_MS - 1)
    expect(stale(['movie', 7])).toBe(false)
    vi.advanceTimersByTime(1)
    expect(stale(['movie', 7])).toBe(true)
    expect(stale(['show', 3])).toBe(false)
    expect(stale(['home'])).toBe(false)
  })

  it('asks for a show’s at the show’s address', async () => {
    vi.useFakeTimers()
    answer = () => reply(202)
    await fetchScoresAgain(qc, 'show', 3, 'Harbour Lights')
    expect(sent).toEqual([{ method: 'POST', path: '/api/shows/3/ratings/refresh' }])
    vi.advanceTimersByTime(FETCH_AGAIN_MS)
    expect(stale(['show', 3])).toBe(true)
    expect(stale(['movie', 7])).toBe(false)
  })

  it('says why the server refused, in its words, and reads nothing again', async () => {
    vi.useFakeTimers()
    answer = () => problem(409, 'Review scores are off. Turn them on in Settings › Server › Ratings.')
    expect(await fetchScoresAgain(qc, 'movie', 7, 'Ninety Fathoms')).toBe('Scores for Ninety Fathoms weren’t fetched again. Review scores are off. Turn them on in Settings › Server › Ratings.')
    answer = () => problem(409, 'MDBList refused the stored key. Enter a new one in Settings › Server › Ratings.')
    expect(await fetchScoresAgain(qc, 'show', 3, 'Harbour Lights')).toBe('Scores for Harbour Lights weren’t fetched again. MDBList refused the stored key. Enter a new one in Settings › Server › Ratings.')
    vi.advanceTimersByTime(FETCH_AGAIN_MS)
    expect(stale(['movie', 7])).toBe(false)
    expect(stale(['show', 3])).toBe(false)
  })

  it('says the server didn’t answer when it can’t be reached', async () => {
    answer = () => { throw new TypeError('Failed to fetch') }
    expect(await fetchScoresAgain(qc, 'movie', 7, 'Ninety Fathoms')).toBe('Scores for Ninety Fathoms weren’t fetched again. The server didn’t answer, so nothing was changed. Check the connection and try again.')
  })
})
