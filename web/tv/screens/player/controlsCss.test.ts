import { describe, expect, it, vi } from 'vitest'

// What the player's CSS may move, and how much there is to point at. Rules
// are read as written: a name in a selector, then what it sets.

// The tests' build empties every stylesheet it imports, so these are read from disk.
const { readFileSync } = await vi.importActual<{ readFileSync(path: URL, encoding: 'utf8'): string }>('node:fs')
const css = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const CONTROLS = css('controls.css')
const SHEETS = { 'controls.css': CONTROLS, 'player.css': css('player.css'), 'livePlayer.css': css('../live/livePlayer.css'), 'ai.css': css('../ai/ai.css') }

/** What `selector` sets, by property. */
function rule(selector: string): Record<string, string> {
  for (const [, selectors, body] of CONTROLS.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (selectors.split(',').some((s) => s.trim() === selector)) return Object.fromEntries(body.split(';').filter((d) => d.includes(':')).map((d) => [d.slice(0, d.indexOf(':')).trim(), d.slice(d.indexOf(':') + 1).trim()]))
  }
  throw new Error(`no rule for ${selector}`)
}
const px = (value: string) => { const n = parseFloat(value); return value.endsWith('px') ? n : n * 16 }

describe('what moves over the video', () => {
  it.each(Object.entries(SHEETS))('%s moves only transform and opacity', (_, sheet) => {
    expect(sheet.length).toBeGreaterThan(1000)
    const moved = [...sheet.matchAll(/transition(?:-property)?:([^;}]+)/g)].flatMap(([, list]) => list.replace(/\([^)]*\)/g, '').split(',').map((t) => t.trim().split(/\s+/)[0]))
    expect(moved.filter((p) => !['transform', 'opacity', 'none'].includes(p))).toEqual([])
    for (const [, frames] of sheet.matchAll(/@keyframes[^{]+\{((?:[^{}]+\{[^{}]*\})+)/g)) {
      expect(frames).not.toMatch(/\b(width|height|left|right|top|bottom|margin|padding)\s*:/)
    }
  })

  it('keeps no layer for later: nothing says will-change', () => {
    for (const sheet of Object.values(SHEETS)) expect(sheet).not.toContain('will-change')
  })

  it('Skip’s wash is stretched across it, not laid out wider', () => {
    expect(rule('.pc-wash > i').transition).toMatch(/^transform /)
    expect(rule('.pc-wash > i').width).toBeUndefined()
  })

  it('stands still when the TV asks for less motion', () => {
    expect(CONTROLS.slice(CONTROLS.indexOf('prefers-reduced-motion: reduce'))).toMatch(/\.pc, \.pc-ring, \.pc-wash > i, \.pc-menu \.tv-option \{ transition: none; \}/)
  })
})

describe('what the pointer can hit', () => {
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

  it('has a menu’s choices 76px high and touching', () => {
    expect(px(rule('.pc-menu .tv-option')['min-height'])).toBe(76)
    expect(rule('.pc-menu .tv-option').margin).toBeUndefined()
  })
})
