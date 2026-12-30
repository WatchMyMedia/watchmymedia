import { createPortal } from 'react-dom'
import { useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { errorText } from '../../../components/settings/hooks'
import { turnOffRefusal } from '../../../lib/securitySettings'
import { CHECKS, type CheckProvider } from '../../../lib/checkProviders'

// Both dialogs are drawn at the end of the page, not where they are opened:
// a task's steps are a form, and the dialog has a form of its own, which may
// not sit inside another.

/**
 * Turn sign-in protection off, whichever check is on. Asks for the password
 * away from home. `onDone` runs even if the page under it has moved on, as
 * Try it's does once protection is off.
 */
export function TurnOffProtectionDialog({ check, onClose, onStart, onDone, onFailed }: { check: CheckProvider; onClose: () => void; onStart?: () => void; onDone: () => void; onFailed?: () => void }) {
  const update = useUpdateSettings()
  return createPortal(
    <ConfirmDialog
      title="Turn off sign-in protection?"
      lede={`The sign-in page stops showing the ${CHECKS[check].company} check. People already signed in aren’t affected. You can turn it on again any time.`}
      confirmLabel="Turn off"
      guarded
      busy={update.isPending}
      error={update.isError && visibleConfirmationError(update.error) ? turnOffRefusal(update.error) : undefined}
      onConfirm={() => {
        onStart?.()
        update.mutateAsync({ challenge: { siteKey: '' } }).then(onDone, () => onFailed?.())
      }}
      onClose={onClose}
    />,
    document.body,
  )
}

/**
 * Turn admin settings away from home off. Away from
 * home it says first that it closes server settings for this admin too, and
 * it asks for the password. `onDone` runs once it is off, in place of
 * `onClose`; `onStart` as the request goes and `onFailed` if it is refused,
 * since away from home the page under it closes as the answer comes.
 */
export function TurnOffRemoteAdminDialog({ away, onClose, onStart, onDone = onClose, onFailed }: { away: boolean; onClose: () => void; onStart?: () => void; onDone?: () => void; onFailed?: () => void }) {
  const update = useUpdateSettings()
  return createPortal(
    <ConfirmDialog
      title="Turn off admin settings away from home?"
      confirmLabel="Turn off"
      guarded
      busy={update.isPending}
      error={update.isError && visibleConfirmationError(update.error) ? errorText(update.error) : undefined}
      onConfirm={() => {
        onStart?.()
        update.mutate({ remoteAdmin: false }, { onSuccess: onDone, onError: () => onFailed?.() })
      }}
      onClose={onClose}
    >
      {away && <p className="text-sm font-semibold text-amber-300">You’re away from home, so this closes server settings for you too, straight away.</p>}
      <p className={`text-sm text-neutral-300 ${away ? 'mt-3' : ''}`}>You won’t be able to change server settings away from home until an admin turns this back on from your home network or tailnet.</p>
    </ConfirmDialog>,
    document.body,
  )
}
