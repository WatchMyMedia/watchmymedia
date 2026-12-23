import type { ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Dialog } from '../Dialog'

/**
 * Asks before something that can't be taken back: what it does, Cancel and the
 * button that does it. One that fails says why and can be pressed again.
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
        {acting.isError && (
          <p role="alert" className="text-sm text-red-400">
            {acting.error.message}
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
