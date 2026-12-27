import { describe, expect, it } from 'vitest'
import type { TitleDetail } from '../api/stats'
import { ago as minutesAgo, kitesLine, leo, MIN, NOW, sam, titleFile as file, titleLine as line, titlePage, watcher } from '../testing/household'
import { countsNote, emptyLibrary, emptyList, episodeName, episodesNote, fileEpisodes, filesBySeason, filesTogether, formatWords, gotTo, knownWords, lastWatched, lastWatchedAlone, lineWords, listLead, noFiles, openSeason, orderWords, outOf, seasonName, sentLine, sentLines, sortedBy, TITLE_SORTS, titleFacts, titleKey, titleLines, titleOrder, titlesAsked, titleSentence, viewingsKept, watchersNote, watcherWhen, whyConverted } from './titlesWords'

const ago = (hours: number) => minutesAgo(hours * 60)
const GB = 1024 ** 3

describe('which titles, and in what order', () => {
  it('sorts each list its own way unless another was chosen', () => {
    expect([undefined, 'never', 'year', 'left', 'converted'].map((filter) => titleOrder({ filter: filter as never }).sort)).toEqual(['viewings', 'size', 'size', 'viewings', 'viewings'])
    expect(titleOrder({ sort: 'title' })).toEqual({ sort: 'title', way: 'asc' })
    expect(titleOrder({ filter: 'never', sort: 'last', direction: 'asc' })).toEqual({ sort: 'last', way: 'asc' })
  })

  it('turns a column round on a second press, back on a third, and leaves the list’s own order unsaid', () => {
    let at = {}
    const pressed = (sort: 'title' | 'viewings' | 'size') => (at = sortedBy(sort, at))
    expect(pressed('viewings')).toEqual({ sort: undefined, direction: 'asc' })
    expect(pressed('viewings')).toEqual({ sort: undefined, direction: undefined })
    expect(pressed('title')).toEqual({ sort: 'title', direction: undefined })
    expect(pressed('title')).toEqual({ sort: 'title', direction: 'desc' })
    expect(pressed('title')).toEqual({ sort: 'title', direction: undefined })
    // Another column starts its own way round, whichever way the last one went.
    expect(sortedBy('size', { sort: 'title', direction: 'desc' })).toEqual({ sort: 'size', direction: undefined })
    expect(sortedBy('size', { filter: 'never', sort: 'title' })).toEqual({ sort: undefined, direction: undefined })
    expect(sortedBy('viewings', { filter: 'never' })).toEqual({ sort: 'viewings', direction: undefined })
  })

  it('asks the server for an order always, and for nothing nobody chose', () => {
    expect(titlesAsked({})).toEqual({ days: 30, sort: 'viewings', order: 'desc' })
    expect(titlesAsked({ days: 0, library: 4, kind: 'show', filter: 'never', q: 'kites', direction: 'asc' })).toEqual({ days: 0, library: 4, kind: 'show', filter: 'never', q: 'kites', sort: 'size', order: 'asc' })
  })

  it('has words for every order, both ways round', () => {
    expect(TITLE_SORTS.map((s) => orderWords(s))).toEqual(['A to Z', 'Most viewings first', 'Most people first', 'Most time watched first', 'Most recently watched first', 'Most often finished first', 'Most often converted first', 'Largest first'])
    expect([orderWords('title', 'desc'), orderWords('size', 'asc')]).toEqual(['Z to A', 'Smallest first'])
  })
})

