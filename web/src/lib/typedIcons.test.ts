import { describe, expect, it } from 'vitest'
import cases from './typedIcons.cases.json'
import { typedIcons } from './typedIcons'

describe('typedIcons', () => {
  it.each(cases.flagged)('finds the typed pictures in $source', ({ source, chars }) => {
    expect(typedIcons(source).map((t) => t.char)).toEqual(chars)
  })

  it.each(cases.allowed)('leaves %s alone', (source) => {
    expect(typedIcons(source)).toEqual([])
  })

  it('counts lines past comments', () => {
    expect(typedIcons('/* one\ntwo ✓ */\nconst a = "✕"')).toEqual([{ line: 3, char: '✕', text: 'const a = "✕"' }])
  })
})

// The web app's and the receiver's own source, tests and the rule's own file left out.
const sources = import.meta.glob<string>(
  ['../**/*.{ts,tsx}', '../../receiver/**/*.ts', '!../**/*.test.{ts,tsx}', '!../**/*.d.ts', '!./typedIcons.ts', '!../../receiver/**/*.test.ts'],
  { query: '?raw', import: 'default', eager: true },
)

/**
 * The one place a › stands alone as words: between two places in a
 * breadcrumb, where it is a separator read as nothing.
 */
const breadcrumbs: Record<string, string> = {
  '../components/LibraryHeader.tsx': '<span aria-hidden="true">›</span>',
  '../components/activity/ActivityHead.tsx': 'const sep = <span aria-hidden="true" className="text-dim">›</span>',
  '../components/settings/Frame.tsx': '{!last && <span aria-hidden="true" className="text-neutral-600">›</span>}',
}

describe('the web app and the receiver', () => {
  it('read enough source to mean something', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(300)
  })

  it('draw pictures, not typed characters', () => {
    const found = Object.entries(sources).flatMap(([file, source]) =>
      typedIcons(source)
        .filter((t) => !(breadcrumbs[file] === t.text && t.char === '›'))
        .map((t) => `${file.replace(/^\.\.\//, 'src/').replace(/^src\/\.\.\//, '')}:${t.line} ${t.char}  ${t.text.slice(0, 100)}`),
    )
    expect(found).toEqual([])
  })
})
