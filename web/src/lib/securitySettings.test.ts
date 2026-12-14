import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { ASKS_PASSWORD_AWAY, PROTECTION_STEPS, checksUsed, keysRefusal, protectionAddress, protectionHref, remoteAdminRefusal, resolveProtection, turnOffRefusal, whereYouAre, type ProtectionState } from './securitySettings'

const refused = (status: number, detail: string) => new ApiError(new Response('', { status }), { detail })
const off: ProtectionState = { saved: null, enabled: false, gotKeys: null, tried: false }
const turnstileOn: ProtectionState = { ...off, saved: 'turnstile', enabled: true }
const open = (step: string | undefined, rest: string | undefined, s: ProtectionState) => {
  const r = resolveProtection(protectionAddress(step, rest), s)
  return `${r.check ?? '-'}/${r.step.key}`
}

describe('Turn on sign-in protection', () => {
  it('chooses a check first, and asks for the password away from home on Enter keys only', () => {
    expect(PROTECTION_STEPS.map((s) => s.key)).toEqual(['choose', 'get', 'keys', 'try', 'on'])
    expect(PROTECTION_STEPS.filter((s) => s.guarded).map((s) => s.key)).toEqual(['keys'])
  })
  it('reads the check and step from the address, and today’s addresses without a check', () => {
    expect(protectionAddress('recaptcha', 'keys')).toEqual({ check: 'recaptcha', step: 'keys' })
    expect(protectionAddress('turnstile', undefined)).toEqual({ check: 'turnstile', step: undefined })
    expect(protectionAddress('keys', undefined)).toEqual({ check: null, step: 'keys' })
    expect(protectionAddress(undefined, undefined)).toEqual({ check: null, step: undefined })
    expect(protectionHref('recaptcha', 'try')).toBe('/settings/security/sign-in-protection/recaptcha/try')
    expect(protectionHref('recaptcha', 'choose')).toBe('/settings/security/sign-in-protection/choose')
    expect(protectionHref(null, 'keys')).toBe('/settings/security/sign-in-protection/choose')
  })
  it('opens Choose a check while protection is off and the address names no check', () => {
    expect(open(undefined, undefined, off)).toBe('-/choose')
    expect(open('keys', undefined, off)).toBe('-/choose')
    expect(open('choose', undefined, off)).toBe('-/choose')
  })
  it('starts each check at Get keys, and Enter keys once the admin has that check’s keys', () => {
    expect(open('recaptcha', undefined, off)).toBe('recaptcha/get')
    expect(open('recaptcha', 'keys', off)).toBe('recaptcha/get')
    expect(open('recaptcha', 'keys', { ...off, gotKeys: 'recaptcha' })).toBe('recaptcha/keys')
    // "I have my keys" for one check isn't for the other.
    expect(open('turnstile', 'keys', { ...off, gotKeys: 'recaptcha' })).toBe('turnstile/get')
  })
  it('opens Try it only once the check is on, and On only once it passed', () => {
    expect(open('turnstile', 'try', { ...off, gotKeys: 'turnstile' })).toBe('turnstile/keys')
    expect(open('turnstile', 'on', turnstileOn)).toBe('turnstile/try')
    expect(open('turnstile', 'on', { ...turnstileOn, tried: true })).toBe('turnstile/on')
  })
  it('opens Try it after the reload that follows saving the keys', () => {
    // Saved keys stand in for "I have my keys", which the reload forgets.
    expect(open('recaptcha', 'try', { ...off, saved: 'recaptcha', enabled: true })).toBe('recaptcha/try')
    expect(open('recaptcha', undefined, { ...off, saved: 'recaptcha', enabled: true })).toBe('recaptcha/try')
  })
  it('sends today’s addresses to the check that’s on: Change keys, Try it', () => {
    expect(open('keys', undefined, turnstileOn)).toBe('turnstile/keys')
    expect(open('try', undefined, turnstileOn)).toBe('turnstile/try')
    expect(open(undefined, undefined, turnstileOn)).toBe('turnstile/try')
  })
  it('switches to the other check from its Get keys, not the check that’s on', () => {
    expect(open('recaptcha', 'get', turnstileOn)).toBe('recaptcha/get')
    expect(open('recaptcha', 'try', turnstileOn)).toBe('recaptcha/get')
    expect(open('recaptcha', 'keys', { ...turnstileOn, gotKeys: 'recaptcha' })).toBe('recaptcha/keys')
    // Choose stays open while a check is on.
    expect(open('choose', undefined, turnstileOn)).toBe('turnstile/choose')
  })
  it('lets a check’s Change keys reopen Enter keys while it’s on', () => {
    expect(open('recaptcha', 'keys', { ...off, saved: 'recaptcha', enabled: true })).toBe('recaptcha/keys')
  })
})

