// @vitest-environment happy-dom
import { useSearch } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../../api/schema'
import { answer, holdClock, itsOwn, MIN, noTuner } from '../../../testing/household'
import { draw, fakeServer, json, person, press, settle } from '../../../testing/press'
import { validateStatsSearch } from '../shared'
import { Stats } from '../Stats'

type Reply = components['schemas']['StatsLiveTVOutputBody']

const GB = 1024 ** 3
const tuner = { '/api/live-tv/capabilities': { enabled: true, allowed: true, recording: true } }
const channel = (number: string, name: string, viewings: number, minutes: number, refused = 0, lastDay?: string) => ({ number, name, viewings, playedMs: minutes * MIN, refused, lastDay })
const day = (day: string, viewings: number, minutes: number, refused = 0) => ({ day, viewings, playedMs: minutes * MIN, refused })
const month: Reply = {
  viewings: 5, playedMs: 330 * MIN, refused: 3, knownFrom: '2026-10-01', previous: { viewings: 2, playedMs: 60 * MIN, refused: 0 },
  days: [day('2026-12-21', 2, 90), day('2026-12-22', 3, 240, 2), day('2026-12-23', 0, 0, 1)],
  channels: [channel('7.1', 'Harbor 7', 3, 210, 1, '2026-12-22'), channel('4.1', 'Metro News', 2, 120, 0, '2026-12-21'), channel('24.1', 'Sports 24', 0, 0, 2)],
  recordings: { recorded: 6, deleted: 2, partial: 1, failed: 1, reasons: [{ reason: 'tuners_busy', items: 1 }], keptBytes: 12 * GB },
}

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, { ...tuner, '/api/stats/live-tv': month })
})
afterEach(() => vi.useRealTimers())

const section = (title: string) => [...document.querySelectorAll('section')].find((s) => s.querySelector('h2')?.textContent === title)
const rows = (name: string) => [...document.querySelectorAll(`table[aria-label="${name}"] tbody tr`)].map((r) => [...r.children].map((c) => c.textContent))
const views = () => [...document.querySelectorAll('nav[aria-label="Which stats"] a')].map((a) => a.textContent)

