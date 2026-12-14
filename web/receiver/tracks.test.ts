import { describe, expect, it } from 'vitest'
import type { components } from '../src/api/schema'
import { baseLanguage, editedAudio, editedSubtitle, languageScore, statusTrackIds, type SubtitleContext } from './tracks'

type SubtitleTrack = components['schemas']['SubtitleTrack']
type AudioTrack = components['schemas']['AudioTrack']

const sub = (id: string, language: string, o: Partial<SubtitleTrack> = {}): SubtitleTrack => ({ id, language, format: 'webvtt', ...o }) as SubtitleTrack
const audio = (index: number, language: string, o: Partial<AudioTrack> = {}): AudioTrack => ({ index, language, codec: 'aac', channels: 2, ...o }) as AudioTrack

// A film with English, forced English, French and an image German track;
// Cast lists the three text ones as tracks 3, 4 and 5, and its sound as 1.
const subtitles = [sub('en', 'eng'), sub('en-forced', 'eng', { forced: true }), sub('fr', 'fre'), sub('de', 'ger', { format: 'image', burnInOnly: true })]
const ctx = (o: Partial<SubtitleContext> = {}): SubtitleContext => ({
  subtitles,
  trackIds: new Map([['en', 3], ['en-forced', 4], ['fr', 5]]),
  castTextTrackIds: new Set([3, 4, 5]),
  ...o,
})

describe('baseLanguage', () => {
  it('reads media files’ ISO 639-2 codes and Cast’s BCP 47 tags as one language', () => {
    expect(baseLanguage('eng')).toBe('en')
    expect(baseLanguage('en-US')).toBe('en')
    expect(baseLanguage('ger')).toBe('de')
    expect(baseLanguage('fre')).toBe('fr')
    expect(baseLanguage('pt-BR')).toBe('pt')
  })

  it('knows no language for und or nothing', () => {
    expect(baseLanguage('und')).toBeUndefined()
    expect(baseLanguage('')).toBeUndefined()
    expect(baseLanguage(undefined)).toBeUndefined()
  })
})

describe('languageScore', () => {
  it('prefers the same tag to the same language', () => {
    expect(languageScore('pt-BR', 'pt-BR')).toBe(2)
    expect(languageScore('por', 'pt-BR')).toBe(1)
    expect(languageScore('eng', 'fr')).toBe(0)
    expect(languageScore('und', 'und')).toBe(0)
  })
})

describe('editedSubtitle', () => {
  it('maps Cast’s track IDs back to the receiver’s subtitles', () => {
    expect(editedSubtitle({ activeTrackIds: [5] }, ctx())).toBe('fr')
    // A sound track beside it changes nothing.
    expect(editedSubtitle({ activeTrackIds: [1, 3] }, ctx())).toBe('en')
  })

  it('turns subtitles off when no text track is left active', () => {
    expect(editedSubtitle({ activeTrackIds: [] }, ctx({ current: 'fr' }))).toBeNull()
    expect(editedSubtitle({ activeTrackIds: [1] }, ctx({ current: 'fr' }))).toBeNull()
    expect(editedSubtitle({ enableTextTracks: false }, ctx({ current: 'fr' }))).toBeNull()
  })

  it('leaves a text track Cast knows but the receiver can’t draw alone', () => {
    expect(editedSubtitle({ activeTrackIds: [9] }, ctx({ castTextTrackIds: new Set([3, 4, 5, 9]) }))).toBeUndefined()
  })

  it('takes a language before track IDs, as Cast does', () => {
    expect(editedSubtitle({ language: 'fr-FR', activeTrackIds: [3] }, ctx())).toBe('fr')
  })

  it('picks full subtitles over forced ones, and keeps the one on if it answers as well', () => {
    expect(editedSubtitle({ language: 'en' }, ctx())).toBe('en')
    expect(editedSubtitle({ language: 'en' }, ctx({ current: 'en-forced' }))).toBe('en')
    expect(editedSubtitle({ language: 'en' }, ctx({ subtitles: [...subtitles, sub('en-sdh', 'eng')], current: 'en-sdh' }))).toBe('en-sdh')
  })

  it('offers a subtitle that has to be burned in when it is the only one in the language', () => {
    expect(editedSubtitle({ language: 'de' }, ctx())).toBe('de')
  })

  it('changes nothing for a language with no subtitles, or a style alone', () => {
    expect(editedSubtitle({ language: 'ja' }, ctx({ current: 'en' }))).toBeUndefined()
    expect(editedSubtitle({}, ctx({ current: 'en' }))).toBeUndefined()
  })

  it('tries the person’s own languages first for a language only heard in a voice request', () => {
    expect(editedSubtitle({ language: 'en', isSuggestedLanguage: true }, ctx({ preferred: ['fr'] }))).toBe('fr')
    expect(editedSubtitle({ language: 'en', isSuggestedLanguage: false }, ctx({ preferred: ['fr'] }))).toBe('en')
    expect(editedSubtitle({ language: 'en', isSuggestedLanguage: true }, ctx({ preferred: ['ja'] }))).toBe('en')
  })

  it('turns captions back on with the last shown, then the starting choice, then the person’s language', () => {
    expect(editedSubtitle({ enableTextTracks: true }, ctx({ current: 'fr' }))).toBeUndefined()
    expect(editedSubtitle({ enableTextTracks: true }, ctx({ last: 'fr', starting: 'en' }))).toBe('fr')
    expect(editedSubtitle({ enableTextTracks: true }, ctx({ starting: 'en-forced' }))).toBe('en-forced')
    expect(editedSubtitle({ enableTextTracks: true }, ctx({ preferred: ['fr'] }))).toBe('fr')
    expect(editedSubtitle({ enableTextTracks: true }, ctx())).toBe('en')
    expect(editedSubtitle({ enableTextTracks: true }, ctx({ subtitles: [] }))).toBeUndefined()
  })
})

describe('editedAudio', () => {
  const tracks = [audio(0, 'eng', { default: true }), audio(1, 'eng', { title: 'Commentary' }), audio(2, 'spa')]

  it('finds the sound track for a language', () => {
    expect(editedAudio({ language: 'es' }, { tracks, current: 0 })).toBe(2)
  })

  it('changes nothing when the track playing already answers', () => {
    expect(editedAudio({ language: 'en' }, { tracks, current: 1 })).toBeUndefined()
    expect(editedAudio({ language: 'ja' }, { tracks, current: 0 })).toBeUndefined()
  })

  it('goes back to the default track when no language is given', () => {
    expect(editedAudio({}, { tracks, current: 2 })).toBe(0)
    expect(editedAudio({}, { tracks, current: 0 })).toBeUndefined()
  })

  it('tries the person’s own languages first for a language only heard in a voice request', () => {
    expect(editedAudio({ language: 'en', isSuggestedLanguage: true }, { tracks, current: 0, preferred: ['es'] })).toBe(2)
  })
})

describe('statusTrackIds', () => {
  it('reports the subtitle the receiver draws in place of Cast’s own text tracks', () => {
    expect(statusTrackIds([1], new Set([3, 4, 5]), 5)).toEqual([1, 5])
    expect(statusTrackIds([1, 3], new Set([3, 4, 5]), undefined)).toEqual([1])
    expect(statusTrackIds(undefined, new Set([3]), 3)).toEqual([3])
    expect(statusTrackIds(undefined, new Set([3]), undefined)).toBeUndefined()
  })
})
