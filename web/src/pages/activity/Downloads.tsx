import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityUsersQuery } from '../../api/activity'
import { offlineDownloadsQuery, offlineSettingsQuery, useRevokeDownload } from '../../api/offline'
import { useAuth } from '../../authContext'
import { Failed, Meter, PlainTable, type Column } from '../../components/activity/Parts'
import { PersonLink } from '../../components/activity/ViewingRow'
import { Dialog } from '../../components/Dialog'
import { Icon } from '../../components/Icon'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { Poster } from '../../components/Poster'
import { useNow } from '../../components/useNow'
import { dayName } from '../../lib/days'
import { allowedWords, byDevice, canRevoke, copyWords, deviceLine, downloadsLead, revokeWords, sizeLabel, standing, type DeviceDownloads, type Standing } from '../../lib/offline'
import { episodeLink, itemLink, itemWords } from '../../lib/viewings'
import { useActivityAdmin, useActivityManage } from './shared'

type Row = DeviceDownloads['rows'][number]
/** What Revoke was asked for, until it is answered. */
type Asking = { ids: string[]; device: string; person?: string; what?: string }

/**
 * Activity › Downloads (admins): what each device holds to watch without a
 * connection, whose it is and how much space it takes, with Revoke from an
 * admin network. A download is not a play, so none of this is in History.
 */
export function Downloads() {
  const admin = useActivityAdmin()
  const manage = useActivityManage()
  const list = useQuery({ ...offlineDownloadsQuery, enabled: admin })
  const [asking, setAsking] = useState<Asking | null>(null)
  if (!admin) return <p className="mt-6 text-neutral-400">Only the server&rsquo;s admins see everyone&rsquo;s downloads.</p>
  if (list.isPending) return <p className="mt-6 text-neutral-400">Loading…</p>
  if (list.isError) return <Failed message={list.error.message} onRetry={() => void list.refetch()} />
  const devices = byDevice(list.data.items, list.data.transfers)
  if (!devices.length) return <None />
  return (
    <div className="pt-5">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <p className="mr-auto text-[17px] font-semibold tracking-[-.01em]">{downloadsLead(devices)}</p>
        <WhoCanDownload />
      </div>
      <div className="mt-4 grid gap-4">
        {devices.map((d) => (
          <Device key={d.key} device={d} manage={manage} ask={setAsking} />
        ))}
      </div>
      <p className="mt-4 max-w-[760px] text-[13px] text-neutral-400">Revoking a download removes it from the device the next time the app there reaches this server. The file in the library is not touched.</p>
      {asking && <Revoke {...asking} onClose={() => setAsking(null)} />}
    </div>
  )
}

function WhoCanDownload() {
  return (
    <Link to="/settings/users" className="btn btn-sm">
      Who can download
    </Link>
  )
}

const TONES: Record<Standing['tone'], string> = { plain: 'text-neutral-200', warn: 'text-warn', accent: 'text-accent', muted: 'text-neutral-400' }

function Device({ device: d, manage, ask }: { device: DeviceDownloads; manage: boolean; ask: (what: Asking) => void }) {
  const auth = useAuth()
  const now = new Date(useNow(60_000))
  const id = useId()
  const person = d.user?.name
  const revocable = manage ? d.rows.filter((r) => canRevoke(r.download)).map((r) => r.download.id) : []
  const items: MoreItem[] = [
    ...(d.user
      ? [
          { label: `${d.user.name}’s activity`, link: { to: '/activity/users/$userId' as const, params: { userId: String(d.user.id) } } },
          { label: `Settings for ${d.user.name}`, link: { to: '/settings/users/$' as const, params: { _splat: String(d.user.id) } } },
        ]
      : []),
    ...(revocable.length > 1 ? [{ label: `Revoke all ${revocable.length} downloads…`, divider: true, onSelect: () => ask({ ids: revocable, device: d.name, person }) }] : []),
  ]
  const columns: Column<Row>[] = [
    { head: 'Title', className: 'w-[38%] @max-[720px]:w-[42%]', cell: ({ download }) => <Title item={download.item} /> },
    { head: 'Quality', wide: true, className: 'w-[13%]', cell: ({ download }) => copyWords(download.quality) },
    { head: 'Size', className: 'w-[13%] @max-[720px]:w-[21%]', cell: ({ download }) => sizeLabel(download.sizeBytes, download.sizeEstimated) },
    { head: 'Downloaded', wide: true, className: 'w-[13%]', cell: ({ download, transfer }) => <span className="text-neutral-400">{transfer ? 'Now' : download.completedAt ? dayName(download.completedAt, now) : 'Not yet'}</span> },
    { head: 'Where it stands', cell: ({ download, transfer }) => <Stands {...standing(download, transfer, now, auth.user?.name)} /> },
    { head: 'More', said: true, className: 'w-[52px] text-right', cell: ({ download }) => <RowMenu row={download} onRevoke={manage && canRevoke(download) ? (what) => ask({ ids: [download.id], device: d.name, person, what }) : undefined} /> },
  ]
  return (
    <section aria-labelledby={id} className="panel @container relative has-[[role=menu]]:z-20">
      <div className="flex items-start gap-3 px-3.5 py-3.5">
        <div className="min-w-0 flex-1">
          <h2 id={id} className="text-base font-[650]">
            {d.name}
          </h2>
          <p className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13.5px]">
            {d.user ? <PersonLink person={d.user} className="font-semibold" /> : <span className="text-neutral-400">Someone removed</span>}
            <span className="text-neutral-400">{deviceLine(d, now)}</span>
          </p>
        </div>
        {items.length > 0 && <MoreMenu label={`More for ${d.name}`} look="row" align="right" items={items} />}
      </div>
      <div className="border-t border-line">
        <PlainTable label={`Downloads on ${d.name}`} columns={columns} rows={d.rows} rowKey={(r) => r.download.id} />
      </div>
    </section>
  )
}

