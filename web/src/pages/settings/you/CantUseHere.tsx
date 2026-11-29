import { HTTPS_GUIDE } from '../../../lib/youSettings'

/**
 * Why passkeys can't be used here, as cantUseHere words it, with the guide
 * to an https address when the address is why. Account & devices' Passkeys
 * section and Add a passkey say it.
 */
export function CantUseHere({ why }: { why: { body: string; guide: boolean } }) {
  return (
    <>
      {why.body}
      {why.guide && <> <a href={HTTPS_GUIDE} target="_blank" rel="noreferrer">How to give the server an https address<span className="sr-only"> (opens in a new tab)</span></a></>}
    </>
  )
}
