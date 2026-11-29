import { lazy, Suspense, useState } from 'react'
import { useAuth } from '../authContext'
import { suggestPasskey } from '../lib/passkeys'
import { saidNotNow, usePasskeySupport } from './passkeys'

// The card is drawn rarely, so its code loads only when it shows.
const Card = lazy(() => import('./PasskeySuggestionCard'))

// Who answered it on this page, with Add a passkey or Not now: a later page
// with the card (after cancelling Add a passkey, say) doesn't bring it back.
const answered = new Set<number>()

/**
 * "Sign in faster next time": once after a password sign-in at an https://
 * name, in a browser that can make a passkey, for someone with none here.
 * Not now is remembered in this browser.
 */
export function PasskeySuggestion() {
  const auth = useAuth()
  const { support } = usePasskeySupport()
  const id = auth.user?.id ?? 0
  const [notNow] = useState(() => saidNotNow(id))
  const [closed, setClosed] = useState(() => answered.has(id))
  const show = !closed && suggestPasskey({
    signedInWith: auth.signedInWith, passkeysOn: auth.passkeysOn, protocol: location.protocol, hostname: location.hostname, support, passkeysHere: auth.passkeysHere, notNow,
  })
  if (!show) return null
  return (
    <Suspense fallback={null}>
      <Card userId={id} onAnswer={() => { answered.add(id); setClosed(true) }} />
    </Suspense>
  )
}
