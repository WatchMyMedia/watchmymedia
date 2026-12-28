import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { historyGroupQuery, historyQuery } from '../../api/activity'
import { explainPlay, playLogQuery, type PlayExplained } from '../../api/ai'
import { useAuth } from '../../authContext'
import { Trail } from '../../components/activity/ActivityHead'
import { Address, NoAddress } from '../../components/activity/Address'
import { DeleteViewings } from '../../components/activity/DeleteViewings'
import { Choice, Disclosure, Failed, Figures, Heading, Nothing, PlainTable, type Column, type Fact } from '../../components/activity/Parts'
import { TownsCredit } from '../../components/activity/PlacesCredit'
import { StreamColumns, StreamHint } from '../../components/activity/StreamDetail'
import { OtherViewing } from '../../components/activity/ViewingRow'
import { WatchedTrack } from '../../components/activity/WatchedTrack'
import { takesFocus } from '../../components/activity/focus'
import { DeviceLink, PersonLink, SubtitleLink, TitleLink } from '../../components/activity/links'
import { quietLink, rowsPanel, smallButton } from '../../components/activity/styles'
import { AISpark, MadeByAI } from '../../components/ai/MadeBy'
import { Waiting } from '../../components/ai/Waiting'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { Poster } from '../../components/Poster'
import { errorText } from '../../components/settings/hooks'
import { useCopy } from '../../components/useCopy'
import { useNow } from '../../components/useNow'
import { deviceWords, ENDED_WORDS, networkWords, placeWords, sentShort, timeWords, waitWords, watchedWords } from '../../lib/activityWords'
import { explainedMadeBy, explainOffer, linesNote, logFile, logLine } from '../../lib/ai/playLog'
import { failureCause, hasFeature, isAIUnavailable } from '../../lib/ai/words'
import { clock } from '../../lib/clock'
import { dayKey, spanWords, whenShort } from '../../lib/days'
import { formatBytes } from '../../lib/format'
import { autoRows, encoderWords, streamQuality } from '../../lib/streamWords'
import { episodeLink, itemLink, itemShort } from '../../lib/titles'
import { happenings, notKeptWords, sittingsNote, sittingTrouble, toldBy, viewingFigures, waitedAt, watchedParts, wentWords, type Told } from '../../lib/oneViewing'
import { beganAt, type Viewing as Sitting } from '../../lib/viewings'
import { useActivityAdmin, useActivityManage } from './shared'

/**
 * One viewing: how it went, where along the title it was watched, its
 * sittings, and one press away the stream and, for admins, the server's own
 * lines. The person whose viewing it is sees all but those lines. `playId`, a
 * sitting, opens its lines.
 */
export function Viewing({ groupId, playId }: { groupId: number | undefined; playId?: number }) {
  return groupId ? (
    <Found groupId={groupId} playId={playId} />
  ) : (
    <>
      <Up here="A viewing" />
      <Nothing>{GONE}</Nothing>
    </>
  )
}

const Up = ({ here }: { here: string }) => <Trail up={{ to: '/activity/history', label: 'History' }} here={here} />

const GONE = 'This viewing isn’t in History. It may have been deleted.'

function Found({ groupId, playId }: { groupId: number; playId?: number }) {
  const group = useQuery(historyGroupQuery(groupId))
  const told = group.data
  return (
    <>
      <Up here={told?.items.length ? itemShort(told.items[0].item) : 'A viewing'} />
      {group.isPending && <p className="mt-6 text-neutral-400">Loading…</p>}
      <Failed of={group} gone={GONE} />
      {told && (told.items.length ? <Loaded groupId={groupId} told={told} playId={playId} /> : <Nothing>{GONE}</Nothing>)}
    </>
  )
}

