import { describe, expect, it } from 'vitest'
import { tvHomeAsk, tvHomeQuery } from '../../src/api/queries'
import { from40 } from './features'

describe('what Home asks a server', () => {
  it('asks for the next episodes only from API level 40', () => {
    expect(tvHomeAsk(from40(40))).toEqual({ arranged: true, emptyRows: true, nextUp: true })
    expect(tvHomeAsk(from40(39))).toEqual({ arranged: true, emptyRows: true })
    expect(tvHomeAsk(from40(undefined))).toEqual({ arranged: true, emptyRows: true })
  })

  it('keeps the two answers apart in the cache, under Home', () => {
    expect(tvHomeQuery(true).queryKey).toEqual(['home', 'emptyRows', true])
    expect(tvHomeQuery(false).queryKey).toEqual(['home', 'emptyRows', false])
  })
})
