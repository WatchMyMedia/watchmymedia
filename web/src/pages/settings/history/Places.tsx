import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { placesSettingQuery, useFetchPlaces, WHILE_FETCHING_MS } from '../../../api/places'
import { useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { useTakesFocus } from '../../../components/activity/focus'
import { Dialog } from '../../../components/Dialog'
import { DoneTick, OpensElsewhere } from '../../../components/Icon'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, Field, ItemRow, Message, Pill, SaveNote, Section, Switch, fieldInput } from '../../../components/settings/Frame'
import { errorText, useInstantSave } from '../../../components/settings/hooks'
import { useNow } from '../../../components/useNow'
import { databasesWords, isAccountId, MAXMIND_ADDS, MAXMIND_SIGN_UP, MAXMIND_TERMS, maxMindRefusal, maxMindSaved, PLACES_DETAIL, removeMaxMindWords, turnOffWords, UNAVAILABLE, WHAT_IS_FETCHED, type PlacesSetting } from '../../../lib/addressWords'

/** How long to watch for what a check for newer databases found, when the server hasn't said. */
const CHECK_MS = 60_000

/**
 * Where addresses are: the switch, which fetches the databases and deletes
 * them; the ones in place; and MaxMind's in place of DB-IP's, for an admin with
 * an account there. Nothing on a server that has no lookup.
 */
export function PlacesSection() {
  // What the server said when it was asked for newer databases, until it says something else.
  const [asked, setAsked] = useState<PlacesSetting>()
  const setting = useQuery({
    ...placesSettingQuery,
    refetchInterval: (q) => {
      const p = q.state.data?.places
      return p?.state === 'fetching' || (asked && unmoved(asked, p)) ? WHILE_FETCHING_MS : false
    },
  })
  const p = setting.data
  const checking = !!asked && unmoved(asked, p)
  useEffect(() => {
    if (!checking) return
    const over = window.setTimeout(() => setAsked(undefined), CHECK_MS)
    return () => window.clearTimeout(over)
  }, [checking])
  if (!p) return null
  return (
    <Section title="Where addresses are" setting="places">
      <Card>
        <LookupRow p={p} />
        {/* A server that has since been told never to reach the internet keeps, and can forget, what it has. */}
        {p.enabled && (p.available || p.state === 'ready') && <DatabasesRow p={p} checking={checking} onAsked={setAsked} />}
        {(p.available || p.maxmindKeySet) && <MaxMindRow p={p} />}
      </Card>
    </Section>
  )
}

const unmoved = (asked: PlacesSetting, now: PlacesSetting | undefined) => asked.checkedAt === now?.checkedAt && asked.error === now?.error && asked.databaseDate === now?.databaseDate

/** The switch: on fetches the databases at once, and off asks first, as it deletes them. */
function LookupRow({ p }: { p: PlacesSetting }) {
  const update = useUpdateSettings()
  const note = useInstantSave()
  const [stopping, setStopping] = useState(false)
  const turn = (placesEnabled: boolean) => note.run(() => update.mutateAsync({ placesEnabled }), placesEnabled ? undefined : 'The databases are deleted.')
  return (
    <ItemRow
      title="Say roughly where addresses are"
      detail={PLACES_DETAIL}
      control={<Switch label="Say roughly where addresses are" checked={p.enabled} disabled={(!p.available && !p.enabled) || note.state.status === 'saving'} onChange={(on) => { note.reset(); if (on) void turn(true); else setStopping(true) }} />}
    >
      {p.available
        ? <p className="mt-1.5 text-sm text-neutral-400">{WHAT_IS_FETCHED[p.source]} Turning this off deletes them.</p>
        : <p className="mt-1.5 text-[13px] text-warn">{UNAVAILABLE}</p>}
      {note.state.status !== 'idle' && !stopping && <p className="mt-2"><SaveNote state={note.state} /></p>}
      {stopping && (
        <ConfirmDialog
          title="Stop saying where addresses are?"
          {...turnOffWords(p)}
          confirmLabel="Turn off"
          busy={note.state.status === 'saving'}
          error={note.state.status === 'failed' ? note.state.message : undefined}
          onClose={() => { setStopping(false); note.reset() }}
          onConfirm={() => void turn(false).then((done) => { if (done) setStopping(false) })}
        />
      )}
    </ItemRow>
  )
}

/** The databases in place, or how fetching them goes, and Fetch again. */
function DatabasesRow({ p, checking, onAsked }: { p: PlacesSetting; checking: boolean; onAsked: (as: PlacesSetting) => void }) {
  const now = useNow()
  const fetch = useFetchPlaces()
  const { line, checked, trouble } = databasesWords(p, now)
  const busy = fetch.isPending || checking || p.state === 'fetching'
  return (
    <ItemRow
      title="Databases"
      detail={<><span role="status">{line}</span>{checked && ` · ${checked}`}</>}
      control={p.available && (
        <Button small busy={busy} busyLabel={p.state === 'ready' ? 'Asking for newer ones…' : 'Fetching…'} onClick={() => fetch.mutate(undefined, { onSuccess: () => onAsked(p) })}>
          {p.state === 'failed' ? 'Try again' : 'Fetch again'}
        </Button>
      )}
    >
      {trouble && <p role="status" className="mt-1 text-sm text-warn">{trouble}</p>}
      {fetch.isError && <p role="alert" className="mt-1 text-sm text-red-300">{errorText(fetch.error)}</p>}
    </ItemRow>
  )
}

