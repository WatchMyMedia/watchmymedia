// @vitest-environment happy-dom
import { expect, it } from 'vitest'
import { fakeServer } from '../testing/press'
import { fixSubtitleTiming, originalSubtitleTiming, subtitleTimingSaver } from './subtitleTiming'

// What is sent for a track's timing, and for having the server fix it.

const TIMING = '/api/files/7/subtitles/x1/timing'
const SYNC = '/api/files/7/subtitles/x1/sync'
const saved = { timingMs: 400, timingShared: false }

it('saves, shares and resets a timing on the version of the track it was set on', async () => {
  const s = fakeServer()
  s.on('PUT', TIMING, () => ({ status: 200, body: saved }))
  s.on('DELETE', TIMING, () => ({ status: 200, body: saved }))
  const saver = subtitleTimingSaver()
  const target = { fileId: 7, trackId: 'x1', v: '3' }
  expect(await saver.save(target, 400, false)).toEqual(saved)
  await saver.save(target, 400, true)
  await saver.reset(target)
  expect(s.sent.map((r) => [r.method, r.path, r.query, r.body])).toEqual([
    ['PUT', TIMING, { v: '3' }, { timingMs: 400 }],
    ['PUT', TIMING, { v: '3' }, { timingMs: 400, everyone: true }],
    ['DELETE', TIMING, { v: '3' }, undefined],
  ])
})

it('names no version where the track’s address has none', async () => {
  const s = fakeServer()
  s.on('PUT', TIMING, () => ({ status: 200, body: saved }))
  s.on('DELETE', TIMING, () => ({ status: 200, body: saved }))
  const saver = subtitleTimingSaver()
  await saver.save({ fileId: 7, trackId: 'x1' }, 400, false)
  await saver.reset({ fileId: 7, trackId: 'x1', v: undefined })
  expect(s.sent.map((r) => r.query)).toEqual([undefined, undefined])
})

it('asks for a check with nothing more to say, and for the one that came by name', async () => {
  const s = fakeServer()
  const track = { id: 'x1', url: '/api/files/7/subtitles/x1.vtt?v=3', timingFixed: true }
  s.on('POST', SYNC, () => ({ status: 200, body: { answer: 'corrected', track } }))
  s.on('PUT', SYNC, () => ({ status: 200, body: { track: { ...track, timingFixed: undefined } } }))
  expect(await fixSubtitleTiming(7, 'x1')).toEqual({ answer: 'corrected', track })
  expect(await originalSubtitleTiming(7, 'x1')).toEqual({ id: 'x1', url: track.url })
  expect(s.sent.map((r) => [r.method, r.body])).toEqual([['POST', undefined], ['PUT', { use: 'original' }]])
})
