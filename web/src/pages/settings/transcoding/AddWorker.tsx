import { Fragment, useEffect, useId, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { ApiError } from '../../../api/client'
import { problemOf } from '../../../api/problems'
import { librariesQuery, serverQuery } from '../../../api/queries'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { makeWorkerKey, testWorker, updateWorker, WORKERS_KEY, WORKERS_LOOK_EVERY_MS, workerQuery, workersHubLookingQuery, workersHubQuery, writeWorkerFile, type JoinRequest, type Worker, type WorkerFileRequest, type WorkersHub } from '../../../api/workers'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { FlowFrame } from '../../../components/settings/Flow'
import { Button, Card, Choice, Field, fieldInput, HrefLink, LoadingRows, Message, Outcome, Pill, Spinner } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { DoneTick, Icon, OpensElsewhere } from '../../../components/Icon'
import { useNow } from '../../../components/useNow'
import { plural } from '../../../lib/format'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import {
  ADD_STEPS, addStep, appDownload, approvedWords, approveStepWords, arrived, askedAtWords, askingFrom, checkDraft, chooseStart, DOCKER_GPUS, dockerLine, draftChanged, fileRequest, GPU_CHOICES,
  gpuFault, gpuHint, JOIN_PLACES, JOIN_STEPS, joinedWords, joinPrintout, joinsWithKey, joinReadyWords, joinStep, makeKeyRefusal, placeGpuHint, readyWords, sameRequest, sameResults, seenIn,
  keptJoin, LOOKING_WORDS, placeOf, readyGoneWords, startDraft, versionWords, WORKERS_GUIDE, startWords, takesPlays, WAIT_BEFORE_REASONS_MS, waitedWords, waitingFor, waitingReasons, waitingWhy, workerChecks, workerPagePoll, workerPill,
  type AddDraft, type AskingAnswer, type KeptJoin, type AskingSlot, type Check, type DockerGpu, type DraftErrors, type HeldKey, type JoinPlace, type Seen,
} from '../../../lib/workers'
import { listed } from '../../../lib/wording'
import { useAnswerRequest } from './useAnswerRequest'
import { useEventsDown } from '../../../api/events'
import { thisComputer } from '../../../lib/getApp'
import { useAskingSlots, useTypedCode } from './asking'
import { AskingList, AskingMachine, CodeField, MachineName, NameLikeNote, nameClamp, Stated } from './Workers'
import { useSettingsAccess } from '../shared'

const hubHref = settingsHref('transcoding')
const KEPT_JOIN = 'wmm.addWorker'
const base = settingsHref('transcoding', 'workers', 'add')
const href = (step: string) => settingsHref('transcoding', 'workers', 'add', step)
const crumbs = settingsCrumbs('transcoding', { label: 'Add a worker' })
const frame = (current: string) => ({ tab: 'transcoding' as const, crumbs, steps: ADD_STEPS, current, stepHref: href })
const joinFrame = (current: string) => ({ tab: 'transcoding' as const, crumbs, steps: JOIN_STEPS, current, stepHref: href })

/**
 * Add a worker. A machine of its own (a Mac, a PC, Linux, Docker) runs:
 * where it runs, start it, approve it (the approval makes its key, so it
 * asks for the password away from home), ready. The start step waits for the
 * machine to ask, learning of it from the server's events, and moves on by
 * itself. A cluster keeps its key in a file: where it runs (a draft until
 * the key is made), the file with the key, the workers as they join, and
 * what changed. That key lives in this page while the steps are open, so
 * Back shows the file again and never makes or loses a key; after Exit it
 * can't be shown again.
 */
export function AddWorkerFlow({ step }: { step?: string }) {
  const { admin } = useSettingsAccess()
  // Members, and admins the gate shuts out, get the frame's own words and no request.
  if (!admin) return <FlowFrame {...joinFrame('where')} title="Add a worker" />
  return <AddWorkerSteps step={step} />
}

/** The library's folders on this server, each once. */
function libraryFolders(items: readonly { path: string; folders?: readonly { path: string }[] }[] | undefined): string[] {
  return [...new Set((items ?? []).flatMap((l) => (l.folders?.length ? l.folders.map((f) => f.path) : [l.path])))]
}

/** Marks the hub's reply out of date without asking again: the page that shows it next reads it. */
function staleWorkers(qc: QueryClient) {
  return qc.invalidateQueries({ queryKey: WORKERS_KEY, refetchType: 'none' })
}

/** A worker the server answered for, put in the hub's reply so its row changes at once. */
function putWorker(qc: QueryClient, w: Worker) {
  qc.setQueryData<WorkersHub>(workersHubQuery.queryKey, (hub) => hub && { ...hub, workers: hub.workers.map((x) => (x.name === w.name ? w : x)) })
}

export type Finished = { ready: string[]; waiting: Pick<Worker, 'name' | 'state'>[] }

function AddWorkerSteps({ step }: { step?: string }) {
  const go = useGo()
  // What the Transcoding page already read: no new request when the flow is
  // opened from there. A workers.changed event reads it again while it shows.
  // While the server's events are out of reach, Start it and Ready look for themselves.
  const down = useEventsDown()
  const hubQuery = useQuery({ ...workersHubQuery, staleTime: Infinity, refetchInterval: down && (step === 'start' || step === 'ready') ? WORKERS_LOOK_EVERY_MS : false })
  const libraries = useQuery({ ...librariesQuery, staleTime: Infinity })
  const hub = hubQuery.data
  // A reload of the tab stays on its step: where it runs and what it saw are
  // kept for the tab, never a key. Opened afresh (no step), it starts afresh.
  const [kept] = useState(() => (step && typeof sessionStorage !== 'undefined' ? keptJoin(sessionStorage.getItem(KEPT_JOIN)) : null))
  const [place, setPlace] = useState<JoinPlace | null>(kept?.place ?? null)
  // Opened afresh on a Mac or a PC, that is the likeliest machine to add,
  // so Where it runs shows it chosen, and going on chooses it; anywhere
  // else nothing is, and Next says to choose.
  const [guess] = useState(thisComputer)
  const [first, setFirst] = useState<AddDraft | null>(null)
  const [draft, setDraft] = useState<AddDraft | null>(null)
  const [held, setHeld] = useState<HeldKey | null>(null)
  const [lookingSince, setLookingSince] = useState<number | null>(null)
  const [finished, setFinished] = useState<Finished | null>(null)
  // The machines and requests there when Start it opened: it moves on only for what comes after.
  const [seen, setSeen] = useState<Seen | null>(kept?.seen ?? null)
  const [approved, setApproved] = useState<string | null>(kept?.approved ?? null)
  const [dockerGpu, setDockerGpu] = useState<DockerGpu>(kept?.dockerGpu ?? 'dri')
  useEffect(() => {
    const k: KeptJoin = { place, seen, approved, dockerGpu }
    try { sessionStorage.setItem(KEPT_JOIN, JSON.stringify(k)) } catch { /* private mode: a reload starts afresh */ }
  }, [place, seen, approved, dockerGpu])
  // Left (Done, Exit, the breadcrumb, Finish later): nothing is kept. A
  // reload never gets here, so it stays on its step.
  useEffect(() => () => {
    try { sessionStorage.removeItem(KEPT_JOIN) } catch { /* nothing kept */ }
  }, [])
  // Ready, opened again for a worker removed or renamed since: back to Start it, which says so.
  const [goneName, setGoneName] = useState<string | null>(null)
  if (hub && !draft) {
    const d = startDraft(hub)
    setFirst(d)
    setDraft(d)
  }
  // A cluster and Compose join with a key in their file; every other place asks and is approved.
  const kube = joinsWithKey(place)
  const mine = held && hub ? hub.workers.filter((w) => w.keyId === held.info.id) : []
  const ready = finished ? Math.max(1, finished.ready.length) : mine.filter(takesPlays).length
  const asking = place && hub ? askingFrom(place, hub.requests) : []
  // The machines of that kind that asked: one that is answered or goes
  // leaves a line on Approve it, which stays there to say so.
  const answering = useAskingSlots(asking, hub)
  const slots = place ? answering.slots.filter((x) => placeOf(x.request.install, x.request.system?.os) === place) : []
  const arrival = !kube && place && hub && seen ? arrived(place, hub, seen) : {}
  const current = kube ? addStep(step, !!held, ready) : joinStep(step, { chosen: !!place, asked: asking.length > 0 || (step === 'approve' && slots.length > 0), approved: !!approved || !!arrival.worker })
  useEffect(() => {
    if (!hubQuery.isPending && current.key !== step) go(href(current.key), { replace: true })
  }, [hubQuery.isPending, current.key, step, go])
  // What arrives while Start it waits moves the page on, once each: a
  // request to approve, or a machine already approved on itself. A request
  // is seen from then on, so Back to Start it lists it there instead.
  const arrivedWorker = arrival.worker?.name
  const arrivedRequest = arrival.request?.id
  const arrivalKey = arrivedWorker ? `ready ${arrivedWorker}` : arrivedRequest && step === 'start' ? `approve ${arrivedRequest}` : null
  const [movedFor, setMovedFor] = useState<string | null>(null)
  if (arrivalKey && arrivalKey !== movedFor) {
    setMovedFor(arrivalKey)
    if (arrivedWorker) setApproved((a) => a ?? arrivedWorker)
    else if (arrivedRequest) setSeen((s) => s && { ...s, requests: [...s.requests, arrivedRequest] })
  }
  useEffect(() => {
    if (movedFor) go(href(movedFor.split(' ')[0]))
  }, [movedFor, go])

  if (hubQuery.isError) {
    return (
      <FlowFrame {...joinFrame(current.key)} title="Add a worker" back={{ label: 'Back to Transcoding', href: hubHref }}>
        <Message tone="err" title="Couldn’t read this server’s workers" actions={<Button small onClick={() => void hubQuery.refetch()}>Try again</Button>}>
          {errorText(hubQuery.error, 'Nothing was made. Check your connection, then try again.')}
        </Message>
      </FlowFrame>
    )
  }
  if (!hub || !draft || !first || current.key !== step) return <FlowFrame {...(kube ? frame : joinFrame)(current.key)} title="Add a worker"><LoadingRows rows={3} /></FlowFrame>
  const folders = libraryFolders(libraries.data?.items)
  if (!kube && place) {
    switch (current.key) {
      case 'start':
        return <JoinStartStep place={place} hub={hub} waiting={asking} dockerGpu={dockerGpu} onDockerGpu={setDockerGpu} looking={down ? { busy: hubQuery.isFetching, again: () => void hubQuery.refetch() } : undefined} gone={goneName}
          onPlace={(p) => {
            setPlace(p)
            setSeen(seenIn(hub))
          }} />
      case 'approve':
        return <ApproveStep place={place} slots={slots} workers={hub.workers}
          onAnswered={(id, a) => {
            answering.answer(id, a)
            if (a.kind === 'approved') {
              setApproved(a.worker)
              go(href('ready'))
            }
          }} />
      case 'ready':
        return <JoinReadyStep name={approved ?? arrivedWorker!} place={place} hub={hub} down={down}
          onGone={(name) => {
            setGoneName(name)
            setApproved(null)
            setSeen(seenIn(hub))
            go(href('start'), { replace: true })
          }} />
    }
  }
  if (kube) {
    switch (current.key) {
      case 'start':
        return <StartStep held={held!} hub={hub} draft={draft} onDraft={setDraft} onHeld={setHeld} folders={folders} />
      case 'check':
        return (
          <CheckStep
            held={held!}
            since={lookingSince}
            onLooking={setLookingSince}
            onFinish={(f) => {
              setFinished(f)
              go(href('ready'))
            }}
          />
        )
      case 'ready':
        return <ReadyStep held={held!} hub={hub} finished={finished ?? { ready: mine.filter(takesPlays).map((w) => w.name), waiting: mine.filter((w) => !takesPlays(w)) }} />
    }
  }
  return (
    <WhereStep hub={hub} place={place ?? guess} draft={draft} first={first} folders={folders} held={held}
      onPlace={(p) => {
        setPlace(p)
        if (p === 'kubernetes') setDraft((d) => (d ? { ...chooseStart(d, 'kubernetes', hub.keys), compose: false } : d))
        if (p === 'compose') setDraft((d) => (d ? { ...chooseStart(d, 'docker', hub.keys), compose: true } : d))
      }}
      onStart={() => {
        if (!place) setPlace(guess)
        setSeen(seenIn(hub))
        go(href('start'))
      }}
      onChange={(patch) => setDraft((d) => (d ? { ...d, ...patch } : d))} onHeld={setHeld} />
  )
}

// ---------------------------------------------------------------- step 1

export function WhereStep({ hub, place, draft: d, first, folders, held, onPlace, onStart, onChange: change, onHeld }: {
  hub: WorkersHub
  place: JoinPlace | null
  draft: AddDraft
  first: AddDraft
  folders: string[]
  held: HeldKey | null
  onPlace: (p: JoinPlace) => void
  onStart: () => void
  onChange: (patch: Partial<AddDraft>) => void
  onHeld: (h: HeldKey) => void
}) {
  const go = useGo()
  const qc = useQueryClient()
  const [errors, setErrors] = useState<DraftErrors>({})
  const [refusal, setRefusal] = useState<string | null>(null)
  // A field's problem goes once the field is changed.
  const onChange = (patch: Partial<AddDraft>) => {
    change(patch)
    if ('server' in patch || 'name' in patch) setErrors((e) => ({ server: 'server' in patch ? undefined : e.server, name: 'name' in patch ? undefined : e.name }))
  }
  const refused = (error: unknown) => {
    if (!visibleConfirmationError(error)) return
    const r = makeKeyRefusal(problemOf(error), errorText(error))
    if (r.field) setErrors({ [r.field]: r.text })
    else setRefusal(r.text)
  }
  const make = useMutation({
    mutationFn: (request: WorkerFileRequest) => makeWorkerKey({ ...request, name: d.name.trim() }),
    onSuccess: async (made, request) => {
      onHeld({ key: made.key, info: made.info, file: made.file, request })
      await staleWorkers(qc)
      go(href('start'))
    },
    onError: refused,
  })
  const rewrite = useMutation({
    mutationFn: (request: WorkerFileRequest) => writeWorkerFile(held!.key, request),
    onSuccess: (file, request) => {
      onHeld({ ...held!, file, request })
      go(href('start'))
    },
    onError: refused,
  })
  const submit = () => {
    const found = checkDraft(d)
    setErrors(found)
    setRefusal(null)
    if (found.server || found.name) return
    const request = fileRequest(d, folders)
    if (!held) make.mutate(request)
    else if (sameRequest(request, held.request)) go(href('start'))
    else rewrite.mutate(request)
  }
  const kube = joinsWithKey(place)
  const busy = make.isPending || rewrite.isPending
  const next = kube
    ? held ? { label: 'Show the setup', busy, onClick: submit, onward: true } : { label: 'Make the key and show the setup', guarded: true, busy, busyLabel: 'Making the key…', onClick: submit }
    : { label: 'Show how to start it', onClick: onStart, onward: true, disabled: !place, reason: 'Choose where it runs.' }
  return (
    <FlowFrame
      {...(kube ? frame : joinFrame)('where')}
      title="Where will the worker run?"
      lede="Any machine on this network can help convert video. You start it there and approve it once."
      next={next}
      help={kube ? (
        <>
          <h4>What a worker needs</h4>
          <p>The same version as this server, {versionWords(hub.version)}, and a way to reach it. No database, no library of its own and no open port.</p>
          <h4>What it is given</h4>
          <p>Only the file it is converting, for as long as it converts it. A worker can’t browse the library or sign in as anyone.</p>
          <h4>One key, many workers</h4>
          <p>Every machine started with this key joins by itself, so a cluster, or containers started from one Compose file, need one.</p>
          <h4>People still connect to this server</h4>
          <p>A worker sends what it converts back here, and this server sends it on.</p>
        </>
      ) : (
        <>
          <h4>Approved once</h4>
          <p>A machine asks to join and shows a short code. An admin approves it once, on the machine or here, and it gets a key of its own. A cluster gets a key in its file instead, so new pods join without anyone approving them.</p>
          <h4>No server on it</h4>
          <p>A worker keeps no library, accounts or database, and people never connect to it.</p>
          <h4>Your library</h4>
          <p>A worker with your library drives at this server’s paths reads them itself. Otherwise it reads each file through this server.</p>
        </>
      )}
    >
      {kube && <LeaveCheck when={!held && draftChanged(d, first)} what="Nothing here is saved yet, and no key was made." within={base} />}
      {held && (
        <Message tone="info" className="mb-5" title={`The key ${held.info.name} is made`}>
          Going back doesn’t undo it. Change how the worker starts and the file is written again for the same key.
        </Message>
      )}
      <fieldset>
        <legend className="text-sm font-semibold">Where it runs</legend>
        <div className="mt-2 grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3 [&>label]:mt-0">
          {JOIN_PLACES.map((c) => (
            <Choice key={c.value} name="worker-place" value={c.value} checked={place === c.value} disabled={!!held && !joinsWithKey(c.value)} onChange={() => onPlace(c.value)} title={c.title}>{c.detail}</Choice>
          ))}
        </div>
      </fieldset>
      {kube && <>
      <fieldset className="mt-5">
        <legend className="text-sm font-semibold">Its GPU</legend>
        <div className="mt-2 grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4 [&>label]:mt-0">
          {GPU_CHOICES.map((c) => (
            <Choice key={c.value} name="worker-gpu" value={c.value} checked={d.gpu === c.value} onChange={() => onChange({ gpu: c.value })} title={c.title}>{c.detail}</Choice>
          ))}
        </div>
      </fieldset>
      <div className="mt-5">
        <Field
          label="Address the worker uses to reach this server"
          hint={place === 'kubernetes' ? 'From inside a cluster this is usually the server’s Service name. It has to be an address on your own network.' : 'This server’s address as the worker’s machine reaches it. It has to be an address on your own network.'}
          error={errors.server}
        >
          {(props) => <input {...props} className={`${fieldInput} font-mono`} value={d.server} onChange={(e) => onChange({ server: e.target.value })} inputMode="url" autoComplete="off" spellCheck={false} placeholder="http://192.0.2.10:27587" />}
        </Field>
        {hub.addresses.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-2 text-[13px] text-neutral-400">
            <span>This server’s addresses:</span>
            {hub.addresses.map((a) => (
              <button key={a} type="button" onClick={() => onChange({ server: a })} aria-pressed={d.server.trim() === a}
                className={`min-h-[36px] rounded-md border px-2.5 font-mono text-[12.5px] ${d.server.trim() === a ? 'border-accent text-neutral-100' : 'border-line-2 text-neutral-300 hover:bg-surface-2'}`}>
                {a}
              </button>
            ))}
          </div>
        )}
        <Field
          label="Name for its key"
          hint={held ? `The key is made, so its name stays ${held.info.name}.` : 'The key lets machines join. The name tells you later which ones joined with it.'}
          error={errors.name}
        >
          {(props) => <input {...props} className={fieldInput} value={held ? held.info.name : d.name} disabled={!!held} maxLength={64} onChange={(e) => onChange({ name: e.target.value, named: true })} autoComplete="off" />}
        </Field>
      </div>
      <div className="mt-5">
        <Choice type="checkbox" name="worker-library" checked={d.library} onChange={(on) => onChange({ library: on })} title="The worker can open the library folders itself">
          Faster for large files: you give the worker your media at the same paths as this server. Leave it off and the worker reads each file through this server, with nothing to mount.
        </Choice>
        {d.library && <FolderPaths folders={folders} paths={d.paths} onChange={(paths) => onChange({ paths })} />}
      </div>
      </>}
      {refusal && <Message tone="err" className="mt-5" focus title={held ? 'Couldn’t write the file again' : 'Couldn’t make the key'}>{refusal} {held ? 'The key and its file are as they were.' : 'No key was made.'}</Message>}
    </FlowFrame>
  )
}

