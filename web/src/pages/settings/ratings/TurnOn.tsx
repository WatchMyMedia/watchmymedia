import { useEffect, useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ratingSourcesQuery } from '../../../api/ratings'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import { Icon, IconButton, OpensElsewhere } from '../../../components/Icon'
import { FlowFrame } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Card, Field, LoadingRows, Message, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { useKeepOrigin } from '../../../components/settings/useFlowOrigin'
import { TickedOutcome } from '../../../components/settings/TickedOutcome'
import { sentence } from '../../../lib/format'
import { mdblistKeyState } from '../../../lib/listsSettings'
import { sourceDetail } from '../../../lib/ratingsSettings'
import {
  SCORES_NEXT,
  chosenScores,
  fetchingLede,
  keyLine,
  keySaved,
  moveScore,
  resolveScoresStep,
  savedKeyLine,
  scoresChanged,
  scoresDraft,
  scoresKeyRefusal,
  scoresSteps,
  tickScore,
  turnOnRefusal,
  turnOnScoresBody,
  type ScoresDraft,
} from '../../../lib/ratingsTurnOn'
import { movedWords } from '../../../lib/rowLayout'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import type { components } from '../../../api/schema'

type Settings = components['schemas']['Settings']
type Frame = Pick<Parameters<typeof FlowFrame>[0], 'tab' | 'crumbs' | 'steps' | 'current' | 'stepHref'>

const hub = settingsHref('ratings')
const stepHref = (step: string) => settingsHref('ratings', 'turn-on', step)
const crumbs = settingsCrumbs('ratings', { label: 'Turn on review scores' })

/** What the last screen says, kept from the moment scores were turned on. */
type TurnedOn = { hint?: string; labels: string[] }

/**
 * Turn on review scores: Get a key → Enter the key → Choose the scores → On.
 * The key's two steps are done already when the server has a key as the
 * task opens, which Lists uses too. Nothing is turned on before Choose the
 * scores' button, which saves the switch and the order together.
 */
export function ScoresTurnOnFlow({ step }: { step?: string }) {
  const settings = useQuery(settingsQuery)
  const go = useGo()
  const keep = useKeepOrigin('ratings')
  const s = settings.data
  // Read once, as the task opens: a key these steps save is offered on Enter the key again.
  const [keyKept, setKeyKept] = useState<boolean | null>(null)
  if (s && keyKept === null) setKeyKept(keySaved(s))
  const [gotKey, setGotKey] = useState(false)
  const [turning, setTurning] = useState(false)
  const [turnedOn, setTurnedOn] = useState<TurnedOn | null>(null)
  const progress = { key: s ? mdblistKeyState(s) : 'none', keyKept: !!keyKept, gotKey, turnedOn: !!turnedOn } as const
  const current = resolveScoresStep(step, progress)
  // Already on, and not by these steps: Ratings is the place to change it.
  const elsewhere = !!s?.ratingsEnabled && !turnedOn && !turning
  useEffect(() => {
    if (!s) return
    if (elsewhere) go(keep(hub), { replace: true })
    else if (current.key !== step) go(keep(stepHref(current.key)), { replace: true })
  }, [s, elsewhere, current.key, step, go, keep])

  const frame: Frame = { tab: 'ratings', crumbs, steps: scoresSteps(!!keyKept), current: current.key, stepHref: keyKept ? undefined : (k) => keep(stepHref(k)) }
  if (settings.isError)
    return (
      <FlowFrame {...frame} title="Turn on review scores" next={{ label: 'Try again', onClick: () => void settings.refetch() }}>
        <Message tone="err" title="Couldn’t read the settings">{errorText(settings.error, 'Nothing was changed. Check your connection, then try again.')}</Message>
      </FlowFrame>
    )
  if (!s || keyKept === null || elsewhere || current.key !== step)
    return <FlowFrame {...frame} title="Turn on review scores"><LoadingRows rows={3} /></FlowFrame>

  if (current.key === 'get') return <GetKeyStep frame={frame} onHave={() => { setGotKey(true); go(keep(stepHref('key'))) }} />
  if (current.key === 'key') return <KeyStep frame={frame} onward={keep(stepHref('choose'))} back={keep(stepHref('get'))} saved={mdblistKeyState(s) === 'saved'} hint={s.listsMdblistKeyHint} />
  if (current.key === 'choose')
    return (
      <ChooseStep
        frame={frame}
        s={s}
        keyKept={keyKept}
        back={keyKept ? undefined : keep(stepHref('key'))}
        onTurning={setTurning}
        onOn={(t) => { setTurnedOn(t); go(keep(stepHref('on'))) }}
      />
    )
  return <OnStep frame={frame} keyKept={keyKept} turnedOn={turnedOn!} />
}

