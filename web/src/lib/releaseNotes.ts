// The running version's notes, as the server carries them (`currentNotes`):
// this release's section of the changelog, in Markdown. What's new in this
// version draws its headings, paragraphs, lists and links, with bold kept as
// bold and *emphasis* as emphasis, and nothing else: no HTML, pictures or tables, and a code span is its
// words. The page builds elements from these blocks; nothing is set as HTML.

/** A run of words: plain, bold, emphasized, or a link. */
export type NoteText = { text: string; strong?: boolean; em?: boolean; href?: string }

export type NoteBlock =
  | { kind: 'heading'; text: NoteText[] }
  | { kind: 'paragraph'; text: NoteText[] }
  | { kind: 'list'; ordered: boolean; items: NoteText[][] }

/** Where a link in the notes may go. A path in the repository opens on GitHub. */
const REPOSITORY = 'https://github.com/WatchMyMedia/watchmymedia/blob/main/'

export function noteHref(href: string): string | undefined {
  const h = href.trim()
  if (/^https?:\/\//i.test(h)) return h
  if (/^mailto:/i.test(h)) return h
  // Any other scheme (javascript:, data:) is no link.
  if (/^[a-z][a-z0-9+.-]*:/i.test(h) || h.startsWith('//')) return undefined
  if (h.startsWith('#') || h === '') return undefined
  return REPOSITORY + h.replace(/^\.?\//, '')
}

/** Whether the `*` at `at`, read after any `**` before it, stands alone. */
const single = (source: string, at: number) => source[at] === '*' && source[at + 1] !== '*'

/** Where a lone `*` after a word closes emphasis opened before `from`; -1 for none. */
function emphasisEnd(source: string, from: number): number {
  for (let j = from; j < source.length; j++) {
    if (source.startsWith('**', j)) { j++; continue }
    if (single(source, j) && !/\s/.test(source[j - 1])) return j
  }
  return -1
}

/** A line's inline Markdown: links, bold, emphasis, code spans; HTML tags are kept as their words. */
export function noteText(source: string): NoteText[] {
  const out: NoteText[] = []
  let strong = false
  let em = false
  const marks = (): Omit<NoteText, 'text'> => ({ ...(strong ? { strong } : {}), ...(em ? { em } : {}) })
  const push = (text: string, more: Omit<NoteText, 'text'> = marks()) => {
    if (!text) return
    const last = out[out.length - 1]
    if (last && !last.href && !more.href && !!last.strong === !!more.strong && !!last.em === !!more.em) last.text += text
    else out.push({ text, ...more })
  }
  let i = 0
  while (i < source.length) {
    const rest = source.slice(i)
    if (rest.startsWith('**')) {
      strong = !strong
      i += 2
      continue
    }
    // A lone * opens emphasis before a word, when another closes it after one; else it is an asterisk.
    if (single(source, i)) {
      if (em && i > 0 && !/\s/.test(source[i - 1])) {
        em = false
        i += 1
        continue
      }
      if (!em && i + 1 < source.length && !/\s/.test(source[i + 1])) {
        if (emphasisEnd(source, i + 2) > 0) {
          em = true
          i += 1
          continue
        }
      }
    }
    if (rest[0] === '`') {
      const end = source.indexOf('`', i + 1)
      if (end > i) {
        push(source.slice(i + 1, end))
        i = end + 1
        continue
      }
    }
    if (rest[0] === '[') {
      const m = /^\[([^\]]*)\]\(([^)\s]*)\)/.exec(rest)
      if (m) {
        const words = m[1].replace(/\*+|`/g, '')
        const href = noteHref(m[2])
        push(words, href ? { href, ...marks() } : marks())
        i += m[0].length
        continue
      }
    }
    if (rest[0] === '\\' && rest.length > 1) {
      push(rest[1])
      i += 2
      continue
    }
    push(rest[0])
    i += 1
  }
  return out
}

/**
 * The notes as blocks. A line of `#` is a heading; so is a paragraph that is
 * all bold (`**Where addresses are**`), as the changelog heads its parts.
 * `- ` and `1. ` start a list's item; lines indented under one carry it on.
 */
export function noteBlocks(markdown: string): NoteBlock[] {
  const blocks: NoteBlock[] = []
  const lines = markdown.replace(/\r\n?/g, '\n').split('\n')
  let para: string[] = []
  let list: { ordered: boolean; items: string[] } | null = null
  const flushPara = () => {
    if (!para.length) return
    const text = para.join(' ').trim()
    para = []
    if (!text) return
    const bold = /^\*\*([^*]+)\*\*:?$/.exec(text)
    if (bold) blocks.push({ kind: 'heading', text: noteText(bold[1]) })
    else blocks.push({ kind: 'paragraph', text: noteText(text) })
  }
  const flushList = () => {
    if (!list) return
    blocks.push({ kind: 'list', ordered: list.ordered, items: list.items.map((t) => noteText(t.trim())) })
    list = null
  }
  for (const raw of lines) {
    const line = raw.replace(/\s+$/, '')
    if (!line.trim()) {
      flushPara()
      // A blank line between items keeps the list going; anything else after it ends it.
      continue
    }
    const heading = /^\s{0,3}#{1,6}\s+(.*?)\s*#*$/.exec(line)
    if (heading) {
      flushPara()
      flushList()
      blocks.push({ kind: 'heading', text: noteText(heading[1]) })
      continue
    }
    const item = /^\s{0,3}([-*+]|\d+[.)])\s+(.*)$/.exec(line)
    if (item) {
      flushPara()
      const ordered = /\d/.test(item[1])
      if (list && list.ordered !== ordered) flushList()
      if (!list) list = { ordered, items: [] }
      list.items.push(item[2])
      continue
    }
    if (list && /^\s+\S/.test(line) && !para.length) {
      list.items[list.items.length - 1] += ` ${line.trim()}`
      continue
    }
    flushList()
    para.push(line.trim())
  }
  flushPara()
  flushList()
  return blocks
}
