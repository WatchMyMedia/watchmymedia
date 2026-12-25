import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { librariesQuery, serverQuery } from '../../../api/queries'
import { visibleConfirmationError, withConfirm } from '../../../api/withConfirm'
import { useAuth } from '../../../authContext'
import { FlowFrame } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Choice, LoadingRows, Message, Outcome } from '../../../components/settings/Frame'
import { errorText, useAway, useGo } from '../../../components/settings/hooks'
import { invalidateAI, serverAIQuery, turnOnAI, type ServerAI } from '../../../api/ai'
import { asTurnOn, reviewChoices, reviewHappens, sendsLine, serverKeyReady, serverSwitchOrder, serverSwitchWords, startTurnOn, TURN_ON_STEPS, turnedOnWords, turnOnBody, turnOnStepDone, type TurnOnDraft, type TurnOnSteps } from '../../../lib/ai/settings'
import { tokens } from '../../../lib/ai/words'
import { resolveStep } from '../../../lib/flowSteps'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { ServerKeyForm } from './KeyForm'
import { PeopleRows, LimitChoices } from './People'

const hub = settingsHref('server-ai')
const base = settingsHref('server-ai', 'turn-on')
const href = (step: string) => settingsHref('server-ai', 'turn-on', step)

/**
 * Turn on AI features: what may leave the server, whose key pays, who can
 * use them and the limit, then everything saved at once on Review (which
 * asks for the password away from home). Nothing changes before then; the
 * choices live in this page while the steps are open.
 */
export function TurnOnFlow({ step }: { step?: string }) {
  const query = useQuery(serverAIQuery)
  const qc = useQueryClient()
  const auth = useAuth()
  const go = useGo()
  const [draft, setDraft] = useState<TurnOnSteps | null>(null)
  const [turnedOn, setTurnedOn] = useState<TurnOnDraft | null>(null)
  const s = query.data
  if (s && !draft && !s.on) setDraft(startTurnOn(s))
  const current = resolveStep(TURN_ON_STEPS, step, (k) => turnOnStepDone(draft, !!s?.on, k))
  // Already on, and not by these steps (another tab, or a reload): the page is the place to change it.
  const elsewhere = !!s?.on && !turnedOn
  useEffect(() => {
    if (elsewhere) go(hub, { replace: true })
    else if (!query.isPending && current.key !== step) go(href(current.key), { replace: true })
  }, [elsewhere, query.isPending, current.key, step, go])
  const frame = frameFor(current.key)
  if (query.isError)
    return (
      <FlowFrame {...frame} title="Turn on AI features" back={{ label: 'Back to AI settings', href: hub }}>
        <Message tone="err" title="Couldn’t read the AI settings" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          {errorText(query.error, 'Nothing was changed. Check your connection, then try again.')}
        </Message>
      </FlowFrame>
    )
  if (!s || elsewhere || current.key !== step || (!s.on && !draft)) return <FlowFrame {...frame} title="Turn on AI features"><LoadingRows rows={3} /></FlowFrame>
  return (
    <TurnOnStep
      step={current.key}
      s={s}
      draft={draft ?? startTurnOn(s)}
      turnedOn={turnedOn}
      onChange={(patch) => setDraft((d) => (d ? { ...d, ...patch } : d))}
      onOn={(t) => {
        setTurnedOn(t)
        invalidateAI(qc)
        void auth.refresh()
        go(href('on'))
      }}
    />
  )
}

function frameFor(current: string) {
  return { tab: 'server-ai' as const, crumbs: settingsCrumbs('server-ai', { label: 'Turn on AI features' }), steps: TURN_ON_STEPS, current, stepHref: href }
}

