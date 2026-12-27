import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityDeviceQuery, historyQuery, type HistoryRow } from '../../api/activity'
import type { components } from '../../api/schema'
import { useAuth } from '../../authContext'
import { Trail } from '../../components/activity/ActivityHead'
import { Address } from '../../components/activity/Address'
import { Disclosure, Failed, Figures, Heading, Nothing, Ranked, type Asked } from '../../components/activity/Parts'
import { TownsCredit } from '../../components/activity/PlacesCredit'
import { EntryRow, OpenLink } from '../../components/activity/ViewingRow'
import { WatchingNowLine } from '../../components/activity/WatchingNowLine'
import { PersonLink } from '../../components/activity/links'
import { quietLink, rowsPanel, smallButton } from '../../components/activity/styles'
import { useWatchingOn } from '../../components/activity/useWatchingNow'
import { PageChevron } from '../../components/Icon'
import { useNow } from '../../components/useNow'
import { deviceWords, placeWords, viewingsWords, waitWords, watchedWords } from '../../lib/activityWords'
import { addressesWords, newestOnly, onNetwork, viewingsLast } from '../../lib/addressWords'
import { whenShort } from '../../lib/days'
import { asItIs, firstUsedWords, mainReason, noTroubleWords, usedWords } from '../../lib/deviceWords'
import { count } from '../../lib/format'
import { conversionReasons } from '../../lib/statsWords'
import { beganAt, dayEntries, runSent } from '../../lib/viewings'
import { AdminsOnly } from './AdminsOnly'

type Detail = components['schemas']['ActivityDeviceDetail']

/** One device (admins): how its plays went, why it converts, what it played lately and where it connects from. */
export function Device({ deviceId }: { deviceId: number | undefined }) {
  return (
    <AdminsOnly what="everyone’s activity">
      {deviceId ? (
        <One deviceId={deviceId} />
      ) : (
        <>
          <Up here="A device" />
          <Nothing>{GONE}</Nothing>
        </>
      )}
    </AdminsOnly>
  )
}

const Up = ({ here }: { here: string }) => <Trail up={{ to: '/activity/devices', label: 'Devices' }} here={here} />

const GONE = 'Nothing in the history was played on this device. Its viewings may have been deleted.'

function One({ deviceId }: { deviceId: number }) {
  // Both at once: what it played doesn't wait to be told what it is.
  const device = useQuery(activityDeviceQuery(deviceId))
  const recent = useInfiniteQuery({ ...historyQuery({ device: deviceId }, 12), staleTime: 60_000 })
  const watching = useWatchingOn()([deviceId])
  const now = new Date(useNow(60_000))
  if (!device.data)
    return (
      <>
        <Up here="A device" />
        {device.isPending && <p className="mt-6 text-neutral-400">Loading…</p>}
        <Failed of={device} gone={GONE} />
      </>
    )
  const d = device.data
  const { name } = d.device
  return (
    <>
      <Up here={name} />
      <header className="flex flex-wrap items-start gap-x-[18px] gap-y-3.5 pt-6">
        <div className="min-w-0 flex-[1_1_320px] max-md:flex-[1_1_200px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">{name}</h1>
          <p className="mt-[3px] text-[14.5px] text-neutral-300">{[deviceWords(d.device), firstUsedWords(d.firstSeenAt, now)].filter(Boolean).join(' · ')}</p>
          <div className="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[13.5px]">
            <PersonLink person={d.user} className="font-semibold" />
            {watching ? <WatchingNowLine now={watching} /> : <span className="text-neutral-400">{[usedWords(d.lastPlayedAt, now), d.network && placeWords(d)].filter(Boolean).join(' · ')}</span>}
          </div>
        </div>
        <Link to="/activity/history" search={{ device: deviceId }} className={smallButton}>
          Its viewings in History
        </Link>
      </header>

      <HowItWent deviceId={deviceId} device={d} />

      <div className="mt-7 flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-7 max-md:flex-[1_1_100%]">
          <Converts deviceId={deviceId} device={d} />
          <Lately deviceId={deviceId} owner={d.user.id} of={recent} rows={recent.data?.pages[0]?.items} now={now} />
        </div>
        {d.addresses.length > 0 && (
          <aside className="min-w-0 flex-[1_1_340px] max-md:flex-[1_1_100%]">
            <Addresses addresses={d.addresses} now={now} />
          </aside>
        )}
      </div>
      <TownsCredit rows={[d, ...d.addresses]} />
    </>
  )
}

