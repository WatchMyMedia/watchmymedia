import { describe, expect, it } from 'vitest'
import { exitFor, finishedFor, originFrom, withOrigin } from './flowOrigin'

describe('where a task goes back to', () => {
  it('reads only the two places a task is opened from', () => {
    expect(originFrom('?from=features')).toBe('features')
    expect(originFrom('step=2&from=setup')).toBe('setup')
    expect(originFrom('?from=home')).toBeNull()
    expect(originFrom('')).toBeNull()
  })

  it('adds the place to an address with or without a query or an anchor', () => {
    expect(withOrigin('/settings/ratings/turn-on', 'features')).toBe('/settings/ratings/turn-on?from=features')
    expect(withOrigin('/settings/transcoding/workers/add?kind=mac', 'features')).toBe('/settings/transcoding/workers/add?kind=mac&from=features')
    expect(withOrigin('/settings/security/away#address', 'setup')).toBe('/settings/security/away?from=setup#address')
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
    expect(finishedFor('features', 'ratings', next)).toEqual({ primary: next, second: { label: 'Open Ratings', href: '/settings/ratings' } })
    expect(finishedFor('features', 'history', null)).toEqual({
      primary: { label: 'Back to Setup & features', href: '/settings/features' },
      second: { label: 'Open Watch history', href: '/settings/history' },
    })
  })

  it('ends a task opened from setup on setup’s last step, and leaves a task opened from its tab alone', () => {
    expect(finishedFor('setup', 'security', null)).toEqual({ primary: { label: 'Continue to Video conversion', href: '/setup?step=transcode' } })
    expect(finishedFor(null, 'security', null)).toBeNull()
  })
})
