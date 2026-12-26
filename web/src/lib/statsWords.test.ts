import { describe, expect, it } from 'vitest'
import { busiestWords, changeWords, conversionReasons, deviceNote, keptWords, mostlyWords, nothingWords, percentOf, playShares, reasonsNote } from './statsWords'

describe('Stats in words', () => {
  it('splits the period by how it played, in shares that add up to 100', () => {
    const shares = playShares([
      { key: 'direct', values: [50, 10] },
      { key: 'remux', values: [11, 0] },
      { key: 'audio', values: [9, 0] },
      { key: 'transcode', values: [20, 0] },
    ])
    expect(shares.map((s) => [s.label, s.count, s.share])).toEqual([['Original quality', 71, 71], ['Sound converted', 9, 9], ['Video converted', 20, 20]])
    expect(playShares([{ key: 'direct', values: [1] }, { key: 'transcode', values: [2] }]).reduce((n, s) => n + s.share, 0)).toBe(100)
    expect(playShares([])).toEqual([])
    // The original's share is the figure at the top of the page, rounded once and the same way.
    for (const [original, sound, video] of [[1, 1, 1], [2, 1, 3], [5, 0, 3], [0, 1, 2], [7, 7, 0]]) {
      const shares = playShares([{ key: 'direct', values: [original] }, { key: 'audio', values: [sound] }, { key: 'transcode', values: [video] }])
      expect(shares.reduce((n, s) => n + s.share, 0)).toBe(100)
      if (original) expect(shares[0].share).toBe(percentOf(original, original + sound + video))
    }
  })

  it('has no share of nothing, or of what isn’t known', () => {
    expect([percentOf(5, 7), percentOf(0, 7), percentOf(undefined, 7), percentOf(0, 0), percentOf(3, undefined)]).toEqual([71, 0, undefined, undefined, undefined])
  })

  it('says a figure beside the one for the period before', () => {
    const h = 3_600_000
    expect(changeWords(96 * h, 84 * h, 30, 'time')).toBe('12 h more than the 30 days before')
    expect(changeWords(2 * h, 2.5 * h, 7, 'time')).toBe('30 min less than the 7 days before')
    expect(changeWords(128, 137, 30, 'viewings')).toBe('9 fewer than the 30 days before')
    expect(changeWords(8, 6, 30, 'people')).toBe('two more than the 30 days before')
    expect(changeWords(8, 8, 365, 'people')).toBe('the same as the 12 months before')
    expect(changeWords(71, 63, 30, 'share')).toBe('63% in the 30 days before')
    // All time has none, nor has a server that doesn't say.
    expect([changeWords(8, 6, 0, 'people'), changeWords(8, undefined, 30, 'people')]).toEqual(['', ''])
  })

  it('says when a household watches', () => {
    const grid = Array.from({ length: 7 }, () => new Array<number>(24).fill(0))
    expect(busiestWords(grid)).toBe('')
    grid[5][20] = 50; grid[5][21] = 60; grid[6][20] = 55; grid[6][21] = 40; grid[1][20] = 20
    expect(busiestWords(grid, 'en-US')).toBe('Busiest on Friday and Saturday, 8 to 10 PM')
    for (let d = 0; d < 7; d++) grid[d][20] = 300
    expect(busiestWords(grid, 'en-US')).toBe('Busiest from 8 to 10 PM')
    const late = Array.from({ length: 7 }, () => new Array<number>(24).fill(0))
    late[5][23] = 50; late[6][0] = 50
    expect(busiestWords(late, 'en-US')).toBe('Busiest on Friday, 11 PM to 1 AM')
  })
})

