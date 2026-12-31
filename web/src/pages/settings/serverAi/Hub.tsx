import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { serverQuery } from '../../../api/queries'
import { visibleConfirmationError, withConfirm } from '../../../api/withConfirm'
import { useAuth } from '../../../authContext'
import { Dialog } from '../../../components/Dialog'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, HubPage, ItemRow, LoadingRows, Message, NextStep, Section, SectionLabel } from '../../../components/settings/Frame'
import { errorText, useAway, useGo } from '../../../components/settings/hooks'
import { useNow } from '../../../components/useNow'
import {
  invalidateAI, recheckServerAIKey, removeServerAIKey, saveServerAIKey, serverAIQuery, setServerAIKeyModel, setUserAI, turnOffAI, updateServerAI, type ServerAI,
} from '../../../api/ai'
import {
  EMPTY_SERVER_KEY, limitBanner, limitUseWords, refusedBanner, serverKeyBody, serverKeyReady, type ServerKeyDraft, sendsLine, SERVER_USE_NOTE, serverAIState, serverLede, serverPill, serverSwitchOrder, serverSwitchWords, serverUseRows, turnOffDialog, whoUsesWhat,
} from '../../../lib/ai/settings'
import { monthWords, nameList, providerName } from '../../../lib/ai/words'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { ChangeModelDialog, KeyCard, Lines, SavedKeyCard, SwitchRow, UseTable } from '../ai/parts'
import { ServerKeyForm } from './KeyForm'
import { LimitChoices, PeopleRows } from './People'

const turnOnHref = settingsHref('server-ai', 'turn-on')

/**
 * Settings › Server › AI: the master switch for AI features. Off, it offers
 * Turn on and says what that adds and what stays true. On, it holds the
 * server's key, each feature's switch with what it sends, who can use them,
 * the limit and this month's use, then Turn off and Remove key.
 */
export function ServerAiHub() {
  const query = useQuery(serverAIQuery)
  const crumbs = settingsCrumbs('server-ai')
  if (query.isPending)
    return (
      <HubPage crumbs={crumbs} title="AI" lede="Checking AI on this server…">
        <LoadingRows rows={3} />
      </HubPage>
    )
  if (query.isError)
    return (
      <HubPage crumbs={crumbs} title="AI">
        <Message tone="err" title="Couldn’t check AI on this server" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          {errorText(query.error, 'Nothing was changed. Check your connection, then try again.')}
        </Message>
      </HubPage>
    )
  return query.data.on ? <On s={query.data} /> : <Off />
}

function Off() {
  const go = useGo()
  const { away } = useAway()
  const state = 'off' as const
  return (
    <HubPage crumbs={settingsCrumbs('server-ai')} title="AI" pill={serverPill(state)} lede={serverLede(state, [], undefined)}>
      <div data-setting="server-ai-on">
        <NextStep title="Turn on AI features" action={<Button variant="primary" guarded={away} onClick={() => go(turnOnHref)}>Turn on AI features</Button>}>
          About five minutes. You read what each feature sends, add a key or leave people to bring their own, and choose who can use them.
          {away && <span className="mt-1 block text-amber-300">Asks for your password at the last step, because you’re away from home.</span>}
        </NextStep>
      </div>
      <Section title="What it adds">
        <div className="grid gap-4 md:grid-cols-2">
          <Card padded>
            <h4 className="font-medium">For admins</h4>
            <p className="mt-1 text-sm text-neutral-400">Unmatched files matched for you to approve, and a play that stuttered explained from its own log.</p>
          </Card>
          <Card padded>
            <h4 className="font-medium">For everyone you choose</h4>
            <p className="mt-1 text-sm text-neutral-400">Search in plain words, a recap of a show up to where they are, questions about the scene they are watching, and a row of picks for tonight.</p>
          </Card>
        </div>
      </Section>
      <section>
        <SectionLabel>What stays true with it on</SectionLabel>
        <div className="mt-2">
          <Lines
            items={[
              'Nothing is sent until someone asks. No feature runs across your library by itself.',
              'The server makes every call. No app holds a key, and a key is never shown again once saved.',
              'A model never changes your library. It proposes a match; the server checks it and you apply it.',
              'Each person sees only what they can already watch. Limits are applied before anything is sent.',
            ]}
          />
        </div>
      </section>
    </HubPage>
  )
}

