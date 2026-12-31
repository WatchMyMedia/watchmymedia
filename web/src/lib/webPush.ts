import { ApiError } from '../api/client'
import { problemOf } from '../api/problems'
import type { components } from '../api/schema'
import { b64urlToBytes } from './passkeys'

/**
 * New episodes in a browser with no WatchMyMedia tab open (API level 45):
 * the server sends them by Web Push, through the push service of the
 * browser's maker, and the service worker (public/reminders-sw.js) shows
 * them. Off until the person turns it on, in each browser. This file is
 * where that works, what Settings › You › Notifications says about it, and
 * the steps that turn it on and off, with the browser and the server passed
 * in so tests can stand in for both.
 */

export type WebPushSubscription = components['schemas']['WebPushSubscription']
export type NewWebPushSubscription = components['schemas']['NewWebPushSubscription']

/** The key, the browsers' list and the push itself come with this level; the row is hidden below it. */
export const WEB_PUSH_API_LEVEL = 45

export function canWebPush(apiLevel: number | undefined): boolean {
  return (apiLevel ?? 0) >= WEB_PUSH_API_LEVEL
}

// ─── The browser ───────────────────────────────────────────────────────────

export type PushBrowser = 'Chrome' | 'Edge' | 'Firefox' | 'Safari' | 'Opera' | 'Samsung Internet'
export type PushSystem = 'Mac' | 'Windows' | 'iPhone' | 'iPad' | 'Android' | 'Chromebook' | 'Linux'

/** Which browser on which device, and whether it is a web app opened from the Home Screen. */
export type PushDevice = { browser?: PushBrowser; system?: PushSystem; homeScreen: boolean }

/**
 * Read from the user agent. An iPad's Safari says it is a Mac, so a Mac
 * with a touch screen is an iPad. Edge, Opera and Samsung Internet say
 * Chrome too, so they are looked for first.
 */
export function pushDevice(ua: string, touchPoints = 0, homeScreen = false): PushDevice {
  const system: PushSystem | undefined = /iPhone|iPod/.test(ua) ? 'iPhone'
    : /iPad/.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1) ? 'iPad'
      : /Android/.test(ua) ? 'Android'
        : /CrOS/.test(ua) ? 'Chromebook'
          : /Macintosh|Mac OS X/.test(ua) ? 'Mac'
            : /Windows/.test(ua) ? 'Windows'
              : /Linux/.test(ua) ? 'Linux' : undefined
  const browser: PushBrowser | undefined = /Edg(?:e|A|iOS)?\//.test(ua) ? 'Edge'
    : /OPR\/|Opera/.test(ua) ? 'Opera'
      : /SamsungBrowser\//.test(ua) ? 'Samsung Internet'
        : /Firefox\/|FxiOS\//.test(ua) ? 'Firefox'
          : /Chrome\/|CriOS\//.test(ua) ? 'Chrome'
            : /Safari\//.test(ua) ? 'Safari' : undefined
  return { browser, system, homeScreen }
}

const apple = (d: PushDevice) => d.system === 'iPhone' || d.system === 'iPad'

/** What the page calls where it is: an iPhone or iPad's Home Screen app is that device; anything else is the browser. */
export function hereNoun(d: PushDevice): 'browser' | 'iPhone' | 'iPad' {
  return d.homeScreen && (d.system === 'iPhone' || d.system === 'iPad') ? d.system : 'browser'
}

const ON_SYSTEM: Record<PushSystem, string> = {
  Mac: 'on a Mac', Windows: 'on Windows', iPhone: 'on an iPhone', iPad: 'on an iPad', Android: 'on Android', Chromebook: 'on a Chromebook', Linux: 'on Linux',
}

/**
 * The name this browser gives itself in the list of browsers ("Chrome on a
 * Mac", "WatchMyMedia on an iPhone"); undefined lets the server name it
 * from the user agent.
 */
export function pushLabel(d: PushDevice): string | undefined {
  if (d.homeScreen && apple(d)) return `WatchMyMedia ${ON_SYSTEM[d.system!]}`
  if (d.browser && d.system) return `${d.browser} ${ON_SYSTEM[d.system]}`
  return d.browser
}

