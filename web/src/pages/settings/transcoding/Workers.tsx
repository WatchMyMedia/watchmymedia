import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { problemOf } from '../../../api/problems'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { invalidateWorkers, letAskAgain, revokeWorkerKey, setWorkerPlacement, type JoinRequest, type Placement, type TurnedAway, type Worker, type WorkerKey, type WorkersHub } from '../../../api/workers'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, Choice, Field, HrefLink, ItemRow, Message, Pill, SaveNote, Section, Spinner } from '../../../components/settings/Frame'
import { errorText, useFocusBack, useGo, useInstantSave } from '../../../components/settings/hooks'
import { Icon, OpensElsewhere } from '../../../components/Icon'
import { MachineIcon, MachineLoad } from '../../../components/MachineLoad'
import { machineRow } from '../../../components/machineRow'
import { useNow } from '../../../components/useNow'
import { sentence } from '../../../lib/format'
import { statedParts } from '../../../lib/stated'
import { forgetTypedCode, tookFocus, useAskingSlots, useFocusGoing, useKeepBelowStill, useTypedCode } from './asking'
import { useAnswerRequest } from './useAnswerRequest'
import { settingsHref } from '../../../lib/settingsRoutes'
import { nameLike } from '../../../lib/lookAlike'
import {
  ASKING_NOTE, askedAgo, askedFromWords, askingSlotWords, askingTitle, codeFieldWords, CONFIGURED_KEY, foldedWords, foldStopped, holdLine, holdsListed, HOLDS_NOTE, hubStatus, isApp, keyLine, PLACEMENT_CONFIGURED, PLACEMENTS, placementSaved,
  revokeWords, systemWords, nameLikeWords, WORKERS_GUIDE, workerLine, workerPill, workerProblemWords, type AskingAnswer, type AskingSlot,
} from '../../../lib/workers'

// The Transcoding page's parts for transcoding workers: where video is
// converted, which machine takes a play, the keys and revoking one. The page
// reads all of it in one request; nothing here asks for more.

const ADD_WORKER = settingsHref('transcoding', 'workers', 'add')

/** A refusal in the words of its problem type, so the row says what to do. */
async function inWords<T>(call: () => Promise<T>, name?: string): Promise<T> {
  try {
    return await call()
  } catch (error) {
    const words = workerProblemWords(problemOf(error), name)
    throw words ? new Error(words) : error
  }
}

/** On Transcoding after a worker's page removed it: what went and how to bring it back. Focus comes to it. */
export function RemovedNote({ said }: { said: { name: string; title: string; body: string } }) {
  return <Message tone="ok" focus title={<Stated text={said.title} stated={[said.name]} />}>{said.body}</Message>
}

/** Before any worker: a sentence and Add a worker. */
export function NoWorkersSection() {
  const go = useGo()
  return (
    <Section title="Workers" setting="workers">
      <Card padded>
        <h4 className="font-semibold">No workers yet</h4>
        <p className="mt-1 max-w-[62ch] text-sm text-neutral-400">
          Other machines on your network can convert video for this server: mini PCs with a GPU, or the nodes of a Kubernetes cluster. People still connect only to this server. A worker does the converting and nothing else.
        </p>
        <div className="mt-3.5 flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button variant="primary" onClick={() => go(ADD_WORKER)}>Add a worker</Button>
          <a href={WORKERS_GUIDE} target="_blank" rel="noreferrer" className="inline-flex min-h-[44px] items-center gap-1.5 text-sm text-neutral-300 underline hover:text-neutral-100">
            How workers work<OpensElsewhere />
          </a>
        </div>
      </Card>
    </Section>
  )
}

