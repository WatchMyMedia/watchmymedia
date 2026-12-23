import { useEffect, useRef } from 'react'
import type { QueryClient } from '@tanstack/react-query'
import { dayKey } from '../../lib/days'
import { useNow } from '../useNow'

/**
 * The day a list is told by, as "2026-12-23": the server's, which came with its
 * rows, or this browser's where it named none. On a page left open, `again`
 * reads the list once the day has turned here, and each hour after until it has
 * turned on the server too.
 */
export function useToday(server: string | undefined, again?: () => unknown): string {
  const now = new Date(useNow(60_000))
  const here = dayKey(now)
  const hour = `${here} ${now.getHours()}`
  const seen = useRef(hour)
  const read = useRef(again)
  useEffect(() => { read.current = again }, [again])
  useEffect(() => {
    if (seen.current === hour) return
    seen.current = hour
    if (server && server < here) void read.current?.()
  }, [hour, here, server])
  return server ?? here
}

type Says = { today?: string }

/** The server's day as the histories already read have told it, for a page that must name a day before its own list answers. */
export function dayTold(qc: QueryClient): string | undefined {
  const lists = qc.getQueriesData<Says & { pages?: Says[] }>({ predicate: ({ queryKey }) => queryKey[1] === 'history' })
  return lists.flatMap(([, data]) => (data?.pages ?? [data]).flatMap((page) => page?.today ?? [])).sort().at(-1)
}
