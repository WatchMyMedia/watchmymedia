// The browser's side of a passkey: asks the server for a ceremony's options,
// hands them to the browser's own passkey window, and sends its reply back.
// Sign-in, Add a passkey, the password dialog and Change password all run
// through runCeremony. Pages load this file only when they need it, so it
// isn't in the first bundle; nothing here touches the browser until called.

import { b64urlToBytes, bytesToB64url, PasskeyCeremonyError } from './passkeys'

// The words for a failure come with this code, so pages that load it for a
// ceremony have them, and the first bundle doesn't.
export { passkeyMessage } from './passkeyMessages'

/** What the server gives for a ceremony, and what goes back. */
export type CeremonyOptions = { ceremony: string; publicKey: Record<string, unknown> }
export type CeremonyReply = { ceremony: string; credential: Record<string, unknown> }

/** A passkey the browser made or chose: its id, and its reply as JSON. */
export type Chosen = { credentialId: string; credential: Record<string, unknown> }

type Json = Record<string, unknown>

/** The parts of PublicKeyCredential used here; the newer ones are optional. */
type CredentialStatics = {
  parseCreationOptionsFromJSON?: (options: Json) => PublicKeyCredentialCreationOptions
  parseRequestOptionsFromJSON?: (options: Json) => PublicKeyCredentialRequestOptions
  isConditionalMediationAvailable?: () => Promise<boolean>
  signalUnknownCredential?: (options: { rpId: string; credentialId: string }) => Promise<void>
}

/** What the browser gives a ceremony; tests hand in a fake. */
export type PasskeyBrowser = {
  credentials: Pick<CredentialsContainer, 'get' | 'create'>
  statics?: CredentialStatics
  hostname: string
}

function thisBrowser(): PasskeyBrowser {
  const statics = (globalThis as unknown as { PublicKeyCredential?: CredentialStatics }).PublicKeyCredential
  return { credentials: navigator.credentials, statics, hostname: location.hostname }
}

// The browser's JSON helpers do this where they exist (Chrome 129, Safari
// 18.4, Firefox 119); older browsers get the same from these few lines.

function descriptors(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
  if (!Array.isArray(list)) return undefined
  return list.map((d: Json) => ({ ...d, type: 'public-key', id: b64urlToBytes(String(d.id)) }) as PublicKeyCredentialDescriptor)
}

export function requestOptions(json: Json, statics?: CredentialStatics): PublicKeyCredentialRequestOptions {
  if (statics?.parseRequestOptionsFromJSON) return statics.parseRequestOptionsFromJSON(json)
  return { ...json, challenge: b64urlToBytes(String(json.challenge)), allowCredentials: descriptors(json.allowCredentials) } as unknown as PublicKeyCredentialRequestOptions
}

export function creationOptions(json: Json, statics?: CredentialStatics): PublicKeyCredentialCreationOptions {
  if (statics?.parseCreationOptionsFromJSON) return statics.parseCreationOptionsFromJSON(json)
  const user = json.user as Json
  return {
    ...json,
    challenge: b64urlToBytes(String(json.challenge)),
    user: { ...user, id: b64urlToBytes(String(user.id)) },
    excludeCredentials: descriptors(json.excludeCredentials),
  } as unknown as PublicKeyCredentialCreationOptions
}

type Reply = PublicKeyCredential & { toJSON?: () => Json }

/** The browser's reply as the server takes it: PublicKeyCredential.toJSON(), or the same by hand. */
export function credentialJSON(c: Reply): Json {
  if (typeof c.toJSON === 'function') return c.toJSON()
  const r = c.response as AuthenticatorResponse & Partial<AuthenticatorAttestationResponse & AuthenticatorAssertionResponse>
  const base = {
    id: c.id,
    rawId: bytesToB64url(c.rawId),
    type: c.type,
    authenticatorAttachment: c.authenticatorAttachment ?? undefined,
    clientExtensionResults: c.getClientExtensionResults?.() ?? {},
  }
  const clientDataJSON = bytesToB64url(r.clientDataJSON)
  if (r.attestationObject) {
    return { ...base, response: { clientDataJSON, attestationObject: bytesToB64url(r.attestationObject), transports: r.getTransports?.() ?? [] } }
  }
  return {
    ...base,
    response: {
      clientDataJSON,
      authenticatorData: bytesToB64url(r.authenticatorData!),
      signature: bytesToB64url(r.signature!),
      userHandle: r.userHandle ? bytesToB64url(r.userHandle) : undefined,
    },
  }
}

function chosen(c: Credential | null): Chosen {
  // A browser that gives nothing back is treated as a closed window.
  if (!c) throw new DOMException('No passkey was chosen.', 'NotAllowedError')
  return { credentialId: c.id, credential: credentialJSON(c as Reply) }
}

export type Mediation = 'conditional' | 'optional'

/** Asks the browser for a passkey. `conditional` offers them in the name field's list. */
export async function getPasskey(publicKey: Json, how: { mediation?: Mediation; signal?: AbortSignal } = {}, browser = thisBrowser()): Promise<Chosen> {
  const options = requestOptions(publicKey, browser.statics)
  return chosen(await browser.credentials.get({ publicKey: options, mediation: how.mediation, signal: how.signal }))
}

/** Asks the browser to make a passkey. */
export async function createPasskey(publicKey: Json, how: { signal?: AbortSignal } = {}, browser = thisBrowser()): Promise<Chosen> {
  return chosen(await browser.credentials.create({ publicKey: creationOptions(publicKey, browser.statics), signal: how.signal }))
}

/**
 * One ceremony from end to end: the options (fetched with `start`, or
 * `options` already fetched), the browser's window, then `finish` with the
 * reply. A failure is a PasskeyCeremonyError naming its stage, with the
 * passkey's id once the browser gave one.
 */
export async function runCeremony<T>(c: {
  kind: 'get' | 'create'
  start: () => Promise<CeremonyOptions>
  finish: (reply: CeremonyReply) => Promise<T>
  options?: CeremonyOptions
  mediation?: Mediation
  signal?: AbortSignal
  /** Called once the browser gave a passkey, before the reply is sent. */
  onChosen?: () => void
}, browser = thisBrowser()): Promise<{ result: T; credentialId: string }> {
  let options = c.options
  if (!options) {
    try {
      options = await c.start()
    } catch (e) {
      throw new PasskeyCeremonyError('start', e)
    }
  }
  let made: Chosen
  try {
    made = c.kind === 'get' ? await getPasskey(options.publicKey, c, browser) : await createPasskey(options.publicKey, c, browser)
  } catch (e) {
    throw new PasskeyCeremonyError('browser', e)
  }
  c.onChosen?.()
  try {
    return { result: await c.finish({ ceremony: options.ceremony, credential: made.credential }), credentialId: made.credentialId }
  } catch (e) {
    throw new PasskeyCeremonyError('finish', e, made.credentialId)
  }
}

/** Whether the name field's list can offer passkeys in this browser. */
export async function canAutofill(browser = thisBrowser()): Promise<boolean> {
  try {
    return !!(await browser.statics?.isConditionalMediationAvailable?.())
  } catch {
    return false
  }
}

/**
 * Tells the browser a passkey is gone, so the password manager can drop
 * it. False where the browser can't be told (Firefox) or refused.
 */
export async function forgetPasskey(credentialId: string, browser = thisBrowser()): Promise<boolean> {
  const signal = browser.statics?.signalUnknownCredential
  if (!signal) return false
  try {
    await signal.call(browser.statics, { rpId: browser.hostname, credentialId })
    return true
  } catch {
    return false
  }
}
