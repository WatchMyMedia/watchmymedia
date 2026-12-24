// Small pieces every sentence is made of: lists of names and small counts.

/** "a", "a and b", "a, b and c". */
export function listed(items: readonly string[]): string {
  return items.length < 3 ? items.join(' and ') : `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`
}

const SMALL = ['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine', 'ten']

/** "two", "ten", "12": a small count as a word inside a sentence. */
export function inWords(n: number): string {
  return SMALL[n] ?? n.toLocaleString('en-US')
}

/** The same, starting a sentence: "Two", "Ten", "12". */
export function inWordsFirst(n: number): string {
  const word = inWords(n)
  return word.charAt(0).toUpperCase() + word.slice(1)
}

/** "once", "twice", "3 times". */
export function timesWords(n: number): string {
  return n === 1 ? 'once' : n === 2 ? 'twice' : `${n.toLocaleString('en-US')} times`
}
