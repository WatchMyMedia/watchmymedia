// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act } from 'react'
import type { ApprovalOutcome } from '../../../api/approvalEnded'
import { api } from '../../../api/client'
import { WORKERS_LOOK_EVERY_MS, type JoinRequest, type Worker } from '../../../api/workers'
import { registerPasswordPrompt } from '../../../api/withConfirm'
import { AuthProvider } from '../../../auth'
import { useAuth } from '../../../authContext'
import { approvalAnsweredHere, approvalSignInEnded, dropClosed, dropHandBacks, forgetApprovalAnswered, noteApprovalAnswered, noteSignedInToApprove, signedInToApprove } from '../../../lib/appLink'
import { APP_ANSWER_MS, APP_RETURN, GRANT_MS } from '../../../lib/workers'
import { hub, macRequest, macWorker, request, worker } from '../../../lib/workersStandIns'
import { draw, fakeServer, person, press, settle, type, type Drawn } from '../../../testing/press'
import { Login } from '../../Login'
import { ApproveWorkerPage } from './Approve'

// The approval page pressed, as a person uses it, against a stand-in server.

// What the sign-in card hands its passkeys, with the real hook behind it.
const passkeyCards = vi.hoisted(() => [] as unknown[][])
vi.mock('../../../components/usePasskeySignIn', async (real) => {
  const m = await real<typeof import('../../../components/usePasskeySignIn')>()
  return { usePasskeySignIn: (...a: Parameters<typeof m.usePasskeySignIn>) => { passkeyCards.push(a); return m.usePasskeySignIn(...a) } }
})

const ID = '0a1b2c3d4e5f6789'
const at = (query: string) => `/settings/transcoding/approve?${query}`
const forApp = at(`request=${ID}&from=app`)
const MAC = macRequest({ id: ID })
/** The Mac as the worker it becomes, which the server says came from its request. */
const JOINED = macWorker({ approvedAt: '2026-12-18T20:01:00Z', request: ID })
const WRONG = { type: 'https://watchmy.media/problems/wrong-code', title: 'Unprocessable Entity', status: 422, detail: 'That’s not the code.' }
const CONFIRM = { type: 'https://watchmy.media/problems/confirm-password', title: 'Forbidden', status: 403 }
const GRANT = `/api/settings/workers/requests/${ID}/grant`
const APPROVE = `/api/settings/workers/requests/${ID}/approve`

let assign: ReturnType<typeof vi.fn<(url: string | URL) => void>>
beforeEach(() => {
  fakeServer()
  sessionStorage.clear()
  forgetApprovalAnswered()
  // What lib/appLink.ts keeps for the app, from a test before.
  dropClosed()
  dropHandBacks()
  assign = vi.fn<(url: string | URL) => void>()
  vi.spyOn(window.location, 'assign').mockImplementation(assign)
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

/**
 * A server with Robin's Mac mini asking. `joined` turns it into a worker,
 * as the app redeeming its grant does, without an event: a test says when
 * the page hears.
 */
function asking(requests: JoinRequest[] = [MAC], workers: Worker[] = [worker('node-a')]) {
  const server = fakeServer()
  let state = { requests, workers }
  const joined = () => { state = { requests: [], workers: [...state.workers, JOINED] } }
  server.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub(state) }))
  server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House' } }))
  server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 120_000).toISOString() } }))
  server.on('DELETE', GRANT, () => ({ status: 204 }))
  server.on('POST', APPROVE, ({ body }) => ((body as { code: string }).code === '4F7K' ? (joined(), { status: 200, body: JOINED }) : { status: 422, body: WRONG }))
  return {
    server,
    joined,
    lapsed: () => { state = { ...state, requests: [] } },
    with: (w: Worker) => { state = { ...state, workers: [...state.workers, w] } },
    /** Transcoding's reply as it stands. */
    hubNow: () => hub(state),
  }
}

/** The server's event: the page reads the hub again. */
async function heard(d: Drawn) {
  await act(async () => { await d.qc.invalidateQueries() })
  await settle()
}

/** What the page last said to a screen reader. */
const said = () => document.querySelector('[aria-live=polite]')?.textContent

/** Lets the timers run on, by `ms`. */
async function wait(ms: number) {
  await act(async () => { await vi.advanceTimersByTimeAsync(ms) })
  await settle()
}

/** The page's timers, and the clock it compares a grant's end with. */
const fakeTimers = () => vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'], shouldAdvanceTime: true })

describe('the approval page’s frame', () => {
  it('a member’s Sign in as someone else signs them out, and doesn’t open Transcoding', async () => {
    asking()
    const auth = person(false)
    const page = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    expect(page.words()).toContain('Only an admin can approve a worker')
    await press(page.button('Sign in as someone else'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(page.path()).toBe('/settings/transcoding/approve')
  })

  it('a member’s Sign in as someone else that doesn’t sign out says so, and tries again', async () => {
    asking()
    let fails = true
    let answer = () => {}
    const auth = person(false, { logout: vi.fn(() => new Promise<void>((ok, no) => { answer = () => (fails ? no(new TypeError('Failed to fetch')) : ok()) })) })
    const page = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(page.button('Sign in as someone else'))
    expect(page.button('Sign in as someone else').getAttribute('aria-busy')).toBe('true')
    await act(async () => answer())
    expect(page.words()).toContain(`This browser is still signed in as ${auth.user!.name}`)
    expect(page.words()).toContain('Signing out didn’t work: the server didn’t answer.')
    // They came signed in: their sign-in doesn't end by itself.
    expect(page.words()).not.toContain('ends by itself')
    fails = false
    await press(page.button('Try signing out again'))
    await act(async () => answer())
    expect(auth.logout).toHaveBeenCalledTimes(2)
    expect(page.words()).not.toContain('Signing out didn’t work')
  })

  it('Sign in as someone else says a sign-out that failed, and Try signing out again signs out', async () => {
    asking()
    let fails = true
    const logout = vi.fn(async () => { if (fails) throw new TypeError('Failed to fetch') })
    const page = await draw(<ApproveWorkerPage />, { path: forApp, auth: person(false, { logout }) })
    await press(page.button('Sign in as someone else'))
    expect(page.words()).toContain('This browser is still signed in as Sam')
    fails = false
    await press(page.button('Try signing out again'))
    expect(logout).toHaveBeenCalledTimes(2)
    expect(page.words()).not.toContain('still signed in')
  })

  it('an admin the gate shuts out on the app’s page gets Close, which hands back to the app', async () => {
    asking()
    const page = await draw(<ApproveWorkerPage />, { path: forApp, auth: person(true, { adminAllowed: false }) })
    expect(page.maybeButton('Back to Settings')).toBeUndefined()
    await press(page.button('Close'))
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })

  it('without from=app the shut-out admin is sent back to Settings, as on any flow', async () => {
    asking()
    const page = await draw(<ApproveWorkerPage />, { path: at(`request=${ID}`), auth: person(true, { adminAllowed: false }) })
    await press(page.button('Back to Settings'))
    expect(page.path()).toBe('/settings')
  })
})

describe('the address names the request, never a code', () => {
  it('finds the request by its ID in the Transcoding page’s own reply', async () => {
    const { server } = asking([macRequest({ id: 'ffffffffffffffff', name: 'Den PC' }), MAC])
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
    expect(d.words()).toContain('Robin’s Mac mini')
    expect(d.words()).not.toContain('Den PC')
    expect(server.sent.map((s) => s.path)).not.toContainEqual(expect.stringContaining('by-code'))
  })

  it('finds a request whose ID the router reads as a number, as typed, and keeps it so in the address', async () => {
    for (const id of ['9999999999999999', '12345e6789012345', '0e12345678901234']) {
      const s = fakeServer()
      s.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub({ requests: [macRequest({ id })], workers: [worker('node-a')] }) }))
      s.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House' } }))
      const d = await draw(<ApproveWorkerPage />, { path: at(`request=${id}&code=4F7K&from=app`) })
      await settle()
      expect(d.words(), id).toContain('Let Robin’s Mac mini convert for Lantern House?')
      expect(d.router.history.location.search, id).toBe(`?request=${id}&from=app`)
    }
  })

  it('takes everything but the request and from=app out of the address, on the page and on its sign-in card', async () => {
    asking()
    const d = await draw(<ApproveWorkerPage />, { path: `${at(`request=${ID}&from=app&Code=7KQ2&c=7KQ2&type-this=7KQ2`)}#7KQ2` })
    await settle()
    expect(d.router.history.location.href).toBe(forApp)
    // A fragment alone goes too.
    const tagged = await draw(<ApproveWorkerPage />, { path: `${forApp}#7KQ2` })
    await settle()
    expect(tagged.router.history.location.href).toBe(forApp)
    const card = await draw(<Login mode="login" />, { path: `${at(`request=${ID}&code=4F7K&from=app`)}#code-7KQ2`, auth: person(true, { user: undefined, status: 'login' }) })
    await settle()
    expect(card.router.history.location.href).toBe(forApp)
    expect(card.words()).not.toContain('4F7K')
  })

  it('an older link’s code is never drawn, filled in or sent, and leaves the address as the page opens', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: at(`request=${ID}&code=4F7K&from=app`) })
    expect(d.router.history.location.search).toBe(`?request=${ID}&from=app`)
    expect(d.words()).not.toContain('4F7K')
    expect(d.words()).not.toMatch(/code matches/i)
    expect(d.words()).toContain('Approving here lets in Robin’s Mac mini and no other: the WatchMyMedia app on it finishes the approval.')
    fakeTimers()
    await press(d.button('Approve'))
    expect(server.to('POST', GRANT).map((s) => s.body)).toEqual([{}])
    await wait(APP_ANSWER_MS)
    // At the fallback the field starts empty, and nothing sent so far held the code.
    expect(d.input(/^Code Robin’s Mac mini shows/).value).toBe('')
    expect(JSON.stringify(server.sent)).not.toContain('4F7K')
  })

  it('on any other link the code is typed: the address’s isn’t filled in', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: at(`code=4F7K&request=${ID}`) })
    expect(d.router.state.location.searchStr).toBe(`?request=${ID}`)
    expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
    expect(d.input(/^Code Robin’s Mac mini shows/).value).toBe('')
    await press(d.button('Approve'))
    expect(server.to('POST', APPROVE)).toEqual([])
  })

  it('a link with a code and no request names no machine', async () => {
    asking()
    const d = await draw(<ApproveWorkerPage />, { path: at('code=4F7K&from=app') })
    expect(d.router.state.location.searchStr).toBe('?from=app')
    expect(d.words()).toContain('This link names no machine')
    expect(d.words()).toContain('The app that opened it names one. The machines asking now are on the Transcoding page.')
    expect(d.words()).not.toContain('4F7K')
  })

  it('a request that has gone says the machine is no longer asking', async () => {
    asking([])
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    expect(d.words()).toContain('That machine is no longer asking')
    await press(d.button('Open Transcoding'))
    expect(d.path()).toBe('/settings/transcoding')
  })
})

