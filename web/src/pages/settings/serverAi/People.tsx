import { Card, Pill, SaveNote, Switch, fieldInput } from '../../../components/settings/Frame'
import { useInstantSave, useInstantSaves } from '../../../components/settings/hooks'
import type { Access, AILimit, AIPerson } from '../../../api/ai'
import { ACCESS_CHOICES, LIMIT_CHOICES, limitChoiceWords, limitSaved, personRow, SHARE_CHOICES } from '../../../lib/ai/settings'

/** A change that is a draft returns nothing; one that saves at once returns its request, and its row says how it went. */
function follow(request: unknown, run: (save: () => Promise<unknown>) => unknown) {
  if (request instanceof Promise) void run(() => request)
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
  const own = useInstantSave<boolean>()
  return (
    <Card>
      <div data-setting={setting} className="flex flex-wrap items-start gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-56">
          <h4 className="font-medium">People can add their own keys</h4>
          <p className="mt-0.5 text-sm text-neutral-400">A person’s key is used only for their own questions, and nobody else can see it, you included. Turning this off stops their keys being used; each stays stored until its owner removes it.</p>
          <SaveNote state={own.state} />
        </div>
        <Switch checked={own.shown(ownKeysAllowed)} disabled={own.state.status === 'saving'} label="People can add their own keys"
          onChange={(v) => follow(onOwnKeys(v), (save) => own.run(save, v ? 'People can add their own keys.' : 'Own keys are off. None was removed.', { value: v }))} />
      </div>
      {people.map((p) => (
        <PersonRow key={p.id} person={p} me={me} value={access?.[p.id] ?? p.access} onChange={(a) => onAccess(p.id, a)} />
      ))}
    </Card>
  )
}

function PersonRow({ person, me, value, onChange }: { person: AIPerson; me?: number; value: Access; onChange: (a: Access) => unknown }) {
  const saving = useInstantSave<Access>()
  const w = personRow(person, me)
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
        <SaveNote state={saving.state} />
      </div>
      <select
        aria-label={`AI features for ${person.name}`}
        value={saving.shown(value)}
        disabled={saving.state.status === 'saving'}
        onChange={(e) => {
          const a = e.target.value as Access
          follow(onChange(a), (save) => saving.run(save, `${person.name}: ${ACCESS_CHOICES.find((c) => c.value === a)?.label ?? a}.`, { value: a }))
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
  const saves = useInstantSaves<number>()
  // Each sends the whole limit, the other's value with it, so both wait while either saves.
  const busy = Object.values(saves.rows).some((r) => r?.status === 'saving')
  const change = (key: 'monthlyTokens' | 'sharePercent', value: number, saved: string) =>
    follow(onChange({ ...limit, [key]: value }), (save) => saves.run(key, save, saved, { value }))
  const choices: number[] = LIMIT_CHOICES.includes(limit.monthlyTokens as (typeof LIMIT_CHOICES)[number]) ? [...LIMIT_CHOICES] : [...LIMIT_CHOICES, limit.monthlyTokens].sort((a, b) => (a || Infinity) - (b || Infinity))
  const shares: number[] = SHARE_CHOICES.includes(limit.sharePercent as (typeof SHARE_CHOICES)[number]) ? [...SHARE_CHOICES] : [...SHARE_CHOICES, limit.sharePercent].sort((a, b) => a - b)
  return (
    <Card>
      <div data-setting={setting} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-48">
          <h4 className="font-medium">Monthly limit</h4>
          <p className="mt-0.5 text-sm text-neutral-400">At the limit, features on the server’s key pause until the month turns.</p>
          <SaveNote state={saves.rows.monthlyTokens} />
        </div>
        <select aria-label="Monthly limit" value={saves.shown('monthlyTokens', limit.monthlyTokens)} disabled={busy} onChange={(e) => change('monthlyTokens', Number(e.target.value), limitSaved(Number(e.target.value)))} className={`${fieldInput} w-auto min-w-[15rem]`}>
          {choices.map((c) => (
            <option key={c} value={c}>{limitChoiceWords(c, priced)}</option>
          ))}
        </select>
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
        <div className="min-w-0 flex-1 basis-48">
          <h4 className="font-medium">Each person’s share</h4>
          <p className="mt-0.5 text-sm text-neutral-400">The most one person can use of it in a month.</p>
          <SaveNote state={saves.rows.sharePercent} />
        </div>
        <select aria-label="Each person’s share" value={saves.shown('sharePercent', limit.sharePercent)} disabled={busy} onChange={(e) => change('sharePercent', Number(e.target.value), `Each person can use up to ${e.target.value}% of it.`)} className={`${fieldInput} w-auto min-w-[8rem]`}>
          {shares.map((c) => (
            <option key={c} value={c}>{c}%</option>
          ))}
        </select>
      </div>
    </Card>
  )
}