/** One step of Turn on, drawn from the steps' choices so far. */
export function TurnOnStep({ step, s, draft: d, turnedOn, onChange: update, onOn }: {
  step: string
  s: ServerAI
  draft: TurnOnSteps
  turnedOn?: TurnOnDraft | null
  onChange: (patch: Partial<TurnOnSteps>) => void
  onOn: (t: TurnOnDraft) => void
}) {
  const auth = useAuth()
  const go = useGo()
  const { away } = useAway()
  const server = useQuery(serverQuery).data?.name ?? ''
  const frame = frameFor(step)
  const me = auth.user?.id
  const leave = <LeaveCheck when={!s.on} what="Nothing has been turned on, and your choices on these steps aren’t kept." within={base} />

  if (step === 'on') return <TurnedOn frame={frame} s={s} draft={turnedOn ?? asTurnOn(d)} me={me} server={server} />

  if (step === 'features')
    return (
      <FlowFrame
        {...frame}
        title="What may leave this server?"
        lede="Each feature sends something to the AI service whose key is in use. Check the ones you are content with. Nothing changes until the Review step."
        back={{ label: 'Cancel', href: hub }}
        next={{ label: 'Continue to the key', onClick: () => { update({ featuresDone: true }); go(href('key')) }, disabled: !d.features.length, reason: !d.features.length ? 'Check at least one feature.' : undefined }}
        help={
          <>
            <h4>Where it goes</h4>
            <p>To Anthropic, OpenAI or Google, whichever the key is from, under that company’s terms for the key’s owner.</p>
            <h4>When</h4>
            <p>Only when someone presses something: a question, a recap, a run you start. Nothing works through your library by itself.</p>
            <h4>What isn’t kept</h4>
            <p>Questions, pictures and subtitles aren’t logged here. The server keeps a count of each call, and the recaps, picks and proposals that come back.</p>
            <h4>You can change this later</h4>
            <p>Each feature keeps its own switch on the AI page.</p>
          </>
        }
      >
        {leave}
        {serverSwitchOrder(s.features).map((f) => {
          const w = serverSwitchWords(f.feature)
          const ticked = d.features.includes(f.feature)
          return (
            <Choice
              key={f.feature}
              type="checkbox"
              name="features"
              value={f.feature}
              checked={ticked}
              onChange={(c) => update({ features: c ? [...d.features, f.feature] : d.features.filter((x) => x !== f.feature) })}
              title={w.name}
            >
              <span className="block text-neutral-300">{w.where}</span>
              <span className="mt-1 block">{sendsLine(f.sends, f.notSent)}</span>
            </Choice>
          )
        })}
      </FlowFrame>
    )

  if (step === 'key') {
    const ready = d.keyChoice === 'none' || serverKeyReady(d.key)
    return (
      <FlowFrame
        {...frame}
        title="Whose key pays for it?"
        lede="Add a key for the server and choose who may use it, or leave it out and let people bring their own."
        back={{ label: 'Features', href: href('features') }}
        next={{ label: 'Continue to people', onClick: () => { update({ keyDone: true }); go(href('people')) }, disabled: !ready, reason: !ready ? 'Check the key first, or choose No server key.' : undefined }}
        help={
          <>
            <h4>Another address</h4>
            <p>For a model you run yourself that speaks the OpenAI format. Only the server’s key can use one; people’s own keys can’t, so no account can point the server at a machine on your network.</p>
            <h4>Protected like a person’s key</h4>
            <p>No page shows it again. It is kept out of backups and out of every copy of the database.</p>
            <h4>The hard stop</h4>
            <p>Set a spending limit at the provider too. The limit on this server pauses features; the provider’s stops charges.</p>
          </>
        }
      >
        {leave}
        <fieldset>
          <legend className="mb-2 text-sm font-semibold">The server’s key</legend>
          <Choice name="key-choice" value="server" checked={d.keyChoice === 'server'} onChange={() => update({ keyChoice: 'server' })} title="Add a key for the server">
            You pay for the people you choose on the next step. A limit you set here keeps it in bounds.
          </Choice>
          <Choice name="key-choice" value="none" checked={d.keyChoice === 'none'} onChange={() => update({ keyChoice: 'none' })} title="No server key">
            Only people who add their own key get the features, you included.
          </Choice>
        </fieldset>
        {d.keyChoice === 'server' && (
          <div className="mt-5">
            <ServerKeyForm draft={d.key} onChange={(key) => update({ key })} server={server} />
          </div>
        )}
      </FlowFrame>
    )
  }

  if (step === 'people')
    return (
      <FlowFrame
        {...frame}
        title="Who can use them?"
        lede="Choose for each person. Everyone starts as low as makes sense: admins on the server’s key, accounts with limits on nothing."
        back={{ label: 'Key', href: href('key') }}
        next={{ label: 'Continue to review', onClick: () => { update({ peopleDone: true }); go(href('review')) } }}
      >
        {leave}
        <PeopleRows
          people={s.people}
          me={me}
          ownKeysAllowed={d.ownKeysAllowed}
          access={d.access}
          onOwnKeys={(v) => update({ ownKeysAllowed: v })}
          onAccess={(id, a) => update({ access: { ...d.access, [id]: a } })}
        />
        {d.keyChoice === 'server' && (
          <section className="mt-6">
            <h3 className="mb-2 text-sm font-semibold">The server key’s limit</h3>
            <LimitChoices limit={d.limit} priced={s.limit} onChange={(limit) => update({ limit })} />
            <p className="mt-2 text-[13.5px] text-neutral-400">Counted in tokens, the unit providers bill in, with a rough cost beside it from the provider’s listed prices.</p>
          </section>
        )}
      </FlowFrame>
    )

  return <Review frame={frame} s={s} d={d} me={me} away={away} leave={leave} onOn={onOn} />
}

