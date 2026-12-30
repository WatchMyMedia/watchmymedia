// @vitest-environment happy-dom
import { act } from 'react'
import { describe, expect, it, vi } from 'vitest'
import recorded from '../../lib/features.replies.json'
import { settingsCrumbs } from '../../lib/settingsRoutes'
import { TmdbFlow } from '../../pages/settings/general/TmdbFlow'
import { draw, fakeServer, press, type } from '../../testing/press'
import { FlowFrame } from './Flow'

// Any task opened from Setup & features or from first-run setup goes back
// there, with nothing passed by the task: the frame reads `?from=`.

const crumbs = settingsCrumbs('transcoding', { label: 'Add a worker' })
const step = () => <FlowFrame tab="transcoding" crumbs={crumbs} title="Start it" next={{ label: 'Continue', href: '/settings/transcoding/workers/add/ready' }} />
const done = () => <FlowFrame tab="transcoding" crumbs={crumbs} title="The worker is ready" finished="ok" next={{ label: 'Open Transcoding', href: '/settings/transcoding' }} />

function withReplies() {
  const s = fakeServer()
  s.on('GET', '/api/settings', () => ({ status: 200, body: recorded.settings }))
  s.on('GET', '/api/libraries', () => ({ status: 200, body: recorded.libraries }))
  s.on('GET', '/api/settings/live-tv', () => ({ status: 200, body: recorded.liveTV }))
  return s
}

const exit = () => [...document.querySelectorAll('header a')][0] as HTMLAnchorElement
const footer = () => [...document.querySelectorAll('footer a, footer button')].map((b) => (b.textContent ?? '').trim())

