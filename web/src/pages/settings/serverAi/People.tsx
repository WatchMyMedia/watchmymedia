import { useState } from 'react'
import { Card, Pill, SaveNote, Switch, fieldInput } from '../../../components/settings/Frame'
import { useInstantSave } from '../../../components/settings/hooks'
import type { Access, AILimit, AIPerson } from '../../../api/ai'
import { ACCESS_CHOICES, LIMIT_CHOICES, limitChoiceWords, personRow, SHARE_CHOICES } from '../../../lib/ai/settings'

/** A change that is a draft returns nothing; one that saves at once returns its request, and its row says how it went. */
function useRowSave() {
  const save = useInstantSave()
  return {
    state: save.state,
    busy: save.state.status === 'saving',
    run: (result: unknown, saved: string) => {
      if (result instanceof Promise) void save.run(() => result, saved)
    },
  }
}

/**
 * Who can use them: whether people may add their own keys, then each
 * person's access, with what an admin may see of them. On the hub each
 * change saves at once; in Turn on it is a draft until Review.
 */
export function PeopleRows({ people, me, ownKeysAllowed, access, onOwnKeys, onAccess, setting }: {
  people: readonly AIPerson[]
  me?: number
  ownKeysAllowed: boolean
  access?: Record<number, Access>
  onOwnKeys: (on: boolean) => unknown
  onAccess: (id: number, access: Access) => unknown
  setting?: string
}) {
  const own = useRowSave()
  return (
    <Card>
      <div data-setting={setting} className="flex flex-wrap items-start gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-56">
          <h4 className="font-medium">People can add their own keys</h4>
          <p className="mt-0.5 text-sm text-neutral-400">A person’s key is used only for their own questions, and nobody else can see it, you included. Turning this off stops their keys being used; each stays stored until its owner removes it.</p>
          <SaveNote state={own.state} />
        </div>
        <Switch checked={ownKeysAllowed} disabled={own.busy} label="People can add their own keys" onChange={(v) => own.run(onOwnKeys(v), v ? 'People can add their own keys.' : 'Own keys are off. None was removed.')} />
      </div>
      {people.map((p) => (
        <PersonRow key={p.id} person={p} me={me} value={access?.[p.id] ?? p.access} onChange={(a) => onAccess(p.id, a)} />
      ))}
    </Card>
  )
}

function PersonRow({ person, me, value, onChange }: { person: AIPerson; me?: number; value: Access; onChange: (a: Access) => unknown }) {
  const save = useRowSave()
  const [want, setWant] = useState<Access | null>(null)
  const w = personRow(person, me)
  const shown = want ?? value
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
      <div className="min-w-0 flex-1 basis-48">
        <div className="flex flex-wrap items-center gap-2">
          <h4 className="font-medium">{w.name}</h4>
          {w.pills.map((pill) => (
            <Pill key={pill.label} tone={pill.tone}>{pill.label}</Pill>
          ))}
        </div>
        {w.detail && <p className="mt-0.5 text-sm text-neutral-400">{w.detail}</p>}
        <SaveNote state={save.state} />
      </div>
      <select
        aria-label={`AI features for ${person.name}`}
        value={shown}
        disabled={save.busy}
        onChange={(e) => {
          const a = e.target.value as Access
          setWant(a)
          const result = onChange(a)
          if (result instanceof Promise) save.run(result.finally(() => setWant(null)), `${person.name}: ${ACCESS_CHOICES.find((c) => c.value === a)?.label ?? a}.`)
          else setWant(null)
        }}
        className={`${fieldInput} w-auto min-w-[13rem]`}
      >
        {ACCESS_CHOICES.map((c) => (
          <option key={c.value} value={c.value}>{c.label}</option>
        ))}
      </select>
    </div>
  )
}

/** The monthly limit and each person's share of it. */
export function LimitChoices({ limit, priced, onChange, setting }: { limit: { monthlyTokens: number; sharePercent: number }; priced: Pick<AILimit, 'monthlyTokens' | 'monthlyCostUsd'>; onChange: (l: { monthlyTokens: number; sharePercent: number }) => unknown; setting?: string }) {
  const save = useRowSave()
  const choices: number[] = LIMIT_CHOICES.includes(limit.monthlyTokens as (typeof LIMIT_CHOICES)[number]) ? [...LIMIT_CHOICES] : [...LIMIT_CHOICES, limit.monthlyTokens].sort((a, b) => (a || Infinity) - (b || Infinity))
  const shares: number[] = SHARE_CHOICES.includes(limit.sharePercent as (typeof SHARE_CHOICES)[number]) ? [...SHARE_CHOICES] : [...SHARE_CHOICES, limit.sharePercent].sort((a, b) => a - b)
  return (
    <Card>
      <div data-setting={setting} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-48">
          <h4 className="font-medium">Monthly limit</h4>
          <p className="mt-0.5 text-sm text-neutral-400">At the limit, features on the server’s key pause until the month turns.</p>
          <SaveNote state={save.state} />
        </div>
        <select aria-label="Monthly limit" value={limit.monthlyTokens} disabled={save.busy} onChange={(e) => save.run(onChange({ ...limit, monthlyTokens: Number(e.target.value) }), 'Limit saved.')} className={`${fieldInput} w-auto min-w-[15rem]`}>
          {choices.map((c) => (
            <option key={c} value={c}>{limitChoiceWords(c, priced)}</option>
          ))}
        </select>
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-48">
          <h4 className="font-medium">Each person’s share</h4>
          <p className="mt-0.5 text-sm text-neutral-400">The most one person can use of it in a month.</p>
        </div>
        <select aria-label="Each person’s share" value={limit.sharePercent} disabled={save.busy} onChange={(e) => save.run(onChange({ ...limit, sharePercent: Number(e.target.value) }), 'Share saved.')} className={`${fieldInput} w-auto min-w-[8rem]`}>
          {shares.map((c) => (
            <option key={c} value={c}>{c}%</option>
          ))}
        </select>
      </div>
    </Card>
  )
}

