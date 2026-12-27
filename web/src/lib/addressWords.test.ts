import { describe, expect, it } from 'vitest'
import { addressesWords, inHistoryWords, newestOnly, onNetwork, seenWords, viewingsLast } from './addressWords'

const now = new Date(2026, 11, 23, 18, 0)
const at = (month: number, day: number, hour = 12) => new Date(2026, month - 1, day, hour).toISOString()

describe('an address in words', () => {
  it('says which kind of network it is on, and nothing where that isn’t known', () => {
    expect(['local', 'tailnet', 'remote', 'something new', undefined].map((network) => onNetwork({ network }))).toEqual(['On your home network', 'Over your tailnet', 'Away from home', 'Away from home', ''])
    expect([onNetwork({ network: 'remote', near: 'Leeds' }), onNetwork({ network: 'local', near: 'Leeds' })]).toEqual(['Away · near Leeds', 'On your home network'])
  })

  it('says when it was first and last seen, or the one day it was', () => {
    const seen = (from: string, to: string) => seenWords(from, to, now, 'en-US')
    expect(seen(at(12, 13), at(12, 14))).toBe('first seen December 13, last on December 14')
    expect(seen(at(12, 22), at(12, 23))).toBe('first seen yesterday, last today')
    expect(seen(at(12, 20), at(12, 22))).toBe('first seen Sunday, last yesterday')
    expect([seen(at(12, 14, 9), at(12, 14, 21)), seen(at(12, 23), at(12, 23))]).toEqual(['seen only on December 14', 'seen only today'])
  })

  it('counts what came from it, and says when the newest did', () => {
    const last = (viewings: number, lastAt: string) => viewingsLast({ viewings, lastAt }, now, 'en-US')
    expect([last(2, at(12, 14)), last(9, at(12, 23)), last(1, at(12, 20))]).toEqual(['2 viewings · Dec 14', '9 viewings · today', '1 viewing · Sun'])
    expect([inHistoryWords(1), inHistoryWords(1100)]).toEqual(['See its viewing in History', 'See its 1,100 viewings in History'])
  })

  it('says a list that is as long as the server makes one may not be all', () => {
    const rows = (n: number) => Array.from({ length: n })
    expect([1, 3, 50].map((n) => [addressesWords(rows(n)), newestOnly(rows(n))])).toEqual([['1 address', ''], ['3 addresses', ''], ['', 'The 50 seen last are listed.']])
  })
})
