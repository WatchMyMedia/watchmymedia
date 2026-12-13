import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { ConfirmationCancelled, ConfirmationInterrupted, registerPasswordPrompt, STEP_CLOSED } from '../api/withConfirm'
import { primaryButton, secondaryButton, textInput } from './SettingsPanel'
import { afterCheck, confirmationGate } from '../lib/confirmItsYou'
import { BrowserWaiting } from './PasskeyParts'
import { useCheckItsYou } from './passkeys'
import { Message } from './settings/Frame'

/** One shared native modal, including above another action's native dialog. */
export function PasswordConfirmationHost({ name, passkeysHere }: { name: string; passkeysHere: number }) {
  const lastFocused = useRef<HTMLElement | null>(null)
  const [returnFocus, setReturnFocus] = useState<HTMLElement | null>(null)
  const [action, setAction] = useState<string | null>(null)
  // One confirmation at a time, resolved only when the person confirmed.
  const [gate] = useState(() => confirmationGate(() => new ConfirmationCancelled(), () => new ConfirmationInterrupted(STEP_CLOSED)))
  useEffect(() => {
    const rememberFocus = (event: FocusEvent) => { if (!gate.open && event.target instanceof HTMLElement && event.target !== document.body) lastFocused.current = event.target }
    const rememberPointer = (event: PointerEvent) => {
      if (gate.open || !(event.target instanceof Element)) return
      const target = event.target.closest<HTMLElement>('button, a, input, select, textarea')
      if (target) lastFocused.current = target
    }
    document.addEventListener('focusin', rememberFocus)
    document.addEventListener('pointerdown', rememberPointer, true)
    const unregister = registerPasswordPrompt((purpose) => gate.ask(() => {
      const active = document.activeElement
      setReturnFocus(active instanceof HTMLElement && active !== document.body ? active : lastFocused.current)
      setAction(purpose)
    }))
    return () => { document.removeEventListener('focusin', rememberFocus); document.removeEventListener('pointerdown', rememberPointer, true); unregister(); gate.close() }
  }, [gate])
  const finish = (confirmed: boolean) => {
    setAction(null)
    gate.finish(confirmed)
  }
  return action === null ? null : <ConfirmPasswordDialog name={name} passkeysHere={passkeysHere} action={action} returnFocus={returnFocus} onFinish={finish} />
}

/**
 * The password again, away from home. Someone with a passkey at this
 * address, in a browser that can use it, is offered the passkey first, as
 * "Confirm it's you"; everyone else gets the password, as before.
 */
