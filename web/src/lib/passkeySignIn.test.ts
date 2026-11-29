import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { runCeremony as realRun, type CeremonyOptions, type runCeremony } from './passkeyCeremony'
import { PasskeyCeremonyError, SIGN_IN_OPTIONS_MS } from './passkeys'
import { PasskeySignIn, relistenDelay, type SignInDeps } from './passkeySignIn'

// The sign-in card's passkey rules, with a fake server and a fake browser
// window that stays open until the test answers it or the page aborts it.

type Run = Parameters<typeof runCeremony>[0]

const refused = (status: number, detail: string, type?: string) =>
  new ApiError(new Response(null, { status }), { detail, ...(type ? { type: `https://watchmy.media/problems/${type}` } : {}) })
// What the server can answer a reply with; today's servers send no type.
const refusals = {
  unknown: refused(401, 'that passkey didn\'t work here', 'passkey-unknown'),
  refused: refused(401, 'that passkey didn\'t work here', 'passkey-refused'),
  untyped: refused(401, 'that passkey didn\'t work here'),
  gone: refused(409, 'that took too long; try again', 'passkey-ceremony-gone'),
}
type Refusal = keyof typeof refusals

function setup(o: { autofill?: boolean; listFails?: boolean } = {}) {
  let clock = 1_000
  let n = 0
  const start = vi.fn(async (): Promise<CeremonyOptions> => ({ ceremony: `c${++n}`, publicKey: { challenge: 'AQID' } }))
  const asked: { run: Run; options: CeremonyOptions; answer: (how: 'pick' | 'close' | Refusal) => Promise<void> }[] = []
  const run = vi.fn(async (c: Run) => {
    const options = c.options ?? await c.start()
    if (o.listFails && c.mediation === 'conditional') throw new PasskeyCeremonyError('browser', new DOMException('no', 'NotAllowedError'))
    return new Promise((resolve, reject) => {
      c.signal?.addEventListener('abort', () => reject(new PasskeyCeremonyError('browser', new DOMException('aborted', 'AbortError'))))
      asked.push({
        run: c, options,
        answer: async (how) => {
          if (how === 'close') return reject(new PasskeyCeremonyError('browser', new DOMException('closed', 'NotAllowedError')))
          c.onChosen?.()
          if (how !== 'pick') finish.mockRejectedValueOnce(refusals[how])
          try {
            resolve({ result: await c.finish({ ceremony: options.ceremony, credential: { id: 'cred-1' } }), credentialId: 'cred-1' })
          } catch (e) {
            reject(new PasskeyCeremonyError('finish', e, 'cred-1'))
          }
        },
      })
    })
  }) as unknown as typeof runCeremony
  const finish = vi.fn(async () => ({ id: 7, name: 'Robin' }))
  const forget = vi.fn()
  const later: { fn: () => void; ms: number }[] = []
  const deps: SignInDeps<{ id: number; name: string }> = {
    start, finish, run, forget, canAutofill: async () => o.autofill ?? true, now: () => clock, site: 'media.example.com',
    // Waits put off by the backoff are kept for the test to run.
    later: (fn, ms) => { later.push({ fn, ms }); return () => { later.splice(later.findIndex((l) => l.fn === fn), 1) } },
  }
  const view = { waiting: vi.fn(), problem: vi.fn(), signedIn: vi.fn(async () => {}) }
  const s = new PasskeySignIn(view, deps)
  const settle = () => new Promise((r) => setTimeout(r, 0))
  return { s, start, run: run as unknown as ReturnType<typeof vi.fn>, asked, finish, forget, view, settle, later, tick: (ms: number) => { clock += ms } }
}

