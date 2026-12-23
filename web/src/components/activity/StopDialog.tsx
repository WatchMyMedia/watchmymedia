import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Dialog } from '../Dialog'

/** Asks before a play is stopped, with room for a word to the person where the player can show one. */
export function StopDialog({ title, body, messageFor, stop, onClose }: { title: string; body: string; messageFor?: string; stop: (message: string) => Promise<unknown>; onClose: () => void }) {
  const [message, setMessage] = useState('')
  const stopping = useMutation({ mutationFn: () => stop(message.trim()), onSuccess: onClose })
  return (
    <Dialog title={title} onClose={onClose} width="max-w-[30rem]">
      <form
        className="space-y-4 px-6 pb-6 pt-4"
        onSubmit={(e) => {
          e.preventDefault()
          stopping.mutate()
        }}
      >
        <p className="text-[15px] leading-relaxed text-neutral-200">{body}</p>
        {messageFor && (
          <label className="block text-sm">
            Message for {messageFor} (optional)
            <input value={message} onChange={(e) => setMessage(e.target.value)} maxLength={200} autoFocus className="mt-1.5 min-h-11 w-full rounded-lg border border-line-2 bg-ground px-3" />
          </label>
        )}
        {stopping.isError && (
          <p role="alert" className="text-sm text-red-400">
            {stopping.error.message}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" onClick={onClose} className="btn">
            Cancel
          </button>
          <button type="submit" disabled={stopping.isPending} className="btn btn-primary">
            {stopping.isPending ? 'Stopping…' : 'Stop this play'}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
