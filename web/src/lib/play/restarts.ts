import { withRequestTimeout } from '../requestTimeout'

/**
 * Asking for a play again by itself after its stream failed: how often, and
 * what says the stream is gone. The web player, the Cast receiver and the TV
 * app share it.
 */

const MAX_RESTARTS = 2

/** How long after the last one a play that goes on well has all its restarts back. */
export const RESTART_RESET_MS = 60_000

/** Counts a play's restarts. Times are milliseconds. */
export class Restarts {
  private taken = 0
  private takenAt = 0

  /** Takes one; false when there is none left. */
  take(now: number): boolean {
    if (this.taken >= MAX_RESTARTS) return false
    this.taken++
    this.takenAt = now
    return true
  }

  /** The picture is moving. */
  playing(now: number) {
    if (now - this.takenAt >= RESTART_RESET_MS) this.taken = 0
  }
}

/**
 * Whether the status of a stream's playlist or segment says the server no
 * longer has the stream. One can end part way through a film: its conversion
 * moved to a machine whose video can't follow on from what the player has.
 * The server then answers 410 for all of it (servers up to 3.6 answer 404), and expects the
 * same play to be asked for again from where it is.
 */
export const streamGone = (status: number | undefined) => status === 404 || status === 410

/** Asks the server, for a player that doesn't say what its requests were answered. No answer doesn't mean gone. */
export async function askStreamGone(url: string): Promise<boolean> {
  try {
    return streamGone((await withRequestTimeout((signal) => fetch(url, { signal, cache: 'no-store' }))).status)
  } catch {
    return false
  }
}