describe('why plays were converted', () => {
  it('gives each reason its viewings, most first', () => {
    const reasons = conversionReasons({ plays: 18, reasons: [{ reason: 'video-format', plays: 6 }, { reason: 'smaller', plays: 12 }, { reason: 'subtitles', plays: 2 }, { reason: 'sound-settings', plays: 1 }] })
    expect(reasons).toEqual([
      { key: 'smaller', label: 'Sent smaller, chosen or for the connection', count: 12 },
      { key: 'video-format', label: 'The device can’t play the video’s format', count: 6 },
      { key: 'subtitles', label: 'Subtitles drawn into the picture', count: 2 },
      { key: 'sound-settings', label: 'Boost dialogue or Reduce loud sounds', count: 1 },
    ])
    expect(reasonsNote(reasons, 18)).toBe('A viewing can have more than one reason, so these add up to more than the 18 converted.')
    expect(reasonsNote(reasons, 21)).toBe('')
  })

  it('folds reasons it doesn’t know into another reason, last whatever its size', () => {
    expect(conversionReasons({ plays: 4, reasons: [{ reason: 'teleport', plays: 2 }, { reason: 'other', plays: 1 }, { reason: 'bitrate', plays: 2 }] })).toEqual([
      { key: 'bitrate', label: 'More data than the device takes', count: 2 },
      { key: 'other', label: 'Another reason', count: 3 },
    ])
  })

  it('says what each mostly came from: a device, or a person, by their setting where it is one', () => {
    const [bedroom, leo] = [{ id: 22, name: 'Bedroom TV' }, { id: 3, name: 'Leo' }]
    const said = (reason: string, plays: number, mostly?: object) => {
      const words = mostlyWords(conversionReasons({ plays, reasons: [{ reason, plays, mostly: mostly as never }] })[0])
      return words && `${words.before}${'device' in words.from ? words.from.device.name : words.from.says}${words.after}`
    }
    expect(said('video-format', 15, { kind: 'device', device: bedroom, plays: 11 })).toBe('Mostly Bedroom TV, 11 of them')
    expect([3, 2, 1].map((n) => said('audio-format', n, { kind: 'device', device: bedroom, plays: n }))).toEqual(['Bedroom TV, all 3', 'Bedroom TV, both', 'Bedroom TV'])
    expect(said('sound-settings', 4, { kind: 'user', user: leo, plays: 3 })).toBe('Mostly Leo’s setting, 3 of them')
    // Choosing a smaller size isn't a setting of theirs.
    expect(said('smaller', 4, { kind: 'user', user: leo, plays: 3 })).toBe('Mostly Leo, 3 of them')
    // Nothing did, or it is a kind a newer server has.
    expect([said('bitrate', 4), said('bitrate', 4, { kind: 'network', plays: 4 })]).toEqual([undefined, undefined])
  })

  it('says of reasons it doesn’t know, taken together, no one thing they came from', () => {
    const mostly = { kind: 'device', device: { id: 22, name: 'Bedroom TV' }, plays: 2 }
    expect(conversionReasons({ plays: 4, reasons: [{ reason: 'teleport', plays: 2, mostly }, { reason: 'other', plays: 1, mostly }] })).toEqual([{ key: 'other', label: 'Another reason', count: 3 }])
  })

  it('is empty with nothing converted', () => {
    expect(conversionReasons({ plays: 0, reasons: [] })).toEqual([])
    expect(conversionReasons(undefined)).toEqual([])
  })
})

it('says from which day the plays are kept, and which charts go back further', () => {
  const now = new Date(2026, 11, 23, 18, 0)
  const kept = 'This server keeps plays from September 25 on, so the figures and lists here cover only those.'
  expect(keptWords('2026-09-25', now, 'month', 'en-US')).toBe(`${kept} Each month and the shares of How it played cover the whole period.`)
  expect(keptWords('2026-09-25', now, undefined, 'en-US')).toBe(kept)
  expect(keptWords('2025-12-24', now, 'kept', 'en-US')).toBe('This server keeps plays from December 24, 2025 on, so everything here covers only those.')
})

it('says of how long nothing was watched, which is no longer than plays are kept', () => {
  const now = new Date(2026, 11, 23, 18, 0)
  expect([nothingWords(7, undefined, now), nothingWords(0, undefined, now), nothingWords(365, '2026-11-24', now, 'en-US')]).toEqual([
    'Nothing was watched in the last 7 days.', 'Nothing was watched yet.', 'Nothing was watched from November 24 on, which is as far back as this server keeps plays.',
  ])
})

it('says whose a device is and what it runs, or only what it runs', () => {
  expect([deviceNote('Sam · Android TV', true), deviceNote('Sam · Android TV', false), deviceNote('Sam', false), deviceNote(undefined, true)]).toEqual(['Sam · Android TV', 'Android TV', undefined, undefined])
})