function ScoresHelp() {
  return (
    <>
      <h4>What MDBList is told</h4>
      <p>The TMDB id of every movie and show in your libraries, and again as scores go stale. Nothing about who watches what.</p>
      <h4>The scores</h4>
      <p>Rotten Tomatoes, RT Audience, IMDb and Metacritic to start with. You choose which, and their order.</p>
      <h4>The free plan is enough</h4>
      <p>The server stays inside MDBList’s daily allowance, and fetches the titles people open first.</p>
    </>
  )
}

function GetKeyStep({ frame, onHave }: { frame: Frame; onHave: () => void }) {
  return (
    <FlowFrame {...frame} title="Get a free MDBList key" lede="Review scores come from MDBList, on an account of your own." help={<ScoresHelp />} next={{ label: 'I have my key', onClick: onHave }}>
      <ol className="max-w-xl list-decimal space-y-2 pl-6 text-[14.5px] text-neutral-300 marker:text-neutral-500 [&_b]:font-semibold [&_b]:text-neutral-100">
        <li>Make a free account at <a href="https://mdblist.com" target="_blank" rel="noreferrer" className="font-semibold text-neutral-100 underline">mdblist.com<OpensElsewhere /></a>.</li>
        <li>Open <b>Preferences</b>, then <b>API</b>.</li>
        <li>Copy the <b>API key</b>, and keep the page open: the next step asks for it.</li>
      </ol>
    </FlowFrame>
  )
}

/**
 * Enter the key: MDBList checks it before the server keeps it. A refusal
 * saves nothing. Come back to with a key saved on this visit, it says so
 * and goes on with that key until another is typed.
 */
function KeyStep({ frame, onward, back, saved: kept, hint }: { frame: Frame; onward: string; back: string; saved: boolean; hint?: string }) {
  const update = useUpdateSettings()
  const [key, setKey] = useState('')
  const [empty, setEmpty] = useState(false)
  const [saved, setSaved] = useState(false)
  const below = useId()
  const trimmed = key.trim()
  const refused = update.isError ? scoresKeyRefusal(update.error, errorText) : null
  const go = useGo()
  // Goes on once the leave check is off.
  useEffect(() => { if (saved) go(onward) }, [saved, go, onward])
  const withKept = kept && !trimmed
  const save = () => {
    if (withKept) return go(onward)
    if (!trimmed) return setEmpty(true)
    update.mutate({ listsMdblistKey: trimmed }, { onSuccess: () => setSaved(true) })
  }
  return (
    <FlowFrame
      {...frame}
      title="Enter the key"
      lede="The key is checked with MDBList before it is saved."
      help={<ScoresHelp />}
      back={{ label: 'Get a key', href: back }}
      next={{ label: withKept ? 'Continue with this key' : 'Check and save the key', busy: update.isPending || saved, busyLabel: 'Checking with MDBList…', onClick: save }}
    >
      <LeaveCheck when={!!trimmed && !saved && !update.isPending} what={kept ? 'The key you typed isn’t saved. The one saved before stays, and review scores are still off.' : 'The key you typed isn’t saved, and review scores are still off.'} />
      <div className="max-w-xl">
        {kept && (
          <p className="mb-4 flex items-start gap-2 text-sm text-emerald-300">
            <Icon name="check" size={16} strokeWidth={2.6} className="mt-0.5 shrink-0" />
            <span>{savedKeyLine(hint)}</span>
          </p>
        )}
        {refused && <Message tone="err" focus className="mb-4" title={refused.title}>{refused.body}</Message>}
        <Field label={kept ? 'Another MDBList API key' : 'MDBList API key'} error={empty && !trimmed ? 'Paste the key from MDBList’s API page.' : undefined}>
          {(p) => (
            <input
              {...p}
              aria-describedby={[p['aria-describedby'], below].filter(Boolean).join(' ')}
              aria-invalid={p['aria-invalid'] || !!refused || undefined}
              value={key}
              maxLength={200}
              autoComplete="off"
              spellCheck={false}
              autoFocus
              disabled={update.isPending}
              onChange={(e) => { setKey(e.target.value); setEmpty(false); update.reset() }}
              className={`${fieldInput} font-mono`}
            />
          )}
        </Field>
        <p id={below} className="mt-2 text-[13px] text-neutral-400">Lists uses the same key, for rows made from MDBList’s lists.</p>
      </div>
    </FlowFrame>
  )
}

