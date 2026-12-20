import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { signOutFailedText, whyNot } from './signOut'

describe('a sign-out that didn’t work', () => {
  it('says why, as the middle of a sentence, and that this browser is still signed in', () => {
    expect(signOutFailedText(new TypeError('Failed to fetch'))).toBe('Signing out didn’t work: the server didn’t answer. You’re still signed in.')
    expect(whyNot(new ApiError(new Response(null, { status: 502 }), 'Bad Gateway'))).toBe('the server answered 502')
    expect(whyNot(new ApiError(new Response(null, { status: 503 }), { detail: 'the server is busy' }))).toBe('the server is busy')
  })
})
