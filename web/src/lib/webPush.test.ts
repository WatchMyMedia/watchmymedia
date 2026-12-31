import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { b64urlToBytes } from './passkeys'
import {
  browserLine, canWebPush, failureLine, homeScreenWords, httpWords, onLine, ownerOfDevice, ownerOfHost, pushDay, pushDescription, pushDevice, pushFailure,
  pushLabel, pushPlace, pushRow, REFUSED_LINE, removedLine, removeName, sameKey, turnOffPush, turnOnPush, waitingLine, type PushBrowserParts, type PushDevice,
  type PushServerParts, type PushTask, type WebPushSubscription,
} from './webPush'

const UA = {
  chromeMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  safariMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15',
  firefoxWindows: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0',
  edgeWindows: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0',
  iPhone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1',
  chromeIPhone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1',
  chromeAndroid: 'Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36',
  samsung: 'Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/26.0 Chrome/122.0.0.0 Mobile Safari/537.36',
  chromebook: 'Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  firefoxLinux: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0',
}

const chromeMac = pushDevice(UA.chromeMac)
const iPhoneApp = pushDevice(UA.iPhone, 5, true)

describe('the level', () => {
  it('starts at 45', () => {
    expect(canWebPush(44)).toBe(false)
    expect(canWebPush(45)).toBe(true)
    expect(canWebPush(undefined)).toBe(false)
  })
})

describe('the browser', () => {
  it('reads the browser and the device from the user agent', () => {
    expect(chromeMac).toEqual({ browser: 'Chrome', system: 'Mac', homeScreen: false })
    expect(pushDevice(UA.safariMac).browser).toBe('Safari')
    expect(pushDevice(UA.firefoxWindows)).toMatchObject({ browser: 'Firefox', system: 'Windows' })
    expect(pushDevice(UA.edgeWindows).browser).toBe('Edge')
    expect(pushDevice(UA.iPhone)).toMatchObject({ browser: 'Safari', system: 'iPhone' })
    expect(pushDevice(UA.chromeIPhone)).toMatchObject({ browser: 'Chrome', system: 'iPhone' })
    expect(pushDevice(UA.chromeAndroid)).toMatchObject({ browser: 'Chrome', system: 'Android' })
    expect(pushDevice(UA.samsung).browser).toBe('Samsung Internet')
    expect(pushDevice(UA.chromebook).system).toBe('Chromebook')
    expect(pushDevice(UA.firefoxLinux).system).toBe('Linux')
    expect(pushDevice('Something else')).toEqual({ homeScreen: false })
  })

  it('takes a Mac with a touch screen for the iPad it is', () => {
    expect(pushDevice(UA.safariMac, 5).system).toBe('iPad')
    expect(pushDevice(UA.safariMac, 0).system).toBe('Mac')
  })

  it('names the browser as the list shows it', () => {
    expect(pushLabel(chromeMac)).toBe('Chrome on a Mac')
    expect(pushLabel(pushDevice(UA.firefoxWindows))).toBe('Firefox on Windows')
    expect(pushLabel(pushDevice(UA.chromeAndroid))).toBe('Chrome on Android')
    expect(pushLabel(iPhoneApp)).toBe('WatchMyMedia on an iPhone')
    expect(pushLabel(pushDevice(UA.safariMac, 5, true))).toBe('WatchMyMedia on an iPad')
    expect(pushLabel(pushDevice('Something else'))).toBeUndefined()
  })

  it('knows where it can be turned on', () => {
    expect(pushPlace({ secure: false, push: false, device: chromeMac })).toBe('http')
    expect(pushPlace({ secure: true, push: true, device: chromeMac })).toBe('ok')
    // Safari in a tab on an iPhone has no push: only a Home Screen web app does.
    expect(pushPlace({ secure: true, push: false, device: pushDevice(UA.iPhone) })).toBe('homeScreen')
    expect(pushPlace({ secure: true, push: true, device: iPhoneApp })).toBe('ok')
    expect(pushPlace({ secure: true, push: false, device: iPhoneApp })).toBe('unsupported')
    expect(pushPlace({ secure: true, push: false, device: chromeMac })).toBe('unsupported')
  })

  it('says how to add the Home Screen app, in that browser', () => {
    expect(homeScreenWords(pushDevice(UA.iPhone))).toEqual({
      title: 'On iPhone, notifications come to WatchMyMedia on your Home Screen',
      body: 'Safari can’t show them to a page in a tab. New episodes still show as a banner while WatchMyMedia is open here.',
      steps: ['Tap Share in Safari’s toolbar.', 'Tap Add to Home Screen, then Add.', 'Open WatchMyMedia from your Home Screen, sign in, and turn this on there.'],
    })
    expect(homeScreenWords(pushDevice(UA.chromeIPhone)).steps[0]).toBe('Tap Share.')
    expect(homeScreenWords(pushDevice(UA.safariMac, 5)).title).toMatch(/^On iPad,/)
  })

  it('names the page’s own address on plain http', () => {
    const w = httpWords('http://192.0.2.20:8096')
    expect(w.before + w.link + w.after).toBe(
      'This page is open at http://192.0.2.20:8096, and browsers only allow notifications on an https:// address. Open WatchMyMedia at its https:// address if your server has one. If it hasn’t, whoever runs your server can give it one: Reach your server from anywhere on watchmy.media shows how.',
    )
  })
})

