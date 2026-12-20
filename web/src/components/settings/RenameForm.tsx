import { useId, useState, type ReactNode } from 'react'
import { Button, fieldInput, Message } from './Frame'

/**
 * A name changed in place, in the row that shows it: Save, Cancel or Escape.
 * An empty name, or the same one, changes nothing. The caller sends it.
 */
export function RenameForm({ label, initial, hint, busy, error, onSave, onCancel }: {
  label: ReactNode
  initial: string
  hint: ReactNode
  busy?: boolean
  /** Why the last try was refused; the name is as it was. */
  error?: ReactNode
  onSave: (name: string) => void
  onCancel: () => void
}) {
  const id = useId()
  const [name, setName] = useState(initial)
  const save = () => {
    const n = name.trim()
    if (!n || n === initial) onCancel()
    else onSave(n)
  }
  return (
    <form className="px-5 py-3.5" onSubmit={(e) => { e.preventDefault(); save() }} onKeyDown={(e) => { if (e.key === 'Escape' && !busy) { e.preventDefault(); onCancel() } }}>
      <label htmlFor={id} className="block font-medium">{label}</label>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <input id={id} value={name} onChange={(e) => setName(e.target.value)} maxLength={64} autoFocus autoComplete="off" spellCheck={false} disabled={busy}
          aria-describedby={`${id}-hint`} className={`${fieldInput} min-w-0 flex-1 basis-56`} />
        <span className="flex gap-2">
          <Button small onClick={onCancel} disabled={busy}>Cancel</Button>
          <Button small type="submit" variant="primary" busy={busy}>Save</Button>
        </span>
      </div>
      <p id={`${id}-hint`} className="mt-1.5 text-sm text-neutral-400">{hint}</p>
      {error && <Message tone="err" title="Couldn’t rename it" className="mt-3" focus>{error}</Message>}
    </form>
  )
}