describe('Live TV in Stats', () => {
  it('has the period in figures, its days, its channels, when no tuner was free, and the recordings', async () => {
    const p = await draw(<Stats search={{ view: 'live' }} />)
    expect(server.to('GET', '/api/stats/live-tv').map((s) => s.query)).toEqual([{ days: '30' }])
    // Nothing else of Stats is read for it.
    expect(itsOwn(server).map((s) => s.path)).toEqual(['/api/stats/live-tv'])
    expect(p.words()).toContain('5 viewings · 5 h 30 min in the last 30 days')
    expect(document.querySelector('section[aria-label$="in figures"]')!.textContent).toBe([
      'Watched live5 h 30 min5 viewings1 h in the 30 days before',
      'Channels watched2Harbor 7 the most, 3 h 30 min',
      'No tuner was free3 timeswhen someone chose a channelnone in the 30 days before',
      'Recordings7and 1 that didn’t record',
    ].join(''))
    expect(p.words()).toContain('Dec 22 · 4 h')
    expect(rows('Channels')).toEqual([
      ['Harbor 77.1', '3 h 30 minNo tuner free once', '3', '1', 'Yesterday'],
      ['Metro News4.1', '2 h', '2', 'Never', 'Monday'],
      ['Sports 2424.1', 'Not watchedNo tuner free twice', '0', '2', 'Never'],
    ])
    expect(section('When no tuner was free')!.textContent).toMatch(/Today.*Once.*Yesterday.*Twice.*A recording that found none/)
    expect(section('Recordings')!.textContent).toContain('Recorded62 since deletedPart recorded1Didn’t record1')
    expect(section('Recordings')!.textContent).toContain('Recordings kept now take 12 GB.')
    expect(p.button(/^Open Recordings/).getAttribute('href')).toBe('/live-tv/recordings')
    expect(p.words()).toContain('with nobody’s name and no programs')
    expect(p.words()).not.toMatch(/undefined|NaN/)
  })

  it('has its days as a table', async () => {
    await draw(<Stats search={{ view: 'live' }} />)
    await press([...section('Each day')!.querySelectorAll('button')].find((b) => b.textContent === 'See these as a table')!)
    expect([...section('Each day')!.querySelectorAll('table tr')].map((r) => [...r.children].map((c) => c.textContent))).toEqual([
      ['Day', 'Watched live', 'Viewings', 'No tuner free'],
      ['Wed, December 23, 2026', '0 min', '0', '1'],
      ['Tue, December 22, 2026', '4 h', '3', '2'],
      ['Mon, December 21, 2026', '1 h 30 min', '2', '0'],
    ])
  })

  it('folds away the channels past the first dozen', async () => {
    answer(server, { '/api/stats/live-tv': { ...month, channels: Array.from({ length: 14 }, (_, i) => channel(`${i + 1}.1`, `Channel ${i + 1}`, 1, 60 - i, 0, '2026-12-22')) } })
    await draw(<Stats search={{ view: 'live' }} />)
    expect(rows('Channels')).toHaveLength(12)
    expect(document.querySelector('details summary')!.textContent).toBe('2 more channels')
  })

  it('is asked for by period alone: nobody and no library to pick', async () => {
    function AtAddress() {
      return <Stats search={validateStatsSearch(useSearch({ strict: false }))} />
    }
    const p = await draw(<AtAddress />, { path: '/activity/stats?view=live&user=2&library=5' })
    expect(p.words()).not.toMatch(/Person |Library \w|Time watched/)
    await press(p.button('7 days'))
    expect(server.to('GET', '/api/stats/live-tv').at(-1)!.query).toEqual({ days: '7' })
    // The person and library stay chosen for the views that have them.
    expect(p.router.state.location.search).toMatchObject({ view: 'live', user: 2, library: 5, days: 7 })
  })

  it('leaves out what there is nothing of', async () => {
    answer(server, { '/api/stats/live-tv': { ...month, refused: 0, days: [day('2026-12-22', 1, 30)], recordings: undefined, previous: undefined } })
    const p = await draw(<Stats search={{ view: 'live' }} />)
    expect(section('When no tuner was free')).toBeUndefined()
    expect(section('Recordings')).toBeUndefined()
    expect(p.words()).toContain('No tuner was freeNever')
    // With no recordings beside it, nothing points at them.
    answer(server, { '/api/stats/live-tv': { ...month, recordings: undefined } })
    await draw(<Stats search={{ view: 'live' }} />)
    expect(section('When no tuner was free')!.textContent).not.toContain('recording')
  })

  it('has the months of a long period, from the first total on', async () => {
    const days = [day('2026-10-31', 0, 0), day('2026-11-20', 1, 60), day('2026-11-21', 1, 60), day('2026-12-23', 1, 30)]
    answer(server, { '/api/stats/live-tv': { ...month, days, knownFrom: '2026-11-20' } })
    const p = await draw(<Stats search={{ view: 'live', days: 365 }} />)
    expect(p.words()).toContain('What was watched live is counted from November 20 on.')
    await press([...section('Each month')!.querySelectorAll('button')].find((b) => b.textContent === 'See these as a table')!)
    expect([...section('Each month')!.querySelectorAll('table tr')].map((r) => [...r.children].slice(0, 3).map((c) => c.textContent))).toEqual([
      ['Month', 'Watched live', 'Viewings'],
      ['December 2026', '30 min', '1'],
      ['November 2026', '2 h', '2'],
    ])
  })

  it('adds up the days no tuner was free past those named', async () => {
    answer(server, { '/api/stats/live-tv': { ...month, days: Array.from({ length: 10 }, (_, i) => day(`2026-12-${String(i + 10)}`, 1, 60, 1)) } })
    await draw(<Stats search={{ view: 'live' }} />)
    expect(section('When no tuner was free')!.textContent).toContain('And twice on 2 earlier days.')
  })

  it('keeps the last period drawn, faded and in its own words, until the next is read', async () => {
    let letGo = () => {}
    const held = new Promise<void>((done) => { letGo = done })
    server.on('GET', '/api/stats/live-tv', async ({ query }) => {
      if (query?.days === '7') await held
      return json(200, query?.days === '7' ? { ...month, viewings: 1, playedMs: 60 * MIN } : month)
    })
    function AtAddress() {
      return <Stats search={validateStatsSearch(useSearch({ strict: false }))} />
    }
    const p = await draw(<AtAddress />, { path: '/activity/stats?view=live' })
    const figures = () => document.querySelector('section[aria-label$="in figures"]')!
    expect(figures().className).not.toContain('opacity-50')
    await press(p.button('7 days'))
    expect(figures().getAttribute('aria-label')).toBe('Live TV in the last 30 days, in figures')
    expect(figures().textContent).toContain('1 h in the 30 days before')
    expect(figures().className).toContain('opacity-50')
    letGo()
    await settle()
    expect(figures().getAttribute('aria-label')).toBe('Live TV in the last 7 days, in figures')
    expect(figures().textContent).toContain('1 h in the 7 days before')
    expect(figures().className).not.toContain('opacity-50')
  })

  it('says when nothing was watched live, and from when it is counted', async () => {
    const none = { viewings: 0, playedMs: 0, refused: 0, days: [day('2026-12-23', 0, 0)], channels: [] }
    answer(server, { '/api/stats/live-tv': { ...none, knownFrom: '2026-10-01' } })
    expect((await draw(<Stats search={{ view: 'live' }} />)).words()).toContain('Nothing was watched live in the last 30 days.')
    answer(server, { '/api/stats/live-tv': { ...month, knownFrom: '2026-12-22' } })
    expect((await draw(<Stats search={{ view: 'live' }} />)).words()).toContain('What was watched live is counted from December 22 on.')
  })

  it('doesn’t call what it hasn’t counted nothing, as after an update, and still has the recordings', async () => {
    answer(server, { '/api/stats/live-tv': { viewings: 0, playedMs: 0, refused: 0, days: [day('2026-12-23', 0, 0)], channels: [], recordings: month.recordings } })
    const p = await draw(<Stats search={{ view: 'live' }} />)
    expect(p.words()).toContain('Nothing watched live has been counted yet.')
    expect(document.querySelector('section[aria-label$="in figures"]')).toBeNull()
    expect(p.words()).not.toMatch(/0 min|0 viewings/)
    expect(section('Recordings')!.textContent).toContain('Recorded6')
  })

  it('says when it couldn’t be read, and asks again', async () => {
    server.on('GET', '/api/stats/live-tv', () => json(500, { detail: 'The totals couldn’t be read.' }))
    const p = await draw(<Stats search={{ view: 'live' }} />)
    expect(p.words()).toContain('The totals couldn’t be read.')
    answer(server, { '/api/stats/live-tv': month })
    await press(p.button('Try again'))
    expect(p.words()).toContain('5 viewings')
  })

  it('is offered where there is Live TV, to admins alone', async () => {
    answer(server, { '/api/stats/cards': { plays: 0, playedMs: 0, recent: [], topShows: [], topMovies: [], topUsers: [], topDevices: [], popularShows: [], popularMovies: [], peak: {} } })
    await draw(<Stats search={{}} />)
    expect(views()).toEqual(['Watching', 'Playback', 'Library', 'Live TV'])
    answer(server, noTuner)
    await draw(<Stats search={{}} />)
    expect(views()).toEqual(['Watching', 'Playback', 'Library'])
    server.sent.length = 0
    const member = await draw(<Stats search={{ view: 'live' }} />, { auth: person(false) })
    expect(views()).toEqual(['Watching', 'Playback'])
    expect(server.to('GET', '/api/stats/live-tv')).toHaveLength(0)
    expect(member.words()).not.toContain('Watched live')
  })

  it('keeps its own button while the server hasn’t yet said it has Live TV', async () => {
    server.on('GET', '/api/live-tv/capabilities', () => new Promise(() => {}))
    await draw(<Stats search={{ view: 'live' }} />)
    expect(views()).toEqual(['Watching', 'Playback', 'Library', 'Live TV'])
  })
})