describe('what a list holds', () => {
  const lead = (over: object, total: number, bytes?: number) => listLead({ days: 30, ...over }, total, bytes, 'Largest first')

  it('says which titles they are, how many and what they take', () => {
    expect(lead({}, 64)).toBe('64 titles watched in the last 30 days. Largest first.')
    expect(lead({ days: 365 }, 1)).toBe('1 title watched in the last 12 months. Largest first.')
    expect([lead({ days: 0 }, 2460), lead({ days: 0, kind: 'movie' }, 1)]).toEqual(['2,460 titles have been watched. Largest first.', '1 movie has been watched. Largest first.'])
    expect(lead({ filter: 'never' }, 1480, 4.6 * 1024 * GB)).toBe('1,480 titles that nobody has watched, here or in Plex. They take 4.6 TB. Largest first.')
    expect(lead({ filter: 'never', kind: 'show' }, 1, 12 * GB)).toBe('1 show that nobody has watched, here or in Plex. It takes 12 GB. Largest first.')
    expect(lead({ filter: 'year' }, 310)).toBe('310 titles that somebody has watched, but nobody in the last 12 months. Largest first.')
    expect(lead({ filter: 'left' }, 3)).toBe('3 titles with three viewings or more in the last 30 days that nobody has ever finished, or marked as watched. Largest first.')
    expect(lead({ filter: 'converted', days: 0, kind: 'movie' }, 2)).toBe('2 movies with three viewings or more, none of them played as the file is. Largest first.')
  })

  it('says only how many match a search', () => {
    expect([lead({ q: 'kites', filter: 'never' }, 2), lead({ q: 'kites' }, 1)]).toEqual(['2 titles match. Largest first.', '1 title matches. Largest first.'])
  })

  it('says of an empty one what there is none of', () => {
    const none = (over: object) => emptyList({ days: 30, ...over })
    expect(none({})).toBe('No title was watched in the last 30 days.')
    expect(none({ days: 0, kind: 'movie' })).toBe('No movie has been watched yet.')
    expect(none({ filter: 'never', kind: 'show' })).toBe('Somebody has watched every show here.')
    expect(none({ filter: 'year' })).toBe('No title has gone 12 months since somebody last watched it.')
    expect(none({ filter: 'left' })).toBe('No title was started three times or more in the last 30 days and never finished.')
    expect(none({ filter: 'converted', days: 0 })).toBe('No title with three viewings or more was converted every time.')
    expect(none({ filter: 'never', q: 'kites' })).toBe('Nothing matches.')
    expect([emptyLibrary(true), emptyLibrary(false)].map((s) => s.split('.')[0])).toEqual(['This library has no movies or shows yet', 'There are no movies or shows here yet'])
  })

  it('says how far back it is known', () => {
    expect(knownWords('2026-10-30', NOW, 'en-US')).toBe('This server knows of every viewing from October 30 on. Of anything watched before that, it knows only what watched marks and Plex say.')
    expect(countsNote('2026-10-30', false, NOW, 'en-US')).toMatch(/^Never watched means .* marked it as watched\. This server knows of every viewing from October 30 on\./)
    expect([knownWords(undefined, NOW), countsNote(undefined, false, NOW)]).toEqual(['', 'Never watched means that nobody has played any of it, here or in Plex, or marked it as watched.'])
    expect(countsNote(undefined, true, NOW)).toMatch(/ A title in two libraries has a line for each, with its own files and viewings\.$/)
    expect(viewingsKept('2025-12-24', NOW, 'en-US')).toBe('This server keeps plays from December 24, 2025 on, so the viewings here are only those.')
  })
})

describe('a title of the list', () => {
  it('says which it is, and which library’s where the list has it twice', () => {
    expect([lineWords(line()), lineWords(line({ year: undefined })), lineWords(line(), true)]).toEqual(['Movie · 2024', 'Movie', 'Movie · 2024 · Movies'])
    expect([24, 1, undefined].map((episodes) => lineWords(line({ kind: 'show', episodes })))).toEqual(['Show · 24 episodes', 'Show · 1 episode', 'Show'])
  })

  it('says how its viewings ended and were sent', () => {
    expect([outOf(4, 5), outOf(0, 3), outOf(1, 1), outOf(0, 0)]).toEqual(['4 of 5', 'None of 3', '1 of 1', ''])
    const sent = (viewings: number, soundConverted: number, pictureConverted: number) => sentLine({ viewings, soundConverted, pictureConverted, original: viewings - soundConverted - pictureConverted })
    expect([sent(5, 0, 0), sent(12, 12, 0), sent(5, 0, 1), sent(5, 2, 3), sent(0, 0, 0)]).toEqual(['As the file is', 'Converted 12 of 12 · sound', 'Converted 1 of 5 · video', 'Converted 5 of 5 · sound and video', ''])
    expect(sentLines(line()).map((l) => [l.key, ...l.values])).toEqual([['direct', 1], ['audio', 4], ['transcode', 0]])
  })

  it('says when it was watched last, that nobody has, or that nobody knows when', () => {
    const last = (lastAt?: string, everWatched = true) => lastWatched({ lastAt, everWatched }, NOW, 'en-US')
    expect([last(ago(1)), last(ago(24)), last(ago(24 * 21)), last(), last(undefined, false)]).toEqual(['Today', 'Yesterday', 'December 2', 'Not known when', 'Never'])
  })

  it('says the same whole where no heading says what it is', () => {
    const alone = (lastAt?: string, everWatched = true) => lastWatchedAlone({ lastAt, everWatched }, NOW, 'en-US')
    expect([alone(ago(1)), alone(ago(24)), alone(ago(24 * 21)), alone(), alone(undefined, false)]).toEqual(['Last watched today', 'Last watched yesterday', 'Last watched December 2', 'Watched, not known when', 'Never watched'])
  })

  it('is one line however many pages have it, and two where it is in two libraries', () => {
    const [a, b, c] = [line(), line({ id: 52, title: 'The Long Weekend' }), line({ id: 57, libraryId: 6, library: 'Kids' })]
    const lines = titleLines([{ items: [a, b] }, { items: [{ ...a, viewings: 6 }, c] }])
    expect(lines.map(({ line: l, twice }) => [titleKey(l), l.viewings, twice])).toEqual([['movie/51', 5, true], ['movie/52', 5, false], ['movie/57', 5, true]])
    // Two titles of one name in one library are told apart by their years, or are two to anyone.
    expect(titleLines([{ items: [a, line({ id: 58 }), line({ id: 59, year: 1999, libraryId: 6 })] }]).some((l) => l.twice)).toBe(false)
    expect(titleLines([])).toEqual([])
  })
})

