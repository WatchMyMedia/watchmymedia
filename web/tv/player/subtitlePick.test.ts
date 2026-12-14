import { describe, expect, it } from 'vitest'
import { pickLanguages, pickSubtitle, type Pickable } from './subtitlePick'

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
