// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Trail } from '../../components/activity/ActivityHead'
import { answer, live, livePlay, noTuner } from '../../testing/household'
import { draw, fakeServer, person } from '../../testing/press'
import { ActivityLayout } from './ActivityLayout'

beforeEach(() => answer(fakeServer(), { '/api/activity': live([livePlay()]), ...noTuner }))
afterEach(() => vi.useRealTimers())

const tabs = () => [...document.querySelectorAll('nav[aria-label="Activity"] a')].map((a) => a.textContent)
const current = () => document.querySelector('nav[aria-label="Activity"] [aria-current="page"]')?.textContent

describe('The section’s head', () => {
  it('is the household’s to an admin, with how many are watching', async () => {
    const p = await draw(<ActivityLayout />, { path: '/activity' })
    expect(document.querySelector('h1')?.textContent).toBe('Activity')
    expect(tabs()).toEqual(['Now playing1', 'History', 'Stats', 'People', 'Devices', 'Downloads', 'Log'])
    expect(current()).toBe('Now playing1')
    expect(p.words()).not.toContain('Only you')
  })

  it('is their own to a member, and says who else sees it', async () => {
    const p = await draw(<ActivityLayout />, { path: '/activity/history', auth: person(false) })
    expect(document.querySelector('h1')?.textContent).toBe('Your activity')
    expect(tabs()).toEqual(['Now playing1', 'History', 'Stats'])
    expect(current()).toBe('History')
    expect(p.words()).toContain('Only you and this server’s admins can see this.')
    // Now playing may be everyone's to see, so it makes no such promise.
    expect((await draw(<ActivityLayout />, { path: '/activity', auth: person(false) })).words()).not.toContain('Only you')
  })

  it('promises nothing above a page that isn’t theirs to open', async () => {
    for (const path of ['/activity/users', '/activity/users/1', '/activity/devices', '/activity/devices/21', '/activity/stats/titles/show/61', '/activity/downloads']) {
      const p = await draw(<ActivityLayout />, { path, auth: person(false) })
      expect(tabs()).toEqual(['Now playing1', 'History', 'Stats'])
      expect(p.words()).not.toContain('Only you')
    }
  })

  it('counts what Plex brought as History', async () => {
    await draw(<ActivityLayout />, { path: '/activity/plex-history' })
    expect(current()).toBe('History')
  })

  it('lights Devices over the list of them', async () => {
    await draw(<ActivityLayout />, { path: '/activity/devices' })
    expect(current()).toBe('Devices')
  })

  it('tells an admin away from home that the actions need home', async () => {
    const p = await draw(<ActivityLayout />, { path: '/activity', auth: person(true, { adminAllowed: false, onAdminNetwork: false }) })
    expect(p.words()).toContain('Server settings are off away from your home network or tailnet.')
  })

  it('gives way to a trail on a viewing’s, a person’s, a device’s and a title’s own page', async () => {
    for (const path of ['/activity/history/9', '/activity/history/9/501', '/activity/users/2', '/activity/devices/21', '/activity/stats/titles/movie/51']) {
      await draw(<ActivityLayout />, { path })
      expect(document.querySelector('h1, nav')).toBeNull()
    }
    // A person's page is an admin's; a member who follows its address keeps their own tabs around the words that say so.
    await draw(<ActivityLayout />, { path: '/activity/users/2', auth: person(false) })
    expect(tabs()).toEqual(['Now playing1', 'History', 'Stats'])
    await draw(<Trail up={{ to: '/activity/users', label: 'People' }} here="Sam" />)
    const trail = document.querySelector('nav')!
    expect([...trail.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href')])).toEqual([['Activity', '/activity'], ['People', '/activity/users']])
    expect(trail.querySelector('[aria-current="page"]')?.textContent).toBe('Sam')
    // Up to a page that is seen more than one way, it goes to the one this page is a part of.
    await draw(<Trail up={{ to: '/activity/stats', search: { view: 'library' }, label: 'Stats' }} here="Paper Kites" />)
    expect([...document.querySelectorAll('nav a')].at(-1)?.getAttribute('href')).toBe('/activity/stats?view=library')
  })
})
