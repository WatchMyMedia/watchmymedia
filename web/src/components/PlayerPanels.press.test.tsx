// @vitest-environment happy-dom
import { expect, it } from 'vitest'
import type { components } from '../api/schema'
import { draw, plainHttp, press } from '../testing/press'
import { InfoPanel } from './PlayerPanels'

const decision = {
  mode: 'direct', protocol: 'file', playId: 'aa07', reasons: [], audioTracks: [], subtitles: [], durationMs: 60_000, resumeMs: 0, creditsMs: 0,
  video: { codec: 'h264', copy: true, width: 1920, height: 1080, toneMap: false }, audio: { codec: 'aac', copy: true, index: 1, channels: 2 },
} as unknown as components['schemas']['Decision']

it('copies what is happening to the stream at a plain http address too, and says when it couldn’t', async () => {
  const browser = plainHttp()
  const p = await draw(<InfoPanel decision={decision} subtitleId="" bufferedSeconds={12} />)
  await press(p.button('Copy these details'))
  expect(browser.copied).toHaveLength(1)
  expect(browser.copied[0].split('\n').length).toBeGreaterThan(3)
  expect(browser.copied[0].split('\n')[0]).toBe(document.querySelector('p')!.textContent)
  expect(p.button('Copied')).toBeTruthy()
  browser.allowed = false
  await press(p.button('Copied'))
  expect(p.button('Couldn’t copy')).toBeTruthy()
})
