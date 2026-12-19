import { useEffect, useState } from 'react'

// What a worker's page leaves for the page it moves to: a rename moves to
// the new name's address and a removal to Transcoding, where a new page is
// drawn. Each is read once while that page first draws, and cleared after.

type Removed = { name: string; title: string; body: string }
let removed: Removed | null = null
let renamed: { from: string; to: string } | null = null

export function noteRemoved(words: Removed) {
  removed = words
}

/** What a worker's page removed just before Transcoding opened, read once. */
export function useRemoved(): Removed | null {
  const [said] = useState(() => removed)
  useEffect(() => {
    removed = null
  }, [])
  return said
}

export function noteRenamed(from: string, to: string) {
  renamed = { from, to }
}

/** The name a worker had before this page's rename, read once by the page at its new name. */
export function useRenamedFrom(name: string): string | null {
  const [from] = useState(() => (renamed?.to === name ? renamed.from : null))
  useEffect(() => {
    if (from) renamed = null
  }, [from])
  return from
}