function Loaded({ groupId, told, playId }: { groupId: number; told: Told; playId?: number }) {
  const admin = useActivityAdmin()
  const auth = useAuth()
  const now = new Date(useNow(60_000))
  const sittings = told.items
  const [first] = sittings
  const newest = sittings[sittings.length - 1]
  const { item, user } = newest
  const you = user.id === auth.user?.id
  // The sitting whose lines are read: the one asked for, else the newest.
  const [reading, setReading] = useState(() => sittings.find((s) => s.id === playId)?.id ?? newest.id)
  const played = { ...newest, playedMs: sittings.reduce((n, s) => n + s.playedMs, 0) }
  // The sentence speaks of the same one.
  const streamed = toldBy(sittings)
  const parts = watchedParts(told)
  const waitsAtMs = waitedAt(told)
  const notKept = notKeptWords(told)
  const asks = admin && hasFeature(auth.user?.ai, 'explain')
  const others = useOthers(newest, admin)

  return (
    <div className="pt-6">
      <header className="flex flex-wrap items-start gap-x-[18px] gap-y-3.5">
        <div className="w-[72px] shrink-0" aria-hidden="true">
          <Poster path={item.posterPath} size="w185" alt="" />
        </div>
        <div className="min-w-0 flex-[1_1_320px] max-md:flex-[1_1_200px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">
            <TitleLink item={item} />
          </h1>
          <p className="mt-[3px] text-[14.5px] text-neutral-300">
            <SubtitleLink item={item} />
            {newest.durationMs > 0 && ` · ${watchedWords(newest.durationMs)}`}
          </p>
          <p className="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13.5px]">
            {admin && <PersonLink person={user} className="font-semibold" />}
            <span className="text-neutral-400">
              {newest.device?.name && (
                <>
                  <DeviceLink device={newest.device} /> ·{' '}
                </>
              )}
              {placeWords(newest)} · {spanWords(first.startedAt, newest.stoppedAt, now)}
            </span>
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
              <p className="mt-2 max-w-[680px] text-[15px] leading-[1.55]">{wentWords(played, told, you ? 'You' : user.name)}</p>
            </div>
            <Figures items={viewingFigures(played, told)} className="border-t border-line" />
          </section>

          {newest.durationMs > 0 && (
            <section aria-labelledby="h-along" className="mt-7">
              <Heading
                id="h-along"
                title={`Along the ${item.type}`}
                note={
                  <span className="inline-flex flex-wrap items-center gap-x-3.5 gap-y-1">
                    {parts.some((p) => p.playedMs === undefined) && <TrackKey mark="h-2 w-3.5 rounded-sm bg-accent">Watched</TrackKey>}
                    {parts.some((p) => p.playedMs !== undefined) && <TrackKey mark="h-2 w-3.5 rounded-sm border-x-2 border-accent bg-accent/20">Watched in part</TrackKey>}
                    {waitsAtMs.length > 0 && <TrackKey mark="h-3.5 w-[3px] rounded-sm bg-warn">Waited</TrackKey>}
                  </span>
                }
              />
              <div className="panel mt-3.5 px-[18px] pb-4 pt-[22px]">
                <WatchedTrack parts={parts} waitsAtMs={waitsAtMs} durationMs={newest.durationMs} tall />
                <Happened told={told} now={now} />
                {notKept && <p className="border-t border-line pt-2.5 text-[13px] text-neutral-400">{notKept}</p>}
              </div>
            </section>
          )}

          <section aria-labelledby="h-sittings" className="mt-7">
            <Heading id="h-sittings" title="Sittings" note={sittingsNote(sittings)} />
            <div className="panel @container mt-3.5">
              <PlainTable label="Sittings" columns={sittingColumns(sittings, now)} rows={sittings} rowKey={(s) => s.id} />
            </div>
          </section>

          {streamed.detail && <Streamed sitting={streamed} detail={streamed.detail} which={sittings.length > 1 ? `the sitting at ${overDays(sittings) ? whenShort(streamed.startedAt, now) : timeWords(streamed.startedAt)}` : undefined} admin={admin} />}
          {admin && <ServerLines sittings={sittings} reading={reading} onRead={setReading} opened={playId !== undefined} now={now} />}
        </div>

        <aside className="flex min-w-0 flex-[1_1_340px] flex-col gap-[26px] max-md:flex-[1_1_100%]">
          {asks && <Ask key={reading} sitting={sittings.find((s) => s.id === reading) ?? newest} />}
          <Lately viewing={newest} {...others} admin={admin} you={you} now={now} />
        </aside>
      </div>
      <TownsCredit rows={[...sittings, ...others.rows]} />
    </div>
  )
}

