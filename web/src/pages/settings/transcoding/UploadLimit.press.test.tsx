// @vitest-environment happy-dom
import { act } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CONFIRM_PASSWORD_TYPE } from '../../../api/withConfirm'
import { SaveBarHost } from '../../../components/settings/SaveBar'
import { draw, fakeServer, key, pass, person, press, type, type Drawn, saveBar, isOff } from '../../../testing/press'
import { UploadLimitPage } from './UploadLimit'

// The remote upload limit: one draft, held to the revision it was started
// from, so a limit another admin saves meanwhile is never overwritten unseen.

type Change = { upload: { bps: number; enforce: boolean; expectedPolicyRevision?: number } }

function stand() {
  const s = fakeServer()
  const upload = { configuredBps: 40_000_000, enforcing: true, policyRevision: 3, reservedBps: 0, deliveredBps: 0, deliveredBytes: 0, pacedBytes: 0, waitNanos: 0, activeViews: 0, activeDownloads: 0, generation: 1 }
  const answer = { refuse: null as null | { status: number; body: unknown } }
  const keep = (bps: number, enforce: boolean) => { Object.assign(upload, { configuredBps: bps, enforcing: enforce }); upload.policyRevision++ }
  s.on('GET', '/api/settings', () => ({ status: 200, body: { hwaccel: 'auto', upload } }))
  s.on('PUT', '/api/settings', ({ body }) => {
    if (answer.refuse) return answer.refuse
    const { bps, enforce, expectedPolicyRevision } = (body as Change).upload
    if (expectedPolicyRevision !== upload.policyRevision) return { status: 409, body: { title: 'Conflict', status: 409, detail: 'the upload limit was changed elsewhere' } }
    keep(bps, enforce)
    return { status: 200, body: { hwaccel: 'auto', upload } }
  })
  return { answer, /** Another admin saves a limit. */ elsewhere: keep, sent: () => s.to('PUT', '/api/settings').map((r) => (r.body as Change).upload) }
}

const page = (auth = person(true)) => draw(<><UploadLimitPage /><SaveBarHost /></>, { path: '/settings/transcoding/upload-limit', auth })
const bar = () => saveBar()?.textContent
const limit = (d: Drawn) => d.input(/^Limit/)
const enforce = () => document.querySelector<HTMLInputElement>('input[name="enforce"]')!
/** What the page adds to the bar's refusal: its words, how many buttons it has, and whether it is announced a second time. */
const message = () => {
  const el = [...document.querySelectorAll('div')].find((x) => x.firstElementChild?.tagName === 'B' && x.firstElementChild.textContent === 'Someone else changed this while you were here')
  return el && { words: el.textContent, buttons: el.querySelectorAll('button').length, alert: el.matches('[role="alert"]') }
}
const alerts = () => document.querySelectorAll('[role="alert"]').length

const MEANWHILE = 'Not saved Someone else changed this while you were here.Use the latest valuesSave mine anyway'

afterEach(() => { vi.useRealTimers() })