/**
 * Whether this page can turn it on: a plain http:// address can't (no
 * worker, no push), an iPhone or iPad only from a web app on the Home
 * Screen, and some browsers have no push at all.
 */
export type PushPlace = 'ok' | 'http' | 'homeScreen' | 'unsupported'

export function pushPlace(o: { secure: boolean; push: boolean; device: PushDevice }): PushPlace {
  if (!o.secure) return 'http'
  if (o.push) return 'ok'
  return apple(o.device) && !o.device.homeScreen ? 'homeScreen' : 'unsupported'
}

/** What an iPhone or iPad's browser says, outside a Home Screen web app: how to add one. */
export function homeScreenWords(d: PushDevice): { title: string; body: string; steps: string[] } {
  const device = d.system === 'iPad' ? 'iPad' : 'iPhone'
  const browser = d.browser ?? 'Safari'
  return {
    title: `On ${device}, notifications come to WatchMyMedia on your Home Screen`,
    body: `${browser} can’t show them to a page in a tab. New episodes still show as a banner while WatchMyMedia is open here.`,
    steps: [
      browser === 'Safari' ? 'Tap Share in Safari’s toolbar.' : 'Tap Share.',
      'Tap Add to Home Screen, then Add.',
      'Open WatchMyMedia from your Home Screen, sign in, and turn this on there.',
    ],
  }
}

/** The site's guide to an https:// address that works away from home, which a plain http:// page points to. */
export const AWAY_GUIDE = 'https://watchmy.media/guide/away-from-home'

/** What a plain http:// page says, before the guide's link and after it. */
export function httpWords(origin: string): { title: string; before: string; link: string; after: string } {
  return {
    title: 'This browser can’t show notifications from a plain http:// address.',
    before: `This page is open at ${origin}, and browsers only allow notifications on an https:// address. Open WatchMyMedia at its https:// address if your server has one. If it hasn’t, whoever runs your server can give it one: `,
    link: 'Reach your server from anywhere',
    after: ' on watchmy.media shows how.',
  }
}

// ─── The push service ──────────────────────────────────────────────────────

export type PushOwner = 'Google' | 'Mozilla' | 'Apple' | 'Microsoft'

/** Whose push service a subscription's address is, by its host. */
export function ownerOfHost(host: string | undefined): PushOwner | undefined {
  if (!host) return undefined
  const h = host.toLowerCase()
  if (h === 'googleapis.com' || h.endsWith('.googleapis.com')) return 'Google'
  if (h.endsWith('.mozilla.com') || h.endsWith('.mozaws.net')) return 'Mozilla'
  if (h.endsWith('.push.apple.com')) return 'Apple'
  if (h.endsWith('.notify.windows.com')) return 'Microsoft'
  return undefined
}

/** Whose push service a browser uses, before it has a subscription to say so. */
export function ownerOfDevice(d: PushDevice): PushOwner | undefined {
  if (apple(d) || d.browser === 'Safari') return 'Apple'
  if (d.browser === 'Firefox') return 'Mozilla'
  if (d.browser === 'Edge') return d.system === 'Android' ? 'Google' : 'Microsoft'
  return d.browser ? 'Google' : undefined
}

const service = (owner: PushOwner | undefined) => (owner ? `${owner}’s push service` : 'its push service')

/** The row's description: which push service carries the notice, and what it can see of it. An iPhone or iPad is named as one even in a tab, where the row says how to get there. */
export function pushDescription(d: PushDevice, owner: PushOwner | undefined): string {
  const here = `this ${apple(d) ? d.system : 'browser'}`
  const sees = owner ?? 'The push service'
  return `Your server sends new episodes to ${here} through ${owner ? service(owner) : 'the push service of your browser’s maker'}. The notice is locked so only ${here} can read it: ${sees} sees that one was sent, its size and when.`
}

// ─── The row ───────────────────────────────────────────────────────────────

