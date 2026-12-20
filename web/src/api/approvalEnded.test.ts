import { describe, expect, it } from 'vitest'
import { approvalEndedIn } from './approvalEnded'

const ID = '0a1b2c3d4e5f6789'
const ended = (extra: object = {}) => ({ type: 'https://watchmy.media/problems/approval-ended', title: 'Unauthorized', status: 401, detail: 'the sign-in has ended', ...extra })

describe('a refusal that says the sign-in made to approve a machine ended with its request', () => {
  it('reads how the request ended, as the server says it', () => {
    expect(approvalEndedIn(401, ended({ outcome: { state: 'approved', request: ID, worker: 'Robin’s Mac mini 2', keyId: 13 } })))
      .toEqual({ outcome: { state: 'approved', request: ID, worker: 'Robin’s Mac mini 2' } })
    for (const state of ['turned-away', 'gone', 'waiting'] as const) {
      // A worker is named only once approved.
      expect(approvalEndedIn(401, ended({ outcome: { state, request: ID, worker: 'nas-box' } }))).toEqual({ outcome: { state, request: ID } })
    }
    expect(approvalEndedIn(401, ended({ outcome: { state: 'approved', request: ID } }))).toEqual({ outcome: { state: 'approved', request: ID } })
  })

  it('without an outcome it can read, ended with no word of how', () => {
    expect(approvalEndedIn(401, ended())).toEqual({})
    for (const outcome of [null, 'approved', { state: 'approved' }, { state: 'renamed', request: ID }, { state: 'gone', request: 7 }]) {
      expect(approvalEndedIn(401, ended({ outcome }))).toEqual({})
    }
  })

  it('is none for any other reply: a sign-in refused for a request no longer waiting signed nobody in', () => {
    const outcome = { state: 'gone', request: ID }
    expect(approvalEndedIn(404, ended({ outcome }))).toBeUndefined()
    expect(approvalEndedIn(409, ended({ outcome }))).toBeUndefined()
    expect(approvalEndedIn(401, { title: 'Unauthorized', status: 401, detail: 'sign in required' })).toBeUndefined()
    expect(approvalEndedIn(401, { type: 'https://watchmy.media/problems/confirm-password' })).toBeUndefined()
    expect(approvalEndedIn(401, null)).toBeUndefined()
    expect(approvalEndedIn(401, 'approval-ended')).toBeUndefined()
  })
})