describe('the push service', () => {
  it('knows the makers’ services by host', () => {
    expect(ownerOfHost('fcm.googleapis.com')).toBe('Google')
    expect(ownerOfHost('updates.push.services.mozilla.com')).toBe('Mozilla')
    expect(ownerOfHost('web.push.apple.com')).toBe('Apple')
    expect(ownerOfHost('wns2-par02p.notify.windows.com')).toBe('Microsoft')
    expect(ownerOfHost('push.example.com')).toBeUndefined()
    expect(ownerOfHost(undefined)).toBeUndefined()
  })

  it('guesses the maker from the browser before there is a subscription', () => {
    expect(ownerOfDevice(chromeMac)).toBe('Google')
    expect(ownerOfDevice(pushDevice(UA.safariMac))).toBe('Apple')
    expect(ownerOfDevice(iPhoneApp)).toBe('Apple')
    expect(ownerOfDevice(pushDevice(UA.chromeIPhone))).toBe('Apple')
    expect(ownerOfDevice(pushDevice(UA.firefoxWindows))).toBe('Mozilla')
    expect(ownerOfDevice(pushDevice(UA.edgeWindows))).toBe('Microsoft')
    expect(ownerOfDevice(pushDevice('Something else'))).toBeUndefined()
  })

  it('says who carries the notice and what they see', () => {
    expect(pushDescription(chromeMac, 'Google')).toBe(
      'Your server sends new episodes to this browser through Google’s push service. The notice is locked so only this browser can read it: Google sees that one was sent, its size and when.',
    )
    expect(pushDescription(iPhoneApp, 'Apple')).toBe(
      'Your server sends new episodes to this iPhone through Apple’s push service. The notice is locked so only this iPhone can read it: Apple sees that one was sent, its size and when.',
    )
    expect(pushDescription(pushDevice(UA.iPhone), 'Apple')).toMatch(/^Your server sends new episodes to this iPhone through Apple’s push service/)
    expect(pushDescription(pushDevice('Something else'), undefined)).toMatch(/through the push service of your browser’s maker\..*The push service sees/)
  })
})