/** Why turning it on didn't work: the server couldn't reach the push service, the browser couldn't, the server won't send to the address, the person has it on in as many browsers as allowed, or the server didn't answer. */
export type PushFailure = 'unreachable' | 'browser' | 'endpoint' | 'limit' | 'server'

/** What the row is doing, apart from what the browser and the server say. */
export type PushTask =
  | { kind: 'idle' }
  | { kind: 'asking' }
  | { kind: 'turning' }
  | { kind: 'turningOff' }
  | { kind: 'turnedOff' }
  | { kind: 'refused' }
  | { kind: 'failed'; why: PushFailure }
  | { kind: 'offFailed' }

export type PushNote = { tone: 'warn' | 'wait' | 'ok' | 'err'; text: string; retry?: boolean }
export type PushRowView = { checked: boolean; busy: boolean; disabled: boolean; dim: boolean; note?: PushNote }

/** Who the page is waiting on while the browser's own prompt is open, and where that prompt is. */
export function waitingLine(d: PushDevice): string {
  const noun = hereNoun(d)
  if (noun !== 'browser') return `Waiting for your ${noun}: choose Allow.`
  const where = d.system === 'Android' || apple(d) ? ''
    : d.browser === 'Safari' ? ' at the top of the window'
      : d.browser ? ' at the top left of the window' : ''
  return `Waiting for ${d.browser ?? 'your browser'}: choose Allow in its prompt${where}.`
}

export function onLine(d: PushDevice): string {
  const noun = hereNoun(d)
  return noun === 'browser' ? 'On. This browser gets new episodes even when it’s closed.' : `On. This ${noun} gets new episodes even when WatchMyMedia is closed.`
}

/** Just turned off here. */
export function offLine(d: PushDevice): string {
  return `Off. This ${hereNoun(d)} gets new episodes only while WatchMyMedia is open.`
}

const STILL_OPEN = 'Nothing was changed, and new episodes still show while WatchMyMedia is open.'

export function failureLine(why: PushFailure, d: PushDevice, owner: PushOwner | undefined): string {
  switch (why) {
    case 'unreachable': return `Couldn’t turn this on: your server couldn’t reach ${service(owner)}. ${STILL_OPEN}`
    case 'browser': return `Couldn’t turn this on: this ${hereNoun(d)} couldn’t reach ${service(owner)}. ${STILL_OPEN}`
    case 'endpoint': return `Couldn’t turn this on: your server won’t send to the address ${service(owner)} gave this ${hereNoun(d)}. ${STILL_OPEN}`
    case 'limit': return `Couldn’t turn this on: it’s on in as many browsers as your server allows. ${STILL_OPEN} Remove one below, then try again.`
    case 'server': return `Couldn’t turn this on: your server didn’t answer. ${STILL_OPEN}`
  }
}

export const REFUSED_LINE = 'You chose Block, so this stays off. To change your mind, allow notifications in your browser’s site settings.'

/**
 * The switch and the line under it. `known` is whether the browser and the
 * server have both said whether it is on here; `newEpisodes` is this
 * browser's New episodes switch, which the row needs on.
 */
