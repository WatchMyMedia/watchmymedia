import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { episodeLink, historyGroupQuery, historyQuery, itemLink } from '../../api/activity'
import { explainPlay, playLogQuery, type PlayExplained } from '../../api/ai'
import { useAuth } from '../../authContext'
import { Trail } from '../../components/activity/ActivityHead'
import { DeleteViewings } from '../../components/activity/DeleteViewings'
import { Choice, Failed, Figures, Heading, Nothing, PlainTable, type Column } from '../../components/activity/Parts'
import { StreamColumns, StreamHint } from '../../components/activity/StreamDetail'
import { EntryRow, OpenLink, PersonLink, SubtitleLink, TitleLink } from '../../components/activity/ViewingRow'
import { WatchedTrack } from '../../components/activity/WatchedTrack'
import { quietLink, rowsPanel } from '../../components/activity/styles'
import { AISpark, MadeByAI } from '../../components/ai/MadeBy'
import { Waiting } from '../../components/ai/Waiting'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { Poster } from '../../components/Poster'
import { errorText } from '../../components/settings/hooks'
import { useNow } from '../../components/useNow'
import { deviceWords, ENDED_WORDS, NETWORK_WORDS, placeWords, sentShort, timeWords, watchedWords } from '../../lib/activityWords'
import { explainedMadeBy, explainOffer, linesNote, logFile, logLine } from '../../lib/ai/playLog'
import { failureCause, hasFeature, isAIUnavailable } from '../../lib/ai/words'
import { clock } from '../../lib/clock'
import { copyText } from '../../lib/copyText'
import { dayKey, spanWords, whenShort } from '../../lib/days'
import { formatBytes } from '../../lib/format'
import { autoRows, streamQuality } from '../../lib/streamWords'
import { beganAt, happenings, itemShort, sittingsNote, troubleWords, viewingFigures, viewingSentence, watchedParts, type Happening, type Part, type Viewing as Sitting } from '../../lib/viewings'
import { useActivityAdmin, useActivityManage } from './shared'

/**
 * What the players of a viewing told the server of its middle: its jumps and
 * waits among what happened, where along the title it waited, the parts really
 * watched, and what the waits came after. A viewing from before that was kept
 * has none, and is drawn from its sittings alone.
 */
export type Told = { happened: readonly Happening[]; waitsAtMs: readonly number[]; parts?: readonly Part[]; after?: string }

/**
 * One viewing: how it went, where along the title it was watched, its
 * sittings, and one press away the stream and, for admins, the server's own
 * lines. The person whose viewing it is sees all but those lines. `playId`, a
 * sitting, opens its lines.
 */
export function Viewing({ groupId, playId }: { groupId: number; playId?: number }) {
  const group = useQuery(historyGroupQuery(groupId))
  const sittings = group.data?.items
  return (
    <>
      <Trail up={{ to: '/activity/history', label: 'History' }} here={sittings?.length ? itemShort(sittings[0].item) : 'A viewing'} />
      {group.isPending && <p className="mt-6 text-neutral-400">Loading…</p>}
      {group.isError && (group.error.message === 'no such history row' ? <Gone /> : <Failed message={group.error.message} onRetry={() => void group.refetch()} />)}
      {sittings && (sittings.length ? <Loaded groupId={groupId} sittings={sittings} playId={playId} /> : <Gone />)}
    </>
  )
}

function Gone() {
  return <Nothing>This viewing isn’t in History. It may have been deleted.</Nothing>
}