describe('refusals', () => {
  it('reads the server’s problem type before its words', () => {
    const typed = (status: number, name: string) => new ApiError(new Response(null, { status }), { detail: 'words this page doesn’t know', type: `https://watchmy.media/problems/${name}` })
    expect(keysRefusal(typed(503, 'sign-in-check-unavailable'), 'recaptcha')).toEqual({ title: 'Couldn’t reach Google to check the keys', text: 'Nothing was saved. Check the server’s internet connection and try again.' })
    expect(keysRefusal(typed(503, 'sign-in-check-over-quota'), 'recaptcha')).toEqual({ title: 'Google’s free checks for this month are used up', text: 'Nothing was saved, and sign-in works as before.' })
    // Without a type, today's words decide.
    expect(keysRefusal(refused(503, 'could not reach Cloudflare to check the secret key; try again in a minute'), 'turnstile').title).toBe('Couldn’t reach Cloudflare to check the keys')
  })
  it('words a secret the check’s company refused, under the secret', () => {
    expect(keysRefusal(refused(422, 'the secret key was refused by Cloudflare; copy it again from the Turnstile widget’s settings'), 'turnstile')).toEqual({
      field: 'secret',
      title: 'Cloudflare didn’t accept the secret key',
      text: 'Nothing was saved, and sign-in works as before. Copy the secret key again from the widget’s page. It starts with 0x.',
    })
    expect(keysRefusal(refused(422, 'the secret key was refused by Google; copy the legacy secret key again'), 'recaptcha')).toEqual({
      field: 'secret',
      title: 'Google didn’t accept the secret key',
      text: 'Nothing was saved, and sign-in works as before. Copy the legacy secret key again from the key’s Integration tab › Use legacy key. It starts with 6L.',
    })
  })
  it('asks for a missing secret', () => {
    expect(keysRefusal(refused(422, 'enter the secret key too'), 'recaptcha')).toEqual({ field: 'secret', text: 'Enter the secret key too.' })
  })
  it('names keys made for the other check, both ways', () => {
    const google = keysRefusal(refused(422, 'those look like Turnstile keys, not reCAPTCHA ones; copy …'), 'recaptcha')
    expect(google.title).toBe('Those look like Turnstile keys')
    expect(google.text).toMatch(/You chose Google reCAPTCHA: copy the site key and the legacy secret key .* Or go back and choose Cloudflare Turnstile\.$/)
    const cloudflare = keysRefusal(refused(422, 'those look like reCAPTCHA keys, not Turnstile ones; copy …'), 'turnstile')
    expect(cloudflare.title).toBe('Those look like reCAPTCHA keys')
    expect(cloudflare.text).toMatch(/You chose Cloudflare Turnstile: .* Or go back and choose Google reCAPTCHA\.$/)
  })
  it('words keys that aren’t keys, the company out of reach, and keys from config', () => {
    expect(keysRefusal(refused(422, 'that does not look like a Turnstile key; copy …'), 'turnstile').title).toBe('Those don’t look like Turnstile keys')
    expect(keysRefusal(refused(422, 'that does not look like a reCAPTCHA key; copy …'), 'recaptcha')).toEqual({
      title: 'Those don’t look like reCAPTCHA keys',
      text: 'Nothing was saved, and sign-in works as before. Copy the site key and the legacy secret key from the key’s Integration tab in Google Cloud (Use legacy key). Both start with 6L.',
    })
    expect(keysRefusal(refused(503, 'could not reach Cloudflare to check the secret key; try again in a minute'), 'turnstile')).toEqual({
      title: 'Couldn’t reach Cloudflare to check the keys',
      text: 'Nothing was saved. Check the server’s internet connection and try again.',
    })
    expect(keysRefusal(refused(503, 'could not reach Google to check the secret key; try again in a minute'), 'recaptcha').title).toBe('Couldn’t reach Google to check the keys')
    expect(keysRefusal(refused(503, 'sign-in protection is not available'), 'recaptcha').title).toBe('Sign-in protection isn’t available on this server')
    expect(keysRefusal(refused(409, 'sign-in protection is set in config.yaml or the environment (auth.recaptcha)'), 'recaptcha').title).toBe('Set in config.yaml')
    expect(keysRefusal(refused(500, ''), 'turnstile').text).toMatch(/nothing was saved/i)
  })
  it('words turning protection off and the remote admin switch', () => {
    expect(turnOffRefusal(refused(409, 'set in config'))).toMatch(/config.yaml/)
    expect(remoteAdminRefusal(refused(403, 'turn remote admin on from your home network or tailnet'))).toBe('It can only be turned on from your home network or tailnet.')
    expect(remoteAdminRefusal(refused(409, 'remote admin is set by network.remote_admin'))).toMatch(/^It’s set by network.remote_admin/)
  })
})

