import type { ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { visibleConfirmationError } from '../../api/withConfirm'
import { Dialog } from '../Dialog'
import { errorText } from '../settings/hooks'

/**
 * Asks before something that can't be taken back: what it does, Cancel and the
 * button that does it. One that fails says why and can be pressed again; the
 * password step put away is no failure.
 */
export function AskFirst({ title, subtitle, confirm, doing = confirm, act, onDone, onClose, children }: { title: string; subtitle?: string; confirm: string; /** What the button says while it is under way. */ doing?: string; act: () => Promise<unknown>; onDone: () => void; onClose: () => void; children: ReactNode }) {
  const acting = useMutation({ mutationFn: act, onSuccess: onDone })
  return (
    <Dialog title={title} subtitle={subtitle} onClose={onClose} width="max-w-[30rem]">
      <form
        className="space-y-4 px-6 pb-6 pt-4"
        onSubmit={(e) => {
          e.preventDefault()
          acting.mutate()
        }}
      >
        {children}
        {acting.error && visibleConfirmationError(acting.error) && (
          <p role="alert" className="text-sm text-red-400">
            {errorText(acting.error)}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" onClick={onClose} className="btn">
            Cancel
          </button>
          <button type="submit" disabled={acting.isPending} className="btn btn-primary">
            {acting.isPending ? doing : confirm}
          </button>
        </div>
      </form>
    </Dialog>
  )
}

/** The one line a dialog asks for: a word to somebody, a note, a name. */
export function AskedLine({ label, value, onChange, most = 200, needed, placeholder }: { label: string; value: string; onChange: (value: string) => void; most?: number; needed?: boolean; placeholder?: string }) {
  return (
    <label className="block text-sm">
      {label}
      <input value={value} onChange={(e) => onChange(e.target.value)} maxLength={most} required={needed} placeholder={placeholder} autoFocus className="mt-1.5 min-h-11 w-full rounded-lg border border-line-2 bg-ground px-3 placeholder:text-neutral-500" />
    </label>
  )
}
