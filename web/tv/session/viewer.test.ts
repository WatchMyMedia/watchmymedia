import { QueryClient } from '@tanstack/react-query'
import createClient from 'openapi-fetch'
import { describe, expect, it, vi } from 'vitest'
import type { paths } from '../../src/api/schema'
import { retryOnce } from './active'
import type { Source } from './peerRegistry'
import { invalidateEverythingTheySee, meOn, ME_KEY } from './viewer'

function invalidated(event: string, data: unknown) {
  const qc = new QueryClient()
  const spy = vi.spyOn(qc, 'invalidateQueries')
  invalidateEverythingTheySee(qc, event, data)
  return spy.mock.calls.map(([filters]) => filters?.queryKey)
}

describe('limits saved for this person (library.changed with no library)', () => {
  it('refetches everything they see that the shared table leaves alone, their Live TV, requests and highest quality', () => {
    expect(invalidated('library.changed', { libraryId: 0 })).toEqual([
      ['items'], ['rows'], ['files'], ['person'], ['search'], ['copies'], ['live-tv', 'capabilities'], ['requests', 'options'], [...ME_KEY],
    ])
    expect(invalidated('library.changed', {})).toHaveLength(9)
  })

  it('leaves one library’s change, and every other event, to the shared table', () => {
    expect(invalidated('library.changed', { libraryId: 3 })).toEqual([])
    expect(invalidated('watch.changed', { libraryId: 0 })).toEqual([])
  })
})

describe('the AI features changed (ai.changed)', () => {
  it('reads auth/me again, which says which AI features the person has; the shared table refetches the AI replies', () => {
    expect(invalidated('ai.changed', {})).toEqual([[...ME_KEY]])
  })
})

describe('who is signed in (auth/me)', () => {
  function source(apiLevel: number, maxQuality?: string) {
    const asked: string[] = []
    const api = createClient<paths>({
      baseUrl: 'https://tv.example',
      fetch: (async (request: Request) => { asked.push(new URL(request.url).pathname); return Response.json({ id: 2, name: 'Sam', isAdmin: false, ...(maxQuality && { maxQuality }) }) }) as typeof fetch,
    })
    return { asked, source: { id: 'here', name: 'Lakeside', api, media: undefined as never, away: false, apiLevel } satisfies Source }
  }
  const ask = (s: Source) => new QueryClient().fetchQuery(meOn(s))

  it('asks a server at API level 38 or later, under the current server’s key', async () => {
    const { asked, source: s } = source(38, '720p')
    expect(meOn(s).queryKey).toEqual(['me'])
    expect(await ask(s)).toMatchObject({ maxQuality: '720p' })
    expect(asked).toEqual(['/api/auth/me'])
  })

  it('asks an older server nothing', async () => {
    const { asked, source: s } = source(37)
    expect(await ask(s)).toBeNull()
    expect(asked).toEqual([])
  })
})

describe('asking again after a failure', () => {
  it('asks once more, except after a 404, which asking again won’t change', () => {
    expect(retryOnce(0, { status: 500 })).toBe(true)
    expect(retryOnce(0, new TypeError('Failed to fetch'))).toBe(true)
    expect(retryOnce(1, { status: 500 })).toBe(false)
    expect(retryOnce(0, { status: 404 })).toBe(false)
  })
})
