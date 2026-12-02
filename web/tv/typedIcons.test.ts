import { describe, expect, it } from 'vitest'
import cases from '../src/lib/typedIcons.cases.json'
import { typedIcons } from '../src/lib/typedIcons'

// The same rule as the web app's, held to the same cases: a typed character
// doing a picture's job (▲ ▼ in a hint, ⌫ on a key, ★ before a score) is
// drawn from the shared pictures instead.

describe('the rule this app shares with the web', () => {
  it.each(cases.flagged)('finds the typed pictures in $source', ({ source, chars }) => {
    expect(typedIcons(source).map((t) => t.char)).toEqual(chars)
  })

  it.each(cases.allowed)('leaves %s alone', (source) => {
    expect(typedIcons(source)).toEqual([])
  })
})

// The TV app's own source, its tests left out.
const sources = import.meta.glob<string>(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}'], { query: '?raw', import: 'default', eager: true })

describe('the Samsung and LG TV app', () => {
  it('reads enough source to mean something', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(150)
  })

  it('draws pictures, not typed characters', () => {
    const found = Object.entries(sources).flatMap(([file, source]) =>
      typedIcons(source).map((t) => `tv/${file.replace(/^\.\//, '')}:${t.line} ${t.char}  ${t.text.slice(0, 100)}`))
    expect(found).toEqual([])
  })
})