function Loaded({ groupId, sittings, playId, told }: { groupId: number; sittings: Sitting[]; playId?: number; told?: Told }) {
  const admin = useActivityAdmin()
  const auth = useAuth()
  const now = new Date(useNow(60_000))
  const [first] = sittings
  const newest = sittings[sittings.length - 1]
  const { item, user } = newest
  const you = user.id === auth.user?.id
  // The sitting whose lines are read: the one asked for, else the newest.
  const [reading, setReading] = useState(() => sittings.find((s) => s.id === playId)?.id ?? newest.id)
  const played = { ...newest, playedMs: sittings.reduce((n, s) => n + s.playedMs, 0) }
  const streamed = [...sittings].reverse().find((s) => s.detail)
  const waits = sittings.some((s) => s.waits !== undefined)
  const asks = admin && hasFeature(auth.user?.ai, 'explain')

  return (
    <div className="pt-6">
      <header className="flex flex-wrap items-start gap-x-[18px] gap-y-3.5">
        <div className="w-[72px] shrink-0" aria-hidden="true">
          <Poster path={item.posterPath} size="w185" alt="" />
        </div>
        <div className="min-w-0 flex-[1_1_320px] max-md:flex-[1_1_200px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">
            <TitleLink viewing={newest} />
          </h1>
          <p className="mt-[3px] text-[14.5px] text-neutral-300">
            <SubtitleLink viewing={newest} />
            {newest.durationMs > 0 && ` · ${watchedWords(newest.durationMs)}`}
          </p>
          <p className="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13.5px]">
            {admin && <PersonLink person={user} className="font-semibold" />}
            <span className="text-neutral-400">{[newest.device?.name, placeWords(newest.network), spanWords(first.startedAt, newest.stoppedAt, now)].filter(Boolean).join(' · ')}</span>
          </p>
        </div>
        <Actions groupId={groupId} viewing={newest} admin={admin} />
      </header>

      <div className="mt-[26px] flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="min-w-0 flex-[999_1_620px] max-md:flex-[1_1_100%]">
          <section aria-labelledby="h-went" className="panel">
            <div className="px-[18px] pb-4 pt-[18px]">
              <h2 id="h-went" className="text-[17px] font-[650] tracking-[-.01em]">
                How it went
              </h2>
              <p className="mt-2 max-w-[680px] text-[15px] leading-[1.55]">{viewingSentence(newest, sittings, you ? 'You' : user.name, told?.after)}</p>
            </div>
            <Figures items={viewingFigures(played, sittings, told?.after)} className="border-t border-line" />
          </section>

          {newest.durationMs > 0 && (
            <section aria-labelledby="h-along" className="mt-7">
              <Heading
                id="h-along"
                title={`Along the ${item.type}`}
                note={
                  <span className="inline-flex flex-wrap items-center gap-x-3.5 gap-y-1">
                    <TrackKey mark="h-2 w-3.5 rounded-sm bg-accent">Watched</TrackKey>
                    {!!told?.waitsAtMs.length && <TrackKey mark="h-3.5 w-[3px] rounded-sm bg-warn">Waited</TrackKey>}
                  </span>
                }
              />
              <div className="panel mt-3.5 px-[18px] pb-4 pt-[22px]">
                <WatchedTrack parts={told?.parts ?? watchedParts(sittings)} waitsAtMs={told?.waitsAtMs} durationMs={newest.durationMs} tall />
                <Happened sittings={sittings} told={told} now={now} />
              </div>
            </section>
          )}

          <section aria-labelledby="h-sittings" className="mt-7">
            <Heading id="h-sittings" title="Sittings" note={sittingsNote(sittings)} />
            <div className="panel @container mt-3.5">
              <PlainTable label="Sittings" columns={sittingColumns(sittings, now, waits)} rows={sittings} rowKey={(s) => s.id} />
            </div>
          </section>

          {streamed?.detail && <Streamed sitting={streamed} detail={streamed.detail} admin={admin} />}
          {admin && <ServerLines sittings={sittings} reading={reading} onRead={setReading} open={playId !== undefined} now={now} />}
        </div>

        <aside className="flex min-w-0 flex-[1_1_340px] flex-col gap-[26px] max-md:flex-[1_1_100%]">
          {asks && <Ask key={reading} playId={reading} name={user.name} />}
          <Lately viewing={newest} admin={admin} you={you} now={now} />
        </aside>
      </div>
    </div>
  )
}

