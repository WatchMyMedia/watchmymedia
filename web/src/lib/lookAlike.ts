// Whether a machine asking to help has a name that looks like a worker's:
// the same name set up again, or one made to pass for it. Names are told
// apart by how they look, from Unicode's confusables data (UTS #39), which
// src/lib/confusables.ts holds, generated from the version it names.

import { CONFUSABLES } from './confusables'

let table: Map<string, string> | null = null

/** Each character Unicode says is drawn like another, and that other (its prototype). */
function prototypes(): Map<string, string> {
  if (table) return table
  table = new Map()
  for (const entry of CONFUSABLES.split(',')) {
    const [source, target] = entry.split(':')
    table.set(String.fromCodePoint(parseInt(source, 16)), String.fromCodePoint(...target.split(' ').map((h) => parseInt(h, 16))))
  }
  return table
}

/** Every character as its prototype, decomposed before and after, as UTS #39's skeleton is made. */
function drawnAs(s: string): string {
  const map = prototypes()
  return [...s.normalize('NFD')].map((c) => map.get(c) ?? c).join('').normalize('NFD')
}

/**
 * A name as it looks rather than as it is spelled, for telling look-alikes
 * apart: each character as the one Unicode says it is drawn like (a
 * Cyrillic а as a, 0 as O, 1 and I as l, and the full-width letters,
 * ligatures and Roman numerals, which the data holds too, so nothing is
 * folded first, as UTS #39 says), case and accents gone, and spaces,
 * invisible characters and punctuation left out. Unicode's data reads m
 * as rn, in either case; the other Latin pairs drawn as one letter (vv and
 * w, cl and d) are read as that letter here, in the case they are drawn
 * alike in: "Clare" isn't "Dare". And i is read as l, which it
 * passes for in a name read in passing ("offlce", "Mac Studlo").
 */
export function skeleton(name: string): string {
  // As drawn first, so a capital I is l before case goes.
  const drawn = drawnAs(name)
    .replace(/\p{Cf}/gu, '')
    .replace(/vv/g, 'w').replace(/VV/g, 'W').replace(/cl/g, 'd')
  // Then again, for what the lower case is drawn like.
  return drawnAs(drawn.toLocaleLowerCase('en'))
    .replace(/\p{M}/gu, '')
    .replace(/[\s\p{P}]+/gu, '')
    .replace(/i/g, 'l')
}

/**
 * The worker a machine asking may be, or pass for: one whose name looks
 * the same (by its skeleton, so "Den РС" in Cyrillic, "den-pc" and "Den/PC"
 * are "Den PC"), or what the server, or someone, numbered it after ("Den
 * PC 2", "Den PC (2)" or "Den PC #2" beside "Den PC"). A name of
 * punctuation alone has no skeleton, so it is like only the same name.
 */
export function nameLike(asked: string, workers: readonly { name: string }[]): string | undefined {
  const a = skeleton(asked)
  const unnumbered = skeleton(asked.trim().replace(/[\s\p{P}]*\d+\p{P}*$/u, ''))
  const same = (n: string) => n.trim().toLocaleLowerCase('en')
  return workers.find((w) => {
    const n = skeleton(w.name)
    if (!a || !n) return same(asked) === same(w.name)
    return a === n || unnumbered === n
  })?.name
}