describe('Approve on the page the Mac’s own app opened', () => {
  it('asks for a grant, hands it to the app, says it is finishing there, and approved once the app has; approving nothing itself', async () => {
    const { server, joined } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    expect(server.to('POST', APPROVE)).toEqual([])
    expect(assign).toHaveBeenCalledWith(`watchmymedia-worker://approved?request=${ID}&grant=g%2F1`)
    expect(d.words()).toContain('Finishing on the Mac')
    expect(said()).toBe('Finishing on the Mac')
    joined()
    await heard(d)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(said()).toBe('Robin’s Mac mini is approved')
  })

  it('sets a machine’s own name apart wherever the page says it, the fine print under Approve included', async () => {
    // A link made to look like the app's, for a machine that isn't one: the page names it.
    asking([request({ id: ID, name: 'nas-box' })])
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    const fine = [...document.querySelectorAll('p')].find((p) => p.textContent?.includes('gets its own key'))
    expect(fine?.textContent).toBe('Signed in as Robin, an admin. nas-box gets its own key; your password stays with the server.')
    expect(fine?.querySelector('bdi')?.textContent).toBe('nas-box')
    expect(d.words()).toContain('nas-box')
  })

  it('knows the worker the server numbered by the request it came from, and opens that one’s page', async () => {
    const older = macWorker({ approvedAt: '2026-12-01T10:00:00Z', keyId: 4 })
    const { with: add, lapsed } = asking([MAC], [worker('node-a'), older])
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    // Another worker has its name, so the server numbers it, and says which request it came from.
    add(macWorker({ name: 'Robin’s Mac mini 2', keyId: 13, approvedAt: '2026-12-18T20:01:00Z', request: ID }))
    lapsed()
    await heard(d)
    expect(d.words()).toContain('Robin’s Mac mini 2 is approved')
    await press(d.button('Open its page'))
    expect(d.path()).toBe('/settings/transcoding/workers/Robin’s Mac mini 2')
  })

  it('offers nothing to press, and says nothing of the request, until the Transcoding list has loaded', async () => {
    const { server } = asking()
    let release = () => {}
    const held = new Promise<void>((r) => { release = r })
    server.on('GET', '/api/settings/workers', async () => { await held; return { status: 200, body: hub({ requests: [MAC], workers: [worker('node-a')] }) } })
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    expect(d.maybeButton(/^Approve/)).toBeUndefined()
    expect(d.maybeButton('Not now')).toBeUndefined()
    expect(d.words()).not.toMatch(/no longer asking|names no machine/)
    await act(async () => release())
    await settle()
    expect(d.button('Approve')).toBeTruthy()
  })

  it('asks for the grant with an empty JSON object, as every changing call is sent, and once however fast Approve is pressed', async () => {
    const { server } = asking()
    let release = () => {}
    server.on('POST', GRANT, () => new Promise((r) => { release = () => r({ status: 200, body: { grant: 'g1', expiresAt: new Date(Date.now() + 120_000).toISOString() } }) }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    await press(d.button(/^Approv/))
    await act(async () => release())
    await settle()
    const sent = server.to('POST', GRANT)
    expect(sent).toHaveLength(1)
    expect(sent[0].body).toEqual({})
    expect(sent[0].type).toMatch(/^application\/json\b/)
    expect(assign).toHaveBeenCalledOnce()
  })

  it('keeps the grant in memory and the app’s address: never the page’s address, history, storage, the console or its words', async () => {
    const SECRET = 'grant-7d1e-not-for-anywhere-else'
    const { server } = asking()
    server.on('POST', GRANT, () => ({ status: 200, body: { grant: SECRET, expiresAt: new Date(Date.now() + 120_000).toISOString() } }))
    server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
    const logged = (['log', 'info', 'warn', 'error', 'debug'] as const).map((m) => vi.spyOn(console, m).mockImplementation(() => {}))
    const shown = (x: unknown) => { try { return typeof x === 'string' ? x : `${String(x)} ${JSON.stringify(x)}` } catch { return String(x) } }
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    const nowhere = () => {
      const kept = [...Array(sessionStorage.length).keys()].map((i) => `${sessionStorage.key(i)}=${sessionStorage.getItem(sessionStorage.key(i)!)}`)
        .concat([...Array(localStorage.length).keys()].map((i) => `${localStorage.key(i)}=${localStorage.getItem(localStorage.key(i)!)}`))
      const places = [window.location.href, JSON.stringify(window.history.state), d.router.state.location.href, JSON.stringify(d.router.history.location.state),
        document.title, document.documentElement.outerHTML, ...kept, ...logged.flatMap((l) => l.mock.calls.map((c) => c.map(shown).join(' ')))]
      for (const place of places) expect(place).not.toContain(SECRET)
    }
    await press(d.button('Approve'))
    expect(assign).toHaveBeenCalledWith(`watchmymedia-worker://approved?request=${ID}&grant=${SECRET}`)
    nowhere()
    await wait(APP_ANSWER_MS)
    expect(d.words()).toContain('Still waiting for the WatchMyMedia app on the Mac')
    nowhere()
    // Leaving when it can't be taken back: said, with no grant in the words.
    await press(d.button(/^Exit/))
    expect(d.words()).toContain('Robin’s Mac mini may still be approved')
    nowhere()
  })

  it('names only the worker the request became: not another machine approved meanwhile, nor one of its name or a numbered look-alike', async () => {
    const older = macWorker({ approvedAt: '2026-12-01T10:00:00Z', keyId: 4 })
    const { lapsed, with: add } = asking([MAC], [worker('node-a'), older])
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    add(worker('Den PC', { ownKey: true, keyId: 12, approvedAt: '2026-12-18T20:01:00Z' }))
    // Approved since it asked, from its address, under its name numbered: but the server doesn't say it came from this request.
    add(macWorker({ name: 'Robin’s Mac mini 2', keyId: 13, approvedAt: '2026-12-18T20:01:00Z' }))
    lapsed()
    await heard(d)
    expect(d.words()).not.toContain('is approved')
    expect(d.words()).toContain('That machine is no longer asking')
  })

  it('at the deadline it looks before saying anything, and an app that finished without an event is approved', async () => {
    const { joined } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    // The app finishes after the last look before the deadline, and no event comes.
    await wait(APP_ANSWER_MS - WORKERS_LOOK_EVERY_MS / 3)
    expect(d.words()).toContain('Finishing on the Mac')
    joined()
    await wait(WORKERS_LOOK_EVERY_MS / 3)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(d.words()).not.toContain('Still waiting')
    expect(said()).toBe('Robin’s Mac mini is approved')
  })

  it('waits for the browser and the app without blaming either, then takes the code the Mac shows; a redeem after that still approves', async () => {
    const { server, joined } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    await wait(APP_ANSWER_MS)
    expect(d.words()).toContain('Still waiting for the WatchMyMedia app on the Mac')
    expect(d.words()).toContain('If your browser asked to open WatchMyMedia, allow it. Or type the code the Mac shows to approve it here.')
    expect(said()).toBe('Still waiting for the WatchMyMedia app on the Mac')
    expect(d.words()).not.toMatch(/away from|didn’t answer/i)
    // Nothing heard: it looks every few seconds while the grant lasts.
    const reads = server.to('GET', '/api/settings/workers').length
    joined()
    await wait(WORKERS_LOOK_EVERY_MS)
    expect(server.to('GET', '/api/settings/workers').length).toBeGreaterThan(reads)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
  })

  it('the fallback approves only with the code typed after it appeared', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    await wait(APP_ANSWER_MS)
    const field = d.input(/^Code Robin’s Mac mini shows/)
    expect(field.value).toBe('')
    await press(d.button(/^Approve/))
    expect(server.to('POST', APPROVE)).toEqual([])
    await type(field, 'k7q2')
    await press(d.button(/^Approve/))
    expect(d.words()).toContain('That’s not the code Robin’s Mac mini shows.')
    await type(field, '4f7k')
    await press(d.button(/^Approve/))
    expect(server.to('POST', APPROVE).map((s) => s.body)).toEqual([{ code: 'K7Q2' }, { code: '4F7K' }])
    expect(d.words()).toContain('Robin’s Mac mini is approved')
  })

  it('a refused grant is said beside the machine, which stays to answer', async () => {
    const { server } = asking()
    server.on('POST', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    expect(d.words()).toContain('That request has gone: it ran out after 10 minutes, or someone answered it.')
    expect(assign).not.toHaveBeenCalled()
    expect(d.maybeButton(/^Approve/)).toBeTruthy()
  })

  it('away from home, Approve asks for the password, then asks for the grant', async () => {
    const { server } = asking()
    let confirmed = false
    server.on('POST', GRANT, () => (confirmed ? { status: 200, body: { grant: 'g1', expiresAt: new Date(Date.now() + 120_000).toISOString() } } : { status: 403, body: CONFIRM }))
    const asked: string[] = []
    const stop = registerPasswordPrompt(async (action) => { asked.push(action); confirmed = true })
    try {
      const d = await draw(<ApproveWorkerPage />, { path: forApp, auth: person(true, { onAdminNetwork: false }) })
      expect(d.button(/^Approve/).textContent).toBe('Approve (asks for your password)')
      await press(d.button(/^Approve/))
      expect(asked).toEqual(['approve a worker'])
      expect(server.to('POST', GRANT)).toHaveLength(2)
      expect(assign).toHaveBeenCalledWith(`watchmymedia-worker://approved?request=${ID}&grant=g1`)
    } finally {
      stop()
    }
  })

  it('a request that went while the app was finishing says so, and offers Transcoding', async () => {
    const { lapsed } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    lapsed()
    await heard(d)
    expect(d.words()).toContain('That machine is no longer asking')
    expect(said()).toBe('That machine is no longer asking')
    expect(d.button('Open Transcoding')).toBeTruthy()
  })
})

describe('leaving once the app holds a grant', () => {
  it('Not now takes the grant back before saying anything, then hands back', async () => {
    const { server } = asking()
    let release = () => {}
    server.on('DELETE', GRANT, () => new Promise((r) => { release = () => r({ status: 204 }) }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    assign.mockClear()
    await press(d.button('Not now'))
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(d.words()).not.toContain('wasn’t approved')
    expect(assign).not.toHaveBeenCalled()
    await act(async () => release())
    await settle()
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(said()).toBe('Robin’s Mac mini wasn’t approved')
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })

  it('one ending at a time: Not now pressed again, or Exit, while the take-back is on its way does nothing more', async () => {
    const { server } = asking()
    let release = () => {}
    server.on('DELETE', GRANT, () => new Promise((r) => { release = () => r({ status: 204 }) }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    assign.mockClear()
    await press(d.button('Not now'))
    const notNow = d.button('Not now') as HTMLButtonElement
    expect(notNow.getAttribute('aria-busy')).toBe('true')
    expect(notNow.disabled).toBe(true)
    // A press the button lets through all the same, and Exit.
    await act(async () => { notNow.disabled = false; notNow.click() })
    await press(d.button(/^Exit/))
    await act(async () => release())
    await settle()
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    expect(d.path()).toBe('/settings/transcoding/approve')
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
  })

  it('when taking it back fails, says the Mac may still finish, shows how it stands, and moves on if it does', async () => {
    const { server, joined } = asking()
    server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    await press(d.button('Not now'))
    expect(d.words()).toContain('Robin’s Mac mini may still be approved')
    expect(said()).toBe('Robin’s Mac mini may still be approved')
    expect(d.words()).toContain('Taking back the approval didn’t work: the server is busy. The WatchMyMedia app on the Mac can still finish it within two minutes.')
    expect(d.words()).not.toContain('wasn’t approved')
    expect(d.words()).toContain('Robin’s Mac mini is still asking: not approved yet.')
    joined()
    await wait(WORKERS_LOOK_EVERY_MS)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
  })

  it('a grant used before it was taken back ends on approved', async () => {
    const { server, joined } = asking()
    server.on('DELETE', GRANT, () => { joined(); return { status: 404, body: { title: 'Not Found', status: 404 } } })
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    assign.mockClear()
    await press(d.button('Not now'))
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(assign).not.toHaveBeenCalled()
  })

  it('none out to take back while the request is still listed, as while the app finishes: never “no longer asking”; watches, and ends on approved', async () => {
    const { server, joined } = asking()
    server.on('DELETE', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    assign.mockClear()
    await press(d.button('Not now'))
    expect(d.words()).toContain('Robin’s Mac mini may still be approved')
    expect(d.words()).toContain('The WatchMyMedia app on the Mac may be finishing it, so it couldn’t be taken back. This page says how it ends.')
    expect(d.words()).not.toContain('no longer asking')
    joined()
    await wait(WORKERS_LOOK_EVERY_MS)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
  })

  it('none out to take back, and the list can’t be read: never “no longer asking”', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    server.on('DELETE', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
    server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
    await press(d.button('Not now'))
    await settle()
    expect(d.words()).toContain('Robin’s Mac mini may still be approved')
    expect(d.words()).not.toContain('no longer asking')
  })

  describe('while it watches a grant it couldn’t take back, nothing is handed back to the app', () => {
    it('none out to take back while still listed: then the request ends, and Not now’s hand-back follows', async () => {
      const { server, lapsed } = asking()
      server.on('DELETE', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      expect(d.words()).toContain('may still be approved')
      expect(assign).not.toHaveBeenCalled()
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(assign).not.toHaveBeenCalled()
      lapsed()
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('That machine is no longer asking')
      expect(said()).toBe('That machine is no longer asking')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('taking it back failed: once the grant has run out with the request still asking, it wasn’t approved, and Not now’s hand-back follows', async () => {
      const { server } = asking()
      server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 4 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      expect(d.words()).toContain('may still be approved')
      await wait(3 * WORKERS_LOOK_EVERY_MS)
      expect(assign).not.toHaveBeenCalled()
      expect(d.words()).toContain('Robin’s Mac mini is still asking: not approved yet.')
      await wait(2 * WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('used in time: approved, and nothing handed back', async () => {
      const { server, joined } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      joined()
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini is approved')
      await wait(2 * 60_000)
      expect(assign).not.toHaveBeenCalled()
    })

    it('a list it can’t read when the grant runs out: still may be approved, and Not now’s closed is handed back once, since the grant can’t be used now', async () => {
      const { server } = asking()
      server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 2 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      await wait(4 * WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('may still be approved')
      expect(d.words()).not.toContain('wasn’t approved')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      await wait(10 * 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('a read when the grant runs out that never answers: Not now’s closed is handed back ten seconds after, and once', async () => {
      const { server } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      server.on('GET', '/api/settings/workers', () => new Promise(() => {}))
      await wait(GRANT_MS + 9000)
      expect(assign).not.toHaveBeenCalled()
      await wait(1000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      expect(d.words()).toContain('may still be approved')
      await wait(10 * 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('a list it can’t read when the grant runs out, then Exit once it can: closed was handed back then, and nothing more as the page goes', async () => {
      const { server, hubNow } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      await wait(GRANT_MS + 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      server.on('GET', '/api/settings/workers', () => ({ status: 200, body: hubNow() }))
      server.on('DELETE', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
      await press(d.button(/^Exit/))
      await wait(5000)
      expect(d.path()).toBe('/settings/transcoding')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it.each([
      { why: 'no grant was out to take back', del: { status: 404, body: { title: 'Not Found', status: 404 } } },
      { why: 'the take-back failed again', del: { status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } } },
    ])('Exit once the grant has run out, the list unread then and read now: $why, and the request still asks, so it wasn’t approved, and the page goes', async ({ del }) => {
      const { server, hubNow } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      await press(d.button('Not now'))
      server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      await wait(GRANT_MS + 60_000)
      expect(d.words()).toContain('may still be approved')
      server.on('GET', '/api/settings/workers', () => ({ status: 200, body: hubNow() }))
      server.on('DELETE', GRANT, () => del)
      await press(d.button(/^Exit/))
      await wait(5000)
      expect(d.path()).toBe('/settings/transcoding')
    })

    it('an ending once the grant has run out that can’t read the list either watches on, and reads it again at once', async () => {
      const { server, hubNow } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      await press(d.button('Not now'))
      server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      await wait(GRANT_MS + 60_000)
      // The take-back's own read fails; the next is answered.
      let fails = 1
      server.on('GET', '/api/settings/workers', () => (fails-- > 0 ? { status: 503, body: { title: 'Service Unavailable', status: 503 } } : { status: 200, body: hubNow() }))
      server.on('DELETE', GRANT, () => ({ status: 404, body: { title: 'Not Found', status: 404 } }))
      await press(d.button(/^Exit/))
      await wait(5000)
      expect(server.to('GET', '/api/settings/workers').length).toBeGreaterThanOrEqual(2)
      expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    })

    it('the read once the grant has run out asks the server, though the last look is still fresh: used after that look, it was approved, and nothing is handed back', async () => {
      const { server, joined } = asking()
      server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 2 * WORKERS_LOOK_EVERY_MS + 500).toISOString() } }))
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      await wait(2 * WORKERS_LOOK_EVERY_MS + 100)
      // The app redeems it after the last look, with no event, before the grant runs out.
      joined()
      await wait(1000)
      expect(d.words()).toContain('Robin’s Mac mini is approved')
      expect(d.words()).not.toContain('wasn’t approved')
      expect(assign).not.toHaveBeenCalled()
    })

    it('a read still on its way as the page goes: closed is handed back once the grant has run out, and the read, when it comes, ends nothing', async () => {
      const { server, hubNow } = asking()
      server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 2 * WORKERS_LOOK_EVERY_MS + 500).toISOString() } }))
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const logout = vi.fn(async () => {})
      const d = await draw(<ApproveWorkerPage />, { path: forApp, auth: person(true, { forApproval: ID, logout }) })
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      await wait(2 * WORKERS_LOOK_EVERY_MS + 100)
      let release = () => {}
      server.on('GET', '/api/settings/workers', () => new Promise((r) => { release = () => r({ status: 200, body: hubNow() }) }))
      await wait(1000)
      expect(server.to('GET', '/api/settings/workers').length).toBeGreaterThan(0)
      // The page goes as the grant runs out, with the read on its way: the grant can't be used now, and nothing said it was.
      act(() => d.root.unmount())
      await settle()
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      // The read then says the request is still asking.
      await act(async () => release())
      await settle()
      expect(logout).not.toHaveBeenCalled()
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('while the list can’t be read, it doesn’t say the request is still asking', async () => {
      const { server } = asking()
      server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      fakeTimers()
      await press(d.button('Approve'))
      await press(d.button('Not now'))
      expect(d.words()).toContain('Robin’s Mac mini is still asking: not approved yet.')
      server.on('GET', '/api/settings/workers', () => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      await act(async () => { await d.qc.resetQueries() })
      await settle()
      expect(d.words()).toContain('may still be approved')
      expect(d.words()).not.toContain('is still asking')
    })

    it('one begun by Exit or the breadcrumb hands nothing back as it ends: only Not now and Close hand back', async () => {
      for (const link of [/^Exit/, 'Transcoding']) {
        const { server, lapsed } = asking()
        server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
        const d = await draw(<ApproveWorkerPage />, { path: forApp })
        fakeTimers()
        await press(d.button('Approve'))
        assign.mockClear()
        await press(d.button(link))
        expect(d.words()).toContain('may still be approved')
        lapsed()
        await wait(WORKERS_LOOK_EVERY_MS)
        expect(d.words()).toContain('That machine is no longer asking')
        await wait(3 * 60_000)
        expect(assign).not.toHaveBeenCalled()
        vi.useRealTimers()
      }
    })
  })

  it('Exit and the breadcrumb take it back before leaving', async () => {
    for (const link of [/^Exit/, 'Transcoding']) {
      const { server } = asking()
      const d = await draw(<ApproveWorkerPage />, { path: forApp })
      await press(d.button('Approve'))
      await press(d.button(link))
      expect(server.to('DELETE', GRANT)).toHaveLength(1)
      expect(d.path()).toBe('/settings/transcoding')
    }
  })
})

describe('the look at the deadline', () => {
  it('that never answers is waited for a few seconds, then the page asks for the code', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    server.on('GET', '/api/settings/workers', () => new Promise(() => {}))
    await wait(APP_ANSWER_MS)
    expect(d.words()).not.toContain('Code Robin’s Mac mini shows')
    await wait(WORKERS_LOOK_EVERY_MS)
    expect(d.input(/^Code Robin’s Mac mini shows/).value).toBe('')
  })
})

describe('where focus goes as the page changes', () => {
  const focused = () => (document.activeElement?.tagName === 'H2' ? document.activeElement.textContent : `${document.activeElement?.tagName}: ${document.activeElement?.textContent}`)

  it('to the heading of each new card: finishing, approved, wasn’t approved, no longer asking', async () => {
    const { joined } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    // The page as it opens takes nothing.
    expect(document.activeElement).toBe(document.body)
    const approve = d.button('Approve')
    approve.focus()
    await press(approve)
    expect(focused()).toBe('Finishing on the Mac')
    joined()
    await heard(d)
    expect(focused()).toBe('Robin’s Mac mini is approved')
  })

  it('to the heading after Not now, and after the request lapses', async () => {
    asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    const notNow = d.button('Not now')
    notNow.focus()
    await press(notNow)
    await settle()
    expect(focused()).toBe('Robin’s Mac mini wasn’t approved')
    const { lapsed } = asking()
    const again = await draw(<ApproveWorkerPage />, { path: forApp })
    d.button('Approve')
    lapsed()
    await heard(again)
    expect(focused()).toBe('That machine is no longer asking')
  })

  it('leaves focus where it is while that is still on the page', async () => {
    asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    const notNow = d.button('Not now')
    notNow.focus()
    await press(d.button('Approve'))
    expect(d.words()).toContain('Finishing on the Mac')
    expect(document.activeElement).toBe(notNow)
  })
})

describe('looking while a grant lasts', () => {
  it('looks every few seconds while the grant lasts, and stops once it has run out', async () => {
    const { server } = asking()
    server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 4 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    // The clock too, so the grant runs out as the timers run.
    fakeTimers()
    await press(d.button('Approve'))
    const looks = () => server.to('GET', '/api/settings/workers').length
    const before = looks()
    await wait(3 * WORKERS_LOOK_EVERY_MS)
    expect(looks()).toBeGreaterThan(before)
    await wait(2 * WORKERS_LOOK_EVERY_MS)
    const ran = looks()
    await wait(10 * WORKERS_LOOK_EVERY_MS)
    expect(looks()).toBe(ran)
  })

  it('after a take-back that failed, watches how the request stands until the grant runs out, then stops', async () => {
    const { server } = asking()
    server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 4 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
    server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    await press(d.button('Not now'))
    expect(d.words()).toContain('may still')
    const looks = () => server.to('GET', '/api/settings/workers').length
    const before = looks()
    await wait(2 * WORKERS_LOOK_EVERY_MS)
    expect(looks()).toBeGreaterThan(before)
    await wait(3 * WORKERS_LOOK_EVERY_MS)
    const ran = looks()
    await wait(10 * WORKERS_LOOK_EVERY_MS)
    expect(looks()).toBe(ran)
  })
})

describe('a grant that comes after the page has moved on', () => {
  /** A grant the server holds back until `release`. */
  function lateGrant(server: ReturnType<typeof asking>['server']) {
    let release = () => {}
    server.on('POST', GRANT, () => new Promise((r) => { release = () => r({ status: 200, body: { grant: 'g/late', expiresAt: new Date(Date.now() + 120_000).toISOString() } }) }))
    return async () => { await act(async () => release()); await settle() }
  }
  const handedGrant = () => assign.mock.calls.some(([url]) => String(url).includes('grant='))

  it('Not now and Approve wait while the grant is asked for', async () => {
    const { server } = asking()
    const release = lateGrant(server)
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    expect(d.button('Not now').hasAttribute('disabled')).toBe(true)
    await release()
    expect(handedGrant()).toBe(true)
  })

  it('Not now waits while a typed code is being approved', async () => {
    const { server } = asking()
    let release = () => {}
    server.on('POST', APPROVE, () => new Promise((r) => { release = () => r({ status: 200, body: JOINED }) }))
    const d = await draw(<ApproveWorkerPage />, { path: at(`request=${ID}`) })
    await type(d.input(/^Code Robin’s Mac mini shows/), '4F7K')
    await press(d.button('Approve'))
    expect(d.button('Not now').hasAttribute('disabled')).toBe(true)
    await act(async () => release())
  })

  it('Exit before the reply: the grant is taken back when it comes, never handed to the app', async () => {
    const { server } = asking()
    const release = lateGrant(server)
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    await press(d.button(/^Exit/))
    expect(d.path()).toBe('/settings/transcoding')
    // Transcoding takes the page's place.
    act(() => d.root.unmount())
    const before = server.to('DELETE', GRANT).length
    await release()
    expect(handedGrant()).toBe(false)
    expect(server.to('DELETE', GRANT)).toHaveLength(before + 1)
  })

  it('in Firefox, leaves no frame behind for a grant that came after the page went', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh; Intel Mac OS X 15.0; rv:140.0) Gecko/20100101 Firefox/140.0')
    const { server } = asking()
    const release = lateGrant(server)
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    act(() => d.root.unmount())
    await release()
    expect(document.querySelectorAll('iframe')).toHaveLength(0)
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
  })
})

describe('a grant this page doesn’t hold, and one out as the page goes', () => {
  it('Not now on the app’s page drawn afresh takes back any grant before saying it wasn’t approved', async () => {
    const { server } = asking()
    let answer = () => {}
    server.on('DELETE', GRANT, () => new Promise((r) => { answer = () => r({ status: 204 }) }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Not now'))
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(d.words()).not.toContain('wasn’t approved')
    expect(assign).not.toHaveBeenCalled()
    await act(async () => answer())
    await settle()
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })

  it('Exit on the app’s page drawn afresh takes back any grant, then goes', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button(/^Exit/))
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a grant handed to the app is left to it as the page goes, by Back, a link or the app closing its window', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    expect(assign).toHaveBeenCalledWith(expect.stringContaining('grant='))
    // The app's window closes on the hand-back as the app redeems it: the page hides, then goes.
    act(() => { window.dispatchEvent(new Event('pagehide')) })
    await settle()
    act(() => d.root.unmount())
    await settle()
    expect(server.to('DELETE', GRANT)).toEqual([])
  })

  it('one that arrives as the page goes, before it was handed back, is taken back, sent to outlast the page, and never handed to the app', async () => {
    const { server } = asking()
    let release = () => {}
    server.on('POST', GRANT, () => new Promise((r) => { release = () => r({ status: 200, body: { grant: 'g/late', expiresAt: new Date(Date.now() + 120_000).toISOString() } }) }))
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    act(() => { window.dispatchEvent(new Event('pagehide')) })
    await act(async () => release())
    await settle()
    expect(server.to('DELETE', GRANT).map((x) => x.keepalive)).toEqual([true])
    expect(assign.mock.calls.some(([url]) => String(url).includes('grant='))).toBe(false)
  })

  it('back from the back/forward cache, the page is drawn again: Approve hands its grant to the app', async () => {
    const { server } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    act(() => { window.dispatchEvent(new Event('pagehide')) })
    act(() => { window.dispatchEvent(new Event('pageshow')) })
    await settle()
    await press(d.button('Approve'))
    expect(assign.mock.calls.filter(([url]) => String(url).includes('grant='))).toHaveLength(1)
    expect(server.to('DELETE', GRANT)).toEqual([])
  })

  it('a grant taken back already, or used, isn’t taken back again as the page goes', async () => {
    let s = asking()
    let d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    await press(d.button('Not now'))
    act(() => d.root.unmount())
    await settle()
    expect(s.server.to('DELETE', GRANT)).toHaveLength(1)
    s = asking()
    d = await draw(<ApproveWorkerPage />, { path: forApp })
    await press(d.button('Approve'))
    s.joined()
    await heard(d)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    act(() => d.root.unmount())
    await settle()
    expect(s.server.to('DELETE', GRANT)).toHaveLength(0)
  })
})

describe('the sign-in made for the approval', () => {
  /** The layout's choice between the sign-in card and the page, with the real sign-in and sign-out. */
  function Gate() {
    const auth = useAuth()
    if (auth.status === 'login') return <Login mode="login" />
    if (auth.status === 'ready') return <ApproveWorkerPage />
    return null
  }

  /** What the server answers a call made with a session that has ended. */
  const SIGNED_OUT = { status: 401, body: { title: 'Unauthorized', status: 401, detail: 'sign in required' } }

  /**
   * A server where Robin is signed out, signs in, and signs out with the
   * reply `out` gives. A sign-in naming a request is for its approval
   * alone, as the status says. `ended` ends it as the server does when the
   * request does: every call after it, signing out too, is refused with
   * how the request ended, when `outcome` says.
   */
  function signedOut(out: () => { status: number; body?: unknown } = () => ({ status: 204 })) {
    const s = asking()
    let user: { id: number; name: string; isAdmin: boolean } | null = null
    let forApproval: string | undefined
    s.server.on('GET', '/api/auth/status', () => ({ status: 200, body: { setupRequired: false, adminAllowed: true, onAdminNetwork: true, user, ...(user && forApproval ? { forApproval } : {}) } }))
    s.server.on('POST', '/api/auth/login', ({ body }) => {
      user = { id: 1, name: 'Robin', isAdmin: true }
      forApproval = (body as { forApproval?: string }).forApproval
      // A new sign-in reads what an ended one was refused.
      s.server.on('GET', '/api/settings/workers', () => ({ status: 200, body: s.hubNow() }))
      s.server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House' } }))
      s.server.on('POST', '/api/auth/logout', () => { if (!user) return SIGNED_OUT; const a = out(); if (a.status < 300) user = null; return a })
      return { status: 200, body: user }
    })
    s.server.on('POST', '/api/auth/logout', () => { if (!user) return SIGNED_OUT; const a = out(); if (a.status < 300) user = null; return a })
    const ended = (outcome?: ApprovalOutcome) => {
      user = null
      const refused = forApproval ? { status: 401, body: { type: 'https://watchmy.media/problems/approval-ended', title: 'Unauthorized', status: 401, detail: 'the sign-in made to approve the machine’s request has ended', ...(outcome ? { outcome } : {}) } } : SIGNED_OUT
      // Only what needs a sign-in is refused: the server answers its name, the status and the passkeys' calls to anyone.
      for (const [method, path] of [['GET', '/api/settings/workers'], ['POST', GRANT], ['DELETE', GRANT], ['POST', APPROVE], ['POST', '/api/auth/logout']]) s.server.on(method, path, () => refused)
    }
    return { ...s, ended }
  }

  async function signIn(path = forApp) {
    const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path })
    expect(d.words()).toContain('Sign in to approve a worker')
    await type(d.input('Name'), 'Robin')
    await type(d.input('Password'), 'stand-in-password')
    await press(d.button('Sign in'))
    await settle()
    return d
  }

  it('from the sign-in card to Not now: signs out, then hands back, and the card says how it was answered', async () => {
    const { server } = signedOut()
    const d = await signIn()
    expect(signedInToApprove(ID)).toBe(true)
    expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
    let handedBackAfterSignOut = false
    assign.mockImplementation(() => { handedBackAfterSignOut = server.to('POST', '/api/auth/logout').length === 1 })
    await press(d.button('Not now'))
    await settle()
    expect(handedBackAfterSignOut).toBe(true)
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
    expect(signedInToApprove(ID)).toBe(false)
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(d.words()).toContain('This browser is signed out again: you signed in only to approve it.')
  })

  it('how one request was answered is said at its own page alone, and goes once someone signs in again', async () => {
    signedOut()
    const OTHER = '9f8e7d6c5b4a3210'
    noteApprovalAnswered(ID, { title: 'Robin’s Mac mini is approved', lede: 'It can convert for Lantern House now.' })
    const other = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: at(`request=${OTHER}&from=app`) })
    await settle()
    expect(other.words()).not.toContain('is approved')
    expect(other.words()).toContain('Sign in to approve a worker')
    const own = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp })
    await settle()
    expect(own.words()).toContain('Robin’s Mac mini is approved')
    // Signing in again, here at another request's card, forgets it.
    await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: at(`request=${OTHER}&from=app`) })
    const d = await signIn(at(`request=${OTHER}&from=app`))
    expect(approvalAnsweredHere(ID)).toBeNull()
    expect(d.words()).not.toContain('Sign in to approve a worker')
  })

  it('from the sign-in card to approved by the app: signs out, and the card says it is approved', async () => {
    const { server, joined } = signedOut()
    const d = await signIn()
    await press(d.button('Approve'))
    joined()
    await heard(d)
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
    expect(approvalAnsweredHere(ID)?.title).toBe('Robin’s Mac mini is approved')
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(d.words()).toContain('This browser is signed out again')
  })

  it('a sign-in on a link the app didn’t open is for the approval too', async () => {
    const { server } = signedOut()
    const d = await signIn(at(`request=${ID}`))
    expect(signedInToApprove(ID)).toBe(true)
    await press(d.button(/^Exit/))
    await settle()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a grant that comes while Exit is signing out is taken back, not handed to the app', async () => {
    const { server } = signedOut()
    let grant = () => {}
    server.on('POST', GRANT, () => new Promise((r) => { grant = () => r({ status: 200, body: { grant: 'g/late', expiresAt: new Date(Date.now() + 120_000).toISOString() } }) }))
    let out = () => {}
    const d = await signIn()
    server.on('POST', '/api/auth/logout', () => new Promise((r) => { out = () => r({ status: 204 }) }))
    await press(d.button('Approve'))
    await press(d.button(/^Exit/))
    const before = server.to('DELETE', GRANT).length
    // The reply comes while the page is still signing out.
    await act(async () => grant())
    await settle()
    expect(server.to('DELETE', GRANT)).toHaveLength(before + 1)
    await act(async () => out())
    await settle()
    expect(assign.mock.calls.some(([url]) => String(url).includes('grant='))).toBe(false)
  })

  it('is the one the auth status names, after a reload too: Exit signs it out', async () => {
    asking()
    const auth = person(true, { forApproval: ID })
    const d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(d.button(/^Exit/))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a sign-in the status doesn’t name, made since in the tab, stays: not another request’s, nor an ordinary one after the tab’s note', async () => {
    // The tab still has a note of the sign-in made here earlier, which ended.
    noteSignedInToApprove(ID)
    for (const auth of [person(true), person(true, { forApproval: 'ffffffffffffffff' })]) {
      asking()
      const d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
      await press(d.button('Not now'))
      await press(d.button(/^Exit/))
      expect(auth.logout).not.toHaveBeenCalled()
    }
  })

  it('both Open Transcoding buttons sign out first', async () => {
    // The request gone as the page opens.
    asking([])
    let auth = person(true, { forApproval: ID })
    let d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(d.button('Open Transcoding'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(d.path()).toBe('/settings/transcoding')
    // And gone while the app was finishing.
    const { lapsed } = asking()
    auth = person(true, { forApproval: ID })
    d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(d.button('Approve'))
    lapsed()
    await heard(d)
    await press(d.button('Open Transcoding'))
    expect(auth.logout).toHaveBeenCalledTimes(1)
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a sign-out the server refuses is said, kept to try again, and Try signing out again goes on', async () => {
    let refuse = true
    const { server } = signedOut(() => (refuse ? { status: 502, body: { title: 'Bad Gateway', status: 502, detail: 'The proxy lost the server' } } : { status: 204 }))
    const d = await signIn()
    await press(d.button(/^Exit/))
    await settle()
    expect(d.words()).toContain('This browser is still signed in as Robin')
    expect(d.words()).toContain('Signing out didn’t work: the proxy lost the server. This sign-in ends by itself within 10 minutes.')
    expect(d.path()).toBe('/settings/transcoding/approve')
    expect(signedInToApprove(ID)).toBe(true)
    // Exit again tries again, and stays while it fails.
    await press(d.button(/^Exit/))
    await settle()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(2)
    expect(d.path()).toBe('/settings/transcoding/approve')
    refuse = false
    await press(d.button('Try signing out again'))
    await settle()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(3)
    expect(signedInToApprove(ID)).toBe(false)
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a sign-out that fails after an answer is said on the ended page, and the card has no answer to show', async () => {
    asking()
    const auth = person(true, { forApproval: ID, logout: vi.fn(async () => { throw new TypeError('Failed to fetch') }) })
    const d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(d.button('Not now'))
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(d.words()).toContain('This browser is still signed in as Robin')
    expect(d.words()).toContain('Signing out didn’t work: the server didn’t answer. This sign-in ends by itself within 10 minutes.')
    expect(approvalAnsweredHere(ID)).toBeNull()
    // The app is handed back to all the same.
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })

  it('names the request in the sign-in, so the server ends it with the request', async () => {
    const { server } = signedOut()
    await signIn()
    expect(server.to('POST', '/api/auth/login').map((s) => s.body)).toEqual([{ name: 'Robin', password: 'stand-in-password', forApproval: ID }])
    // And a passkey's sign-in would name it too.
    expect(passkeyCards.at(-1)?.[2]).toBe(ID)
  })

  it('a passkey’s sign-in on the card is noted for the request, as a password’s is, and forgets an earlier answer', async () => {
    const { server } = signedOut()
    noteApprovalAnswered('9f8e7d6c5b4a3210', { title: 'Robin’s Mac mini is approved', lede: 'It can convert for Lantern House now.' })
    const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp })
    await settle()
    expect(signedInToApprove(ID)).toBe(false)
    // As the passkey's ceremony does once the server signs Robin in.
    server.on('GET', '/api/auth/status', () => ({ status: 200, body: { setupRequired: false, adminAllowed: true, onAdminNetwork: true, user: { id: 1, name: 'Robin', isAdmin: true }, forApproval: ID } }))
    const signedIn = passkeyCards.at(-1)?.[1] as (u: { id: number; name: string; isAdmin: boolean }) => Promise<void>
    await act(async () => signedIn({ id: 1, name: 'Robin', isAdmin: true }))
    await settle()
    expect(signedInToApprove(ID)).toBe(true)
    expect(approvalAnsweredHere('9f8e7d6c5b4a3210')).toBeNull()
    expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
  })

  it('is one made for the approval from the moment it is made, by password or passkey: Not now before the status has answered signs it out', async () => {
    for (const way of ['password', 'passkey'] as const) {
      const { server } = signedOut()
      const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp })
      await settle()
      // The status read after signing in hasn't answered yet.
      let answer = () => {}
      server.on('GET', '/api/auth/status', () => new Promise((r) => {
        answer = () => r({ status: 200, body: { setupRequired: false, adminAllowed: true, onAdminNetwork: true, user: { id: 1, name: 'Robin', isAdmin: true }, forApproval: ID } })
      }))
      server.on('POST', '/api/auth/logout', () => ({ status: 204 }))
      if (way === 'password') {
        await type(d.input('Name'), 'Robin')
        await type(d.input('Password'), 'stand-in-password')
        await press(d.button('Sign in'))
      } else {
        // As the passkey's ceremony does once the server signs Robin in.
        const signedIn = passkeyCards.at(-1)?.[1] as (u: { id: number; name: string; isAdmin: boolean }) => Promise<void>
        act(() => { void signedIn({ id: 1, name: 'Robin', isAdmin: true }) })
      }
      await settle()
      expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
      await press(d.button('Not now'))
      await settle()
      expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
      await act(async () => answer())
    }
  })

  it('a refusal that says how the request ended is kept for it, though an earlier one with no word of how signed the page out', async () => {
    const { server, ended } = signedOut()
    const d = await signIn()
    // The server was still writing how the request ended when it refused the page's call.
    ended()
    await heard(d)
    expect(d.words()).toContain('This sign-in has ended')
    // A call made before then comes back with it, once the page no longer names the request.
    server.on('GET', '/api/settings/workers', () => ({
      status: 401, body: { type: 'https://watchmy.media/problems/approval-ended', title: 'Unauthorized', status: 401, detail: 'ended', outcome: { state: 'approved', request: ID, worker: 'Robin’s Mac mini' } },
    }))
    await act(async () => { await api.GET('/api/settings/workers') })
    const again = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp, reload: true })
    await settle()
    expect(again.words()).toContain('Robin’s Mac mini is approved')
  })

  it('approved with the code typed, as the server ends the sign-in: the sign-out finds it ended, and the card says it is approved', async () => {
    const { server, ended } = signedOut()
    server.on('POST', APPROVE, () => { ended(); return { status: 200, body: JOINED } })
    const d = await signIn(at(`request=${ID}`))
    await type(d.input(/^Code Robin’s Mac mini shows/), '4f7k')
    await press(d.button(/^Approve/))
    await settle()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(d.words()).toContain('This browser is signed out again: you signed in only to approve it.')
    expect(d.words()).not.toContain('still signed in')
    expect(signedInToApprove(ID)).toBe(false)
  })

  it('a grant it couldn’t take back: stays signed in while it watches, then signs out before Not now’s hand-back once the grant has run out', async () => {
    const { server } = signedOut()
    server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 2 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
    server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
    const d = await signIn()
    fakeTimers()
    await press(d.button('Approve'))
    assign.mockClear()
    let handedBackAfterSignOut = false
    assign.mockImplementation(() => { handedBackAfterSignOut = server.to('POST', '/api/auth/logout').length === 1 })
    await press(d.button('Not now'))
    expect(d.words()).toContain('Robin’s Mac mini may still be approved')
    expect(d.words()).toContain('Robin’s Mac mini is still asking: not approved yet.')
    expect(server.to('POST', '/api/auth/logout')).toEqual([])
    await wait(3 * WORKERS_LOOK_EVERY_MS)
    expect(handedBackAfterSignOut).toBe(true)
    expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(d.words()).toContain('This browser is signed out again')
  })

  describe('a grant it couldn’t take back, when the server ends the sign-in first', () => {
    /** Signed in here, Approve, then `way` with the take-back refused: the page watches the grant, which lasts two minutes. */
    async function watching(way: RegExp | string = 'Not now') {
      const s = signedOut()
      s.server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await signIn()
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button(way))
      expect(d.words()).toContain('may still be approved')
      expect(assign).not.toHaveBeenCalled()
      return { ...s, d }
    }

    /** A call the sign-in card or another page makes, refused as the sign-in has ended. */
    const refused = () => act(async () => { await api.GET('/api/settings/workers') })

    it.each([
      { state: 'turned-away', says: 'Robin’s Mac mini was turned away' },
      { state: 'gone', says: 'That machine is no longer asking' },
    ] as const)('$state: the grant can no longer be used, and the refusal that says so hands Not now’s closed back at once, once', async ({ state, says }) => {
      const { d, lapsed, ended } = await watching()
      lapsed()
      ended({ state, request: ID })
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain(says)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      await refused()
      await wait(3 * 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('approved: the app used the grant, and nothing is handed back, then or once it would have run out', async () => {
      const { d, joined, ended } = await watching()
      joined()
      ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini' })
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini is approved')
      await refused()
      await wait(3 * 60_000)
      expect(assign).not.toHaveBeenCalled()
    })

    it.each([
      { why: 'only the sign-in ended, as when signed out in another tab, with the request still waiting', outcome: { state: 'waiting', request: ID } as const, says: 'Robin’s Mac mini is still asking' },
      { why: 'a refusal that doesn’t say how', outcome: undefined, says: 'This sign-in has ended' },
    ])('$why: the grant may still be used, so closed is handed back once it has run out, once', async ({ outcome, says }) => {
      const { d, ended } = await watching()
      ended(outcome)
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain(says)
      // Nothing more is refused: the card calls only what anyone may.
      await wait(GRANT_MS - 10_000)
      expect(assign).not.toHaveBeenCalled()
      await wait(10_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      await refused()
      await wait(60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('a plain refusal, as after the server restarts: closed is handed back once the grant has run out', async () => {
      const { d, server } = await watching()
      for (const [method, path] of [['GET', '/api/settings/workers'], ['GET', '/api/auth/status'], ['POST', GRANT], ['DELETE', GRANT], ['POST', APPROVE], ['POST', '/api/auth/logout']]) {
        server.on(method, path, () => (path === '/api/auth/status' ? { status: 200, body: { setupRequired: false, adminAllowed: true, onAdminNetwork: true, user: null } } : SIGNED_OUT))
      }
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Sign in')
      await wait(GRANT_MS - 10_000)
      expect(assign).not.toHaveBeenCalled()
      await wait(10_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it('in Firefox, the frame for closed stays once the card has taken the page’s place, until the grant could no longer be used', async () => {
      vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh; Intel Mac OS X 15.0; rv:140.0) Gecko/20100101 Firefox/140.0')
      const { d, lapsed, ended } = await watching()
      lapsed()
      ended({ state: 'turned-away', request: ID })
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini was turned away')
      expect(document.querySelector(`iframe[src="${APP_RETURN.closed}"]`)).not.toBeNull()
      await wait(GRANT_MS)
      expect(document.querySelector('iframe')).toBeNull()
    })

    it('a watch that ended by itself owes nothing more, though signing out failed and the server ends the sign-in later', async () => {
      const s = signedOut(() => ({ status: 503, body: { title: 'Service Unavailable', status: 503 } }))
      s.server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/1', expiresAt: new Date(Date.now() + 2 * WORKERS_LOOK_EVERY_MS).toISOString() } }))
      s.server.on('DELETE', GRANT, () => ({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }))
      const d = await signIn()
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      await wait(3 * WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
      expect(d.words()).toContain('Try signing out again')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      s.lapsed()
      s.ended({ state: 'turned-away', request: ID })
      await refused()
      await wait(3 * 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it.each([
      { state: 'turned-away', says: 'Robin’s Mac mini was turned away', back: [[APP_RETURN.closed]] },
      { state: 'approved', says: 'Robin’s Mac mini is approved', back: [] },
    ] as const)('a refusal that said $state while the take-back was on its way: the page hands back as the watch would begin, once, unless approved', async ({ state, says, back }) => {
      const { server, lapsed, ended } = signedOut()
      let release = () => {}
      server.on('DELETE', GRANT, () => new Promise((r) => { release = () => r({ status: 503, body: { title: 'Service Unavailable', status: 503, detail: 'The server is busy' } }) }))
      const d = await signIn()
      fakeTimers()
      await press(d.button('Approve'))
      assign.mockClear()
      await press(d.button('Not now'))
      lapsed()
      ended({ state, request: ID, ...(state === 'approved' ? { worker: 'Robin’s Mac mini' } : {}) })
      await refused()
      await settle()
      expect(d.words()).toContain(says)
      expect(assign).not.toHaveBeenCalled()
      await act(async () => release())
      await settle()
      expect(assign.mock.calls).toEqual(back)
      await refused()
      await wait(3 * 60_000)
      expect(assign.mock.calls).toEqual(back)
    })

    it('begun by Exit or the breadcrumb, nothing is owed: nothing is handed back, then or once the grant has run out', async () => {
      for (const way of [/^Exit/, 'Transcoding']) {
        sessionStorage.clear()
        const { d, lapsed, ended } = await watching(way)
        lapsed()
        ended({ state: 'turned-away', request: ID })
        await wait(WORKERS_LOOK_EVERY_MS)
        expect(d.words()).toContain('Robin’s Mac mini was turned away')
        await wait(3 * 60_000)
        expect(assign).not.toHaveBeenCalled()
        vi.useRealTimers()
      }
    })

    it('Exit while it watches takes back the grant watched, and watches it to its own end; what Not now owed it hands back at once, once', async () => {
      const { d, server } = await watching()
      await wait(GRANT_MS / 2)
      await press(d.button(/^Exit/))
      expect(server.to('DELETE', GRANT)).toHaveLength(2)
      expect(d.words()).toContain('may still be approved')
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
      await wait(GRANT_MS / 2 - 1000)
      expect(d.words()).toContain('may still be approved')
      // The grant handed out has run out: a read finds the request still asking.
      await wait(1000)
      expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
      await wait(3 * 60_000)
      expect(assign.mock.calls).toEqual([[APP_RETURN.closed]])
    })

    it.each([
      { state: 'turned-away', back: [[APP_RETURN.closed]] },
      { state: 'approved', back: [] },
    ] as const)('Exit after Not now, its take-back answered $state: the page goes, and what Not now owed is handed back, unless approved, once', async ({ state, back }) => {
      const { d, lapsed, joined, ended } = await watching()
      if (state === 'approved') joined()
      else lapsed()
      // The take-back is the first call the server refuses.
      ended({ state, request: ID, ...(state === 'approved' ? { worker: 'Robin’s Mac mini' } : {}) })
      await press(d.button(/^Exit/))
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.path()).toBe('/settings/transcoding')
      expect(assign.mock.calls).toEqual(back)
      await wait(3 * 60_000)
      expect(assign.mock.calls).toEqual(back)
    })

    it('owed after Not now, signed in again and approved anew: the new grant takes its place, and nothing is handed back while it is out', async () => {
      const { d, ended, server } = await watching()
      ended({ state: 'waiting', request: ID })
      await wait(WORKERS_LOOK_EVERY_MS)
      expect(d.words()).toContain('Robin’s Mac mini is still asking')
      await wait(GRANT_MS - 30_000)
      await type(d.input('Name'), 'Robin')
      await type(d.input('Password'), 'stand-in-password')
      await press(d.button('Sign in'))
      await settle()
      server.on('POST', GRANT, () => ({ status: 200, body: { grant: 'g/2', expiresAt: new Date(Date.now() + GRANT_MS).toISOString() } }))
      expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
      await press(d.button('Approve'))
      expect(assign.mock.calls.map((c) => String(c[0]))).toEqual([expect.stringContaining('grant=g%2F2')])
      await wait(60_000)
      expect(assign.mock.calls.map((c) => String(c[0]))).not.toContain(APP_RETURN.closed)
    })
  })

  it('Not now with a grant out: taking it back ends the sign-in on the server, and the card says the Mac wasn’t approved', async () => {
    const { server, ended } = signedOut()
    server.on('DELETE', GRANT, () => { ended(); return { status: 204 } })
    const d = await signIn()
    await press(d.button('Approve'))
    await press(d.button('Not now'))
    await settle()
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(assign).toHaveBeenLastCalledWith(APP_RETURN.closed)
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(d.words()).toContain('This browser is signed out again')
    expect(d.words()).not.toContain('still signed in')
  })

  it('when a read finds the sign-in ended while Not now takes the grant back, the card that appeared then says how it was answered', async () => {
    const { server, ended } = signedOut()
    let answer = () => {}
    const answered = new Promise<void>((r) => { answer = r })
    server.on('DELETE', GRANT, async () => { ended(); await answered; return { status: 204 } })
    const d = await signIn()
    await press(d.button('Approve'))
    await press(d.button('Not now'))
    // The page reads the list meanwhile, and finds the sign-in gone before the take-back's answer comes.
    await heard(d)
    expect(d.words()).toContain('This sign-in has ended')
    answer()
    await settle()
    expect(server.to('DELETE', GRANT)).toHaveLength(1)
    expect(d.words()).toContain('Robin’s Mac mini wasn’t approved')
    expect(d.words()).not.toContain('This sign-in has ended')
    expect(assign).toHaveBeenLastCalledWith(APP_RETURN.closed)
  })

  it('ended by the server before the page could say how, as when the app redeems the grant: the card says the sign-in has ended, and a reload says the same', async () => {
    const { server, joined, ended } = signedOut()
    let d = await signIn()
    await press(d.button('Approve'))
    joined()
    ended()
    await heard(d)
    expect(d.words()).toContain('This sign-in has ended')
    expect(d.words()).toContain('It was only for approving a machine, so it ended when the machine’s request did. Transcoding says how it went.')
    expect(d.maybeButton('Sign in')).toBeUndefined()
    // Nothing more is asked of the server, and the app was handed its grant once.
    expect(server.to('POST', '/api/auth/logout')).toEqual([])
    expect(assign).toHaveBeenCalledTimes(1)
    d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp, reload: true })
    await settle()
    expect(d.words()).toContain('This sign-in has ended')
    await press(document.querySelector<HTMLAnchorElement>('a[href="/settings/transcoding"]')!)
    expect(d.path()).toBe('/settings/transcoding')
  })

  describe('ended by the server before the page could say how: the card says what the server says of the request', () => {
    it('approved by the app, as the worker the server names; after a reload too, and with nothing more asked of the server', async () => {
      const { server, joined, ended } = signedOut()
      let d = await signIn()
      await press(d.button('Approve'))
      joined()
      ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini 2', keyId: 13 })
      await heard(d)
      expect(d.words()).toContain('Robin’s Mac mini 2 is approved')
      expect(d.words()).toContain('The Mac moves on by itself. It tests what it converts with, about a minute, then takes plays. You can close this tab.')
      expect(d.words()).toContain('This browser is signed out: you signed in only to approve it.')
      expect(d.words()).not.toContain('This sign-in has ended')
      expect(server.to('POST', '/api/auth/logout')).toEqual([])
      expect(assign).toHaveBeenCalledTimes(1)
      d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp, reload: true })
      await settle()
      expect(d.words()).toContain('Robin’s Mac mini 2 is approved')
      await press(document.querySelector<HTMLAnchorElement>('a[href="/settings/transcoding"]')!)
      expect(d.path()).toBe('/settings/transcoding')
    })

    it('signed in, reloaded, then approved on Transcoding by someone else', async () => {
      const { joined, ended } = signedOut()
      await signIn(at(`request=${ID}`))
      const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: at(`request=${ID}`), reload: true })
      await settle()
      expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
      joined()
      ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini' })
      await heard(d)
      expect(d.words()).toContain('Robin’s Mac mini is approved')
      expect(d.words()).toContain('The Mac moves on by itself. It tests what it converts with, about a minute, then takes plays.')
      // Not opened by the app, so not its tab to close.
      expect(d.words()).not.toContain('You can close this tab.')
    })

    it('turned away, or gone', async () => {
      for (const [outcome, words] of [
        [{ state: 'turned-away', request: ID }, 'Robin’s Mac mini was turned away'],
        [{ state: 'gone', request: ID }, 'That machine is no longer asking'],
      ] as const) {
        const { ended } = signedOut()
        sessionStorage.clear()
        const d = await signIn()
        ended(outcome)
        await heard(d)
        expect(d.words()).toContain(words)
        expect(d.words()).not.toContain('is approved')
      }
    })

    it('only the sign-in ended while the machine still asks: says so, and signs in again for it', async () => {
      const { server, ended } = signedOut()
      let d = await signIn()
      ended({ state: 'waiting', request: ID })
      await heard(d)
      expect(d.words()).toContain('Robin’s Mac mini is still asking')
      expect(d.words()).toContain('The sign-in made to approve it ended before it was answered. Sign in again to approve it.')
      expect(d.words()).toContain('Sign in to approve a worker')
      // A reload says the same.
      d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp, reload: true })
      await settle()
      expect(d.words()).toContain('Robin’s Mac mini is still asking')
      await type(d.input('Name'), 'Robin')
      await type(d.input('Password'), 'stand-in-password')
      await press(d.button('Sign in'))
      await settle()
      expect(server.sent.filter((x) => x.path === '/api/auth/login').map((x) => (x.body as { forApproval?: string }).forApproval)).toEqual([ID, ID])
      expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
      expect(d.words()).not.toContain('still asking')
    })

    it('made in another tab, which this tab knows only from the status: ended without a word of how, says it ended', async () => {
      const { server } = signedOut()
      let signedIn = true
      server.on('GET', '/api/auth/status', () => ({
        status: 200, body: { setupRequired: false, adminAllowed: true, onAdminNetwork: true, ...(signedIn ? { user: { id: 1, name: 'Robin', isAdmin: true }, forApproval: ID } : { user: null }) },
      }))
      const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp })
      await settle()
      expect(d.words()).toContain('Let Robin’s Mac mini convert for Lantern House?')
      expect(signedInToApprove(ID)).toBe(false)
      signedIn = false
      server.on('GET', '/api/settings/workers', () => ({ status: 401, body: { type: 'https://watchmy.media/problems/approval-ended', title: 'Unauthorized', status: 401, detail: 'ended' } }))
      await heard(d)
      expect(d.words()).toContain('This sign-in has ended')
    })

    it('without a word of how, that the sign-in ended', async () => {
      const { ended } = signedOut()
      const d = await signIn()
      ended()
      await heard(d)
      expect(d.words()).toContain('This sign-in has ended')
      expect(d.words()).not.toContain('signed out: you signed in only')
    })
  })

  describe('a take-back that finds the sign-in made here ended says how the server says the request ended', () => {
    it('Not now after the app finished, before the page heard: approved, and nothing handed back', async () => {
      const { server, joined, ended } = signedOut()
      const d = await signIn()
      await press(d.button('Approve'))
      joined()
      ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini' })
      assign.mockClear()
      await press(d.button('Not now'))
      await settle()
      expect(server.to('DELETE', GRANT)).toHaveLength(1)
      expect(d.words()).toContain('Robin’s Mac mini is approved')
      expect(d.words()).not.toContain('may still be approved')
      expect(d.words()).not.toContain('wasn’t approved')
      expect(assign).not.toHaveBeenCalled()
    })

    it('no grant out as the app finishes, then the list refused: approved', async () => {
      const { server, joined, ended } = signedOut()
      server.on('DELETE', GRANT, () => {
        joined()
        ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini' })
        return { status: 404, body: { title: 'Not Found', status: 404 } }
      })
      const d = await signIn()
      await press(d.button('Approve'))
      await press(d.button('Not now'))
      await settle()
      expect(d.words()).toContain('Robin’s Mac mini is approved')
    })

    it('turned away meanwhile: said so, and the app is told it was closed', async () => {
      const { ended } = signedOut()
      const d = await signIn()
      await press(d.button('Approve'))
      ended({ state: 'turned-away', request: ID })
      assign.mockClear()
      await press(d.button('Not now'))
      await settle()
      expect(d.words()).toContain('Robin’s Mac mini was turned away')
      expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
    })
  })

  it('an ordinary sign-in in the tab after the card, then back to the page: its ways out leave it signed in', async () => {
    const { server, joined, ended } = signedOut()
    const d = await signIn()
    await press(d.button('Approve'))
    joined()
    ended({ state: 'approved', request: ID, worker: 'Robin’s Mac mini' })
    await heard(d)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    await press(document.querySelector<HTMLAnchorElement>('a[href="/settings/transcoding"]')!)
    await type(d.input('Name'), 'Robin')
    await type(d.input('Password'), 'stand-in-password')
    await press(d.button('Sign in'))
    await settle()
    expect(server.sent.filter((x) => x.path === '/api/auth/login').at(-1)?.body).not.toHaveProperty('forApproval')
    // Nothing of the approval's sign-in is left for this tab to say.
    expect(approvalSignInEnded(ID)).toBeNull()
    // Back in the browser's history: the approval page, in the same tab.
    await act(async () => { d.router.history.back() })
    await settle()
    expect(d.path()).toBe('/settings/transcoding/approve')
    await press(d.button('Open Transcoding'))
    await settle()
    expect(server.to('POST', '/api/auth/logout')).toEqual([])
    expect(d.path()).toBe('/settings/transcoding')
  })

  it('a sign-in for a request that has ended, or with an account that isn’t an admin’s, is refused and says why', async () => {
    const { server } = signedOut()
    const refuse = (status: number, type: string) => server.on('POST', '/api/auth/login', () => ({ status, body: { type: `https://watchmy.media/problems/${type}`, title: 'Refused', status, detail: 'the server’s words' } }))
    refuse(404, 'approval-ended')
    const d = await draw(() => <AuthProvider><Gate /></AuthProvider>, { path: forApp })
    await type(d.input('Name'), 'Robin')
    await type(d.input('Password'), 'stand-in-password')
    await press(d.button('Sign in'))
    await settle()
    expect(d.words()).toContain('That machine is no longer asking. Its request was answered or ran out, so this browser wasn’t signed in.')
    expect(signedInToApprove(ID)).toBe(false)
    refuse(403, 'approval-needs-admin')
    await press(d.button('Sign in'))
    await settle()
    expect(d.words()).toContain('Only an admin can approve a worker. That account isn’t an admin’s, so this browser wasn’t signed in.')
    expect(d.words()).toContain('Sign in to approve a worker')
  })

  it('a browser that arrived signed in stays signed in', async () => {
    asking()
    const auth = person(true)
    const d = await draw(<ApproveWorkerPage />, { path: forApp, auth })
    await press(d.button('Not now'))
    await press(d.button(/^Exit/))
    expect(auth.logout).not.toHaveBeenCalled()
    expect(assign).toHaveBeenCalledWith(APP_RETURN.closed)
  })
})

describe('the hand-back in Firefox', () => {
  it('goes through a frame that stays while the browser may still ask, and goes once the approval is confirmed', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh; Intel Mac OS X 15.0; rv:140.0) Gecko/20100101 Firefox/140.0')
    const { joined } = asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    expect(assign).not.toHaveBeenCalled()
    const frame = () => document.querySelector<HTMLIFrameElement>('iframe[hidden]')
    expect(frame()?.getAttribute('src')).toBe(`watchmymedia-worker://approved?request=${ID}&grant=g%2F1`)
    await wait(APP_ANSWER_MS)
    expect(frame()).not.toBeNull()
    joined()
    await heard(d)
    expect(d.words()).toContain('Robin’s Mac mini is approved')
    expect(frame()).toBeNull()
  })

  it('and the frame stays as the page goes, which leaves the grant to the app, until the grant could no longer be used', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0')
    asking()
    const d = await draw(<ApproveWorkerPage />, { path: forApp })
    fakeTimers()
    await press(d.button('Approve'))
    expect(document.querySelector('iframe[hidden]')).not.toBeNull()
    act(() => d.root.unmount())
    await wait(GRANT_MS - 1000)
    expect(document.querySelector('iframe[hidden]')?.getAttribute('src')).toMatch(/grant=/)
    await wait(1000)
    expect(document.querySelector('iframe')).toBeNull()
  })
})
