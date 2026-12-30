import { InfiniteQueryObserver, QueryClient, QueryObserver, type QueryObserverOptions } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { askQuery, sceneQuery } from './ai'
import { eventInvalidations, invalidateAfterReconnect } from './eventInvalidation'

// What a library.changed refetches: the library it names, or, when it names
// none (an admin saved this person's limits), every reply the app holds.

function client() {
  const qc = new QueryClient()
  for (const key of [['items', 1, 0], ['items', 2, 0], ['rows', 1], ['search', 'tide'], ['person', 4], ['collection', 1, 5001], ['collection', 3, 'all'], ['users']]) qc.setQueryData(key, { cached: true })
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
  it('refetches one library’s grid, rows and collections, and search, when it names one', () => {
    const qc = client()
    eventInvalidations(qc)['library.changed']({ libraryId: 1 })
    expect(stale(qc)).toEqual(['["collection",1,5001]', '["items",1,0]', '["rows",1]', '["search","tide"]'])
  })

  it('refetches everything when it names none: the person’s limits changed', () => {
    for (const data of [{ libraryId: 0 }, {}]) {
      const qc = client()
      eventInvalidations(qc)['library.changed'](data)
      expect(stale(qc)).toHaveLength(8)
    }
  })
})

describe('activity.stopped', () => {
  it('reads a list of History again while it holds one page, and only marks it stale once it holds more', async () => {
    const qc = new QueryClient()
    const page = { items: [], total: 0 }
    const asked: string[] = []
    const shown = (name: string, pages: number) => {
      const queryKey = ['activity', 'history', { q: name }, 50]
      qc.setQueryData(queryKey, { pages: Array.from({ length: pages }, () => page), pageParams: Array.from({ length: pages }, (_, i) => (i ? `c${i}` : '')) })
      return new InfiniteQueryObserver(qc, { queryKey, staleTime: Infinity, initialPageParam: '', getNextPageParam: () => 'more', queryFn: async ({ pageParam }) => { asked.push(`${name} ${pageParam}`); return page } }).subscribe(() => {})
    }
    const cards = new QueryObserver(qc, { queryKey: ['activity', 'cards'], initialData: {}, staleTime: Infinity, queryFn: async () => { asked.push('cards'); return {} } }).subscribe(() => {})
    const off = [shown('one', 1), shown('three', 3), cards]
    eventInvalidations(qc)['activity.stopped']({})
    expect(qc.getQueryState(['activity', 'history', { q: 'three' }, 50])!.isInvalidated).toBe(true)
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(asked.sort()).toEqual(['cards', 'one '])
    off.forEach((o) => o())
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

describe('the AI events', () => {
  const ai = [['ai', 'status'], ['ai', 'me'], ['ai', 'server'], ['ai', 'recap', 3, ''], ['ai', 'recap', 4, ''], ['ai', 'tonight'], ['ai', 'find-matches', 2], ['ai', 'match-changes', 2], ['ai', 'match-checks', 2], ['ai', 'find-matches', 5], ['home'], ['movie', 7]]
  function aiClient() {
    const qc = new QueryClient()
    for (const key of ai) qc.setQueryData(key, { cached: true })
    return qc
  }

  it('ai.changed refetches every AI reply and Home, nothing else', () => {
    const qc = aiClient()
    eventInvalidations(qc)['ai.changed']({})
    expect(stale(qc)).toEqual(ai.filter((k) => k[0] !== 'movie').map((k) => JSON.stringify(k)).sort())
  })

  it('match.run.changed refetches that library’s run, changes and checks', () => {
    const qc = aiClient()
    eventInvalidations(qc)['match.run.changed']({ libraryId: 2, runId: 7 })
    expect(stale(qc)).toEqual(['["ai","find-matches",2]', '["ai","match-changes",2]', '["ai","match-checks",2]'])
  })

  it('recap.changed refetches that show’s recap', () => {
    const qc = aiClient()
    eventInvalidations(qc)['recap.changed']({ showId: 3 })
    expect(stale(qc)).toEqual(['["ai","recap",3,""]'])
  })

  it('watch.changed refetches the recaps, which cover what has been watched, and no other AI reply', async () => {
    const qc = aiClient()
    eventInvalidations(qc)['watch.changed']({})
    // Imports send these in bursts, so the table refetches after the current turn.
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(stale(qc)).toEqual(['["ai","recap",3,""]', '["ai","recap",4,""]', '["home"]', '["movie",7]'])
  })

  it('tonight.changed refetches the picks and Home, where their row is', () => {
    const qc = aiClient()
    eventInvalidations(qc)['tonight.changed']({})
    expect(stale(qc)).toEqual(['["ai","tonight"]', '["home"]'])
  })

  it('a delete of several moving on or ending refetches its run, and not its dialog’s preview', () => {
    for (const event of ['delete.progress', 'delete.finished']) {
      const qc = new QueryClient()
      for (const key of [['delete-bulk'], ['delete-bulk-preview', { movies: [1] }], ['items', 1, 0]]) qc.setQueryData(key, { cached: true })
      eventInvalidations(qc)[event]({ id: 'r1' })
      expect(stale(qc), event).toEqual(['["delete-bulk"]'])
    }
  })

  it('workers.changed refetches the workers’ replies and nothing else', () => {
    const qc = new QueryClient()
    for (const key of [['workers', 'hub'], ['workers', 'worker', 'nas-box'], ['workers', 'request', '7KQ2'], ['home']]) qc.setQueryData(key, { cached: true })
    eventInvalidations(qc)['workers.changed']({ requests: 1 })
    expect(stale(qc)).toEqual(['["workers","hub"]', '["workers","request","7KQ2"]', '["workers","worker","nas-box"]'])
  })

  it('never asks a paid question again: not on ai.changed, not after a reconnect, not on the next visit', () => {
    const qc = new QueryClient()
    const ask = vi.fn(async () => ({ fresh: true }))
    const scene = vi.fn(async () => ({ fresh: true }))
    const askOptions = { ...askQuery('a funny movie under two hours'), queryFn: ask } as unknown as QueryObserverOptions
    const sceneOptions = { ...sceneQuery(9, { question: 'who', positionMs: 1_420_000, n: 1 }, {}), queryFn: scene } as unknown as QueryObserverOptions
    qc.setQueryData(askOptions.queryKey, { cached: true })
    qc.setQueryData(sceneOptions.queryKey, { cached: true })
    const off = [new QueryObserver(qc, askOptions).subscribe(() => {}), new QueryObserver(qc, sceneOptions).subscribe(() => {})]
    eventInvalidations(qc)['ai.changed']({})
    invalidateAfterReconnect(qc)
    // Shown again: a new observer mounts on the same answers.
    off.push(new QueryObserver(qc, askOptions).subscribe(() => {}), new QueryObserver(qc, sceneOptions).subscribe(() => {}))
    expect(ask).not.toHaveBeenCalled()
    expect(scene).not.toHaveBeenCalled()
    off.forEach((o) => o())
  })
})
