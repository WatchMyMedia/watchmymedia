import { describe, expect, it } from 'vitest'
import { knownLanguage, languageName, relativeTime, sentence } from './format'

describe('languageName', () => {
  it('names a language, and calls a missing or undetermined one unknown, never "root"', () => {
    expect(languageName('en')).toBe('English')
    expect(languageName('fra')).toBe('French')
    expect(languageName(undefined)).toBe('Unknown language')
    expect(languageName('und')).toBe('Unknown language')
    expect(languageName('UND')).toBe('Unknown language')
  })

  it('keeps only tags that name a language', () => {
    expect(knownLanguage('en')).toBe('en')
    expect(knownLanguage('und')).toBeUndefined()
    expect(knownLanguage('')).toBeUndefined()
    expect(knownLanguage(null)).toBeUndefined()
  })
})

describe('relativeTime', () => {
  const now = Date.parse('2026-12-18T20:00:00Z')
  it('reads a moment ahead as now: a clock a little off, or a page’s clock read before the reply', () => {
    expect(relativeTime('2026-12-18T20:00:20Z', now)).toBe('just now')
    expect(relativeTime('2026-12-18T19:59:50Z', now)).toBe('just now')
    expect(relativeTime('2026-12-19T20:00:00Z', now)).toBe('tomorrow')
    expect(relativeTime('2026-12-18T17:00:00Z', now)).toBe('3 h ago')
  })
})

describe('sentence', () => {
  it('gives a server’s words a capital and a full stop', () => {
    expect(sentence('a library involved is being scanned; try again when the scan ends')).toBe('A library involved is being scanned; try again when the scan ends.')
    expect(sentence(' folder not found ')).toBe('Folder not found.')
  })
  it('gives ffmpeg and an address no capital', () => {
    expect(sentence('ffmpeg stopped with code 1')).toBe('ffmpeg stopped with code 1.')
    expect(sentence('https://tv.example.net sends visitors on to another address')).toBe('https://tv.example.net sends visitors on to another address.')
  })

  it('leaves a sentence that ends already as it ends', () => {
    expect(sentence('Move all of its folders together.')).toBe('Move all of its folders together.')
    expect(sentence('still there?')).toBe('Still there?')
    expect(sentence('')).toBe('')
  })
})
