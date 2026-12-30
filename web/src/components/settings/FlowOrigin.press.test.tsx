// @vitest-environment happy-dom
import { act } from 'react'
import { describe, expect, it } from 'vitest'
import recorded from '../../lib/features.replies.json'
import { settingsCrumbs } from '../../lib/settingsRoutes'
import { draw, fakeServer, press } from '../../testing/press'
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
