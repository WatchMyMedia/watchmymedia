// What a machine states about itself (its name, its model, its GPU) is
// printed inside the page's own sentences. Each is set apart in a bidi
// isolate (<bdi>), so letters of a right-to-left script in it can't reorder
// the page's words around it. The Transcoding pages draw it with `Stated`.

export type StatedPart = { text: string; stated: boolean }

/** A sentence split where it quotes what was stated, the longest first. */
export function statedParts(text: string, stated: readonly (string | null | undefined)[]): StatedPart[] {
  const quoted = [...new Set(stated.filter((s): s is string => !!s))].sort((a, b) => b.length - a.length)
  if (!quoted.length) return [{ text, stated: false }]
  const re = new RegExp(`(${quoted.map((q) => q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`, 'g')
  return text.split(re).filter(Boolean).map((part) => ({ text: part, stated: quoted.includes(part) }))
}
