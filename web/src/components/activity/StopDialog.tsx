import { useState } from 'react'
import { AskFirst } from './AskFirst'
import { askedText } from './styles'

/** Asks before a play is stopped, with room for a word to the person where the player can show one. */
export function StopDialog({ title, body, messageFor, stop, onClose }: { title: string; body: string; messageFor?: string; stop: (message: string) => Promise<unknown>; onClose: () => void }) {
  const [message, setMessage] = useState('')
  return (
    <AskFirst title={title} confirm="Stop this play" doing="Stopping…" act={() => stop(message.trim())} onDone={onClose} onClose={onClose}>
      <p className={askedText}>{body}</p>
      {messageFor && (
        <label className="block text-sm">
          Message for {messageFor} (optional)
          <input value={message} onChange={(e) => setMessage(e.target.value)} maxLength={200} autoFocus className="mt-1.5 min-h-11 w-full rounded-lg border border-line-2 bg-ground px-3" />
        </label>
      )}
    </AskFirst>
  )
}
