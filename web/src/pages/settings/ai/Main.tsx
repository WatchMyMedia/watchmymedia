import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useAuth } from '../../../authContext'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, HubPage, ItemRow, LoadingRows, Message, NextStep, Pill, RemoveSection, Section, SectionLabel } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { useNow } from '../../../components/useNow'
import { serverQuery } from '../../../api/queries'
import { invalidateAI, myAIQuery, recheckMyAIKey, removeMyAIKey, setMyAIKeyModel, updateMyAI, type MyAI } from '../../../api/ai'
import {
  aboutNote, AI_ABOUT, keptOutWords, myFailingBanner, myLede, myPill, mySwitchOrder, mySwitchWords, myUseRows, ownKeyInsteadNote, removeKeyDetail, removeKeyDialog,
  sendsLine, serverKeyCardTitle, shareLine, whoSeesYourKey,
} from '../../../lib/ai/settings'
import { aiState, FEATURE_WORDS, isAIUnavailable, providerName, type AIState } from '../../../lib/ai/words'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { ChangeModelDialog, KeyCard, Lines, SavedKeyCard, SwitchRow, UseTable } from './parts'

const addHref = settingsHref('ai', 'add')

/**
 * Settings › You › AI: the person's own key, or the server's they use;
 * what each feature sends, with their own switch for it; their use this
 * month; who can see the key; and Remove. Off on the server, or for them,
 * it says so and who to ask. The tab is in the sidebar only while AI is on
 * for the server; opened by its address otherwise, it says it is off.
 */
export function AiMain() {
  const auth = useAuth()
  const query = useQuery(myAIQuery)
  const crumbs = settingsCrumbs('ai')
  // Off for the server: the person's status is left out, and nothing is asked.
  if (!auth.user?.ai || (query.isError && isAIUnavailable(query.error))) {
    const state: AIState = auth.user?.ai ? aiState(auth.user.ai) : 'off'
    return <KeptOut state={state === 'noaccess' ? 'noaccess' : 'off'} admin={auth.user?.ai?.admin} />
  }
  if (query.isPending)
    return (
      <HubPage crumbs={crumbs} title="AI" lede="Checking your AI features…">
        <LoadingRows rows={3} />
      </HubPage>
    )
  if (query.isError)
    return (
      <HubPage crumbs={crumbs} title="AI">
        <Message tone="err" title="Couldn’t check your AI features" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          Nothing was changed. Check your connection, then try again.
        </Message>
      </HubPage>
    )
  const my = query.data
  const state = aiState(my)
  if (state === 'off' || state === 'noaccess') return <KeptOut state={state} admin={my.admin} />
  return <Page my={my} state={state} />
}

/** Off on this server, or off for this person: nothing is sent, and who can change it. */
function KeptOut({ state, admin }: { state: 'off' | 'noaccess'; admin?: string }) {
  const go = useGo()
  const isAdmin = !!useAuth().user?.isAdmin
  const pill = myPill(state)
  const words = keptOutWords(state, admin, isAdmin)
  return (
    <HubPage crumbs={settingsCrumbs('ai')} title="AI" lede={AI_ABOUT} pill={pill}>
      <Card padded>
        <h3 className="font-semibold">{words.title}</h3>
        <p className="mt-1 text-sm text-neutral-400">{words.body}</p>
        {isAdmin && state === 'off' && (
          <div className="mt-3">
            <Button onClick={() => go(settingsHref('server-ai'))}>Go to Server › AI</Button>
          </div>
        )}
      </Card>
    </HubPage>
  )
}