export function pushRow(o: {
  place: PushPlace
  permission: NotificationPermission | 'unsupported'
  newEpisodes: boolean
  known: boolean
  on: boolean
  task: PushTask
  device: PushDevice
  owner: PushOwner | undefined
}): PushRowView {
  const off = (note?: PushNote, dim = true): PushRowView => ({ checked: false, busy: false, disabled: true, dim, note })
  if (o.place === 'http') return off({ tone: 'warn', text: 'Needs an https:// address.' })
  if (o.place === 'homeScreen') return off({ tone: 'warn', text: 'Needs WatchMyMedia on your Home Screen.' })
  if (o.place === 'unsupported') return off({ tone: 'warn', text: 'This browser can’t get them.' })
  switch (o.task.kind) {
    case 'asking': return { checked: true, busy: true, disabled: true, dim: false, note: { tone: 'wait', text: waitingLine(o.device) } }
    case 'turning': return { checked: true, busy: true, disabled: true, dim: false, note: { tone: 'wait', text: 'Turning on…' } }
    case 'turningOff': return { checked: false, busy: true, disabled: true, dim: false, note: { tone: 'wait', text: 'Turning off…' } }
  }
  // Block in the prompt just now; allowed since in the site's settings, the row is as any other.
  if (o.task.kind === 'refused' && o.permission === 'denied') return off({ tone: 'warn', text: REFUSED_LINE }, false)
  if (o.permission === 'denied') return off({ tone: 'warn', text: 'Allow notifications for this site first.' })
  if (!o.newEpisodes) return off({ tone: 'warn', text: 'Turn on New episodes first.' })
  if (o.task.kind === 'failed') return { checked: false, busy: false, disabled: false, dim: false, note: { tone: 'err', text: failureLine(o.task.why, o.device, o.owner), retry: true } }
  if (o.task.kind === 'offFailed') return { checked: true, busy: false, disabled: false, dim: false, note: { tone: 'err', text: 'Couldn’t turn this off, so it’s still on. Check your connection and try again.' } }
  if (!o.known) return { checked: false, busy: false, disabled: true, dim: false }
  return o.on
    ? { checked: true, busy: false, disabled: false, dim: false, note: { tone: 'ok', text: onLine(o.device) } }
    : { checked: false, busy: false, disabled: false, dim: false, note: o.task.kind === 'turnedOff' ? { tone: 'ok', text: offLine(o.device) } : undefined }
}

// ─── The list of browsers ──────────────────────────────────────────────────

const time = (d: Date) => d.toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' })
const dayStart = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()

/** "today, 8:14 PM", "yesterday, 9:02 PM", "3 Dec". */
export function pushDay(iso: string, now = new Date()): string {
  const d = new Date(iso)
  const days = Math.round((dayStart(now) - dayStart(d)) / 86_400_000)
  if (days === 0) return `today, ${time(d)}`
  if (days === 1) return `yesterday, ${time(d)}`
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })
}

/** "Turned on 3 Dec · last notice yesterday, 9:02 PM". */
export function browserLine(s: Pick<WebPushSubscription, 'createdAt' | 'lastUsedAt'>, now = new Date()): string {
  const on = `Turned on ${pushDay(s.createdAt, now)}`
  return s.lastUsedAt ? `${on} · last notice ${pushDay(s.lastUsedAt, now)}` : on
}

/** Remove's name: the browser, and this one's mark. */
export function removeName(s: Pick<WebPushSubscription, 'label' | 'current'>, d: PushDevice): string {
  return s.current ? `Remove ${s.label}, this ${hereNoun(d)}` : `Remove ${s.label}`
}

const BROWSERS: readonly string[] = ['Chrome', 'Edge', 'Firefox', 'Safari', 'Opera', 'Samsung Internet', 'Brave', 'Vivaldi', 'Chromium']

/** After Remove: where it can be turned on again. This one's own switch is above; another's is in that browser. */
export function removedLine(s: Pick<WebPushSubscription, 'label' | 'current'>): string {
  if (s.current) return `Removed ${s.label}. Turn it on again above.`
  const browser = s.label.split(' on ')[0]
  return `Removed ${s.label}. It can be turned on again from ${BROWSERS.includes(browser) ? browser : s.label}, in this page.`
}

export function removeFailLine(label: string): string {
  return `Couldn’t remove ${label}. Check your connection and try again.`
}

// ─── Turning it on and off ─────────────────────────────────────────────────

/** Whether a subscription was made with the server's key: after a restore it differs, and the old one must go first. */
export function sameKey(current: ArrayBuffer | null | undefined, key: string): boolean {
  if (!current) return false
  let want: Uint8Array
  try { want = b64urlToBytes(key) } catch { return false }
  const have = new Uint8Array(current)
  return have.length === want.length && have.every((b, i) => b === want[i])
}

