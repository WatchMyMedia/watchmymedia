import { describe, expect, it } from 'vitest'
import { LiveKeeper } from './liveKeeper'

function fixture() {
  const calls: string[] = []
  const queued: (() => void)[] = []
  let listener: (() => void) | undefined
  const page = {
    hidden: false,
    addEventListener: (_: string, l: () => void) => { listener = l },
    removeEventListener: () => { listener = undefined },
  }
  const live = { stop: async () => { calls.push('stop') }, suspend: () => calls.push('suspend'), restore: () => calls.push('restore') }
  const keeper = new LiveKeeper(live, page as never, (run) => queued.push(run))
  return { calls, keeper, page, flush: () => queued.splice(0).forEach((run) => run()), hide: (hidden: boolean) => { page.hidden = hidden; listener?.() }, listening: () => !!listener }
}

describe('keeping a Live TV channel on', () => {
  it('hands the channel from the guide to the player, and back, without stopping it', () => {
    const f = fixture()
    const guide = f.keeper.keep()
    guide()
    const player = f.keeper.keep()
    f.flush()
    expect(f.calls).toEqual([])
    const guideAgain = f.keeper.keep()
    player()
    f.flush()
    expect(f.calls).toEqual([])
    guideAgain()
    f.flush()
    expect(f.calls).toEqual(['stop'])
  })

  it('gives the tuner back once nothing keeps it, and a second let go does nothing', () => {
    const f = fixture()
    const release = f.keeper.keep()
    release(); release()
    f.flush()
    expect(f.calls).toEqual(['stop'])
    expect(f.keeper.kept).toBe(false)
  })

  it('gives the tuner back in the background while kept, and tunes again on return', () => {
    const f = fixture()
    const release = f.keeper.keep()
    f.hide(true); f.hide(false)
    expect(f.calls).toEqual(['suspend', 'restore'])
    release()
    expect(f.listening()).toBe(false)
  })
})
