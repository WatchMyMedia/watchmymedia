// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { QueryClient } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { act, useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { serverQuery } from '../../../api/queries'
import { WORKERS_LOOK_EVERY_MS, workersHubQuery, type JoinRequest, type Worker } from '../../../api/workers'
import { draw, fakeServer, plainHttp, press, settle, type, type Drawn } from '../../../testing/press'
import { detail, hub, RELEASE, request, VERSION, worker } from '../../../lib/workersStandIns'
import { AddWorkerFlow, JoinStartStep } from './AddWorker'
import { forgetTypedCode } from './asking'

// Add a worker pressed, against a stand-in server.

// Whether the server's events are out of reach, as each test sets it.
const events = vi.hoisted(() => ({ down: false }))
vi.mock('../../../api/events', async (actual) => ({ ...(await actual<typeof import('../../../api/events')>()), useEventsDown: () => events.down }))

let qc: QueryClient
beforeEach(() => {
  fakeServer()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: VERSION, apiLevel: 48 } as never)
})

const start = (version: string) => {
  const h = hub({ version })
  qc.setQueryData(workersHubQuery.queryKey, h)
  return draw(<JoinStartStep place="mac" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={() => {}} onPlace={() => {}} />, { path: '/settings/transcoding/workers/add/start', qc })
}

describe('Start it on a Mac', () => {
  it('a release, stamped v3.3.0, downloads its own app here and says 3.3.0', async () => {
    const page = await start(VERSION)
    const link = page.button(/^Download for Mac/) as HTMLAnchorElement
    expect(link.href).toBe(`https://github.com/WatchMyMedia/watchmymedia/releases/download/v${RELEASE}/WatchMyMedia-${RELEASE}.dmg`)
    expect(link.target).toBe('')
    expect(page.words()).toContain(`Version ${RELEASE}, the same as this server.`)
    expect(page.words()).not.toContain(VERSION)
  })

  it('a build that isn’t a release opens the download page in a tab of its own', async () => {
    const page = await start('v3.3.0-12-gabc1234')
    const link = page.button(/^Download for Mac/) as HTMLAnchorElement
    expect(link.href).toBe('https://watchmy.media/download')
    expect(link.target).toBe('_blank')
    expect(link.rel).toBe('noreferrer')
  })
})

describe('Start it with a command', () => {
  it('copies it at a plain http address too, where the browser has no clipboard for a page, and says when it couldn’t', async () => {
    const browser = plainHttp()
    const h = hub({ version: VERSION })
    qc.setQueryData(workersHubQuery.queryKey, h)
    const page = await draw(<JoinStartStep place="linux" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={() => {}} onPlace={() => {}} />, { path: '/settings/transcoding/workers/add/start', qc })
    await press(page.button('Copy'))
    expect(browser.copied).toEqual([document.querySelector('pre')!.textContent])
    expect(browser.copied[0]).toMatch(/^curl /)
    expect(page.button('Copied')).toBeTruthy()
    browser.allowed = false
    await press(page.button('Copied'))
    expect(page.button('Couldn’t copy')).toBeTruthy()
  })

  it('has it to copy again once another machine’s takes its place', async () => {
    const browser = plainHttp()
    const h = hub({ version: VERSION })
    qc.setQueryData(workersHubQuery.queryKey, h)
    function Steps() {
      const [gpu, setGpu] = useState<'dri' | 'nvidia'>('dri')
      return (
        <>
          <button type="button" onClick={() => setGpu('nvidia')}>
            Another GPU
          </button>
          <JoinStartStep place="docker" hub={h} waiting={[]} dockerGpu={gpu} onDockerGpu={() => {}} onPlace={() => {}} />
        </>
      )
    }
    const page = await draw(<Steps />, { path: '/settings/transcoding/workers/add/start', qc })
    await press(page.button('Copy'))
    expect(page.button('Copied')).toBeTruthy()
    await press(page.button('Another GPU'))
    expect(page.maybeButton('Copied')).toBeUndefined()
    browser.allowed = false
    await press(page.button('Copy'))
    expect(browser.copied).toHaveLength(1)
    expect(page.button('Couldn’t copy')).toBeTruthy()
  })
})

/** The flow at its own address, as the router gives it the step. */
function Flow() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return <AddWorkerFlow step={path.split('/')[5]} />
}

