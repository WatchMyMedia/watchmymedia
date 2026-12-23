import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { episodeLink, historyQuery, itemLink, liveActivityQuery, useStopPlay, type LiveActivity, type LivePlay } from '../../api/activity'
import { liveTVActivityQuery, liveTVCapabilitiesQuery, liveTVRecordingsQuery } from '../../api/queries'
import type { components } from '../../api/schema'
import { useAuth } from '../../authContext'
import { Disclosure, Facts, Failed, Heading, Meter } from '../../components/activity/Parts'
import { StopDialog } from '../../components/activity/StopDialog'
import { StreamColumns } from '../../components/activity/StreamDetail'
import { EntryRow, OpenLink, PersonLink } from '../../components/activity/ViewingRow'
import { WatchingRow } from '../../components/activity/WatchingRow'
import { rowsPanel } from '../../components/activity/styles'
import { Icon, PageChevron } from '../../components/Icon'
import { LiveSessionRow } from '../../components/liveTV/LiveActivity'
import { RecordingMark } from '../../components/Marks'
import type { MoreItem } from '../../components/MoreMenu'
import { Poster } from '../../components/Poster'
import { useNow } from '../../components/useNow'
import { bandwidthLine, clockWords, lastEndedWords, nowSentence, placeWords, playDecision, rateWords, timeWords, watchedWords } from '../../lib/activityWords'
import { endsAt } from '../../lib/endTime'
import { formatBytes } from '../../lib/format'
import { recordingProgress } from '../../lib/liveRecordings'
import { nextRecording, setByWords } from '../../lib/nextRecording'
import { capacities, moreNumbers, ranOut, type Capacity, type Tuners } from '../../lib/serverLoad'
import { autoRows, connectionRows, streamQuality } from '../../lib/streamWords'
import { timeOfDay } from '../../lib/timeOfDay'
import { dayEntries, itemWords, totalWords } from '../../lib/viewings'
import { readsWords } from '../../lib/workers'
import { day, useActivityAdmin, useActivityManage } from './shared'

type Recording = components['schemas']['LiveTVRecording']

/** What today's earlier viewings and the next recording are kept for: neither changes by the second, and a play that ends asks again by itself. */
const KEPT = 5 * 60_000

/**
 * Now playing: a sentence first (who is watching, whether the server keeps
 * up), then a row for each play and each channel, what is recording, and what
 * was watched earlier today; and beside them, for admins, what the server has
 * room for.
 */
export function NowPlaying() {
  const admin = useActivityAdmin()
  const manage = useActivityManage()
  const auth = useAuth()
  const live = useQuery(liveActivityQuery)
  const caps = useQuery(liveTVCapabilitiesQuery)
  const tv = !!caps.data?.enabled && !!caps.data.allowed
  const liveTV = useQuery({ ...liveTVActivityQuery, enabled: tv })
  if (live.isPending) return <p className="mt-6 text-neutral-400">Loading…</p>
  if (live.isError) return <Failed message={live.error.message} onRetry={() => void live.refetch()} />
  const plays = live.data.plays
  const sessions = liveTV.data?.items ?? []
  const recordings = (liveTV.data?.recordings ?? []).filter((r) => r.state === 'recording')
  const count = plays.length + sessions.length
  const sentence = nowSentence({ plays, live: sessions, transcoder: admin ? live.data.transcoder : undefined, you: admin ? undefined : auth.user?.id })
  const tuners = tunersOf()
  return (
    <div className="pt-[22px]">
      <Lead sentence={sentence} bandwidth={bandwidthLine(live.data.summary.bandwidth)} quiet={count === 0} warnings={admin ? ranOut(live.data, tuners) : []} />

      <div className="mt-6 flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-[30px] max-md:flex-[1_1_100%]">
          {count > 0 && (
            <section aria-labelledby="h-plays">
              <Heading id="h-plays" title="Watching now" note={[plays.length ? `${plays.length} from the library` : '', sessions.length ? `${sessions.length} on Live TV` : ''].filter(Boolean).join(' · ')} />
              <div className="mt-3.5 grid gap-3">
                {plays.map((p) => (
                  <PlayRow key={p.id} play={p} admin={admin} manage={manage} asOf={live.dataUpdatedAt} />
                ))}
                {sessions.map((s) => (
                  <LiveSessionRow key={s.id} session={s} canStop={manage} people={admin} />
                ))}
              </div>
              {sessions.length > 0 && <p className="mt-3 text-[13px] text-neutral-400">Live TV isn’t kept in History or Stats.</p>}
            </section>
          )}
          {recordings.length > 0 && (
            <section aria-labelledby="h-rec">
              <Heading id="h-rec" title="Recording now" note={recordings.length === 1 ? '1 recording' : `${recordings.length} recordings`}>
                <Link to="/live-tv/recordings" className="more">
                  Recordings
                  <PageChevron />
                </Link>
              </Heading>
              <div className="mt-3.5 grid gap-3">
                {recordings.map((r) => (
                  <RecordingNowRow key={r.id} recording={r} />
                ))}
              </div>
            </section>
          )}
          {count === 0 && !recordings.length && tv && caps.data?.recording && <NextRecording />}
          <EarlierToday admin={admin} />
        </div>
        {admin && <Server data={live.data} tuners={tuners} />}
      </div>
    </div>
  )
}