/** How things stand, at the top of the page; with nothing able to convert, what still works and the fix. */
export function WorkersBanner({ hub }: { hub: WorkersHub }) {
  const qc = useQueryClient()
  const fix = useMutation({
    mutationFn: () => inWords(() => setWorkerPlacement('workers_first')),
    onSettled: () => invalidateWorkers(qc),
  })
  const status = hubStatus(hub)
  // The workers' names it gives are theirs: set apart.
  const names = hub.workers.map((w) => w.name)
  if (status.tone === 'err') {
    return (
      <Message tone="err" title={status.title} actions={status.fix && <Button small busy={fix.isPending} onClick={() => fix.mutate()}>{status.fix}</Button>}>
        <Stated text={status.body} stated={names} />
        {fix.isError && <span className="mt-1.5 block text-red-200">{errorText(fix.error)}</span>}
      </Message>
    )
  }
  return <Message tone={status.tone} title={status.title}><Stated text={status.body} stated={names} /></Message>
}

/** This server and each worker: its state, what it converts with and its share in use. */
export function WhereConvertedSection({ hub, server, problem }: { hub: WorkersHub; server: ReactNode; problem?: boolean }) {
  const go = useGo()
  const now = useNow(60_000)
  const faults = hub.workers.some((w) => w.state === 'needs_update' || w.state === 'not_answering')
  return (
    <Section
      title="Where video is converted"
      setting="workers"
      aside={<Button small variant={problem ? 'secondary' : 'primary'} onClick={() => go(ADD_WORKER)}>Add a worker</Button>}
    >
      <Card>
        {server}
        {hub.workers.map((w) => {
          const pill = workerPill(w)
          return (
            <HrefLink key={w.name} href={settingsHref('transcoding', 'workers', w.name)} className={`${machineRow.row} hover:bg-surface-2 focus-visible:bg-surface-2`}>
              <MachineIcon worker computer={isApp(w.install)} />
              <div className={machineRow.words}>
                <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                  <MachineName name={w.name} className="min-w-0 font-medium" />
                  <Pill tone={pill.tone}>{pill.busy && <Spinner />}{pill.label}</Pill>
                </div>
                <p className="mt-0.5 text-sm break-words text-neutral-400">{workerLine(w, hub.version, now)}</p>
              </div>
              <MachineLoad used={w.used} limit={w.limit} className={machineRow.load} />
              <Icon name="chev" size={18} className="hidden shrink-0 text-neutral-500 sm:block" />
            </HrefLink>
          )
        })}
      </Card>
      <p className="mt-2.5 text-[13px] text-neutral-400">
        {faults
          ? 'A worker has to run the same version as this server, so update them together. One on a shared key that has been gone for 7 days leaves this list by itself; one with a key of its own stays until you remove it.'
          : 'Plays that need no converting never go to a worker: this server sends those itself.'}
      </p>
    </Section>
  )
}

/** Which machine takes a play: saved when chosen, confirmed in its row. */
export function PlacementSection({ hub }: { hub: WorkersHub }) {
  const qc = useQueryClient()
  const save = useInstantSave()
  const [chosen, setChosen] = useState<Placement | null>(null)
  const shown = chosen ?? hub.placement
  const choose = async (p: Placement) => {
    if (p === shown) return
    setChosen(p)
    await save.run(() => inWords(() => setWorkerPlacement(p)), placementSaved(p))
    // Read back what the server keeps: the new choice, or the old one when it was refused.
    await invalidateWorkers(qc)
    setChosen(null)
  }
  return (
    <Section title="Which machine takes a play" setting="worker-placement">
      <fieldset>
        <legend className="sr-only">Which machine takes a play</legend>
        {PLACEMENTS.map((p) => (
          <Choice key={p.value} name="worker-placement" value={p.value} checked={shown === p.value} onChange={() => void choose(p.value)} title={p.title}
            disabled={hub.placementFromConfig || save.state.status === 'saving'} reason={hub.placementFromConfig ? PLACEMENT_CONFIGURED : undefined}>
            {p.detail}
          </Choice>
        ))}
      </fieldset>
      <p className="mt-2.5 min-h-5">
        <SaveNote state={save.state} idle={hub.placementFromConfig ? undefined : 'Saves when you choose. Plays already going stay where they are.'} />
      </p>
    </Section>
  )
}