/** The flow inside Settings: Transcoding's hub is another page, so leaving the flow ends it. */
function App() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return path.startsWith('/settings/transcoding/workers/add') ? <Flow /> : <p>Transcoding</p>
}

/** A stand-in server for joining by approval; `state` changes as the real one's does, and `changed` is its event. */
function joining() {
  const s = fakeServer()
  const state = { requests: [] as JoinRequest[], workers: [worker('node-a')] as Worker[] }
  s.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub(state) }))
  s.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
  s.on('POST', '/api/settings/workers/requests/{id}/approve', ({ params, body }) => {
    const r = state.requests.find((q) => q.id === params.id)
    if (!r) return { status: 404, body: { title: 'Not Found', status: 404 } }
    if ((body as { code: string }).code !== '7KQ2') return { status: 422, body: { type: 'https://watchmy.media/problems/wrong-code', title: 'Unprocessable Entity', status: 422 } }
    state.requests = state.requests.filter((q) => q !== r)
    const w = worker(r.name, { ownKey: true, keyId: 30, install: 'deb', joined: false, state: 'not_answering', capabilities: undefined })
    state.workers = [...state.workers, w]
    return { status: 200, body: w }
  })
  s.on('POST', '/api/settings/workers/requests/{id}/turn-away', ({ params }) => {
    state.requests = state.requests.filter((q) => q.id !== params.id)
    return { status: 204 }
  })
  return { ...s, state }
}

async function changed(d: Drawn) {
  await act(async () => { await d.qc.invalidateQueries({ queryKey: ['workers'] }) })
  await settle()
}

async function toStart(): Promise<Drawn> {
  const d = await draw(<Flow />, { path: '/settings/transcoding/workers/add/where' })
  await press(d.input(/^Linux ?One command/))
  await press(d.button('Show how to start it'))
  expect(d.path()).toBe('/settings/transcoding/workers/add/start')
  return d
}

describe('Add a worker, joined by approval', () => {
  afterEach(() => {
    forgetTypedCode()
    sessionStorage.clear()
  })

  it('moves on to Approve it when the machine asks, and approves it with the code typed from it', async () => {
    const s = joining()
    const d = await toStart()
    s.state.requests = [request()]
    await changed(d)
    expect(d.path()).toBe('/settings/transcoding/workers/add/approve')
    const field = d.input(/^Code nas-box shows/)
    // The code is kept as the machine writes it: upper case, without spaces or dashes, four characters.
    await type(field, '7k-q 2x')
    expect(field.value).toBe('7KQ2')
    await press(d.button(/^Approve nas-box/))
    expect(s.to('POST', '/api/settings/workers/requests/r1/approve').map((x) => x.body)).toEqual([{ code: '7KQ2' }])
    expect(d.path()).toBe('/settings/transcoding/workers/add/ready')
  })

  it('a second machine asking keeps what was typed for the first', async () => {
    const s = joining()
    const d = await toStart()
    s.state.requests = [request()]
    await changed(d)
    await type(d.input(/^Code nas-box shows/), '7KQ')
    s.state.requests = [...s.state.requests, request({ id: 'r3', name: 'garage-box', askedAt: new Date().toISOString() })]
    await changed(d)
    expect(d.words()).toContain('2 machines asked')
    // In the list, the first machine's field is open with its code.
    expect(d.input(/^Code nas-box shows/).value).toBe('7KQ')
  })

  it('a request that goes stays said on Approve it, not dropped back to Start it with nothing said', async () => {
    const s = joining()
    const d = await toStart()
    s.state.requests = [request()]
    await changed(d)
    s.state.requests = []
    await changed(d)
    expect(d.path()).toBe('/settings/transcoding/workers/add/approve')
    expect(d.words()).toContain('No machine is asking now')
    expect(d.words()).toContain('nas-box stopped asking')
    await press(d.button('Back'))
    expect(d.path()).toBe('/settings/transcoding/workers/add/start')
  })

  it('turning it away says so in its place, with Undo', async () => {
    const s = joining()
    const d = await toStart()
    s.state.requests = [request()]
    await changed(d)
    await press(d.button('Turn it away'))
    expect(s.to('POST', '/api/settings/workers/requests/r1/turn-away')).toHaveLength(1)
    expect(d.path()).toBe('/settings/transcoding/workers/add/approve')
    expect(d.words()).toContain('nas-box was turned away')
    expect(d.button('Undo')).toBeTruthy()
  })
})