function Actions({ groupId, viewing: v, admin }: { groupId: number; viewing: Sitting; admin: boolean }) {
  const manage = useActivityManage()
  const navigate = useNavigate()
  const [asking, setAsking] = useState(false)
  const { copied, refused, copy } = useCopy()
  const { item, user } = v
  const page = episodeLink(item) ?? itemLink(item)
  const history = item.type === 'episode' ? item.episodeId && { episode: item.episodeId } : item.movieId && { movie: item.movieId }
  const box = useRef<HTMLDivElement>(null)
  const items: MoreItem[] = [
    ...(admin && user.id ? [{ label: `${user.name}’s activity`, link: { to: '/activity/users/$userId' as const, params: { userId: String(user.id) } } }] : []),
    ...(history ? [{ label: `Every viewing of this ${item.type}`, link: { to: '/activity/history' as const, search: history } }] : []),
    { label: 'Copy a link to this viewing', onSelect: () => box.current && void copy(new URL(`/activity/history/${groupId}`, location.href).href, box.current) },
    ...(manage ? [{ label: 'Delete this viewing…', divider: true, onSelect: () => setAsking(true) }] : []),
  ]
  return (
    <div ref={box} className="flex flex-wrap items-center gap-2">
      <span role="status" className="text-[13px] text-neutral-400 empty:sr-only">
        {copied ? 'Link copied' : refused ? 'Couldn’t copy the link' : ''}
      </span>
      {page && (
        <Link {...page} className={smallButton}>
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

/** As much of what happened as is listed before the rest is asked for. */
const FIRST = 12

/** What happened, in order: each line its time, what it was and a quieter word on it. */
function Happened({ told, now }: { told: Told; now: Date }) {
  const [all, setAll] = useState(false)
  const days = overDays(told.items)
  const list = useMemo(() => happenings(told), [told])
  const shown = all ? list : list.slice(0, FIRST)
  return (
    <>
      <ol className="mt-[18px] divide-y divide-line border-t border-line text-[13.5px] text-neutral-300">
        {shown.map((h, i) => (
          <li key={i} {...(all && i === FIRST ? { ref: takesFocus, tabIndex: -1 } : {})} className="flex gap-3.5 py-2">
            <span className={`shrink-0 whitespace-nowrap text-neutral-400 ${days ? 'w-32' : 'w-16'}`}>{days ? whenShort(h.at, now) : timeWords(h.at)}</span>
            <span>
              <b className={`font-medium ${h.waited ? 'text-warn' : 'text-neutral-100'}`}>{h.what}</b>
              {h.note && <span className="text-neutral-400"> · {h.note}</span>}
            </span>
          </li>
        ))}
      </ol>
      {shown.length < list.length && (
        <button type="button" onClick={() => setAll(true)} className={`${smallButton} mb-2.5`}>
          Show all {list.length}
        </button>
      )}
    </>
  )
}

/** A viewing's sittings as a table; Trouble is a column once the waits of one are known. */
function sittingColumns(sittings: readonly Sitting[], now: Date): Column<Sitting>[] {
  const days = overDays(sittings)
  const waits = sittings.some((s) => s.waits !== undefined)
  return [
    { head: 'Started', cell: (s) => (days ? whenShort(s.startedAt, now) : timeWords(s.startedAt)) },
    { head: 'Watched', cell: (s) => watchedWords(s.playedMs) },
    { head: 'Part', wide: true, cell: (s) => `${clock(s.detail?.startPositionMs ?? 0)} to ${clock(s.positionMs)}` },
    { head: 'Paused', wide: true, cell: (s) => (s.pausedMs >= 60_000 ? watchedWords(s.pausedMs) : 'No') },
    { head: 'How it played', cell: (s) => sentShort({ mode: s.mode, step: s.detail?.stream.step }) },
    { head: 'How it ended', wide: waits, cell: (s) => ENDED_WORDS[s.endReason] ?? s.endReason },
    ...(waits ? [{ head: 'Trouble', className: '@max-[720px]:w-[36%]', cell: (s: Sitting) => <SittingTrouble {...sittingTrouble(s)} /> }] : []),
  ]
}

const SittingTrouble = ({ text, warn }: { text: string; warn: boolean }) => <span className={warn ? 'pill pill-warn @max-[720px]:whitespace-normal' : 'text-neutral-400'}>{text}</span>

/** Whether a sitting waited for its picture: by its waits, or, from before those were kept, by its player's own count of more than two seconds. */
const waited = ({ waits, detail }: Pick<Sitting, 'waits' | 'detail'>) => (waits === undefined ? (detail?.bufferingMs ?? 0) > 2_000 : waits > 0)

/** How it was sent, in numbers; `which` says of which sitting, where there were several. */
function Streamed({ sitting: s, detail, which, admin }: { sitting: Sitting; detail: NonNullable<Sitting['detail']>; which?: string; admin: boolean }) {
  const { stream } = detail
  const facts: Fact[] = [
    ['Quality asked for', streamQuality(stream.quality, detail.auto)],
    ...autoRows(detail.auto),
    ['Encoder', encoderWords(s.mode, stream.encoder)],
    ['Sent', formatBytes(detail.bytesSent)],
    // Where its waits are known the page has told of them, and this counts the viewer's own jumps too.
    ...(s.waits === undefined && waited(s) ? [['Waiting for the picture', waitWords(detail.bufferingMs)] as const] : []),
    ...(deviceWords(s.device) ? [['App', deviceWords(s.device)] as const] : []),
    ['Network', networkWords(s)],
    // To an admin a play with no address says so, and why: nothing else on the page can.
    ...(s.ip ? [['Address', <Address ip={s.ip} network={s.network} />, 'font-mono text-xs'] as const] : admin ? [['Address', <NoAddress network={s.network} />] as const] : []),
  ]
  return (
    <Disclosure name="Stream details" hint={<StreamHint source={stream.source} stream={stream.stream} sitting={which} />} className="tech mt-7">
      <StreamColumns source={stream.source} stream={stream.stream} reasons={stream.reasons} facts={facts} />
    </Disclosure>
  )
}

// ---------------------------------------------------------------- the server's lines

/** The lines the server wrote while serving a sitting, read when the panel opens. */
function ServerLines({ sittings, reading, onRead, opened, now }: { sittings: readonly Sitting[]; reading: number; onRead: (id: number) => void; opened: boolean; now: Date }) {
  const panel = useRef<HTMLDetailsElement>(null)
  // A link to a sitting's lines lands on them.
  useEffect(() => {
    if (opened) panel.current?.scrollIntoView?.({ block: 'start' })
  }, [opened])
  const days = overDays(sittings)
  return (
    <Disclosure ref={panel} name="The server’s log for this viewing" opened={opened} className="tech mt-3 scroll-mt-20">
      <div className="tech-body flex flex-col gap-3">
        {sittings.length > 1 && <Choice label="Sitting" options={sittings.map((s) => [String(s.id), days ? whenShort(s.startedAt, now) : timeWords(s.startedAt)] as const)} value={String(reading)} onPick={(id) => onRead(Number(id))} />}
        <Lines key={reading} playId={reading} />
      </div>
    </Disclosure>
  )
}

function Lines({ playId }: { playId: number }) {
  const qc = useQueryClient()
  const [all, setAll] = useState(false)
  const log = useQuery(playLogQuery(playId, all))
  if (log.isPending) return <p className="text-sm text-neutral-400">Loading…</p>
  if (log.isError) return <Failed of={log} message={errorText(log.error, 'Couldn’t read this viewing’s log.')} className="" />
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
          <button type="button" onClick={() => setAll(true)} className={smallButton}>
            Show all
          </button>
        )}
        <button type="button" onClick={() => void download()} className={smallButton}>
          Download
        </button>
      </div>
      <pre ref={all ? takesFocus : undefined} tabIndex={-1} className="overflow-x-auto rounded-lg border border-line bg-ground px-4 py-3.5 font-mono text-[12.5px] leading-[1.75] text-neutral-300">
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

/**
 * Asks a model why it played as it did, from the sitting's lines. They are read
 * only once it is asked, and the answer is kept with them: one already there is
 * shown, not asked for again.
 */
function Ask({ sitting }: { sitting: Sitting }) {
  const { id: playId, user } = sitting
  const auth = useAuth()
  const qc = useQueryClient()
  // What is already here of the lines, as once the server's log is opened.
  const { data: read } = useQuery({ ...playLogQuery(playId, false), enabled: false })
  const [asking, setAsking] = useState(false)
  const [outcome, setOutcome] = useState<PlayExplained | { error: string } | null>(null)
  const explanation = read?.explanation ?? (outcome && 'explanation' in outcome ? outcome.explanation : undefined)
  const problem = outcome && 'error' in outcome ? outcome.error : outcome?.failure ? `${failureCause(outcome.failure, 'explain')} Nothing was kept.` : ''
  const offer = explainOffer(read, auth.user?.ai, user.name, waited(sitting))
  const ask = async () => {
    setAsking(true)
    setOutcome(null)
    try {
      const lines = await qc.fetchQuery(playLogQuery(playId, false))
      if (lines.explanation) return
      if (!lines.total) return setOutcome({ error: 'This viewing is from before the server kept log lines, so there is nothing to answer from. Nothing was sent.' })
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
            <button type="button" onClick={() => void ask()} className={`${smallButton} mt-3`}>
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

/** The same person's last few viewings of this show or movie, without this one, and the search History has them all by. */
function useOthers({ item, user, groupId }: Sitting, admin: boolean) {
  const which = item.showId ? { show: item.showId } : item.movieId ? { movie: item.movieId } : undefined
  const search = { ...which, ...(admin ? { user: user.id } : {}) }
  const recent = useInfiniteQuery({ ...historyQuery(search, 5), enabled: !!which && (!admin || !!user.id), staleTime: 60_000 })
  return { search, rows: recent.data?.pages[0]?.items.filter((r) => r.groupId !== groupId).slice(0, 4) ?? [] }
}

/** Those viewings beside this one; nothing where there are none. */
function Lately({ viewing: { item, user }, search, rows, admin, you, now }: { viewing: Sitting; admin: boolean; you: boolean; now: Date } & ReturnType<typeof useOthers>) {
  if (!rows.length) return null
  return (
    <section aria-labelledby="h-lately">
      <Heading id="h-lately" small title={`${you ? 'You' : user.name} and this ${item.showId ? 'show' : 'movie'}`}>
        <Link to="/activity/history" search={search} className={`ml-auto text-[13px] ${quietLink}`}>
          See them in History
        </Link>
      </Heading>
      <ul className={`mt-3 ${rowsPanel}`}>
        {rows.map((r) => (
          <OtherViewing key={r.groupId} viewing={r} at={whenShort(beganAt(r), now)} you={you} admin={admin} />
        ))}
      </ul>
    </section>
  )
}
