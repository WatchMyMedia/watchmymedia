import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { titleQuery, type TitleDetail, type TitleKind } from '../../api/stats'
import { Trail } from '../../components/activity/ActivityHead'
import { HowPlayed } from '../../components/activity/HowPlayed'
import { KeptLine } from '../../components/activity/KeptLine'
import { Bar, Choice, Disclosure, Failed, Heading, Nothing, PlainTable, type Column } from '../../components/activity/Parts'
import { DeviceLink, PersonLink } from '../../components/activity/links'
import { quietLink, rowsPanel, smallButton } from '../../components/activity/styles'
import { MoreMenu } from '../../components/MoreMenu'
import { Poster } from '../../components/Poster'
import { useNow } from '../../components/useNow'
import { peopleWords, viewingsWords } from '../../lib/activityWords'
import { count, formatBytes, plural } from '../../lib/format'
import { playShares } from '../../lib/statsWords'
import { sizeAndRate } from '../../lib/titlePage'
import { episodeLink, itemLink } from '../../lib/titles'
import { episodeName, episodesNote, fileEpisodes, filesBySeason, filesTogether, formatWords, gotTo, knownWords, noFiles, openSeason, outOf, seasonName, sentLines, titleFacts, titleSentence, viewingsKept, watchersNote, watcherWhen, whyConverted } from '../../lib/titlesWords'
import { AdminsOnly } from './AdminsOnly'
import { onlyTitle, type StatsSearch } from './shared'

type Season = TitleDetail['seasons'][number]
type Episode = Season['episodes'][number]
type File = TitleDetail['files'][number]

/** One of the library's titles (admins): who watched it and how far each got, how it played, and its files. It changes none of them. `search` is the list it was opened from, which the trail goes back to. */
export function Title({ kind, id, search = {} }: { kind: TitleKind | undefined; id: number | undefined; search?: StatsSearch }) {
  return (
    <AdminsOnly what="everyone’s activity">
      {kind && id ? (
        <One kind={kind} id={id} search={search} />
      ) : (
        <>
          <Up search={search} here="A title" />
          <Nothing>{GONE}</Nothing>
        </>
      )}
    </AdminsOnly>
  )
}

const Up = ({ search, here }: { search: StatsSearch; here: string }) => <Trail up={{ to: '/activity/stats', search: { ...search, view: 'library' }, label: 'Stats' }} here={here} />

const GONE = 'This title isn’t in the library, and nothing in the history is of it.'

