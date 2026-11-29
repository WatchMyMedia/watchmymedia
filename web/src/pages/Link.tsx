import { useEffect } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { linkRedirect } from '../lib/youSettings'

/**
 * /link, which a TV's QR code and the phone and tablet apps' "Open the link
 * page" open with ?code=…: Link a TV now lives in Settings,
 * so this goes to its second step, Check
 * it's yours, with the code in the address. Someone signed out signs in here
 * first, as before (the sign-in page says why), and arrives there after. An
 * app's link for its own sign-in also says from=app, which goes along, so
 * a browser that signed in here only for the app signs out once it's
 * approved (lib/appLink.ts).
 */
export function LinkDevice({ code, from }: { code?: string; from?: 'app' }) {
  const navigate = useNavigate()
  useEffect(() => {
    void navigate({ href: linkRedirect(code, from), replace: true })
  }, [code, from, navigate])
  return null
}
