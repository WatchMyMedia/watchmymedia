import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { unmatchedQuery, useIgnoreFiles } from '../../api/queries'
import { useAuth } from '../../authContext'
import {
  applyMatchProposal, applyReadyMatchProposals, discardMatchProposals, dismissMatchProposal, findMatchesEstimateQuery, findMatchesQuery, startFindMatches, stopFindMatches, undoMatchRun,
  type MatchApplied, type MatchProposal, type MatchRun,
} from '../../api/ai'
import {
  appliedBar, beforeBar, noMatchLine, nothingToFind, openProposals, proposalsBar, proposalsMadeBy, runningBar, targetNote, verdictChips, VERDICT_WORDS, type VerdictFilter,
} from '../../lib/ai/matching'
import { featureStatus, isAIUnavailable } from '../../lib/ai/words'
import { errorText } from '../settings/hooks'
import { Icon } from '../Icon'
import { AISpark, MadeByAI } from './MadeBy'

type LibraryType = 'movie' | 'tv'

/** A bar over the list: a run's state, what to do next, and its buttons. */
export function AIBar({ title, children, actions, tone, busy, role }: { title: ReactNode; children?: ReactNode; actions?: ReactNode; tone?: 'done'; busy?: boolean; role?: 'status' }) {
  return (
    <div role={role} aria-busy={busy} className={`flex flex-wrap items-center gap-x-5 gap-y-3 rounded-[14px] border px-5 py-4 ${tone === 'done' ? 'border-emerald-900 bg-emerald-950/50' : 'border-line-2 bg-surface'}`}>
      <div className="min-w-0 flex-[1_1_440px]">
        <h2 className="text-[17px] font-semibold">{title}</h2>
        {children && <div className={`mt-[3px] max-w-[76ch] text-[13.5px] leading-normal ${tone === 'done' ? 'text-neutral-300' : 'text-neutral-400'}`}>{children}</div>}
      </div>
      {actions && <div className="flex flex-wrap gap-2.5">{actions}</div>}
    </div>
  )
}

/** Unmatched, Check matches and Changes, as chips: shown to admins while AI features are on. */
export function MatchViews({ type, library, view, unmatched, checks }: { type: LibraryType; library?: number; view: 'unmatched' | 'checks' | 'changes'; unmatched?: number; checks?: number }) {
  const to = type === 'tv' ? '/tv' : '/movies'
  const chip = (id: typeof view, label: string, count?: number) => (
    <Link to={to} search={{ library, view: id }} aria-current={view === id ? 'page' : undefined} className="chip">
      {label}
      {count !== undefined && count > 0 && <span className="n">{count.toLocaleString('en-US')}</span>}
    </Link>
  )
  return (
    <nav aria-label="Matching" className="flex flex-wrap gap-2">
      {chip('unmatched', 'Unmatched', unmatched)}
      {chip('checks', 'Check matches', checks)}
      {chip('changes', 'Changes')}
    </nav>
  )
}

/**
 * Find matches over the Unmatched list: before a run, what it would send
 * and cost; while it runs, how far it is; after, its proposals to apply one
 * by one or all the ready ones; once applied, what moved. The list of
 * unmatched folders shows when there are no proposals, or on Match by hand.
 */
