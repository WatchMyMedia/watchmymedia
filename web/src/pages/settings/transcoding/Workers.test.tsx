import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { liveActivityQuery } from '../../../api/activity'
import { librariesQuery, liveTVCapabilitiesQuery, serverQuery } from '../../../api/queries'
import { settingsQuery, trickplayQuery } from '../../../api/settings'
import { workerQuery, workersHubQuery, type WorkersHub } from '../../../api/workers'
import { AuthContext, type AuthContextValue } from '../../../authContext'
import { shouldAskToLeave } from '../../../lib/drafts'
import { draftChanged, fileRequest, startDraft, type HeldKey } from '../../../lib/workers'
import { COMMANDS, detail, emptyHub, hub, key, macRequest, macWorker, made, noGpu, NOW, RELEASE, request, VERSION, worker } from '../../../lib/workersStandIns'
import { NowPlaying } from '../../activity/NowPlaying'
import { TranscodingSettings } from '../Transcoding'
import { AddWorkerFlow, ApproveStep, CheckStep, JoinReadyStep, JoinStartStep, ReadyStep, StartStep, WhereStep } from './AddWorker'
import { ApproveWorkerPage } from './Approve'
import { TranscodingHub } from './Hub'
import { WorkerPage } from './Worker'
import { loadNameLike } from './useNameLike'
import { RevokeKeyDialog } from './Workers'

// Transcoding with workers, drawn from stand-in replies put in the cache
// before drawing: the page with none, with some and when none can convert;
// each step of Add a worker; a worker's page; revoking a key; and Activity.

let qc: QueryClient
// Drawn as HTML at once, the page can't wait for the look-alike rules: they are loaded first.
beforeAll(async () => {
  await loadNameLike()
})

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: VERSION, apiLevel: 47 } as never)
  qc.setQueryData(settingsQuery.queryKey, {
    hwaccel: 'auto', capabilities: hub().server.capabilities, hardwareDiagnostics: [],
    trickplay: { enabled: true, files: 10, done: 10, failed: 0, pending: 0, bytes: 1024, running: false },
    upload: { configuredBps: 0, reservedBps: 0, deliveredBps: 0, enforcing: false, deliveredBytes: 0, pacedBytes: 0, waitNanos: 0, activeViews: 0, activeDownloads: 0, generation: 1, policyRevision: 1 },
    storage: { temporaryBytes: 0, temporaryFiles: 0, freeBytes: 1e11, maxCacheBytes: 4e9, maxSessionBytes: 5e8, minFreeBytes: 1e9, eventAheadMs: 32000, eventKeepBehindMs: 32000, scanComplete: true },
  } as never)
  qc.setQueryData(trickplayQuery.queryKey, { enabled: true, files: 10, done: 10, failed: 0, pending: 0, bytes: 1024, running: false } as never)
  qc.setQueryData(librariesQuery.queryKey, { items: [{ id: 1, name: 'Films', type: 'movie', path: '/media/films', folders: [{ id: 1, path: '/media/films' }] }] } as never)
})
afterEach(() => vi.useRealTimers())

const person = (admin: boolean, away = false) =>
  ({ status: 'ready', user: { id: admin ? 1 : 2, name: admin ? 'Robin' : 'Sam', isAdmin: admin }, adminAllowed: admin, onAdminNetwork: !away, refresh: async () => {} }) as unknown as AuthContextValue