function Actions({ groupId, viewing: v, admin }: { groupId: number; viewing: Sitting; admin: boolean }) {
  const manage = useActivityManage()
  const navigate = useNavigate()
  const [asking, setAsking] = useState(false)
  const [copied, setCopied] = useState<'yes' | 'no' | null>(null)
  const { item, user } = v
  const page = episodeLink(item) ?? itemLink(item)
  const history = item.type === 'episode' ? item.episodeId && { episode: item.episodeId } : item.movieId && { movie: item.movieId }
  const box = useRef<HTMLDivElement>(null)
  const copy = async () => {
    if (box.current) setCopied((await copyText(new URL(`/activity/history/${groupId}`, location.href).href, box.current)) ? 'yes' : 'no')
  }
  const items: MoreItem[] = [
    ...(admin && user.id ? [{ label: `${user.name}’s activity`, link: { to: '/activity/users/$userId' as const, params: { userId: String(user.id) } } }] : []),
    ...(history ? [{ label: `Every viewing of this ${item.type}`, link: { to: '/activity/history' as const, search: history } }] : []),
    { label: 'Copy a link to this viewing', onSelect: () => void copy() },
    ...(manage ? [{ label: 'Delete this viewing…', divider: true, onSelect: () => setAsking(true) }] : []),
  ]
  return (
    <div ref={box} className="flex flex-wrap items-center gap-2">
      <span role="status" className="text-[13px] text-neutral-400">
        {copied === 'yes' ? 'Link copied' : copied === 'no' ? 'Couldn’t copy the link' : ''}
      </span>
      {page && (
        <Link {...page} className="btn btn-sm">
          Open the {item.type}
        </Link>
      )}
      <MoreMenu label="More" look="more" align="right" items={items} />
      {asking && <DeleteViewings groups={[groupId]} onClose={() => setAsking(false)} onDone={() => void navigate({ to: '/activity/history' })} />}
    </div>
  )
}

function TrackKey({ mark, children }: { mark: string; children: string }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className={mark} />
      {children}
    </span>
  )
}

/** Whether a viewing ran past one day, so its times name their day. */
const overDays = (sittings: readonly Sitting[]) => dayKey(new Date(sittings[0].startedAt)) !== dayKey(new Date(sittings[sittings.length - 1].stoppedAt))

/** What happened, in order: each line its time, what it was and a quieter word on it. */
function Happened({ sittings, told, now }: { sittings: readonly Sitting[]; told?: Told; now: Date }) {
  const days = overDays(sittings)
  return (
    <ol className="mt-[18px] divide-y divide-line border-t border-line text-[13.5px] text-neutral-300">
      {happenings(sittings, told?.happened).map((h, i) => (
        <li key={i} className="flex gap-3.5 py-2">
          <span className={`shrink-0 whitespace-nowrap text-neutral-400 ${days ? 'w-32' : 'w-16'}`}>{days ? whenShort(h.at, now) : timeWords(h.at)}</span>
          <span>
            <b className={`font-medium ${h.waited ? 'text-warn' : 'text-neutral-100'}`}>{h.what}</b>
            {h.note && <span className="text-neutral-400"> · {h.note}</span>}
          </span>
        </li>
      ))}
    </ol>
  )
}

/** A viewing's sittings as a table; Trouble is a column once a player told of its waits. */
function sittingColumns(sittings: readonly Sitting[], now: Date, waits: boolean): Column<Sitting>[] {
  const days = overDays(sittings)
  return [
    { head: 'Started', cell: (s) => (days ? whenShort(s.startedAt, now) : timeWords(s.startedAt)) },
    { head: 'Watched', cell: (s) => watchedWords(s.playedMs) },
    { head: 'Part', wide: true, cell: (s) => `${clock(s.detail?.startPositionMs ?? 0)} to ${clock(s.positionMs)}` },
    { head: 'Paused', wide: true, cell: (s) => (s.pausedMs >= 60_000 ? watchedWords(s.pausedMs) : 'No') },
    { head: 'How it played', cell: (s) => sentShort({ mode: s.mode, step: s.detail?.stream.step }) },
    { head: 'How it ended', wide: waits, cell: (s) => ENDED_WORDS[s.endReason] ?? s.endReason },
    ...(waits ? [{ head: 'Trouble', cell: (s: Sitting) => (troubleWords(s) ? <span className="pill pill-warn">{troubleWords(s)}</span> : <span className="text-neutral-400">None</span>) }] : []),
  ]
}