describe('signing in with a passkey', () => {
  it('waits in the name field’s list with one set of options', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    expect(t.start).toHaveBeenCalledOnce()
    expect(t.asked).toHaveLength(1)
    expect(t.asked[0].run.mediation).toBe('conditional')
  })
  it('asks for nothing where the browser can’t list passkeys in the field', async () => {
    const t = setup({ autofill: false })
    await t.s.listen()
    await t.settle()
    expect(t.start).not.toHaveBeenCalled()
  })
  it('signs in from the list, waiting while the reply goes', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    await t.asked[0].answer('pick')
    await t.settle()
    expect(t.view.waiting).toHaveBeenCalledWith(true)
    expect(t.finish).toHaveBeenCalledWith({ ceremony: 'c1', credential: { id: 'cred-1' } })
    expect(t.view.signedIn).toHaveBeenCalledWith({ id: 7, name: 'Robin' })
  })
  it('opens the button’s window with the list’s options, so a visit starts one ceremony', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    const pressing = t.s.signIn()
    await t.settle()
    expect(t.asked[0].run.signal?.aborted).toBe(true)
    expect(t.asked).toHaveLength(2)
    expect(t.asked[1].run.mediation).toBeUndefined()
    expect(t.asked[1].options.ceremony).toBe('c1')
    expect(t.start).toHaveBeenCalledOnce()
    await t.asked[1].answer('pick')
    await pressing
    expect(t.view.signedIn).toHaveBeenCalledOnce()
  })
  it('says nothing when the window is closed, and waits in the list again', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    const pressing = t.s.signIn()
    await t.settle()
    await t.asked[1].answer('close')
    await pressing
    await t.settle()
    expect(t.view.problem).not.toHaveBeenCalledWith(expect.objectContaining({ title: expect.any(String) }))
    expect(t.view.waiting).toHaveBeenLastCalledWith(false)
    // Still unanswered on the server, so the same options wait in the list.
    expect(t.asked).toHaveLength(3)
    expect(t.asked[2].options.ceremony).toBe('c1')
  })
  it('says a passkey the server doesn’t know, tells the browser, and listens with new options', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    await t.asked[0].answer('unknown')
    await t.settle()
    expect(t.view.problem).toHaveBeenLastCalledWith(expect.objectContaining({ title: 'This server doesn’t know that passkey.' }))
    expect(t.forget).toHaveBeenCalledWith('cred-1')
    expect(t.asked).toHaveLength(2)
    expect(t.asked[1].options.ceremony).toBe('c2')
  })
  it('keeps a passkey the server knows when its reply didn’t sign in', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    await t.asked[0].answer('refused')
    await t.settle()
    expect(t.view.problem).toHaveBeenLastCalledWith(expect.objectContaining({ title: 'That passkey didn’t work.' }))
    expect(t.forget).not.toHaveBeenCalled()
  })
  it('never tells the browser to forget a passkey on a refusal without a problem type', async () => {
    const t = setup({ autofill: false })
    const pressing = t.s.signIn()
    await t.settle()
    await t.asked[0].answer('untyped')
    await pressing
    // Today's words, from today's server, without telling the password manager anything.
    expect(t.view.problem).toHaveBeenLastCalledWith(expect.objectContaining({ title: 'This server doesn’t know that passkey.' }))
    expect(t.forget).not.toHaveBeenCalled()
  })
  it('fetches options again once they have been held four minutes, only when the page is looked at again', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    t.tick(SIGN_IN_OPTIONS_MS - 1)
    t.s.visibility(false)
    t.s.visibility(true)
    await t.settle()
    expect(t.start).toHaveBeenCalledOnce()
    t.tick(1)
    t.s.visibility(false)
    await t.settle()
    expect(t.start).toHaveBeenCalledOnce()
    t.s.visibility(true)
    await t.settle()
    expect(t.start).toHaveBeenCalledTimes(2)
    expect(t.asked[0].run.signal?.aborted).toBe(true)
    expect(t.asked.at(-1)?.options.ceremony).toBe('c2')
  })
  it('fetches new options for the button when the list’s have run out', async () => {
    const t = setup({ autofill: false })
    const first = t.s.signIn()
    await t.settle()
    await t.asked[0].answer('close')
    await first
    t.tick(SIGN_IN_OPTIONS_MS)
    void t.s.signIn()
    await t.settle()
    expect(t.asked[1].options.ceremony).toBe('c2')
  })
  it('stops listening and says nothing more once the page is gone', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    await t.s.stop()
    expect(t.asked[0].run.signal?.aborted).toBe(true)
    await t.s.listen()
    await t.settle()
    expect(t.asked).toHaveLength(1)
    expect(t.view.problem).not.toHaveBeenCalled()
  })
})