async function draw(node: ReactNode, { admin = true, away = false, path = '/settings/transcoding' } = {}): Promise<string> {
  const router = createRouter({ routeTree: createRootRoute({ component: () => node }), history: createMemoryHistory({ initialEntries: [path] }) })
  await router.load()
  return renderToStaticMarkup(
    <AuthContext.Provider value={person(admin, away)}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
}

// What a machine stated is set apart in <bdi> inside a sentence, so it adds no space.
const text = (html: string) => html.replace(/<\/?bdi[^>]*>/g, '').replace(/<[^>]+>/g, ' ').replace(/&#x27;/g, '\'').replace(/&amp;/g, '&').replace(/&quot;/g, '"').replace(/\s+/g, ' ').trim()

async function hubPage(h: WorkersHub, away = false) {
  qc.setQueryData(workersHubQuery.queryKey, h)
  const html = await draw(<TranscodingHub />, { away })
  return { html, words: text(html) }
}

describe('the Transcoding page', () => {
  it('with no workers: the page as it was, and one section to add a worker', async () => {
    const { html, words } = await hubPage(emptyHub())
    expect(words).toContain('No workers yet')
    expect(words).toContain('Add a worker')
    expect(words).toContain('How workers work')
    expect(words).toContain('Encoder')
    expect(words).not.toContain('Which machine takes a play')
    expect(words).not.toContain('Worker keys')
    expect(html).toContain('data-setting="workers"')
  })

  it('with workers: how things stand, each machine, the three choices and the keys', async () => {
    const { html, words } = await hubPage(hub({ workers: [worker('node-a', { used: 1 }), worker('node-b'), noGpu('node-c')] }))
    expect(words).toContain('This server and 2 workers can convert 8 plays at once')
    expect(words).toContain('2 are converting now. node-c can’t use its GPU yet.')
    // The names the banner gives are the workers' own: set apart.
    expect(html).toContain('2 are converting now. <bdi class="[overflow-wrap:anywhere]">node-c</bdi> can’t use its GPU yet.')
    expect(words).toContain('Where video is converted')
    expect(words).toContain('This server')
    for (const name of ['node-a', 'node-b', 'node-c']) expect(html).toContain(`href="/settings/transcoding/workers/${name}"`)
    expect(words).toContain('Quick Sync · 4K, HEVC, HDR')
    expect(words).toContain('Not used yet')
    expect(words).toContain('1 of 3 at once')
    for (const choice of ['Workers first', 'This server first', 'Workers only']) expect(words).toContain(choice)
    expect(words).toContain('Saves when you choose. Plays already going stay where they are.')
    expect(words).toContain('Cluster')
    expect(words).toContain('Made 12 December · 2 workers joined with it')
    expect(words).toContain('Revoke…')
    for (const id of ['workers', 'worker-placement', 'worker-keys']) expect(html).toContain(`data-setting="${id}"`)
  })

  it('placement set in the configuration: the choices are off, with the reason', async () => {
    const { html, words } = await hubPage(hub({ placementFromConfig: true }))
    expect(words).toContain('Set in the server’s configuration (workers.placement)')
    expect((html.match(/type="radio"[^>]*disabled/g) ?? []).length + (html.match(/disabled=""[^>]*type="radio"/g) ?? []).length).toBe(3)
  })

  it('when nothing can convert: what still works, the fix as a button, and each worker its own fault', async () => {
    const h = hub({
      placement: 'workers_only',
      server: { ...hub().server, converts: false, used: 0 },
      workers: [worker('node-a', { state: 'needs_update', version: '3.2.2' }), noGpu('node-b'), worker('node-c', { state: 'not_answering', joined: false, lastSeen: '2026-12-18T18:00:00Z' })],
    })
    const { words } = await hubPage(h)
    expect(words).toContain('No machine can convert video right now')
    expect(words).toContain('Plays that need converting are turned away as busy. Plays that don’t need it still work.')
    expect(words).toContain('Let this server convert too')
    expect(words).toContain('It runs 3.2.2 and this server runs 3.3.0. Update it to 3.3.0 and it takes plays again.')
    expect(words).toContain('Its GPU can’t be used')
    expect(words).toContain('Last heard from 2 h ago. If you stopped it yourself, there is nothing to fix.')
  })

  it('keeps members out, and asks nothing for them', async () => {
    qc.setQueryData(workersHubQuery.queryKey, hub())
    const html = await draw(<TranscodingSettings />, { admin: false })
    expect(text(html)).toContain('Only admins can change the server’s settings.')
    expect(text(html)).not.toContain('Where video is converted')
    expect(text(html)).not.toContain('node-a')
  })
})

describe('machines asking to join', () => {
  it('each with its name, system and address, Approve… and Turn away, and the note; never its code', async () => {
    const { html, words } = await hubPage(hub({ requests: [request({ askedAt: '2026-12-18T19:58:00Z' }), macRequest({ askedAt: '2026-12-18T20:00:00Z' })] }))
    expect(words).toContain('2 machines are asking to help')
    // What the machine states, then when it asked and, after the page's own word, the address the server saw.
    expect(words).toContain('nas-box Linux · Intel N100 · asked 2 minutes ago from 192.0.2.31')
    expect(words).toContain('Robin’s Mac mini Mac mini with M4 · asked just now from 192.0.2.23')
    expect(html).toContain('<bdi>Linux · Intel N100</bdi>')
    expect(html).toMatch(/title="nas-box" class="line-clamp-2[^"]*"><bdi>nas-box<\/bdi>/)
    // The admin types the code from the machine, so the page never shows it.
    expect(html).not.toContain('7KQ2')
    expect(html).not.toContain('4F7K')
    expect(words.match(/Approve…/g)?.length).toBe(2)
    expect(words).toContain('Turn away')
    expect(words).toContain('Approve asks for the code the machine shows, so only one you started can join. Requests come only from this network and go away after 10 minutes; Turn away keeps that machine from asking again for a day.')
    // Above the machines that convert.
    expect(words.indexOf('machines are asking')).toBeLessThan(words.indexOf('Where video is converted'))
  })

  it('warns when a machine asks under a worker’s name, as one set up again does', async () => {
    const { words } = await hubPage(hub({ workers: [worker('nas-box'), worker('node-b')], requests: [request({ name: 'nas-box 2' })] }))
    expect(words).toContain('A worker is already called nas-box. If this is that machine set up again, remove the old one once this one joins')
    expect((await hubPage(hub({ requests: [request()] }))).words).not.toContain('A worker is already called')
  })

  it('on an empty hub too, and none asking draws nothing', async () => {
    expect((await hubPage({ ...emptyHub(), requests: [request()] })).words).toContain('1 machine is asking to help')
    expect((await hubPage(hub())).words).not.toContain('asking to help')
  })

  it('away from home, neither Approve… nor Turn away asks yet: the Approve beside the code does', async () => {
    const { html } = await hubPage(hub({ requests: [request()] }), true)
    expect(html).not.toMatch(/Approve…<span class="sr-only">/)
    expect(html).not.toMatch(/Turn away<span class="sr-only">/)
  })

  it('a ready Mac or PC says it runs the app', async () => {
    expect((await hubPage(hub({ workers: [macWorker()] }))).words).toContain('the WatchMyMedia app')
  })
})

describe('the approval page', () => {
  const ID = '0a1b2c3d4e5f6789'
  const at = (query = '') => `/settings/transcoding/approve?request=${ID}${query}`
  const asking = (r = macRequest({ id: ID }), workers = [worker('node-a')]) => qc.setQueryData(workersHubQuery.queryKey, hub({ requests: [r], workers }))

  it('from the machine’s own app: the machine named, never “this Mac”, that approving lets it in alone, Approve and Not now; no code shown or typed, and Turn away is on Transcoding', async () => {
    asking()
    const html = await draw(<ApproveWorkerPage />, { path: at('&from=app') })
    const words = text(html)
    expect(words).toContain('Let Robin’s Mac mini convert for Lantern House?')
    expect(words).toContain('It can’t see accounts or change settings.')
    expect(words).toMatch(/Robin’s Mac mini Mac mini with M4 · asked at \d{1,2}:00( [AP]M)? from 192\.0\.2\.23/)
    expect(words).toContain('Approving here lets in Robin’s Mac mini and no other: the WatchMyMedia app on it finishes the approval.')
    expect(html).not.toContain('aria-label="Code')
    expect(words).not.toMatch(/code matches/i)
    expect(html).not.toContain('<input')
    expect(words).not.toContain('Turn it away')
    expect(words).toContain('Signed in as Robin, an admin. The Mac gets its own key; your password stays with the server.')
    // The link can be opened on another machine: nothing says "this Mac".
    expect(words).not.toMatch(/this Mac|this PC/)
    expect(words).toContain('Not now')
    expect(words).toContain('Approve')
  })

  it('any other link: the machine named, never “this Mac”, and its code typed from an empty field', async () => {
    asking()
    const html = await draw(<ApproveWorkerPage />, { path: at() })
    const words = text(html)
    expect(words).toContain('Let Robin’s Mac mini convert for Lantern House?')
    expect(words).not.toMatch(/this Mac|this PC/)
    expect(words).toMatch(/Robin’s Mac mini Mac mini with M4 · asked at \d{1,2}:00( [AP]M)? from 192\.0\.2\.23/)
    expect(words).toContain('Type the code Robin’s Mac mini shows to approve it. A link alone can’t approve a machine.')
    expect(words).toContain('Code Robin’s Mac mini shows')
    expect(words).toContain('In the WatchMyMedia app on that Mac.')
    expect(html).toMatch(/<input[^>]*value=""/)
    expect(words).toContain('Robin’s Mac mini gets its own key; your password stays with the server.')
    expect(words).not.toContain('Turn it away')
  })

  it('warns when the machine asks under a worker’s name', async () => {
    asking(macRequest({ id: ID, name: 'Robin’s Mac mini 2' }), [macWorker()])
    expect(text(await draw(<ApproveWorkerPage />, { path: at() }))).toContain('A worker is already called Robin’s Mac mini.')
  })

  it('away from home, Approve says it asks for the password', async () => {
    asking(request({ id: ID }))
    const words = text(await draw(<ApproveWorkerPage />, { path: at(), away: true }))
    expect(words).toContain('Let nas-box convert for Lantern House?')
    expect(words).toContain('Away from home, this asks for your password.')
  })

  it('a request no longer asking, and a link that names none, send to Transcoding', async () => {
    qc.setQueryData(workersHubQuery.queryKey, hub({ requests: [macRequest({ id: 'ffffffffffffffff' })] }))
    const gone = text(await draw(<ApproveWorkerPage />, { path: at() }))
    expect(gone).toContain('That machine is no longer asking')
    expect(gone).toContain('A request goes away after 10 minutes')
    expect(gone).toContain('Open Transcoding')
    for (const path of ['/settings/transcoding/approve', '/settings/transcoding/approve?request=r2']) {
      expect(text(await draw(<ApproveWorkerPage />, { path }))).toContain('This link names no machine')
    }
  })

  it('someone who isn’t an admin is offered a sign-in as someone else, and nothing is asked', async () => {
    const words = text(await draw(<ApproveWorkerPage />, { admin: false, path: at() }))
    expect(words).toContain('Only an admin can approve a worker')
    expect(words).toContain('You’re signed in as Sam.')
    expect(words).toContain('Sign in as someone else')
    expect(qc.getQueryState(workersHubQuery.queryKey)).toBeUndefined()
  })
})

describe('revoking a key', () => {
  it('says what stops, changes and stays, with the real counts', async () => {
    const words = text(await draw(<RevokeKeyDialog k={key({ plays: 2, limit: 6 })} hub={hub()} onClose={() => {}} />))
    expect(words).toContain('Revoke the key Cluster?')
    expect(words).toContain('Stops node-a and node-b stop converting for this server. 2 plays are converting on them now.')
    expect(words).toContain('Changes This server and its workers convert 8 plays at once. This server alone converts 2.')
    expect(words).toContain('Stays Each worker’s name and its settings')
    expect(words).toContain('Keep the key')
    expect(words).toContain('Revoke the key')
    expect(words).not.toContain('Away from home, this asks for your password.')
  })

  it('away from home: marked as asking for the password', async () => {
    const words = text(await draw(<RevokeKeyDialog k={key()} hub={hub()} onClose={() => {}} />, { away: true }))
    expect(words).toContain('Away from home, this asks for your password.')
  })
})

describe('Add a worker', () => {
  const base = '/settings/transcoding/workers/add'
  const h = hub()
  const first = startDraft(h)
  const m = made()
  const held: HeldKey = { key: m.key, info: m.info, file: m.file, request: fileRequest(first, []) }
  const noop = () => {}

  it('step 1 is a draft: making the key is marked when it asks for the password', async () => {
    const home = text(await draw(<WhereStep hub={h} place="kubernetes" draft={first} first={first} folders={['/media/films']} held={null} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where` }))
    expect(home).toContain('Where will the worker run?')
    expect(home).toContain('Make the key and show the setup')
    expect(home).toContain('http://192.0.2.10:27587')
    expect(home).not.toContain('asks for your password')
    const away = text(await draw(<WhereStep hub={h} place="kubernetes" draft={first} first={first} folders={[]} held={null} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where`, away: true }))
    expect(away).toContain('asks for your password')
    expect(away).toContain('Away from home, this asks for your password.')
  })

  it('leaving step 1 asks first once the draft changed, and moving between steps never does', () => {
    expect(draftChanged(first, first)).toBe(false)
    expect(shouldAskToLeave(draftChanged({ ...first, gpu: 'amd' }, first), `${base}/where`, '/settings/transcoding', base)).toBe(true)
    expect(shouldAskToLeave(draftChanged({ ...first, gpu: 'amd' }, first), `${base}/where`, `${base}/start`, base)).toBe(false)
    expect(shouldAskToLeave(draftChanged(first, first), `${base}/where`, '/settings/transcoding', base)).toBe(false)
  })

  it('back on step 1 after the key is made: the key stays, and the button shows the setup again', async () => {
    const words = text(await draw(<WhereStep hub={h} place="kubernetes" draft={first} first={first} folders={[]} held={held} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where` }))
    expect(words).toContain('The key Cluster 2 is made')
    expect(words).toContain('Going back doesn’t undo it.')
    expect(words).toContain('Show the setup')
    expect(words).not.toContain('Make the key and show the setup')
  })

  it('step 2 shows the file with the key once, Copy where the browser has a clipboard, Download, the command and Back', async () => {
    const html = await draw(<StartStep held={held} hub={h} draft={first} onDraft={noop} onHeld={noop} folders={[]} />, { path: `${base}/start` })
    const words = text(html)
    expect(words).toContain('Start the worker on your cluster')
    expect(words).toContain('The key is in this file, and it is shown only now')
    expect(words).toContain('watchmymedia-workers.yaml')
    expect(words).toContain('wmw_standinstandinstandinstandin')
    expect(words).toContain('Download')
    expect(words).toContain('kubectl apply -f watchmymedia-workers.yaml')
    expect(words).toContain('Look for the workers')
    expect(words).toContain('My cluster doesn’t have the plugin')
    expect(words).toContain('Back')
  })

  it('opened afresh, as after Exit, the key is gone: no step shows it', async () => {
    qc.setQueryData(workersHubQuery.queryKey, h)
    for (const step of ['start', 'check', 'ready']) {
      const words = text(await draw(<AddWorkerFlow step={step} />, { path: `${base}/${step}` }))
      expect(words).not.toContain('wmw_')
      expect(words).not.toContain('The key is in this file')
      expect(words).toContain('Add a worker')
    }
  })

  it('keeps members out, and asks nothing for them', async () => {
    const words = text(await draw(<AddWorkerFlow step="where" />, { admin: false, path: `${base}/where` }))
    expect(words).toContain('Only admins can change the server’s settings.')
    expect(words).not.toContain('Where will the worker run?')
    expect(qc.getQueryState(workersHubQuery.queryKey)).toBeUndefined()
  })

  it('step 3 keeps looking, and after two minutes names the usual reasons with their commands', async () => {
    qc.setQueryData(workersHubQuery.queryKey, h)
    const soon = text(await draw(<CheckStep held={held} since={NOW.getTime() - 30_000} onLooking={noop} onFinish={noop} />, { path: `${base}/check` }))
    expect(soon).toContain('Looking for workers')
    expect(soon).toContain('Waiting for a machine started with the key Cluster 2')
    expect(soon).toContain('Under a minute so far.')
    expect(soon).not.toContain('Nothing has joined yet')
    expect(soon).toContain('Exit and check later')
    const later = text(await draw(<CheckStep held={held} since={NOW.getTime() - 130_000} onLooking={noop} onFinish={noop} />, { path: `${base}/check` }))
    expect(later).toContain('2 minutes so far.')
    expect(later).toContain('Nothing has joined yet')
    expect(later).toContain('kubectl get pods -l app=watchmymedia-worker')
    expect(later).toContain('kubectl logs ds/watchmymedia-worker')
    expect(later).toContain('See the file again')
  })

  it('step 3 lists workers as they join, folds the same results, and offers the fix for a GPU it can’t open', async () => {
    qc.setQueryData(workersHubQuery.queryKey, hub({ workers: [worker('node-a'), worker('node-b', { keyId: 2 }), worker('node-c', { keyId: 2 }), noGpu('node-d', { keyId: 2 })] }))
    const words = text(await draw(<CheckStep held={held} since={NOW.getTime()} onLooking={noop} onFinish={noop} />, { path: `${base}/check` }))
    expect(words).toContain('3 workers joined')
    expect(words).toContain('Two are ready and one needs a fix.')
    expect(words).not.toContain('node-a')
    expect(words).toContain('All 3 checks passed, with the same results as node-b.')
    expect(words).toContain('Show checks')
    expect(words).toContain('The worker reported: no render node in /dev/dri')
    expect(words).toContain('Test node-d again')
    expect(words).toContain('use node-d without a GPU')
    expect(words).toContain('node-d stays in the list, so you can fix it later.')
    expect(words).toContain('Finish with 2 workers')
  })

  it('step 1 offers six places; a machine of its own needs no key, so nothing asks for the password', async () => {
    const none = text(await draw(<WhereStep hub={h} place={null} draft={first} first={first} folders={[]} held={null} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where`, away: true }))
    for (const p of ['A Mac', 'A Windows PC', 'Linux', 'Docker', 'Docker Compose', 'Kubernetes']) expect(none).toContain(p)
    expect(none).toContain('Step 1 of 4')
    expect(none).toContain('3 Approve it asks for your password 4 Ready')
    expect(none).toContain('Choose where it runs.')
    expect(none).not.toContain('Address the worker uses')
    const docker = text(await draw(<WhereStep hub={h} place="docker" draft={first} first={first} folders={[]} held={null} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where`, away: true }))
    expect(docker).toContain('Show how to start it')
    expect(docker).toContain('Approved once')
    expect(docker).not.toContain('Name for its key')
    expect(docker).not.toContain('Away from home, this asks for your password.')
  })

  it('step 1 for Docker Compose: a key in its file, as for a cluster', async () => {
    const compose = { ...first, start: 'docker' as const, compose: true, name: 'Docker' }
    const words = text(await draw(<WhereStep hub={h} place="compose" draft={compose} first={compose} folders={[]} held={null} onPlace={noop} onStart={noop} onChange={noop} onHeld={noop} />, { path: `${base}/where`, away: true }))
    expect(words).toContain('Name for its key')
    expect(words).toContain('Make the key and show the setup')
    expect(words).toContain('This server’s address as the worker’s machine reaches it.')
    expect(words).toContain('3 Check it')
    expect(fileRequest(compose, []).how).toBe('compose')
  })

  it('step 2 on a Mac: this server’s version of the app, three things, and waiting for it to ask', async () => {
    const words = text(await draw(<JoinStartStep place="mac" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
    expect(words).toContain('Start it on the Mac')
    expect(words).toContain(`Version ${RELEASE}, the same as this server.`)
    expect(words).toContain('Download for Mac')
    expect(words).toContain('Open it and choose Help my server convert video')
    expect(words).toContain('Then pick Lantern House.')
    expect(words).toContain('Waiting for a Mac to ask')
    expect(words).toContain('enter http://192.0.2.10:27587')
    expect(words).toContain('Finish later')
    const html = await draw(<JoinStartStep place="windows" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` })
    expect(html).toContain(`releases/download/v${RELEASE}/WatchMyMedia-${RELEASE}-x64-setup.exe`)
    expect(text(html)).toContain('Make it private, or choose Enter an address…')
  })

  it('step 2 on Linux and in Docker: the server’s command, what the machine prints, and the container’s GPU', async () => {
    const linux = text(await draw(<JoinStartStep place="linux" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
    // The server's line exactly, which names this server.
    expect(linux).toContain('curl -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server lantern-7f3c,http://192.0.2.10:27587')
    expect(linux).toContain('It installs the worker and starts it, and it asks Lantern House to join.')
    // The three lines the machine prints, its name and code left to it.
    expect(linux).toContain('Found Lantern House at 192.0.2.10:27587 Asking to join as &lt;its name&gt;. Code: &lt;four characters&gt; Approve it on Lantern House, in Settings &gt; Transcoding')
    expect(linux).toContain('Waiting for a machine to ask')
    const docker = text(await draw(<JoinStartStep place="docker" hub={h} waiting={[]} dockerGpu="nvidia" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
    expect(docker).toContain('Intel or AMD')
    expect(docker).toContain(COMMANDS.dockerGpu!.nvidia)
    expect(docker).toContain('docker logs -f watchmymedia-worker')
    expect(docker).not.toContain('Setting up this')
    const cpu = text(await draw(<JoinStartStep place="docker" hub={h} waiting={[]} dockerGpu="none" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
    expect(cpu).toContain(COMMANDS.docker)
  })

  it('step 2 in Docker, seen from a Mac or a PC: the app is offered instead', async () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15', maxTouchPoints: 0 })
    try {
      const mac = text(await draw(<JoinStartStep place="docker" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
      expect(mac).toContain('Setting up this Mac?')
      expect(mac).toContain('Use the app instead')
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('step 2 with a machine of that kind asking already: approve it from there', async () => {
    const words = text(await draw(<JoinStartStep place="linux" hub={h} waiting={[request()]} dockerGpu="dri" onDockerGpu={noop} onPlace={noop} />, { path: `${base}/start` }))
    expect(words).toContain('nas-box is asking already')
    expect(words).toContain('Approve nas-box')
  })

  it('step 3: the machine, a field for its code, Turn it away, and Approve marked away from home', async () => {
    const html = await draw(<ApproveStep place="linux" slots={[{ request: request(), state: 'asking' }]} onAnswered={noop} />, { path: `${base}/approve`, away: true })
    const words = text(html)
    expect(words).toContain('Approve nas-box')
    // The name in the button is set apart and held to two lines, however long it is.
    expect(html).toMatch(/<span class="line-clamp-2[^"]*">Approve <bdi>nas-box<\/bdi><\/span>/)
    expect(words).toContain('A machine asked to help convert for this server. Type the code it shows to approve it.')
    expect(words).toMatch(/Linux · Intel N100 · asked at \d{1,2}:58( [AP]M)? from 192\.0\.2\.31/)
    expect(words).toContain('Code nas-box shows In the terminal where you ran the command, or in its log.')
    expect(html).not.toContain('7KQ2')
    expect(html).toMatch(/<input[^>]*value=""/)
    expect(words).toContain('Not the machine you started? Choose Turn it away ; it can’t ask again for a day.')
    expect(words).toContain('Away from home, this asks for your password.')
    const two = text(await draw(<ApproveStep place="linux" slots={[{ request: request(), state: 'asking' }, { request: request({ id: 'r3', name: 'garage-pc' }), state: 'asking' }]} onAnswered={noop} />, { path: `${base}/approve` }))
    expect(two).toContain('2 machines asked')
    expect(two).toContain('garage-pc')
    expect(two).toContain('Turn away')
  })

  it('step 4 before the machine has joined: waiting for it, not checks it hasn’t run', async () => {
    const approved = worker('nas-box', { install: 'deb', ownKey: true, joined: false, state: 'not_answering', capabilities: undefined })
    qc.setQueryData(workerQuery('nas-box').queryKey, { ...approved, plays: [] })
    const words = text(await draw(<JoinReadyStep name="nas-box" place="linux" hub={hub({ workers: [approved] })} />, { path: `${base}/ready` }))
    expect(words).toContain('nas-box is approved')
    expect(words).toContain('Waiting for nas-box to join')
    expect(words).not.toContain('Joined with')
  })

  it('step 4 while it tests, then what changed', async () => {
    const testing = worker('nas-box', { install: 'deb', ownKey: true, state: 'testing', capabilities: undefined })
    qc.setQueryData(workerQuery('nas-box').queryKey, { ...testing, plays: [] })
    const words = text(await draw(<JoinReadyStep name="nas-box" place="linux" hub={hub({ workers: [testing] })} />, { path: `${base}/ready` }))
    expect(words).toContain('Joined with a key of its own')
    expect(words).toContain('Testing its GPU')
    expect(words).toContain('Exit and check later')
    const ready = worker('nas-box', { install: 'deb', ownKey: true })
    qc.setQueryData(workerQuery('nas-box').queryKey, { ...ready, plays: [] })
    const done = text(await draw(<JoinReadyStep name="nas-box" place="linux" hub={hub({ workers: [...hub().workers, ready] })} />, { path: `${base}/ready` }))
    expect(done).toContain('nas-box is converting for this server')
    expect(done).toContain('nas-box has a key of its own')
    expect(done).toContain('It updates with the system’s other packages.')
    expect(done).toContain('Done')
  })

  it('step 4 says what changed and what happens next', async () => {
    const words = text(await draw(<ReadyStep held={held} hub={h} finished={{ ready: ['node-b'], waiting: [] }} />, { path: `${base}/ready` }))
    expect(words).toContain('node-b is converting for this server')
    expect(words).toContain('What changed')
    expect(words).toContain('The key Cluster 2 was made.')
    expect(words).toContain('Open Activity')
    expect(words).toContain('Done')
  })
})

describe('a worker’s page', () => {
  async function page(w: ReturnType<typeof detail>, away = false) {
    qc.setQueryData(workerQuery(w.name).queryKey, w)
    const html = await draw(<WorkerPage name={w.name} />, { path: `/settings/transcoding/workers/${encodeURIComponent(w.name)}`, away })
    return { html, words: text(html) }
  }

  it('what it converts, Take new plays, its limit, what it can do and how it reads each folder', async () => {
    const play = {
      id: 'p1', user: { id: 3, name: 'Robin' }, device: { id: 4, name: 'Living room TV' }, network: 'local', state: 'playing', item: { type: 'episode', title: 'Harbor Nine', episodeTitle: 'The Pier', seasonNumber: 2, episodeNumber: 4 },
      stream: { mode: 'transcode', reasons: [], source: { videoCodec: 'hevc', width: 3840, height: 2160 }, stream: { videoCodec: 'h264', width: 1920, height: 1080 } }, transcode: { speed: 2.4, positionMs: 0, machine: 'node-a', reads: 'direct' },
    }
    const { html, words } = await page(detail('node-a', { used: 1, plays: [play] as never, folders: [{ folder: '/media/films', reads: 'direct' }, { folder: '/media/shows', reads: 'server', why: 'It isn’t at /media/shows on node-a.' }] }))
    expect(words).toContain('Worker · joined 12 December with the key Cluster · version 3.3.0, the same as this server · at 192.0.2.17')
    expect(words).toContain('Converting now')
    expect(words).toContain('Robin on Living room TV · 4K HEVC to 1080p H.264 · 2.4 times the speed it plays')
    expect(words).toContain('Take new plays')
    expect(html).toContain('aria-checked="true"')
    expect(words).toContain('Automatic: 3, from its speed test.')
    expect(words).toContain('Converts with Quick Sync')
    expect(words).toContain('4K at 62 frames a second, about 2.6 times the speed a film plays')
    expect(words).toContain('Reads it itself')
    expect(words).toContain('Through this server')
    expect(words).toContain('It isn’t at /media/shows on node-a. So this server sends it each file as it converts.')
  })

  it('a worker on a shared key can’t be renamed: its name is in its configuration', async () => {
    expect((await page(detail('node-a'))).words).not.toContain('Rename')
  })

  it('Remove is off while the worker is connected, with its reason', async () => {
    const { html, words } = await page(detail('node-a'))
    expect(words).toContain('node-a is running, so it would join again with its key. Stop it first.')
    expect(html).toMatch(/<button[^>]*disabled=""[^>]*>Remove…<\/button>/)
  })

  it('Remove is on once it isn’t connected', async () => {
    const { html, words } = await page(detail('node-b', { state: 'not_answering', joined: false, lastSeen: '2026-12-18T19:00:00Z' }))
    expect(words).toContain('node-b isn’t connected. Removing it forgets its settings here.')
    expect(html).not.toMatch(/<button[^>]*disabled=""[^>]*>Remove…<\/button>/)
    expect(html).toMatch(/<button[^>]*disabled=""[^>]*>Test again<\/button>/)
  })

  it('a GPU it can’t open: the reason, Test again and use it without a GPU', async () => {
    const { words } = await page({ ...detail('node-c'), ...noGpu('node-c'), keyName: 'Cluster', plays: [] })
    expect(words).toContain('Its GPU can’t be used')
    expect(words).toContain('Use it without a GPU')
    expect(words).toContain('Convert without a GPU')
  })

  it('Take new plays off: it says when it is safe to stop', async () => {
    expect((await page(detail('node-a', { state: 'paused', paused: true, used: 2 }))).words).toContain('node-a is finishing 2 plays')
    expect((await page(detail('node-a', { state: 'paused', paused: true, used: 0, safeToStop: true }))).words).toContain('It’s safe to stop node-a now')
  })

  it('a Mac approved with a key of its own: the app, its settings with Rename, updates, and Remove while it runs', async () => {
    const { html, words } = await page({ ...macWorker({ firstSeen: '2026-12-18T20:16:00Z' }), plays: [] })
    expect(words).toContain(`The WatchMyMedia app on a Mac · approved on 18 December · version ${RELEASE} · at 192.0.2.23`)
    expect(words).toContain('Settings Take new plays')
    expect(words).toContain('Name Robin’s Mac mini Rename')
    expect(words).toContain('The same settings as in WatchMyMedia’s Settings on the Mac. Change them here or there.')
    expect(words).toContain('Installed as The WatchMyMedia app for Mac')
    expect(words).toContain('Updates It updates itself when this server does.')
    expect(words).toContain('Pause Converting in WatchMyMedia’s menu on the Mac')
    expect(words).toContain('The Mac says it was removed. To bring it back, set it up there and approve it again.')
    expect(html).not.toMatch(/<button[^>]*disabled=""[^>]*>Remove…<\/button>/)
  })

  it('Linux and Docker: the commands that update and stop it on its machine', async () => {
    qc.setQueryData(workersHubQuery.queryKey, hub())
    // The server's lines, which move it to this server's exact version.
    const deb = (await page(detail('nas-box', { install: 'deb', ownKey: true }))).words
    expect(deb).toContain(`To move it to this server’s version, on its machine: sudo apt install watchmymedia-worker=${RELEASE}`)
    expect(deb).toContain('sudo systemctl stop watchmymedia-worker')
    const docker = (await page(detail('box', { install: 'docker', ownKey: true }))).words
    expect(docker).toContain(COMMANDS.update!.dockerGpu!.intel)
    expect(docker).toContain('docker stop watchmymedia-worker')
  })

  it('one with a key of its own, gone over a day: not seen since then, with Remove in the banner', async () => {
    const { html, words } = await page({ ...macWorker({ state: 'not_answering', joined: false, lastSeen: '2026-12-09T08:00:00Z', used: 0 }), plays: [] })
    expect(words).toContain('Robin’s Mac mini hasn’t been seen since 9 December')
    expect(words).toContain('Not seen since 9 December. If it’s gone for good, remove it, which revokes its key.')
    expect(html.match(/>Remove…<\/button>/g)?.length).toBe(2)
  })

  it('a second machine with its key: where from, and Remove', async () => {
    const { words } = await page({ ...macWorker({ duplicateFrom: '192.0.2.44' }), plays: [] })
    expect(words).toContain('Another machine is using Robin’s Mac mini’s key')
    expect(words).toContain('A second machine, at 192.0.2.44, joined with it and was refused.')
  })

  it('keeps members out', async () => {
    qc.setQueryData(workerQuery('node-a').queryKey, detail('node-a'))
    const words = text(await draw(<TranscodingSettings />, { admin: false, path: '/settings/transcoding/workers/node-a' }))
    expect(words).toContain('Only admins can change the server’s settings.')
    expect(words).not.toContain('Take new plays')
  })
})

describe('Activity with workers', () => {
  it('each machine’s share, and on each play the worker converting it and how it reads the file', async () => {
    qc.setQueryData(liveTVCapabilitiesQuery.queryKey, { enabled: false } as never)
    qc.setQueryData(liveActivityQuery.queryKey, {
      plays: [{
        id: 'p1', user: { id: 3, name: 'Robin' }, device: { id: 4, name: 'Living room TV' }, network: 'local', state: 'playing', startedAt: '2026-12-18T19:40:00Z', lastSeenAt: '2026-12-18T19:59:59Z',
        positionMs: 60_000, bufferedMs: 30_000, durationMs: 3_000_000, playedMs: 60_000, pausedMs: 0, fileId: 9, bytesSent: 1e8, bandwidth: 8e6,
        item: { type: 'movie', title: 'The Long Orbit' },
        stream: { mode: 'transcode', reasons: ['client cannot decode hevc video'], source: { container: 'mkv', videoCodec: 'hevc', width: 3840, height: 2160 }, stream: { container: 'hls', videoCodec: 'h264', width: 1920, height: 1080 }, encoder: 'h264_qsv' },
        transcode: { speed: 2.4, positionMs: 90_000, machine: 'node-a', reads: 'server' },
      }],
      summary: { streams: 1, direct: 0, remux: 0, audio: 0, transcode: 1, bandwidth: { local: 8e6, tailnet: 0, remote: 0 } },
      transcoder: { sessions: 0, max: 2, encoder: 'libx264', serverTakesPlays: true, workers: [{ name: 'node-a', state: 'ready', encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 1 }, { name: 'node-b', state: 'paused', encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 0 }] },
    } as never)
    const words = text(await draw(<NowPlaying />, { path: '/activity' }))
    expect(words).toContain('1 person is watching. The server and its workers are keeping up.')
    expect(words).toContain('1 being converted, all on workers')
    expect(words).toContain('Converting video: 1 of 5 at once')
    expect(words).toContain('Each machine’s share. A paused worker isn’t counted.')
    expect(words).toContain('Software encoder · sending the 1 play')
    expect(words).toContain('Quick Sync · The Long Orbit')
    expect(words).toContain('Takes no plays until you turn it back on')
    expect(words).toContain('Converting on node-a')
    expect(words).toContain('Converted on node-a')
    expect(words).toContain('Reads the file Through this server')
  })
})