const season = (number: number, name?: string) => ({ number, name, episodes: [] })
const detail = (over: Partial<TitleDetail> = {}) => titlePage(kitesLine(), { seasons: [season(1), season(2), season(0)], ...over })
const who = (id: number) => watcher({ id, name: 'Sam' })

describe('a title’s own page', () => {
  it('says what it is', () => {
    expect(titleFacts(detail())).toBe('Show · 2 seasons · 24 episodes · 61 GB')
    expect(titleFacts(detail({ seasons: [season(1)], episodes: 1 }))).toBe('Show · 1 season · 1 episode · 61 GB')
    expect(titleFacts(detail({ kind: 'movie', seasons: [], episodes: undefined, gone: true, bytes: 0, libraryId: undefined }))).toBe('Movie · Not in the library now')
    // Its drive is off: the library still has it.
    expect(titleFacts(detail({ gone: true, bytes: 0 }))).toBe('Show · 2 seasons · 24 episodes · No files found now')
    expect([noFiles({ libraryId: 4 }), noFiles({})].map((s) => s.split('.')[0])).toEqual(['None of its files can be found now, as happens while the drive they are on is disconnected', 'The library doesn’t have it any more'])
  })

  it('says who watched it and how much, or that nobody has', () => {
    const says = (over: Partial<TitleDetail>) => titleSentence(detail({ viewings: 29, playedMs: 1350 * MIN, lastAt: ago(24), ...over }), NOW, 'en-US')
    expect(says({ watchers: [who(1), who(2), who(3)] })).toBe('3 people watched it, 29 viewings, 22 h 30 min, last yesterday.')
    expect(says({ watchers: [who(1)], viewings: 1, playedMs: 48 * MIN, lastAt: ago(24 * 21) })).toBe('1 person watched it, 1 viewing, 48 min, last on December 2.')
    expect(says({ watchers: [who(1), who(2)], viewings: 0, lastAt: undefined })).toBe('2 people watched it. The history has none of its viewings.')
    expect(says({ viewings: 0, lastAt: undefined, everWatched: false })).toBe('Nobody has watched it.')
    expect(says({ viewings: 0, lastAt: undefined })).toBe('It has been watched, but not by anyone whose history is kept. The history has none of its viewings.')
  })

  it('says how far each person got in a show', () => {
    const at = (over: object) => gotTo({ finished: false, ...over }, detail())
    const furthest = { seasonNumber: 2, episodeNumber: 4, place: 14, finished: false }
    expect(at({ furthest, episodes: 13 })).toEqual({ words: 'S2 E4, episode 14 of 24', share: 13.5 / 24 })
    expect(at({ furthest: { ...furthest, finished: true }, episodes: 14 })).toEqual({ words: 'S2 E4, episode 14 of 24', share: 14 / 24 })
    expect([at({ furthest, episodes: 5 }).words, at({ furthest }).words]).toEqual(['S2 E4, episode 14 of 24, 5 finished', 'S2 E4, episode 14 of 24, none finished'])
    expect(at({ finished: true, episodes: 24 })).toEqual({ words: 'Finished all 24 episodes', share: 1 })
    // Two of the 24 have no file any more, so there were 22 to finish.
    expect(at({ finished: true, episodes: 22 })).toEqual({ words: 'Finished 22 of 24 episodes, all the library has', share: 1 })
    expect(gotTo({ finished: true, episodes: 1 }, detail({ episodes: 1 })).words).toBe('Finished')
  })

  it('says what else somebody watched who is at no episode of those counted', () => {
    const none = (...seasons: TitleDetail['seasons']) => [gotTo({ finished: false }, detail({ seasons })), watchersNote(detail({ seasons }))]
    expect(none(season(1), season(0))).toEqual([{ words: 'Only specials, or episodes not listed here' }, 'and how far each got, specials not counted'])
    expect(none(season(1))).toEqual([{ words: 'Only episodes not listed here' }, 'and how far each got'])
  })

  it('says how far each person got in a movie', () => {
    const at = (over: object) => gotTo({ finished: false, ...over }, detail({ kind: 'movie', episodes: undefined, seasons: [] }))
    expect(at({ finished: true })).toEqual({ words: 'Finished', share: 1 })
    expect(at({ stopped: { positionMs: 12 * MIN, durationMs: 44 * MIN } })).toEqual({ words: 'Stopped at 12 of 44 min', share: 12 / 44 })
    expect([at({ stopped: { positionMs: 1000, durationMs: 0 } }), at({})]).toEqual([{ words: 'Stopped in the first minute' }, { words: 'Not finished' }])
  })

  it('says when each watched it last, and what only a mark says', () => {
    const when = (over: object) => watcherWhen({ viewings: 19, playedMs: 850 * MIN, ...over }, NOW, 'en-US')
    expect([when({ lastAt: ago(1) }), when({ lastAt: ago(24 * 21), viewings: 0 }), when({ viewings: 0 })]).toEqual(['Today · 14 h 10 min', 'December 2', 'Marked as watched'])
  })

  it('opens at the season whoever watched last is in', () => {
    const at = (seasonNumber?: number) => openSeason(detail({ watchers: [{ ...who(1), ...(seasonNumber === undefined ? {} : { furthest: { seasonNumber, episodeNumber: 1, place: 13, finished: true } }) }] }))
    expect([at(2), at(9), at(), openSeason(detail({ seasons: [] }))]).toEqual([2, 1, 1, undefined])
    expect([season(1), season(0), season(2, 'The Coast')].map(seasonName)).toEqual(['Season 1', 'Specials', 'The Coast'])
    expect([episodesNote(3), episodesNote(1)]).toEqual(['and how many of the 3 people watched each', 'and which of them were watched'])
    expect([episodeName({ number: 4, title: 'The Crossing' }), episodeName({ number: 4, title: 'Episode 4' })]).toEqual(['E4 · The Crossing', 'E4'])
  })
})