/** MaxMind's databases in place of DB-IP's: closed until asked for, as it takes an account there. */
function MaxMindRow({ p }: { p: PlacesSetting }) {
  const update = useUpdateSettings()
  const [open, setOpen] = useState<'form' | 'remove'>()
  const [done, setDone] = useState('')
  // The button that opened the form or the question goes with what it did.
  const said = useTakesFocus<HTMLParagraphElement>(!!done)
  const ask = (what: 'form' | 'remove') => {
    update.reset()
    setDone('')
    setOpen(what)
  }
  const finish = (words: string) => {
    setOpen(undefined)
    setDone(words)
  }
  return (
    <ItemRow
      setting="places-maxmind"
      title="Use MaxMind’s database"
      pill={p.maxmindKeySet && <Pill tone="ok">Key saved</Pill>}
      detail={p.maxmindKeySet ? <>Account ID {p.maxmindAccountId}, with its license key kept on this server. The key isn’t shown again.</> : MAXMIND_ADDS}
      control={p.maxmindKeySet ? (
        <>
          {p.available && <Button small onClick={() => ask('form')}>Replace key</Button>}
          <Button small variant="danger" onClick={() => ask('remove')}>Remove…</Button>
        </>
      ) : (
        <Button small onClick={() => ask('form')}>Set up…</Button>
      )}
    >
      {done && <p ref={said} role="status" tabIndex={-1} className="settings-fade mt-1 text-sm text-emerald-300 outline-none"><DoneTick />{done}</p>}
      {open === 'form' && <MaxMindDialog accountId={p.maxmindAccountId} onClose={() => setOpen(undefined)} onSaved={() => finish(maxMindSaved(p.enabled))} />}
      {open === 'remove' && (
        <ConfirmDialog
          title="Go back to DB-IP’s databases?"
          {...removeMaxMindWords(p.enabled)}
          confirmLabel="Remove"
          busy={update.isPending}
          error={update.isError && visibleConfirmationError(update.error) ? errorText(update.error) : undefined}
          onClose={() => setOpen(undefined)}
          onConfirm={() => update.mutate({ placesMaxMind: { accountId: '', licenseKey: '' } }, { onSuccess: () => finish('Removed. The server uses DB-IP’s databases.') })}
        />
      )}
    </ItemRow>
  )
}

/** The MaxMind account: its number and a license key, checked with MaxMind before they are kept. */
function MaxMindDialog({ accountId, onClose, onSaved }: { accountId?: string; onClose: () => void; onSaved: () => void }) {
  const update = useUpdateSettings()
  const [account, setAccount] = useState(accountId ?? '')
  const [key, setKey] = useState('')
  const placesMaxMind = { accountId: account.trim(), licenseKey: key.trim() }
  const number = !placesMaxMind.accountId || isAccountId(placesMaxMind.accountId)
  const whole = isAccountId(placesMaxMind.accountId) && !!placesMaxMind.licenseKey
  const refused = update.isError && visibleConfirmationError(update.error) ? maxMindRefusal(update.error, errorText) : ''
  return (
    <Dialog title={accountId ? 'Replace the MaxMind key' : 'Use MaxMind’s database'} onClose={() => { if (!update.isPending) onClose() }} width="max-w-lg">
      <form className="px-6 pt-2 pb-6" onSubmit={(e) => { e.preventDefault(); if (whole) update.mutate({ placesMaxMind }, { onSuccess: onSaved }) }}>
        <p className="text-sm text-neutral-300">The server fetches MaxMind’s databases with your key and uses them in place of <span className="whitespace-nowrap">DB-IP’s</span>.</p>
        <ol className="mt-3 list-decimal space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500 [&_a]:underline">
          {!accountId && (
            <li>
              Make a free account: <a href={MAXMIND_SIGN_UP} target="_blank" rel="noreferrer">sign up for GeoLite at MaxMind<OpensElsewhere /></a>. Using it means agreeing to <a href={MAXMIND_TERMS} target="_blank" rel="noreferrer">its GeoLite terms<OpensElsewhere /></a>.
            </li>
          )}
          <li>In your MaxMind account, open <b className="font-semibold">Manage License Keys</b> and choose <b className="font-semibold">Generate new license key</b>.</li>
          <li>Paste the key and the Account ID here.</li>
        </ol>
        <div className="mt-5">
          <Field label="Account ID" error={number ? undefined : 'MaxMind’s Account ID is a number.'}>
            {(f) => <input {...f} value={account} inputMode="numeric" maxLength={20} autoComplete="off" spellCheck={false} onChange={(e) => { setAccount(e.target.value); update.reset() }} className={`${fieldInput} font-mono`} />}
          </Field>
          <Field label="License key" hint="The server checks it with MaxMind before keeping it, and doesn’t show it again.">
            {(f) => <input {...f} value={key} maxLength={200} autoComplete="off" spellCheck={false} onChange={(e) => { setKey(e.target.value); update.reset() }} className={`${fieldInput} font-mono`} />}
          </Field>
        </div>
        {refused && <Message tone="err" focus className="mt-4" title="The key wasn’t saved">{refused}</Message>}
        <div className="mt-5 flex flex-wrap justify-end gap-3 border-t border-line pt-4">
          <Button onClick={onClose} disabled={update.isPending} className="flex-1 sm:flex-none">Cancel</Button>
          <Button type="submit" variant="primary" busy={update.isPending} busyLabel="Checking with MaxMind…" disabled={!whole} className="flex-1 sm:flex-none">Save</Button>
        </div>
      </form>
    </Dialog>
  )
}
