import { describe, expect, it } from 'vitest'
import { FROM_RETURNS, withFrom } from './taskFrom'

describe('where a task was opened from', () => {
  it('is carried on the links between its steps', () => {
    expect(withFrom('/settings/ratings/turn-on/key', 'features')).toBe('/settings/ratings/turn-on/key?from=features')
    expect(withFrom('/settings/security/away/admin?x=1', 'setup')).toBe('/settings/security/away/admin?x=1&from=setup')
    expect(withFrom('/settings/security#away-from-home', 'setup')).toBe('/settings/security?from=setup#away-from-home')
  })

  it('leaves a link that already says where it is from, or when there is nothing to carry', () => {
    expect(withFrom('/settings/history/places?from=setup', 'features')).toBe('/settings/history/places?from=setup')
    expect(withFrom('/settings/history/places', null)).toBe('/settings/history/places')
    expect(withFrom('/settings/history/places', '')).toBe('/settings/history/places')
  })

  it('returns to the page of features, or to first-run setup’s step after Away from home', () => {
    expect(FROM_RETURNS).toEqual({ features: '/settings/features', setup: '/setup?step=transcode' })
  })
})