export function UnmatchedAI({ libraryId, library, type, unmatched, list }: { libraryId: number; library?: number; type: LibraryType; unmatched: number; list: ReactNode }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const match = featureStatus(auth.user?.ai, 'match')
  const runQuery = useQuery({
    ...findMatchesQuery(libraryId),
    // match.run.changed refetches it at once; the poll keeps the progress moving if the event stream drops.
    refetchInterval: (q) => (q.state.data?.run?.state === 'running' || q.state.data?.run?.state === 'stopping' ? 2000 : false),
  })
  const run = runQuery.data?.run
  const open = run ? openProposals(run) : []
  const working = run?.state === 'running' || run?.state === 'stopping'
  const [applied, setApplied] = useState<MatchApplied | null>(null)
  const [byHand, setByHand] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string>()
  const estimate = useQuery({ ...findMatchesEstimateQuery(libraryId, { scope: 'unmatched' }), enabled: !!match?.available && !working && !open.length && unmatched > 0 })

  const setRun = (next: MatchRun | undefined) => qc.setQueryData(findMatchesQuery(libraryId).queryKey, { run: next })
  const act = async (name: string, call: () => Promise<unknown>) => {
    setBusy(name)
    setError(undefined)
    try {
      await call()
    } catch (e) {
      if (isAIUnavailable(e)) void auth.refresh()
      setError(errorText(e))
    } finally {
      setBusy(null)
    }
  }
  const afterApply = (a: MatchApplied) => {
    setApplied(a)
    setRun(a.run)
    // Matching moves files between titles: every view of the library may change.
    void qc.invalidateQueries()
  }
  const start = () => act('start', async () => { setApplied(null); setRun(await startFindMatches(libraryId, { scope: 'unmatched' })) })

  let bar: ReactNode = null
  if (working && run) {
    const w = runningBar(run)
    bar = (
      <AIBar
        title={w.title}
        busy
        actions={
          <button type="button" className="btn" disabled={w.stopping || busy === 'stop'} onClick={() => void act('stop', async () => setRun(await stopFindMatches(run.id)))}>
            {w.stopping ? 'Stopping after this group…' : 'Stop after this group'}
          </button>
        }
      >
        <p>{w.body}</p>
        <span className="meter mt-2.5 block max-w-[420px]" role="img" aria-label={w.meter}>
          <i style={{ width: `${w.percent}%` }} />
        </span>
      </AIBar>
    )
  } else if (run && open.length) {
    const w = proposalsBar(run)
    bar = (
      <AIBar
        title={w.title}
        actions={
          <>
            {w.apply && (
              <button type="button" className="btn btn-primary" disabled={!!busy} onClick={() => void act('ready', async () => afterApply(await applyReadyMatchProposals(run.id)))}>
                {busy === 'ready' ? 'Applying…' : w.apply}
              </button>
            )}
            <button type="button" className="btn" disabled={!!busy} onClick={() => void act('discard', async () => { await discardMatchProposals(run.id); setApplied(null); await runQuery.refetch() })}>
              Discard the proposals
            </button>
          </>
        }
      >
        {w.failed && <p className="text-warn">{w.failed}</p>}
        <p>
          {w.parts.map((p, i) => (
            <span key={p.text}>
              {i > 0 && ' · '}
              {p.tone ? <b className={`font-semibold ${p.tone === 'ready' ? 'text-emerald-300' : 'text-orange-300'}`}>{p.text}</b> : p.text}
            </span>
          ))}
          {w.parts.length > 0 && '. '}
          {w.rest}
        </p>
      </AIBar>
    )
  } else if (applied) {
    // What Apply did shows alone once nothing is left to decide.
  } else if (match?.available && unmatched > 0) {
    if (estimate.data?.files === 0) {
      bar = <p className="max-w-[76ch] text-[13.5px] text-neutral-400">{nothingToFind(unmatched, estimate.data.held)}</p>
    } else if (estimate.data) {
      const w = beforeBar(estimate.data)
      bar = (
        <AIBar
          title={w.title}
          actions={
            <button type="button" className="btn btn-primary" disabled={!!busy || !!w.blocked} onClick={() => void start()}>
              <AISpark className="text-current" />
              {busy === 'start' ? 'Starting…' : w.button}
            </button>
          }
        >
          <p>{w.body}</p>
          {w.blocked && <p className="mt-1 text-warn">{w.blocked}</p>}
        </AIBar>
      )
    } else if (estimate.isError) {
      bar = <AIBar title="Couldn’t work out what Find matches would cost"><p>{errorText(estimate.error, 'Nothing was sent. Try again.')}</p></AIBar>
    }
  }

  const done = applied ? appliedBar(applied) : undefined
  const showList = byHand || !open.length || working
  return (
    <>
      {applied && done && (
        <AIBar
          title={done.title}
          tone="done"
          role="status"
          actions={
            <>
              <button type="button" className="btn" disabled={!!busy} onClick={() => void act('undo', async () => { await undoMatchRun(applied.runId); setApplied(null); void qc.invalidateQueries() })}>
                {busy === 'undo' ? 'Undoing…' : 'Undo this run'}
              </button>
              <Link to={type === 'tv' ? '/tv' : '/movies'} search={{ library, view: 'changes' }} className="btn">See the changes</Link>
            </>
          }
        >
          <p>{done.body}</p>
          {done.failed.map((f) => (
            <p key={f} className="mt-1 text-warn">{f}</p>
          ))}
        </AIBar>
      )}
      {bar}
      {error && <p role="alert" className="rounded-[10px] border border-red-900 bg-red-950/60 px-3.5 py-3 text-[13.5px]"><b className="block font-semibold text-red-300">That didn’t work</b>{error}</p>}
      {run && open.length > 0 && !working && <Proposals run={run} open={open} libraryId={libraryId} busy={busy} onAct={act} onApplied={afterApply} onByHand={() => setByHand(true)} refetch={() => void runQuery.refetch()} />}
      {match && !match.available && (
        <p className="max-w-[76ch] text-[13.5px] text-neutral-400">
          {noMatchLine(match.reason)}{' '}
          <Link to="/settings/server-ai" className="underline underline-offset-[3px]">Open Settings › Server › AI</Link>
        </p>
      )}
      {showList && list}
    </>
  )
}