function On({ s }: { s: ServerAI }) {
  const qc = useQueryClient()
  const auth = useAuth()
  const go = useGo()
  const { away } = useAway()
  const now = new Date(useNow())
  const server = useQuery(serverQuery).data?.name ?? ''
  const me = auth.user?.id
  const [dialog, setDialog] = useState<'model' | 'key' | 'off' | 'remove' | null>(null)
  const [recheck, setRecheck] = useState<{ busy: boolean; said?: string }>({ busy: false })
  const state = serverAIState(s)
  const changed = (next?: ServerAI) => {
    if (next) qc.setQueryData(serverAIQuery.queryKey, next)
    invalidateAI(qc)
    void auth.refresh()
  }
  const checkAgain = async () => {
    setRecheck({ busy: true })
    try {
      const next = await recheckServerAIKey()
      changed(next)
      setRecheck({ busy: false, said: serverAIState(next) === 'refused' ? 'Checked just now, and it still isn’t working.' : undefined })
    } catch (e) {
      setRecheck({ busy: false, said: errorText(e) })
    }
  }
  const banner = state === 'limit' ? limitBanner(s.limit, s.people, me) : undefined
  const refused = state === 'refused' && s.key ? refusedBanner(s.key, s.people, me) : undefined
  const use = limitUseWords(s.limit)
  const table = serverUseRows(s.use)

  return (
    <HubPage
      crumbs={settingsCrumbs('server-ai')}
      title="AI"
      pill={serverPill(state)}
      lede={serverLede(state, s.people, me)}
      banner={
        (banner && <Message tone="warn" title={banner.title} actions={<Button small onClick={() => go(`${settingsHref('server-ai')}#server-ai-limit`)}>Raise the limit</Button>}>{banner.body}</Message>) ||
        (refused && (
          <Message
            tone="warn"
            title={refused.title}
            actions={
              <>
                <Button small guarded={away} onClick={() => setDialog('key')}>Replace the key</Button>
                <Button small busy={recheck.busy} busyLabel="Checking…" onClick={() => void checkAgain()}>Check it again</Button>
              </>
            }
          >
            {refused.body}
            {recheck.said && <span className="mt-1 block text-red-300">{recheck.said}</span>}
          </Message>
        ))
      }
    >
      <Section title="The server’s key" setting="server-ai-key">
        <Card>
          {s.key ? (
            <SavedKeyCard
              k={s.key}
              now={now}
              actions={
                // A refused key's way out comes first, so a link to this row focuses it.
                state === 'refused' ? (
                  <>
                    <Button small guarded={away} onClick={() => setDialog('key')}>Replace key</Button>
                    <Button small onClick={() => setDialog('model')}>Change model</Button>
                  </>
                ) : (
                  <>
                    <Button small onClick={() => setDialog('model')}>Change model</Button>
                    <Button small guarded={away} onClick={() => setDialog('key')}>Replace key</Button>
                  </>
                )
              }
            />
          ) : (
            <KeyCard
              badge="–"
              title="No server key"
              line="People you allow use keys of their own. Fix matches and Why a play stuttered use your own key, from Settings › You › AI."
              actions={<Button small guarded={away} onClick={() => setDialog('key')}>Add the server’s key</Button>}
            />
          )}
        </Card>
        {away && <p className="mt-2 text-[13.5px] text-amber-300">Replacing or removing the server’s key asks for your password, because you’re away from home.</p>}
      </Section>

      <Section title="Features" setting="server-ai-features">
        <Card>
          {serverSwitchOrder(s.features).map((f) => {
            const w = serverSwitchWords(f.feature)
            return (
              <SwitchRow
                key={f.feature}
                title={w.name}
                where={w.where}
                sends={sendsLine(f.sends, f.notSent)}
                checked={f.on}
                label={w.name}
                onSave={async (on) => changed(await updateServerAI({ features: { [f.feature]: on } }))}
              />
            )
          })}
        </Card>
        <p className="mt-2 text-[13.5px] text-neutral-400">Everything goes to the provider of the key in use, under that provider’s terms. A switch saves at once.</p>
      </Section>

      <Section title="Who can use them">
        <PeopleRows
          setting="server-ai-people"
          people={s.people}
          me={me}
          ownKeysAllowed={s.ownKeysAllowed}
          onOwnKeys={async (v) => changed(await updateServerAI({ ownKeysAllowed: v }))}
          onAccess={async (id, access) => {
            await setUserAI(id, access)
            changed()
            // Read again just now; the choice stands as made until it is here.
            await qc.refetchQueries({ queryKey: serverAIQuery.queryKey, exact: true }, { cancelRefetch: false })
          }}
        />
      </Section>

      {s.key && (
        <Section title={`The server key’s limit and use · ${monthWords(s.use.month)}`}>
          <Card padded>
            <span className={`meter block w-full ${use.percent >= 100 ? '[&>i]:bg-warn' : ''}`} role="img" aria-label={use.label}>
              <i style={{ width: `${use.percent}%` }} />
            </span>
            <p className="mt-2 text-sm text-neutral-300">{use.line}</p>
          </Card>
          <div className="mt-3">
            <LimitChoices
              setting="server-ai-limit"
              limit={{ monthlyTokens: s.limit.monthlyTokens, sharePercent: s.limit.sharePercent }}
              priced={s.limit}
              onChange={async (limit) => changed(await updateServerAI({ limit }))}
            />
          </div>
          {table.rows.length > 0 && (
            <div className="mt-3">
              <UseTable head={['On the server’s key', 'Times', 'Tokens', 'About', 'Of their share']} rows={table.rows} total={table.total} />
            </div>
          )}
          <p className="mt-2 text-[13.5px] text-neutral-400">{SERVER_USE_NOTE}</p>
        </Section>
      )}

      <Section title="Turn off or remove">
        <Card>
          <ItemRow
            setting="server-ai-on"
            title="Turn AI features off"
            detail="Nothing more is sent from this server. Keys stay stored, so turning it on again needs no setup."
            control={<Button variant="danger" onClick={() => setDialog('off')}>Turn off…</Button>}
          />
          {s.key && (
            <ItemRow
              title="Remove the server’s key"
              detail="Deleted at once. People with their own keys carry on; everyone else loses the features."
              control={<Button variant="danger" guarded={away} onClick={() => setDialog('remove')}>Remove key…</Button>}
            />
          )}
        </Card>
      </Section>

      {dialog === 'model' && s.key && <ChangeModelDialog whose="server" current={s.key.model} onSave={async (model) => changed(await setServerAIKeyModel(model))} onClose={() => setDialog(null)} />}
      {dialog === 'key' && <ReplaceKeyDialog replacing={!!s.key} server={server} away={away} onSaved={changed} onClose={() => setDialog(null)} />}
      {dialog === 'off' && <TurnOffDialog s={s} me={me} server={server} onDone={changed} onClose={() => setDialog(null)} />}
      {dialog === 'remove' && s.key && <RemoveServerKeyDialog s={s} me={me} server={server} away={away} onDone={changed} onClose={() => setDialog(null)} />}
    </HubPage>
  )
}

