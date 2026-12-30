import { describe, expect, it } from 'vitest'
import { exitFor, finishedFor, followsExit, originFrom, returnFor, wayBack, withOrigin } from './flowOrigin'

const sources = import.meta.glob<string>('../**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true })

describe('where a task goes back to', () => {
  it('reads only the two places a task is opened from', () => {
    expect(originFrom('?from=features')).toBe('features')
    expect(originFrom('step=2&from=setup')).toBe('setup')
    expect(originFrom('?from=home')).toBeNull()
    expect(originFrom('')).toBeNull()
  })

  it('reads only its own two names, never what every object has', () => {
    for (const from of ['constructor', 'toString', '__proto__', 'hasOwnProperty', 'valueOf']) {
      expect(originFrom(`?from=${from}`), from).toBeNull()
    }
    expect(returnFor(originFrom('?from=constructor'))).toBeNull()
    expect(returnFor('features')).toBe('/settings/features')
    expect(returnFor('setup')).toBe('/setup?step=transcode')
    expect(returnFor(null)).toBeNull()
  })

  it('adds the place to an address with or without a query or an anchor', () => {
    expect(withOrigin('/settings/ratings/turn-on', 'features')).toBe('/settings/ratings/turn-on?from=features')
    expect(withOrigin('/settings/transcoding/workers/add?kind=mac', 'features')).toBe('/settings/transcoding/workers/add?kind=mac&from=features')
    expect(withOrigin('/settings/security/away#address', 'setup')).toBe('/settings/security/away?from=setup#address')
  })

  it('leaves an address that says where it is from, and one with no place to add', () => {
    expect(withOrigin('/settings/history/places?from=setup', 'features')).toBe('/settings/history/places?from=setup')
    expect(withOrigin('/settings/history/places?x=1&from=setup#top', 'features')).toBe('/settings/history/places?x=1&from=setup#top')
    expect(withOrigin('/settings/history/places', null)).toBe('/settings/history/places')
  })

  it('is the one place the two return addresses are written', () => {
    // featuresSeen reads which address the browser is at; it sends nobody there.
    const elsewhere = Object.entries(sources)
      .filter(([path]) => !/\.test\.tsx?$/.test(path) && !/\/(flowOrigin|featuresSeen)\.ts$/.test(path))
      .filter(([, text]) => /['"`]\/setup\?step=transcode|['"`]\/settings\/features['"`]/.test(text))
      .map(([path]) => path)
    expect(elsewhere).toEqual([])
  })

  it('names the way back as a button or a banner says it', () => {
    expect(wayBack('features')).toEqual({ label: 'Back to Setup & features', href: '/settings/features' })
    expect(wayBack('setup')).toEqual({ label: 'Continue to Video conversion', href: '/setup?step=transcode' })
  })

  it('exits to where the task was opened from, else one level up', () => {
    const parent = { label: 'Ratings', href: '/settings/ratings' }
    expect(exitFor('features', parent)).toEqual({ label: 'Setup & features', href: '/settings/features' })
    expect(exitFor('setup', parent)).toEqual({ label: 'setup', href: '/setup?step=transcode' })
    expect(exitFor(null, parent)).toEqual(parent)
    expect(exitFor(null, { label: 'Settings' })).toEqual({ label: 'Settings', href: '/settings' })
  })

  it('ends a task opened from the page on the next basic, with its own tab second', () => {
    const next = { label: 'Next: Away from home', href: '/settings/security/away?from=features' }
    const done = { partial: false, next: { href: '/settings/ratings' }, hub: '/settings/ratings' }
    expect(finishedFor('features', 'ratings', next, done)).toEqual({ primary: next, second: { label: 'Open Ratings', href: '/settings/ratings' } })
    expect(finishedFor('features', 'history', null, { partial: false, hub: '/settings/history' })).toEqual({
      primary: { label: 'Back to Setup & features', href: '/settings/features' },
      second: { label: 'Open Watch history', href: '/settings/history' },
    })
  })

  it('ends a task opened from setup on setup’s last step, and leaves a task opened from its tab alone', () => {
    const done = { partial: false, hub: '/settings/security' }
    expect(finishedFor('setup', 'security', null, done)).toEqual({ primary: { label: 'Continue to Video conversion', href: '/setup?step=transcode' } })
    expect(finishedFor(null, 'security', null, done)).toBeNull()
  })

  it('keeps the task’s own button when it ended part-way, does something, or goes elsewhere, with the way back beside it', () => {
    const back = { label: 'Back to Setup & features', href: '/settings/features' }
    expect(finishedFor('features', 'plex', null, { partial: true, next: { href: '/settings/plex' }, hub: '/settings/plex' })).toEqual({ keep: true, second: back })
    expect(finishedFor('features', 'plex', null, { partial: false, next: { onClick: () => {} }, hub: '/settings/plex' })).toEqual({ keep: true, second: back })
    expect(finishedFor('features', 'libraries', null, { partial: false, next: { href: '/settings/libraries/3/unmatched' }, hub: '/settings/libraries' })).toEqual({ keep: true, second: back })
    expect(finishedFor('setup', 'security', null, { partial: true, hub: '/settings/security' })).toEqual({ keep: true, second: { label: 'Continue to Video conversion', href: '/setup?step=transcode' } })
  })

  it('sends only Cancel where Exit goes: a button that names its place goes there', () => {
    expect(followsExit('Cancel')).toBe(true)
    expect(followsExit('Back to Transcoding')).toBe(false)
  })
})
