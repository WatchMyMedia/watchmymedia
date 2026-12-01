import { QUALITIES } from '../../src/lib/quality'

// The person's highest quality, when an admin has limited it (API level 38,
// `maxQuality` on `auth/me`): the player's Quality and Settings' Default
// quality offer nothing above it. The server caps every play anyway; this
// keeps the pickers from offering what it won't give. What the TV saved
// stays as it is, for other servers and for when the limit goes.

/**
 * The step the pickers stop at for `maxQuality`: 4K is 2160, 1080p 1080,
 * 720p 720 and SD 480. Undefined for none, and for a value this app doesn't
 * know, which the server caps by itself.
 */
export function qualityCap(maxQuality: string | null | undefined): string | undefined {
  switch (maxQuality) {
    case '4K': return '2160'
    case '1080p': return '1080'
    case '720p': return '720'
    case 'SD': return '480'
  }
  return undefined
}

const heightOf = (id: string) => QUALITIES.find((q) => q.id === id)?.maxHeight

/**
 * A quality as someone who can play nothing above `cap` has it: a fixed
 * step above it is the cap itself. Automatic and Original stay: the server
 * keeps them within the person's quality.
 */
export function withinCap(id: string, cap: string | undefined): string {
  const most = cap === undefined ? undefined : heightOf(cap)
  const height = heightOf(id)
  return cap !== undefined && most !== undefined && height !== undefined && height > most ? cap : id
}

/** The qualities to offer under `cap`, in their order: none above it. */
export function qualitiesWithin<T extends { id: string }>(qualities: readonly T[], cap: string | undefined): T[] {
  return qualities.filter((q) => withinCap(q.id, cap) === q.id)
}