/** Replace, or add, the server's key: checked first, then saved with its model (the password away from home). */
function ReplaceKeyDialog({ replacing, server, away, onSaved, onClose }: { replacing: boolean; server: string; away: boolean; onSaved: (s: ServerAI) => void; onClose: () => void }) {
  const [draft, setDraft] = useState<ServerKeyDraft>(EMPTY_SERVER_KEY)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const save = async () => {
    setBusy(true)
    setError(null)
    try {
      const next = await withConfirm(
        () => saveServerAIKey({ ...serverKeyBody(draft), model: draft.model }),
        replacing ? 'Replace the server’s key' : 'Add the server’s key',
      )
      onSaved(next)
      onClose()
    } catch (e) {
      setError(e)
      setBusy(false)
    }
  }
  return (
    <Dialog title={replacing ? 'Replace the server’s key' : 'Add the server’s key'} subtitle={replacing ? 'The key in use stays until the new one is saved.' : 'People you choose then use it, within the limit.'} onClose={() => !busy && onClose()}>
      <div className="space-y-4 px-6 pb-6 pt-3">
        <ServerKeyForm draft={draft} onChange={setDraft} server={server} />
        {visibleConfirmationError(error) && <Message tone="err" focus title="Couldn’t save the key">{errorText(error)}</Message>}
        <div className="flex flex-wrap items-center justify-end gap-3 border-t border-line pt-4">
          {away && <span className="text-[12.5px] text-amber-300 sm:mr-auto">Away from home, this asks for your password.</span>}
          <Button onClick={onClose} disabled={busy}>Cancel</Button>
          <Button variant="primary" guarded={away} busy={busy} busyLabel="Saving…" disabled={!serverKeyReady(draft)} onClick={() => void save()}>Save key</Button>
        </div>
      </div>
    </Dialog>
  )
}

