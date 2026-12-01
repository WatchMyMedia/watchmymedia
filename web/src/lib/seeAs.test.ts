import { describe, expect, it } from 'vitest'
import { endsSeeAs, playsHere, seeAsFrom, seeAsHref, seeAsRequest, seeAsWhy } from './seeAs'

describe('See as', () => {
  it('is opened by ?as= on any page', () => {
    expect(seeAsHref(4)).toBe('/?as=4')
    expect(seeAsFrom('?as=4')).toBe(4)
    expect(seeAsFrom('?q=x&as=12')).toBe(12)
    expect(seeAsFrom('?as=')).toBe(0)
    expect(seeAsFrom('?as=-1')).toBe(0)
    expect(seeAsFrom('?as=1.5')).toBe(0)
    expect(seeAsFrom('')).toBe(0)
  })

  it('ends on an admin’s own pages, not on the app’s', () => {
    for (const p of ['/settings', '/settings/users/4', '/activity', '/activity/history', '/setup', '/link']) expect(endsSeeAs(p)).toBe(true)
    for (const p of ['/', '/movies', '/movies/3', '/tv/2', '/search', '/settingsx']) expect(endsSeeAs(p)).toBe(false)
    expect(playsHere('/play/12')).toBe(true)
    expect(playsHere('/movies/3/trailer')).toBe(true)
    expect(playsHere('/movies/3')).toBe(false)
  })

  it('sends reads as the person, refuses what would change something, and leaves signing in alone', () => {
    expect(seeAsRequest('GET', '/api/home')).toBe('header')
    expect(seeAsRequest('head', '/api/files/3/stream')).toBe('header')
    expect(seeAsRequest('POST', '/api/watch/mark')).toBe('refuse')
    expect(seeAsRequest('PUT', '/api/users/4/limits')).toBe('refuse')
    expect(seeAsRequest('POST', '/api/playback/plans')).toBe('plain')
    expect(seeAsRequest('POST', '/api/auth/logout')).toBe('plain')
    expect(seeAsRequest('GET', '/api/auth/status')).toBe('plain')
    expect(seeAsRequest('GET', '/api/users')).toBe('plain')
    expect(seeAsRequest('GET', '/api/users/4/limits')).toBe('plain')
    expect(seeAsRequest('GET', '/api/home', '/settings/users/4')).toBe('plain')
  })

  it('says why a card shows when it isn’t the rating alone', () => {
    const limits = { titles: [{ type: 'movie', tmdbId: 7, allow: true }, { type: 'show', tmdbId: 8, allow: false }] }
    expect(seeAsWhy(limits, { kind: 'movie', tmdbId: 7, contentRating: 'PG-13' })).toBe('allowed by name')
    expect(seeAsWhy(limits, { kind: 'movie', tmdbId: 9 })).toBe('no rating')
    expect(seeAsWhy(limits, { kind: 'show', tmdbId: 8, contentRating: 'TV-G' })).toBeNull()
    expect(seeAsWhy(undefined, { kind: 'movie', tmdbId: 9 })).toBeNull()
    expect(seeAsWhy(limits, { kind: 'unmatched' })).toBeNull()
  })
})
