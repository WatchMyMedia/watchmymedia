import { describe, expect, it } from 'vitest'
import { captionSubtitle, pickLanguages, pickSubtitle, type Pickable } from './subtitlePick'

type Track = Pickable & { id: string; image?: boolean }
const t = (id: string, language: string | undefined, more: Partial<Track> = {}): Track => ({ id, language, ...more })
const burns = (track: Track) => !!track.image

describe('the subtitle the player turns on itself', () => {
  it('takes a full track before a forced one, in the person’s languages in order', () => {
    const tracks = [t('s1', 'en', { forced: true }), t('s2', 'fr'), t('s3', 'en')]
    expect(pickSubtitle(tracks, ['en', 'fr'], burns)?.id).toBe('s3')
    expect(pickSubtitle(tracks, ['fr', 'en'], burns)?.id).toBe('s2')
    // A full track in a later language beats a forced one in the first, as the server's Always does.
    expect(pickSubtitle([t('s1', 'en', { forced: true }), t('s2', 'fr')], ['en', 'fr'], burns)?.id).toBe('s2')
    expect(pickSubtitle([t('s1', 'en', { forced: true })], ['en'], burns)?.id).toBe('s1')
  })

  it('prefers text to a track the server burns in, then the file’s default', () => {
    expect(pickSubtitle([t('s1', 'en', { image: true }), t('s2', 'en')], ['en'], burns)?.id).toBe('s2')
    expect(pickSubtitle([t('s1', 'en'), t('s2', 'en', { default: true })], ['en'], burns)?.id).toBe('s2')
    expect(pickSubtitle([t('s1', 'en', { image: true })], ['en'], burns)?.id).toBe('s1')
  })

  it('matches three-letter codes and regions, the exact region first', () => {
    expect(pickSubtitle([t('s1', 'eng')], ['en'], burns)?.id).toBe('s1')
    expect(pickSubtitle([t('s1', 'pt'), t('s2', 'pt-BR')], ['pt-BR'], burns)?.id).toBe('s2')
    expect(pickSubtitle([t('s1', 'pt')], ['pt-BR'], burns)?.id).toBe('s1')
  })

  it('picks nothing outside the languages, or from unknown ones', () => {
    expect(pickSubtitle([t('s1', 'ja'), t('s2', undefined), t('s3', 'und')], ['en'], burns)).toBeUndefined()
    expect(pickSubtitle([t('s1', 'en')], [], burns)).toBeUndefined()
  })

  it('lists each language once, in the order given', () => {
    expect(pickLanguages(['en-GB'], ['en-GB', 'fr'], undefined, ['fr', 'de'])).toEqual(['en-GB', 'fr', 'de'])
    expect(pickLanguages(['eng'], ['en'])).toEqual(['eng'])
    expect(pickLanguages([], undefined)).toEqual([])
  })
})

describe('the subtitle the TV’s captions turn on', () => {
  const tracks = [t('s1', 'en', { forced: true }), t('s2', 'fr'), t('s3', 'en')]

  it('turns one on where the server left none, as Start subtitles’ On would pick it', () => {
    expect(captionSubtitle(tracks, undefined, ['en', 'fr'], burns)).toBe('s3')
    expect(captionSubtitle(tracks, undefined, ['fr'], burns)).toBe('s2')
    expect(captionSubtitle([t('s1', 'en', { forced: true })], undefined, ['en'], burns)).toBe('s1')
  })

  it('puts a full track in place of the server’s forced one', () => {
    expect(captionSubtitle(tracks, 's1', ['en'], burns)).toBe('s3')
  })

  it('keeps the server’s pick when it is full, or when only forced ones are in the languages', () => {
    expect(captionSubtitle(tracks, 's2', ['en'], burns)).toBeUndefined()
    expect(captionSubtitle([t('s1', 'en', { forced: true }), t('s4', 'en', { forced: true, default: true })], 's1', ['en'], burns)).toBeUndefined()
  })

  it('leaves it be with no track in the languages', () => {
    expect(captionSubtitle(tracks, undefined, ['de'], burns)).toBeUndefined()
    expect(captionSubtitle([], undefined, ['en'], burns)).toBeUndefined()
    expect(captionSubtitle(tracks, undefined, [], burns)).toBeUndefined()
  })
})
