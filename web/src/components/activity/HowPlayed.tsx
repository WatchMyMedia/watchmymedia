import { Link } from '@tanstack/react-router'
import type { HistorySearch } from '../../pages/activity/shared'
import { viewingsWords } from '../../lib/activityWords'
import { conversionReasons, mostlyWords, reasonsNote, type ConversionReason, type PlayShare } from '../../lib/statsWords'
import { ON_SERIES, SERIES_COLOR } from '../charts/palette'
import { Ranked } from './Parts'
import { DeviceLink } from './links'
import { quietLink } from './styles'

type Conversions = Parameters<typeof conversionReasons>[0]

/**
 * How viewings were sent, a period's in Stats or one title's: the split between
 * the original, the sound converted and the video converted, and why any of it
 * was, with what each reason mostly came from. What History can be narrowed to
 * opens there, with `opens` saying which viewings these are.
 */
export function HowPlayed({ shares, conversions, opens }: { shares: readonly PlayShare[]; conversions: Conversions; opens: (these: HistorySearch) => HistorySearch }) {
  const reasons = conversionReasons(conversions)
  const most = Math.max(1, ...reasons.map((r) => r.count))
  return (
    <>
      <div role="img" aria-label={shares.map((s) => `${s.label} ${s.share}%`).join(', ')} className="flex h-[30px] gap-0.5">
        {shares.map((s) => (
          <span key={s.key} className="flex min-w-[38px] items-center overflow-hidden rounded px-2 text-[12.5px] font-semibold" style={{ flex: `${s.share} 1 0`, background: SERIES_COLOR[s.key], color: ON_SERIES[s.key] }}>
            {s.share}%
          </span>
        ))}
      </div>
      <ul className="mt-3.5 flex flex-col gap-2 text-[13.5px]">
        {shares.map((s, i) => (
          <li key={s.key} className="flex items-center gap-2">
            <i aria-hidden="true" className="block size-3 rounded-[3px]" style={{ background: SERIES_COLOR[s.key] }} />
            {/* The original is two of History's ways of sending, a file as it is and one repackaged, and it narrows by one. */}
            {s.key === 'original' ? (
              s.label
            ) : (
              <Link to="/activity/history" search={opens({ mode: s.key === 'sound' ? 'audio' : 'transcode' })} className={quietLink}>
                {s.label}
              </Link>
            )}
            <span className="text-neutral-400">{i ? s.count.toLocaleString('en-US') : viewingsWords(s.count)}</span>
          </li>
        ))}
      </ul>
      {reasons.length > 0 && (
        <>
          <h3 className="mt-[22px] text-[14.5px] font-semibold">Why it was converted</h3>
          <div className="mt-1">
            <Ranked places={false} items={reasons.map((r) => ({ key: r.key, name: r.label, detail: mostlyWords(r) && <MostlyFrom reason={r} />, amount: viewingsWords(r.count), share: r.count / most, link: { to: '/activity/history', search: opens({ reason: r.key }) } }))} />
          </div>
          <p className="mt-3 text-[13px] text-neutral-400">{[reasonsNote(reasons, conversions?.plays ?? 0), 'Each line opens those viewings in History.'].filter(Boolean).join(' ')}</p>
        </>
      )}
    </>
  )
}

/** What a reason mostly came from: a device, or a person, whose page it opens. */
export function MostlyFrom({ reason }: { reason: ConversionReason }) {
  const mostly = mostlyWords(reason)
  if (!mostly) return null
  const { before, from, after } = mostly
  return (
    <>
      {before}
      {'device' in from ? (
        <DeviceLink device={from.device} className={quietLink} />
      ) : (
        <Link to="/activity/users/$userId" params={{ userId: String(from.person.id) }} className={quietLink}>
          {from.says}
        </Link>
      )}
      {after}
    </>
  )
}
