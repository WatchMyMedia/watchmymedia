// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { request, worker } from '../../../lib/workersStandIns'
import { draw, fakeServer, settle } from '../../../testing/press'
import { nameLikeLoaded } from './useNameLike'
import { AskingSection } from './Workers'

// The look-alike rules, Unicode's confusables table, wait for a machine to ask. This file
// has a module registry of its own, so nothing loaded them before it.

describe('the look-alike rules', () => {
  it('load only once a machine is listed asking, and then warn of a name like a worker’s', async () => {
    fakeServer()
    const workers = [worker('Den PC')]
    await draw(<AskingSection requests={[]} workers={workers} />, { path: '/settings/transcoding' })
    await settle()
    expect(nameLikeLoaded()).toBe(false)
    const d = await draw(<AskingSection requests={[request({ name: 'Den/PC' })]} workers={workers} />, { path: '/settings/transcoding' })
    // A 74 kB module the first time: transforming it can take longer than a few rounds of the event loop.
    await vi.waitFor(() => expect(nameLikeLoaded()).toBe(true))
    await settle()
    expect(d.words()).toContain('A worker is already called Den PC.')
  })
})
