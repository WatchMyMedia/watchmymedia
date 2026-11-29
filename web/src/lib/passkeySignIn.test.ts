import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { CeremonyOptions, runCeremony } from './passkeyCeremony'
import { PasskeyCeremonyError, SIGN_IN_OPTIONS_MS } from './passkeys'
import { PasskeySignIn, type SignInDeps } from './passkeySignIn'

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

function setup(o: { autofill?: boolean } = {}) {
  let clock = 1_000
  let n = 0
  const start = vi.fn(async (): Promise<CeremonyOptions> => ({ ceremony: `c${++n}`, publicKey: { challenge: 'AQID' } }))
  const asked: { run: Run; options: CeremonyOptions; answer: (how: 'pick' | 'close' | Refusal) => Promise<void> }[] = []
  const run = vi.fn(async (c: Run) => {
    const options = c.options ?? await c.start()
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
  const deps: SignInDeps<{ id: number; name: string }> = {
    start, finish, run, forget, canAutofill: async () => o.autofill ?? true, now: () => clock, site: 'media.example.com',
  }
  const view = { waiting: vi.fn(), problem: vi.fn(), signedIn: vi.fn(async () => {}) }
  const s = new PasskeySignIn(view, deps)
  const settle = () => new Promise((r) => setTimeout(r, 0))
  return { s, start, run: run as unknown as ReturnType<typeof vi.fn>, asked, finish, forget, view, settle, tick: (ms: number) => { clock += ms } }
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
  it('fetches options again once they have been held four minutes, only when the page is looked at', async () => {
    const t = setup()
    await t.s.listen()
    await t.settle()
    t.tick(SIGN_IN_OPTIONS_MS - 1)
    t.s.refresh(true)
    await t.settle()
    expect(t.start).toHaveBeenCalledOnce()
    t.tick(1)
    t.s.refresh(false)
    await t.settle()
    expect(t.start).toHaveBeenCalledOnce()
    t.s.refresh(true)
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
