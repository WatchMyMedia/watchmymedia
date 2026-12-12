import { Fragment, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import {
  acceptFileMatch, findMatchesQuery, matchChangesQuery, matchChecksQuery, runMatchChecks, startFindMatches, undoMatchChange, undoMatchRun,
  type MatchChange, type MatchCheckFile, type MatchRunSummary, type MatchUndo,
} from '../../api/ai'
import { changeDayGroup, changeWas, changeWhat, changeWhen, changeWho, checksBar, marksWords, runLine, shortDay } from '../../lib/ai/matching'
import { featureStatus, isAIUnavailable } from '../../lib/ai/words'
import { errorText } from '../settings/hooks'
import { FixMatchDialog, type FixTarget } from '../FixMatchDialog'
import { Icon } from '../Icon'
import { useNow } from '../useNow'
import { AISpark } from './MadeBy'
import { AIBar } from './FixMatches'

type LibraryType = 'movie' | 'tv'

const CHECK_NAMES: Record<string, string> = { title: 'Title differs', date: 'Older than the air date', length: 'Length differs' }

/** A matched file as Fix match reads it: its name and what it is matched to. */
function fixTarget(f: MatchCheckFile): FixTarget {
  const m = f.matched
  return {
    id: f.fileId,
    relativePath: f.relativePath,
    parsed: { title: m.title ?? '', year: m.year, season: m.season, episodes: m.firstEpisode !== undefined ? [m.firstEpisode] : undefined },
  }
}

/**
 * Check matches: matched files that fail the server's own checks of name,
 * date and length, with Match again and It's right, and Find matches for
 * them where the admin has it. Finding them uses no AI.
 */
export function CheckMatchesView({ libraryId, library, type }: { libraryId: number; library?: number; type: LibraryType }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const now = new Date(useNow(60_000))
  const match = featureStatus(auth.user?.ai, 'match')
  // No event names a check run, so a running check is read again every few seconds.
  const checks = useQuery({ ...matchChecksQuery(libraryId), refetchInterval: (q) => (q.state.data?.running ? 3000 : false) })
  const [fixing, setFixing] = useState<FixTarget | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string>()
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
  if (checks.isPending) return <p className="text-neutral-400">Loading…</p>
  if (checks.isError) return <p className="text-warn">{errorText(checks.error, 'Couldn’t read the checks.')}</p>
  const c = checks.data
  const w = checksBar(c, now)
  const findAll = async () => {
    const run = await startFindMatches(libraryId, { scope: 'checks' })
    qc.setQueryData(findMatchesQuery(libraryId).queryKey, { run })
    void navigate({ to: type === 'tv' ? '/tv' : '/movies', search: { library, view: 'unmatched' } })
  }
  return (
    <>
      <AIBar
        title={w.title}
        busy={c.running}
        actions={
          <>
            {match?.available && c.total > 0 && (
              <button type="button" className="btn btn-primary" disabled={!!busy} onClick={() => void act('find', findAll)}>
                <AISpark className="text-current" />
                {busy === 'find' ? 'Starting…' : `Find matches for ${c.total === 1 ? 'this one' : `these ${c.total.toLocaleString('en-US')}`}`}
              </button>
            )}
            <button type="button" className="btn" disabled={c.running || !!busy} onClick={() => void act('again', async () => qc.setQueryData(matchChecksQuery(libraryId).queryKey, await runMatchChecks(libraryId)))}>
              {c.running ? 'Checking…' : 'Check again'}
            </button>
          </>
        }
      >
        <p>{w.body}</p>
        <p className="mt-1 text-[12.5px] text-neutral-500">{w.when}</p>
      </AIBar>
      {error && <p role="alert" className="text-sm text-warn">{error}</p>}
      {c.items.length > 0 && (
        <ul className="panel">
          {c.items.map((f) => (
            <li key={f.fileId} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line px-[18px] py-3.5 last:border-b-0">
              <span className="min-w-0 flex-[1_1_360px]">
                <span className="block break-all font-mono text-[13px]">{f.relativePath}</span>
                <span className="mt-0.5 block text-[13px] text-neutral-400">Matched to {f.matched.words}</span>
                {f.failures.map((x) => (
                  <span key={x.check} className="mt-1.5 flex flex-wrap items-center gap-2 text-[13px] text-neutral-300">
                    <span className="inline-flex min-h-[26px] items-center gap-1.5 whitespace-nowrap rounded-full border border-orange-900 bg-orange-950/60 px-2.5 text-[12.5px] text-orange-300">
                      <Icon name="warning" size={12} />
                      {CHECK_NAMES[x.check] ?? x.check}
                    </span>
                    {x.words}
                  </span>
                ))}
              </span>
              <span className="flex flex-wrap gap-2">
                <button type="button" className="btn btn-sm" onClick={() => setFixing(fixTarget(f))}>Match again</button>
                <button type="button" className="btn btn-sm" disabled={busy === `ok${f.fileId}`} onClick={() => void act(`ok${f.fileId}`, async () => { await acceptFileMatch(f.fileId); await checks.refetch() })}>
                  It’s right
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}
      {c.items.length < c.total && <p className="text-[13.5px] text-neutral-400">Showing {c.items.length.toLocaleString('en-US')} of {c.total.toLocaleString('en-US')}.</p>}
      {fixing && <FixMatchDialog file={fixing} type={type} onClose={() => { setFixing(null); void checks.refetch() }} />}
    </>
  )
}

/**
 * Changes: every change to what a file is matched to, whoever made it,
 * newest first, a run's together under its own bar; each with Undo while
 * nothing since stands in its way.
 */
export function MatchChangesView({ libraryId }: { libraryId: number }) {
  const qc = useQueryClient()
  const now = new Date(useNow(60_000))
  const changes = useQuery(matchChangesQuery(libraryId))
  const [busy, setBusy] = useState<string | null>(null)
  const [refusal, setRefusal] = useState<{ title: string; body: string } | null>(null)
  const [done, setDone] = useState<string>()
  const undo = async (name: string, call: () => Promise<MatchUndo>) => {
    setBusy(name)
    setRefusal(null)
    setDone(undefined)
    try {
      const r = await call()
      setDone(`Undone: ${r.files.toLocaleString('en-US')} file${r.files === 1 ? '' : 's'} back as they were${r.marksMoved ? `, with ${r.marksMoved} watched mark${r.marksMoved === 1 ? '' : 's'}` : ''}.${r.skipped.length ? ` ${r.skipped.length} couldn’t be: ${r.skipped.map((c) => `${c.subject}${c.undoBlocked ? ` (${c.undoBlocked})` : ''}`).join('; ')}.` : ''}`)
      void qc.invalidateQueries()
    } catch (e) {
      setRefusal({ title: `Couldn’t undo: ${errorText(e, 'something since stands in the way')}`, body: 'Nothing was changed. Match the files by hand, or undo the newer change first.' })
    } finally {
      setBusy(null)
    }
  }
  if (changes.isPending) return <p className="text-neutral-400">Loading…</p>
  if (changes.isError) return <p className="text-warn">{errorText(changes.error, 'Couldn’t read the changes.')}</p>
  const list = changes.data
  const groups = (['Today', 'Earlier'] as const).map((name) => {
    const rows = list.items.filter((c) => changeDayGroup(c.at, now) === name)
    const runs = list.runs.filter((r) => rows.some((c) => c.runId === r.id))
    return { name, rows, runs, loose: rows.filter((c) => !c.runId || !runs.some((r) => r.id === c.runId)), files: rows.reduce((n, c) => n + c.files, 0) }
  })
  const undoOne = (c: MatchChange) => void undo(`c${c.id}`, () => undoMatchChange(c.id))
  return (
    <>
      <p className="max-w-[76ch] text-[13.5px] text-neutral-400">Every change to what a file is matched to, whoever made it. Undo puts the file, and any watched marks that moved with it, back as they were.</p>
      {refusal && (
        <div role="alert" className="rounded-[10px] border border-red-900 bg-red-950/60 px-3.5 py-3 text-[13.5px]">
          <b className="block font-semibold text-red-300">{refusal.title}</b>
          {refusal.body}
        </div>
      )}
      {done && <p role="status" className="text-[13.5px] text-emerald-300">{done}</p>}
      {!list.items.length && <p className="text-neutral-400">No changes yet.</p>}
      {groups.map(
        (g) =>
          g.rows.length > 0 && (
            <section key={g.name} aria-labelledby={`h-changes-${g.name}`} className="flex flex-col gap-3">
              <div className="rowh">
                <h2 id={`h-changes-${g.name}`}>{g.name}</h2>
                {g.name === 'Today' && (
                  <span className="note">
                    {g.runs.length ? `${g.runs.length === 1 ? 'one run' : `${g.runs.length} runs`}, ` : ''}
                    {g.files.toLocaleString('en-US')} file{g.files === 1 ? '' : 's'}
                  </span>
                )}
              </div>
              {/* A run's changes sit together under its bar, with Undo the whole run. */}
              {g.runs.map((r) => (
                <Fragment key={r.id}>
                  <RunBar run={r} busy={busy} onUndo={() => void undo(`run${r.id}`, () => undoMatchRun(r.id))} />
                  <ChangesTable rows={g.rows.filter((c) => c.runId === r.id)} now={now} busy={busy} onUndo={undoOne} />
                </Fragment>
              ))}
              {g.loose.length > 0 && <ChangesTable rows={g.loose} now={now} busy={busy} onUndo={undoOne} />}
            </section>
          ),
      )}
      {list.items.length < list.total && <p className="text-[13.5px] text-neutral-400">Showing the newest {list.items.length.toLocaleString('en-US')} of {list.total.toLocaleString('en-US')}.</p>}
    </>
  )
}

function RunBar({ run, busy, onUndo }: { run: MatchRunSummary; busy: string | null; onUndo: () => void }) {
  const w = runLine(run)
  return (
    <AIBar
      title={<span className="text-base">{w.title}</span>}
      actions={run.canUndo && <button type="button" className="btn" disabled={!!busy} onClick={onUndo}>{busy === `run${run.id}` ? 'Undoing…' : 'Undo the whole run'}</button>}
    >
      <p>{w.body}</p>
    </AIBar>
  )
}

function ChangesTable({ rows, now, busy, onUndo }: { rows: MatchChange[]; now: Date; busy: string | null; onUndo: (c: MatchChange) => void }) {
  return (
    <div className="panel overflow-x-auto">
      <table className="tbl min-w-[720px] table-fixed text-[13.5px]">
        <thead>
          <tr>
            <th scope="col" className="w-[110px]">When</th>
            <th scope="col" className="w-[200px]">Who</th>
            <th scope="col">What changed</th>
            <th scope="col" className="w-[140px]">Watched marks</th>
            <th scope="col" className="w-[150px] text-right"><span className="sr-only">Undo</span></th>
          </tr>
        </thead>
        <tbody>
          {rows.map((c) => (
            <tr key={c.id}>
              <td className="whitespace-nowrap text-neutral-300">{changeWhen(c.at, now)}</td>
              <td className="whitespace-nowrap">{changeWho(c)}</td>
              <td>
                <b className="block font-semibold">{changeWhat(c)}</b>
                <span className="block text-[13px] text-neutral-400">{changeWas(c)}</span>
              </td>
              <td className="whitespace-nowrap">{marksWords(c.marksMoved)}</td>
              <td className="text-right">
                {c.undoneAt ? (
                  <span className="pill">Undone {shortDay(c.undoneAt)}</span>
                ) : c.canUndo ? (
                  <button type="button" className="btn btn-sm" disabled={!!busy} onClick={() => onUndo(c)}>{busy === `c${c.id}` ? 'Undoing…' : 'Undo'}</button>
                ) : (
                  c.undoBlocked && <span className="text-[12.5px] text-neutral-400">{c.undoBlocked}</span>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