describe('the row', () => {
  const row = (o: { task?: PushTask; place?: 'ok' | 'http' | 'homeScreen' | 'unsupported'; permission?: NotificationPermission; newEpisodes?: boolean; known?: boolean; on?: boolean; device?: PushDevice }) =>
    pushRow({ place: o.place ?? 'ok', permission: o.permission ?? 'granted', newEpisodes: o.newEpisodes ?? true, known: o.known ?? true, on: o.on ?? false, task: o.task ?? { kind: 'idle' }, device: o.device ?? chromeMac, owner: 'Google' })

  it('is off until turned on', () => {
    expect(row({ permission: 'default' })).toEqual({ checked: false, busy: false, disabled: false, dim: false })
  })

  it('waits on the browser’s prompt, then on the server', () => {
    expect(row({ task: { kind: 'asking' } })).toEqual({ checked: true, busy: true, disabled: true, dim: false, note: { tone: 'wait', text: 'Waiting for Chrome: choose Allow in its prompt at the top left of the window.' } })
    expect(row({ task: { kind: 'turning' } }).note).toEqual({ tone: 'wait', text: 'Turning on…' })
    expect(row({ task: { kind: 'turningOff' } })).toMatchObject({ checked: false, busy: true, disabled: true })
  })

  it('says it is on', () => {
    expect(row({ on: true })).toEqual({ checked: true, busy: false, disabled: false, dim: false, note: { tone: 'ok', text: 'On. This browser gets new episodes even when it’s closed.' } })
    expect(row({ on: true, device: iPhoneApp }).note?.text).toBe('On. This iPhone gets new episodes even when WatchMyMedia is closed.')
  })

  it('says it is off once it is turned off here, and why when it couldn’t be', () => {
    expect(row({ task: { kind: 'turnedOff' } })).toEqual({ checked: false, busy: false, disabled: false, dim: false, note: { tone: 'ok', text: 'Off. This browser gets new episodes only while WatchMyMedia is open.' } })
    expect(row({ task: { kind: 'turnedOff' }, newEpisodes: false }).note?.text).toBe('Turn on New episodes first.')
    expect(row({ task: { kind: 'offFailed' }, on: true })).toMatchObject({ checked: true, note: { tone: 'err', text: 'Couldn’t turn this off, so it’s still on. Check your connection and try again.' } })
  })

  it('stays off after Block, blocked, without New episodes, on http and outside the Home Screen', () => {
    expect(row({ task: { kind: 'refused' }, permission: 'denied' })).toEqual({ checked: false, busy: false, disabled: true, dim: false, note: { tone: 'warn', text: REFUSED_LINE } })
    expect(row({ task: { kind: 'refused' }, permission: 'granted' })).toEqual({ checked: false, busy: false, disabled: false, dim: false })
    expect(row({ permission: 'denied' })).toEqual({ checked: false, busy: false, disabled: true, dim: true, note: { tone: 'warn', text: 'Allow notifications for this site first.' } })
    expect(row({ newEpisodes: false })).toMatchObject({ disabled: true, dim: true, note: { text: 'Turn on New episodes first.' } })
    expect(row({ place: 'http' })).toMatchObject({ checked: false, disabled: true, dim: true, note: { text: 'Needs an https:// address.' } })
    expect(row({ place: 'homeScreen', device: pushDevice(UA.iPhone) })).toMatchObject({ disabled: true, dim: true, note: { text: 'Needs WatchMyMedia on your Home Screen.' } })
    expect(row({ place: 'unsupported' })).toMatchObject({ disabled: true, dim: true })
  })

  it('says why turning on failed, with Try again', () => {
    expect(row({ task: { kind: 'failed', why: 'unreachable' } })).toEqual({
      checked: false, busy: false, disabled: false, dim: false,
      note: { tone: 'err', retry: true, text: 'Couldn’t turn this on: your server couldn’t reach Google’s push service. Nothing was changed, and new episodes still show while WatchMyMedia is open.' },
    })
  })

  it('waits for the browser and the server before it says anything', () => {
    expect(row({ known: false })).toEqual({ checked: false, busy: false, disabled: true, dim: false })
  })

  it('says where each browser’s prompt is', () => {
    expect(waitingLine(pushDevice(UA.safariMac))).toBe('Waiting for Safari: choose Allow in its prompt at the top of the window.')
    expect(waitingLine(pushDevice(UA.chromeAndroid))).toBe('Waiting for Chrome: choose Allow in its prompt.')
    expect(waitingLine(iPhoneApp)).toBe('Waiting for your iPhone: choose Allow.')
    expect(waitingLine(pushDevice('Something else'))).toBe('Waiting for your browser: choose Allow in its prompt.')
    expect(onLine(chromeMac)).toMatch(/^On\./)
  })

  it('words each failure', () => {
    expect(failureLine('browser', chromeMac, 'Google')).toMatch(/^Couldn’t turn this on: this browser couldn’t reach Google’s push service\./)
    expect(failureLine('endpoint', chromeMac, 'Google')).toMatch(/won’t send to the address Google’s push service gave this browser\./)
    expect(failureLine('limit', chromeMac, 'Google')).toMatch(/as many browsers as your server allows\..*Remove one below, then try again\.$/)
    expect(failureLine('server', chromeMac, undefined)).toMatch(/^Couldn’t turn this on: your server didn’t answer\./)
  })
})

