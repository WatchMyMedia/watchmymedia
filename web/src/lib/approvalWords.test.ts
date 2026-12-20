import { describe, expect, it } from 'vitest'
import { approvalEndedWords, approvedWords, stillAskingWords } from './approvalWords'

const ID = '0a1b2c3d4e5f6789'
const mac = { name: 'Robin’s Mac mini', install: 'macos-app', system: { os: 'darwin' } }

describe('how an approval ended, as the server tells the browser whose sign-in ended with it', () => {
  it('approved, as the worker the server names, else the machine as the page showed it', () => {
    expect(approvalEndedWords({ state: 'approved', request: ID, worker: 'Robin’s Mac mini 2' }, mac, true)).toEqual({
      tone: 'ok', ...approvedWords({ ...mac, name: 'Robin’s Mac mini 2' }, true),
    })
    expect(approvalEndedWords({ state: 'approved', request: ID, worker: 'Robin’s Mac mini 2' }, mac, true).lede)
      .toBe('The Mac moves on by itself. It tests what it converts with, about a minute, then takes plays. You can close this tab.')
    // The server doesn't say which worker: the plain approved words, with the name the request had.
    expect(approvalEndedWords({ state: 'approved', request: ID }, mac).title).toBe('Robin’s Mac mini is approved')
    expect(approvalEndedWords({ state: 'approved', request: ID }, undefined).title).toBe('The machine is approved')
  })

  it('turned away, gone, or not approved while it still waits', () => {
    expect(approvalEndedWords({ state: 'turned-away', request: ID }, mac)).toEqual({ tone: 'partial', title: 'Robin’s Mac mini was turned away', lede: 'It can’t ask again for a day. Nothing was made for it.' })
    expect(approvalEndedWords({ state: 'gone', request: ID }, mac)).toMatchObject({ tone: 'partial', title: 'That machine is no longer asking' })
    expect(approvalEndedWords({ state: 'waiting', request: ID }, mac)).toMatchObject({ tone: 'partial', title: 'Robin’s Mac mini wasn’t approved' })
    expect(stillAskingWords(mac)).toEqual({ title: 'Robin’s Mac mini is still asking', body: 'The sign-in made to approve it ended before it was answered. Sign in again to approve it.' })
    expect(stillAskingWords(undefined).title).toBe('The machine is still asking')
  })

  it('without a word of how, that the sign-in ended, and Transcoding says', () => {
    expect(approvalEndedWords(undefined, mac)).toEqual({
      tone: 'partial', title: 'This sign-in has ended',
      lede: 'It was only for approving a machine, so it ended when the machine’s request did. Transcoding says how it went.',
    })
  })
})
