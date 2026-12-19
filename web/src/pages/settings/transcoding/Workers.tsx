import { Fragment, useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { problemOf } from '../../../api/problems'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { invalidateWorkers, revokeWorkerKey, setWorkerPlacement, type JoinRequest, type Placement, type Worker, type WorkerKey, type WorkersHub } from '../../../api/workers'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, Choice, Field, fieldInput, HrefLink, ItemRow, Message, Pill, SaveNote, Section, Spinner } from '../../../components/settings/Frame'
import { errorText, useGo, useInstantSave } from '../../../components/settings/hooks'
import { Icon, OpensElsewhere } from '../../../components/Icon'
import { MachineIcon, MachineLoad } from '../../../components/MachineLoad'
import { machineRow } from '../../../components/machineRow'
import { useNow } from '../../../components/useNow'
import { statedParts } from '../../../lib/stated'
import { useAnswerRequest } from './useAnswerRequest'
import { settingsHref } from '../../../lib/settingsRoutes'
import {
  ASKING_NOTE, askedAgo, askedFromWords, askingTitle, codeFieldWords, CONFIGURED_KEY, hubStatus, isApp, keyLine, PLACEMENT_CONFIGURED, PLACEMENTS, placementSaved, revokeWords, systemWords,
  nameLike, nameLikeWords, turnedAwayWords, WORKERS_GUIDE, workerLine, workerPill, workerProblemWords,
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
  if (status.tone === 'err') {
    return (
      <Message tone="err" title={status.title} actions={status.fix && <Button small busy={fix.isPending} onClick={() => fix.mutate()}>{status.fix}</Button>}>
        {status.body}
        {fix.isError && <span className="mt-1.5 block text-red-200">{errorText(fix.error)}</span>}
      </Message>
    )
  }
  return <Message tone={status.tone} title={status.title}>{status.body}</Message>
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
  return statedParts(text, stated).map((p, i) => (p.stated ? <bdi key={i}>{p.text}</bdi> : <Fragment key={i}>{p.text}</Fragment>))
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
export function CodeField({ request, value, onChange, onEnter, error, autoFocus, beside }: {
  request: JoinRequest
  value: string
  onChange: (typed: string) => void
  onEnter: () => void
  error?: string
  autoFocus?: boolean
  beside?: ReactNode
}) {
  const words = codeFieldWords(request)
  return (
    <Field label={<Stated text={words.label} stated={[request.name]} />} hint={words.hint} error={error && <Stated text={error} stated={[request.name]} />}>
      {(field) => (
        <div className="flex flex-wrap items-center gap-2">
          <input {...field} value={value} onChange={(e) => onChange(e.target.value.toUpperCase().replace(/[\s-]/g, '').slice(0, 4))} autoFocus={autoFocus}
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); onEnter() } }}
            autoComplete="off" autoCapitalize="characters" autoCorrect="off" spellCheck={false} enterKeyHint="go" inputMode="text"
            className={`${fieldInput} max-w-[6.5rem] font-mono tracking-[0.35em] uppercase`} />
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
  return (
    <div className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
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

/** Transcoding's list of machines asking, above the machines that convert; what was just answered stays said here. */
export function AskingSection({ requests, workers }: { requests: readonly JoinRequest[]; workers: readonly Worker[] }) {
  const now = useNow(30_000)
  const [said, setSaid] = useState<{ tone: 'ok' | 'info'; title: ReactNode; body: ReactNode } | null>(null)
  if (!requests.length && !said) return null
  return (
    <Section title={requests.length ? askingTitle(requests.length) : 'Machines asking to help'}>
      {said && <Message tone={said.tone} className="mb-3" title={said.title}>{said.body}</Message>}
      {requests.length > 0 && (
        <>
          <Card>
            {requests.map((r) => (
              <AskingRow key={r.id} request={r} now={now} workers={workers}
                onApproved={(w) => setSaid({
                  tone: 'ok', title: <Stated text={`${w.name} is approved`} stated={[w.name]} />,
                  body: <>It tests what it converts with, about a minute, then takes plays. <HrefLink href={settingsHref('transcoding', 'workers', w.name)} className="text-neutral-100 underline">Open its page</HrefLink></>,
                })}
                onTurnedAway={() => {
                  const words = turnedAwayWords(r)
                  setSaid({ tone: 'info', title: <Stated text={words.title} stated={[r.name]} />, body: words.lede })
                }} />
            ))}
          </Card>
          <p className="mt-2.5 text-[13px] text-neutral-400">{ASKING_NOTE}</p>
        </>
      )}
    </Section>
  )
}

/** One machine asking: Approve… asks for its code in the row, or Turn away. */
export function AskingRow({ request: r, now, workers, onApproved, onTurnedAway }: { request: JoinRequest; now: number; workers?: readonly Worker[]; onApproved: (w: Worker) => void; onTurnedAway: () => void }) {
  const answer = useAnswerRequest(r, { approved: onApproved, turnedAway: onTurnedAway })
  const [typed, setTyped] = useState<string | null>(null)
  const cancel = () => { setTyped(null); answer.clearCodeError() }
  return (
    <AskingMachine
      request={r}
      asked={askedAgo(r.askedAt, now)}
      actions={typed === null && <>
        <Button small variant="primary" disabled={answer.busy} onClick={() => setTyped('')}>Approve…</Button>
        <Button small busy={answer.turnAway.isPending} disabled={answer.busy} onClick={() => answer.turnAway.mutate()}>Turn away</Button>
      </>}
    >
      <NameLikeNote request={r} workers={workers} />
      {typed !== null && (
        <div className="mt-3" onKeyDown={(e) => { if (e.key === 'Escape' && !answer.busy) { e.preventDefault(); cancel() } }}>
          <CodeField request={r} value={typed} onChange={setTyped} onEnter={() => answer.approveWith(typed)} error={answer.codeError} autoFocus beside={<>
            <Button small variant="primary" guarded busy={answer.approve.isPending} busyLabel="Approving…" disabled={answer.busy} onClick={() => answer.approveWith(typed)}>Approve</Button>
            <Button small disabled={answer.busy} onClick={cancel}>Cancel</Button>
          </>} />
        </div>
      )}
      {answer.error && <p role="alert" className="mt-2 text-sm text-red-300">{answer.error}</p>}
    </AskingMachine>
  )
}