describe('the list', () => {
  const now = new Date(2026, 11, 14, 21, 30)
  it('says when each browser was turned on and last sent to', () => {
    expect(pushDay(new Date(2026, 11, 14, 20, 14).toISOString(), now)).toBe('today, 8:14 PM')
    expect(pushDay(new Date(2026, 11, 13, 21, 2).toISOString(), now)).toBe('yesterday, 9:02 PM')
    expect(pushDay(new Date(2026, 11, 3, 10, 0).toISOString(), now)).toBe('3 Dec')
    expect(browserLine({ createdAt: new Date(2026, 11, 14, 20, 14).toISOString() }, now)).toBe('Turned on today, 8:14 PM')
    expect(browserLine({ createdAt: new Date(2026, 11, 3, 10).toISOString(), lastUsedAt: new Date(2026, 11, 13, 21, 2).toISOString() }, now))
      .toBe('Turned on 3 Dec · last notice yesterday, 9:02 PM')
  })

  it('names Remove and what it did', () => {
    expect(removeName({ label: 'Chrome on a Mac', current: true }, chromeMac)).toBe('Remove Chrome on a Mac, this browser')
    expect(removeName({ label: 'Firefox on Windows', current: false }, chromeMac)).toBe('Remove Firefox on Windows')
    expect(removedLine({ label: 'Firefox on Windows', current: false })).toBe('Removed Firefox on Windows. It can be turned on again from Firefox, in this page.')
    expect(removedLine({ label: 'WatchMyMedia on an iPhone', current: false })).toBe('Removed WatchMyMedia on an iPhone. It can be turned on again from WatchMyMedia on an iPhone, in this page.')
    expect(removedLine({ label: 'Chrome on a Mac', current: true })).toBe('Removed Chrome on a Mac. Turn it on again above.')
  })
})

describe('refusals', () => {
  const refusal = (status: number, type?: string) => new ApiError(new Response(null, { status }), type ? { type: `https://watchmy.media/problems/${type}` } : {})
  it('are read by type first, then by status', () => {
    expect(pushFailure(refusal(409, 'push-limit'))).toBe('limit')
    expect(pushFailure(refusal(422, 'push-endpoint'))).toBe('endpoint')
    expect(pushFailure(refusal(409))).toBe('limit')
    expect(pushFailure(refusal(422))).toBe('endpoint')
    expect(pushFailure(refusal(503))).toBe('unreachable')
    expect(pushFailure(refusal(500))).toBe('server')
    expect(pushFailure(new TypeError('Failed to fetch'))).toBe('server')
  })
})

// A stand-in browser and server: the key is the server's, and every call is recorded.
const KEY = 'BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM'
const OTHER_KEY = 'BOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherKe'

