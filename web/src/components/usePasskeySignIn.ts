import { useCallback, useEffect, useRef, useState } from 'react'
import type { User } from '../authContext'
import type { PasskeyMessage } from '../lib/passkeys'
import type { PasskeySignIn } from '../lib/passkeySignIn'

/**
 * Sign-in with a passkey on the sign-in card, while `enabled`: the name
 * field's list and the button. The rules are PasskeySignIn's, loaded with
 * the ceremony code only on a sign-in page that offers passkeys.
 */
export function usePasskeySignIn(enabled: boolean, signedIn: (user: User) => Promise<void>) {
  const [waiting, setWaiting] = useState(false)
  const [problem, setProblem] = useState<PasskeyMessage | null>(null)
  const controller = useRef<Promise<PasskeySignIn<User>> | null>(null)
  const onSignedIn = useRef(signedIn)
  useEffect(() => { onSignedIn.current = signedIn }, [signedIn])

  useEffect(() => {
    if (!enabled) return
    const ready = import('../lib/passkeySignIn').then(({ passkeySignIn }) =>
      passkeySignIn<User>({ waiting: setWaiting, problem: setProblem, signedIn: (user) => onSignedIn.current(user) }))
    controller.current = ready
    // Only coming back to the page fetches options again, never a timer:
    // the person may be in the browser's window when one would fire.
    const seen = () => void ready.then((c) => c.visibility(document.visibilityState === 'visible'))
    seen()
    void ready.then((c) => c.listen())
    document.addEventListener('visibilitychange', seen)
    return () => {
      document.removeEventListener('visibilitychange', seen)
      if (controller.current === ready) controller.current = null
      void ready.then((c) => c.stop())
    }
  }, [enabled])

  const signIn = useCallback(() => void controller.current?.then((c) => c.signIn()), [])
  return { waiting, problem, signIn }
}
