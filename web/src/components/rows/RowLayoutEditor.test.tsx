import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { setStyle, type RowLayoutEntry } from '../../lib/rowLayout'
import { RowLayoutEditor } from './RowLayoutEditor'

// Edit rows and Settings' Default rows: a row of titles has a Posters |
// Wide cards switch beside Hide, a pair of buttons with aria-pressed; other
// rows have none. The line under each row names its format, and the row's
// small shapes follow the draft. What choosing does to the draft and the
// save is in lib/rowLayout.test.ts.

const both = ['poster', 'wide']
const rows: RowLayoutEntry[] = [
  { id: 'continue', title: 'Continue watching', style: 'continue', kind: 'builtin', hidden: false, shown: true },
  { id: 'recentlyAddedMovies', title: 'Movies · Recently added', style: 'poster', styles: both, defaultStyle: 'poster', kind: 'builtin', hidden: false, shown: true },
  { id: 'recentlyAired', title: 'TV Shows · Recently aired', style: 'episode', kind: 'builtin', hidden: false, shown: true },
  { id: 'list:7', title: 'Comfort rewatches', style: 'poster', styles: both, defaultStyle: 'poster', kind: 'list', hidden: true, shown: false, listId: 7, owner: 'everyone' },
]

const draw = (r: readonly RowLayoutEntry[], compact = false) =>
  renderToStaticMarkup(<RowLayoutEditor rows={r} lineOf={(row) => (row.kind === 'list' ? 'For everyone · From your library' : 'Built-in')} screenName="Home" onChange={() => {}} compact={compact} />)

const groups = (html: string) => [...html.matchAll(/role="group" aria-label="([^"]*)"/g)].map((m) => m[1])
const pressed = (html: string) => [...html.matchAll(/aria-pressed="(true|false)" aria-label="([^"]*)"/g)].map((m) => `${m[2]}: ${m[1]}`)
const lines = (html: string) => [...html.matchAll(/text-neutral-400[^"]*">((?:Built-in|For everyone)[^<]*)</g)].map((m) => m[1])

describe.each([
  ['Edit rows', false],
  ['Default rows', true],
])('the format switch in %s', (_, compact) => {
  it('is on each row of titles only, and shows which format it is in', () => {
    const html = draw(rows, compact)
    expect(groups(html)).toEqual(['Movies · Recently added: format', 'Comfort rewatches: format'])
    expect(pressed(html)).toEqual([
      'Show Movies · Recently added as posters: true',
      'Show Movies · Recently added as wide cards: false',
      'Show Comfort rewatches as posters: true',
      'Show Comfort rewatches as wide cards: false',
    ])
  })

  it('gives each button its shape and word', () => {
    const html = draw(rows, compact)
    expect(html).toMatch(/as posters"[^>]*><svg[^>]*>.*?<\/svg>Posters<\/button>/)
    expect(html).toMatch(/as wide cards"[^>]*><svg[^>]*>.*?<\/svg>Wide cards<\/button>/)
  })

  it('names the format in the line under the row, and follows the draft', () => {
    expect(lines(draw(rows, compact))).toEqual(['Built-in', 'Built-in · Posters', 'Built-in', 'For everyone · From your library · Posters'])
    const wide = draw(setStyle(rows, 'recentlyAddedMovies', 'wide'), compact)
    expect(lines(wide)).toEqual(['Built-in', 'Built-in · Wide cards', 'Built-in', 'For everyone · From your library · Posters'])
    expect(pressed(wide).slice(0, 2)).toEqual(['Show Movies · Recently added as posters: false', 'Show Movies · Recently added as wide cards: true'])
  })

  it('is missing where no row can change, with no room kept for it', () => {
    const html = draw(rows.map((r) => ({ ...r, styles: undefined })), compact)
    expect(groups(html)).toEqual([])
    expect(html).not.toContain('w-[216px]')
    expect(lines(html)).toEqual(['Built-in', 'Built-in', 'Built-in', 'For everyone · From your library'])
  })
})

describe('the row’s small shapes in Edit rows', () => {
  it('turn from three posters to two wide cards with the switch', () => {
    const shapes = (html: string) => {
      const at = html.indexOf('data-row="recentlyAddedMovies"')
      const part = html.slice(at, html.indexOf('data-row="recentlyAired"'))
      return [part.match(/h-6 w-4/g)?.length ?? 0, part.match(/h-\[17px\] w-\[30px\]/g)?.length ?? 0]
    }
    expect(shapes(draw(rows))).toEqual([3, 0])
    expect(shapes(draw(setStyle(rows, 'recentlyAddedMovies', 'wide')))).toEqual([0, 2])
  })
})
