import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery } from '../api/settings'
import { useSetSortTitle, type SortTitleKind } from '../api/sortTitles'
import { listedUnder, ruleSortTitle, sortTitleHelp, sortTitleProblem, sortTitleSaved } from '../lib/sortTitle'
import { showToast } from '../lib/toast'
import { errorText } from './settings/hooks'
import { Dialog } from './Dialog'

const b1 = 'inline-flex min-h-11 items-center justify-center rounded-md btn-primary px-5 text-sm font-semibold disabled:opacity-50 max-sm:flex-1'
const b2 = 'inline-flex min-h-11 items-center justify-center rounded-md border border-line-2 bg-surface px-4 text-sm font-medium hover:bg-surface-2 max-sm:flex-1'
const field =
  'mt-1.5 block min-h-11 w-full rounded-md border border-line-2 bg-ground px-3 text-[15px] focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent aria-invalid:border-red-400 aria-invalid:focus:border-red-400 aria-invalid:focus:ring-red-400'

/**
 * Sort title…, from a movie's or show's ⋯ menu (admins): what it is listed
 * as when titles sort by name, for everyone, used as typed. The field is
 * empty until one is set, with how the title sorts now as its placeholder,
 * and the letter under it follows what is typed.
 */
export function SortTitleDialog({ kind, id, title, year, sortTitle, onClose }: {
  kind: SortTitleKind
  id: number
  title: string
  year?: number
  /** The sort title set now, if any. */
  sortTitle?: string
  onClose: () => void
}) {
  const ids = useId()
  const saved = sortTitle ?? ''
  const [value, setValue] = useState(saved)
  // Use the title goes once pressed, so the field takes the focus.
  const input = useRef<HTMLInputElement>(null)
  const settings = useQuery(settingsQuery)
  const skip = settings.data?.sortSkipArticles !== false
  const save = useSetSortTitle()
  const problem = sortTitleProblem(value)
  const where = listedUnder(title, value, skip)
  const changed = value.trim() !== saved
  const error = problem ?? (save.isError ? errorText(save.error, 'Couldn’t save the sort title. Try again.') : null)
  const submit = () => {
    if (problem || !changed || save.isPending) return
    save.mutate({ kind, id, sortTitle: value.trim() }, {
      onSuccess: () => {
        showToast({ text: sortTitleSaved(title, value) })
        onClose()
      },
    })
  }
  return (
    <Dialog title="Sort title" subtitle={year ? `${title} (${year})` : title} onClose={onClose} width="max-w-lg">
      <form className="px-6 pb-6 pt-4" onSubmit={(e) => { e.preventDefault(); submit() }}>
        <label htmlFor={`${ids}-field`} className="block text-sm font-medium text-neutral-200">Sort as</label>
        <input
          id={`${ids}-field`}
          ref={input}
          autoFocus
          value={value}
          placeholder={ruleSortTitle(title, skip)}
          autoComplete="off"
          spellCheck={false}
          aria-invalid={!!problem}
          aria-describedby={`${ids}-where ${error ? `${ids}-err ` : ''}${ids}-help`}
          onChange={(e) => { setValue(e.target.value); save.reset() }}
          className={field}
        />
        <p id={`${ids}-where`} className="mt-2.5 flex flex-wrap items-center gap-2 text-sm text-neutral-300">
          <span>Listed under</span>
          <span className="inline-grid h-6 min-w-6 place-items-center rounded bg-surface-2 px-1 text-[13px] font-bold text-neutral-100">{where.letter}</span>
          {where.why && <span className="text-neutral-400">{where.why}</span>}
        </p>
        {error && <p id={`${ids}-err`} role="alert" className="mt-2 text-sm leading-snug text-red-300">{error}</p>}
        <p id={`${ids}-help`} className="mt-3 text-sm leading-relaxed text-neutral-400">{sortTitleHelp(skip)}</p>
        {saved && value.trim() && (
          <button type="button" onClick={() => { setValue(''); save.reset(); input.current?.focus() }} className="mt-1 inline-flex min-h-11 items-center text-sm text-neutral-300 underline underline-offset-4 hover:text-neutral-100">
            Use the title
          </button>
        )}
        <div className="mt-5 flex flex-wrap justify-end gap-3 border-t border-line pt-4">
          <button type="button" onClick={onClose} className={b2}>Cancel</button>
          <button type="submit" disabled={!!problem || !changed || save.isPending} className={b1}>{save.isPending ? 'Saving…' : 'Save'}</button>
        </div>
      </form>
    </Dialog>
  )
}
