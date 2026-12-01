import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { eventInvalidations } from './eventInvalidation'

// What a library.changed refetches: the library it names, or, when it names
// none (an admin saved this person's limits), every reply the app holds.

function client() {
  const qc = new QueryClient()
  for (const key of [['items', 1, 0], ['items', 2, 0], ['rows', 1], ['search', 'tide'], ['person', 4], ['collection', 3, 'all'], ['users']]) qc.setQueryData(key, { cached: true })
  return qc
}

const stale = (qc: QueryClient) => qc.getQueryCache().getAll().filter((q) => q.state.isInvalidated).map((q) => JSON.stringify(q.queryKey)).sort()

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