type Frame = Pick<React.ComponentProps<typeof FlowFrame>, 'tab' | 'crumbs' | 'steps' | 'current' | 'stepHref'>

function Review({ frame, s, d, me, away, leave, onOn }: { frame: Frame; s: ServerAI; d: TurnOnSteps; me?: number; away: boolean; leave: React.ReactNode; onOn: (t: TurnOnDraft) => void }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const t = asTurnOn(d)
  const turnOn = async () => {
    setBusy(true)
    setError(null)
    try {
      const next = await withConfirm(() => turnOnAI(turnOnBody(t, s)), 'Turn on AI features')
      // The steps learn they are done before the page learns AI is on.
      onOn(t)
      qc.setQueryData(serverAIQuery.queryKey, next)
    } catch (e) {
      setError(e)
      setBusy(false)
    }
  }
  return (
    <FlowFrame
      {...frame}
      title="Check what turns on"
      lede="Nothing has changed yet, and nothing has been sent anywhere but the check of the key."
      back={{ label: 'People', href: href('people') }}
      next={{ label: 'Turn on AI features', guarded: true, onClick: () => void turnOn(), busy, busyLabel: 'Turning on…' }}
    >
      {leave}
      <h3 className="mb-2 text-sm font-semibold">What you chose</h3>
      <dl className="dl">
        {reviewChoices(t, s, me).map((r) => (
          <div key={r.label} className="contents">
            <dt>{r.label}</dt>
            <dd>{r.value}</dd>
          </div>
        ))}
      </dl>
      <h3 className="mb-2 mt-6 text-sm font-semibold">What happens the moment you turn it on</h3>
      <ul className="list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-600">
        {reviewHappens(t, s, me).map((l) => (
          <li key={l}>{l}</li>
        ))}
      </ul>
      {away && <p className="mt-4 text-[13.5px] text-amber-300">Asks for your password, because you’re away from home.</p>}
      {visibleConfirmationError(error) && (
        <Message tone="err" focus title="Couldn’t turn on AI features" className="mt-4" actions={<Button small onClick={() => void turnOn()}>Try again</Button>}>
          Nothing changed and the key wasn’t saved. Your choices are kept on these steps.
        </Message>
      )}
    </FlowFrame>
  )
}

function TurnedOn({ frame, s, draft, me, server }: { frame: Frame; s: ServerAI; draft: TurnOnDraft; me?: number; server: string }) {
  const libraries = useQuery(librariesQuery)
  const words = turnedOnWords(draft, s, me, server)
  // Find matches opens the library with the most files waiting.
  const waiting = [...(libraries.data?.items ?? [])].filter((l) => l.unmatchedCount > 0).sort((a, b) => b.unmatchedCount - a.unmatchedCount)[0]
  const matches = draft.features.includes('match') && waiting
  const unmatched = waiting ? `${waiting.type === 'tv' ? '/tv' : '/movies'}?library=${waiting.id}&view=unmatched` : ''
  return (
    <FlowFrame
      {...frame}
      finished="ok"
      title="AI features are on"
      lede={words.lede}
      skip={matches ? { label: 'Back to AI settings', href: hub } : undefined}
      next={matches ? { label: `Find matches for ${tokens(waiting.unmatchedCount)} file${waiting.unmatchedCount === 1 ? '' : 's'}`, href: unmatched, onward: true } : { label: 'Back to AI settings', href: hub }}
    >
      <Outcome changed={words.changed} next={words.next} />
    </FlowFrame>
  )
}