/** The keys machines join with, each with Revoke. */
export function KeysSection({ hub }: { hub: WorkersHub }) {
  const [revoking, setRevoking] = useState<WorkerKey | null>(null)
  const keys = [...hub.keys].sort((a, b) => Number(!!a.revoked) - Number(!!b.revoked))
  // Machines approved one by one keep their keys on their own pages: with no other key, there is nothing to list.
  if (!keys.length) return null
  return (
    <Section title="Worker keys" setting="worker-keys">
      <Card>
          {keys.map((k) => (
            <ItemRow
              key={k.id}
              title={k.name}
              pill={k.revoked ? <Pill>Revoked</Pill> : k.configured ? <Pill>In the configuration</Pill> : undefined}
              detail={keyLine(k)}
              control={!k.revoked && !k.configured && <Button small variant="danger" guarded onClick={() => setRevoking(k)}>Revoke…</Button>}
            >
              {k.configured && !k.revoked && <p className="mt-1 text-[13px] text-neutral-400">{CONFIGURED_KEY}</p>}
            </ItemRow>
          ))}
      </Card>
      <p className="mt-2.5 text-[13px] text-neutral-400">A key lets machines join as workers. It is shown once, when you add a worker. A machine started later with the same key joins by itself.</p>
      {revoking && <RevokeKeyDialog k={revoking} hub={hub} onClose={() => setRevoking(null)} />}
    </Section>
  )
}

/** Stops, Changes and Stays with the real counts; asks for the password away from home. */
export function RevokeKeyDialog({ k, hub, onClose }: { k: WorkerKey; hub: Pick<WorkersHub, 'server' | 'workers'>; onClose: () => void }) {
  const qc = useQueryClient()
  const revoke = useMutation({
    mutationFn: () => inWords(() => revokeWorkerKey(k.id)),
    onSuccess: async () => {
      await invalidateWorkers(qc)
      onClose()
    },
  })
  const words = revokeWords(k, hub)
  return (
    <ConfirmDialog
      title={words.title}
      lede={words.lede}
      stops={words.stops}
      changes={words.changes}
      stays={words.stays}
      confirmLabel="Revoke the key"
      cancelLabel="Keep the key"
      guarded
      busy={revoke.isPending}
      error={revoke.isError && visibleConfirmationError(revoke.error) && (
        <>
          <b className="block font-semibold text-red-200">Couldn’t revoke the key</b>
          It still works, and the workers are still converting. {errorText(revoke.error, 'Try again.')}
        </>
      )}
      onConfirm={() => revoke.mutate()}
      onClose={onClose}
    />
  )
}

// ---------------------------------------------------------------- machines asking to join

/** A page's own sentence with what a machine stated in it set apart (lib/stated.ts). */
export function Stated({ text, stated }: { text: string; stated: readonly (string | null | undefined)[] }) {
  // Set apart, and broken anywhere: a long name with no spaces wraps rather than widen the page.
  return statedParts(text, stated).map((p, i) => (p.stated ? <bdi key={i} className="[overflow-wrap:anywhere]">{p.text}</bdi> : <Fragment key={i}>{p.text}</Fragment>))
}

/** A machine's name where it stands alone: set apart, and two lines at most, with the whole of it on hover. */
export const nameClamp = 'line-clamp-2 [overflow-wrap:anywhere]'
export function MachineName({ name, as: Tag = 'h4', className = '', id }: { name: string; as?: 'h4' | 'h3' | 'span'; className?: string; id?: string }) {
  return <Tag id={id} title={name} className={`${nameClamp} ${className}`}><bdi>{name}</bdi></Tag>
}

/**
 * The field an admin types a machine's code in, read off the machine: it
 * isn't shown here, so a hurried click can't approve a machine nobody
 * started. Four characters, kept upper case with spaces and dashes left
 * out, as the machine writes them. Enter approves, here and inside a
 * flow's own form alike, so it is never a form of its own; `beside` (the
 * row's Approve and Cancel) sits by the box.
 */
// The code as the machine shows it: large, bold and centred, four characters wide.
const codeInput = 'min-h-[44px] w-[8.5rem] min-w-0 rounded-md border border-line-2 bg-ground px-3 text-center font-mono text-[22px] leading-none font-bold tracking-[0.3em] text-neutral-100 uppercase aria-[invalid=true]:border-red-700'

