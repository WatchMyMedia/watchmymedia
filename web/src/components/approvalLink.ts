import { useEffect } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { approveSearch, withoutCode } from '../lib/joinCode'

/**
 * The approval page's address, read as typed (`approveSearch`): the sign-in
 * card and the page both read it. A code an older link carries is taken out
 * of the address as soon as the page is drawn, so it is never on screen to
 * be typed back into the page; `on` is false where the page isn't drawn.
 */
export function useApprovalLink(on = true) {
  const path = useRouterState({ select: (s) => s.location.pathname })
  const searchStr = useRouterState({ select: (s) => s.location.searchStr })
  const navigate = useNavigate()
  const link = approveSearch(searchStr)
  const drop = on && link.code
  useEffect(() => {
    if (drop) void navigate({ href: `${path}${withoutCode(searchStr)}`, replace: true })
  }, [drop, navigate, path, searchStr])
  return link
}