function TurnOffDialog({ s, me, server, onDone, onClose }: { s: ServerAI; me?: number; server: string; onDone: () => void; onClose: () => void }) {
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const w = turnOffDialog(s, me, server)
  const off = async () => {
    setBusy(true)
    setFailed(false)
    try {
      await turnOffAI()
      onDone()
      onClose()
    } catch {
      setFailed(true)
      setBusy(false)
    }
  }
  return (
    <ConfirmDialog
      title="Turn AI features off?"
      lede={w.lede}
      stops={[w.stops]}
      stays={[w.stays]}
      confirmLabel="Turn off AI features"
      cancelLabel="Keep them on"
      busy={busy}
      error={failed && (
        <>
          <b className="block">Couldn’t turn AI features off</b>
          They are still on. Try again.
        </>
      )}
      onConfirm={() => void off()}
      onClose={onClose}
    >
      <p className="mt-3 text-sm text-neutral-300"><b className="font-semibold text-neutral-100">Deleted:</b> nothing. Turning it on again brings everything back as it was.</p>
      <p className="mt-2 text-sm text-neutral-400">{w.note}</p>
    </ConfirmDialog>
  )
}

function RemoveServerKeyDialog({ s, me, server, away, onDone, onClose }: { s: ServerAI; me?: number; server: string; away: boolean; onDone: () => void; onClose: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const key = s.key!
  const who = whoUsesWhat(s.people, me)
  const remove = async () => {
    setBusy(true)
    setError(null)
    try {
      await withConfirm(() => removeServerAIKey(), 'Remove the server’s key')
      onDone()
      onClose()
    } catch (e) {
      setError(e)
      setBusy(false)
    }
  }
  return (
    <ConfirmDialog
      title={key.provider === 'compatible' ? 'Remove the address of this server’s own model?' : `Remove the server’s ${providerName(key.provider, key.providerName)} key?`}
      lede={`The key ${key.last4 ? `ending in ••••${key.last4} ` : ''}is deleted from ${server || 'this server'} at once.`}
      deleted={['the key, from this server. It can’t be brought back here; you would paste it again.']}
      stops={[`the features for ${who.serverKey.length ? nameList(who.serverKey) : 'everyone on the server’s key'}, on every device.`]}
      stays={[`people’s own keys${who.ownKey.length ? `, so ${nameList(who.ownKey)} carr${who.ownKey.length === 1 && who.ownKey[0] !== 'you' ? 'ies' : 'y'} on` : ''}; recaps already made and every match you applied.`]}
      confirmLabel="Remove key"
      cancelLabel="Keep key"
      guarded={away}
      busy={busy}
      error={visibleConfirmationError(error) && (
        <>
          <b className="block">Couldn’t remove the key</b>
          It is still on this server and still in use. Try again.
        </>
      )}
      onConfirm={() => void remove()}
      onClose={onClose}
    />
  )
}