function One({ kind, id, search }: { kind: TitleKind; id: number; search: StatsSearch }) {
  const title = useQuery(titleQuery(kind, id))
  const now = new Date(useNow(60_000))
  if (!title.data)
    return (
      <>
        <Up search={search} here={kind === 'movie' ? 'A movie' : 'A show'} />
        {title.isPending && <p className="mt-6 text-neutral-400">Loading…</p>}
        <Failed of={title} gone={GONE} />
      </>
    )
  const d = title.data
  const known = knownWords(d.knownFrom, now)
  return (
    <>
      <Up search={search} here={d.title} />
      <header className="flex flex-wrap items-start gap-x-[18px] gap-y-3.5 pt-6">
        <Poster path={d.posterPath} size="w185" alt="" className="w-[72px]! shrink-0" />
        <div className="min-w-0 flex-[1_1_320px] max-md:flex-[1_1_200px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">
            {d.title}
            {d.year && <span className="font-normal text-neutral-400"> {d.year}</span>}
          </h1>
          <p className="mt-[3px] text-[14.5px] text-neutral-300">{titleFacts(d)}</p>
          <p className="mt-2.5 text-[15px]">{titleSentence(d, now)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {!!d.libraryId && (
            <Link {...itemLink({ type: kind, ...(kind === 'movie' ? { movieId: id } : { showId: id }) })!} className={smallButton}>
              Open the {kind}
            </Link>
          )}
          <MoreMenu label="More" look="more" align="right" items={[{ label: 'Every viewing in History', link: { to: '/activity/history', search: onlyTitle(d) } }]} />
        </div>
      </header>

      {d.keptFrom && d.watchers.length > 0 && <KeptLine>{viewingsKept(d.keptFrom, now)}</KeptLine>}
      {/* What nobody is known to have watched may have been, before the server kept count. */}
      {!d.watchers.length && known && <p className="mt-3.5 text-[13px] text-neutral-400">{known}</p>}

      <div className="mt-7 flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-7 max-md:flex-[1_1_100%]">
          {d.watchers.length > 0 && <WhoWatched title={d} now={now} />}
          {d.watchers.length > 0 && d.seasons.length > 0 && <Episodes title={d} />}
          <Files title={d} />
        </div>
        {d.viewings > 0 && (
          <aside aria-labelledby="h-how" className="min-w-0 flex-[1_1_340px] max-md:flex-[1_1_100%]">
            <Heading id="h-how" title="How it played" note={viewingsWords(d.viewings)} />
            <div className="panel mt-3.5 p-[18px]">
              <HowPlayed shares={playShares(sentLines(d))} conversions={d.conversions} opens={(these) => ({ ...onlyTitle(d), ...these })} />
              {!!d.troubled && (
                <p className="mt-[18px]">
                  <Link to="/activity/history" search={{ ...onlyTitle(d), trouble: true }} className="pill pill-warn hover:bg-warn/25">
                    {viewingsWords(d.troubled)} had trouble
                  </Link>
                </p>
              )}
            </div>
          </aside>
        )}
      </div>
    </>
  )
}

/** A line a person: how far they are, with a bar of it, and when they watched it last. */
function WhoWatched({ title: d, now }: { title: TitleDetail; now: Date }) {
  return (
    <section aria-labelledby="h-who">
      <Heading id="h-who" title="Who watched" note={watchersNote(d)} />
      <ul className={`mt-3.5 ${rowsPanel}`}>
        {d.watchers.map((w) => {
          const { words, share } = gotTo(w, d)
          return (
            <li key={w.user.id || w.user.name} className="flex flex-wrap items-center gap-x-5 gap-y-1.5 px-4 py-3 text-[13.5px]">
              <PersonLink person={w.user} className="flex-[1_1_140px] font-semibold @max-[680px]:min-w-[90px] @max-[680px]:basis-0" />
              <span className="flex-[2_1_220px] @max-[680px]:order-last @max-[680px]:basis-full">
                {words}
                {share !== undefined && <Bar share={share} className="mt-1.5" />}
              </span>
              <span className="flex-[1.5_1_250px] text-right text-neutral-400 @max-[680px]:basis-full @max-[680px]:text-left">
                {watcherWhen(w, now)}
                {w.viewings > 0 && w.user.id > 0 && (
                  <>
                    {' · '}
                    <Link to="/activity/history" search={{ user: w.user.id, ...onlyTitle(d) }} className={`${quietLink} whitespace-nowrap`}>
                      {viewingsWords(w.viewings)}
                    </Link>
                  </>
                )}
              </span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** A season at a time, each episode with how many of the show's watchers got to it: where the bars shorten, people stopped. */
function Episodes({ title: d }: { title: TitleDetail }) {
  const [picked, setPicked] = useState<string>()
  const number = picked ?? String(openSeason(d))
  const season = d.seasons.find((s) => String(s.number) === number) ?? d.seasons[0]
  const troubled = season.episodes.some((e) => e.troubled > 0)
  const cols: Column<Episode>[] = [
    { head: 'Episode', className: 'w-[36%] @max-[720px]:w-[44%]', cell: (e) => <EpisodeLink show={d.id} season={season.number} episode={e} /> },
    {
      head: 'Watched by',
      className: 'w-[28%] @max-[720px]:w-[30%]',
      cell: (e) => (
        <span className={`block max-w-[220px] ${e.people ? '' : 'text-neutral-400'}`}>
          {e.people ? peopleWords(e.people) : 'Nobody'}
          <Bar share={e.people / d.watchers.length} className="mt-1.5" />
        </span>
      ),
    },
    { head: 'Finished', wide: true, className: 'whitespace-nowrap', cell: (e) => outOf(e.finished, e.people) },
    { head: 'Viewings', wide: troubled, className: 'text-right tabular-nums', cell: (e) => <Viewings episode={e} /> },
    ...(troubled ? [{ head: 'Trouble', className: '@max-[720px]:w-[26%]', cell: (e: Episode) => <Viewings episode={e} trouble /> }] : []),
  ]
  return (
    <section aria-labelledby="h-episodes">
      <Heading id="h-episodes" title="Episodes" note={episodesNote(d.watchers.length)}>
        {d.seasons.length > 1 && (
          <div className="ml-auto min-w-0 max-md:ml-0 max-md:basis-full">
            <Choice label="Season" options={d.seasons.map((s) => [String(s.number), seasonName(s)] as const)} value={String(season.number)} onPick={setPicked} />
          </div>
        )}
      </Heading>
      <div className="panel @container mt-3.5 overflow-x-auto">
        <PlainTable label={`${seasonName(season)}, episode by episode`} columns={cols} rows={season.episodes} rowKey={(e, i) => e.id || `at ${i}`} />
      </div>
    </section>
  )
}

/** An episode by its number and name, linked to its page while the library has it. */
function EpisodeLink({ show, season, episode: e }: { show: number; season: number; episode: Episode }) {
  const link = e.gone ? null : episodeLink({ type: 'episode', showId: show, seasonNumber: season, episodeId: e.id })
  return (
    <>
      {link ? (
        <Link {...link} className="font-medium hover:text-accent">
          {episodeName(e)}
        </Link>
      ) : (
        <span className="font-medium">{episodeName(e)}</span>
      )}
      {e.gone && <span className="block text-[12.5px] text-neutral-400">No file of it now</span>}
    </>
  )
}

/** An episode's viewings, or those that had trouble, opening them in History while it can be narrowed to the episode. */
function Viewings({ episode: { id, viewings, troubled }, trouble = false }: { episode: Episode; trouble?: boolean }) {
  const n = trouble ? troubled : viewings
  const look = trouble ? 'pill pill-warn' : quietLink
  if (!n) return !trouble && <span className="text-neutral-400">0</span>
  // Under its heading the number is enough to see.
  const words = (
    <>
      {count(n)}
      <span className="sr-only">
        {viewingsWords(n).replace(/^\S+/, '')}
        {trouble && ' had trouble'}
      </span>
    </>
  )
  return id ? (
    <Link to="/activity/history" search={{ episode: id, ...(trouble ? { trouble: true as const } : {}) }} className={`${look} ${trouble ? 'hover:bg-warn/25' : ''}`}>
      {words}
    </Link>
  ) : (
    <span className={trouble ? look : ''}>{words}</span>
  )
}

/** Why its files are converted where they are, and each file with its format and size: a show's by season, closed until asked for. */
function Files({ title: d }: { title: TitleDetail }) {
  const bySeason = d.kind === 'show' ? filesBySeason(d) : []
  return (
    <section aria-labelledby="h-files">
      <Heading id="h-files" title="The files" note={d.files.length > 0 && `${plural(d.files.length, 'file')} · ${formatBytes(d.bytes)}`} />
      {d.devices.length > 0 && (
        <ul className="mt-3 flex max-w-[760px] flex-col gap-1.5 text-[14.5px] leading-[1.55]">
          {d.devices.map((v) => {
            const { before, after } = whyConverted(v, d.files, d.devices)
            return (
              <li key={v.device.id ?? v.device.name}>
                {before}
                <DeviceLink device={v.device} className={quietLink} />
                {after}
              </li>
            )
          })}
        </ul>
      )}
      {!d.files.length ? (
        <p className="mt-3 max-w-[760px] text-sm text-neutral-400">{noFiles(d)}</p>
      ) : d.kind === 'movie' ? (
        <div className="panel @container mt-3.5 overflow-x-auto">
          <FileTable files={d.files} />
        </div>
      ) : (
        bySeason.map((s) => (
          <Disclosure key={s.key} name={s.name} hint={<span className="hint min-w-0 flex-[1_1_8rem]">{filesTogether(s.files)}</span>} opened={bySeason.length === 1}>
            <div className="@container overflow-x-auto">
              <FileTable files={s.files} />
            </div>
          </Disclosure>
        ))
      )}
    </section>
  )
}

const FILE_COLUMNS: Column<File>[] = [
  {
    head: 'File',
    className: 'w-[46%] @max-[720px]:w-[48%]',
    cell: (f) => (
      <>
        {f.episodes && <b className="font-semibold">{fileEpisodes(f)} </b>}
        <span className="text-neutral-300 [overflow-wrap:anywhere]">{f.name}</span>
      </>
    ),
  },
  { head: 'Format', className: '@max-[720px]:w-[28%]', cell: formatWords },
  { head: 'Size', className: 'w-[21%] text-right tabular-nums @max-[720px]:w-[24%]', cell: (f) => sizeAndRate({ size: f.bytes, durationMs: f.durationMs }) },
]

const FileTable = ({ files }: { files: readonly File[] }) => <PlainTable label="Files" columns={FILE_COLUMNS} rows={files} rowKey={(f) => f.id} />