describe('Add a worker, for the keyboard and a screen reader', () => {
  afterEach(() => {
    forgetTypedCode()
    sessionStorage.clear()
  })

  it('each step’s heading has focus when the step changes, though each step draws a frame of its own, unless its field takes it', async () => {
    const s = joining()
    const d = await toStart()
    expect(document.activeElement?.tagName).toBe('H2')
    expect(document.activeElement?.textContent).toBe('Start it on the Linux machine')
    // Waiting is said as it changes.
    expect(document.querySelector('[role=status]')?.textContent).toContain('Waiting for a machine to ask')
    s.state.requests = [request()]
    await changed(d)
    // Approve it's code field takes focus as it is drawn, and keeps it.
    expect(document.activeElement).toBe(d.input(/^Code nas-box shows/))
    await press(d.button('Back'))
    expect(document.activeElement?.textContent).toBe('Start it on the Linux machine')
  })

  it('opening the flow afresh moves no focus', async () => {
    joining()
    await draw(<Flow />, { path: '/settings/transcoding/workers/add/where' })
    expect(document.activeElement).toBe(document.body)
  })

  it('a joined worker’s checks are named by its name, spaces and all', async () => {
    const s = joining()
    const d = await toStart()
    s.state.requests = [request({ name: 'Study nas box' })]
    await changed(d)
    await type(d.input(/^Code Study nas box shows/), '7KQ2')
    await press(d.button(/^Approve Study nas box/))
    // It joins and tests itself, and finds no GPU: its checks show.
    s.state.workers = [worker('node-a'), worker('Study nas box', { ownKey: true, keyId: 30, install: 'deb', state: 'no_gpu' })]
    await changed(d)
    const section = document.querySelector('section[aria-labelledby]')!
    expect(document.getElementById(section.getAttribute('aria-labelledby')!)?.textContent).toBe('Study nas box')
  })
})

