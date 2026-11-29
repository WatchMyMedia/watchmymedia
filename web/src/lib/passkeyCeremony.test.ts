import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { canAutofill, createPasskey, credentialJSON, forgetPasskey, getPasskey, runCeremony, type PasskeyBrowser } from './passkeyCeremony'
import { bytesToB64url, PasskeyCeremonyError } from './passkeys'

// A browser's passkey window, faked: what it was asked, and the reply it gives.

const bytes = (...b: number[]) => new Uint8Array(b).buffer

function assertion(id = 'cred-1') {
  return {
    id, rawId: bytes(1, 2, 3), type: 'public-key', authenticatorAttachment: 'platform',
    response: { clientDataJSON: bytes(4), authenticatorData: bytes(5), signature: bytes(6), userHandle: bytes(7) },
    getClientExtensionResults: () => ({}),
  }
}

function attestation(id = 'cred-new') {
  return {
    id, rawId: bytes(9), type: 'public-key', authenticatorAttachment: 'cross-platform',
    response: { clientDataJSON: bytes(4), attestationObject: bytes(8), getTransports: () => ['usb'] },
    getClientExtensionResults: () => ({}),
  }
}

function fakeBrowser(over: { get?: unknown; create?: unknown; statics?: PasskeyBrowser['statics'] } = {}) {
  const get = vi.fn(async () => (over.get instanceof Error ? Promise.reject(over.get) : 'get' in over ? over.get : assertion()))
  const create = vi.fn(async () => (over.create instanceof Error ? Promise.reject(over.create) : 'create' in over ? over.create : attestation()))
  const browser = { credentials: { get, create } as unknown as PasskeyBrowser['credentials'], statics: over.statics, hostname: 'media.example.com' }
  return { browser, get, create }
}

const signInOptions = { ceremony: 'c1', publicKey: { challenge: bytesToB64url(new Uint8Array([1, 2, 3])), rpId: 'media.example.com', userVerification: 'preferred', timeout: 300000 } }
const addOptions = {
  ceremony: 'c2',
  publicKey: {
    challenge: 'AQID', rp: { id: 'media.example.com', name: 'WatchMyMedia' }, user: { id: 'qrs', name: 'Robin', displayName: 'Robin' },
    pubKeyCredParams: [{ type: 'public-key', alg: -7 }], excludeCredentials: [{ type: 'public-key', id: 'AAE' }],
  },
}

describe('asking the browser', () => {
  it('turns the server’s JSON into the browser’s options by hand where it has no helpers', async () => {
    const { browser, get } = fakeBrowser()
    const chosen = await getPasskey(signInOptions.publicKey, { mediation: 'conditional' }, browser)
    const call = get.mock.calls[0] as unknown as [CredentialRequestOptions]
    const asked = call[0]
    expect(asked.mediation).toBe('conditional')
    expect([...new Uint8Array(asked.publicKey!.challenge as ArrayBuffer)]).toEqual([1, 2, 3])
    expect(asked.publicKey!.rpId).toBe('media.example.com')
    expect(chosen.credentialId).toBe('cred-1')
    expect(chosen.credential).toEqual({
      id: 'cred-1', rawId: 'AQID', type: 'public-key', authenticatorAttachment: 'platform', clientExtensionResults: {},
      response: { clientDataJSON: 'BA', authenticatorData: 'BQ', signature: 'Bg', userHandle: 'Bw' },
    })
  })
  it('decodes the user and the passkeys to leave out when making one', async () => {
    const { browser, create } = fakeBrowser()
    const made = await createPasskey(addOptions.publicKey, {}, browser)
    const call = create.mock.calls[0] as unknown as [CredentialCreationOptions]
    const asked = call[0].publicKey!
    expect([...new Uint8Array(asked.user.id as ArrayBuffer)]).toEqual([0xaa, 0xbb])
    expect([...new Uint8Array(asked.excludeCredentials![0].id as ArrayBuffer)]).toEqual([0, 1])
    expect(asked.rp.name).toBe('WatchMyMedia')
    expect(made.credential).toMatchObject({ id: 'cred-new', response: { attestationObject: 'CA', transports: ['usb'] } })
  })
  it('uses the browser’s own JSON helpers where it has them', async () => {
    const parseRequestOptionsFromJSON = vi.fn((o: Record<string, unknown>) => ({ ...o, parsed: true }) as unknown as PublicKeyCredentialRequestOptions)
    const toJSON = () => ({ id: 'from-toJSON' })
    const { browser, get } = fakeBrowser({ get: { ...assertion(), toJSON }, statics: { parseRequestOptionsFromJSON } })
    const chosen = await getPasskey(signInOptions.publicKey, {}, browser)
    expect(parseRequestOptionsFromJSON).toHaveBeenCalledWith(signInOptions.publicKey)
    expect((get.mock.calls[0] as unknown as [CredentialRequestOptions])[0].publicKey).toMatchObject({ parsed: true })
    expect(chosen.credential).toEqual({ id: 'from-toJSON' })
  })
  it('treats no passkey given as a closed window', async () => {
    const { browser } = fakeBrowser({ get: null })
    await expect(getPasskey(signInOptions.publicKey, {}, browser)).rejects.toMatchObject({ name: 'NotAllowedError' })
  })
  it('writes the reply by hand without a user handle', () => {
    const c = { ...assertion(), response: { ...assertion().response, userHandle: null } }
    expect((credentialJSON(c as unknown as PublicKeyCredential).response as Record<string, unknown>).userHandle).toBeUndefined()
  })
})