/** Its last 30 days in one strip: how much, how much of it as the file is, how soon it starts, and its trouble. */
function HowItWent({ deviceId, device: { device, last30Days: p } }: { deviceId: number; device: Detail }) {
  const share = asItIs(p)
  return (
    <section aria-label={`${device.name} in the last 30 days`} className="panel mt-[22px]">
      <Figures
        items={[
          { label: 'Last 30 days', value: p.viewings ? watchedWords(p.playedMs) : 'Nothing', note: p.viewings > 0 && viewingsWords(p.viewings) },
          ...(share === undefined ? [] : [{ label: 'Played as the file is', value: `${share}%`, note: `${count(p.original)} of ${viewingsWords(p.viewings)}` }]),
          ...(p.startMs === undefined ? [] : [{ label: 'Starts in', value: waitWords(p.startMs), note: `typically${p.slowStartMs === undefined ? '' : ` · 9 in 10 within ${waitWords(p.slowStartMs)}`}` }]),
          ...(p.viewings
            ? [
                {
                  label: 'Trouble',
                  value: p.troubled ? viewingsWords(p.troubled) : noTroubleWords(p),
                  note: p.troubled > 0 && (
                    <Link to="/activity/history" search={{ device: deviceId, trouble: true, days: 30 }} className={quietLink}>
                      Open {p.troubled === 1 ? 'it' : 'them'}
                    </Link>
                  ),
                },
              ]
            : []),
        ]}
      />
    </section>
  )
}

/** Why its plays of the last 30 days were converted, each reason with the way to those viewings. */
function Converts({ deviceId, device: { device, conversions, last30Days } }: { deviceId: number; device: Detail }) {
  const reasons = conversionReasons(conversions)
  if (!reasons.length) return null
  // Another reason comes last whatever its size.
  const most = Math.max(...reasons.map((r) => r.count))
  const main = mainReason(device.name, reasons, conversions.plays, last30Days.viewings)
  return (
    <section aria-labelledby="h-why">
      <Heading id="h-why" title="Why it converts" note={`${count(conversions.plays)} of its ${viewingsWords(last30Days.viewings)}`} />
      <div className="panel mt-3.5 px-[18px] pb-3 pt-2">
        {main && <p className="max-w-[680px] pb-1 pt-2 text-[15px] leading-[1.55]">{main}</p>}
        <Ranked places={false} items={reasons.map((r) => ({ key: r.key, name: r.label, link: { to: '/activity/history', search: { device: deviceId, reason: r.key, days: 30 } }, amount: viewingsWords(r.count), share: r.count / most }))} />
        {reasons.length > 1 && <p className="pt-1.5 text-[13px] text-neutral-400">A viewing can have more than one reason. Each line opens those viewings.</p>}
      </div>
    </section>
  )
}

/** What it played lately, each saying how it was sent: that it was here is the page's. */
function Lately({ deviceId, owner, of, rows, now }: { deviceId: number; owner: number; of: Asked; rows?: readonly HistoryRow[]; now: Date }) {
  const you = useAuth().user?.id === owner
  const entries = dayEntries(rows ?? [], true).slice(0, 5)
  return (
    <section aria-labelledby="h-lately">
      <Heading id="h-lately" title="Lately">
        <Link to="/activity/history" search={{ device: deviceId }} className="more">
          All of its viewings
          <PageChevron />
        </Link>
      </Heading>
      {entries.length > 0 && (
        <ul className={`mt-3.5 ${rowsPanel}`}>
          {entries.map((e) => (
            <EntryRow key={e.key} entry={e} people={false} dated at={whenShort(beganAt(e.rows[0]), now)} where={runSent(e.rows)} end={<OpenLink entry={e} you={you} admin />} />
          ))}
        </ul>
      )}
      {!rows ? <Failed of={of} /> : !entries.length && <Nothing>Nothing yet.</Nothing>}
    </section>
  )
}

/** The addresses it played from, closed until asked for, each opening what else is known of it. */
function Addresses({ addresses, now }: { addresses: Detail['addresses']; now: Date }) {
  const more = newestOnly(addresses)
  return (
    <Disclosure name="Where it connects from" hint={<span className="hint">{addressesWords(addresses)}</span>} className="tech">
      <div className="px-4 py-1.5">
        <ul className="divide-y divide-line">
          {addresses.map((a) => (
            <li key={a.ip} className="flex items-baseline justify-between gap-3 py-2.5 text-[13.5px]">
              <span className="min-w-0">
                <Address ip={a.ip} network={a.network} />
                {a.network && <span className="block text-[12.5px] text-neutral-400">{onNetwork(a)}</span>}
              </span>
              <span className="shrink-0 text-[13px] tabular-nums text-neutral-400">{viewingsLast(a, now)}</span>
            </li>
          ))}
        </ul>
        {more && <p className="pb-2 pt-1 text-[13px] text-neutral-400">{more}</p>}
      </div>
    </Disclosure>
  )
}
