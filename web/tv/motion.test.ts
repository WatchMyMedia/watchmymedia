/// <reference types="vite" /> Node's types come with Vite's: the TV app's own code has none.
import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

// What moves in the TV app's style sheets. The TVs are slow: a move that lays
// the page out again on every frame drops frames, so only a transform, an
// opacity and a button's ground may change over time. And with less motion
// asked for, nothing slides, nudges or pulses.

// Read from the disk: Vitest hands an imported sheet over empty.
const sheets = (readdirSync(import.meta.dirname, { recursive: true }) as string[]).filter((f) => f.endsWith('.css')).sort()
  .map((f) => [f, readFileSync(`${import.meta.dirname}/${f}`, 'utf8')] as [string, string])

type Rule = { sheet: string; selectors: string[]; body: string; still: boolean }

/** The sheet's rules in order, `still` for those in a reduced-motion block; and what each of its @keyframes changes. */
function read([sheet, source]: [string, string]) {
  const rules: Rule[] = []
  const keyframes = new Map<string, string[]>()
  const walk = (css: string, still: boolean) => {
    for (let at = 0; ;) {
      const open = css.indexOf('{', at)
      if (open < 0) return
      let close = open + 1
      for (let depth = 1; depth > 0; close++) depth += css[close] === '{' ? 1 : css[close] === '}' ? -1 : 0
      const head = css.slice(at, open).trim()
      const body = css.slice(open + 1, close - 1)
      if (head.startsWith('@keyframes')) keyframes.set(head.split(/\s+/)[1], [...new Set([...body.matchAll(/([a-z-]+)\s*:/g)].map((m) => m[1]))])
      else if (head.startsWith('@media')) walk(body, still || /prefers-reduced-motion:\s*reduce/.test(head))
      else rules.push({ sheet, selectors: head.split(',').map((s) => s.trim().replace(/\s+/g, ' ')), body, still })
      at = close
    }
  }
  walk(source.replace(/\/\*[\s\S]*?\*\//g, ''), false)
  return { rules, keyframes }
}

const parsed = sheets.map(read)
const rules = parsed.flatMap((s) => s.rules)
const keyframes = new Map(parsed.flatMap((s) => [...s.keyframes]))

/** A declaration's value in a rule, its parts split at the commas outside brackets. */
const parts = (body: string, property: string) => {
  const value = new RegExp(`(?:^|;)\\s*${property}\\s*:([^;]*)`).exec(body)?.[1].trim()
  return value && value !== 'none' ? value.split(/,(?![^(]*\))/).map((p) => p.trim()) : []
}
const where = (r: Rule) => `${r.sheet} ${r.selectors.join(', ')}`

/** Whether a later rule for less motion turns `property` off for every one of the rule's selectors. */
const stilled = (r: Rule, property: string) => r.selectors.every((selector) =>
  rules.slice(rules.indexOf(r)).some((later) => later.still && later.sheet === r.sheet && later.selectors.includes(selector) && new RegExp(`(?:^|;)\\s*(?:${property}|display)\\s*:\\s*none`).test(later.body)))

describe('what moves on the TV', () => {
  it('reads the sheets', () => {
    expect(sheets.length).toBeGreaterThan(8)
    expect(rules.filter((r) => parts(r.body, 'transition').length).length).toBeGreaterThan(30)
    expect(keyframes.size).toBeGreaterThan(5)
  })

  it('changes nothing over time that lays the page out again', () => {
    const cheap = new Set(['transform', 'opacity', 'background'])
    const found = rules.flatMap((r) => parts(r.body, 'transition').map((p) => p.split(/\s+/)[0]).filter((p) => !cheap.has(p)).map((p) => `${where(r)}: ${p}`))
    // The player's countdown fills its button by width.
    expect(found).toEqual(['screens/player/player.css .pl-skip__fill: width'])
    const frames = [...keyframes].flatMap(([name, changed]) => changed.filter((p) => !cheap.has(p)).map((p) => `${name}: ${p}`))
    // The light across the lines an answer will fill: paint, not layout.
    expect(frames).toEqual(['ai-wait: background-position'])
  })

  it('slides nothing with less motion asked for, and still grows what has focus', () => {
    // Growth takes the focus time from the kit's tokens; a slide names its own.
    const slides = rules.filter((r) => !r.still && parts(r.body, 'transition').some((p) => p.startsWith('transform') && !p.includes('var(--focus-time)')))
    expect(slides.length).toBeGreaterThan(8)
    expect(slides.filter((r) => !stilled(r, 'transition')).map(where)).toEqual([])
    const growth = rules.filter((r) => !r.still && parts(r.body, 'transition').some((p) => p.includes('var(--focus-time)')))
    expect(growth.filter((r) => stilled(r, 'transition')).map(where)).toEqual([])
  })

  it('nudges and pulses nothing with less motion asked for, and still fades and spins', () => {
    const running = rules.filter((r) => !r.still && parts(r.body, 'animation').length)
    const kept = running.filter((r) => !stilled(r, 'animation')).map((r) => parts(r.body, 'animation')[0].split(/\s+/)[0])
    // A picture fading in once it has loaded, and the spinner, which is all that says something is under way.
    expect([...new Set(kept)].sort()).toEqual(['dt-fade', 'home-fade', 'tv-spin'])
  })
})
