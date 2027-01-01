/// <reference types="vite" /> Node's types come with Vite's: the TV app's own code has none.
import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

// The player's CSS: how much there is to point at, and how well words read
// over a bright picture (what may move is motion.test.ts's). Rules are read as
// written: a name in a selector, then what it sets.

// Read from the disk: Vitest hands an imported sheet over empty.
const css = (path: string) => readFileSync(`${import.meta.dirname}/${path}`, 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const CONTROLS = css('controls.css')
const TOKENS = css('../../ui/tokens.css')
const KIT = css('../../ui/kit.css')
const SHEETS = { 'controls.css': CONTROLS, 'player.css': css('player.css'), 'livePlayer.css': css('../live/livePlayer.css'), 'ai.css': css('../ai/ai.css') }

/** What `selector` sets, by property, over every rule that names it; what a TV's own settings change is left out. */
function rule(selector: string, sheet = CONTROLS): Record<string, string> {
  const set: Record<string, string> = {}
  for (const [, selectors, body] of sheet.replace(/@media[^{]*\{(?:[^{}]*\{[^{}]*\})*\s*\}/g, '').matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (!selectors.split(',').some((s) => s.trim() === selector)) continue
    for (const d of body.split(';').filter((d) => d.includes(':'))) set[d.slice(0, d.indexOf(':')).trim()] = d.slice(d.indexOf(':') + 1).trim()
  }
  if (!Object.keys(set).length) throw new Error(`no rule for ${selector}`)
  return set
}
/** A value with the names in it looked up, as `--muted`'s is. */
function named(value: string): string {
  return value.replace(/var\((--[\w-]+)\)/g, (_, name: string) => named(rule(':root', TOKENS)[name] ?? ''))
}
const px = (value: string) => { const n = parseFloat(value); return value.endsWith('px') ? n : n * 16 }

describe('what moves over the video', () => {
  it('keeps no layer for later: nothing says will-change', () => {
    for (const sheet of Object.values(SHEETS)) expect(sheet).not.toContain('will-change')
  })

  it('Skip’s wash is stretched across it, not laid out wider', () => {
    expect(rule('.pc-wash > i').transition).toMatch(/^transform /)
    expect(rule('.pc-wash > i').width).toBeUndefined()
  })
})

// `* + *` has the browser style everything beside an element, and all that is
// in it, each time one comes or goes anywhere in the app: a panel opening over
// the controls would restyle every one of them.
it('no stylesheet says how whatever follows anything looks', () => {
  const root = `${import.meta.dirname}/../..`
  const sheets = readdirSync(root, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.css'))
  expect(sheets.length).toBeGreaterThan(10)
  expect(sheets.filter((f) => /\*\s*[+~]/.test(css(`../../${f}`)))).toEqual([])
})

describe('what the pointer can hit', () => {
  it('is nothing of what is leaving', () => {
    expect(rule('.tv-pointer .pc-leaving')['pointer-events']).toBe('none')
    expect(rule('.tv-pointer .pc-leaving .pc')['pointer-events']).toBe('none')
  })

  /** How far a control's area reaches past it, at each side. */
  const reach = (look = '') => ({ ...rule('.tv-pointer .pc::before'), ...(look && rule(`.tv-pointer .pc--${look}::before`)) })
  const gap = px(rule('.pc-row').gap)

  it('is at least 96px high round every control', () => {
    for (const look of ['', 'coin', 'line']) {
      const height = px(rule(look === 'line' ? '.pc--line' : '.pc').height)
      const { top, bottom } = reach(look)
      expect(height - px(top) - px(bottom), look || 'a named control').toBe(96)
    }
    const { top, bottom } = reach('disc')
    expect(px(rule('.pc--disc').height) - px(top) - px(bottom)).toBeGreaterThanOrEqual(96)
  })

  it('leaves no gap between one control and the next', () => {
    const side = (look?: string) => -px(reach(look).left)
    expect(2 * side()).toBeGreaterThanOrEqual(gap)
    // Pause stands further from its neighbors, whose areas reach to its own.
    const margin = px(rule('.pc--disc').margin.split(' ')[1])
    expect(side('disc') + side('coin')).toBeGreaterThanOrEqual(gap + margin)
    expect(side('disc') - px(rule('.tv-pointer .pc--disc + .pc::before').left)).toBeGreaterThanOrEqual(gap + margin)
  })

  it('is as high round the questions’ icon, which is smaller than the row’s', () => {
    const { top, bottom } = rule('.tv-pointer .ai-icon.pc::before', SHEETS['ai.css'])
    expect(px(rule('.pc.ai-icon', SHEETS['ai.css']).height) - px(top) - px(bottom)).toBe(96)
  })

  it('leaves no gap between a prompt’s answers, nor between Up next’s', () => {
    const { left, right } = rule('.tv-pointer .pc-answers > .pc::before')
    for (const apart of [rule('.pc-answers').gap, rule('.pl-next__actions', SHEETS['player.css']).gap]) {
      expect(-px(left) - px(right)).toBeGreaterThanOrEqual(px(apart))
    }
  })

  it('has a menu’s choices 76px high and touching', () => {
    expect(px(rule('.pc-menu .tv-option')['min-height'])).toBe(76)
    expect(rule('.pc-menu .tv-option').margin).toBeUndefined()
  })
})

describe('words over the picture', () => {
  type Shade = { height: number; stops: { at: number; dark: number }[] }
  /** A shade as it is drawn: how dark, from the page's edge inwards, in the 1920px page's px. */
  function shade(selector: string, sheet = CONTROLS): Shade {
    const { height, background } = rule(selector, sheet)
    const tall = px(height)
    const list = [...background.matchAll(/rgba\(0, 0, 0, ([\d.]+)\)(?: ([\d.]+(?:%|rem)))?/g)]
    return { height: tall, stops: list.map(([, dark, at], i) => ({ dark: Number(dark), at: at ? (at.endsWith('%') ? parseFloat(at) / 100 * tall : px(at)) : i ? tall : 0 })) }
  }
  function darkness({ height, stops }: Shade, y: number): number {
    if (y >= height) return 0
    if (y <= stops[0].at) return stops[0].dark
    const next = stops.findIndex((s) => s.at >= y)
    const [a, b] = [stops[next - 1], stops[next]]
    return a.dark + (b.dark - a.dark) * (y - a.at) / (b.at - a.at)
  }
  const channel = (v: number) => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4
  const light = (color: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => channel(parseInt(named(color).slice(i, i + 2), 16) / 255))
    return .2126 * r + .7152 * g + .0722 * b
  }
  /** `color` over a white picture under these shades, where the words are `far` px from the edge the shades start at. */
  const contrast = (color: string, shades: Shade[], far: number) => (light(color) + .05) / (channel(shades.reduce((left, s) => left * (1 - darkness(s, far)), 1)) + .05)

  const TOP = shade('.pc-shade--top')
  const BOTTOM = shade('.pc-shade--bottom')
  const LIVE = shade('.lp .pc-shade--bottom', SHEETS['livePlayer.css'])
  const QUESTIONS = shade('.pc-shade--questions', SHEETS['ai.css'])
  // How far from the page's edge the words go, on the page itself: the far side of their line, where the shade is
  // thinnest. A file's are with the line under the controls, which lifts them.
  const QUIET: [selector: string, sheet: keyof typeof SHEETS, shades: Shade[], far: number][] = [
    ['.pl-title__line', 'player.css', [TOP], 129],
    ['.pl-scrub__left span', 'player.css', [BOTTOM], 316],
    ['.pl-hints', 'player.css', [BOTTOM], 316],
    ['.pc__value', 'controls.css', [BOTTOM], 160],
    ['.pl-footline', 'player.css', [BOTTOM], 92],
    ['.ai-uphint', 'ai.css', [BOTTOM], 92],
    ['.pl-credits', 'player.css', [BOTTOM], 87],
    ['.lp-head__line', 'livePlayer.css', [TOP], 129],
    ['.lp-foot__left span', 'livePlayer.css', [LIVE], 337],
    ['.lp-note', 'livePlayer.css', [LIVE], 114],
    ['.lp-banner__hours', 'livePlayer.css', [LIVE], 125],
    ['.lp-banner__next', 'livePlayer.css', [LIVE], 87],
    ['.lp-banner__hints', 'livePlayer.css', [LIVE], 92],
  ]
  it.each(QUIET)('%s reads over a white picture, and is quieter than a name', (selector, sheet, shades, far) => {
    const { color } = rule(selector, SHEETS[sheet])
    expect(color).toBe('var(--over-video)')
    expect(contrast(color, shades, far)).toBeGreaterThanOrEqual(4.5)
    expect(contrast('var(--text)', shades, far) / contrast(color, shades, far)).toBeGreaterThan(1.2)
  })

  it.each([
    ['the clock', '.pl-clock', 'player.css', [TOP], 86],
    ['Live TV’s clock', '.lp-clock', 'livePlayer.css', [TOP], 86],
    ['the time left', '.pl-scrub__left', 'player.css', [BOTTOM], 316],
    ['the questions’ keys', '.ai-qhint', 'ai.css', [TOP, QUESTIONS], 310],
  ] as [string, string, keyof typeof SHEETS, Shade[], number][])('%s reads over a white picture', (_, selector, sheet, shades, far) => {
    expect(contrast(rule(selector, SHEETS[sheet]).color, shades, far)).toBeGreaterThanOrEqual(4.5)
  })

  it('leaves the kit’s quiet words, on the app’s dark grounds, as they were', () => {
    expect(named('var(--muted)')).toBe('#b8b8bd')
  })
})

describe('room round what has focus', () => {
  const number = (name: string) => parseFloat(named(`var(${name})`))
  it('On now’s first row clears the heading with its ring, and the list ends above its foot', () => {
    const body = rule('.lp-onnow .tv-panel__body', SHEETS['livePlayer.css'])
    const row = px(rule('.tv-option.lp-crow', SHEETS['livePlayer.css'])['min-height'])
    const reach = row * (number('--grow-row') - 1) / 2 + (px(named('var(--focus-width)')) + px(named('var(--focus-offset)'))) * number('--grow-row')
    expect(px(body['margin-top'])).toBeGreaterThan(reach + 8)
    // Inside the list's own edge, where it is cut off.
    expect(px(rule('.tv-panel .tv-vscroll', KIT)['padding-top'])).toBeGreaterThan(reach)
    // The rest of the panel and no more, so the list scrolls in it.
    expect(body).toMatchObject({ flex: '1 1 auto', 'min-height': '0' })
  })

  it('a prompt’s one short answer is a pill, not the circle of a control with no name', () => {
    expect(px(rule('.pc-answers .pc')['min-width'])).toBeGreaterThan(1.75 * px(rule('.pc').height))
  })
})
