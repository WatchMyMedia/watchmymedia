import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { historyGroupQuery } from '../../api/activity'
import { useAuth } from '../../authContext'
import { Poster } from '../../components/Poster'
import { Icon } from '../../components/Icon'
import { useNow } from '../../components/useNow'
import { AISpark, MadeByAI } from '../../components/ai/MadeBy'
import { Waiting } from '../../components/ai/Waiting'
import { errorText } from '../../components/settings/hooks'
import { explainPlay, playLogQuery, type PlayExplained, type PlayLog as Log } from '../../api/ai'
import { explainedMadeBy, explainedTitle, explainOffer, linesNote, logFile, logLine, playSpan, playTitle, stallBadge, stoppedWords, waitsWords } from '../../lib/ai/playLog'
import { failureCause, hasFeature, isAIUnavailable } from '../../lib/ai/words'
import { NETWORK_WORDS, playDecision, timeWords } from '../../lib/activityWords'
import { useActivityAdmin } from './shared'

/**
 * One play's own log lines, for admins: how it played, the lines the
 * server wrote while serving it, and, with Why a play stuttered, Explain
 * this play and the explanation kept with it.
 */
export function PlayLog({ groupId, playId }: { groupId: number; playId: number }) {
  const admin = useActivityAdmin()
  const auth = useAuth()
  const qc = useQueryClient()
  const now = new Date(useNow(60_000))
  const [all, setAll] = useState(false)
  const group = useQuery({ ...historyGroupQuery(groupId), enabled: admin })
  const log = useQuery({ ...playLogQuery(playId, all), enabled: admin })
  const [explaining, setExplaining] = useState(false)
  const [outcome, setOutcome] = useState<PlayExplained | { error: string } | null>(null)
  const canExplain = hasFeature(auth.user?.ai, 'explain')

  if (!admin) return <p className="mt-6 text-neutral-400">Only admins see a play’s log lines.</p>
  const play = group.data?.items.find((p) => p.id === playId)
  const back = (
    <Link to="/activity/history" className="mt-5 inline-flex items-center gap-1.5 text-sm text-neutral-300 hover:text-accent">
      <Icon name="arrow-left" size={15} />
      History
    </Link>
  )
  if (log.isPending || group.isPending) return <div>{back}<p className="mt-4 text-neutral-400">Loading…</p></div>
  if (log.isError) return <div>{back}<p className="mt-4 text-warn">{errorText(log.error, 'Couldn’t read this play’s log lines.')}</p></div>
  const l = log.data
  const explanation = l.explanation ?? (outcome && 'explanation' in outcome ? outcome.explanation : undefined)
  const failure = outcome && 'failure' in outcome ? outcome.failure : undefined
  const badge = stallBadge(l.waits)
  const decision = play ? playDecision({ mode: play.mode, reasons: play.detail?.stream.reasons ?? [], step: play.detail?.stream.step, quality: play.detail?.stream.quality, network: play.network, device: play.device?.name }) : undefined

  const explain = async () => {
    setExplaining(true)
    setOutcome(null)
    try {
      const r = await explainPlay(playId)
      setOutcome(r)
      // The explanation is kept with the play: its log now carries it and marks its lines.
      if (r.explanation) void qc.invalidateQueries({ queryKey: ['ai', 'play-log', playId] })
    } catch (e) {
      if (isAIUnavailable(e)) void auth.refresh()
      setOutcome({ error: errorText(e) })
    } finally {
      setExplaining(false)
    }
  }
  const download = async () => {
    const every = await qc.fetchQuery(playLogQuery(playId, true))
    const url = URL.createObjectURL(new Blob([logFile(every.lines)], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `play-${playId}.log`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  const offer = canExplain && !explanation && l.total > 0 ? explainOffer(l, auth.user?.ai, play?.user.name) : undefined

  return (
    <div className="flex flex-col gap-5">
      {back}
      {play && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2.5">
          <div className="w-12 shrink-0" aria-hidden="true">
            <Poster path={play.item.posterPath} size="w185" alt="" className="rounded-md" />
          </div>
          <div className="min-w-0 flex-[1_1_360px]">
            <h2 className="text-[22px] font-bold tracking-[-.01em]">{playTitle(play.item)}</h2>
            <p className="mt-1 text-sm text-neutral-400">
              {[play.user.name, play.device?.name, playSpan(play.startedAt, play.stoppedAt, now, (iso) => timeWords(iso)), stoppedWords(play.positionMs, play.durationMs, play.completed)].filter(Boolean).join(' · ')}
            </p>
          </div>
          {badge && <span className="pill pill-warn">{badge}</span>}
        </div>
      )}
      <section className="panel px-5 py-4" aria-labelledby="h-how">
        <h2 id="h-how" className="mb-2.5 text-[17px] font-semibold">How it played</h2>
        <dl className="dl">
          {decision && (
            <>
              <dt>{decision.chip}</dt>
              <dd>{decision.why}</dd>
            </>
          )}
          {play && (
            <>
              <dt>Network</dt>
              <dd>{NETWORK_WORDS[play.network] ?? play.network}</dd>
            </>
          )}
          <dt>Waits</dt>
          <dd>{waitsWords(l.waits)}</dd>
        </dl>
      </section>

      {offer && (
        <section className="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-[14px] border border-line-2 bg-surface px-5 py-4" aria-labelledby="h-explain">
          <div className="min-w-0 flex-[1_1_440px]">
            <h2 id="h-explain" className="text-[17px] font-semibold">{offer.title}</h2>
            <p className="mt-[3px] max-w-[76ch] text-[13.5px] text-neutral-400">{offer.body}</p>
          </div>
          <button type="button" className="btn btn-primary" disabled={explaining} onClick={() => void explain()}>
            <AISpark className="text-current" />
            {explaining ? 'Explaining…' : 'Explain this play'}
          </button>
          {explaining && <Waiting line="Reading this play’s record and its log lines." lines={[100, 94, 70]} className="basis-full" />}
        </section>
      )}

      {explanation && (
        <section className="panel px-5 py-4" aria-labelledby="h-why">
          <h2 id="h-why" className="text-[17px] font-semibold">{explainedTitle(l)}</h2>
          <p className="mt-2 max-w-[80ch] text-[14.5px] leading-[1.6] text-neutral-200">{explanation.summary}</p>
          <dl className="dl mt-3">
            <dt>Likely cause</dt>
            <dd>{explanation.cause}</dd>
            <dt>What to try</dt>
            <dd>{explanation.try}</dd>
            {explanation.notCause && (
              <>
                <dt>Not the cause</dt>
                <dd>{explanation.notCause}</dd>
              </>
            )}
          </dl>
          <p className="mt-3">
            <MadeByAI bold={explainedMadeBy(explanation.linesIn, explanation.lines.length).bold}>{explainedMadeBy(explanation.linesIn, explanation.lines.length).rest}</MadeByAI>
          </p>
        </section>
      )}

      {(failure || (outcome && 'error' in outcome)) && (
        <div role="alert" className="rounded-[10px] border border-red-900 bg-red-950/60 px-3.5 py-3 text-[13.5px]">
          <b className="block font-semibold text-red-300">Couldn’t explain this play</b>
          {failure ? `${failureCause(failure, 'explain')} The log lines below are unchanged, and nothing was kept.` : outcome && 'error' in outcome ? outcome.error : ''}
          {canExplain && (
            <div className="mt-2.5">
              <button type="button" className="btn btn-sm" disabled={explaining} onClick={() => void explain()}>Try again</button>
            </div>
          )}
        </div>
      )}

      <LogLines log={l} all={all} onAll={() => setAll(true)} onDownload={() => void download()} highlight={!!explanation} />
    </div>
  )
}

function LogLines({ log, all, onAll, onDownload, highlight }: { log: Log; all: boolean; onAll: () => void; onDownload: () => void; highlight: boolean }) {
  return (
    <section aria-labelledby="h-log" className="flex flex-col gap-2.5">
      <div className="rowh">
        <h2 id="h-log">Log lines for this play</h2>
        <span className="note">{linesNote(log.lines.length, log.total)}</span>
        {log.total > 0 && (
          <span className="more gap-1.5">
            {!all && log.lines.length < log.total && (
              <>
                <button type="button" onClick={onAll} className="hover:text-accent">Show all</button>
                <span aria-hidden>·</span>
              </>
            )}
            <button type="button" onClick={onDownload} className="hover:text-accent">Download</button>
          </span>
        )}
      </div>
      {log.total ? (
        <pre className="overflow-x-auto rounded-[12px] border border-line bg-ground px-4 py-3.5 font-mono text-[12.5px] leading-[1.75] text-neutral-300">
          {log.lines.map((line) => (
            <span key={line.n} className={line.marked && highlight ? 'block rounded bg-accent/15 text-neutral-100' : 'block'}>
              {logLine(line)}
            </span>
          ))}
        </pre>
      ) : (
        <p className="text-sm text-neutral-400">This play is from before the server kept log lines.</p>
      )}
    </section>
  )
}
