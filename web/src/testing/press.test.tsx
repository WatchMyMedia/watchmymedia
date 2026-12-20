// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { QUERY_DEFAULTS } from '../api/queryDefaults'
import { draw } from './press'

// The pressing tests draw pages as the app does: a read that must reach
// the server, though the last is still fresh, has to say so there too.

describe('draw', () => {
  it('keeps replies fresh as long as the app does, and tries no failed read again', async () => {
    const d = await draw(<p>A page</p>)
    expect(d.qc.getDefaultOptions().queries).toEqual({ ...QUERY_DEFAULTS.queries, retry: false })
  })
})