describe('Add a worker’s state', () => {
  afterEach(() => {
    forgetTypedCode()
    sessionStorage.clear()
    events.down = false
  })

  it('a reload of the tab stays on its step; opened afresh, it starts afresh', async () => {
    joining()
    await toStart()
    // The tab is reloaded: a new page, the same address and the same tab.
    const again = await draw(<Flow />, { path: '/settings/transcoding/workers/add/start', reload: true })
    expect(again.path()).toBe('/settings/transcoding/workers/add/start')
    expect(again.words()).toContain('Start it on the Linux machine')
    const afresh = await draw(<Flow />, { path: '/settings/transcoding/workers/add' })
    expect(afresh.path()).toBe('/settings/transcoding/workers/add/where')
    expect((afresh.input(/^Linux ?One command/)).checked).toBe(false)
  })

  it('leaving keeps nothing: Exit, and Exit and check later once approved', async () => {
    const s = joining()
    const d = await draw(<App />, { path: '/settings/transcoding/workers/add/where' })
    await press(d.input(/^Linux ?One command/))
    await press(d.button('Show how to start it'))
    expect(sessionStorage.getItem('wmm.addWorker')).not.toBeNull()
    await press(d.button(/^Exit/))
    expect(d.path()).toBe('/settings/transcoding')
    expect(sessionStorage.getItem('wmm.addWorker')).toBeNull()

    const again = await draw(<App />, { path: '/settings/transcoding/workers/add/where' })
    await press(again.input(/^Linux ?One command/))
    await press(again.button('Show how to start it'))
    s.state.requests = [request()]
    await changed(again)
    await type(again.input(/^Code nas-box shows/), '7KQ2')
    await press(again.button(/^Approve nas-box/))
    expect(again.path()).toBe('/settings/transcoding/workers/add/ready')
    expect(JSON.parse(sessionStorage.getItem('wmm.addWorker')!)).toMatchObject({ approved: 'nas-box' })
    await press(again.button('Exit and check later'))
    expect(again.path()).toBe('/settings/transcoding')
    expect(sessionStorage.getItem('wmm.addWorker')).toBeNull()
  })

  it('Ready opened again for a worker removed or renamed since goes back to Start it, and says so', async () => {
    const s = joining()
    s.on('GET', '/api/settings/workers/{name}', () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
    sessionStorage.setItem('wmm.addWorker', JSON.stringify({ place: 'linux', seen: { requests: [], keys: [] }, approved: 'nas-box', dockerGpu: 'dri' }))
    const d = await draw(<Flow />, { path: '/settings/transcoding/workers/add/ready' })
    expect(d.path()).toBe('/settings/transcoding/workers/add/start')
    expect(d.words()).toContain('nas-box isn’t on this server now')
    expect(d.words()).toContain('It was removed or renamed since it was approved. To add a machine, start it again.')
    expect(JSON.parse(sessionStorage.getItem('wmm.addWorker')!)).toMatchObject({ approved: null })
  })

  it('opened afresh on a Mac, A Mac starts chosen; on Linux, nothing is', async () => {
    joining()
    const was = navigator.userAgent
    const ua = (value: string) => Object.defineProperty(navigator, 'userAgent', { value, configurable: true })
    try {
      ua('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15')
      const mac = await draw(<Flow />, { path: '/settings/transcoding/workers/add' })
      expect(mac.path()).toBe('/settings/transcoding/workers/add/where')
      expect(mac.input(/^A Mac/).checked).toBe(true)
      await press(mac.button(/^Show how to start it/))
      expect(mac.path()).toBe('/settings/transcoding/workers/add/start')
      expect(mac.words()).toContain('Start it on the Mac')
      sessionStorage.clear()
      ua('Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0')
      const linux = await draw(<Flow />, { path: '/settings/transcoding/workers/add' })
      expect([...document.querySelectorAll<HTMLInputElement>('input[name=worker-place]')].some((i) => i.checked)).toBe(false)
      expect(linux.words()).toContain('Choose where it runs.')
    } finally {
      ua(was)
    }
  })

  it('with the server’s events heard, Start it and Ready wait for them and never look by themselves', async () => {
    const s = joining()
    s.on('GET', '/api/settings/workers/{name}', ({ params }) => ({ status: 200, body: detail(params.name, { joined: false, state: 'not_answering', ownKey: true }) }))
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'], shouldAdvanceTime: true })
    try {
      const d = await toStart()
      const reads = (path: string) => s.to('GET', path).length
      const hubReads = reads('/api/settings/workers')
      await act(async () => { await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS * 3) })
      expect(reads('/api/settings/workers')).toBe(hubReads)
      s.state.requests = [request()]
      await changed(d)
      await type(d.input(/^Code nas-box shows/), '7KQ2')
      await press(d.button(/^Approve nas-box/))
      expect(d.path()).toBe('/settings/transcoding/workers/add/ready')
      const workerReads = reads('/api/settings/workers/nas-box')
      await act(async () => { await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS * 3) })
      expect(reads('/api/settings/workers/nas-box')).toBe(workerReads)
    } finally {
      vi.useRealTimers()
    }
  })

  it('with the server’s events out of reach, Start it and Ready look every few seconds by themselves', async () => {
    const s = joining()
    s.on('GET', '/api/settings/workers/{name}', ({ params }) => ({ status: 200, body: detail(params.name, { joined: false, state: 'not_answering', ownKey: true }) }))
    events.down = true
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'], shouldAdvanceTime: true })
    try {
      const d = await toStart()
      // The machine asks, and no event says so: the page finds it within a look.
      s.state.requests = [request()]
      await act(async () => { await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS) })
      await settle()
      expect(d.path()).toBe('/settings/transcoding/workers/add/approve')
      await type(d.input(/^Code nas-box shows/), '7KQ2')
      await press(d.button(/^Approve nas-box/))
      expect(d.path()).toBe('/settings/transcoding/workers/add/ready')
      expect(d.words()).toContain('This page can’t hear from the server just now, so it looks every few seconds.')
      const workerReads = s.to('GET', '/api/settings/workers/nas-box').length
      await act(async () => { await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS) })
      expect(s.to('GET', '/api/settings/workers/nas-box').length).toBe(workerReads + 1)
    } finally {
      vi.useRealTimers()
    }
  })

  it('with the server’s events out of reach, Start it says it looks for itself, and Look again looks now', async () => {
    const s = joining()
    events.down = true
    const d = await toStart()
    expect(d.words()).toContain('This page can’t hear from the server just now, so it looks every few seconds.')
    s.state.requests = [request()]
    const before = s.to('GET', '/api/settings/workers').length
    await press(d.button('Look again'))
    expect(s.to('GET', '/api/settings/workers').length).toBeGreaterThan(before)
    expect(d.path()).toBe('/settings/transcoding/workers/add/approve')
  })
})
