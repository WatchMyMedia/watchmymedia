import { describe, expect, it } from 'vitest'
import type { FilePlaybackState, SubtitleOption } from '../../player'
import type { Overlay } from './keys'
import { playerVoice, type PlayerVoiceDeps } from './voice'

const option = (id: string, language: string, more: Partial<SubtitleOption> = {}): SubtitleOption =>
  ({ id, language, burnIn: false, label: id, ...more }) as SubtitleOption

function setup(o: { overlay?: Overlay; starting?: boolean; positionMs?: number; upNext?: boolean; options?: SubtitleOption[]; selected?: string; previous?: boolean; languages?: string[] } = {}) {
  const done: unknown[][] = []
  const rec = (name: string) => (...args: unknown[]) => { done.push([name, ...args]) }
  const state = {
    positionMs: o.positionMs ?? 60_000,
    upNext: o.upNext ? { fileId: 9 } : undefined,
    subtitles: { options: o.options ?? [], selected: o.selected },
  } as unknown as Pick<FilePlaybackState, 'positionMs' | 'upNext' | 'subtitles'>
  const deps: PlayerVoiceDeps = {
    playback: {
      resume: rec('resume'), pause: rec('pause'), beginScrub: rec('beginScrub'), commitScrub: rec('commitScrub'), seekTo: rec('seekTo'),
      playNext: rec('playNext'), selectSubtitle: rec('selectSubtitle'), keepWatching: rec('keepWatching'),
    },
    state, overlay: o.overlay ?? 'none', starting: !!o.starting,
    previous: () => { if (!o.previous) return false; done.push(['previousEpisode']); return true },
    showControls: rec('showControls'),
    languages: o.languages ?? ['en'],
  }
  return { voice: playerVoice(deps), done }
}

describe('voice in the file player', () => {
  it('plays and pauses as the remote’s keys do, the controls showing on a pause', () => {
    const { voice, done } = setup()
    expect(voice.play()).toBe(true)
    expect(voice.pause()).toBe(true)
    expect(done).toEqual([['resume'], ['pause'], ['showControls']])
  })

  it('takes play as Keep watching while Still watching asks', () => {
    const { voice, done } = setup({ overlay: 'still' })
    expect(voice.play()).toBe(true)
    expect(voice.pause()).toBe(false)
    expect(voice.skip(30)).toBe(false)
    expect(done).toEqual([['keepWatching']])
  })

  it('steps forward and back by one press, and skips and seeks in seconds', () => {
    const { voice, done } = setup({ positionMs: 60_000 })
    expect(voice.fastForward()).toBe(true)
    expect(voice.rewind()).toBe(true)
    expect(voice.skip(30)).toBe(true)
    expect(voice.skip(-90)).toBe(true)
    expect(voice.seekTo(600)).toBe(true)
    expect(voice.restart()).toBe(true)
    expect(done).toEqual([
      ['beginScrub', 1], ['commitScrub'], ['showControls'], ['beginScrub', -1], ['commitScrub'], ['showControls'],
      ['seekTo', 90_000], ['showControls'], ['seekTo', 0], ['showControls'], ['seekTo', 600_000], ['showControls'], ['seekTo', 0], ['showControls'],
    ])
  })

  it('seeks under the Next episode card without bringing up the controls', () => {
    const { voice, done } = setup({ overlay: 'next' })
    expect(voice.skip(10)).toBe(true)
    expect(done).toEqual([['seekTo', 70_000]])
  })

  it('leaves everything to the TV while the play starts or a message has the screen', () => {
    for (const o of [{ starting: true }, { overlay: 'message' as const }]) {
      const { voice, done } = setup({ ...o, upNext: true, previous: true, options: [option('s1', 'en')] })
      expect([voice.play(), voice.pause(), voice.fastForward(), voice.skip(30), voice.next(), voice.previous(), voice.subtitles(true)]).toEqual([false, false, false, false, false, false, false])
      expect(done).toEqual([])
    }
  })

  it('moves to the next or previous episode only where there is one', () => {
    const none = setup()
    expect(none.voice.next()).toBe(false)
    expect(none.voice.previous()).toBe(false)
    const both = setup({ upNext: true, previous: true })
    expect(both.voice.next()).toBe(true)
    expect(both.voice.previous()).toBe(true)
    expect(both.done).toEqual([['playNext'], ['previousEpisode']])
    expect(setup({ upNext: true, overlay: 'panel' }).voice.next()).toBe(false)
  })

  it('turns subtitles on in the person’s languages, a full track first', () => {
    const options = [option('s2', 'fr'), option('s3', 'en', { forced: true }), option('s4', 'en'), option('s5', 'en', { burnIn: true })]
    const { voice, done } = setup({ options, languages: ['en', 'fr'] })
    expect(voice.subtitles(true)).toBe(true)
    expect(done).toEqual([['selectSubtitle', 's4']])
  })

  it('turns on the first full track when none is in the person’s languages, and says no when there are none', () => {
    const { voice, done } = setup({ options: [option('s3', 'de', { forced: true }), option('s4', 'ja')], languages: ['en'] })
    expect(voice.subtitles(true)).toBe(true)
    expect(done).toEqual([['selectSubtitle', 's4']])
    expect(setup({ options: [] }).voice.subtitles(true)).toBe(false)
  })

  it('keeps subtitles already on, and turns them off', () => {
    const on = setup({ options: [option('s4', 'en')], selected: 's4' })
    expect(on.voice.subtitles(true)).toBe(true)
    expect(on.voice.subtitles(false)).toBe(true)
    expect(on.done).toEqual([['selectSubtitle', undefined]])
    const off = setup({ options: [option('s4', 'en')] })
    expect(off.voice.subtitles(false)).toBe(true)
    expect(off.done).toEqual([])
  })
})