function fakeSubscription(key: string, endpoint = 'https://fcm.googleapis.com/fcm/send/abc') {
  return {
    endpoint,
    options: { applicationServerKey: b64urlToBytes(key).buffer, userVisibleOnly: true },
    toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: 'p256', auth: 'secret' } }),
    unsubscribe: vi.fn(async () => true),
  }
}

function fakes(o: { permission?: NotificationPermission; answer?: NotificationPermission; old?: ReturnType<typeof fakeSubscription>; subscribeFails?: boolean; add?: () => Promise<WebPushSubscription>; key?: () => Promise<string>; noManager?: boolean } = {}) {
  let permission = o.permission ?? 'granted'
  const made = fakeSubscription(KEY)
  let current: ReturnType<typeof fakeSubscription> | null = o.old ?? null
  const manager = {
    getSubscription: vi.fn(async () => current),
    subscribe: vi.fn(async () => {
      if (o.subscribeFails) throw new DOMException('Registration failed - push service error', 'AbortError')
      current = made
      return made
    }),
  }
  const browser: PushBrowserParts = {
    permission: () => permission,
    ask: vi.fn(async () => (permission = o.answer ?? 'granted')),
    manager: async () => (o.noManager ? undefined : (manager as unknown as PushManager)),
  }
  const added: WebPushSubscription = { id: 'sub-1', label: 'Chrome on a Mac', pushService: 'fcm.googleapis.com', current: true, createdAt: '2026-12-14T20:14:00Z' }
  const server = {
    key: vi.fn<PushServerParts['key']>(o.key ?? (async () => KEY)),
    add: vi.fn<PushServerParts['add']>(o.add ?? (async () => added)),
    remove: vi.fn<PushServerParts['remove']>(async () => {}),
  } satisfies PushServerParts
  const steps: string[] = []
  const hooks = { label: 'Chrome on a Mac', asking: () => steps.push('asking'), turning: () => steps.push('turning') }
  return { browser, server, manager, made, added, steps, hooks }
}

