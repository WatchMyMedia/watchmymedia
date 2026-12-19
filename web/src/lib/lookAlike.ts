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
 * folded first, as UTS #39 says), case and accents gone, and
 * spaces, invisible characters and joining punctuation left out. Unicode's
 * data holds single characters only, so the Latin pairs drawn as one letter
 * (rn and m, vv and w, cl and d) are read as that letter here.
 */
export function skeleton(name: string): string {
  // As drawn first, so a capital I is l before case goes; then again, for what the lower case is drawn like.
  return drawnAs(drawnAs(name).toLocaleLowerCase('en'))
    .replace(/\p{M}/gu, '')
    .replace(/[\s\p{Cf}_.,'’‘ʼ`´\-‐‑‒–—−]+/gu, '')
    .replace(/rn/g, 'm').replace(/vv/g, 'w').replace(/cl/g, 'd')
}

/**
 * The worker a machine asking may be, or pass for: one whose name looks
 * the same (by its skeleton, so "Den РС" in Cyrillic and "den-pc" are
 * "Den PC"), or what the server numbered it after ("Den PC 2" beside "Den
 * PC").
 */
export function nameLike(asked: string, workers: readonly { name: string }[]): string | undefined {
  const a = skeleton(asked)
  const unnumbered = skeleton(asked.trim().replace(/\s+\d+$/, ''))
  return workers.find((w) => {
    const n = skeleton(w.name)
    return a === n || unnumbered === n
  })?.name
}
