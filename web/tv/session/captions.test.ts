import { describe, expect, it } from 'vitest'
import { captionLanguages, choiceKey, endsCaptionDefault, markSubtitlesChosen, subtitlesChosen } from './captions'

type Prefs = NonNullable<Parameters<typeof captionLanguages>[1]>
const prefs = (mode: string, subtitles: string[] = ['es'], audio: string[] = ['en'], foreignAudio = false) =>
  ({ subtitles: { mode, languages: subtitles, automaticDownload: false, foreignAudio }, audio: { languages: audio } }) as unknown as Prefs

describe('subtitles the TV’s captions start', () => {
  it('start in the person’s subtitle, then audio, then the TV’s languages while the TV’s captions are on', () => {
    expect(captionLanguages(true, prefs('forced'), false, ['en-US', 'fr'])).toEqual(['es', 'en', 'en-US', 'fr'])
    expect(captionLanguages(true, prefs('forced', [], [], true), false, ['de'])).toEqual(['de'])
  })

  it('don’t when the TV’s captions are off, or the TV can’t say', () => {
    expect(captionLanguages(false, prefs('forced'), false, [])).toBeUndefined()
    expect(captionLanguages(undefined, prefs('forced'), false, [])).toBeUndefined()
  })

  it('give way to the person: a choice on this TV, Start subtitles Off or On, or preferences not in yet', () => {
    expect(captionLanguages(true, prefs('forced'), true, [])).toBeUndefined()
    expect(captionLanguages(true, prefs('off'), false, [])).toBeUndefined()
    expect(captionLanguages(true, prefs('on'), false, [])).toBeUndefined()
    expect(captionLanguages(true, undefined, false, [])).toBeUndefined()
    expect(captionLanguages(true, prefs('forced', [], []), false, [])).toBeUndefined()
  })

  it('remember a choice per person and server, and only turning subtitles off in the player is one', () => {
    const a = choiceKey('server-a', 1)
    const b = choiceKey('server-a', 2)
    expect(subtitlesChosen(a)).toBe(false)
    markSubtitlesChosen(a)
    markSubtitlesChosen(a)
    expect(subtitlesChosen(a)).toBe(true)
    expect(subtitlesChosen(b)).toBe(false)
    expect(endsCaptionDefault(false)).toBe(true)
    expect(endsCaptionDefault(true)).toBe(false)
  })
})