/** The server's tuners and who holds them; nothing until it tells. */
function tunersOf(): Tuners | undefined {
  return undefined
}

/** Who is watching and whether the server keeps up; then the rates, or when the last play ended; then what has run out. */
function Lead({ sentence, bandwidth, quiet, warnings }: { sentence: { headline: string; warn: boolean }; bandwidth: string; quiet: boolean; warnings: string[] }) {
  const now = useNow(30_000)
  const { data } = useInfiniteQuery(earlierTodayQuery())
  const last = lastEndedWords(data?.pages[0]?.items.map((r) => r.stoppedAt) ?? [], now)
  const note = quiet ? last : bandwidth
  return (
    <div className="flex flex-wrap items-baseline gap-x-6 gap-y-1.5">
      <p className={`text-[19px] font-semibold tracking-[-.01em] ${sentence.warn ? 'text-warn' : ''}`}>{sentence.headline}</p>
      {note && <p className="text-[13.5px] text-neutral-300">{note}</p>}
      {warnings.map((w) => (
        <p key={w} role="status" className="inline-flex items-center gap-1.5 text-[13.5px] text-warn">
          <Icon name="warning" size={15} className="shrink-0" />
          {w}
        </p>
      ))}
    </div>
  )
}

const STATE_LABEL: Record<string, string> = { playing: 'Playing', paused: 'Paused', buffering: 'Waiting' }

function PlayRow({ play: p, admin, manage, asOf }: { play: LivePlay; admin: boolean; manage: boolean; asOf: number }) {
  const { title, subtitle } = itemWords(p.item)
  const link = itemLink(p.item)
  const episode = episodeLink(p.item)
  const page = episode ?? link
  const auth = useAuth()
  const [stopping, setStopping] = useState(false)
  const stop = useStopPlay()
  const machine = p.transcode?.machine
  // A repackaged play runs ffmpeg too, and converts nothing.
  const converts = p.stream.mode === 'audio' || p.stream.mode === 'transcode'
  const speed = p.transcode?.speed ?? 0
  const ahead = (p.transcode?.positionMs ?? 0) - p.positionMs
  const items: MoreItem[] = [
    ...(page ? [{ label: `Open the ${p.item.type}`, link: page }] : []),
    ...(admin ? [{ label: `${p.user.name}’s activity`, link: { to: '/activity/users/$userId' as const, params: { userId: String(p.user.id) } } }] : []),
    ...(manage ? [{ label: 'Stop this play…', divider: true, onSelect: () => setStopping(true) }] : []),
  ]
  return (
    <>
      <WatchingRow
        label={`${p.user.name} is watching ${title}${subtitle ? `, ${subtitle}` : ''}`}
        art={<Poster path={p.item.posterPath} size="w185" alt="" />}
        title={
          link ? (
            <Link {...link} className="hover:text-accent">
              {title}
            </Link>
          ) : (
            title
          )
        }
        subtitle={
          episode ? (
            <Link {...episode} className="hover:text-accent">
              {subtitle}
            </Link>
          ) : (
            subtitle
          )
        }
        person={(admin || p.user.id !== auth.user?.id) && <PersonLink person={p.user} linked={admin} className="font-semibold" />}
        place={[p.device.name, placeWords(p.network)].filter(Boolean).join(' · ')}
        how={<HowFar play={p} asOf={asOf} />}
        decision={playDecision({ mode: p.stream.mode, reasons: p.stream.reasons, step: p.stream.step, quality: p.stream.quality, network: p.network, device: p.device.name, machine })}
        state={<span className={`pill ${p.state === 'playing' ? 'pill-gold' : ''}`}>{STATE_LABEL[p.state] ?? p.state}</span>}
        menu={{ label: `More for ${p.user.name}’s play`, items }}
        hint={converts && speed > 0 ? `converting at ${speedWords(speed)}` : undefined}
      >
        <StreamColumns
          source={p.stream.source}
          stream={p.stream.stream}
          reasons={p.stream.reasons}
          facts={[
            ['Bitrate', `${rateWords(p.bandwidth)} now`],
            ['Quality', streamQuality(p.stream.quality, p.auto)],
            ...autoRows(p.auto),
            ...connectionRows(p),
            ...(p.serverPaced ? [['Delivery', 'Paced by the away limit; this rate doesn’t show spare internet speed'] as [string, string]] : []),
            ...(p.transcode && converts ? [['Converted on', [machine ?? 'This server', speed > 0 ? speedWords(speed) : 'starting', ahead > 0 ? `${clockWords(ahead)} ahead of the picture` : 'catching up'].join(' · ')] as [string, string]] : []),
            ['Encoder', (converts && p.stream.encoder) || 'Not needed'],
            ...(machine && readsWords(p.transcode?.reads) ? [['Reads the file', readsWords(p.transcode?.reads)] as [string, string]] : []),
            ['Sent', `${formatBytes(p.bytesSent)} since ${timeWords(p.startedAt)}`],
            ...(p.ip ? [['Address', p.ip, 'font-mono text-xs'] as [string, string, string]] : []),
          ]}
        />
      </WatchingRow>
      {stopping && (
        <StopDialog
          title={`Stop ${p.user.name}’s play?`}
          body={`${title}${subtitle ? `, ${subtitle}` : ''}, stops on ${p.device.name || 'their device'}. Where they are is kept, so they can pick it up again.`}
          messageFor={p.user.name}
          stop={(message) => stop.mutateAsync({ playId: p.id, message })}
          onClose={() => setStopping(false)}
        />
      )}
    </>
  )
}

