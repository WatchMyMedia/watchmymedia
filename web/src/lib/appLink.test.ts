// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  appLinkCode, approvalAnsweredHere, approvalSignInEnded, closedHeard, dropClosed, dropHandBacks, forgetApprovalAnswered, forgetApprovalSignIns, forgetSignedInForApp, forgetSignedInToApprove, handBack,
  holdClosed, linkSearch, noteApprovalAnswered, noteApprovalEnded, noteApprovingMachine, noteSignedInForApp, noteSignedInToApprove, oweClosed, signedInForApp, signedInToApprove, signsOutAfterApproval,
  takeClosed,
} from './appLink'
import { approvalSearch, approveSearch, GRANT_MS, requestIdOf } from './joinCode'

afterEach(() => {
  forgetSignedInForApp()
  sessionStorage.clear()
  dropClosed()
  dropHandBacks()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('the link page’s address', () => {
  it('reads the code and whether an app opened it for its own sign-in', () => {
    expect(linkSearch({ code: 'ABC234', from: 'app' })).toEqual({ code: 'ABC234', from: 'app' })
    expect(linkSearch({ code: 'ABC234' })).toEqual({ code: 'ABC234' })
    expect(linkSearch({ code: 'ABC234', from: 'tv' })).toEqual({ code: 'ABC234' })
    expect(linkSearch({})).toEqual({ code: undefined })
    expect(linkSearch({ code: '' })).toEqual({ code: undefined })
  })
  it('keeps a code of digits only, which the router reads as a number', () => {
    expect(linkSearch({ code: 234567, from: 'app' })).toEqual({ code: '234567', from: 'app' })
  })
  it('names the code only of a link an app opened for its own sign-in', () => {
    expect(appLinkCode({ code: 'abc-234', from: 'app' })).toBe('ABC234')
    // A TV's QR code.
    expect(appLinkCode({ code: 'ABC234' })).toBeNull()
    expect(appLinkCode({ code: 'ABC', from: 'app' })).toBeNull()
    expect(appLinkCode({ from: 'app' })).toBeNull()
  })
})

describe('ending the session after approving an app', () => {
  it('ends it when this page signed in on the app’s own link, for that code', () => {
    noteSignedInForApp('abc234')
    expect(signsOutAfterApproval({ fromApp: true, code: 'ABC234', signedInFor: signedInForApp() })).toBe(true)
  })
  it('changes nothing for a browser that was signed in when it arrived', () => {
    expect(signedInForApp()).toBeNull()
    expect(signsOutAfterApproval({ fromApp: true, code: 'ABC234', signedInFor: signedInForApp() })).toBe(false)
  })
  it('changes nothing without from=app, such as a TV’s QR code, or for another code', () => {
    noteSignedInForApp('ABC234')
    expect(signsOutAfterApproval({ fromApp: false, code: 'ABC234', signedInFor: signedInForApp() })).toBe(false)
    expect(signsOutAfterApproval({ fromApp: true, code: 'XYZ789', signedInFor: signedInForApp() })).toBe(false)
  })
  it('forgets the sign-in when told to', () => {
    noteSignedInForApp('ABC234')
    forgetSignedInForApp()
    expect(signedInForApp()).toBeNull()
  })
})

describe('the approval page’s address', () => {
  const ID = '0a1b2c3d4e5f6789'

  it('names the request by its ID, and whether the machine’s own app opened it', () => {
    expect(approveSearch(`?request=${ID}&from=app`)).toEqual({ request: ID, fromApp: true })
    expect(approveSearch(`?request=${ID}`)).toEqual({ request: ID, fromApp: false })
    // The router's own parsing would make an ID of digits a number.
    expect(approveSearch('?request=0123456789012345')).toEqual({ request: '0123456789012345', fromApp: false })
    expect(approveSearch('')).toEqual({ request: null, fromApp: false })
    // Only from=app, exactly, is the app's.
    for (const from of ['App', 'x', '', 'app2']) expect(approveSearch(`?request=${ID}&from=${from}`).fromApp).toBe(false)
  })

  it('takes nothing but an ID the server could have made', () => {
    for (const bad of ['0A1B2C3D4E5F6789', '0a1b2c3d4e5f678', '0a1b2c3d4e5f67890', '../workers', 'r2']) {
      expect(requestIdOf(bad)).toBeNull()
      expect(approveSearch(`?request=${encodeURIComponent(bad)}`).request).toBeNull()
    }
    expect(requestIdOf(null)).toBeNull()
  })

  it('reads as the request and from=app alone: an older link’s code, and anything else, goes', () => {
    const tidy = (q: string) => approvalSearch(approveSearch(q))
    expect(tidy(`?request=${ID}&code=4F7K&from=app`)).toBe(`?request=${ID}&from=app`)
    expect(tidy(`?from=app&request=${ID}&Code=7KQ2&c=7KQ2&type-this=7KQ2`)).toBe(`?request=${ID}&from=app`)
    expect(tidy('?code=4F7K')).toBe('')
    expect(tidy(`?code=4F7K&code=2E99&request=${ID}`)).toBe(`?request=${ID}`)
    expect(tidy('?from=app&request=nope')).toBe('?from=app')
  })
})

describe('a sign-in made for an approval', () => {
  it('is kept for the tab, by request, one at a time, until anyone signs in or out', () => {
    const ID = '0a1b2c3d4e5f6789'
    expect(signedInToApprove(ID)).toBe(false)
    noteSignedInToApprove('ffffffffffffffff')
    noteSignedInToApprove(ID)
    expect(signedInToApprove(ID)).toBe(true)
    // A sign-in for another request takes the place of the one before.
    expect(signedInToApprove('ffffffffffffffff')).toBe(false)
    expect(Object.keys(sessionStorage)).toEqual([`wmm.approvalSignIn.${ID}`])
    forgetSignedInToApprove(ID)
    expect(signedInToApprove(ID)).toBe(false)
    noteSignedInToApprove(ID)
    sessionStorage.setItem('wmm.other', 'kept')
    forgetApprovalSignIns()
    expect(signedInToApprove(ID)).toBe(false)
    expect(Object.keys(sessionStorage)).toEqual(['wmm.other'])
  })

  it('once it ended before the page said how, keeps how the server said, with the machine the page showed, for a reload', () => {
    const ID = '0a1b2c3d4e5f6789'
    const mac = { name: 'Robin’s Mac mini', install: 'macos-app', system: { os: 'darwin' } }
    // Nothing kept of a machine without a sign-in made for it.
    noteApprovingMachine(ID, mac)
    expect(approvalSignInEnded(ID)).toBeNull()
    noteSignedInToApprove(ID)
    noteApprovingMachine(ID, { ...mac, address: '192.0.2.23' } as typeof mac)
    // Still made, and nothing said: it hasn't ended until the card finds it signed out.
    expect(signedInToApprove(ID)).toBe(true)
    noteApprovalEnded(ID, { state: 'approved', request: ID, worker: 'Robin’s Mac mini 2' })
    expect(signedInToApprove(ID)).toBe(false)
    expect(approvalSignInEnded(ID)).toEqual({ outcome: { state: 'approved', request: ID, worker: 'Robin’s Mac mini 2' }, machine: mac })
    // A later refusal without an outcome keeps the one said.
    noteApprovalEnded(ID)
    expect(approvalSignInEnded(ID)?.outcome?.state).toBe('approved')
    expect(approvalSignInEnded('ffffffffffffffff')).toBeNull()
  })

  it('made here and signed out with no word of how: ended, from then on', () => {
    const ID = '0a1b2c3d4e5f6789'
    noteSignedInToApprove(ID)
    expect(approvalSignInEnded(ID)).toEqual({ outcome: undefined, machine: undefined })
    expect(signedInToApprove(ID)).toBe(false)
    expect(approvalSignInEnded(ID)).toEqual({ outcome: undefined, machine: undefined })
    // What a tab kept in an older form, or can't read, is none.
    sessionStorage.setItem(`wmm.approvalSignIn.${ID}`, '1')
    expect(approvalSignInEnded(ID)).toBeNull()
  })

  it('keeps how it was answered for that request’s sign-in card alone, until a failed sign-out takes it back', () => {
    const ID = '0a1b2c3d4e5f6789'
    expect(approvalAnsweredHere(ID)).toBeNull()
    noteApprovalAnswered(ID, { title: 'Robin’s Mac mini is approved', lede: 'You can close this tab.' })
    expect(approvalAnsweredHere(ID)?.title).toBe('Robin’s Mac mini is approved')
    expect(approvalAnsweredHere('9f8e7d6c5b4a3210')).toBeNull()
    expect(approvalAnsweredHere(null)).toBeNull()
    forgetApprovalAnswered()
    expect(approvalAnsweredHere(ID)).toBeNull()
  })
})

describe('handing back to the app', () => {
  it('goes to the app’s address in most browsers', () => {
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    handBack('watchmymedia-worker://closed', false)
    expect(assign).toHaveBeenCalledWith('watchmymedia-worker://closed')
    expect(document.querySelector('iframe')).toBeNull()
    assign.mockRestore()
  })

  it('in Firefox goes through a frame, which stays until it is dropped', () => {
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    handBack('watchmymedia-worker://closed', true)
    handBack('watchmymedia-worker://approved?request=0a1b2c3d4e5f6789&grant=g', true)
    expect(assign).not.toHaveBeenCalled()
    const frames = [...document.querySelectorAll('iframe')]
    expect(frames.map((f) => [f.hidden, f.getAttribute('src')])).toEqual([[true, 'watchmymedia-worker://closed'], [true, 'watchmymedia-worker://approved?request=0a1b2c3d4e5f6789&grant=g']])
    dropHandBacks()
    expect(document.querySelector('iframe')).toBeNull()
    assign.mockRestore()
  })

  it('in Firefox, a frame not dropped goes by itself once a grant could no longer be used', () => {
    vi.useFakeTimers()
    handBack('watchmymedia-worker://closed', true)
    vi.advanceTimersByTime(GRANT_MS - 1)
    expect(document.querySelector('iframe')).not.toBeNull()
    vi.advanceTimersByTime(1)
    expect(document.querySelector('iframe')).toBeNull()
    // Dropped after that, there is nothing left of it.
    dropHandBacks()
    vi.useRealTimers()
  })
})

describe('closed, owed to the app after Not now or Close', () => {
  const A = '0a1b2c3d4e5f6789'
  const B = '9876543210fedcba'
  function owing(until = 60_000) {
    vi.useFakeTimers({ now: 0 })
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    oweClosed(A, until)
    return assign
  }

  it('is handed back when the grant runs out, once', () => {
    const assign = owing()
    vi.advanceTimersByTime(59_999)
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
    closedHeard({ state: 'turned-away', request: A })
    expect(takeClosed(A)).toBe(false)
    expect(assign).toHaveBeenCalledTimes(1)
  })

  it('turned away or gone hands it back at once; approved settles it with nothing; waiting leaves it to the grant’s end', () => {
    const assign = owing()
    closedHeard({ state: 'waiting', request: A })
    closedHeard(undefined)
    expect(assign).not.toHaveBeenCalled()
    closedHeard({ state: 'gone', request: A })
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
    oweClosed(A, 120_000)
    closedHeard({ state: 'approved', request: A, worker: 'Robin’s Mac mini' })
    vi.advanceTimersByTime(200_000)
    expect(assign).toHaveBeenCalledTimes(1)
  })

  it('hears only its own request', () => {
    const assign = owing()
    closedHeard({ state: 'turned-away', request: B })
    closedHeard({ state: 'approved', request: B, worker: 'Sam’s PC' })
    expect(takeClosed(B)).toBe(false)
    expect(holdClosed(B)).toBeTypeOf('function')
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(60_000)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
  })

  it('a refusal heard before it was owed decides it as it is owed', () => {
    vi.useFakeTimers({ now: 0 })
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    noteApprovalEnded(A, { state: 'turned-away', request: A })
    oweClosed(A, 60_000)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
    vi.advanceTimersByTime(60_000)
    expect(assign).toHaveBeenCalledTimes(1)
  })

  it('while the page holds it, the page’s read decides, for ten seconds past the grant’s end at most', () => {
    const assign = owing()
    const release = holdClosed(A)
    vi.advanceTimersByTime(69_999)
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
    release()
    vi.advanceTimersByTime(60_000)
    expect(assign).toHaveBeenCalledTimes(1)
  })

  it('let go by the page, the grant’s end decides, at once if it has passed', () => {
    const assign = owing()
    const release = holdClosed(A)
    vi.advanceTimersByTime(65_000)
    expect(assign).not.toHaveBeenCalled()
    release()
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(0)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
  })

  it('an ending of the page’s takes any debt when it names none', () => {
    const assign = owing()
    expect(takeClosed()).toBe(true)
    expect(takeClosed()).toBe(false)
    vi.advanceTimersByTime(120_000)
    expect(assign).not.toHaveBeenCalled()
  })

  it('owed again, takes the place of what was owed: handed back once, when the newer grant runs out', () => {
    const assign = owing(30_000)
    oweClosed(B, 60_000)
    vi.advanceTimersByTime(30_000)
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(30_000)
    expect(assign.mock.calls).toEqual([['watchmymedia-worker://closed']])
  })

  it('let go after the page took it, or after another took its place, hands back nothing more', () => {
    const assign = owing()
    const release = holdClosed(A)
    expect(takeClosed(A)).toBe(true)
    release()
    oweClosed(B, 30_000)
    const other = holdClosed(B)
    oweClosed(A, 60_000)
    other()
    vi.advanceTimersByTime(30_000)
    expect(assign).not.toHaveBeenCalled()
    vi.advanceTimersByTime(30_000)
    expect(assign).toHaveBeenCalledTimes(1)
  })
})