const square = 'grid h-11 w-11 shrink-0 place-items-center rounded-md border border-line-2 text-neutral-200 hover:bg-surface-2 hover:text-accent disabled:border-line disabled:bg-transparent disabled:text-neutral-600'

/**
 * Choose the scores: every source in one list, ticked or not, in order; the
 * button turns scores on with them. Leaving with the list changed asks
 * first, as nothing is saved until the button.
 */
function ChooseStep({ frame, s, keyKept, back, onTurning, onOn }: { frame: Frame; s: Settings; keyKept: boolean; back?: string; onTurning: (on: boolean) => void; onOn: (t: TurnedOn) => void }) {
  const overview = useQuery(ratingSourcesQuery)
  const update = useUpdateSettings()
  const sources = overview.data?.sources ?? []
  const [draft, setDraft] = useState<ScoresDraft | null>(null)
  const [first, setFirst] = useState<ScoresDraft | null>(null)
  if (overview.data && !draft) {
    const d = scoresDraft(s, overview.data.sources)
    setDraft(d)
    setFirst(d)
  }
  // Goes on once the leave check is off.
  const [on, setOn] = useState<TurnedOn | null>(null)
  const onward = useRef(onOn)
  useEffect(() => { onward.current = onOn })
  useEffect(() => { if (on) onward.current(on) }, [on])
  const changed = !!draft && !!first && (draft.order.join() !== first.order.join() || chosenScores(draft).join() !== chosenScores(first).join())
  const [said, setSaid] = useState('')
  const list = useRef<HTMLDivElement>(null)
  const refocus = useRef<{ source: string; dir: 'up' | 'down' } | null>(null)
  // After a move, focus stays on the arrow that moved the source, or the other one at either end.
  useEffect(() => {
    const r = refocus.current
    refocus.current = null
    if (!r || !list.current) return
    const row = list.current.querySelector<HTMLElement>(`[data-source="${r.source}"]`)
    const want = row?.querySelector<HTMLButtonElement>(`[data-dir="${r.dir}"]`)
    const other = row?.querySelector<HTMLButtonElement>(`[data-dir="${r.dir === 'up' ? 'down' : 'up'}"]`)
    ;(want && !want.disabled ? want : other)?.focus()
  }, [draft?.order])
  const by = new Map(sources.map((x) => [x.source, x]))
  const chosen = draft ? chosenScores(draft) : []
  const move = (source: string, label: string, dir: -1 | 1) => {
    if (!draft) return
    refocus.current = { source, dir: dir < 0 ? 'up' : 'down' }
    const next = moveScore(draft, source, dir)
    setDraft(next)
    setSaid(movedWords(label, next.order.indexOf(source), next.order.length))
  }
  const turnOn = () => {
    if (!draft || !chosen.length) return
    const labels = chosen.map((k) => by.get(k)?.label ?? k)
    onTurning(true)
    update.mutate(turnOnScoresBody(draft), {
      onSuccess: (after) => setOn({ hint: after.listsMdblistKeyHint ?? s.listsMdblistKeyHint, labels }),
      onError: () => onTurning(false),
    })
  }
  return (
    <FlowFrame
      {...frame}
      title="Choose the scores"
      lede="For everyone on this server, in this order. The first one a title has is the score on its card."
      help={<ScoresHelp />}
      back={back ? { label: 'Enter the key', href: back } : undefined}
      next={{ label: 'Turn on review scores', busy: update.isPending || !!on, busyLabel: 'Turning on…', disabled: !draft || !chosen.length, reason: draft && !chosen.length ? 'Choose at least one score.' : undefined, onClick: turnOn }}
    >
      <LeaveCheck when={changed && !update.isPending && !on} what="The scores you chose and their order aren’t saved, and review scores are still off." />
      <p className="flex max-w-xl items-start gap-2 text-sm text-emerald-300">
        <Icon name="check" size={16} strokeWidth={2.6} className="mt-0.5 shrink-0" />
        <span>{keyLine(s.listsMdblistKeyHint, keyKept)}</span>
      </p>
      <div className="mt-4 max-w-xl">
        {overview.isError ? (
          <Message tone="err" title="Couldn’t load the review scores to choose from" actions={<Button small onClick={() => void overview.refetch()}>Try again</Button>}>
            {errorText(overview.error)}
          </Message>
        ) : !draft ? (
          <LoadingRows rows={4} />
        ) : !draft.order.length ? (
          <Message tone="warn" title="The server offers no review scores">Nothing can be shown yet. Try again later, or check that the server is up to date.</Message>
        ) : (
          <Card>
            <div ref={list}>
              {draft.order.map((k, i) => {
                const src = by.get(k)
                if (!src) return null
                const ticked = draft.on.includes(k)
                const detail = sourceDetail(src)
                return (
                  <div key={k} data-source={k} className="flex items-center gap-2 border-b border-line py-1.5 pr-3 pl-5 last:border-b-0 sm:gap-3">
                    <label className="flex min-h-11 min-w-0 flex-1 cursor-pointer items-center gap-3">
                      <input type="checkbox" checked={ticked} onChange={(e) => setDraft(tickScore(draft, k, e.target.checked))} className="h-[18px] w-[18px] shrink-0 accent-accent" />
                      <span className="min-w-0">
                        <b className={`block font-semibold break-words ${ticked ? '' : 'text-neutral-300'}`}>{src.label}</b>
                        {detail && <small className="block text-[13px] break-words text-neutral-400">{detail}</small>}
                      </span>
                    </label>
                    <IconButton data-dir="up" icon="arrow-up" size={16} tip="below-end" label={`Move ${src.label} up`} disabled={i === 0} onClick={() => move(k, src.label, -1)} className={square} />
                    <IconButton data-dir="down" icon="arrow-down" size={16} tip="below-end" label={`Move ${src.label} down`} disabled={i === draft.order.length - 1} onClick={() => move(k, src.label, 1)} className={square} />
                  </div>
                )
              })}
            </div>
          </Card>
        )}
        {update.isError && <Message tone="err" focus className="mt-4" title="Review scores weren’t turned on">{turnOnRefusal(sentence(errorText(update.error)))}</Message>}
      </div>
      <p className="sr-only" aria-live="polite">{said}</p>
    </FlowFrame>
  )
}

function OnStep({ frame, keyKept, turnedOn }: { frame: Frame; keyKept: boolean; turnedOn: TurnedOn }) {
  const overview = useQuery(ratingSourcesQuery)
  return (
    <FlowFrame {...frame} finished="ok" title="Review scores are on" lede={fetchingLede(overview.data?.titles)} next={{ label: 'Open Ratings', href: hub }}>
      <TickedOutcome changed={scoresChanged(turnedOn.hint, keyKept, turnedOn.labels).map((text) => ({ text, done: true }))} next={SCORES_NEXT} />
    </FlowFrame>
  )
}
