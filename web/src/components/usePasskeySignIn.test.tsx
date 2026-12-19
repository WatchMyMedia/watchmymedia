// @vitest-environment happy-dom
import { act, useEffect, useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { draw, settle } from '../testing/press'
import { usePasskeySignIn } from './usePasskeySignIn'

// The sign-in card's passkeys read the request the page names when a reply
// goes, not when their code loaded: the card's sign-in is made once.

const made: (() => string | null)[] = []
vi.mock('../lib/passkeySignIn', () => ({
  passkeySignIn: (_view: unknown, forApproval: () => string | null) => {
    made.push(forApproval)
    return { visibility: () => {}, listen: async () => {}, stop: async () => {}, signIn: async () => {} }
  },
}))

const page: { name?: (request: string) => void } = {}
/** A sign-in card on a page that finds its request after the card is up. */
function Card() {
  const [request, setRequest] = useState<string | null>(null)
  useEffect(() => { page.name = setRequest }, [])
  usePasskeySignIn(true, async () => {}, request)
  return null
}

describe('usePasskeySignIn', () => {
  it('hands its sign-in the request the page names now', async () => {
    await draw(<Card />)
    await settle()
    expect(made).toHaveLength(1)
    expect(made[0]()).toBeNull()
    await act(async () => page.name?.('0a1b2c3d4e5f6789'))
    await settle()
    expect(made).toHaveLength(1)
    expect(made[0]()).toBe('0a1b2c3d4e5f6789')
  })
})
