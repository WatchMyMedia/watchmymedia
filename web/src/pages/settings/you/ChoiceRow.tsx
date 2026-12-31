import { useId } from 'react'
import { SaveNote } from '../../../components/settings/Frame'
import type { SaveState } from '../../../components/settings/hooks'
import { selectInput } from './hooks'

/** A choice from a list that saves at once, with its result in the row in place of its hint. */
export function ChoiceRow<V extends string>({ setting, label, hint, value, options, onChange, state }: {
  /** Its anchor for Search settings. */
  setting: string
  label: string
  hint: string
  value: V
  options: { value: V; label: string }[]
  onChange: (value: V) => void
  state?: SaveState
}) {
  const id = useId()
  return (
    <div data-setting={setting} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
      <div className="min-w-0 flex-1 basis-56">
        <label htmlFor={id} className="font-medium">{label}</label>
        <div id={`${id}-note`} className="mt-0.5 text-sm text-neutral-400"><SaveNote state={state} idle={hint} /></div>
      </div>
      <select id={id} aria-describedby={`${id}-note`} value={value} disabled={state?.status === 'saving'} onChange={(e) => onChange(e.target.value as V)} className={selectInput}>
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
    </div>
  )
}
