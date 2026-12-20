import { useCallback, useEffect, useSyncExternalStore } from 'react'
import { useRouter } from '@tanstack/react-router'
import { approvalSearch, approveSearch } from '../lib/joinCode'

/**
 * The approval page's address, read as typed from the router's history
 * (`approveSearch`): the sign-in card and the page both read it. Anything
 * but the request and `from=app` (an older link's code, any other
 * parameter, a fragment) is taken out of the address as soon as the page
 * is drawn, so it is never on screen to be typed back into the page; `on`
 * is false where the page isn't drawn.
 */
export function useApprovalLink(on = true) {
  const router = useRouter()
  const subscribe = useCallback((changed: () => void) => router.history.subscribe(changed), [router])
  const location = () => router.history.location
  const { pathname, search, hash } = useSyncExternalStore(subscribe, location, location)
  const link = approveSearch(search)
  const tidy = approvalSearch(link)
  const untidy = on && (search !== tidy || hash !== '')
  useEffect(() => {
    // Straight to the history: the router's navigate would parse the ID again, and lose digits.
    if (untidy) router.history.replace(`${pathname}${tidy}`)
  }, [untidy, router, pathname, tidy])
  return link
}
