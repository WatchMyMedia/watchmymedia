import { describe, expect, it } from 'vitest'

// What a style set from the script may use. The oldest TVs run Chromium 85,
// which drops a property it doesn't know, so what it sized or placed isn't
// there. The builds' checks read the style sheets for these; this reads the
// app's own source, where a style is an object's keys: style={{ … }}, a move's
// frames, el.style.x = ….

/** Properties newer than Chromium 85, and the version that added each. */
const NEWER: [name: string, since: number][] = [
  ['inset(?:(?:Inline|Block)(?:Start|End)?)?', 87], ['(?:margin|padding|border)(?:Inline|Block)', 87],
  ['aspectRatio', 88], ['accentColor', 93], ['(?:translate|rotate|scale)', 104], ['container(?:Type|Name)', 105],
  ['textWrap', 114], ['mask(?:Image|Size|Position|Repeat)?', 120],
]
const newer = (source: string) => NEWER.flatMap(([name, since]) =>
  [...source.matchAll(new RegExp(`(?:[{,]\\s*(${name})\\s*:|\\.style\\.(${name})\\s*=)`, 'g'))].map((m) => `${m[1] ?? m[2]}, from Chromium ${since}`))

// The preview's fictional server isn't in the build.
const sources = import.meta.glob<string>(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}', '!./fakes/**'], { query: '?raw', import: 'default', eager: true })

describe('styles set from the script', () => {
  it('finds a property the oldest TVs lack, and leaves the rest', () => {
    expect(newer("style={{ aspectRatio: '16 / 9', width: 4 }}")).toEqual(['aspectRatio, from Chromium 88'])
    expect(newer("el.style.inset = '0'")).toEqual(['inset, from Chromium 87'])
    expect(newer("el.animate([{ opacity: 0, translate: '1rem' }], 200)")).toEqual(['translate, from Chromium 104'])
    expect(newer("style={{ transform: `scale(${on ? scale : 1})`, left: 0, '--at': '4%' }}")).toEqual([])
  })

  it('use only what they have', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(120)
    expect(Object.entries(sources).flatMap(([file, source]) => newer(source).map((p) => `tv/${file.slice(2)}: ${p}`))).toEqual([])
  })
})