export function CodeField({ request, value, onChange, onEnter, error, errorAt, autoFocus, beside }: {
  request: JoinRequest
  value: string
  onChange: (typed: string) => void
  onEnter: () => void
  error?: string
  /** When it was refused: each refusal focuses the field and is said again. */
  errorAt?: number
  autoFocus?: boolean
  beside?: ReactNode
}) {
  const words = codeFieldWords(request)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (errorAt) input.current?.focus()
  }, [errorAt])
  return (
    <Field label={<Stated text={words.label} stated={[request.name]} />} hint={words.hint} error={error && <span key={errorAt} role="alert"><Stated text={error} stated={[request.name]} /></span>}>
      {(field) => (
        <div className="flex flex-wrap items-center gap-2">
          <input {...field} ref={input} value={value} onChange={(e) => onChange(e.target.value.toUpperCase().replace(/[\s-]/g, '').slice(0, 4))} autoFocus={autoFocus}
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); onEnter() } }}
            autoComplete="off" autoCapitalize="characters" autoCorrect="off" spellCheck={false} enterKeyHint="go" inputMode="text"
            className={codeInput} />
          {beside && <div className="flex gap-2">{beside}</div>}
        </div>
      )}
    </Field>
  )
}

/** A caution under a machine asking whose name is like a worker's: it may be that machine set up again. */
export function NameLikeNote({ request: r, workers }: { request: JoinRequest; workers: readonly Worker[] | undefined }) {
  const like = workers && nameLike(r.name, workers)
  return like ? <Message tone="warn" className="mt-3"><Stated text={nameLikeWords(like)} stated={[like]} /></Message> : null
}

/**
 * A machine asking: what it is, when and where from, and what can be done
 * with it. What it says it is, it states itself, so it is set apart; the
 * address is the server's, after the page's own "from", never joined to
 * what the machine stated.
 */
export function AskingMachine({ request: r, asked, actions, aside, children }: { request: JoinRequest; asked: string; actions?: ReactNode; aside?: ReactNode; children?: ReactNode }) {
  const what = systemWords(r.system, r.install)
  const when = askedFromWords(asked, !!what)
  const going = useFocusGoing<HTMLDivElement>(r.id)
  return (
    <div ref={going} className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
      <MachineIcon worker computer={isApp(r.install)} />
      <div className="min-w-0 flex-1">
        <MachineName name={r.name} className="font-semibold" />
        <p className="mt-0.5 text-sm break-words text-neutral-400">
          {what && <><bdi>{what}</bdi> · </>}
          {when} <span className="font-mono text-[0.95em]">{r.address}</span>
        </p>
        {actions && <div className="mt-2.5 flex flex-wrap items-center gap-2">{actions}</div>}
        {children}
      </div>
      {aside && <div className="shrink-0 self-center">{aside}</div>}
    </div>
  )
}

/**
 * Transcoding's machines asking, above the machines that convert. A row
 * that is answered, or goes, leaves a line in its place, and the machines
 * turned away are listed under them while their hold lasts. Arriving rows
 * come in at the end, and what is below stays still while the pointer or
 * focus is there.
 */