describe('a title’s files', () => {
  it('gives each its format, and several what they have in common', () => {
    expect([formatWords(file(1)), formatWords(file(2, { audioCodec: undefined, audioProfile: undefined, audioChannels: undefined, hdr: undefined, name: 'No type' }))]).toEqual(['2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '2160p · HEVC'])
    expect([filesTogether([file(1)]), filesTogether([file(1), file(2)]), filesTogether([file(1), file(2, { audioCodec: 'aac', audioProfile: 'LC' })])]).toEqual(['1 file · 2.0 GB · 2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '2 files · 4.0 GB · 2160p · HEVC · HDR10 · DTS-HD MA 5.1 · MKV', '2 files · 4.0 GB · 2 formats'])
  })

  it('puts a show’s under the season each is of, specials last and any of none after them', () => {
    const of = (id: number, seasonNumber?: number, ...numbers: number[]) => file(id, seasonNumber === undefined ? {} : { episodes: numbers.map((episodeNumber) => ({ seasonNumber, episodeNumber })) })
    const files = [of(9, 0, 1), of(1, 1, 7, 8), of(2, 2, 1), of(7), of(8, 5, 1)]
    expect(filesBySeason(detail({ files })).map((s) => [s.name, s.files.map((f) => f.id)])).toEqual([['Season 1', [1]], ['Season 2', [2]], ['Specials', [9]], ['Season 5', [8]], ['Other files', [7]]])
    expect([fileEpisodes(files[1]), fileEpisodes(files[2]), fileEpisodes(files[3])]).toEqual(['S1 E7 and E8', 'S2 E1', ''])
  })
})

describe('why its files are converted', () => {
  const tv = { id: 22, name: 'Bedroom TV' }
  const device = (over: Partial<TitleDetail['devices'][number]> = {}): TitleDetail['devices'][number] => ({ device: tv, user: leo, viewings: 5, soundConverted: 4, pictureConverted: 0, reason: { reason: 'audio-format', plays: 4 }, ...over })
  const says = (over: object = {}, files = [file(1)], others?: TitleDetail['devices']) => {
    const { before, after } = whyConverted(device(over), files, others)
    return `${before}Bedroom TV${after}`
  }

  it('names the format the device can’t play, where the files have the one', () => {
    expect(says()).toBe('Bedroom TV can’t play this file’s sound, DTS-HD MA 5.1, so 4 of its 5 viewings there had the sound converted.')
    expect(says({}, [file(1), file(2)])).toBe('Bedroom TV can’t play its files’ sound, DTS-HD MA 5.1, so 4 of its 5 viewings there had the sound converted.')
    // The one format with more channels in one file than in another is still one format.
    expect(says({}, [file(1), file(2, { audioChannels: 8 })])).toContain('its files’ sound, DTS-HD MA, so')
    expect(says({}, [file(1), file(2, { audioCodec: 'aac', audioProfile: 'LC' })])).toBe('Bedroom TV can’t play its files’ sound, so 4 of its 5 viewings there had the sound converted.')
    expect(says({ reason: { reason: 'video-format', plays: 3 }, viewings: 3, soundConverted: 0, pictureConverted: 3 })).toBe('Bedroom TV can’t play this file’s video, HEVC HDR10, so all 3 of its viewings there had the video converted.')
  })

  it('counts one, both, all and only those the reason was behind', () => {
    expect(says({ viewings: 1, soundConverted: 1, reason: { reason: 'audio-channels', plays: 1 } })).toBe('The sound has more channels than Bedroom TV takes, so its one viewing there had the sound converted.')
    expect(says({ viewings: 2, soundConverted: 1, pictureConverted: 1, reason: { reason: 'container', plays: 2 } })).toBe('Bedroom TV can’t open the file type, so both its viewings there were converted.')
    expect(says({ reason: { reason: 'audio-format', plays: 3 } })).toContain('so 3 of its 5 viewings there')
  })

  it('says which part the reason had converted, whatever else was', () => {
    // Another of its viewings had the picture converted, for a reason of its own.
    expect(says({ soundConverted: 2, pictureConverted: 1, reason: { reason: 'audio-format', plays: 2 } })).toMatch(/, so 2 of its 5 viewings there had the sound converted\.$/)
    expect(says({ soundConverted: 1, pictureConverted: 2, reason: { reason: 'bitrate', plays: 2 } })).toBe('The files need more data than Bedroom TV takes, so 2 of its 5 viewings there had the video converted.')
  })

  it('names no format of files that are gone', () => {
    expect(says({}, [])).toBe('Bedroom TV can’t play the sound’s format, so 4 of its 5 viewings there had the sound converted.')
  })

  it('says what wasn’t the device’s doing without blaming it, and that a reason isn’t known', () => {
    expect(says({ reason: { reason: 'sound-settings', plays: 4 } })).toBe('Boost dialogue or Reduce loud sounds was on, so 4 of its 5 viewings on Bedroom TV had the sound converted.')
    for (const reason of [undefined, { reason: 'other', plays: 4 }, { reason: 'teleport', plays: 4 }]) expect(says({ reason })).toBe('4 of its 5 viewings on Bedroom TV had the sound converted. The history doesn’t say why.')
    expect(says({ reason: undefined, viewings: 1, soundConverted: 0, pictureConverted: 1 })).toBe('Its one viewing on Bedroom TV had the video converted. The history doesn’t say why.')
  })

  it('says whose a device is beside another of the same name', () => {
    const [own, other] = [device(), device({ device: { id: 23, name: 'Bedroom TV' }, user: sam })]
    expect(says({}, [file(1)], [own, other])).toMatch(/^Leo’s Bedroom TV can’t play/)
    expect(says({ reason: undefined }, [file(1)], [own, other])).toMatch(/viewings on Leo’s Bedroom TV had/)
    expect(says({}, [file(1)], [own])).toMatch(/^Bedroom TV can’t play/)
  })
})
