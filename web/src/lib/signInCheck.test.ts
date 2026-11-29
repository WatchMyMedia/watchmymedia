import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

// A page without a DOM: elements are plain objects, the head keeps the
// scripts added to it, and Google's script is a fake grecaptcha that calls
// the page back the way api.js?onload=…&render=explicit does.
type El = {
  tag: string
  children: El[]
  parent?: El
  clientWidth: number
  src?: string
  async?: boolean
  onload?: () => void
  onerror?: () => void
  appendChild: (c: El) => El
  remove: () => void
}

function element(tag: string, clientWidth = 0): El {
  const el: El = {
    tag,
    children: [],
    clientWidth,
    appendChild(c) {
      c.parent = el
      el.children.push(c)
      return c
    },
    remove() {
      if (el.parent) el.parent.children = el.parent.children.filter((c) => c !== el)
      el.parent = undefined
    },
  }
  return el
}

type Rendered = { el: El; options: Record<string, (token?: string) => void> & { sitekey: string; theme: string; size: string } }

let head: El
let win: Record<string, unknown>
let rendered: Rendered[]
let resets: number[]

function fakeGrecaptcha() {
  return {
    render: (el: El, options: Rendered['options']) => {
      rendered.push({ el, options })
      return rendered.length - 1
    },
    reset: (id: number) => resets.push(id),
  }
}

/** Google's script arrives: it defines grecaptcha, then calls the page back. */
function googleLoads() {
  win.grecaptcha = fakeGrecaptcha()
  ;(win.wmmRecaptchaLoaded as () => void)()
}

async function load() {
  vi.resetModules()
  return import('./signInCheck')
}