export function AskingSection({ requests, workers, turnedAway }: { requests: readonly JoinRequest[]; workers: readonly Worker[]; turnedAway?: readonly TurnedAway[] }) {
  const now = useNow(30_000)
  const { slots, answer, arrived } = useAskingSlots(requests, { workers, turnedAway }, now)
  const [freed, setFreed] = useState<TurnedAway[]>([])
  const holds = holdsListed(turnedAway, slots, now).filter((h) => !freed.some((f) => f.id === h.id))
  const ref = useRef<HTMLDivElement>(null)
  useKeepBelowStill(ref)
  const asking = slots.filter((x) => x.state === 'asking').length
  return (
    <>
      <p role="status" className="sr-only">{arrived}</p>
      <div ref={ref} className="space-y-6 empty:hidden">
        {slots.length > 0 && (
          <Section title={asking ? askingTitle(asking) : 'Machines that asked to help'}>
            <AskingList slots={slots} now={now} workers={workers} onAnswered={answer} />
            <p className="mt-2.5 text-[13px] text-neutral-400">{ASKING_NOTE}</p>
          </Section>
        )}
        {(holds.length > 0 || freed.length > 0) && (
          <Section title="Turned away">
            <Card>
              {holds.map((h) => <HoldRow key={h.id} hold={h} now={now} onFreed={() => setFreed((f) => [...f, h])} />)}
              {freed.map((h) => <AskingLine key={h.id} slot={{ request: { id: h.id, name: h.name, address: h.address, askedAt: '', expiresAt: '', install: '', system: { os: '', arch: '' } }, state: 'let-ask' }} />)}
            </Card>
            <p className="mt-2.5 text-[13px] text-neutral-400">{HOLDS_NOTE}</p>
          </Section>
        )}
      </div>
    </>
  )
}

/** The rows and lines of the machines that asked, in a card: on Transcoding, and in Add a worker when several asked. */
export function AskingList({ slots, now, workers, onAnswered }: { slots: readonly AskingSlot[]; now: number; workers?: readonly Worker[]; onAnswered: (id: string, a: AskingAnswer) => void }) {
  return (
    <Card>
      {foldStopped(slots).map((x) => (x.state === 'folded'
        ? <FoldedLine key="folded" count={x.count} />
        : x.state === 'asking'
          ? <AskingRow key={x.request.id} request={x.request} now={now} workers={workers}
            onApproved={(w) => onAnswered(x.request.id, { kind: 'approved', worker: w.name })}
            onTurnedAway={() => onAnswered(x.request.id, { kind: 'turned-away' })} />
          : <AskingLine key={x.request.id} slot={x} onLetAsk={() => onAnswered(x.request.id, { kind: 'let-ask' })} />))}
    </Card>
  )
}

/** The older machines that stopped asking, as one line. */
function FoldedLine({ count }: { count: number }) {
  return (
    <div className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
      <span aria-hidden="true" className="grid size-10 shrink-0 place-items-center rounded-lg bg-surface-2 text-neutral-400"><Icon name="info" size={20} /></span>
      <p className="min-w-0 flex-1 self-center text-sm text-neutral-400">{foldedWords(count)}</p>
    </div>
  )
}

/**
 * Where a row was: what became of the machine. A turn-away offers Undo
 * (Let it ask again, when someone else turned it away) while its hold
 * lasts. Focus that was in the row comes here, so a keyboard and a screen
 * reader hear what happened.
 */
export function AskingLine({ slot, onLetAsk }: { slot: Exclude<AskingSlot, { state: 'asking' }>; onLetAsk?: () => void }) {
  const qc = useQueryClient()
  const ref = useRef<HTMLHeadingElement>(null)
  const words = askingSlotWords(slot)
  const letAsk = useMutation({ mutationFn: () => letAskAgain(slot.request.id), onSuccess: onLetAsk, onSettled: () => invalidateWorkers(qc) })
  useEffect(() => {
    forgetTypedCode(slot.request.id)
    // Only the line of a row that held focus takes it, where the row was, so nothing scrolls.
    const now = document.activeElement
    if (tookFocus(slot.request.id) && (!now || now === document.body || !now.isConnected)) ref.current?.focus({ preventScroll: true })
  }, [slot.request.id])
  const stated = [slot.request.name, slot.state === 'approved' ? slot.worker : null]
  return (
    <div className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
      <span aria-hidden="true" className={`grid size-10 shrink-0 place-items-center rounded-lg bg-surface-2 ${words.tone === 'ok' ? 'text-accent' : 'text-neutral-400'}`}>
        <Icon name={words.tone === 'ok' ? 'check' : 'info'} size={20} />
      </span>
      <div className="min-w-0 flex-1">
        <h4 ref={ref} tabIndex={-1} className={`${nameClamp} font-semibold outline-none`}><Stated text={words.title} stated={stated} /></h4>
        <p className="mt-0.5 text-sm text-neutral-400">
          {words.body}
          {slot.state === 'approved' && <> <HrefLink href={settingsHref('transcoding', 'workers', slot.worker)} className="text-neutral-100 underline">Open its page</HrefLink></>}
        </p>
        {slot.state === 'turned-away' && (
          <div className="mt-2.5">
            <Button small busy={letAsk.isPending} onClick={() => letAsk.mutate()}>{slot.state === 'turned-away' && slot.here ? 'Undo' : 'Let it ask again'}</Button>
          </div>
        )}
        {letAsk.isError && <p role="alert" className="mt-2 text-sm text-red-300">{sentence(errorText(letAsk.error, 'It couldn’t be let ask again. Try again.'))}</p>}
      </div>
    </div>
  )
}