/** Where the worker has each library folder: blank where it is at the same path. */
function FolderPaths({ folders, paths, onChange }: { folders: string[]; paths: Record<string, string>; onChange: (paths: Record<string, string>) => void }) {
  if (!folders.length) return <p className="mt-2.5 text-[13px] text-neutral-400">This server has no library folders yet. Add a library first, or leave this off.</p>
  return (
    <div className="mt-3 rounded-[10px] border border-line bg-surface p-3.5">
      <p className="text-[13px] text-neutral-400">Where the worker has each folder. Leave it blank where the worker has it at the same path. A folder it can’t find it reads through this server.</p>
      <div className="mt-1">
        {folders.map((f) => (
          <Field key={f} label={<span className="font-mono text-[13px] font-medium">{f}</span>}>
            {(props) => <input {...props} aria-label={`Where the worker has ${f}`} className={`${fieldInput} font-mono`} value={paths[f] ?? ''} placeholder="At the same path" autoComplete="off" spellCheck={false}
              onChange={(e) => onChange({ ...paths, [f]: e.target.value })} />}
          </Field>
        ))}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- step 2

/** Copies to the clipboard, where the browser offers one (an https address, or this computer). */
function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  if (typeof navigator === 'undefined' || !navigator.clipboard) return null
  return (
    <Button small onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true), () => setCopied(false))}>
      {copied ? <><DoneTick />Copied</> : label}
    </Button>
  )
}