function Streamed({ sitting: s, detail, admin }: { sitting: Sitting; detail: NonNullable<Sitting['detail']>; admin: boolean }) {
  const [open, setOpen] = useState(false)
  const { stream } = detail
  return (
    <details className="tech mt-7" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        Stream details
        <StreamHint source={stream.source} stream={stream.stream} />
      </summary>
      {open && (
        <StreamColumns
          source={stream.source}
          stream={stream.stream}
          reasons={stream.reasons}
          facts={[
            ['Quality asked for', streamQuality(stream.quality, detail.auto)],
            ...autoRows(detail.auto),
            ['Encoder', stream.encoder || 'Not needed'],
            ['Sent', formatBytes(detail.bytesSent)],
            ...(detail.bufferingMs > 2000 ? [['Waiting for the picture', watchedWords(detail.bufferingMs)] as [string, string]] : []),
            ...(deviceWords(s.device) ? [['App', deviceWords(s.device)] as [string, string]] : []),
            ['Network', NETWORK_WORDS[s.network] ?? s.network],
            ...(admin || s.ip ? [['Address', s.ip, 'font-mono text-xs'] as [string, string, string]] : []),
          ]}
        />
      )}
    </details>
  )
}

// ---------------------------------------------------------------- the server's lines

/** The lines the server wrote while serving a sitting, read when the panel opens. */
function ServerLines({ sittings, reading, onRead, open: opened, now }: { sittings: readonly Sitting[]; reading: number; onRead: (id: number) => void; open: boolean; now: Date }) {
  const [open, setOpen] = useState(opened)
  const panel = useRef<HTMLDetailsElement>(null)
  // A link to a sitting's lines lands on them.
  useEffect(() => {
    if (opened) panel.current?.scrollIntoView?.({ block: 'start' })
  }, [opened])
  const days = overDays(sittings)
  return (
    <details ref={panel} className="tech mt-3 scroll-mt-20" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>The server’s log for this viewing</summary>
      {open && (
        <div className="tech-body flex flex-col gap-3">
          {sittings.length > 1 && <Choice label="Sitting" options={sittings.map((s) => [String(s.id), days ? whenShort(s.startedAt, now) : timeWords(s.startedAt)] as const)} value={String(reading)} onPick={(id) => onRead(Number(id))} />}
          <Lines key={reading} playId={reading} />
        </div>
      )}
    </details>
  )
}