function ConfirmPasswordDialog({ name, passkeysHere, action, returnFocus, onFinish }: { name: string; passkeysHere: number; action: string; returnFocus: HTMLElement | null; onFinish: (confirmed: boolean) => void }) {
  const id = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const field = useRef<HTMLInputElement>(null)
  const passkeyButton = useRef<HTMLButtonElement>(null)
  const { way: mode, switchTo, passkeyFirst: offerPasskey, password: pw, passkey: pk, busy } = useCheckItsYou(passkeysHere)
  // The browser closed the dialog while a check was answering.
  const closedByBrowser = useRef(false)
  useEffect(() => {
    const modal = dialog.current!
    const trigger = returnFocus
    closedByBrowser.current = false
    modal.showModal()
    return () => {
      modal.close()
      requestAnimationFrame(() => {
        if (!trigger?.isConnected) return
        if (!trigger.matches(':disabled')) { trigger.focus(); return }
        const observer = new MutationObserver(() => {
          if (!trigger.isConnected || !trigger.matches(':disabled')) { observer.disconnect(); if (trigger.isConnected) trigger.focus() }
        })
        observer.observe(trigger, { attributes: true, attributeFilter: ['disabled'] })
        window.setTimeout(() => observer.disconnect(), 1000)
      })
    }
  }, [returnFocus])
  // Each way of confirming opens with its own control focused.
  useEffect(() => {
    if (mode === 'password') field.current?.focus()
    else passkeyButton.current?.focus()
  }, [mode])
  const cancel = () => { if (!busy) onFinish(false) }
  // The page closes the dialog only by taking it down, or to show it again
  // at once. Any other close is the browser's: Cancel, or once a check that
  // is still answering has answered.
  const closed = () => {
    const modal = dialog.current
    if (!modal?.isConnected || modal.open) return
    if (busy) closedByBrowser.current = true
    else onFinish(false)
  }
  const checked = (confirmed: boolean) => {
    const next = afterCheck(confirmed, closedByBrowser.current)
    if (next !== 'try again') onFinish(next === 'confirmed')
    return next
  }
  const withPasskey = async () => {
    checked(await pk.run())
  }
  const keep = 'This browser won’t ask again for 10 minutes. This action is recorded in the server’s log.'
  return (
    <dialog ref={dialog} onKeyDown={trapDialogTab} aria-labelledby={`${id}-title`} aria-describedby={`${id}-description`}
      onCancel={(e) => { e.preventDefault(); cancel() }} onClose={closed} onClick={(e) => { if (e.target === e.currentTarget) cancel() }}
      className="mx-auto my-6 max-h-[calc(100%-3rem)] w-[calc(100%-2rem)] max-w-md overflow-y-auto rounded-xl border border-line-2 bg-surface p-6 text-neutral-100 shadow-xl backdrop:bg-black/80 sm:my-10 sm:max-h-[calc(100%-5rem)]">
      {mode === 'passkey' ? (
        <>
          <h2 id={`${id}-title`} className="text-xl font-semibold">Confirm it’s you</h2>
          <p id={`${id}-description`} className="mt-2 text-sm text-neutral-400">You’re away from home. Confirm it’s you to {action}.</p>
          <div className="mt-5 flex flex-wrap gap-3">
            <button ref={passkeyButton} type="button" className={`${primaryButton} inline-flex min-h-[44px] items-center gap-2`} disabled={busy} onClick={() => void withPasskey()}>Use a passkey</button>
            <button type="button" className={`${secondaryButton} min-h-[44px]`} disabled={busy} onClick={() => switchTo('password')}>Use your password instead</button>
          </div>
          {pk.busy && <BrowserWaiting className="mt-4">Follow its window to choose your passkey.</BrowserWaiting>}
          {pk.problem && <Message tone={pk.problem.tone} title={pk.problem.title} className="mt-4" focus>{pk.problem.body}</Message>}
          <p className="mt-4 text-sm text-neutral-400">{keep}</p>
          <div className="mt-5 flex justify-end gap-3 border-t border-line pt-4">
            <button type="button" className={`${secondaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={busy} onClick={cancel}>Cancel</button>
          </div>
        </>
      ) : (
        <>
          <h2 id={`${id}-title`} className="text-xl font-semibold">Enter your password</h2>
          <p id={`${id}-description`} className="mt-2 text-sm text-neutral-400">You’re away from home. Enter your password to {action}.</p>
          <form className="mt-5 space-y-4" onSubmit={async (event) => {
            event.preventDefault()
            if (checked(await pw.submit()) === 'try again') field.current?.focus()
          }}>
            <label className="block" htmlFor={`${id}-password`}>
              <span className="mb-1.5 block text-sm text-neutral-300">Password for {name}</span>
              <input ref={field} id={`${id}-password`} type="password" autoComplete="current-password" required maxLength={256} value={pw.password}
                onChange={(e) => pw.setPassword(e.target.value)} readOnly={pw.checking} aria-invalid={!!pw.error} aria-describedby={pw.error ? `${id}-error` : undefined} className={`${textInput} min-h-[44px] w-full`} />
            </label>
            {pw.error && <p id={`${id}-error`} role="alert" className="text-sm text-warn">{pw.error}</p>}
            <p className="text-sm text-neutral-400">
              {keep}
              {offerPasskey && <> <button type="button" className="font-medium text-neutral-100 underline underline-offset-2" onClick={() => switchTo('passkey')}>Use a passkey instead</button></>}
            </p>
            <div className="flex justify-end gap-3 border-t border-line pt-4">
              <button type="button" className={`${secondaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={pw.checking} onClick={cancel}>Cancel</button>
              <button type="submit" className={`${primaryButton} min-h-[44px] flex-1 sm:flex-none`} disabled={pw.checking || pw.wait > 0}>{pw.checking ? 'Checking…' : 'Continue'}</button>
            </div>
          </form>
        </>
      )}
    </dialog>
  )
}

/** Native dialogs make the page inert; explicitly wrap Tab at their ends. */
function trapDialogTab(event: KeyboardEvent<HTMLDialogElement>) {
  if (event.key !== 'Tab') return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>('input:not([disabled]), button:not([disabled])')]
  const first = items[0], last = items.at(-1)
  if (event.shiftKey ? document.activeElement === first : document.activeElement === last) {
    event.preventDefault()
    ;(event.shiftKey ? last : first)?.focus()
  }
}
