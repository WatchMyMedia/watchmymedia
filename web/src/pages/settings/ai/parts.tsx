import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Dialog } from '../../../components/Dialog'
import { Button, Card, Choice, Message, Pill, SaveNote, Switch } from '../../../components/settings/Frame'
import { errorText, useInstantSave } from '../../../components/settings/hooks'
import { myAIKeyModelsQuery, serverAIKeyModelsQuery, type AIKey, type AIModel } from '../../../api/ai'
import { keyBadge, keyLine, keyTitle, type UseTableRow } from '../../../lib/ai/settings'

/** A key's card: the provider's initial, provider and model, its line, and what can be done with it. */
export function KeyCard({ title, line, badge, actions, warn }: { title: ReactNode; line: ReactNode; badge: string; actions?: ReactNode; warn?: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4">
      <span aria-hidden="true" className={`grid size-10 shrink-0 place-items-center rounded-lg text-base font-bold ${warn ? 'bg-orange-950/60 text-warn' : 'bg-surface-2 text-neutral-100'}`}>{badge}</span>
      <div className="min-w-0 flex-1 basis-48">
        <h4 className="font-medium">{title}</h4>
        <p className={`mt-0.5 text-sm ${warn ? 'text-warn' : 'text-neutral-400'}`}>{line}</p>
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

/** A saved key as its card. */
export function SavedKeyCard({ k, now, actions }: { k: AIKey; now: Date; actions?: ReactNode }) {
  return <KeyCard badge={keyBadge(k)} title={keyTitle(k)} line={keyLine(k, now)} warn={k.state === 'refused'} actions={actions} />
}

/** What a model can do, in words beside it. */
function canDo(m: Pick<AIModel, 'pictures' | 'forms'>) {
  return [m.pictures ? 'Reads pictures' : 'Doesn’t read pictures', m.forms ? 'Fills in forms' : 'Doesn’t fill in forms'].join(' · ')
}

/** The models a key can use, as radios: the suggested one marked, each with its line and what it can do. */
export function ModelChoices({ name, models, value, onChange }: { name: string; models: readonly AIModel[]; value: string; onChange: (id: string) => void }) {
  return (
    <div role="radiogroup" aria-label="Model" className="space-y-2">
      {models.map((m) => (
        <Choice
          key={m.id}
          name={name}
          value={m.id}
          checked={value === m.id}
          onChange={() => onChange(m.id)}
          title={
            <span className="inline-flex flex-wrap items-center gap-2">
              {m.name}
              {m.suggested && <Pill tone="now">Suggested</Pill>}
            </span>
          }
        >
          {m.note && <span className="block">{m.note}</span>}
          <span className="block text-[12.5px] text-neutral-500">{canDo(m)}</span>
        </Choice>
      ))}
    </div>
  )
}

/** Change model: the models the saved key can use, and Save. The key stays. */
export function ChangeModelDialog({ whose, current, onSave, onClose }: { whose: 'own' | 'server'; current: string; onSave: (model: string) => Promise<unknown>; onClose: () => void }) {
  const models = useQuery(whose === 'own' ? myAIKeyModelsQuery : serverAIKeyModelsQuery)
  const [pick, setPick] = useState(current)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string>()
  const save = async () => {
    setSaving(true)
    setError(undefined)
    try {
      await onSave(pick)
      onClose()
    } catch (e) {
      setError(errorText(e))
      setSaving(false)
    }
  }
  return (
    <Dialog title="Change model" subtitle="One model answers everything on this key. Changing it keeps the key." onClose={() => !saving && onClose()}>
      <div className="space-y-4 px-6 pb-6 pt-3">
        {models.isPending && <p className="text-sm text-neutral-400">Asking the provider which models the key can use…</p>}
        {models.isError && (
          <Message tone="err" title="Couldn’t list the models" actions={<Button small onClick={() => void models.refetch()}>Try again</Button>}>
            The provider didn’t answer. The model in use hasn’t changed.
          </Message>
        )}
        {models.data && <ModelChoices name="change-model" models={models.data.models} value={pick} onChange={setPick} />}
        {error && <Message tone="err" focus>{error}</Message>}
        <div className="flex flex-wrap justify-end gap-3 border-t border-line pt-4">
          <Button onClick={onClose} disabled={saving}>Cancel</Button>
          <Button variant="primary" busy={saving} busyLabel="Saving…" disabled={!models.data || pick === current} onClick={() => void save()}>Use this model</Button>
        </div>
      </div>
    </Dialog>
  )
}

/** A switch that saves at once, with its words and what it sends under it. */
export function SwitchRow({ title, pill, where, sends, note, checked, label, onSave, setting }: { title: ReactNode; pill?: ReactNode; where?: ReactNode; sends?: ReactNode; note?: ReactNode; checked: boolean; label: string; onSave: (on: boolean) => Promise<unknown>; setting?: string }) {
  const save = useInstantSave()
  const [want, setWant] = useState<boolean | null>(null)
  const on = want ?? checked
  return (
    <div data-setting={setting} className="flex flex-wrap items-start gap-x-4 gap-y-2 px-5 py-3.5">
      <div className="min-w-0 flex-1 basis-56">
        <div className="flex flex-wrap items-center gap-2">
          <h4 className="font-medium">{title}</h4>
          {pill}
        </div>
        {where && <p className="mt-0.5 text-sm text-neutral-300">{where}</p>}
        {sends && <p className="mt-1 text-[13px] text-neutral-400">{sends}</p>}
        {note && <p className="mt-1 text-[13px] text-neutral-400">{note}</p>}
        <SaveNote state={save.state} />
      </div>
      <Switch
        checked={on}
        disabled={save.state.status === 'saving'}
        label={label}
        onChange={(value) => {
          setWant(value)
          void save.run(() => onSave(value), value ? 'On.' : 'Off.').then(() => setWant(null))
        }}
      />
    </div>
  )
}

/** A month's use: a row each, the month so far at the foot. */
export function UseTable({ head, rows, total }: { head: string[]; rows: UseTableRow[]; total: UseTableRow }) {
  const share = head.length > 4
  const cells = (r: UseTableRow) => [r.times, r.tokens, r.about, ...(share ? [r.share ?? ''] : [])]
  return (
    <Card className="relative overflow-x-auto">
      <table className="tbl min-w-[460px] text-[13.5px]">
        <thead>
          <tr>
            {head.map((h, i) => (
              <th key={h} scope="col" className={i ? 'text-right' : ''}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.label}>
              <th scope="row" className="font-normal">{r.label}</th>
              {cells(r).map((c, i) => (
                <td key={i} className="text-right tabular-nums">{c}</td>
              ))}
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr>
            <th scope="row" className="border-b-0">{total.label}</th>
            {cells(total).map((c, i) => (
              <td key={i} className="border-b-0 text-right font-semibold tabular-nums">{c}</td>
            ))}
          </tr>
        </tfoot>
      </table>
    </Card>
  )
}

/** A list of short lines, as the boards' "Who can see your key". */
export function Lines({ items }: { items: ReactNode[] }) {
  return (
    <Card padded>
      <ul className="list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-600">
        {items.map((item, i) => (
          <li key={i}>{item}</li>
        ))}
      </ul>
    </Card>
  )
}