/** Which failure a refusal is, by its problem type first and its status for servers without one. */
export function pushFailure(error: unknown): PushFailure {
  const problem = problemOf(error)
  if (problem === 'push-limit') return 'limit'
  if (problem === 'push-endpoint') return 'endpoint'
  if (error instanceof ApiError) {
    if (error.status === 409) return 'limit'
    if (error.status === 422) return 'endpoint'
    if (error.status === 503) return 'unreachable'
  }
  return 'server'
}

/** The browser's side: the permission, its prompt, and the push manager (the worker is registered for it). */
export type PushBrowserParts = {
  permission(): NotificationPermission | 'unsupported'
  ask(): Promise<NotificationPermission | 'unsupported'>
  manager(): Promise<PushManager | undefined>
}

/** The server's side. Each throws when refused or unanswered. */
export type PushServerParts = {
  key(): Promise<string>
  add(body: NewWebPushSubscription): Promise<WebPushSubscription>
  remove(id: string): Promise<void>
}

export type TurnOnResult =
  | { ok: true; subscription: WebPushSubscription; host: string }
  | { ok: false; why: 'refused' | 'dismissed' }
  | { ok: false; why: 'failed'; failure: PushFailure }

const failed = (failure: PushFailure): TurnOnResult => ({ ok: false, why: 'failed', failure })

/**
 * Asks the browser when it hasn't been asked (Block is refused, closing
 * the prompt is dismissed), then subscribes with the server's key and
 * gives the subscription to the server. A subscription made with another
 * key (the server was restored from a backup) is ended first: the browser
 * won't make a second one beside it. When the server refuses, one made
 * here is ended again, so nothing has changed.
 */
export async function turnOnPush(
  browser: PushBrowserParts,
  server: PushServerParts,
  o: { label?: string; asking(): void; turning(): void },
): Promise<TurnOnResult> {
  let permission = browser.permission()
  if (permission === 'unsupported') return failed('browser')
  if (permission === 'denied') return { ok: false, why: 'refused' }
  if (permission === 'default') {
    o.asking()
    permission = await browser.ask().catch(() => 'default' as const)
    if (permission === 'denied') return { ok: false, why: 'refused' }
    if (permission !== 'granted') return { ok: false, why: 'dismissed' }
  }
  o.turning()
  const manager = await browser.manager().catch(() => undefined)
  if (!manager) return failed('browser')
  let key: string
  try { key = await server.key() } catch (e) { return failed(pushFailure(e)) }

  let subscription: PushSubscription
  let made = false
  try {
    const old = await manager.getSubscription()
    if (old && sameKey(old.options.applicationServerKey, key)) subscription = old
    else {
      if (old) await old.unsubscribe()
      subscription = await manager.subscribe({ userVisibleOnly: true, applicationServerKey: b64urlToBytes(key) })
      made = true
    }
  } catch {
    return failed('browser')
  }
  const undo = async () => { if (made) await subscription.unsubscribe().catch(() => false) }
  const json = subscription.toJSON()
  const p256dh = json.keys?.p256dh
  const auth = json.keys?.auth
  if (!json.endpoint || !p256dh || !auth) {
    await undo()
    return failed('browser')
  }
  try {
    const added = await server.add({ endpoint: json.endpoint, keys: { p256dh, auth }, ...(o.label ? { label: o.label } : {}) })
    return { ok: true, subscription: added, host: hostOf(json.endpoint) }
  } catch (e) {
    await undo()
    return failed(pushFailure(e))
  }
}

/**
 * Tells the server first, so a refusal leaves it on as it was; then ends
 * the browser's subscription, which nothing will use once the server has
 * forgotten it.
 */
export async function turnOffPush(browser: PushBrowserParts, server: PushServerParts, id: string | undefined): Promise<boolean> {
  try {
    if (id) await server.remove(id)
  } catch {
    return false
  }
  try {
    const subscription = await (await browser.manager())?.getSubscription()
    await subscription?.unsubscribe()
  } catch { /* the server has forgotten it: nothing more comes */ }
  return true
}

export function hostOf(endpoint: string | undefined): string {
  try { return endpoint ? new URL(endpoint).hostname : '' } catch { return '' }
}
