// @vitest-environment happy-dom
import { expect, it, vi } from 'vitest'
import { draw } from '../../testing/press'
import { WatchedTrack } from './WatchedTrack'

const MIN = 60_000

it('fills what was watched, and only marks the ends of what was jumped through', async () => {
  await draw(<WatchedTrack durationMs={120 * MIN} parts={[{ fromMs: 0, toMs: 30 * MIN }, { fromMs: 60 * MIN, toMs: 90 * MIN, playedMs: 3 * MIN }]} />)
  const drawn = [...document.querySelectorAll<HTMLElement>('[role="img"] > span')]
  expect(drawn.map((s) => [s.style.left, s.style.width])).toEqual([['0%', '25%'], ['50%', '25%']])
  expect(drawn.map((s) => s.classList.contains('bg-accent'))).toEqual([true, false])
})

it('writes its times under a title too short to tell them apart', async () => {
  const said = vi.spyOn(console, 'error').mockImplementation(() => {})
  const p = await draw(<WatchedTrack durationMs={2_000} parts={[{ fromMs: 0, toMs: 2_000 }]} />)
  expect(p.words()).toBe('0:000:010:010:020:02')
  expect(said).not.toHaveBeenCalled()
  said.mockRestore()
})