beforeEach(() => {
  head = element('head')
  win = {}
  rendered = []
  resets = []
  vi.stubGlobal('window', win)
  vi.stubGlobal('document', { head, createElement: (tag: string) => element(tag) })
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('the reCAPTCHA loader', () => {
  it('adds Google’s script once, for explicit rendering with a callback', async () => {
    const { loadRecaptcha, RECAPTCHA_URL } = await load()
    const first = loadRecaptcha()
    const second = loadRecaptcha()
    expect(head.children).toHaveLength(1)
    expect(head.children[0].src).toBe(RECAPTCHA_URL)
    expect(RECAPTCHA_URL).toBe('https://www.google.com/recaptcha/api.js?onload=wmmRecaptchaLoaded&render=explicit')
    googleLoads()
    expect(await first).toBe(win.grecaptcha)
    expect(await second).toBe(win.grecaptcha)
    // Loaded, it isn't added again.
    await loadRecaptcha()
    expect(head.children).toHaveLength(1)
  })

  it('fails when the script is blocked, and tries again the next time', async () => {
    const { loadRecaptcha } = await load()
    const blocked = loadRecaptcha()
    head.children[0].onerror!()
    await expect(blocked).rejects.toThrow()
    expect(head.children).toHaveLength(0)
    expect(win.wmmRecaptchaLoaded).toBeUndefined()
    const again = loadRecaptcha()
    expect(head.children).toHaveLength(1)
    googleLoads()
    await expect(again).resolves.toBeDefined()
  })

  it('fails when the script never calls back', async () => {
    vi.useFakeTimers()
    const { loadRecaptcha } = await load()
    const stuck = loadRecaptcha()
    const failed = expect(stuck).rejects.toThrow()
    await vi.advanceTimersByTimeAsync(20_000)
    await failed
  })

  it('waits for render, which grecaptcha has only once it calls back', async () => {
    const { loadRecaptcha } = await load()
    win.grecaptcha = { ready: () => {} }
    const p = loadRecaptcha()
    expect(head.children).toHaveLength(1)
    googleLoads()
    expect(typeof (await p).render).toBe('function')
  })
})

describe('the reCAPTCHA widget', () => {
  it('draws the dark checkbox in a box of its own, and hands tokens back', async () => {
    const { renderCheck } = await load()
    const el = element('div', 368)
    const tokens: (string | null)[] = []
    const errors: string[] = []
    const drawing = renderCheck('recaptcha', el as unknown as HTMLElement, { siteKey: '6Lsite', action: 'login', onToken: (t) => tokens.push(t), onError: (c) => errors.push(c) })
    googleLoads()
    const widget = await drawing
    expect(rendered).toHaveLength(1)
    const { el: box, options } = rendered[0]
    expect(box.parent).toBe(el)
    expect(options).toMatchObject({ sitekey: '6Lsite', theme: 'dark', size: 'normal' })
    expect(options).not.toHaveProperty('action')
    options.callback('token-1')
    options['expired-callback']()
    options['error-callback']()
    expect(tokens).toEqual(['token-1', null, null])
    expect(errors).toEqual(['error'])
    // A fresh check for another attempt, in the same widget.
    widget.reset()
    expect(resets).toEqual([0])
    // Google has no remove call: the widget's box goes instead.
    widget.remove()
    expect(el.children).toHaveLength(0)
  })

  it('uses the compact checkbox where the normal one doesn’t fit', async () => {
    const { renderCheck } = await load()
    const drawing = renderCheck('recaptcha', element('div', 232) as unknown as HTMLElement, { siteKey: '6Lsite', onToken: () => {}, onError: () => {} })
    googleLoads()
    await drawing
    expect(rendered[0].options.size).toBe('compact')
  })
})

// Cloudflare's script calls nothing back: it defines turnstile, then the
// script element's load event fires.
type TurnstileRendered = { el: El; options: Record<string, unknown> & { callback: (t: string) => void; 'expired-callback': () => void; 'error-callback': (code: string) => void } }
let turnstileRendered: TurnstileRendered[]
let turnstileCalls: string[]

function cloudflareLoads(define = true) {
  turnstileRendered = []
  turnstileCalls = []
  if (define) {
    win.turnstile = {
      render: (el: El, options: TurnstileRendered['options']) => {
        turnstileRendered.push({ el, options })
        return `w${turnstileRendered.length}`
      },
      reset: (id: string) => turnstileCalls.push(`reset ${id}`),
      remove: (id: string) => turnstileCalls.push(`remove ${id}`),
    }
  }
  head.children[0].onload!()
}

describe('the Turnstile loader', () => {
  it('adds Cloudflare’s script once, for explicit rendering, and resolves when it has loaded', async () => {
    const { loadTurnstile } = await load()
    const first = loadTurnstile()
    const second = loadTurnstile()
    expect(head.children).toHaveLength(1)
    expect(head.children[0].src).toBe('https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit')
    expect(head.children[0].async).toBe(true)
    cloudflareLoads()
    expect(await first).toBe(win.turnstile)
    expect(await second).toBe(win.turnstile)
    await loadTurnstile()
    expect(head.children).toHaveLength(1)
  })

  it('fails when the script is blocked, and adds it again the next time', async () => {
    const { loadTurnstile } = await load()
    const blocked = loadTurnstile()
    head.children[0].onerror!()
    await expect(blocked).rejects.toThrow('The check didn’t load')
    expect(head.children).toHaveLength(0)
    const again = loadTurnstile()
    expect(head.children).toHaveLength(1)
    cloudflareLoads()
    await expect(again).resolves.toBe(win.turnstile)
  })

  it('fails when the script loads without defining turnstile', async () => {
    const { loadTurnstile } = await load()
    const empty = loadTurnstile()
    cloudflareLoads(false)
    await expect(empty).rejects.toThrow()
    expect(head.children).toHaveLength(0)
  })

  it('fails when the script never finishes', async () => {
    vi.useFakeTimers()
    const { loadTurnstile } = await load()
    const stuck = expect(loadTurnstile()).rejects.toThrow()
    await vi.advanceTimersByTimeAsync(20_000)
    await stuck
    expect(head.children).toHaveLength(0)
  })

  it('uses turnstile without adding the script when the page already has it', async () => {
    const { loadTurnstile } = await load()
    const ts = { render: () => 'w1', reset: () => {}, remove: () => {} }
    win.turnstile = ts
    await expect(loadTurnstile()).resolves.toBe(ts)
    expect(head.children).toHaveLength(0)
  })
})

describe('the Turnstile widget', () => {
  it('draws the dark widget with its action in a box of its own, and hands tokens and errors back', async () => {
    const { renderCheck } = await load()
    const el = element('div', 368)
    const tokens: (string | null)[] = []
    const errors: string[] = []
    const drawing = renderCheck('turnstile', el as unknown as HTMLElement, { siteKey: '0x4AAA', action: 'login', onToken: (t) => tokens.push(t), onError: (c) => errors.push(c) })
    cloudflareLoads()
    const widget = await drawing
    expect(turnstileRendered).toHaveLength(1)
    const { el: box, options } = turnstileRendered[0]
    expect(box.parent).toBe(el)
    expect(options).toMatchObject({ sitekey: '0x4AAA', action: 'login', theme: 'dark', 'refresh-expired': 'auto' })
    options.callback('token-1')
    options['expired-callback']()
    options['error-callback']('300030')
    expect(tokens).toEqual(['token-1', null, null])
    expect(errors).toEqual(['300030'])
    // A fresh check for another attempt, in the same widget.
    widget.reset()
    expect(turnstileCalls).toEqual(['reset w1'])
    // Removing it asks Cloudflare to, and takes its box away.
    widget.remove()
    expect(turnstileCalls).toEqual(['reset w1', 'remove w1'])
    expect(el.children).toHaveLength(0)
  })

  it('draws a second widget in a box of its own, never into the first one’s', async () => {
    const { renderCheck } = await load()
    const el = element('div', 368)
    const options = { siteKey: '0x4AAA', onToken: () => {}, onError: () => {} }
    const first = renderCheck('turnstile', el as unknown as HTMLElement, options)
    cloudflareLoads()
    await first
    await renderCheck('turnstile', el as unknown as HTMLElement, { ...options, siteKey: '0x4BBB' })
    expect(turnstileRendered).toHaveLength(2)
    expect(turnstileRendered[0].el).not.toBe(turnstileRendered[1].el)
    expect(turnstileRendered[1].options.sitekey).toBe('0x4BBB')
    expect(el.children).toHaveLength(2)
  })
})