describe('Google’s free checks', () => {
  it('counts this month’s checks against the free limit, and warns past 8,000', () => {
    expect(checksUsed({ provider: 'recaptcha', checksThisMonth: 1240, freeChecks: 10000 })).toEqual({ text: 'About 1,240 of Google’s 10,000 free checks used this month.', warn: false })
    expect(checksUsed({ provider: 'recaptcha', checksThisMonth: 8000, freeChecks: 10000 })?.warn).toBe(false)
    expect(checksUsed({ provider: 'recaptcha', checksThisMonth: 8001, freeChecks: 10000 })?.warn).toBe(true)
    expect(checksUsed({ provider: 'recaptcha', freeChecks: 10000 })?.text).toBe('About 0 of Google’s 10,000 free checks used this month.')
  })
  it('says nothing for a check without a limit', () => {
    expect(checksUsed({ provider: 'turnstile' })).toBeNull()
    expect(checksUsed({})).toBeNull()
  })
})

describe('Where you are now', () => {
  it('says home plainly', () => {
    expect(whereYouAre({ away: false, minutes: 0 }).where).toBe('at home')
  })
  it('says how long a confirmed password still lasts away from home', () => {
    expect(whereYouAre({ away: true, minutes: 6 })).toEqual({
      where: 'away from home',
      text: 'connected over HTTPS. Server settings are open, and the riskier ones ask for your password. You confirmed it 4 minutes ago, so you won’t be asked again for 6 minutes.',
    })
    expect(whereYouAre({ away: true, minutes: 10 }).text).toMatch(/confirmed it just now, so you won’t be asked again for 10 minutes/)
    expect(whereYouAre({ away: true, minutes: 1 }).text).toMatch(/9 minutes ago, so you won’t be asked again for 1 minute\./)
    expect(whereYouAre({ away: true, minutes: 0 }).text).toMatch(/asked the next time/)
  })
})

// The server's API handlers, read as text: each `requireConfirmed(ctx, deps,
// "operation", …)` call is an action that asks for the password away from home.
const handlers = import.meta.glob<string>(['../../../server/internal/api/*.go', '!../../../server/internal/api/*_test.go'], { query: '?raw', import: 'default', eager: true })
const guardedOnServer = new Set(Object.values(handlers).flatMap((src) => [...src.matchAll(/requireConfirmed\([^,()]*(?:\([^)]*\))?,\s*deps,\s*"(\w+)"/g)].map((m) => m[1])))

describe('what asks for the password away from home', () => {
  it('reads the server’s handlers', () => {
    expect(Object.keys(handlers).length).toBeGreaterThan(10)
    expect(guardedOnServer).toContain('deleteLibrary')
  })

  it('lists every action the server guards, and only those', () => {
    const listed = new Set(ASKS_PASSWORD_AWAY.flatMap((g) => g.operations))
    expect([...guardedOnServer].filter((op) => !listed.has(op)).sort(), 'guarded by the server, missing from Settings › Security').toEqual([])
    expect([...listed].filter((op) => !guardedOnServer.has(op)).sort(), 'listed on Settings › Security, not guarded by the server').toEqual([])
  })

  it('names library folders, limits and someone’s passkeys', () => {
    const words = ASKS_PASSWORD_AWAY.map((g) => g.words).join('\n')
    expect(words).toMatch(/folder to a library, moving one to another, or removing one/)
    expect(words).toMatch(/someone’s limits, or allowing or hiding a title/)
    expect(words).toMatch(/removing someone’s passkeys/)
    expect(words).toMatch(/sign-in for a NAS or another computer, or removing one/)
  })

  it('says each line once', () => {
    const words = ASKS_PASSWORD_AWAY.map((g) => g.words)
    expect(new Set(words).size).toBe(words.length)
  })
})