/** A machine turned away whose hold lasts: where from, until when, and Let it ask again. */
function HoldRow({ hold: h, now, onFreed }: { hold: TurnedAway; now: number; onFreed: () => void }) {
  const qc = useQueryClient()
  const line = holdLine(h, new Date(now))
  const letAsk = useMutation({ mutationFn: () => letAskAgain(h.id), onSuccess: onFreed, onSettled: () => invalidateWorkers(qc) })
  return (
    <div className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
      <MachineIcon worker />
      <div className="min-w-0 flex-1">
        <MachineName name={h.name} className="font-semibold" />
        <p className="mt-0.5 text-sm break-words text-neutral-400">
          {line.what && <><bdi>{line.what}</bdi> · </>}
          {line.what ? 'from' : 'From'} <span className="font-mono text-[0.95em]">{h.address}</span> · {line.until}
        </p>
        <div className="mt-2.5"><Button small busy={letAsk.isPending} onClick={() => letAsk.mutate()}>Let it ask again</Button></div>
        {letAsk.isError && <p role="alert" className="mt-2 text-sm text-red-300">{sentence(errorText(letAsk.error, 'It couldn’t be let ask again. Try again.'))}</p>}
      </div>
    </div>
  )
}

/** One machine asking: Approve… asks for its code in the row, or Turn away. */
export function AskingRow({ request: r, now, workers, onApproved, onTurnedAway }: { request: JoinRequest; now: number; workers?: readonly Worker[]; onApproved: (w: Worker) => void; onTurnedAway: () => void }) {
  const [typed, setTyped] = useTypedCode(r.id)
  const answer = useAnswerRequest(r, {
    approved: (w) => { setTyped(null); onApproved(w) },
    turnedAway: () => { setTyped(null); onTurnedAway() },
  })
  const { ref: opener, back } = useFocusBack<HTMLButtonElement>()
  const cancel = () => { setTyped(null); answer.clearCodeError(); back() }
  return (
    <AskingMachine
      request={r}
      asked={askedAgo(r.askedAt, now)}
      actions={typed === null && <>
        <Button ref={opener} small variant="primary" disabled={answer.busy} onClick={() => setTyped('')}>Approve…</Button>
        <Button small busy={answer.turnAway.isPending} disabled={answer.busy} onClick={() => answer.turnAway.mutate()}>Turn away</Button>
      </>}
    >
      <NameLikeNote request={r} workers={workers} />
      {typed !== null && (
        <div className="mt-3" onKeyDown={(e) => { if (e.key === 'Escape' && !answer.busy) { e.preventDefault(); cancel() } }}>
          <CodeField request={r} value={typed} onChange={setTyped} onEnter={() => answer.approveWith(typed)} error={answer.codeError} errorAt={answer.codeErrorAt} autoFocus beside={<>
            <Button small variant="primary" guarded busy={answer.approve.isPending} busyLabel="Approving…" disabled={answer.busy} onClick={() => answer.approveWith(typed)}>Approve</Button>
            <Button small disabled={answer.busy} onClick={cancel}>Cancel</Button>
          </>} />
        </div>
      )}
      {answer.error && <p role="alert" className="mt-2 text-sm text-red-300">{answer.error}</p>}
    </AskingMachine>
  )
}
