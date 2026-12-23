import { formatBytes, plural } from './format'

/** What is on a device, or on several, and how many more wait for their device to come for them. */
type Held = { held: number; bytes: number; waiting?: number }

/**
 * ["4 titles", "3.4 GB", "1 waiting"]: what is there and the room it takes,
 * and apart from it what isn't there yet. `on` says where, "3.4 GB on Kitchen
 * iPad", and `none` stands for the first two where nothing is.
 */
export function heldWords({ held, bytes, waiting }: Held, what: string, { on, none }: { on?: string; none: string }): string[] {
  return [...(held ? [plural(held, what), [formatBytes(bytes), on].filter(Boolean).join(' on ')] : [none]), ...(waiting ? [`${waiting} waiting`] : [])]
}
