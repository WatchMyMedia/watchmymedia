import { useEffect } from 'react'
import type { LivePlayback } from '../../player'

// Who keeps a Live TV channel on. The player keeps it while it is open, and
// the Live TV guide keeps it while a channel plays in its corner, so going
// from one to the other never stops it. Once nothing keeps it, the tuner is
// given back: leaving Live TV, another tab or section, or another play.
// While kept, the app going to the background gives the tuner back and
// tunes the channel again on return.

type Kept = Pick<LivePlayback, 'stop' | 'suspend' | 'restore'>
type Page = Pick<Document, 'hidden' | 'addEventListener' | 'removeEventListener'>

export class LiveKeeper {
  private count = 0
  private readonly change = () => { if (this.page.hidden) this.live.suspend(); else this.live.restore() }

  constructor(private live: Kept, private page: Page = document, private later: (run: () => void) => void = (run) => { setTimeout(run, 0) }) {}

  get kept() { return this.count > 0 }

  /**
   * Keeps the channel on until the returned function is called. A screen
   * that lets go as another takes it (the guide giving way to the player)
   * hands it over: the stop waits a turn, and only happens if nothing took it.
   */
  keep(): () => void {
    if (this.count++ === 0) this.page.addEventListener('visibilitychange', this.change)
    let kept = true
    return () => {
      if (!kept) return
      kept = false
      if (--this.count > 0) return
      this.page.removeEventListener('visibilitychange', this.change)
      this.later(() => { if (this.count === 0) void this.live.stop() })
    }
  }
}

const keepers = new WeakMap<LivePlayback, LiveKeeper>()

export function keeperFor(live: LivePlayback): LiveKeeper {
  let keeper = keepers.get(live)
  if (!keeper) { keeper = new LiveKeeper(live); keepers.set(live, keeper) }
  return keeper
}

/** Keeps the channel on while mounted and `on`. */
export function useKeepLive(live: LivePlayback | undefined, on = true) {
  useEffect(() => (live && on ? keeperFor(live).keep() : undefined), [live, on])
}
