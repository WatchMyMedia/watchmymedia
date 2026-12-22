import { describe, expect, it } from 'vitest'
import { ApiError } from '../../src/api/client'
import { AddressError } from '../session/address'
import { formatCode } from '../session/pairing'
import { problemWords, signInWords, titleGoneWords } from './problemWords'
import { qrPath } from './qr'
import { railBadge } from './railBadge'

const apiError = (status: number, detail = 'secret path /data/media and token abc') =>
  new ApiError(new Response(null, { status }), { detail })

describe('problem wording', () => {
  it('words failures by kind and status, never with the server’s text', () => {
    expect(problemWords(new TypeError('Failed to fetch')).title).toBe('Can’t reach the server')
    expect(problemWords(new DOMException('x', 'AbortError')).title).toBe('The server took too long')
    expect(problemWords(new AddressError()).title).toBe('That isn’t a server address')
    const words = [401, 403, 404, 409, 429, 500, 502, 503, 418].map((s) => problemWords(apiError(s)))
    expect(words.map((w) => w.title)).toEqual(['Signed out', 'Not allowed', 'Not found', 'Already done', 'Too many tries',
      'The server had a problem', 'The server had a problem', 'The server is busy', 'Something went wrong'])
    for (const w of words) expect(JSON.stringify(w)).not.toMatch(/secret|token abc|\/data/)
    expect(problemWords({ status: 404, message: 'https://x/?access_token=1' }).body).not.toContain('access_token')
  })

  it('says what a password sign-in failure means', () => {
    expect(signInWords(apiError(401))).toContain('don’t match')
    expect(signInWords(apiError(429))).toContain('Too many tries')
    expect(signInWords(apiError(403))).toContain('Use a code instead')
  })

  it('says the server doesn’t take a password from this TV only when that is its refusal', () => {
    const forbidden = (problem: object) => new ApiError(new Response(null, { status: 403 }), problem)
    const check = 'This server wants a browser check before a password sign-in. Use a code instead.'
    const thisTV = 'This server doesn’t take a password from this TV. Use a code instead.'
    // A server that names its refusals.
    expect(signInWords(forbidden({ detail: 'timeout-or-duplicate', type: 'https://watchmy.media/problems/sign-in-check-failed' }))).toBe(check)
    expect(signInWords(forbidden({ title: 'Forbidden', status: 403, detail: 'cross-origin request refused', type: 'https://watchmy.media/problems/cross-origin-refused' }))).toBe(thisTV)
    // One from before the cross-origin refusal had a type, which says it in the same words every time.
    const refused = forbidden({ title: 'Forbidden', status: 403, detail: 'cross-origin request refused' })
    expect(signInWords(refused)).toBe(thisTV)
    expect(signInWords(refused)).not.toMatch(/browser|cross-origin/)
    // One from before any type, whose failed check was a bare 403 too: its words are never shown.
    const old = forbidden({ title: 'Forbidden', status: 403, detail: 'the check that you are not a bot did not pass; try it again' })
    expect(signInWords(old)).toBe(check)
    expect(signInWords(old)).not.toContain('bot')
  })
})

describe('a title that isn’t there', () => {
  it('words a 404 as gone, with nothing to try again, and the same for a movie and a show', () => {
    expect(titleGoneWords(apiError(404), 'movie')).toEqual({ title: 'This movie isn’t here any more', body: 'It may have been removed from the server.' })
    expect(titleGoneWords(apiError(404), 'show')?.title).toBe('This show isn’t here any more')
  })
  it('leaves every other failure to the page’s own words', () => {
    for (const s of [401, 403, 500, 503]) expect(titleGoneWords(apiError(s), 'movie')).toBeUndefined()
    expect(titleGoneWords(new TypeError('Failed to fetch'), 'show')).toBeUndefined()
  })
  it('never words the server’s own text', () => {
    expect(JSON.stringify(titleGoneWords(apiError(404, 'movie not found /data/media/x'), 'movie'))).not.toContain('/data')
  })
})

describe('sign-in code and QR', () => {
  it('shows a code as ABC-234', () => {
    expect(formatCode('KX7P4M')).toBe('KX7-P4M')
    expect(formatCode('ABCD')).toBe('ABCD')
  })

  it('draws a QR code of whole modules for the link page', () => {
    const qr = qrPath('http://192.168.1.20:27587/link?code=KX7P4M')!
    expect(qr.size).toBe(29)
    expect(qr.path).toMatch(/^M\d+ \d+h\d+v1h-\d+z/)
    // The three finder patterns: the top-left 7×7 square starts with a run of seven.
    expect(qr.path.startsWith('M0 0h7v1h-7z')).toBe(true)
  })
})

describe('the rail', () => {
  it('counts the Inbox for admins only', () => {
    expect(railBadge({ inbox: 3, manage: true }, true)).toBe(3)
    expect(railBadge({ inbox: 3, manage: true }, false)).toBeUndefined()
    expect(railBadge({ inbox: 0, manage: true }, true)).toBeUndefined()
    expect(railBadge(undefined, true)).toBeUndefined()
  })
})