function Lines({ playId }: { playId: number }) {
  const qc = useQueryClient()
  const [all, setAll] = useState(false)
  const log = useQuery(playLogQuery(playId, all))
  if (log.isPending) return <p className="text-sm text-neutral-400">Loading…</p>
  if (log.isError) return <Failed message={errorText(log.error, 'Couldn’t read this viewing’s log.')} onRetry={() => void log.refetch()} />
  const { lines, total, explanation } = log.data
  if (!total) return <p className="text-sm text-neutral-400">This viewing is from before the server kept log lines.</p>
  const download = async () => {
    const every = await qc.fetchQuery(playLogQuery(playId, true))
    const url = URL.createObjectURL(new Blob([logFile(every.lines)], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `play-${playId}.log`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-[13px] text-neutral-400">
        <span className="mr-auto">{linesNote(lines.length, total)}</span>
        {!all && lines.length < total && (
          <button type="button" onClick={() => setAll(true)} className="btn btn-sm">
            Show all
          </button>
        )}
        <button type="button" onClick={() => void download()} className="btn btn-sm">
          Download
        </button>
      </div>
      <pre className="overflow-x-auto rounded-lg border border-line bg-ground px-4 py-3.5 font-mono text-[12.5px] leading-[1.75] text-neutral-300">
        {lines.map((line) => (
          // The lines an explanation points to are marked, and only then.
          <span key={line.n} className={line.marked && explanation ? 'block rounded bg-accent/15 text-neutral-100' : 'block'}>
            {logLine(line)}
          </span>
        ))}
      </pre>
    </>
  )
}

// ---------------------------------------------------------------- beside it

/** Asks a model why it played as it did, from the sitting's lines; the answer is kept with it. */
function Ask({ playId, name }: { playId: number; name: string }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const log = useQuery(playLogQuery(playId, false))
  const [asking, setAsking] = useState(false)
  const [outcome, setOutcome] = useState<PlayExplained | { error: string } | null>(null)
  // One with no lines has nothing to answer from.
  if (!log.data || (!log.data.total && !log.data.explanation)) return null
  const l = log.data
  const explanation = l.explanation ?? (outcome && 'explanation' in outcome ? outcome.explanation : undefined)
  const problem = outcome && 'error' in outcome ? outcome.error : outcome?.failure ? `${failureCause(outcome.failure, 'explain')} Nothing was kept.` : ''
  const offer = explainOffer(l, auth.user?.ai, name)
  const ask = async () => {
    setAsking(true)
    setOutcome(null)
    try {
      const r = await explainPlay(playId)
      setOutcome(r)
      // The answer is kept with the play: its log now carries it and marks its lines.
      if (r.explanation) void qc.invalidateQueries({ queryKey: ['ai', 'play-log', playId] })
    } catch (e) {
      if (isAIUnavailable(e)) void auth.refresh()
      setOutcome({ error: errorText(e) })
    } finally {
      setAsking(false)
    }
  }
  const made = explanation && explainedMadeBy(explanation.linesIn, explanation.lines.length)
  return (
    <section aria-labelledby="h-ask" className="panel p-4">
      <h2 id="h-ask" className="text-[15.5px] font-[650]">
        Ask about this viewing
      </h2>
      {explanation && made ? (
        <>
          <p className="mt-2 text-sm leading-relaxed text-neutral-200">{explanation.summary}</p>
          <dl className="mt-3 space-y-2.5 text-[13.5px]">
            <Answer label="Likely cause">{explanation.cause}</Answer>
            <Answer label="What to try">{explanation.try}</Answer>
            {explanation.notCause && <Answer label="Not the cause">{explanation.notCause}</Answer>}
          </dl>
          <p className="mt-3">
            <MadeByAI bold={made.bold}>{made.rest}</MadeByAI>
          </p>
        </>
      ) : (
        <>
          <p className="mt-1.5 text-[13px] text-neutral-400">The answer comes from this viewing’s log. {offer.body}</p>
          {asking ? (
            <Waiting line="Reading this viewing’s record and its log lines." lines={[100, 94, 70]} className="mt-3" />
          ) : (
            <button type="button" onClick={() => void ask()} className="btn btn-sm mt-3">
              <AISpark size={14} />
              {offer.title}
            </button>
          )}
          {problem && (
            <p role="alert" className="mt-3 text-[13px] text-warn">
              {problem}
            </p>
          )}
        </>
      )}
    </section>
  )
}

function Answer({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-neutral-400">{label}</dt>
      <dd className="mt-0.5">{children}</dd>
    </div>
  )
}

/** The same person's last few viewings of this show or movie, without this one; nothing where there are none. */
function Lately({ viewing: v, admin, you, now }: { viewing: Sitting; admin: boolean; you: boolean; now: Date }) {
  const { item, user } = v
  const which = item.showId ? { show: item.showId } : item.movieId ? { movie: item.movieId } : undefined
  const search = { ...which, ...(admin ? { user: user.id } : {}) }
  const recent = useInfiniteQuery({ ...historyQuery(search, 5), enabled: !!which && (!admin || !!user.id), staleTime: 60_000 })
  const others = recent.data?.pages[0]?.items.filter((r) => r.groupId !== v.groupId).slice(0, 4) ?? []
  if (!others.length) return null
  return (
    <section aria-labelledby="h-lately">
      <Heading id="h-lately" small title={`${you ? 'You' : user.name} and this ${item.showId ? 'show' : 'movie'}`}>
        <Link to="/activity/history" search={search} className={`ml-auto text-[13px] ${quietLink}`}>
          See them in History
        </Link>
      </Heading>
      <ul className={`mt-3 ${rowsPanel}`}>
        {others.map((r) => (
          <EntryRow key={r.groupId} entry={{ key: String(r.groupId), rows: [r] }} people={false} dated at={whenShort(beganAt(r), now)} end={<OpenLink entry={{ key: String(r.groupId), rows: [r] }} you={you} />} />
        ))}
      </ul>
    </section>
  )
}