describe('a task opened from Setup & features', () => {
  it('exits to the page, and keeps that through its later steps', async () => {
    fakeServer()
    const d = await draw(step, { path: '/settings/transcoding/workers/add/start?from=features' })
    expect(exit().textContent).toContain('Exit to Setup & features')
    expect(exit().getAttribute('href')).toBe('/settings/features')
    await act(async () => { await d.router.navigate({ href: '/settings/transcoding/workers/add/ready' }) })
    expect(exit().getAttribute('href')).toBe('/settings/features')
  })

  it('ends on the next basic that isn’t done, with the task’s own tab second', async () => {
    withReplies()
    const d = await draw(done, { path: '/settings/transcoding/workers/add/ready?from=features' })
    expect(footer()).toEqual(['Open Transcoding', 'Next: What to watch'])
    await press(d.button('Next: What to watch'))
    expect(d.router.state.location.search).toMatchObject({ from: 'features' })
  })

  it('goes back to the page when no basic is left to offer', async () => {
    fakeServer()
    const d = await draw(done, { path: '/settings/transcoding/workers/add/ready?from=features' })
    expect(footer()).toEqual(['Open Transcoding', 'Back to Setup & features'])
    await press(d.button('Back to Setup & features'))
    expect(d.path()).toBe('/settings/features')
  })

  it('cancels back to the page, as Exit does', async () => {
    fakeServer()
    const one = () => <FlowFrame tab="general" crumbs={settingsCrumbs('general', { label: 'Add a TMDB key' })} title="Add a TMDB key" back={{ label: 'Cancel', href: '/settings/general' }} next={{ label: 'Save key' }} />
    const d = await draw(one, { path: '/settings/general/tmdb?from=features' })
    await press(d.button('Cancel'))
    expect(d.path()).toBe('/settings/features')
  })

  it('goes where a button that names its place says: Back to Transcoding opens Transcoding', async () => {
    fakeServer()
    const one = () => <FlowFrame tab="transcoding" crumbs={crumbs} title="Plays at once" back={{ label: 'Back to Transcoding', href: '/settings/transcoding' }} next={{ label: 'Save' }} />
    const d = await draw(one, { path: '/settings/transcoding/workers/add/start?from=features' })
    await press(d.button('Back to Transcoding'))
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('keeps the own button of a task that ended part-way, with the way back beside it, and its press still runs', async () => {
    fakeServer()
    const retry = vi.fn()
    const partial = () => <FlowFrame tab="plex" crumbs={settingsCrumbs('plex', { label: 'Import' })} title="Some marks didn’t come over" finished="partial" next={{ label: 'Retry import', onClick: retry }} extra={<button type="button">Check again</button>} />
    const d = await draw(partial, { path: '/settings/plex/import?from=features' })
    expect(footer()).toEqual(['Check again', 'Back to Setup & features', 'Retry import'])
    await press(d.button('Retry import'))
    expect(retry).toHaveBeenCalledTimes(1)
  })

  it('keeps a finished task’s own button that goes somewhere else than its tab', async () => {
    withReplies()
    const review = () => <FlowFrame tab="libraries" crumbs={settingsCrumbs('libraries', { label: 'Add a library' })} title="Movies is added" finished="ok" next={{ label: 'Review 3 unmatched', href: '/settings/libraries/3/unmatched' }} />
    await draw(review, { path: '/settings/libraries/add/done?from=features' })
    expect(footer()).toEqual(['Back to Setup & features', 'Review 3 unmatched'])
  })

  it('offers setup’s own step as the next basic without carrying the page into setup', async () => {
    const s = withReplies()
    const set = { ...recorded.settings, tmdbConfigured: true, householdLanguages: { audio: ['en'], subtitles: [] } }
    s.on('GET', '/api/settings', () => ({ status: 200, body: set }))
    s.on('GET', '/api/libraries', () => ({ status: 200, body: { items: [{ id: 3, name: 'Movies', type: 'movie', folders: [{ id: 1, path: '/media/movies' }] }] } }))
    const d = await draw(done, { path: '/settings/transcoding/workers/add/ready?from=features' })
    await press(d.button('Next: Away from home'))
    expect(d.router.state.location.href).toBe('/setup?step=away')
  })

  it('saves a TMDB key and lands back on the page, with no Leave this step? left up', async () => {
    const s = fakeServer()
    s.on('GET', '/api/settings', () => ({ status: 200, body: recorded.settings }))
    s.on('PUT', '/api/settings', () => ({ status: 200, body: { ...recorded.settings, tmdbConfigured: true, tmdbKeyHint: '4f2a' } }))
    const d = await draw(TmdbFlow, { path: '/settings/general/tmdb?from=features' })
    await type(d.input('TMDB API key'), '0123456789abcdef0123456789ab4f2a')
    await press(d.button('Save key'))
    expect(d.path()).toBe('/settings/features')
    expect(d.words()).not.toContain('Leave this step?')
  })
})

describe('first-run setup opened from the page', () => {
  it('keeps its own last screen', async () => {
    fakeServer()
    const last = () => <FlowFrame tab="general" crumbs={[{ label: 'Set up your server' }]} exit={{ label: 'Setup & features', href: '/settings/features' }} title="Your server is set up" finished="ok" next={{ label: 'Go to Home', href: '/' }} />
    await draw(last, { path: '/setup?step=done&from=features' })
    expect(footer()).toEqual(['Go to Home'])
  })
})

describe('a stepped task’s Back', () => {
  it('is named for the step it goes back to', async () => {
    fakeServer()
    const steps = [{ key: 'choose', label: 'Choose a check' }, { key: 'keys', label: 'Keys' }]
    const two = () => <FlowFrame tab="security" crumbs={settingsCrumbs('security', { label: 'Sign-in protection' })} steps={steps} current="keys" title="Keys" back={{ label: 'Choose a check', href: '/settings/security/sign-in-protection/choose' }} next={{ label: 'Save' }} />
    await draw(two, { path: '/settings/security/sign-in-protection/keys' })
    expect(footer()[0]).toBe('Back: Choose a check')
  })
})

describe('a task opened from first-run setup', () => {
  it('exits to setup and ends by going on to its last step', async () => {
    fakeServer()
    await draw(step, { path: '/settings/transcoding/workers/add/start?from=setup' })
    expect(exit().getAttribute('href')).toBe('/setup?step=transcode')
    const d = await draw(done, { path: '/settings/transcoding/workers/add/ready?from=setup' })
    expect(footer()).toEqual(['Continue to Video conversion'])
    await press(d.button('Continue to Video conversion'))
    expect(d.router.state.location.href).toBe('/setup?step=transcode')
  })
})

describe('a task opened from its tab', () => {
  it('exits one level up and ends as the task says', async () => {
    fakeServer()
    await draw(step, { path: '/settings/transcoding/workers/add/start' })
    expect(exit().textContent).toContain('Exit to Transcoding')
    await draw(done, { path: '/settings/transcoding/workers/add/ready' })
    expect(footer()).toEqual(['Open Transcoding'])
  })
})