describe('Remote upload limit', () => {
  it('shows no bar until something changes, marks what did, and Discard puts it back', async () => {
    const s = stand()
    const d = await page()
    expect(bar()).toBeUndefined()
    expect(d.words()).not.toContain('Changed')
    await type(limit(d), '35')
    expect(bar()).toBe('Unsaved changes Remote upload limitDiscardSave')
    expect(d.words()).toContain('Limit Changed')
    expect(d.words()).not.toContain('Enforce the limit Changed')
    await press(enforce())
    expect(d.words()).toContain('Enforce the limit Changed')
    await press(d.button('Discard'))
    expect(bar()).toBeUndefined()
    expect(d.words()).not.toContain('Changed')
    expect(limit(d).value).toBe('40')
    expect(enforce().checked).toBe(true)
    expect(s.sent()).toEqual([])
  })

  it('shows no bar for a limit finer than the field takes, until it is changed', async () => {
    const s = stand()
    s.elsewhere(1_234_567, true)
    const d = await page()
    expect(limit(d).value).toBe('1.234567')
    expect(bar()).toBeUndefined()
    await type(limit(d), '1.5')
    expect(bar()).toBe('Unsaved changes Remote upload limitDiscardSave')
  })

  it('saves on Enter, and says what the limit now does in the bar and under the fields', async () => {
    const s = stand()
    const d = await page()
    await type(limit(d), '35')
    await key(limit(d), 'Enter')
    expect(s.sent()).toEqual([{ bps: 35_000_000, enforce: true, expectedPolicyRevision: 3 }])
    expect(bar()).toBe('Saved Remote streams now share 35 Mbps, paced to fit, from the next segment on.')
    expect(d.words()).toContain('Saved. Remote streams now share 35 Mbps, paced to fit, from the next segment on.')
    expect(limit(d).value).toBe('35')
    // The next change starts from what was just saved.
    await press(enforce())
    expect(d.words()).not.toContain('Saved.')
    await press(d.button('Save'))
    expect(s.sent()[1]).toEqual({ bps: 35_000_000, enforce: false, expectedPolicyRevision: 4 })
  })

  it('turns Save off while the number can’t be read', async () => {
    const s = stand()
    const d = await page()
    await type(limit(d), '35 or so')
    expect(bar()).toBe('Unsaved changes Remote upload limitFix the limit first.DiscardSave')
    expect(isOff(d.button('Save'))).toBe(true)
    await key(limit(d), 'Enter')
    expect(s.sent()).toEqual([])
  })

  it('keeps the draft when it is refused, with why said once, by the bar, and tries again', async () => {
    const s = stand()
    const d = await page()
    await type(limit(d), '35')
    s.answer.refuse = { status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the settings file could not be written' } }
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved The settings file could not be written.DiscardTry again')
    expect(alerts()).toBe(1)
    expect(limit(d).value).toBe('35')
    s.answer.refuse = null
    await press(d.button('Try again'))
    expect(bar()).toContain('Saved Remote streams now share 35 Mbps')
    expect(alerts()).toBe(0)
  })

  it('says a refusal for someone else’s change with both ways out in the bar, and saves mine against what is there now', async () => {
    const s = stand()
    const d = await page()
    await type(limit(d), '35')
    s.elsewhere(20_000_000, true)
    await press(d.button('Save'))
    expect(bar()).toBe(MEANWHILE)
    expect(message()).toEqual({ words: 'Someone else changed this while you were hereIt’s now 20 Mbps, enforced. Your change wasn’t saved.', buttons: 0, alert: false })
    expect(alerts()).toBe(1)
    expect(limit(d).value).toBe('35')
    await press(d.button('Save mine anyway'))
    expect(s.sent().map((u) => u.expectedPolicyRevision)).toEqual([3, 4])
    expect(s.sent()[1].bps).toBe(35_000_000)
    expect(bar()).toContain('Saved Remote streams now share 35 Mbps')
    expect(message()).toBeUndefined()
  })

  it('says so before Save when the change arrives while the draft is open, and Use the latest values drops the draft', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const s = stand()
    const d = await page()
    await act(async () => limit(d).focus())
    await type(limit(d), '35')
    s.elsewhere(20_000_000, false)
    await pass(15_000)
    expect(bar()).toBe(MEANWHILE)
    expect(message()!.words).toContain('It’s now 20 Mbps, measured only.')
    // Said without taking the field from under the typing.
    expect(document.activeElement).toBe(limit(d))
    await press(d.button('Use the latest values'))
    expect(bar()).toBeUndefined()
    expect(message()).toBeUndefined()
    expect(limit(d).value).toBe('20')
    expect(enforce().checked).toBe(false)
    expect(s.sent()).toEqual([])
  })

  it('has nothing left to ask when someone else saved the same limit, and starts afresh from it', async () => {
    const s = stand()
    const d = await page()
    await type(limit(d), '35')
    s.elsewhere(35_000_000, true)
    await press(d.button('Save'))
    expect(bar()).toBeUndefined()
    expect(message()).toBeUndefined()
    await type(limit(d), '30')
    expect(bar()).toBe('Unsaved changes Remote upload limitDiscardSave')
    await press(d.button('Save'))
    expect(s.sent()[1]).toEqual({ bps: 30_000_000, enforce: true, expectedPolicyRevision: 4 })
  })

  it('says nothing when the password dialog is canceled, and keeps the draft', async () => {
    const s = stand()
    const d = await page(person(true, { onAdminNetwork: false }))
    await type(limit(d), '35')
    // With no password dialog drawn here, asking for one ends as a cancel does.
    s.answer.refuse = { status: 403, body: { title: 'Forbidden', status: 403, type: CONFIRM_PASSWORD_TYPE } }
    await press(d.button('Save (asks for your password)'))
    expect(s.sent()).toHaveLength(1)
    expect(bar()).toContain('Unsaved changes Remote upload limit')
    expect(message()).toBeUndefined()
    expect(limit(d).value).toBe('35')
  })

  it('carries the lock on what asks for the password away from home', async () => {
    const s = stand()
    const d = await page(person(true, { onAdminNetwork: false }))
    await type(limit(d), '35')
    expect(bar()).toContain('Away from home, this asks for your password.')
    expect(d.button('Save (asks for your password)')).toBeDefined()
    s.elsewhere(20_000_000, true)
    await press(d.button('Save (asks for your password)'))
    expect(d.button('Save mine anyway (asks for your password)')).toBeDefined()
    expect(d.button('Use the latest values')).toBeDefined()
  })
})
