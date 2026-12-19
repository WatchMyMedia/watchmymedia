import { useCallback, useEffect, useRef, useState } from 'react'
import type { User } from '../authContext'
import { lazyLoad } from '../lib/lazyLoad'
import { unreachableMessage, type PasskeyMessage } from '../lib/passkeys'
import type { PasskeySignIn, SignInView } from '../lib/passkeySignIn'

// The card's code, with the ceremony's. A load that failed is tried again
// by the next press of the button.
const loadSignIn = lazyLoad(() => import('../lib/passkeySignIn'))

/** One sign-in page's passkeys, while they are offered: made once their code has loaded. */
type Card = { view: SignInView<User>; controller: PasskeySignIn<User> | null; gone: boolean; forApproval: () => string | null }

/** The card's sign-in, made and listening once its code is here; null when the page has gone meanwhile. */
async function ready(card: Card): Promise<PasskeySignIn<User> | null> {
  const { passkeySignIn } = await loadSignIn()
  if (card.gone) return null
  if (!card.controller) {
    card.controller = passkeySignIn<User>(card.view, card.forApproval)
    card.controller.visibility(document.visibilityState === 'visible')
    void card.controller.listen()
  }
  return card.controller
}

/**
 * Sign-in with a passkey on the sign-in card, while `enabled`: the name
 * field's list and the button. The rules are PasskeySignIn's, loaded with
 * the ceremony code only on a sign-in page that offers passkeys. If that
 * code doesn't load, the list stays empty and the button says the server
 * couldn't be reached, then tries again when it is pressed again.
 */
export function usePasskeySignIn(enabled: boolean, signedIn: (user: User) => Promise<void>, forApproval: string | null = null) {
  const [waiting, setWaiting] = useState(false)
  const [problem, setProblem] = useState<PasskeyMessage | null>(null)
  const card = useRef<Card | null>(null)
  const onSignedIn = useRef(signedIn)
  useEffect(() => { onSignedIn.current = signedIn }, [signedIn])
  const approval = useRef(forApproval)
  useEffect(() => { approval.current = forApproval }, [forApproval])

  useEffect(() => {
    if (!enabled) return
    const mine: Card = { view: { waiting: setWaiting, problem: setProblem, signedIn: (user) => onSignedIn.current(user) }, controller: null, gone: false, forApproval: () => approval.current }
    card.current = mine
    // Only coming back to the page fetches options again, never a timer:
    // the person may be in the browser's window when one would fire.
    const seen = () => mine.controller?.visibility(document.visibilityState === 'visible')
    document.addEventListener('visibilitychange', seen)
    // Nothing is said if the code doesn't load here: the button says so.
    ready(mine).catch(() => {})
    return () => {
      mine.gone = true
      document.removeEventListener('visibilitychange', seen)
      if (card.current === mine) card.current = null
      void mine.controller?.stop()
      // Passkeys no longer offered here: nothing of theirs holds the form.
      setWaiting(false)
      setProblem(null)
    }
  }, [enabled])

  const signIn = useCallback(async () => {
    const mine = card.current
    if (!mine) return
    if (mine.controller) return mine.controller.signIn()
    // The code is still on its way, or didn't come: say the card is waiting meanwhile.
    setProblem(null)
    setWaiting(true)
    try {
      const controller = await ready(mine)
      if (controller) await controller.signIn()
      else setWaiting(false)
    } catch {
      if (mine.gone) return
      setWaiting(false)
      setProblem(unreachableMessage('sign-in'))
    }
  }, [])
  return { waiting, problem, signIn }
}
