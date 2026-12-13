import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { CONFIRM_PASSWORD_TYPE, ConfirmationCancelled, ConfirmationInterrupted, STEP_CLOSED, visibleConfirmationError, withConfirm } from '../api/withConfirm'
import { runCeremony, type PasskeyBrowser } from './passkeyCeremony'
import { afterCheck, confirmationGate, confirmByPasskey, offersPasskey } from './confirmItsYou'

const ok = { ok: true } as const

/** The real ceremony against a browser whose window the test closes or answers. */
function confirming(o: { browser?: 'closed' | 'chosen'; server?: 'confirmed' | 'refused'; load?: 'fails' } = {}) {
  const browser: PasskeyBrowser = {
    hostname: 'media.example.com',
    credentials: {
      get: vi.fn(async () => {
        if (o.browser === 'closed') throw new DOMException('The operation either timed out or was not allowed.', 'NotAllowedError')
        return {
          id: 'cred-1', rawId: new Uint8Array([1]).buffer, type: 'public-key',
          response: { clientDataJSON: new Uint8Array([2]).buffer, authenticatorData: new Uint8Array([3]).buffer, signature: new Uint8Array([4]).buffer, userHandle: null },
          getClientExtensionResults: () => ({}),
        } as unknown as Credential
      }),
      create: vi.fn(),
    },
  }
  const noteConfirmed = vi.fn()
  const finish = vi.fn(async () => {
    if (o.server === 'refused') throw new ApiError(new Response(null, { status: 401 }), { detail: 'that passkey didn\'t work here' })
  })
  const deps = {
    load: async () => {
      if (o.load === 'fails') throw new TypeError('Failed to fetch dynamically imported module')
      return { runCeremony: ((c: Parameters<typeof runCeremony>[0]) => runCeremony(c, browser)) as typeof runCeremony }
    },
    start: async () => ({ ceremony: 'c1', publicKey: { challenge: 'AQID' } }),
    finish, noteConfirmed, now: () => 5_000,
  }
  return { deps, noteConfirmed, finish }
}

/** Whether a promise has settled, without waiting on it. */
async function settled(p: Promise<unknown>): Promise<boolean> {
  let done = false
  p.then(() => { done = true }, () => { done = true })
  await new Promise((r) => setTimeout(r, 0))
  return done
}

describe('which way to check it’s you comes first', () => {
  it('offers a passkey first only to someone with one here, in a browser that can use it', () => {
    expect(offersPasskey(ok, 1)).toBe(true)
    expect(offersPasskey(ok, 0)).toBe(false)
    // Not known yet, just after signing in.
    expect(offersPasskey(ok, undefined)).toBe(false)
    expect(offersPasskey({ ok: false, why: 'address' }, 2)).toBe(false)
  })
})

describe('confirming with a passkey', () => {
  it('confirms, and notes a passkey’s ten minutes, once the server said so', async () => {
    const t = confirming()
    expect(await confirmByPasskey(t.deps)).toEqual({ confirmed: true })
    expect(t.noteConfirmed).toHaveBeenCalledWith(5_000, 'passkey')
  })
  it('doesn’t confirm when the person closed the browser’s window, the server refused, or the code didn’t load', async () => {
    for (const o of [{ browser: 'closed' }, { server: 'refused' }, { load: 'fails' }] as const) {
      const t = confirming(o)
      const r = await confirmByPasskey(t.deps)
      expect(r.confirmed, JSON.stringify(o)).toBe(false)
      expect(t.noteConfirmed).not.toHaveBeenCalled()
    }
    // Closed before a passkey was chosen: nothing went to the server.
    const closed = confirming({ browser: 'closed' })
    await confirmByPasskey(closed.deps)
    expect(closed.finish).not.toHaveBeenCalled()
  })
})

describe('the password dialog’s confirmation', () => {
  it('never resolves on a passkey ceremony the person cancelled, and Cancel rejects it', async () => {
    const gate = confirmationGate(() => new ConfirmationCancelled())
    const asked = gate.ask()
    const failed = expect(asked).rejects.toBeInstanceOf(ConfirmationCancelled)
    // The dialog's Use a passkey: it finishes the confirmation only when the passkey confirmed.
    const r = await confirmByPasskey(confirming({ browser: 'closed' }).deps)
    if (r.confirmed) gate.finish(true)
    expect(await settled(asked)).toBe(false)
    expect(gate.open).toBe(true)
    // Cancel.
    gate.finish(false)
    await failed
    expect(gate.open).toBe(false)
  })
  it('resolves once a passkey confirmed, for everyone who asked while it was open', async () => {
    const gate = confirmationGate(() => new ConfirmationCancelled())
    const opened = vi.fn()
    const first = gate.ask(opened)
    const second = gate.ask(opened)
    expect(second).toBe(first)
    expect(opened).toHaveBeenCalledOnce()
    const r = await confirmByPasskey(confirming().deps)
    if (r.confirmed) gate.finish(true)
    await expect(first).resolves.toBeUndefined()
    // The next action asks again.
    expect(gate.ask()).not.toBe(first)
  })
  it('says so when the dialog is taken down before the person answered, rather than passing it off as Cancel', async () => {
    const gate = confirmationGate(() => new ConfirmationCancelled(), () => new ConfirmationInterrupted(STEP_CLOSED))
    const call = vi.fn().mockRejectedValue(new ApiError(new Response(null, { status: 403 }), { type: CONFIRM_PASSWORD_TYPE }))
    const saving = withConfirm(call, 'replace the server’s key', () => gate.ask()).catch((e: unknown) => e)
    await new Promise((r) => setTimeout(r, 0))
    expect(gate.open).toBe(true)
    // The page signs out while the password is being checked; the check's answer comes after.
    gate.close()
    gate.finish(true)
    const error = await saving
    expect(visibleConfirmationError(error)).toBe(true)
    expect((error as Error).message).toBe(STEP_CLOSED)
    expect(call).toHaveBeenCalledOnce()
    // Taken down with nothing open: nothing to say.
    expect(() => gate.close()).not.toThrow()
  })
})

describe('when a check of the password or a passkey ends', () => {
  it('goes on once confirmed, even after the browser closed the dialog', () => {
    expect(afterCheck(true, false)).toBe('confirmed')
    expect(afterCheck(true, true)).toBe('confirmed')
  })
  it('leaves the dialog open to try again, unless the browser closed it, which ends as Cancel', () => {
    expect(afterCheck(false, false)).toBe('try again')
    // A wrong password typed, then Escape twice while it was checked: nothing is left waiting on a dialog nobody sees.
    expect(afterCheck(false, true)).toBe('cancelled')
  })
})
