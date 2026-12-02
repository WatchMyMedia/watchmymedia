/**
 * Typed characters standing in for a picture: ✕ for Close, ✓ for done, ▶ for
 * Play, ★ before a score, an arrow after a link, an emoji. Each font draws
 * them differently and a screen reader reads out their Unicode names, so the
 * apps draw the shared pictures (`icons.ts`) instead. The web app's and the
 * TV app's tests read their source with `typedIcons` so none comes back; the
 * rule's own cases are in `typedIcons.cases.json`.
 *
 * What stays as text: › between two places ("Settings › Users"), → between
 * two values ("1080p → 720p"), · between facts, and … at the end of a label.
 */

/** Never words: each is a picture typed as a character. */
export const TYPED_ICONS = '✕✖✗✘✓✔‹←↑↓↗↩↪⇧⌫▶►◀◄▲▼⏵⏴⏶⏷⏸⏯⏮⏭⏪⏩❚★☆●⋯⋮'

/** Text only between two words or values on the same line; at a label's end or start, a picture. */
const BETWEEN = '›→'

/** One typed character found in source: its line (from 1), the character and the line's text. */
export type TypedIcon = { line: number; char: string; text: string }

const emoji = /\p{Emoji_Presentation}/u

/**
 * Comments, blanked to spaces so lines keep their numbers: a comment may
 * describe a character. Strings and template literals are kept.
 */
export function withoutComments(source: string): string {
  let out = ''
  let i = 0
  let quote = ''
  while (i < source.length) {
    const c = source[i]
    const next = source[i + 1]
    if (quote) {
      out += c
      // A quote other than a template's ends with its line, so one inside a regex (/["']/) can't hide the comments below it.
      if (c === '\n' && quote !== '`') {
        quote = ''
        i++
        continue
      }
      if (c === '\\') {
        out += next ?? ''
        i += 2
        continue
      }
      if (c === quote) quote = ''
      i++
      continue
    }
    if (c === '/' && next === '*') {
      const end = source.indexOf('*/', i + 2)
      const stop = end < 0 ? source.length : end + 2
      out += source.slice(i, stop).replace(/[^\n]/g, ' ')
      i = stop
      continue
    }
    // A line comment, but not the "//" of an address in words or a string.
    if (c === '/' && next === '/' && source[i - 1] !== ':') {
      const end = source.indexOf('\n', i)
      const stop = end < 0 ? source.length : end
      out += ' '.repeat(stop - i)
      i = stop
      continue
    }
    if (c === "'" || c === '"' || c === '`') quote = c
    out += c
    i++
  }
  return out
}

/** Whether a › or → at `at` sits between two pieces of text, and so is words. */
function between(line: string, at: number): boolean {
  const before = line.slice(0, at).trimEnd()
  const after = line.slice(at + 1).trimStart()
  if (!before || !after) return false
  // After an element's end ("Settings › API</a> › Create") the words go on; after its start, they begin.
  const opens = /[>'"`(]$/.test(before) && !/<\/[A-Za-z][\w.]*>$/.test(before)
  return !opens && !/^[<'"`)]/.test(after)
}

/** Every typed picture in a source file, comments left out. */
export function typedIcons(source: string): TypedIcon[] {
  const found: TypedIcon[] = []
  withoutComments(source).split('\n').forEach((text, index) => {
    let offset = 0
    for (const char of text) {
      const typed = TYPED_ICONS.includes(char) || emoji.test(char) || (BETWEEN.includes(char) && !between(text, offset))
      if (typed) found.push({ line: index + 1, char, text: text.trim() })
      offset += char.length
    }
  })
  return found
}