describe('turning it on', () => {
  it('subscribes with the server’s key and gives the server the subscription and its name', async () => {
    const f = fakes()
    const result = await turnOnPush(f.browser, f.server, f.hooks)
    expect(result).toEqual({ ok: true, subscription: f.added, host: 'fcm.googleapis.com' })
    expect(f.steps).toEqual(['turning'])
    const options = f.manager.subscribe.mock.calls[0] as unknown as [PushSubscriptionOptionsInit]
    expect(options[0].userVisibleOnly).toBe(true)
    expect([...(options[0].applicationServerKey as Uint8Array)]).toEqual([...b64urlToBytes(KEY)])
    expect(f.server.add).toHaveBeenCalledWith({ endpoint: 'https://fcm.googleapis.com/fcm/send/abc', keys: { p256dh: 'p256', auth: 'secret' }, label: 'Chrome on a Mac' })
  })

  it('asks the browser first when it hasn’t been asked', async () => {
    const f = fakes({ permission: 'default' })
    expect((await turnOnPush(f.browser, f.server, f.hooks)).ok).toBe(true)
    expect(f.steps).toEqual(['asking', 'turning'])
  })

  it('stops at Block, and at a prompt closed without an answer', async () => {
    const blocked = fakes({ permission: 'default', answer: 'denied' })
    expect(await turnOnPush(blocked.browser, blocked.server, blocked.hooks)).toEqual({ ok: false, why: 'refused' })
    const closed = fakes({ permission: 'default', answer: 'default' })
    expect(await turnOnPush(closed.browser, closed.server, closed.hooks)).toEqual({ ok: false, why: 'dismissed' })
    expect(closed.server.key).not.toHaveBeenCalled()
  })

  it('keeps a subscription made with the same key', async () => {
    const old = fakeSubscription(KEY, 'https://fcm.googleapis.com/fcm/send/old')
    const f = fakes({ old })
    const result = await turnOnPush(f.browser, f.server, f.hooks)
    expect(result.ok && result.host).toBe('fcm.googleapis.com')
    expect(f.manager.subscribe).not.toHaveBeenCalled()
    expect(old.unsubscribe).not.toHaveBeenCalled()
    expect(f.server.add.mock.calls[0][0].endpoint).toBe('https://fcm.googleapis.com/fcm/send/old')
  })

  it('ends one made with another key first, as after a restore', async () => {
    const old = fakeSubscription(OTHER_KEY.slice(0, 87))
    const f = fakes({ old })
    expect((await turnOnPush(f.browser, f.server, f.hooks)).ok).toBe(true)
    expect(old.unsubscribe).toHaveBeenCalled()
    expect(old.unsubscribe.mock.invocationCallOrder[0]).toBeLessThan(f.manager.subscribe.mock.invocationCallOrder[0])
  })

  it('ends the subscription it made when the server refuses, so nothing changes', async () => {
    const f = fakes({ add: async () => { throw new ApiError(new Response(null, { status: 409 }), { type: 'https://watchmy.media/problems/push-limit' }) } })
    expect(await turnOnPush(f.browser, f.server, f.hooks)).toEqual({ ok: false, why: 'failed', failure: 'limit' })
    expect(f.made.unsubscribe).toHaveBeenCalled()
  })

  it('leaves a subscription that was there before when the server refuses', async () => {
    const old = fakeSubscription(KEY)
    const f = fakes({ old, add: async () => { throw new ApiError(new Response(null, { status: 503 }), {}) } })
    expect(await turnOnPush(f.browser, f.server, f.hooks)).toEqual({ ok: false, why: 'failed', failure: 'unreachable' })
    expect(old.unsubscribe).not.toHaveBeenCalled()
  })

  it('fails as the browser’s when it can’t subscribe or has no push manager', async () => {
    const f = fakes({ subscribeFails: true })
    expect(await turnOnPush(f.browser, f.server, f.hooks)).toEqual({ ok: false, why: 'failed', failure: 'browser' })
    expect(f.server.add).not.toHaveBeenCalled()
    const g = fakes({ noManager: true })
    expect(await turnOnPush(g.browser, g.server, g.hooks)).toEqual({ ok: false, why: 'failed', failure: 'browser' })
  })

  it('fails as the server’s when the key doesn’t come', async () => {
    const f = fakes({ key: async () => { throw new TypeError('Failed to fetch') } })
    expect(await turnOnPush(f.browser, f.server, f.hooks)).toEqual({ ok: false, why: 'failed', failure: 'server' })
    expect(f.manager.subscribe).not.toHaveBeenCalled()
  })

  it('compares keys byte for byte', () => {
    expect(sameKey(b64urlToBytes(KEY).buffer, KEY)).toBe(true)
    expect(sameKey(b64urlToBytes(KEY).buffer, KEY.slice(0, -4) + 'AAAA')).toBe(false)
    expect(sameKey(null, KEY)).toBe(false)
    expect(sameKey(b64urlToBytes(KEY).buffer, 'not base64url!')).toBe(false)
  })
})

describe('turning it off', () => {
  it('tells the server first, then ends the browser’s subscription', async () => {
    const old = fakeSubscription(KEY)
    const f = fakes({ old })
    expect(await turnOffPush(f.browser, f.server, 'sub-1')).toBe(true)
    expect(f.server.remove).toHaveBeenCalledWith('sub-1')
    expect(old.unsubscribe).toHaveBeenCalled()
  })

  it('leaves it on when the server refuses', async () => {
    const old = fakeSubscription(KEY)
    const f = fakes({ old })
    f.server.remove.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    expect(await turnOffPush(f.browser, f.server, 'sub-1')).toBe(false)
    expect(old.unsubscribe).not.toHaveBeenCalled()
  })
})
