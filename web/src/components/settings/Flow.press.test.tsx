// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://localhost/"}
import { QueryClient } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { serverQuery } from '../../api/queries'
import { draw, fakeServer, person, press, type } from '../../testing/press'
import { AddPersonFlow } from '../../pages/settings/users/AddFlow'
import { AddPasskeyFlow } from '../../pages/settings/you/AddPasskey'
import { LinkTVFlow } from '../../pages/settings/you/LinkTV'
import { clearAddPasskey, noteMade } from '../../pages/settings/you/passkeyStore'

// The flow frame moves focus to a new step's heading, unless the step's own
// field took it as it was drawn: there the field keeps it, as typing goes there.

/** A flow at its own address, as the router gives it the steps. */
function At({ flow }: { flow: (parts: string[]) => React.ReactNode }) {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return <>{flow(path.split('/'))}</>
}

let qc: QueryClient
beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: 'v3.3.0', apiLevel: 48 } as never)
})
afterEach(() => {
  clearAddPasskey()
  vi.unstubAllGlobals()
})

const field = () => {
  const a = document.activeElement
  return a instanceof HTMLInputElement ? a : null
}

describe('a new step’s focus', () => {
  it('Add a person: the password step keeps its field’s focus', async () => {
    const s = fakeServer()
    s.on('GET', '/api/users', () => ({ status: 200, body: { items: [] } }))
    // A server without limits on what each person watches: name, then password.
    qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: 'v3.3.0', apiLevel: 30 } as never)
    const d = await draw(<At flow={(p) => <AddPersonFlow step={p[4]} />} />, { path: '/settings/users/add/name', qc })
    await type(field()!, 'Riley')
    await press(d.button(/^Continue to password/))
    expect(d.path()).toBe('/settings/users/add/password')
    expect(field()?.type).toBe('password')
  })

  it('Add a passkey: Name it keeps its field’s focus', async () => {
    fakeServer()
    vi.stubGlobal('PublicKeyCredential', function PublicKeyCredential() {})
    vi.stubGlobal('isSecureContext', true)
    const d = await draw(<At flow={(p) => <AddPasskeyFlow step={p[5]} />} />, { path: '/settings/account/passkeys/add/check', qc, auth: person(true, { passkeysOn: true }) })
    expect(d.words()).toContain('Check it’s you')
    await act(async () => {
      noteMade({ id: 'k1', name: 'MacBook', synced: true, site: 'localhost' })
      d.router.history.push('/settings/account/passkeys/add/name')
    })
    expect(d.path()).toBe('/settings/account/passkeys/add/name')
    expect(field()?.value).toBe('MacBook')
  })

  it('Link a TV: back to Enter the code, its field has focus', async () => {
    const s = fakeServer()
    s.on('GET', '/api/auth/pair/{code}', () => ({ status: 200, body: { code: 'ABC234', name: 'Living room TV', platform: 'tizen', approved: false } }))
    const d = await draw(<At flow={(p) => <LinkTVFlow params={{ step: p[4], rest: p[5] }} />} />, { path: '/settings/account/link/ABC234', qc })
    expect(d.words()).toContain('Is this your TV?')
    await press(d.button(/Enter the code/))
    expect(d.path()).toBe('/settings/account/link')
    expect(field()?.placeholder).toBe('ABC234')
  })

  it('a step without a field of its own gets its heading', async () => {
    const s = fakeServer()
    s.on('GET', '/api/auth/pair/{code}', () => ({ status: 200, body: { code: 'ABC234', name: 'Living room TV', platform: 'tizen', approved: false } }))
    const d = await draw(<At flow={(p) => <LinkTVFlow params={{ step: p[4], rest: p[5] }} />} />, { path: '/settings/account/link', qc })
    await type(field()!, 'abc234')
    await press(d.button('Find device'))
    expect(d.path()).toBe('/settings/account/link/ABC234')
    expect(document.activeElement?.tagName).toBe('H2')
    expect(document.activeElement?.textContent).toBe('Is this your TV?')
  })
})
