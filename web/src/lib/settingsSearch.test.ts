import { describe, expect, it } from 'vitest'
import shared from './settingsSearch.cases.json'
import { markedParts, resultCount, searchGroups, typedWords, type GroupHit, type Marked, type SearchGroup } from './settingsSearch'

// The cases every app's search is held to, in settingsSearch.cases.json, then
// the web's own: what is drawn from a result, and the count's words.

type Expected = { id: string; matched: boolean; name: number[][]; line: { text: string; marks: number[][] } | null; items: { id: string; name: number[][]; line: { text: string; marks: number[][] } | null }[] }

const line = (m: Marked | null) => (m ? { text: m.text, marks: m.marks.map(([s, e]) => [s, e]) } : null)
const shape = (groups: GroupHit[]): Expected[] =>
  groups.map((g) => ({
    id: g.id,
    matched: g.matched,
    name: g.name.marks.map(([s, e]) => [s, e]),
    line: line(g.line),
    items: g.items.map((it) => ({ id: it.id, name: it.name.marks.map(([s, e]) => [s, e]), line: line(it.line) })),
  }))

describe('the shared cases', () => {
  const groups = shared.groups as SearchGroup[]
  for (const c of shared.cases) {
    it(`${JSON.stringify(c.typed)}: ${c.why}`, () => {
      const result = searchGroups(groups, c.typed)
      expect(shape(result.groups)).toEqual(c.groups)
      expect(result.count).toBe(c.count)
    })
  }

  it('marks the text the cases name', () => {
    // A mark is a run of the original text, so the parts put back together are the name.
    const household = searchGroups(groups, 'whats play').groups[0].items[0].name
    expect(markedParts(household)).toEqual([
      { text: 'Let everyone see ', mark: false },
      { text: 'what’s', mark: true },
      { text: ' ', mark: false },
      { text: 'play', mark: true },
      { text: 'ing', mark: false },
    ])
  })
})

describe('typedWords', () => {
  it('folds case, accents and punctuation the way names are folded', () => {
    expect(typedWords('Audio & Sous-titres')).toEqual(['audio', 'sous', 'titres'])
    expect(typedWords('  ')).toEqual([])
    expect(typedWords('Wi-Fi')).toEqual(['wi', 'fi'])
  })
})

describe('markedParts', () => {
  it('keeps unmarked text whole', () => {
    expect(markedParts({ text: 'Intro', marks: [] })).toEqual([{ text: 'Intro', mark: false }])
    expect(markedParts({ text: 'Intro', marks: [[0, 5]] })).toEqual([{ text: 'Intro', mark: true }])
  })
})

describe('resultCount', () => {
  it('says one, or how many', () => {
    expect(resultCount(1)).toBe('1 result')
    expect(resultCount(5)).toBe('5 results')
    expect(resultCount(0)).toBe('0 results')
  })
})
