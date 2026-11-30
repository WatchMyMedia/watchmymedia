// Finding a setting by typing its name. Groups (Settings' tabs) and the
// settings on their pages are searched by name, by the heading a setting
// sits under, and by a few other words people use for it. Nothing is ranked:
// what matches keeps the menu's order, so a setting is found where it lives.
//
// The rules are held to the cases in settingsSearch.cases.json. The apps'
// own searches read the same file, so a change here changes the cases and
// every app's search together.

export type SearchItem = { id: string; name: string; heading?: string; words?: readonly string[] }
export type SearchGroup = { id: string; name: string; words?: readonly string[]; items: readonly SearchItem[] }

/** A run of the original text, from `start` up to `end`, to mark. */
export type Mark = [start: number, end: number]
export type Marked = { text: string; marks: Mark[] }

export type ItemHit = {
  id: string
  name: Marked
  /** When the name doesn't hold every typed word: the heading, or the other word, that does. */
  line: Marked | null
}
export type GroupHit = {
  id: string
  /** The group's own name or words hold every typed word; otherwise it is shown only for its settings. */
  matched: boolean
  name: Marked
  line: Marked | null
  items: ItemHit[]
}
export type SearchResult = { groups: GroupHit[]; count: number }

/** How short a typed word may be and still be found inside a word, not only at its start. */
export const ANYWHERE_FROM = 3

const APOSTROPHES = new Set(["'", '‘', '’', 'ʼ'])

type Folded = { text: string; from: number[]; to: number[] }

/**
 * Letters and digits in lower case without accents; every other character is
 * a space, except apostrophes, which go, so "what’s" is "whats". `from` and
 * `to` give each folded character's place in the original text.
 */
function fold(s: string): Folded {
  let text = ''
  const from: number[] = []
  const to: number[] = []
  for (let i = 0; i < s.length;) {
    const ch = String.fromCodePoint(s.codePointAt(i)!)
    const end = i + ch.length
    if (!APOSTROPHES.has(ch)) {
      const base = ch.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
      for (let k = 0; k < base.length; k++) {
        text += /[\p{L}\p{N}]/u.test(base[k]) ? base[k] : ' '
        from.push(i)
        to.push(end)
      }
    }
    i = end
  }
  return { text, from, to }
}

/** The words typed, folded the same way. Empty when nothing searchable was typed. */
export function typedWords(typed: string): string[] {
  return fold(typed).text.split(' ').filter(Boolean)
}

/** Where a typed word is in folded text: at the start of a word, else anywhere once it is long enough; -1 when it isn't. */
function place(word: string, text: string): number {
  let anywhere = -1
  for (let i = text.indexOf(word); i >= 0; i = text.indexOf(word, i + 1)) {
    if (i === 0 || text[i - 1] === ' ') return i
    if (anywhere < 0) anywhere = i
  }
  return word.length >= ANYWHERE_FROM ? anywhere : -1
}

type Field = { raw: string; folded: Folded }
const field = (raw: string): Field => ({ raw, folded: fold(raw) })
const has = (f: Field | undefined, word: string) => !!f && place(word, f.folded.text) >= 0

/** The text with each typed word it holds marked, joined where they touch. */
function marked(f: Field, words: string[]): Marked {
  const spans: Mark[] = []
  for (const w of words) {
    const at = place(w, f.folded.text)
    if (at >= 0) spans.push([f.folded.from[at], f.folded.to[at + w.length - 1]])
  }
  spans.sort((a, b) => a[0] - b[0])
  const marks: Mark[] = []
  for (const s of spans) {
    const last = marks[marks.length - 1]
    if (last && s[0] <= last[1]) last[1] = Math.max(last[1], s[1])
    else marks.push([s[0], s[1]])
  }
  return { text: f.raw, marks }
}

/** The second line: shown only when the name leaves a word out; the heading if it holds one, else the first other word that does. */
function secondLine(name: Field, heading: Field | undefined, others: Field[], words: string[]): Marked | null {
  const missing = words.filter((w) => !has(name, w))
  if (!missing.length) return null
  if (heading && missing.some((w) => has(heading, w))) return marked(heading, words)
  const other = others.find((o) => missing.some((w) => has(o, w)))
  return other ? marked(other, words) : null
}

/**
 * The groups and settings that hold every typed word, each in its name, its
 * heading or its other words, in the order given. A group is listed when it
 * matches itself or any of its settings do; `count` is how many matched.
 */
export function searchGroups(groups: readonly SearchGroup[], typed: string): SearchResult {
  const words = typedWords(typed)
  if (!words.length) return { groups: [], count: 0 }
  let count = 0
  const hits: GroupHit[] = []
  for (const g of groups) {
    const name = field(g.name)
    const gWords = (g.words ?? []).map(field)
    const matched = words.every((w) => has(name, w) || gWords.some((o) => has(o, w)))
    const items: ItemHit[] = []
    for (const it of g.items) {
      const iName = field(it.name)
      const heading = it.heading ? field(it.heading) : undefined
      const others = (it.words ?? []).map(field)
      if (!words.every((w) => has(iName, w) || has(heading, w) || others.some((o) => has(o, w)))) continue
      items.push({ id: it.id, name: marked(iName, words), line: secondLine(iName, heading, others, words) })
    }
    if (!matched && !items.length) continue
    count += (matched ? 1 : 0) + items.length
    hits.push({
      id: g.id,
      matched,
      name: matched ? marked(name, words) : { text: g.name, marks: [] },
      line: matched ? secondLine(name, undefined, gWords, words) : null,
      items,
    })
  }
  return { groups: hits, count }
}

/** The pieces of a marked text, in order, for drawing: each with whether it is a typed word. */
export function markedParts(m: Marked): { text: string; mark: boolean }[] {
  const parts: { text: string; mark: boolean }[] = []
  let at = 0
  for (const [s, e] of m.marks) {
    if (s > at) parts.push({ text: m.text.slice(at, s), mark: false })
    parts.push({ text: m.text.slice(s, e), mark: true })
    at = e
  }
  if (at < m.text.length) parts.push({ text: m.text.slice(at), mark: false })
  return parts
}

/** "5 results", said above the matches. */
export function resultCount(n: number) {
  return n === 1 ? '1 result' : `${n.toLocaleString()} results`
}
