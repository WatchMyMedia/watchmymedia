import { useQuery } from '@tanstack/react-query'
import { liveActivityQuery } from '../../api/activity'
import { liveTVActivityQuery, liveTVCapabilitiesQuery } from '../../api/queries'

/**
 * What is playing now, from the library and on Live TV: the section's head, Now
 * playing and what each person is watching all read it here, so they share one
 * reply and one poll.
 */
export function useLiveNow() {
  const live = useQuery(liveActivityQuery)
  const caps = useQuery(liveTVCapabilitiesQuery)
  // Live TV that is off, or not for this person, has nothing to ask.
  const tv = !!caps.data?.enabled && !!caps.data.allowed
  const channels = useQuery({ ...liveTVActivityQuery, enabled: tv })
  const sessions = channels.data?.items ?? []
  const recordings = channels.data?.recordings?.filter((r) => r.state === 'recording') ?? []
  const tuners = channels.data?.tuners
  return {
    live,
    plays: live.data?.plays ?? [],
    sessions,
    recordings,
    /** The server's tuners and what holds them, which admins are told where there is one. */
    tuners: tuners && { ...tuners, sessions, recordings },
    /** Whether this server records Live TV for this person at all. */
    records: tv && !!caps.data?.recording,
  }
}
