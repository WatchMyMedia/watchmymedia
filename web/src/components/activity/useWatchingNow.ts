import { useQuery } from '@tanstack/react-query'
import { itemLink, liveActivityQuery } from '../../api/activity'
import { liveTVActivityQuery, liveTVCapabilitiesQuery } from '../../api/queries'
import { itemShort, soFarWords } from '../../lib/viewings'

/** What someone is watching now: a title and how far in, or a channel. */
export type WatchingNow = {
  title: string
  live: boolean
  /** Its page: the title's, or the channel. */
  link?: NonNullable<ReturnType<typeof itemLink>> | { to: '/live-tv/watch/$channelId'; params: { channelId: string } }
  /** "on Living Room TV, 18 of 48 min in". */
  where: string
  deviceId?: number
}

/** What each person is watching now, from Now playing's own replies, which the section's head already asks for. */
export function useWatchingNow(): (userId: number) => WatchingNow | undefined {
  const live = useQuery(liveActivityQuery)
  const caps = useQuery(liveTVCapabilitiesQuery)
  const liveTV = useQuery({ ...liveTVActivityQuery, enabled: !!caps.data?.enabled && !!caps.data.allowed })
  return (userId) => {
    const play = live.data?.plays.find((p) => p.user.id === userId)
    if (play)
      return { title: itemShort(play.item), live: false, link: itemLink(play.item) ?? undefined, where: [play.device.name && `on ${play.device.name}`, soFarWords(play.positionMs, play.durationMs)].filter(Boolean).join(', '), deviceId: play.device.id }
    const session = liveTV.data?.items.find((s) => s.userId === userId)
    if (!session) return undefined
    const { channel } = session
    return { title: [[channel.number, channel.name].filter(Boolean).join(' '), channel.now?.title].filter(Boolean).join(' · '), live: true, link: { to: '/live-tv/watch/$channelId', params: { channelId: channel.id } }, where: session.clientName && `on ${session.clientName}` }
  }
}
