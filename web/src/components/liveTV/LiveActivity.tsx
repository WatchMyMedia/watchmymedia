import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { liveTVActivityQuery } from '../../api/queries'
import { stopLiveAsAdmin, type LiveSession } from '../../api/liveTV'
import { useAuth } from '../../authContext'
import { clockWords, liveDecision } from '../../lib/activityWords'
import { formatBytes } from '../../lib/format'
import { episodeLine, nowAndNext, timeOfDay, timeRange } from '../../lib/liveGuide'
import { Facts } from '../activity/Parts'
import { StopDialog } from '../activity/StopDialog'
import { PersonLink } from '../activity/links'
import { WatchingRow } from '../activity/WatchingRow'
import { LiveMark } from '../Marks'
import { useNow } from '../useNow'

/** Live TV viewers on their own (the live player's tuner-busy panel); canStop (an admin on an admin network) adds Stop. */
export function LiveActivity({ canStop }: { canStop: boolean }) {
  const activity = useQuery(liveTVActivityQuery)
  if (activity.isPending || !activity.data?.items.length) return activity.isError ? <p role="alert" className="text-warn">Live TV activity: {activity.error.message}</p> : null
  return (
    <section className="grid gap-3" aria-label="Live TV viewers">
      {activity.data.items.map((session) => (
        <LiveSessionRow key={session.id} session={session} canStop={canStop} people={canStop} />
      ))}
    </section>
  )
}

/**
 * Someone watching a channel: what is on and where, since when, how it is sent
 * in words, and the stream's numbers one press away. `people` names who, for
 * admins; anyone else sees only their own.
 */
export function LiveSessionRow({ session: s, canStop, people }: { session: LiveSession; canStop: boolean; people: boolean }) {
  const queryClient = useQueryClient()
  const you = useAuth().user?.id === s.userId
  // The minute is enough for what is on; a paused channel counts down by the second.
  const now = useNow(s.paused ? 1000 : 30_000)
  const [stopping, setStopping] = useState(false)
  const on = nowAndNext(s.channel, now).now
  const tuning = s.state === 'starting' || s.state === 'tuning'
  const channel = [s.channel.number, s.channel.name].filter(Boolean).join(' ')
  const line = s.paused
    ? `Paused${s.pauseRemainingSeconds ? ` · the tuner frees in ${clockWords(s.pauseRemainingSeconds * 1000)}` : ''}`
    : `${tuning ? 'Tuning' : `Watching since ${timeOfDay(Date.parse(s.startedAt))}`} · holds one tuner`
  return (
    <>
      <WatchingRow
        label={`${s.userName} is watching ${channel}${on ? `, ${on.title}` : ''}`}
        art={
          <span aria-hidden="true" className="grid aspect-square w-full place-items-center rounded-lg bg-surface-2 text-[19px] font-bold tracking-[-.02em] ring-1 ring-inset ring-white/[.07]">
            {s.channel.number || 'TV'}
          </span>
        }
        title={
          <Link to="/live-tv/watch/$channelId" params={{ channelId: s.channel.id }} className="hover:text-accent">
            {on?.title ?? s.channel.name ?? channel}
          </Link>
        }
        subtitle={[channel, on ? timeRange(Date.parse(on.start), Date.parse(on.end)) : '', on ? episodeLine(on) : ''].filter(Boolean).join(' · ')}
        person={people && <PersonLink person={{ id: s.userId, name: s.userName }} className="font-semibold" />}
        place={s.clientName || 'A player'}
        how={<p className="text-[13px] tabular-nums text-neutral-300">{line}</p>}
        decision={liveDecision(s, false)}
        state={<LiveMark />}
        menu={{
          label: `More for ${you ? 'your' : `${s.userName}’s`} channel`,
          items: [
            ...(people && s.userId ? [{ label: `${s.userName}’s activity`, link: { to: '/activity/users/$userId' as const, params: { userId: String(s.userId) } } }] : []),
            ...(canStop ? [{ label: 'Stop this play…', divider: true, onSelect: () => setStopping(true) }] : []),
          ],
        }}
      >
        <div className="tech-body pt-3">
          <Facts
            facts={[
              ['Quality', s.automatic ? `Automatic · ${s.actualQuality === 'original' ? 'Original' : s.actualQuality ? `${s.actualQuality}p` : 'starting'}` : `Up to ${s.quality}p`],
              ...(s.renditionHeight ? [['Sent', `${s.renditionHeight}p${s.renditionBitrate ? ` · ${(s.renditionBitrate / 1_000_000).toFixed(1)} Mb/s` : ''}`] as [string, string]] : []),
              ['Buffered', `${formatBytes(s.bufferBytes)}${s.bufferSeconds ? ` · ${s.bufferSeconds} s` : ''}`],
            ]}
          />
        </div>
      </WatchingRow>
      {stopping && (
        <StopDialog
          title={`Stop ${you ? 'your' : `${s.userName}’s`} channel?`}
          body="Stop this play and free its tuner?"
          stop={() => stopLiveAsAdmin(s.id).then(() => queryClient.invalidateQueries({ queryKey: liveTVActivityQuery.queryKey }))}
          onClose={() => setStopping(false)}
        />
      )}
    </>
  )
}
