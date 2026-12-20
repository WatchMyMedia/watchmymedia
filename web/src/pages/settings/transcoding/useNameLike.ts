import { useEffect, useState } from 'react'
import type { nameLike as NameLike } from '../../../lib/lookAlike'

// The look-alike rules hold Unicode's confusables table, 74 kB: they load
// once a machine is asking, not with Transcoding.
let nameLike: typeof NameLike | null = null
let loading: Promise<typeof NameLike> | null = null

/** Loads the look-alike rules, once; a load that failed is tried again by the next caller. */
export function loadNameLike(): Promise<typeof NameLike> {
  loading ??= import('../../../lib/lookAlike').then(
    (m) => (nameLike = m.nameLike),
    (e: unknown) => {
      loading = null
      throw e
    },
  )
  return loading
}

/** Whether the look-alike rules have loaded. */
export function nameLikeLoaded(): boolean {
  return nameLike !== null
}

/** The worker a machine asking may be, or pass for (`nameLike` in lib/lookAlike.ts), once the rules have loaded. */
export function useNameLike(asked: string, workers: readonly { name: string }[] | undefined): string | undefined {
  const [, setLoaded] = useState(nameLikeLoaded)
  useEffect(() => {
    if (!nameLike) loadNameLike().then(() => setLoaded(true), () => {})
  }, [])
  return nameLike && workers ? nameLike(asked, workers) : undefined
}