describe('a whole ceremony', () => {
  it('fetches options, opens the window and sends the reply with the ceremony', async () => {
    const { browser } = fakeBrowser()
    const start = vi.fn(async () => signInOptions)
    const finish = vi.fn(async () => ({ id: 1, name: 'Robin' }))
    const chosen = vi.fn()
    const out = await runCeremony({ kind: 'get', start, finish, onChosen: chosen }, browser)
    expect(start).toHaveBeenCalledOnce()
    expect(chosen).toHaveBeenCalledOnce()
    expect(finish).toHaveBeenCalledWith({ ceremony: 'c1', credential: expect.objectContaining({ id: 'cred-1' }) })
    expect(out).toEqual({ result: { id: 1, name: 'Robin' }, credentialId: 'cred-1' })
  })
  it('uses options fetched ahead instead of asking again', async () => {
    const { browser } = fakeBrowser()
    const start = vi.fn(async () => signInOptions)
    await runCeremony({ kind: 'get', options: signInOptions, start, finish: async () => 'ok' }, browser)
    expect(start).not.toHaveBeenCalled()
  })
  it('makes a passkey with create', async () => {
    const { browser, create, get } = fakeBrowser()
    const out = await runCeremony({ kind: 'create', start: async () => addOptions, finish: async (r) => r.ceremony }, browser)
    expect(create).toHaveBeenCalledOnce()
    expect(get).not.toHaveBeenCalled()
    expect(out).toEqual({ result: 'c2', credentialId: 'cred-new' })
  })
  it('names the stage that failed, with the passkey once the browser gave one', async () => {
    const refused = new ApiError(new Response(null, { status: 401 }), { detail: 'that passkey didn\'t work here' })
    const start = await runCeremony({ kind: 'get', start: async () => { throw new TypeError('Failed to fetch') }, finish: async () => 0 }, fakeBrowser().browser).catch((e) => e)
    expect(start).toBeInstanceOf(PasskeyCeremonyError)
    expect(start).toMatchObject({ stage: 'start', credentialId: undefined })

    const closed = await runCeremony({ kind: 'get', start: async () => signInOptions, finish: async () => 0 }, fakeBrowser({ get: new DOMException('closed', 'NotAllowedError') }).browser).catch((e) => e)
    expect(closed).toMatchObject({ stage: 'browser', credentialId: undefined })
    expect((closed as PasskeyCeremonyError).cause).toMatchObject({ name: 'NotAllowedError' })

    const chosen = vi.fn()
    const finish = await runCeremony({ kind: 'get', start: async () => signInOptions, finish: async () => { throw refused }, onChosen: chosen }, fakeBrowser().browser).catch((e) => e)
    expect(finish).toMatchObject({ stage: 'finish', credentialId: 'cred-1', cause: refused })
    expect(chosen).toHaveBeenCalledOnce()
  })
  it('passes an abort on to the browser', async () => {
    const { browser, get } = fakeBrowser()
    const abort = new AbortController()
    await runCeremony({ kind: 'get', start: async () => signInOptions, finish: async () => 0, mediation: 'conditional', signal: abort.signal }, browser)
    expect((get.mock.calls[0] as unknown as [CredentialRequestOptions])[0].signal).toBe(abort.signal)
  })
})

describe('the browser’s extras', () => {
  it('offers passkeys in the name field only where the browser says it can', async () => {
    expect(await canAutofill(fakeBrowser().browser)).toBe(false)
    expect(await canAutofill(fakeBrowser({ statics: { isConditionalMediationAvailable: async () => true } }).browser)).toBe(true)
    expect(await canAutofill(fakeBrowser({ statics: { isConditionalMediationAvailable: async () => { throw new Error('no') } } }).browser)).toBe(false)
  })
  it('tells the browser a passkey is gone, at this page’s name, where it can be told', async () => {
    const signalUnknownCredential = vi.fn(async () => {})
    expect(await forgetPasskey('cred-1', fakeBrowser({ statics: { signalUnknownCredential } }).browser)).toBe(true)
    expect(signalUnknownCredential).toHaveBeenCalledWith({ rpId: 'media.example.com', credentialId: 'cred-1' })
    expect(await forgetPasskey('cred-1', fakeBrowser().browser)).toBe(false)
    expect(await forgetPasskey('cred-1', fakeBrowser({ statics: { signalUnknownCredential: async () => { throw new Error('no') } } }).browser)).toBe(false)
  })
})
