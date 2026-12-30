import { describe, expect, it } from 'vitest'
import { addedWords, compareVersions, homeStrip, isNew, newEntries, releaseVersion, stepsLeftWords } from './featuresSeen'

// New is newer than what this admin last opened the page on, kept with their
// account. Nothing is New on a development build, or to an account that has
// never opened the page; Home shows one strip at a time, the first that applies.

describe('releaseVersion', () => {
  it('reads a release and a pre-release', () => {
    expect(releaseVersion('v3.6.0')).toEqual([3, 6, 0])
    expect(releaseVersion('3.6.0')).toEqual([3, 6, 0])
    expect(releaseVersion('v3.6.0-rc.1')).toEqual([3, 6, 0])
  })

  it('is no release for a development build', () => {
    for (const v of ['dev', '', 'v3.5.2-4-g1a2b3c4', 'v3.5.2-4-g1a2b3c4-dirty', 'v3.5.2-dirty', '1a2b3c4', undefined]) expect(releaseVersion(v), String(v)).toBeNull()
  })

  it('compares by each number', () => {
    expect(compareVersions([3, 10, 0], [3, 9, 9])).toBeGreaterThan(0)
    expect(compareVersions([3, 6, 0], [3, 6, 0])).toBe(0)
    expect(compareVersions([2, 99, 0], [3, 0, 0])).toBeLessThan(0)
  })
})

describe('isNew', () => {
  const seen = (page: string, strip = page) => ({ page, strip })

  it('is New while newer than the version the page was last opened on', () => {
    expect(isNew('3.7.0', seen('v3.6.0'), 'v3.7.0')).toBe(true)
    expect(isNew('3.6.0', seen('v3.6.0'), 'v3.7.0')).toBe(false)
    expect(isNew('3.5.2', seen('v3.6.0'), 'v3.7.0')).toBe(false)
  })

  it('is not New once the page is opened on this version', () => {
    expect(isNew('3.7.0', seen('v3.7.0'), 'v3.7.0')).toBe(false)
  })

  it('is not New when the admin has seen a newer version (another server, a downgrade)', () => {
    expect(isNew('3.7.0', seen('v3.8.0'), 'v3.7.0')).toBe(false)
  })

  it('marks nothing New to an account that has never opened the page', () => {
    expect(isNew('3.7.0', seen(''), 'v3.7.0')).toBe(false)
  })

  it('marks nothing New on a build that is not a release', () => {
    expect(isNew('3.7.0', seen('v3.6.0'), 'v3.6.0-3-gabcdef1')).toBe(false)
    expect(isNew('3.7.0', seen('v3.6.0'), 'dev')).toBe(false)
  })

  it('marks nothing newer than the version running', () => {
    expect(isNew('3.8.0', seen('v3.6.0'), 'v3.7.0')).toBe(false)
  })

  it('marks nothing on a server without the field', () => {
    expect(isNew('3.7.0', undefined, 'v3.7.0')).toBe(false)
  })

  it('a new account starts at the server’s version: nothing is New to it', () => {
    expect(isNew('3.7.0', seen('v3.7.0'), 'v3.7.0')).toBe(false)
  })

  it('two admins who have seen different versions see different marks', () => {
    const entries = [{ id: 'a', since: '3.6.0' }, { id: 'b', since: '3.7.0' }]
    expect(newEntries(entries, seen('v3.5.2'), 'v3.7.0').map((e) => e.id)).toEqual(['a', 'b'])
    expect(newEntries(entries, seen('v3.6.0'), 'v3.7.0').map((e) => e.id)).toEqual(['b'])
  })
})

describe('homeStrip', () => {
  const base = { libraries: 1, tmdb: true, stepsLeft: [], stepsDismissed: false, running: 'v3.7.0', cards: [{ name: 'Live TV', since: '0.5.0' }, { name: 'Tablo tuners', since: '3.7.0' }] }

  it('first: titles aren’t being matched, while there is a library and no key', () => {
    expect(homeStrip({ ...base, tmdb: false, stepsLeft: ['languages'], seen: { page: '', strip: '' } })).toEqual({ kind: 'tmdb' })
    expect(homeStrip({ ...base, libraries: 0, tmdb: false, seen: { page: 'v3.7.0', strip: 'v3.7.0' } })).toBeNull()
  })

  it('then: setup steps left, until this admin dismisses it', () => {
    expect(homeStrip({ ...base, stepsLeft: ['languages', 'watching away from home'], seen: { page: 'v3.7.0', strip: 'v3.7.0' } })).toEqual({ kind: 'steps', left: ['languages', 'watching away from home'] })
    expect(homeStrip({ ...base, stepsLeft: ['languages'], stepsDismissed: true, seen: { page: 'v3.7.0', strip: 'v3.7.0' } })).toBeNull()
  })

  it('then: a version that added a card, until the page is opened or the strip dismissed', () => {
    expect(homeStrip({ ...base, seen: { page: 'v3.6.0', strip: '' } })).toEqual({ kind: 'version', version: '3.7.0', names: ['Tablo tuners'] })
    expect(homeStrip({ ...base, seen: { page: 'v3.7.0', strip: '' } })).toBeNull()
    expect(homeStrip({ ...base, seen: { page: 'v3.6.0', strip: 'v3.7.0' } })).toBeNull()
  })

  it('a release of fixes shows nothing', () => {
    expect(homeStrip({ ...base, running: 'v3.7.1', cards: [{ name: 'Live TV', since: '0.5.0' }], seen: { page: 'v3.7.0', strip: '' } })).toBeNull()
  })

  it('the first version with the page introduces it once, to an account that has never opened it', () => {
    expect(homeStrip({ ...base, seen: { page: '', strip: '' } })).toEqual({ kind: 'page' })
    expect(homeStrip({ ...base, seen: { page: '', strip: 'v3.7.0' } })).toBeNull()
    expect(homeStrip({ ...base, seen: { page: 'v3.7.0', strip: '' } })).toBeNull()
  })

  it('an admin who dismissed the introduction still hears of a later card', () => {
    expect(homeStrip({ ...base, running: 'v3.8.0', cards: [{ name: 'Tablo tuners', since: '3.8.0' }], seen: { page: '', strip: 'v3.7.0' } })).toEqual({ kind: 'version', version: '3.8.0', names: ['Tablo tuners'] })
  })

  it('shows nothing of versions on a development build, or on a server without the field', () => {
    expect(homeStrip({ ...base, running: 'dev', seen: { page: 'v3.6.0', strip: '' } })).toBeNull()
    expect(homeStrip({ ...base, seen: undefined })).toBeNull()
  })

  it('words the steps and the cards', () => {
    expect(stepsLeftWords(['languages', 'watching away from home'])).toBe('languages, and watching away from home')
    expect(stepsLeftWords(['languages'])).toBe('languages')
    expect(stepsLeftWords(['posters', 'languages', 'video conversion'])).toBe('posters, languages, and video conversion')
    expect(addedWords(['Tablo tuners'])).toBe('Tablo tuners')
    expect(addedWords(['Tablo tuners', 'Plex'])).toBe('Tablo tuners and Plex')
  })
})
