import { useState } from 'react'
import { AskedLine, AskFirst } from './AskFirst'
import { askedText } from './styles'

/** Asks before a play is stopped, with room for a word to the person where the player can show one. */
export function StopDialog({ title, body, messageFor, stop, onClose }: { title: string; body: string; messageFor?: string; stop: (message: string) => Promise<unknown>; onClose: () => void }) {
  const [message, setMessage] = useState('')
  return (
    <AskFirst title={title} confirm="Stop this play" doing="Stopping…" act={() => stop(message.trim())} onDone={onClose} onClose={onClose}>
      <p className={askedText}>{body}</p>
      {messageFor && <AskedLine label={`Message for ${messageFor} (optional)`} value={message} onChange={setMessage} />}
    </AskFirst>
  )
}