/** ffmpeg's speed: "3.4× real time". */
const speedWords = (x: number) => `${x < 10 ? x.toFixed(1) : Math.round(x)}× real time`

/** How far in it is and when it ends, moving on by the second from when the server answered. */
function HowFar({ play: p, asOf }: { play: LivePlay; asOf: number }) {
  const now = useNow(1000)
  const playing = p.state === 'playing'
  const dur = p.durationMs
  const pos = Math.min(dur || Infinity, p.positionMs + (playing ? Math.max(0, now - asOf) : 0))
  const pct = dur ? Math.min(100, Math.round((pos / dur) * 100)) : 0
  return (
    <>
      <Meter share={pct / 100} label={`${pct}% watched`} />
      <p className="text-[13px] tabular-nums text-neutral-300">{[dur ? `${clockWords(pos)} of ${clockWords(dur)}` : clockWords(pos), playing && dur ? `ends ${endsAt(dur - pos, now)}` : ''].filter(Boolean).join(' · ')}</p>
    </>
  )
}

/** A recording under way: what, on which channel, how far, whose, and Watch from the start. */
function RecordingNowRow({ recording: r }: { recording: Recording }) {
  const now = useNow(15_000)
  const start = Date.parse(r.startedAt ?? r.start)
  const end = Date.parse(r.end)
  const minutes = Math.max(0, Math.round((Math.min(now, end) - start) / 60_000))
  const total = Math.max(1, Math.round((end - start) / 60_000))
  const episode = r.season != null && r.episode != null ? `S${r.season} E${r.episode}` : r.episodeTitle
  return (
    <article className="panel flex flex-wrap items-center gap-x-4 gap-y-3.5 px-3.5 py-3">
      <span aria-hidden="true" className="relative block aspect-video w-28 shrink-0 overflow-hidden rounded-lg bg-surface-2 ring-1 ring-inset ring-white/[.07]">
        {r.pictureUrl && <img src={r.pictureUrl} alt="" loading="lazy" className="size-full object-cover" />}
        <RecordingMark className="absolute left-1.5 top-1.5" />
      </span>
      <div className="flex min-w-0 flex-[1_1_260px] flex-col gap-[5px]">
        <h3 className="text-[15px] font-semibold">
          <Link to="/live-tv/recordings" className="hover:text-accent">
            {r.title}
          </Link>
          <span className="font-normal text-neutral-400"> · {[episode, [r.number, r.channelName].filter(Boolean).join(' ')].filter(Boolean).join(' · ')}</span>
        </h3>
        <Meter share={recordingProgress(r.startedAt ?? r.start, r.end, now) / 100} label={`${minutes} of ${total} minutes recorded`} />
        <p className="text-[13px] text-neutral-300">{[`${watchedWords(minutes * 60_000)} so far`, `ends ${timeOfDay(end)}`, setByWords(r)].filter(Boolean).join(' · ')}</p>
      </div>
      <Link to="/live-tv/recordings/$recordingId/watch" params={{ recordingId: r.id }} search={{ title: r.title, back: '/activity' }} className="btn btn-sm">
        Watch from the start
      </Link>
    </article>
  )
}

