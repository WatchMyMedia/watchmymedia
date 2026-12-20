import type { DefaultOptions } from '@tanstack/react-query'

/**
 * The web app's query defaults: a reply is fresh for ten seconds, so
 * pages that read the same thing share one request, and a failed read is
 * tried once more. The pressing tests draw with the same freshness, so a
 * read that must reach the server says so (`staleTime: 0`) and is seen
 * to.
 */
export const QUERY_DEFAULTS = { queries: { staleTime: 10_000, retry: 1 } } satisfies DefaultOptions