function Proposals({ run, open, libraryId, busy, onAct, onApplied, onByHand, refetch }: {
  run: MatchRun
  open: MatchProposal[]
  libraryId: number
  busy: string | null
  onAct: (name: string, call: () => Promise<unknown>) => Promise<void>
  onApplied: (a: MatchApplied) => void
  onByHand: () => void
  refetch: () => void
}) {
  const [filter, setFilter] = useState<VerdictFilter>('all')
  const chips = verdictChips(open)
  const shown = filter === 'all' ? open : open.filter((p) => p.verdict === filter)
  const made = proposalsMadeBy(run)
  return (
    <>
      <div role="group" aria-label="Show" className="flex flex-wrap gap-2">
        {chips.map((c) => (
          <button key={c.id} type="button" aria-pressed={filter === c.id} onClick={() => setFilter(c.id)} className="chip">
            {c.label} <span className="n">{c.n}</span>
          </button>
        ))}
      </div>
      <div className="panel overflow-hidden">
        {shown.map((p) => (
          <ProposalCard key={p.id} p={p} libraryId={libraryId} busy={busy} onAct={onAct} onApplied={onApplied} onByHand={onByHand} refetch={refetch} />
        ))}
        {!shown.length && <p className="px-5 py-4 text-sm text-neutral-400">None of these left.</p>}
      </div>
      <p>
        <MadeByAI bold={made.bold}>
          {made.rest} <b className="font-semibold text-neutral-300">{made.bold2}</b>
          {made.rest2}
        </MadeByAI>
      </p>
    </>
  )
}

const VERDICT_CLASS: Record<string, string> = {
  ready: 'bg-emerald-950 text-emerald-300 ring-emerald-900',
  look: 'bg-orange-950/70 text-orange-300 ring-orange-900',
  unsure: 'bg-surface-2 text-neutral-300 ring-line-3',
}

const CHECK_CLASS: Record<string, string> = {
  pass: 'border-emerald-900 bg-emerald-950/60 text-emerald-300',
  fail: 'border-orange-900 bg-orange-950/60 text-orange-300',
  none: 'border-line-2 text-neutral-400',
}