function download(name: string, content: string) {
  const url = URL.createObjectURL(new Blob([content], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** The file's text with the key, the server's address and the image marked, as a reader looks for them. */
function marked(content: string, marks: readonly string[]): ReactNode[] {
  const found = marks.filter(Boolean).map((m) => m.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  if (!found.length) return [content]
  return content.split(new RegExp(`(${found.join('|')})`, 'g')).map((part, i) => (i % 2 ? <b key={i} className="font-medium text-accent">{part}</b> : part))
}

/**
 * A one-line command that wraps between its words: a browser would break
 * `--network` after its dashes. Each word is a box no wider than the line,
 * so only a word longer than the line (the image's name on a phone) breaks.
 * The text is the server's, so selecting it copies the line as it is.
 */
function WholeWords({ text }: { text: string }) {
  return text.split(' ').map((word, i) => <Fragment key={i}>{i > 0 && ' '}<span className="inline-block max-w-full [overflow-wrap:anywhere]">{word}</span></Fragment>)
}

const codeBox = 'mt-3 min-w-0 overflow-hidden rounded-[10px] border border-line bg-ground'
const codeHead = 'flex flex-wrap items-center gap-x-2.5 gap-y-1.5 border-b border-line py-1.5 pr-2 pl-3.5 text-[13px] text-neutral-400'
const codePre = 'overflow-x-auto p-3.5 font-mono text-[12.5px] leading-relaxed whitespace-pre text-neutral-300'

export function StartStep({ held, hub, draft, onDraft, onHeld, folders }: { held: HeldKey; hub: WorkersHub; draft: AddDraft; onDraft: (d: AddDraft) => void; onHeld: (h: HeldKey) => void; folders: string[] }) {
  const rewrite = useMutation({
    mutationFn: (change: Partial<AddDraft>) => {
      const next = { ...draft, ...change }
      return writeWorkerFile(held.key, fileRequest(next, folders)).then((file) => ({ file, next }))
    },
    onSuccess: ({ file, next }) => {
      onDraft(next)
      onHeld({ ...held, file, request: fileRequest(next, folders) })
    },
  })
  const req = held.request
  const words = startWords(req)
  const kube = req.how === 'kubernetes' || req.how === 'kubernetes-dri'
  const vendor = { intel: 'Intel’s', amd: 'AMD’s', nvidia: 'NVIDIA’s', none: '' }[req.gpu]
  const switchTo = (label: string, change: Partial<AddDraft>) => (
    <button type="button" disabled={rewrite.isPending} onClick={() => rewrite.mutate(change)} className="text-left text-neutral-200 underline hover:text-neutral-100 disabled:opacity-60">{label}</button>
  )
  return (
    <FlowFrame
      {...frame('start')}
      title={words.title}
      lede={words.lede}
      back={{ label: 'Back', href: href('where') }}
      next={{ label: 'Look for the workers', href: href('check'), onward: true }}
      help={
        <>
          <h4>What the file asks for</h4>
          {req.how === 'kubernetes' && req.gpu !== 'none' && (
            <p>One GPU for each worker, through {vendor} GPU device plugin.{req.gpu !== 'nvidia' && <> {switchTo('My cluster doesn’t have the plugin', { dri: true })}</>}</p>
          )}
          {req.how === 'kubernetes-dri' && <p>The node’s GPU, through its /dev/dri, on the nodes you label for workers. {switchTo('Use the device plugin instead', { dri: false })}</p>}
          {kube && req.gpu === 'none' && <p>No GPU: a worker converts on the node’s processor once you let it on its page.</p>}
          {!kube && <p>{req.gpu === 'nvidia' ? 'The machine’s NVIDIA GPU, through NVIDIA’s container toolkit.' : req.gpu === 'none' ? 'No GPU: the worker converts on its processor once you let it on its page.' : 'The machine’s GPU, through its /dev/dri.'}</p>}
          <h4>What it leaves out</h4>
          <p>{req.library ? 'No port and no storage of its own. It is given your library folders to read, and reads any file it can’t find through this server.' : 'No media volume, no shared folder and no port. The worker reads each file through this server.'}</p>
          <h4>Each worker’s name</h4>
          <p>{kube ? 'Its node’s name, so a worker keeps its name and its settings when its pod is replaced.' : 'Its machine’s name, so it keeps its name and its settings when it starts again.'}</p>
          {kube && (
            <>
              <h4>Keeping it in git</h4>
              <p>Put the Secret in whatever holds your other secrets. The rest of the file has nothing private in it.</p>
            </>
          )}
          {req.how === 'compose' && <><h4>docker run</h4><p>A single container started with docker run asks to join instead, and is approved once: choose Docker on the first step.</p></>}
        </>
      }
    >
      <Message tone="warn" title="The key is in this file, and it is shown only now">{words.keep}</Message>
      {rewrite.isPending && <p role="status" className="mt-3 inline-flex items-center gap-1.5 text-sm text-neutral-400"><Spinner />Writing the file again…</p>}
      {rewrite.isError && <Message tone="err" className="mt-3" focus title="Couldn’t write the file again">{errorText(rewrite.error)} The file below is as it was.</Message>}
      <div className={codeBox}>
        <div className={codeHead}>
          <span className="min-w-32 flex-1 font-mono">{held.file.name}</span>
          <CopyButton text={held.file.content} />
          <Button small onClick={() => download(held.file.name, held.file.content)}><Icon name="download" size={15} />Download</Button>
        </div>
        <pre tabIndex={0} aria-label="The file, with the key in it" className={codePre}>{marked(held.file.content, [held.key, req.server, hub.image])}</pre>
      </div>
      <h3 className="mt-6 text-[15px] font-semibold">{words.then}</h3>
      <div className={codeBox}>
        <div className={codeHead}>
          <span className="min-w-32 flex-1">{words.where}</span>
          <CopyButton text={held.file.command} />
        </div>
        <pre tabIndex={0} aria-label="The command to run" className={codePre}>{held.file.command}</pre>
      </div>
    </FlowFrame>
  )
}

// ---------------------------------------------------------------- step 2, a machine of its own

/** What step 2 says for a Mac or a PC: the app, its three things, and what to do when it doesn't list this server. */
const APP_START = {
  mac: {
    who: 'Mac',
    get: 'Get WatchMyMedia for Mac',
    runs: 'Apple silicon and Intel',
    open: (server: string) => `Then pick ${server}. A Mac that’s a WatchMyMedia server already: in the menu bar, WatchMyMedia › Make This Mac a Worker…`,
    sign: 'Sign in on the Mac when it asks. Or approve it here when it shows up.',
    unlisted: 'The Mac doesn’t list this server? On a network that keeps devices apart, choose Other Server… on the Mac and enter',
  },
  windows: {
    who: 'PC',
    get: 'Get WatchMyMedia for Windows',
    runs: 'Windows 11, version 25H2 or later, on an Intel or AMD PC',
    open: (server: string) => `Then pick ${server}. A PC that’s a WatchMyMedia server already: right-click its icon by the clock and choose Make this PC a worker…`,
    sign: 'Sign in in the browser when the PC asks. Or approve it here when it shows up.',
    unlisted: 'The PC doesn’t list this server? Windows may treat its network as public, which hides other devices. Make it private, or choose Enter an address… on the PC and enter',
  },
} as const

/** A numbered thing to do, as the start step lists them. */
function Numbered({ n, title, children }: { n: number; title: ReactNode; children?: ReactNode }) {
  return (
    <li className="flex items-start gap-3.5 px-4 py-3.5 sm:px-5">
      <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full border border-line-2 text-sm font-semibold text-neutral-200">{n}</span>
      <div className="min-w-0 flex-1">
        <b className="font-semibold">{title}</b>
        {children}
      </div>
    </li>
  )
}

/** The step's wait: the page moves on by itself when the machine asks. */
/** While the server's events are out of reach: the page looks every few seconds, and Look again looks now. */
type Looking = { busy: boolean; again: () => void }

function Waiting({ place, looking }: { place: JoinPlace; looking?: Looking }) {
  return (
    <Card className="mt-5">
      <div role="status">
        <CheckRow check={{ state: 'run', title: waitingFor(place), text: `${looking ? `${LOOKING_WORDS} ` : 'This page shows it here when it does. '}You can leave: the request also shows on Transcoding.` }}>
          {looking && <Button small busy={looking.busy} onClick={looking.again} className="mt-2">Look again</Button>}
        </CheckRow>
      </div>
    </Card>
  )
}

/**
 * Start it: on a Mac or a PC the app, with nothing to copy; on Linux one
 * command, in Docker one line. Then it waits for the machine to ask, and
 * moves on by itself when the server's event says one did.
 */
export function JoinStartStep({ place, hub, waiting, dockerGpu, onDockerGpu, onPlace, looking, gone }: {
  place: Exclude<JoinPlace, 'compose' | 'kubernetes'>
  hub: WorkersHub
  /** Machines of this kind that were asking already when the step opened. */
  waiting: readonly JoinRequest[]
  dockerGpu: DockerGpu
  onDockerGpu: (gpu: DockerGpu) => void
  /** Another place, chosen here: the app, for someone setting up the Mac or PC they're on. */
  onPlace: (place: 'mac' | 'windows') => void
  looking?: Looking
  /** The worker Ready was opened again for, no longer on this server by that name. */
  gone?: string | null
}) {
  const go = useGo()
  const [computer] = useState(thisComputer)
  const server = useQuery(serverQuery)
  const serverName = server.data?.name?.trim() || 'this server'
  const address = hub.addresses[0] ?? ''
  const goneWords = gone ? readyGoneWords(gone) : null
  const already = <>
    {goneWords && <Message tone="info" className="mb-5" title={<Stated text={goneWords.title} stated={[gone!]} />}>{goneWords.body}</Message>}
    {waiting.length > 0 && (
    <Message tone="info" className="mb-5" title={waiting.length === 1 ? <Stated text={`${waiting[0].name} is asking already`} stated={[waiting[0].name]} /> : `${waiting.length} machines like it are asking already`}
      actions={<Button small onClick={() => go(href('approve'))}>{waiting.length === 1 ? <span className={`${nameClamp} text-left`}>Approve <bdi>{waiting[0].name}</bdi></span> : 'Approve one'}</Button>}>
      If it’s the one you started, approve it now.
    </Message>
  )}
  </>
  const footer = { back: { label: 'Back', href: href('where') }, next: { label: 'Finish later', href: hubHref, variant: 'secondary' as const } }
  if (place === 'mac' || place === 'windows') {
    const app = APP_START[place]
    const download = appDownload(place, hub.version)
    return (
      <FlowFrame
        {...joinFrame('start')}
        {...footer}
        title={`Start it on the ${app.who}`}
        lede={`Three things, all on the ${app.who}. There’s nothing to copy.`}
        help={
          <>
            <h4>What is installed</h4>
            <p>The WatchMyMedia app, set to help convert only. No library, accounts or web page on the {app.who}.</p>
            {place === 'windows' && <><h4>Its graphics card</h4><p>It tests the NVIDIA, Intel or AMD card it finds when it joins. Nothing to choose here.</p></>}
            <h4>Keeping it going</h4>
            <p>{place === 'mac' ? 'It opens when someone logs in, and keeps the Mac awake while it’s plugged in.' : 'It starts when someone signs in, or before anyone does, as a Windows service.'} All of it changes in the app’s Settings.</p>
            <h4>Updates</h4>
            <p>When this server moves to a new release, the {app.who} installs it by itself.</p>
          </>
        }
      >
        {already}
        <Card>
          <ol className="divide-y divide-line">
            <Numbered n={1} title={app.get}>
              <p className="mt-0.5 text-[13.5px] text-neutral-400">Version {versionWords(hub.version)}, the same as this server.</p>
              <div className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
                <a href={download.href} {...(download.release ? {} : { target: '_blank', rel: 'noreferrer' })} className="btn btn-primary inline-flex min-h-[40px] items-center gap-1.5 rounded-lg px-3.5 text-sm font-semibold">
                  <Icon name="download" size={16} />Download for {place === 'mac' ? 'Mac' : 'Windows'}{!download.release && <OpensElsewhere />}
                </a>
                <span className="text-[13px] text-neutral-400">{app.runs}</span>
              </div>
            </Numbered>
            <Numbered n={2} title="Open it and choose Help my server convert video">
              <p className="mt-0.5 text-[13.5px] text-neutral-400">{app.open(serverName)}</p>
            </Numbered>
            <Numbered n={3} title="Approve it">
              <p className="mt-0.5 text-[13.5px] text-neutral-400">{app.sign}</p>
            </Numbered>
          </ol>
        </Card>
        <Waiting place={place} looking={looking} />
        {address && <p className="mt-4 text-[13.5px] text-neutral-400">{app.unlisted} <span className="font-mono text-neutral-200">{address}</span>.</p>}
      </FlowFrame>
    )
  }
  const docker = place === 'docker'
  const command = (docker ? hub.commands && dockerLine(hub.commands, dockerGpu) : hub.commands?.linux) ?? ''
  return (
    <FlowFrame
      {...joinFrame('start')}
      {...footer}
      title={docker ? 'Start it in Docker' : 'Start it on the Linux machine'}
      lede={docker ? `Run this one line on the machine with Docker. It starts the worker, which asks ${serverName} to join.` : `Run this one command there. It installs the worker and starts it, and it asks ${serverName} to join.`}
      help={
        <>
          <h4>Its GPU</h4>
          <p>{docker
            ? 'Intel and AMD GPUs reach the container through its /dev/dri, NVIDIA’s through NVIDIA’s container toolkit. It tests the GPU when it joins.'
            : 'It uses the Intel, AMD or NVIDIA GPU it finds, and tests it when it joins. Nothing to choose here.'}</p>
          {docker
            ? <><h4>Its key</h4><p>Kept in the watchmymedia-worker volume, so it joins again by itself when the container starts again.</p></>
            : <><h4>Docker</h4><p>The same, with one docker run line in place of the command. The container asks to join the same way.</p></>}
          <h4>This server</h4>
          <p>The {docker ? 'line' : 'command'} names this server, so the worker asks it and no other.</p>
          {docker && <><h4>Docker Compose</h4><p>Containers that share one file join with a key in it, without asking: choose Docker Compose on the first step.</p></>}
        </>
      }
    >
      {already}
      {docker && computer && (
        <Message tone="info" className="mb-5" title={`Setting up this ${computer === 'mac' ? 'Mac' : 'PC'}?`}
          actions={<Button small onClick={() => onPlace(computer)}>Use the app instead</Button>}>
          The WatchMyMedia app for {computer === 'mac' ? 'Mac' : 'Windows'} converts with its {computer === 'mac' ? 'Apple chip' : 'graphics card'}, which a container there can’t reach, and updates itself.
        </Message>
      )}
      {docker && (
        <fieldset className="mb-5">
          <legend className="text-sm font-semibold">Its GPU</legend>
          <div className="mt-2 grid gap-2.5 sm:grid-cols-3 [&>label]:mt-0">
            {DOCKER_GPUS.map((c) => (
              <Choice key={c.value} name="worker-docker-gpu" value={c.value} checked={dockerGpu === c.value} onChange={() => onDockerGpu(c.value)} title={c.title}>{c.detail}</Choice>
            ))}
          </div>
        </fieldset>
      )}
      {command && (
        <div className={codeBox}>
          <div className={codeHead}>
            <span className="min-w-32 flex-1">{docker ? 'On the machine with Docker' : 'Debian, Ubuntu or Fedora'}</span>
            <CopyButton text={command} />
          </div>
          <pre tabIndex={0} aria-label="The command to run" className={`${codePre} whitespace-pre-wrap`}><WholeWords text={command} /></pre>
        </div>
      )}
      {!docker && <p className="mt-2.5 text-[13.5px] text-neutral-400">It adds WatchMyMedia’s signed package list, installs watchmymedia-worker and starts it. Updates come with the system’s.</p>}
      <div className={`${codeBox} mt-5`}>
        <div className={codeHead}>
          <span className="min-w-32 flex-1">What the machine shows</span>
          <span>{docker ? 'In its log: docker logs -f watchmymedia-worker' : 'In the terminal, and in its log'}</span>
        </div>
        <pre className={`${codePre} whitespace-pre-wrap`}>{joinPrintout(serverName, address).join('\n')}</pre>
      </div>
      <Waiting place={place} looking={looking} />
    </FlowFrame>
  )
}

// ---------------------------------------------------------------- step 3, a machine of its own

/**
 * Approve it: the machine that asked, and a field for the code it shows.
 * Approving makes its key, so it asks for the password away from home.
 * Several machines asking are a list; one answered or gone leaves a line
 * that says so, and Back goes to Start it to wait again.
 */
export function ApproveStep({ place, slots, workers, onAnswered }: { place: JoinPlace; slots: readonly AskingSlot[]; workers?: readonly Worker[]; onAnswered: (id: string, a: AskingAnswer) => void }) {
  const now = useNow(30_000)
  const live = slots.filter((x) => x.state === 'asking')
  const words = approveStepWords(live, slots.length)
  const help = (
    <>
      <h4>Why a code</h4>
      <p>Any machine on this network can ask, under any name. Typing the code it shows proves it’s the one you started.</p>
      <h4>What it gets</h4>
      <p>A key of its own, made and kept on that machine. It receives files to convert and sends back video. It can’t see accounts or change settings.</p>
      <h4>Next</h4>
      <p>It tests {place === 'mac' ? 'what it converts with' : 'its GPU'}, about a minute, then takes plays.</p>
    </>
  )
  if (slots.length === 1 && live.length === 1) return <ApproveOne request={live[0].request} words={words} help={help} workers={workers} onAnswered={onAnswered} />
  return (
    <FlowFrame {...joinFrame('approve')} title={words.title} lede={words.lede} help={help}
      back={{ label: 'Back', href: href('start') }} next={{ label: 'Finish later', href: hubHref, variant: 'secondary' }}>
      <AskingList slots={slots} now={now} workers={workers} onAnswered={onAnswered} />
    </FlowFrame>
  )
}

function ApproveOne({ request: r, words, help, workers, onAnswered }: { request: JoinRequest; words: { title: string; lede: string }; help: ReactNode; workers?: readonly Worker[]; onAnswered: (id: string, a: AskingAnswer) => void }) {
  const [kept, setTyped] = useTypedCode(r.id)
  const typed = kept ?? ''
  const answer = useAnswerRequest(r, {
    approved: (w) => { setTyped(null); onAnswered(r.id, { kind: 'approved', worker: w.name }) },
    turnedAway: () => { setTyped(null); onAnswered(r.id, { kind: 'turned-away' }) },
  })
  return (
    <FlowFrame {...joinFrame('approve')} title={<Stated text={words.title} stated={[r.name]} />} lede={words.lede} help={help}
      back={{ label: 'Back', href: href('start') }}
      next={{ label: <span className={`${nameClamp} text-left`}>Approve <bdi>{r.name}</bdi></span>, guarded: true, busy: answer.approve.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: () => answer.approveWith(typed) }}>
      <Card>
        <AskingMachine request={r} asked={askedAtWords(r.askedAt)}>
          <div className="mt-3">
            <CodeField request={r} value={typed} onChange={setTyped} onEnter={() => answer.approveWith(typed)} error={answer.codeError} errorAt={answer.codeErrorAt} autoFocus />
          </div>
        </AskingMachine>
      </Card>
      <NameLikeNote request={r} workers={workers} />
      <p className="mt-3 text-sm text-neutral-400">
        Not the machine you started? Choose{' '}
        <button type="button" disabled={answer.busy} onClick={() => answer.turnAway.mutate()} className="min-h-[36px] text-neutral-100 underline disabled:opacity-60">Turn it away</button>
        ; it can’t ask again for a day.
      </p>
      {answer.error && <Message tone="err" className="mt-3" focus>{answer.error}</Message>}
    </FlowFrame>
  )
}

// ---------------------------------------------------------------- step 4, a machine of its own

/**
 * Ready: the approved machine's test, read again only while it runs, as on
 * its page; then what changed and what happens next.
 */
export function JoinReadyStep({ name, place, hub, down, onGone }: { name: string; place: JoinPlace; hub: WorkersHub; down?: boolean; onGone?: (name: string) => void }) {
  const go = useGo()
  const query = useQuery({ ...workerQuery(name), refetchInterval: (q) => (down && !q.state.data?.joined ? WORKERS_LOOK_EVERY_MS : workerPagePoll(q.state.data)) })
  const w = query.data ?? hub.workers.find((x) => x.name === name)
  // No worker by that name, here or on the server: removed or renamed since (a reload kept the name).
  const gone = !w && query.error instanceof ApiError && query.error.status === 404
  useEffect(() => {
    if (gone) onGone?.(name)
  }, [gone, name, onGone])
  if (!w) return <FlowFrame {...joinFrame('ready')} title="Add a worker"><LoadingRows rows={3} /></FlowFrame>
  // Approved, and not joined yet: the machine collects its key and joins within moments, which the server's event says.
  if (!w.joined && !takesPlays(w)) {
    const words = approvedWords(w)
    return (
      <FlowFrame {...joinFrame('ready')} title={<Stated text={words.title} stated={[w.name]} />} lede={words.lede}
        next={{ label: 'Exit and check later', href: hubHref, variant: 'secondary' }}>
        <Card>
          <div role="status">
            <CheckRow check={{ state: 'run', title: <Stated text={`Waiting for ${w.name} to join`} stated={[w.name]} />, text: `It hears it was approved and joins by itself, usually within a few seconds. ${down ? LOOKING_WORDS : 'This page shows its test when it does.'}` }}>
              {down && <Button small busy={query.isFetching} onClick={() => void query.refetch()} className="mt-2">Look again</Button>}
            </CheckRow>
          </div>
        </Card>
      </FlowFrame>
    )
  }
  if (!takesPlays(w)) {
    const words = joinedWords([w])
    return (
      <FlowFrame {...joinFrame('ready')} title={words.title} lede={words.lede}
        extra={<span className="order-first basis-full text-[13px] text-neutral-400 sm:order-none sm:max-w-[22rem] sm:basis-auto sm:text-right">It stays on the Transcoding page, so you can fix it later.</span>}
        next={{ label: 'Exit and check later', href: hubHref, variant: 'secondary' }}>
        <JoinedWorker worker={w} hint={placeGpuHint(place)} version={hub.version} />
      </FlowFrame>
    )
  }
  const words = joinReadyWords(w, hub)
  return (
    <FlowFrame {...joinFrame('ready')} finished="ok" title={<Stated text={words.title} stated={[w.name]} />} lede={<Stated text={words.lede} stated={[w.name]} />}
      extra={<Button onClick={() => go('/activity')} className="flex-1 sm:flex-none">Open Activity</Button>}
      next={{ label: 'Done', href: hubHref }}>
      <Outcome changed={words.changed} next={words.next} />
    </FlowFrame>
  )
}

// ---------------------------------------------------------------- step 3

const checkLook: Record<Check['state'], string> = {
  ok: 'border border-emerald-900 bg-emerald-950/60 text-emerald-300',
  warn: 'border border-orange-900 bg-orange-950/50 text-warn',
  run: 'border-2 border-line-2 border-t-accent animate-spin motion-reduce:animate-none',
  wait: 'border-[1.5px] border-dashed border-line-2',
}
const checkSaid: Record<Check['state'], string> = { ok: 'Passed: ', warn: 'Needs a fix: ', run: 'Running: ', wait: 'Waits: ' }

function CheckRow({ check, children }: { check: Omit<Check, 'title'> & { title: ReactNode }; children?: ReactNode }) {
  return (
    <div className="flex items-start gap-3 px-4 py-3 sm:px-5">
      <span aria-hidden="true" className={`mt-px grid size-[22px] shrink-0 place-items-center rounded-full text-xs font-bold ${checkLook[check.state]}`}>
        {check.state === 'ok' ? <Icon name="check" size={13} strokeWidth={2.8} /> : check.state === 'warn' ? '!' : null}
      </span>
      <div className="min-w-0 flex-1">
        <b className={check.state === 'wait' ? 'font-medium text-neutral-400' : 'font-semibold'}><span className="sr-only">{checkSaid[check.state]}</span>{check.title}</b>
        {check.text && <p className="mt-px text-[13.5px] break-words text-neutral-400">{check.text}</p>}
        {children}
      </div>
    </div>
  )
}

export function CheckStep({ held, since, onLooking, onFinish }: { held: HeldKey; since: number | null; onLooking: (at: number) => void; onFinish: (f: Finished) => void }) {
  // The one page that keeps asking: every few seconds while this step is on
  // screen and the tab is in front, and never once it is left.
  const live = useQuery(workersHubLookingQuery)
  const now = useNow(5000)
  const go = useGo()
  useEffect(() => {
    if (since === null) onLooking(Date.now())
  }, [since, onLooking])
  const hub = live.data
  const mine = hub ? hub.workers.filter((w) => w.keyId === held.info.id) : []
  const ready = mine.filter(takesPlays)
  const waiting = mine.filter((w) => !takesPlays(w))
  const how = held.request.how
  if (!hub || mine.length === 0) {
    const waited = since === null ? 0 : Math.max(0, now - since)
    return (
      <FlowFrame
        {...frame('check')}
        title="Looking for workers"
        lede="Workers show up here as they start. This page keeps looking, so there is nothing to press."
        back={{ label: 'Back', href: href('start') }}
        extra={<span className="order-first basis-full text-[13px] text-neutral-400 sm:order-none sm:max-w-[24rem] sm:basis-auto sm:text-right">Workers that join after you leave show up on the Transcoding page.</span>}
        next={{ label: 'Exit and check later', href: hubHref, variant: 'secondary' }}
      >
        <Card>
          <CheckRow check={{ state: 'run', title: `Waiting for a machine started with the key ${held.info.name}`, text: `${waitedWords(waited)} ${waitingWhy(how)}` }} />
        </Card>
        {live.isError && <Message tone="err" className="mt-4" title="Couldn’t ask this server for its workers">{errorText(live.error)} This page keeps trying.</Message>}
        {waited >= WAIT_BEFORE_REASONS_MS && (
          <Message tone="info" className="mt-4" title="Nothing has joined yet" actions={<Button small onClick={() => go(href('start'))}>See the file again</Button>}>
            This server is fine and is listening. If nothing joins{how === 'linux' ? '' : ' after the image has been fetched'}, these are the usual reasons, most likely first.
            <ul className="mt-2 space-y-2">
              {waitingReasons(how, held.request.server).map((r) => (
                <li key={r.title}>
                  <b className="font-semibold text-neutral-100">{r.title}</b> {r.text}
                  {r.command && <code className="mt-1 block overflow-x-auto rounded-md border border-line bg-ground px-2.5 py-1.5 font-mono text-[12.5px] whitespace-nowrap text-neutral-100 select-all">{r.command}</code>}
                </li>
              ))}
            </ul>
          </Message>
        )}
      </FlowFrame>
    )
  }
  const words = joinedWords(mine)
  const firstReady = ready[0]
  const stays = waiting.map((w) => w.name)
  return (
    <FlowFrame
      {...frame('check')}
      title={words.title}
      lede={words.lede}
      back={{ label: 'Back', href: href('start') }}
      extra={(
        <span className="order-first basis-full text-[13px] text-neutral-400 sm:order-none sm:max-w-[22rem] sm:basis-auto sm:text-right">
          {stays.length ? `${listed(stays)} ${stays.length === 1 ? 'stays' : 'stay'} in the list, so you can fix ${stays.length === 1 ? 'it' : 'them'} later.` : 'Workers that join after you leave show up on the Transcoding page.'}
        </span>
      )}
      next={ready.length
        ? { label: `Finish with ${plural(ready.length, 'worker')}`, onClick: () => onFinish({ ready: ready.map((w) => w.name), waiting }) }
        : { label: 'Exit and check later', href: hubHref, variant: 'secondary' }}
    >
      <div className="space-y-4">
        {mine.map((w) => (
          <JoinedWorker key={w.name} worker={w} keyName={held.info.name} hint={gpuHint(held.request.how)} version={hub.version} same={!!firstReady && w !== firstReady && takesPlays(w) && sameResults(firstReady, w) ? firstReady.name : undefined} />
        ))}
      </div>
    </FlowFrame>
  )
}

/** One worker's checks; a ready one with the first's results folds them away. Without a key's name it joined with one of its own. */
function JoinedWorker({ worker: w, keyName, hint, version, same }: { worker: Worker; keyName?: string; hint: string; version: string; same?: string }) {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const test = useMutation({ mutationFn: () => testWorker(w.name), onSuccess: (x) => putWorker(qc, x) })
  const allow = useMutation({ mutationFn: () => updateWorker(w.name, { allowSoftware: true }), onSuccess: (x) => putWorker(qc, x) })
  const pill = workerPill(w)
  const checks = workerChecks(w, keyName, version)
  // An id of the page's own: a name can hold spaces, which would make aria-labelledby name several ids.
  const id = useId()
  const folded = !!same && !open
  return (
    <section aria-labelledby={id}>
      <Card>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 sm:px-5">
          <div className="min-w-0 flex-1 basis-48">
            <div className="flex flex-wrap items-center gap-2">
              <MachineName id={id} name={w.name} className="font-semibold" />
              <Pill tone={pill.tone}>{pill.busy && <Spinner />}{pill.label}</Pill>
            </div>
            {folded && <p className="mt-0.5 text-sm text-neutral-400">All {checks.length} checks passed, with the same results as {same}.</p>}
          </div>
          {same && <Button small aria-expanded={open} onClick={() => setOpen(!open)}>{open ? 'Hide checks' : 'Show checks'}</Button>}
        </div>
        {!folded && checks.map((c) => (
          <CheckRow key={c.title} check={c}>
            {c.state === 'warn' && c.title === 'Its GPU can’t be used' && (
              <>
                <p className="mt-px text-[13.5px] break-words text-neutral-400">
                  {gpuFault(w) ? <>The worker reported: <span className="font-mono text-[12.5px]">{gpuFault(w)}</span>. </> : ''}
                  Nothing else is wrong, and {w.name} takes no plays until this is fixed. {hint}
                </p>
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
                  <Button small busy={test.isPending} busyLabel="Testing…" onClick={() => test.mutate()}>Test {w.name} again</Button>
                  <a href={WORKERS_GUIDE} target="_blank" rel="noreferrer" className="inline-flex min-h-[36px] items-center gap-1.5 text-[13px] text-neutral-300 underline hover:text-neutral-100">How to give a worker its GPU<OpensElsewhere /></a>
                </div>
                <p className="mt-2.5 text-[13.5px] text-neutral-400">
                  Or{' '}
                  <button type="button" disabled={allow.isPending} onClick={() => allow.mutate()} className="text-neutral-100 underline disabled:opacity-60">use {w.name} without a GPU</button>
                  : its processor would convert {w.capabilities && w.capabilities.maxHeight >= 2160 ? '4K' : '1080p'}, {plural(w.automatic, 'play')} at once.
                </p>
                {(test.isError || allow.isError) && <p role="alert" className="mt-2 text-sm text-red-300">{errorText(test.error ?? allow.error)}</p>}
              </>
            )}
          </CheckRow>
        ))}
      </Card>
    </section>
  )
}

// ---------------------------------------------------------------- step 4

export function ReadyStep({ held, hub, finished }: { held: HeldKey; hub: WorkersHub; finished: Finished }) {
  const go = useGo()
  const words = readyWords({ ready: finished.ready, waiting: finished.waiting, hub, keyName: held.info.name, how: held.request.how, library: !!held.request.library })
  return (
    <FlowFrame
      {...frame('ready')}
      finished="ok"
      title={words.title}
      lede={words.lede}
      extra={<Button onClick={() => go('/activity')} className="flex-1 sm:flex-none">Open Activity</Button>}
      next={{ label: 'Done', href: hubHref }}
    >
      <Outcome
        changed={words.changed}
        next={words.next.map((n) => (n.worker
          ? <>{n.text.replace(/ on its page\.$/, '')} on <HrefLink href={settingsHref('transcoding', 'workers', n.worker)} className="text-neutral-100 underline">its page</HrefLink>.</>
          : n.text))}
      />
    </FlowFrame>
  )
}