/** With nobody watching, what the server does next. */
function NextRecording() {
  const upcoming = useInfiniteQuery({ ...liveTVRecordingsQuery('upcoming'), staleTime: KEPT })
  const now = new Date(useNow(60_000))
  const next = nextRecording(upcoming.data?.pages.flatMap((p) => p.items) ?? [], now)
  if (!next) return null
  return (
    <section aria-labelledby="h-next" className="panel flex flex-wrap items-center gap-x-4 gap-y-2.5 px-4 py-3.5">
      <div className="min-w-0 flex-[1_1_280px]">
        <h2 id="h-next" className="text-[15px] font-semibold">
          Next: {next.title} records {next.when}
        </h2>
        <p className="mt-0.5 text-[13.5px] text-neutral-400">{next.detail}</p>
      </div>
      <Link to="/live-tv/recordings" className="btn btn-sm">
        Recordings
      </Link>
    </section>
  )
}

const earlierTodayQuery = () => ({ ...historyQuery({ from: day(0), to: day(0) }, 12), staleTime: KEPT })

/** Up to four of today's viewings, a run of episodes as one, with the day's total. */
function EarlierToday({ admin }: { admin: boolean }) {
  const auth = useAuth()
  const today = useInfiniteQuery(earlierTodayQuery())
  const page = today.data?.pages[0]
  if (!page) return null
  const entries = dayEntries(page.items, true).slice(0, 4)
  return (
    <section aria-labelledby="h-earlier">
      <Heading id="h-earlier" title="Earlier today" note={page.total ? totalWords({ viewings: page.total, playedMs: page.playedMs }) : undefined}>
        <Link to="/activity/history" className="more">
          History
          <PageChevron />
        </Link>
      </Heading>
      {entries.length ? (
        <ul className={`mt-3.5 ${rowsPanel}`}>
          {entries.map((e) => (
            <EntryRow key={e.key} entry={e} people={admin} end={<OpenLink entry={e} you={!admin || e.rows[0].user.id === auth.user?.id} />} />
          ))}
        </ul>
      ) : (
        <p className="panel mt-3.5 px-4 py-3.5 text-[13.5px] text-neutral-400">Nothing yet today. Plays show here once they end.</p>
      )}
    </section>
  )
}

/** What the server has room for, each with its bar, and the numbers behind it one press away. */
function Server({ data, tuners }: { data: LiveActivity; tuners?: Tuners }) {
  const cells = capacities(data, tuners)
  return (
    <aside aria-labelledby="h-server" className="min-w-0 flex-[1_1_340px] max-md:flex-[1_1_100%]">
      <Heading id="h-server" title="The server">
        <Link to="/settings/transcoding" className="more">
          Transcoding settings
          <PageChevron />
        </Link>
      </Heading>
      {cells.length > 0 && (
        <div className="panel mt-3.5 divide-y divide-line">
          {cells.map((c) => (
            <CapacityCell key={c.label} {...c} />
          ))}
        </div>
      )}
      <Disclosure name="More numbers">
        <div className="tech-body">
          <Facts facts={moreNumbers(data)} />
        </div>
      </Disclosure>
    </aside>
  )
}

function CapacityCell({ label, value, share, full, note, parts }: Capacity) {
  return (
    <div className="flex flex-col gap-1.5 px-4 py-3.5">
      <p className="flex items-baseline justify-between gap-3">
        <span className="min-w-0 text-sm font-semibold">{label}</span>
        <span className={`shrink-0 whitespace-nowrap text-[13.5px] tabular-nums ${full ? 'font-semibold text-warn' : 'text-neutral-300'}`}>{value}</span>
      </p>
      {share !== undefined && <Meter share={share} label={value} warn={full} />}
      {parts && (
        <ul className="mt-0.5 flex flex-col gap-[5px] text-[12.5px] text-neutral-400">
          {parts.map((p) => (
            <li key={p.name} className="flex justify-between gap-3">
              <span className="min-w-0">
                <b className="font-medium text-neutral-300">{p.name}</b>
                {p.note && ` · ${p.note}`}
              </span>
              <span className="min-w-0 text-right">{p.value}</span>
            </li>
          ))}
        </ul>
      )}
      {note && <p className="text-[12.5px] text-neutral-400">{note}</p>}
    </div>
  )
}