function ProposalCard({ p, libraryId, busy, onAct, onApplied, onByHand, refetch }: {
  p: MatchProposal
  libraryId: number
  busy: string | null
  onAct: (name: string, call: () => Promise<unknown>) => Promise<void>
  onApplied: (a: MatchApplied) => void
  onByHand: () => void
  refetch: () => void
}) {
  const [files, setFiles] = useState(false)
  const ignore = useIgnoreFiles()
  const key = `p${p.id}`
  const apply = (anyway: boolean) => onAct(key, async () => onApplied(await applyMatchProposal(p.id, anyway)))
  const dismiss = () => onAct(key, async () => { await dismissMatchProposal(p.id); refetch() })
  const unsure = p.verdict === 'unsure'
  const many = p.files > 1
  return (
    <article className="border-b border-line px-5 py-[18px] last:border-b-0">
      <header className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        <span className={`inline-flex min-h-6 items-center whitespace-nowrap rounded-full px-2.5 text-xs font-semibold ring-1 ring-inset ${VERDICT_CLASS[p.verdict] ?? VERDICT_CLASS.unsure}`}>{VERDICT_WORDS[p.verdict] ?? p.verdict}</span>
        <h3 className="min-w-0 flex-[1_1_300px] text-base font-semibold">
          {p.headline}
          <small className="mt-0.5 block break-all font-mono text-[12.5px] font-normal text-neutral-400">
            {p.folder}
            {many && ` · ${p.files} files`}
          </small>
        </h3>
        <div className="flex flex-wrap gap-2">
          {p.verdict === 'ready' && <button type="button" className="btn btn-sm btn-primary" disabled={!!busy} onClick={() => void apply(false)}>{busy === key ? 'Applying…' : 'Apply'}</button>}
          {!unsure && <button type="button" className="btn btn-sm" aria-expanded={files} onClick={() => setFiles((f) => !f)}>See the files</button>}
          {p.verdict === 'look' && <button type="button" className="btn btn-sm" disabled={!!busy} onClick={() => void apply(true)}>{busy === key ? 'Applying…' : 'Apply anyway'}</button>}
          {unsure && <button type="button" className="btn btn-sm" onClick={onByHand}>Match by hand</button>}
          {unsure ? (
            <button
              type="button"
              className="btn btn-sm"
              disabled={!!busy || ignore.isPending}
              onClick={() => ignore.mutate({ libraryId, fileIds: p.fileIds, ignored: true }, { onSuccess: () => void dismiss() })}
            >
              {many ? 'Ignore these files' : 'Ignore this file'}
            </button>
          ) : (
            <button type="button" className="btn btn-sm btn-ghost" disabled={!!busy} onClick={() => void dismiss()}>Not this</button>
          )}
        </div>
      </header>
      <div className="mt-3 grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-x-4 gap-y-1.5 rounded-[10px] bg-surface-2 px-3.5 py-3 text-sm max-[720px]:grid-cols-1">
        <div>
          <b className="block font-semibold">{p.from.words}</b>
          {p.fromNote && <small className="mt-px block text-[13px] text-neutral-400">{p.fromNote}</small>}
        </div>
        <Icon name="arrow-right" size={18} className="text-dim max-[720px]:rotate-90" />
        <div>
          <b className="block font-semibold">{p.to ? p.to.words : 'No proposal'}</b>
          <small className="mt-px block text-[13px] text-neutral-400">{targetNote(p.to)}</small>
        </div>
      </div>
      <p className="mt-3 max-w-[78ch] text-sm leading-[1.55] text-neutral-300">{p.reason}</p>
      {p.leaves && <p className="mt-1.5 max-w-[78ch] text-sm text-orange-300">{p.leaves}</p>}
      {p.checks.length > 0 && (
        <ul aria-label="The server’s checks" className="mt-3 flex flex-wrap gap-x-2 gap-y-1.5">
          {p.checks.map((c) => (
            <li key={c.check} className={`inline-flex min-h-[26px] items-center gap-1.5 whitespace-nowrap rounded-full border px-2.5 text-[12.5px] ${CHECK_CLASS[c.result] ?? CHECK_CLASS.none}`}>
              {c.result === 'pass' ? <Icon name="check" size={12} label="Passes" /> : c.result === 'fail' ? <Icon name="warning" size={12} label="Fails" /> : null}
              {c.words}
            </li>
          ))}
        </ul>
      )}
      {files && <ProposalFiles libraryId={libraryId} ids={p.fileIds} />}
      {p.remember && <p className="mt-2 text-[13px] text-neutral-400">Applying also remembers it for the folder, so new files there follow it.</p>}
    </article>
  )
}

/** A proposal's files, by their paths where the Unmatched list has them. */
function ProposalFiles({ libraryId, ids }: { libraryId: number; ids: number[] }) {
  const groups = useQuery(unmatchedQuery(libraryId))
  const byId = new Map<number, string>()
  for (const g of groups.data?.groups ?? []) for (const f of g.files) byId.set(f.id, f.relativePath)
  return (
    <ul className="mt-3 max-h-56 overflow-y-auto rounded-[10px] border border-line bg-ground px-3.5 py-2.5 font-mono text-[12.5px] leading-[1.7] text-neutral-400">
      {ids.map((id) => (
        <li key={id} className="break-all">{byId.get(id) ?? `File ${id}`}</li>
      ))}
    </ul>
  )
}