function Page({ my, state }: { my: MyAI; state: Exclude<AIState, 'off' | 'noaccess'> }) {
  const qc = useQueryClient()
  const auth = useAuth()
  const go = useGo()
  const now = new Date(useNow())
  const server = useQuery(serverQuery).data?.name ?? ''
  const [dialog, setDialog] = useState<'model' | 'remove' | null>(null)
  const [recheck, setRecheck] = useState<{ busy: boolean; error?: string }>({ busy: false })
  const key = my.ownKey
  const hasKey = (state === 'own' || state === 'failing') && !!key
  const p = providerName(key?.provider ?? my.key?.provider, key?.providerName ?? my.key?.providerName)
  const changed = (next?: MyAI) => {
    if (next) qc.setQueryData(myAIQuery.queryKey, next)
    invalidateAI(qc)
    void auth.refresh()
  }
  const checkAgain = async () => {
    setRecheck({ busy: true })
    try {
      changed(await recheckMyAIKey())
      setRecheck({ busy: false })
    } catch (e) {
      setRecheck({ busy: false, error: errorText(e) })
    }
  }
  const banner = state === 'failing' ? myFailingBanner(key, now) : undefined
  const use = hasKey && my.use ? myUseRows(my.use) : undefined

  return (
    <HubPage
      crumbs={settingsCrumbs('ai')}
      title="AI"
      pill={myPill(state)}
      lede={myLede(my, state, now)}
      banner={
        banner && (
          <Message
            tone="warn"
            title={banner.title}
            actions={
              <>
                <Button small onClick={() => go(addHref)}>Replace key</Button>
                <Button small busy={recheck.busy} busyLabel="Checking…" onClick={() => void checkAgain()}>Check it again</Button>
              </>
            }
          >
            {banner.body}
            {recheck.error && <span className="mt-1 block text-red-300">{recheck.error}</span>}
          </Message>
        )
      }
    >
      {state === 'none' && (
        <>
          <div data-setting="ai-key">
            <NextStep title="Add your key" action={<Button variant="primary" onClick={() => go(addHref)}>Add your key</Button>}>
              About two minutes. You need an API key from Anthropic, OpenAI or Google, which is separate from a chat subscription. You pay them for what you use.
            </NextStep>
          </div>
          <Section title="What a key turns on">
            <Card>
              {(['ask', 'recap', 'scene', 'tonight'] as const).map((f) => (
                <ItemRow key={f} title={FEATURE_WORDS[f].name} detail={FEATURE_WORDS[f].whereShort ?? FEATURE_WORDS[f].where} />
              ))}
            </Card>
          </Section>
        </>
      )}

      {hasKey && key && (
        <Section title="Your key" setting="ai-key">
          <Card>
            <SavedKeyCard
              k={key}
              now={now}
              actions={
                <>
                  <Button small onClick={() => setDialog('model')}>Change model</Button>
                  <Button small onClick={() => go(addHref)}>Replace key</Button>
                </>
              }
            />
          </Card>
        </Section>
      )}

      {state === 'server' && (
        <Section title="The key in use for you" setting="ai-key">
          <Card>
            <KeyCard
              badge="S"
              title={serverKeyCardTitle(my.admin)}
              line={
                my.share ? (
                  <span className="block">
                    <span className="meter mt-1.5 block w-full max-w-xs" role="img" aria-label={`${my.share.usedPercent}% of your share used`}>
                      <i style={{ width: `${Math.min(100, my.share.usedPercent)}%` }} />
                    </span>
                    <span className="mt-1.5 block">{shareLine(my.share)}</span>
                  </span>
                ) : (
                  my.key && `${providerName(my.key.provider, my.key.providerName)} · ${my.key.modelName}`
                )
              }
              actions={my.ownKeysAllowed && <Button small onClick={() => go(addHref)}>Use your own key instead</Button>}
            />
          </Card>
          {my.ownKeysAllowed && <p className="mt-2 text-[13.5px] text-neutral-400">{ownKeyInsteadNote(my.admin)}</p>}
        </Section>
      )}

      {(hasKey || state === 'server') && (
        <Section title="What you can use">
          <Card>
            {mySwitchOrder(my.switches).map((s) => {
              const words = mySwitchWords(s.feature)
              return (
                <SwitchRow
                  key={s.feature}
                  setting={`ai-${s.feature}`}
                  title={words.name}
                  pill={s.feature === 'tonight' && !s.on && <Pill tone="now">Off until you turn it on</Pill>}
                  where={words.where}
                  sends={sendsLine(s.sends, s.notSent)}
                  note={!s.on && words.offNote}
                  checked={s.on}
                  label={words.name}
                  onSave={async (on) => changed(await updateMyAI({ [s.feature]: on }))}
                />
              )
            })}
          </Card>
          <p className="mt-2 text-[13.5px] text-neutral-400">A switch saves at once and applies on every device you are signed in on.</p>
        </Section>
      )}

      {use && (
        <Section title="Your use this month" setting="ai-use">
          {use.rows.length ? <UseTable head={['Feature', 'Times', 'Tokens', 'About']} rows={use.rows} total={use.total} /> : <Card padded><p className="text-sm text-neutral-400">Nothing asked yet this month.</p></Card>}
          <p className="mt-2 text-[13.5px] text-neutral-400">{aboutNote(p)}</p>
        </Section>
      )}

      {hasKey && (
        <>
          <section>
            <SectionLabel>Who can see your key</SectionLabel>
            <div className="mt-2">
              <Lines items={whoSeesYourKey(my.admin, p)} />
            </div>
          </section>
          <RemoveSection>
            <ItemRow title="Remove your key" detail={removeKeyDetail(my.serverKey, my.admin)} control={<Button variant="danger" onClick={() => setDialog('remove')}>Remove key…</Button>} />
          </RemoveSection>
        </>
      )}

      {dialog === 'model' && key && (
        <ChangeModelDialog whose="own" current={key.model} onSave={async (model) => changed(await setMyAIKeyModel(model))} onClose={() => setDialog(null)} />
      )}
      {dialog === 'remove' && key && <RemoveKeyDialog my={my} server={server} onDone={changed} onClose={() => setDialog(null)} />}
    </HubPage>
  )
}

function RemoveKeyDialog({ my, server, onDone, onClose }: { my: MyAI; server: string; onDone: () => void; onClose: () => void }) {
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const w = removeKeyDialog(my.ownKey!, my.serverKey, my.admin, server)
  const remove = async () => {
    setBusy(true)
    setFailed(false)
    try {
      await removeMyAIKey()
      onDone()
      onClose()
    } catch {
      setFailed(true)
      setBusy(false)
    }
  }
  return (
    <ConfirmDialog
      title={w.title}
      lede={w.lede}
      deleted={[w.deleted]}
      stays={[w.stays]}
      confirmLabel="Remove key"
      cancelLabel="Keep key"
      busy={busy}
      error={failed && (
        <>
          <b className="block">Couldn’t remove your key</b>
          It is still on this server and still in use. Try again.
        </>
      )}
      onConfirm={() => void remove()}
      onClose={onClose}
    >
      <p className="mt-3 text-sm text-neutral-300"><b className="font-semibold text-neutral-100">Changes:</b> {w.changes}</p>
      <p className="mt-2 text-sm text-neutral-300"><b className="font-semibold text-neutral-100">Not touched:</b> {w.untouched}</p>
    </ConfirmDialog>
  )
}