function Title({ item }: { item: Row['download']['item'] }) {
  const { title, subtitle } = itemWords(item)
  const link = itemLink(item)
  return (
    <span className="flex items-center gap-3">
      <span className="w-[34px] shrink-0 @max-[720px]:hidden" aria-hidden="true">
        <Poster path={item.posterPath} size="w92" alt="" className="rounded" />
      </span>
      <span className="min-w-0 break-words">
        <span className="block text-sm font-medium">
          {link ? (
            <Link {...link} className="hover:text-accent">
              {title}
            </Link>
          ) : (
            title
          )}
        </span>
        <span className="block text-[12.5px] text-neutral-400">{subtitle}</span>
      </span>
    </span>
  )
}

function Stands({ text, tone, share, note }: Standing) {
  return (
    <span className={`flex max-w-[220px] flex-col gap-1.5 ${TONES[tone]}`}>
      {text}
      {share !== undefined && <Meter share={share} label={text} />}
      {note && <span className="text-[12.5px] text-neutral-400">{note}</span>}
    </span>
  )
}

function RowMenu({ row, onRevoke }: { row: Row['download']; onRevoke?: (what: string) => void }) {
  const { title, subtitle } = itemWords(row.item)
  const page = episodeLink(row.item) ?? itemLink(row.item)
  const what = [title, subtitle].filter(Boolean).join(', ')
  const items: MoreItem[] = [
    ...(page ? [{ label: `Open the ${row.item.type}`, link: page }] : []),
    ...(onRevoke ? [{ label: 'Revoke this download…', divider: !!page, onSelect: () => onRevoke(what) }] : []),
  ]
  return items.length ? <MoreMenu label={`More for ${what}`} look="row" align="right" items={items} /> : null
}

function Revoke({ ids, device, person, what, onClose }: Asking & { onClose: () => void }) {
  const revoke = useRevokeDownload()
  const { title, body, after } = revokeWords(ids.length, device, person)
  return (
    <Dialog title={title} subtitle={what ?? `On ${device}`} onClose={onClose} width="max-w-[34rem]">
      <div className="space-y-4 px-6 pb-6 pt-4">
        <p className="text-[15px] leading-relaxed text-neutral-200">{body}</p>
        <p className="text-sm leading-relaxed text-neutral-400">{after}</p>
        {revoke.isError && (
          <p role="alert" className="text-sm text-red-400">
            {revoke.error.message}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className="btn">
            Cancel
          </button>
          <button type="button" onClick={() => revoke.mutate(ids, { onSuccess: onClose })} disabled={revoke.isPending} className="btn btn-primary">
            {revoke.isPending ? 'Revoking…' : 'Revoke'}
          </button>
        </div>
      </div>
    </Dialog>
  )
}

/** Nobody has downloaded anything: what would show here, and who may. */
function None() {
  const settings = useQuery(offlineSettingsQuery)
  const people = useQuery(activityUsersQuery)
  return (
    <section aria-labelledby="h-none" className="panel mt-5 flex flex-col items-center gap-3 px-6 py-14 text-center">
      <span aria-hidden="true" className="grid size-14 place-items-center rounded-full bg-raise text-neutral-300">
        <Icon name="download" size={24} />
      </span>
      <h2 id="h-none" className="text-[19px] font-[650]">
        No downloads yet
      </h2>
      <p className="max-w-[520px] text-[14.5px] leading-[1.55] text-neutral-300">
        When someone saves a movie or an episode to a phone or tablet to watch without a connection, it shows here with the device it is on and the space it takes.
      </p>
      {settings.data && people.data && <p className="text-[13.5px] text-neutral-400">{allowedWords(settings.data.access, people.data.items)}</p>}
      <WhoCanDownload />
    </section>
  )
}
