// Sign-in protection's widgets: Cloudflare Turnstile and Google reCAPTCHA's
// "I'm not a robot" checkbox, loaded from the company's script only on the
// pages that show one, and only while the server's Content-Security-Policy
// lets it in (while that check is on). Each loader renders into a box of its
// own and hands back the same small widget, so the page needn't know which.

export type CheckProvider = 'turnstile' | 'recaptcha'

export const CHECK_PROVIDERS: readonly CheckProvider[] = ['turnstile', 'recaptcha']

/** How each check is named. */
export const CHECKS: Record<CheckProvider, { title: string; product: string; company: string }> = {
  turnstile: { title: 'Cloudflare Turnstile', product: 'Turnstile', company: 'Cloudflare' },
  recaptcha: { title: 'Google reCAPTCHA', product: 'reCAPTCHA', company: 'Google' },
}

/** The server's name for a check, or null for none or one this page doesn't know. */
export function checkProvider(name: string | null | undefined): CheckProvider | null {
  return CHECK_PROVIDERS.find((p) => p === name) ?? null
}

/** The other check, for Switch to. */
export function otherCheck(check: CheckProvider): CheckProvider {
  return check === 'turnstile' ? 'recaptcha' : 'turnstile'
}

/** Google's checkbox is 304 px wide; narrower than that, its compact one (164 × 144) fits. */
export function recaptchaSize(width: number): 'normal' | 'compact' {
  return width > 0 && width < 304 ? 'compact' : 'normal'
}

/** The height the widget's box keeps from the start, so the form doesn't jump when it draws. */
export function widgetHeight(check: CheckProvider, width: number): number {
  if (check === 'turnstile') return 65
  return recaptchaSize(width) === 'compact' ? 144 : 78
}

export type WidgetOptions = {
  siteKey: string
  /** Turnstile's action, which its analytics group by; reCAPTCHA's checkbox has none. */
  action?: string
  /** A token once the check passes; null when it expires or fails. */
  onToken: (token: string | null) => void
  /** The widget failed; Turnstile says its error code. */
  onError: (code: string) => void
}

export type Widget = {
  /** A fresh check, for another attempt: tokens work once. */
  reset: () => void
  /** Takes the widget off the page. */
  remove: () => void
}

type TurnstileApi = {
  render: (el: HTMLElement, options: Record<string, unknown>) => string
  reset: (id: string) => void
  remove: (id: string) => void
}

type RecaptchaApi = {
  render: (el: HTMLElement, options: Record<string, unknown>) => number
  reset: (id: number) => void
}

declare global {
  interface Window {
    turnstile?: TurnstileApi
    grecaptcha?: RecaptchaApi
    /** RECAPTCHA_ONLOAD */
    wmmRecaptchaLoaded?: () => void
  }
}

const TURNSTILE_URL = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
/** reCAPTCHA calls this once its script has loaded the rest of itself. */
export const RECAPTCHA_ONLOAD = 'wmmRecaptchaLoaded' as const
export const RECAPTCHA_URL = `https://www.google.com/recaptcha/api.js?onload=${RECAPTCHA_ONLOAD}&render=explicit`
/** A script that hasn't finished by then counts as blocked. */
const LOAD_TIMEOUT_MS = 20_000

const loading = new Map<string, Promise<unknown>>()

/**
 * Adds a company's script once, and resolves with its API when `ready` has
 * it: on the script's load, or, with `callback`, when the script calls that
 * global. It fails when the script is unreachable or blocked (by an
 * extension, or by a page loaded before the check was turned on, whose
 * Content-Security-Policy doesn't allow it yet), and a later call tries again.
 */
function loadScript<T>(src: string, ready: () => T | undefined, callback?: typeof RECAPTCHA_ONLOAD): Promise<T> {
  const have = ready()
  if (have) return Promise.resolve(have)
  const pending = loading.get(src) as Promise<T> | undefined
  if (pending) return pending
  const promise = new Promise<T>((resolve, reject) => {
    const script = document.createElement('script')
    const timer = setTimeout(() => fail(), LOAD_TIMEOUT_MS)
    const fail = () => {
      clearTimeout(timer)
      loading.delete(src)
      script.remove()
      if (callback) delete window[callback]
      reject(new Error('The check didn’t load'))
    }
    const done = () => {
      const api = ready()
      if (!api) return fail()
      clearTimeout(timer)
      resolve(api)
    }
    if (callback) window[callback] = done
    else script.onload = done
    script.onerror = fail
    script.src = src
    script.async = true
    document.head.appendChild(script)
  })
  loading.set(src, promise)
  return promise
}

export function loadTurnstile(): Promise<TurnstileApi> {
  return loadScript(TURNSTILE_URL, () => window.turnstile)
}

export function loadRecaptcha(): Promise<RecaptchaApi> {
  // The first script defines grecaptcha before render exists; render is there once it calls back.
  return loadScript(RECAPTCHA_URL, () => (window.grecaptcha?.render ? window.grecaptcha : undefined), RECAPTCHA_ONLOAD)
}

/** A box of the widget's own inside el, so a widget never renders into an element twice. */
function ownBox(el: HTMLElement) {
  const box = document.createElement('div')
  el.appendChild(box)
  return box
}

async function renderTurnstile(el: HTMLElement, o: WidgetOptions): Promise<Widget> {
  const ts = await loadTurnstile()
  const box = ownBox(el)
  const id = ts.render(box, {
    sitekey: o.siteKey,
    action: o.action,
    theme: 'dark',
    'refresh-expired': 'auto',
    callback: (token: string) => o.onToken(token),
    'expired-callback': () => o.onToken(null),
    'error-callback': (code: string) => {
      o.onToken(null)
      o.onError(String(code))
    },
  })
  return { reset: () => ts.reset(id), remove: () => { ts.remove(id); box.remove() } }
}

async function renderRecaptcha(el: HTMLElement, o: WidgetOptions): Promise<Widget> {
  const g = await loadRecaptcha()
  const box = ownBox(el)
  const id = g.render(box, {
    sitekey: o.siteKey,
    theme: 'dark',
    size: recaptchaSize(el.clientWidth),
    callback: (token: string) => o.onToken(token),
    'expired-callback': () => o.onToken(null),
    'error-callback': () => {
      o.onToken(null)
      o.onError('error')
    },
  })
  // Google has no call to remove a widget: its box goes, and the widget with it.
  return { reset: () => g.reset(id), remove: () => box.remove() }
}

/** Loads the check's script if need be and draws its widget in el. */
export function renderCheck(check: CheckProvider, el: HTMLElement, options: WidgetOptions): Promise<Widget> {
  return check === 'recaptcha' ? renderRecaptcha(el, options) : renderTurnstile(el, options)
}
