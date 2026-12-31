import { describe, expect, it } from 'vitest'
import { CueSchedule, CueTracks, cueBlocks, cueTime, trackKey } from './cues'
import type { Cue } from './vtt'

const cue = (id: number, startMs: number, endMs: number): Cue => ({ id, startMs, endMs, lines: [`cue ${id}`], top: false })

describe('cue schedule', () => {
  const schedule = () => new CueSchedule([cue(0, 1000, 3000), cue(1, 2000, 2500), cue(2, 10_000, 60_000), cue(3, 20_000, 21_000)])

  it('shows the cues at a time, overlapping ones in start order, and when the set next changes', () => {
    const s = schedule()
    expect(s.at(500)).toEqual({ cues: [], next: 1000 })
    expect(s.at(1000).cues.map((c) => c.id)).toEqual([0])
    expect(s.at(2200)).toEqual({ cues: [cue(0, 1000, 3000), cue(1, 2000, 2500)], next: 2500 })
    expect(s.at(2500)).toEqual({ cues: [cue(0, 1000, 3000)], next: 3000 })
    expect(s.at(3000)).toEqual({ cues: [], next: 10_000 })
  })

  it('finds a long cue that started well before through seeks either way', () => {
    const s = schedule()
    expect(s.at(20_500).cues.map((c) => c.id)).toEqual([2, 3])
    expect(s.at(1500).cues.map((c) => c.id)).toEqual([0])
    expect(s.at(45_000)).toEqual({ cues: [cue(2, 10_000, 60_000)], next: 60_000 })
    expect(s.at(70_000)).toEqual({ cues: [], next: Infinity })
  })

  it('gives the same array while nothing changes', () => {
    const s = schedule()
    const first = s.at(1100).cues
    expect(s.at(1900).cues).toBe(first)
    expect(s.at(2100).cues).not.toBe(first)
    expect(s.at(5000).cues).toBe(s.at(6000).cues)
  })

  it('copes with no cues', () => {
    expect(new CueSchedule([]).at(0)).toEqual({ cues: [], next: Infinity })
  })
})

describe('subtitle timing in the lookup', () => {
  const s = () => new CueSchedule([cue(0, 1000, 3000), cue(1, 3000, 4000), cue(2, 6000, 7000)])

  it('shows a cue later by looking it up earlier in the track, across a cue boundary', () => {
    // 0.4 s later: at 3.2 s the track is read at 2.8 s, still the first cue.
    expect(s().at(cueTime(3200, 400)).cues.map((c) => c.id)).toEqual([0])
    expect(s().at(cueTime(3400, 400)).cues.map((c) => c.id)).toEqual([1])
    // Nothing yet at 1.2 s, which plays the track's 0.8 s.
    expect(s().at(cueTime(1200, 400)).cues).toEqual([])
  })

  it('shows a cue earlier by looking it up later, and a timing back to 0 reads it as the file has it', () => {
    expect(s().at(cueTime(5000, -1200)).cues.map((c) => c.id)).toEqual([2])
    expect(s().at(cueTime(2900, -200)).cues.map((c) => c.id)).toEqual([1])
    expect(s().at(cueTime(2900, 0)).cues.map((c) => c.id)).toEqual([0])
  })

  it('puts cues the file placed at the top above, the rest at the foot', () => {
    const top = { ...cue(5, 0, 1), top: true }
    const foot = cue(6, 0, 1)
    expect(cueBlocks([top, foot])).toEqual({ top: [top], bottom: [foot] })
    expect(cueBlocks([foot]).top).toEqual([])
  })
})

describe('a track’s cues, kept by its address', () => {
  it('fetches each version once, as the server addressed it, with the token added after', async () => {
    const asked: string[] = []
    const line = (words: string) => `WEBVTT\n\n00:01.000 --> 00:02.000\n${words}\n`
    const t = new CueTracks(async (url) => { asked.push(url); return line(url.includes('v=3') ? 'fixed' : 'as it came') }, () => {}, () => {})
    const at = (url: string, token = 'a') => t.at(url, (u) => `${u}&access_token=${token}`, 1500).cues.map((c) => c.lines[0])
    const settle = () => new Promise((r) => setTimeout(r, 0))
    at('/x1.vtt?v=0')
    await settle()
    expect(at('/x1.vtt?v=0')).toEqual(['as it came'])
    // Another version is another file, never read from the first one's cues; a renewed token is the same one.
    expect(at('/x1.vtt?v=3')).toEqual([])
    await settle()
    expect(at('/x1.vtt?v=3', 'b')).toEqual(['fixed'])
    expect(at('/x1.vtt?v=0', 'b')).toEqual(['as it came'])
    expect(asked).toEqual(['/x1.vtt?v=0&access_token=a', '/x1.vtt?v=3&access_token=a'])
    expect(trackKey('/x1.vtt?v=3&shift=5000#t=1')).toBe('/x1.vtt?v=3&shift=5000')
  })
})