// The same rules against the real ceremony code and a browser that, like
// Chrome, holds one passkey request at a time and refuses a second at once
// with InvalidStateError ("A request is already pending").
function world(o: { startDelay?: number; finish?: () => Promise<{ id: number; name: string }>; listFails?: string } = {}) {
  let clock = 1_000
  const delays: number[] = []
  let starts = 0
  let gets = 0
  let overlapping = 0
  let pending: { resolve: (c: unknown) => void; reject: (e: unknown) => void; conditional: boolean } | null = null
  const credential = {
    id: 'cred-1', rawId: new Uint8Array([1]).buffer, type: 'public-key',
    response: { clientDataJSON: new Uint8Array([2]).buffer, authenticatorData: new Uint8Array([3]).buffer, signature: new Uint8Array([4]).buffer, userHandle: null },
    getClientExtensionResults: () => ({}),
  }
  const browser = {
    hostname: 'media.example.com',
    statics: { isConditionalMediationAvailable: () => new Promise<boolean>((r) => setTimeout(() => r(true), 1)) },
    credentials: {
      get: (opts: { mediation?: string; signal?: AbortSignal }) => {
        gets++
        // A browser that ends the list's wait the moment it begins.
        if (o.listFails && opts.mediation === 'conditional') return Promise.reject(new DOMException('no', o.listFails))
        if (pending) {
          overlapping++
          return Promise.reject(new DOMException('A request is already pending.', 'InvalidStateError'))
        }
        return new Promise((resolve, reject) => {
          const mine = { resolve, reject, conditional: opts.mediation === 'conditional' }
          const settle = () => { if (pending === mine) pending = null }
          mine.resolve = (c) => { settle(); resolve(c) }
          mine.reject = (e) => { settle(); reject(e) }
          pending = mine
          opts.signal?.addEventListener('abort', () => mine.reject(new DOMException('aborted', 'AbortError')))
        })
      },
      create: () => Promise.reject(new Error('unused')),
    },
  }
  const calls: string[] = []
  const view = {
    waiting: (on: boolean) => { calls.push(`waiting(${on})`) },
    problem: (m: { title: string } | null) => { calls.push(`problem(${m ? m.title : 'null'})`) },
    signedIn: vi.fn(async () => { calls.push('signedIn') }),
  }
  const deps: SignInDeps<{ id: number; name: string }> = {
    start: async () => {
      const n = ++starts
      if (o.startDelay) await new Promise((r) => setTimeout(r, o.startDelay))
      return { ceremony: `c${n}`, publicKey: { challenge: 'AQID' } }
    },
    finish: o.finish ?? (async () => ({ id: 7, name: 'Robin' })),
    run: ((c: Run) => realRun(c, browser as never)) as typeof runCeremony,
    canAutofill: async () => !!(await browser.statics.isConditionalMediationAvailable()),
    forget: vi.fn(),
    now: () => clock,
    // The backoff's waits run at once here; the delays asked for are kept.
    later: (fn, ms) => {
      delays.push(ms)
      const timer = setTimeout(fn, 0)
      return () => clearTimeout(timer)
    },
    site: 'media.example.com',
  }
  const s = new PasskeySignIn(view, deps)
  return {
    s, calls, view, delays,
    tick: (ms: number) => { clock += ms },
    get starts() { return starts },
    get gets() { return gets },
    get overlapping() { return overlapping },
    get pending() { return pending },
    pick: () => pending?.resolve(credential),
    close: () => pending?.reject(new DOMException('closed', 'NotAllowedError')),
    lastWaiting: () => calls.filter((c) => c.startsWith('waiting')).at(-1),
    said: () => calls.filter((c) => c.startsWith('problem(') && c !== 'problem(null)'),
  }
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

describe('signing in with a passkey while the page changes under it', () => {
  it('keeps Sign in usable when the page is hidden and shown while a chosen passkey’s reply is on its way', async () => {
    let fail!: () => void
    const w = world({ finish: () => new Promise((_, reject) => { fail = () => reject(refusals.gone) }) })
    await w.s.listen()
    await sleep(10)
    // A passkey chosen from the name field's list: the card waits on its reply.
    w.pick()
    await sleep(5)
    expect(w.lastWaiting()).toBe('waiting(true)')
    // The person looks away and back, as a phone's own passkey sheet can make the page do.
    w.s.visibility(false)
    w.s.visibility(true)
    await sleep(5)
    // Nothing took over the reply.
    expect(w.starts).toBe(1)
    fail()
    await sleep(20)
    // The reply's answer is said and the button comes back, with new options waiting in the list.
    expect(w.lastWaiting()).toBe('waiting(false)')
    expect(w.said()).toEqual(['problem(That took too long)'])
    expect(w.starts).toBe(2)
    expect(w.pending?.conditional).toBe(true)
    await w.s.stop()
  })
  it('signs in once when the page is hidden and shown during the reply', async () => {
    let answer!: () => void
    const w = world({ finish: () => new Promise((resolve) => { answer = () => resolve({ id: 7, name: 'Robin' }) }) })
    await w.s.listen()
    await sleep(10)
    w.pick()
    await sleep(5)
    w.s.visibility(false)
    w.tick(SIGN_IN_OPTIONS_MS)
    w.s.visibility(true)
    await sleep(5)
    answer()
    await sleep(10)
    expect(w.view.signedIn).toHaveBeenCalledOnce()
    expect(w.starts).toBe(1)
    await w.s.stop()
  })
  it('never closes the browser’s window under the person, however long the options were held', async () => {
    const w = world()
    await w.s.listen()
    await sleep(10)
    const asking = w.pending
    w.tick(SIGN_IN_OPTIONS_MS)
    // The page stayed in view: a shown page that was never hidden changes nothing.
    w.s.visibility(true)
    await sleep(10)
    expect(w.pending).toBe(asking)
    expect(w.starts).toBe(1)
    // Coming back to the page after it was hidden fetches new options.
    w.s.visibility(false)
    w.s.visibility(true)
    await sleep(10)
    expect(w.pending).not.toBe(asking)
    expect(w.starts).toBe(2)
    await w.s.stop()
  })
})

describe('one passkey ceremony at a time', () => {
  it('starts one ceremony when the button is pressed before the list has set itself up', async () => {
    const w = world({ startDelay: 20 })
    // As the page does when the button is pressed as the code arrives: listen, then the button, in one turn.
    void w.s.listen()
    void w.s.signIn()
    await sleep(120)
    expect(w.starts).toBe(1)
    expect(w.overlapping).toBe(0)
    expect(w.gets).toBe(1)
    expect(w.pending?.conditional).toBe(false)
    // The browser's window is open, and the card says so.
    expect(w.lastWaiting()).toBe('waiting(true)')
    expect(w.said()).toEqual([])
    const g = w.gets
    await sleep(200)
    expect(w.gets - g).toBe(0)
    w.pick()
    await sleep(10)
    expect(w.view.signedIn).toHaveBeenCalledOnce()
    await w.s.stop()
  })
  it('says it is waiting as soon as the button is pressed, and ignores a second press', async () => {
    const w = world({ startDelay: 60 })
    await w.s.listen()
    await sleep(5)
    // The list's options are still on their way.
    void w.s.signIn()
    expect(w.calls).toContain('waiting(true)')
    void w.s.signIn()
    await sleep(200)
    expect(w.starts).toBe(1)
    expect(w.gets).toBe(1)
    expect(w.overlapping).toBe(0)
    expect(w.calls.filter((c) => c === 'waiting(true)')).toHaveLength(1)
    await w.s.stop()
  })
  it('leaves the list alone while the button’s window is open', async () => {
    const w = world()
    await w.s.listen()
    await sleep(10)
    void w.s.signIn()
    await sleep(10)
    const window = w.pending
    void w.s.listen()
    w.s.visibility(false)
    w.s.visibility(true)
    await sleep(10)
    expect(w.pending).toBe(window)
    expect(w.overlapping).toBe(0)
    w.close()
    await sleep(10)
    // Closed: the list waits again with the same options.
    expect(w.pending?.conditional).toBe(true)
    expect(w.starts).toBe(1)
    await w.s.stop()
  })
  it('asks a browser that ends the list’s wait at once less and less often, then not until the page is shown again', async () => {
    const w = world({ listFails: 'NotAllowedError' })
    await w.s.listen()
    await sleep(100)
    // One wait, then five more after 1, 2, 4, 8 and 16 seconds: not hundreds a second.
    expect(w.gets).toBe(6)
    expect(w.delays).toEqual([1000, 2000, 4000, 8000, 16000])
    expect(w.said()).toEqual([])
    expect(w.starts).toBe(1)
    // Coming back to the page tries again.
    w.s.visibility(false)
    w.s.visibility(true)
    await sleep(100)
    expect(w.gets).toBe(12)
    await w.s.stop()
  })
  it('calls off a put-off wait when the button is used, and counts again from there', async () => {
    const t = setup({ listFails: true })
    await t.s.listen()
    await t.settle()
    expect(t.later.map((l) => l.ms)).toEqual([1000])
    t.later.shift()!.fn()
    await t.settle()
    expect(t.later.map((l) => l.ms)).toEqual([2000])
    const pressing = t.s.signIn()
    await t.settle()
    expect(t.later).toEqual([])
    await t.asked.at(-1)!.answer('close')
    await pressing
    await t.settle()
    // The person used the button, so the next quick failure waits a second again.
    expect(t.later.map((l) => l.ms)).toEqual([1000])
  })
  it('waits less the fewer quick failures there were, and stops after five', () => {
    expect(relistenDelay(0)).toBe(0)
    expect(relistenDelay(1)).toBe(1000)
    expect(relistenDelay(2)).toBe(2000)
    expect(relistenDelay(5)).toBe(16000)
    expect(relistenDelay(6)).toBeNull()
  })
})
