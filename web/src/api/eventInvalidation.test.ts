import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { eventInvalidations } from './eventInvalidation'

// What a library.changed refetches: the library it names, or, when it names
// none (an admin saved this person's limits), every reply the app holds.

function client() {
  const qc = new QueryClient()
  for (const key of [['items', 1, 0], ['items', 2, 0], ['rows', 1], ['search', 'tide'], ['person', 4], ['collection', 3, 'all'], ['users']]) qc.setQueryData(key, { cached: true })
  return qc
}

const stale = (qc: QueryClient) => qc.getQueryCache().getAll().filter((q) => q.state.isInvalidated).map((q) => JSON.stringify(q.queryKey)).sort()

describe('plex.sending.changed', () => {
  it('refetches who sends and the person’s own switch, and nothing else of Plex', () => {
    const qc = new QueryClient()
    for (const key of [['plex', 1, 'sending'], ['plex', 'my-sending', 0], ['plex', 1, 'runs'], ['plex', 'connections']]) qc.setQueryData(key, { cached: true })
    eventInvalidations(qc)['plex.sending.changed']({ connectionId: 1 })
    expect(stale(qc)).toEqual(['["plex","my-sending",0]', '["plex",1,"sending"]'])
  })
})

describe('library.changed', () => {
  it('refetches one library’s grid and rows when it names one', () => {
    const qc = client()
    eventInvalidations(qc)['library.changed']({ libraryId: 1 })
    expect(stale(qc)).toEqual(['["items",1,0]', '["rows",1]'])
  })

  it('refetches everything when it names none: the person’s limits changed', () => {
    for (const data of [{ libraryId: 0 }, {}]) {
      const qc = client()
      eventInvalidations(qc)['library.changed'](data)
      expect(stale(qc)).toHaveLength(7)
    }
  })
})

describe('ratings.changed', () => {
  it('marks every reply that shows review scores stale, and reads none of them again now', () => {
    const qc = new QueryClient()
    const scored = [['movie', 7], ['show', 3], ['show', 3, 'season', 1], ['related', 'movie', 7], ['home'], ['rows', 1], ['items', 1, 0], ['collection', 3, 'all'], ['person', 4], ['lists', 2, 'entries', {}], ['search', 'tide']]
    for (const key of [...scored, ['users'], ['settings'], ['rating-sources']]) qc.setQueryData(key, { cached: true })
    const fetch = vi.fn(async () => ({ fresh: true }))
    // Shown now: an observer on the movie page, which would refetch if asked to.
    const unsubscribe = new QueryObserver(qc, { queryKey: ['movie', 7], queryFn: fetch, staleTime: Infinity }).subscribe(() => {})
    eventInvalidations(qc)['ratings.changed']({})
    expect(stale(qc)).toEqual(scored.map((k) => JSON.stringify(k)).sort())
    expect(fetch).not.toHaveBeenCalled()
    unsubscribe()
  })
})
