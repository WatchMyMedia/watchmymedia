import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import {
  DOWNLOAD_APPS, addRefusal, addSteps, cantRequest, deleteRefusal, deleteSavedNote, downloadSavedNote, freeNameFor, nameList, nameProblem, nameTaken, passwordProblem,
  personId, personLine, possessive, removeUserPasskeysWords, resetPasswordBody, resetRefusal, resolveAddStep, seerrRefusal, seerrState, userPasskeysLine,
} from './usersSettings'

const refused = (status: number, detail: string) => new ApiError(new Response('', { status }), { detail })

describe('Add a person', () => {
  it('asks for the password away from home only when adding an admin', () => {
    expect(addSteps(false).map((s) => s.guarded ?? false)).toEqual([false, false, false])
    expect(addSteps(true)[1]).toMatchObject({ key: 'password', guarded: true })
  })
  it('opens Name and role until there is a name', () => {
    expect(resolveAddStep(undefined, { name: '', admin: false }).key).toBe('name')
    expect(resolveAddStep('password', { name: '  ', admin: false }).key).toBe('name')
    expect(resolveAddStep('added', { name: 'Sam', admin: true }).key).toBe('password')
    expect(resolveAddStep('password', { name: 'Sam', admin: true }).key).toBe('password')
    expect(resolveAddStep('name', { name: 'Sam', admin: true }).key).toBe('name')
  })
  it('goes back to Name and role when the server says the name is taken', () => {
    expect(resolveAddStep('password', { name: 'Sam', admin: false, nameError: 'taken' }).key).toBe('name')
  })
  it('asks a member what they can watch on a server that keeps limits, and never an admin', () => {
    expect(addSteps(false, true).map((s) => s.key)).toEqual(['name', 'watch', 'password', 'added'])
    expect(addSteps(true, true).map((s) => s.key)).toEqual(['name', 'password', 'added'])
    expect(addSteps(false, false).map((s) => s.key)).toEqual(['name', 'password', 'added'])
    expect(resolveAddStep('password', { name: 'Riley', admin: false }, true).key).toBe('watch')
    expect(resolveAddStep('password', { name: 'Riley', admin: false, watchPassed: true }, true).key).toBe('password')
    expect(resolveAddStep('watch', { name: 'Riley', admin: true }, true).key).toBe('password')
    expect(resolveAddStep('watch', { name: 'Riley', admin: false, created: { id: 5, name: 'Riley', admin: false, recordHistory: true } }, true).key).toBe('added')
  })
  it('shows only Added once the person is added, since the account can’t be unmade', () => {
    const created = { id: 4, name: 'Sam', admin: true, recordHistory: true }
    for (const step of [undefined, 'name', 'password', 'added', 'nope']) expect(resolveAddStep(step, { name: 'Sam', admin: true, created }).key).toBe('added')
  })
})

describe('names', () => {
  const people = ['Robin', 'Alex', 'Alex B']
  it('are taken whatever their case', () => {
    expect(nameTaken('alex', people)).toBe(true)
    expect(nameTaken(' ALEX ', people)).toBe(true)
    expect(nameTaken('Casey', people)).toBe(false)
  })
  it('suggest the next free letter', () => {
    expect(freeNameFor('Casey', people)).toBe('Casey B')
    expect(freeNameFor('Alex', people)).toBe('Alex C')
  })
  it('say why they can’t be used, as the board words it', () => {
    expect(nameProblem('Alex', ['Alex'])).toEqual({ title: 'There’s already a person called Alex', text: 'Names have to be different. Try Alex B.' })
    expect(nameProblem('  ', [])?.title).toBe('Enter a name')
    expect(nameProblem('x'.repeat(65), [])?.title).toBe('That name is too long')
    expect(nameProblem('Sam', ['Alex'])).toBeNull()
  })
})

describe('passwords', () => {
  it('need eight characters or more, typed once', () => {
    expect(passwordProblem('short')).toBe('Use 8 characters or more.')
    expect(passwordProblem('long enough')).toBeNull()
  })
})

describe('refusals', () => {
  it('sends a taken name back to its field with a suggestion', () => {
    expect(addRefusal(refused(422, 'a user named "Sam" already exists'), 'Sam', ['Alex'])).toEqual({
      field: { field: 'name', text: 'There’s already a person called Sam. Names have to be different. Try Sam B.' },
    })
  })
  it('keeps a short password under its field', () => {
    expect(addRefusal(refused(422, 'password must be at least 8 characters'), 'Sam', []).field).toEqual({ field: 'password', text: 'Use 8 characters or more.' })
  })
  it('puts anything else above the footer', () => {
    const r = addRefusal(refused(500, 'disk full'), 'Sam', [])
    expect(r.step).toEqual({ title: 'Sam wasn’t added', text: 'Disk full.' })
    expect(addRefusal(new TypeError('fetch failed'), 'Sam', []).step?.text).toMatch(/didn’t answer/)
  })
  it('removes their passkeys with a reset unless the box was unticked, whatever count the page holds', () => {
    // The page's count can be 0 while they have one it hasn't fetched: the box's answer goes anyway.
    expect(resetPasswordBody('new-password-1', true)).toEqual({ password: 'new-password-1', removePasskeys: true })
    expect(resetPasswordBody('new-password-1', false)).toEqual({ password: 'new-password-1', removePasskeys: false })
  })
  it('words a reset', () => {
    expect(resetRefusal(refused(422, 'password must be at least 8 characters'), 'Alex')).toMatch(/^Use 8 characters/)
    expect(resetRefusal(refused(404, 'user not found'), 'Alex')).toBe('Alex was deleted, so there’s no password to reset.')
    expect(resetRefusal(refused(409, 'change your own password under Account & devices'), 'Alex')).toBe('Change your own password under Account & devices.')
  })
  it('words a delete', () => {
    expect(deleteRefusal(refused(404, 'user not found'), 'Alex')).toBe('Alex was already deleted.')
    expect(deleteRefusal(refused(409, 'you cannot delete your own account'), 'Alex')).toBe('You can’t delete your own account.')
    expect(deleteRefusal(refused(500, ''), 'Alex')).toMatch(/Alex wasn’t deleted/)
  })
  it('words a Seerr link', () => {
    expect(seerrRefusal(refused(422, 'Seerr has no user 7'), 'alex', 'Alex')).toEqual({
      title: 'Seerr has no user “alex” any more',
      text: 'The choice wasn’t saved. Pick another Seerr user, or None and Alex can’t request.',
    })
    expect(seerrRefusal(refused(503, 'integrations are off'), 'alex', 'Alex').title).toBe('Integrations are off on this server')
    expect(seerrRefusal(refused(502, 'could not reach the app: timeout'), 'alex', 'Alex').title).toBe('Couldn’t reach Seerr')
  })
})

describe('a person’s row', () => {
  const seerr = [{ id: 1, canRequest: true }, { id: 2, canRequest: false }]
  it('knows their Seerr state only once Seerr’s users are read', () => {
    expect(seerrState(1, undefined)).toBeUndefined()
    expect(seerrState(undefined, seerr)).toBe('none')
    expect(seerrState(1, seerr)).toBe('linked')
    expect(seerrState(2, seerr)).toBe('cant')
    expect(seerrState(9, seerr)).toBe('gone')
    expect([undefined, 'linked', 'none', 'gone', 'cant'].map((s) => cantRequest(s as never))).toEqual([false, false, true, true, true])
  })
  it('says what is recorded and linked', () => {
    expect(personLine({ recordHistory: true, plexLinked: true, devices: 3 })).toBe('History recorded · linked to Plex · played on 3 devices')
    expect(personLine({ recordHistory: false, seerr: 'none' })).toBe('History not recorded · no Seerr user')
    expect(personLine({ recordHistory: true, devices: 1 })).toBe('History recorded · played on 1 device')
    expect(personLine({ recordHistory: true, devices: 3, passkeys: 2 })).toBe('History recorded · played on 3 devices · 2 passkeys')
    expect(personLine({ recordHistory: true, passkeys: 1 })).toBe('History recorded · 1 passkey')
  })
  it('reads an address', () => {
    expect(personId('4')).toBe(4)
    expect(personId('x')).toBe(0)
    expect(personId(undefined)).toBe(0)
  })
})

describe('what everyone can do', () => {
  const people = [{ name: 'Robin', isAdmin: true }, { name: 'Alex', isAdmin: false }, { name: 'Casey', isAdmin: false }]
  it('names the people who lose downloads', () => {
    expect(downloadSavedNote('everyone', 'admins', people)).toBe('Alex and Casey’s downloads are removed from their devices the next time each app syncs.')
    expect(downloadSavedNote('admins', 'none', people)).toBe('Robin’s downloads are removed from their devices the next time each app syncs.')
    // iPhone and iPad download too, not only Android phones and tablets.
    expect(DOWNLOAD_APPS).toBe('In the Android app on phones and tablets, and the iPhone and iPad app.')
    expect(downloadSavedNote('everyone', 'none', [...people, { name: 'Sam', isAdmin: false }])).toMatch(/^4 people’s downloads/)
  })
  it('says what opened up', () => {
    expect(downloadSavedNote('admins', 'everyone', people)).toBe('Everyone with an account can now download to watch offline.')
    expect(downloadSavedNote('none', 'admins', people)).toBe('Admins can download to watch offline.')
    expect(deleteSavedNote('everyone')).toMatch(/^Everyone/)
    expect(deleteSavedNote('admins')).toMatch(/^Only admins/)
  })
  it('words names', () => {
    expect(possessive('Alex')).toBe('Alex’s')
    expect(possessive('Chris')).toBe('Chris’')
    expect(nameList(['Alex', 'Casey', 'Sam'])).toBe('Alex, Casey and Sam')
  })
})

describe('a person’s passkeys', () => {
  it('words a person’s passkeys and removing them', () => {
    expect(userPasskeysLine('Alex', 2)).toBe('Alex has 2. People add their own under Account & devices.')
    expect(userPasskeysLine('Alex', 0)).toBe('Alex has none. People add their own under Account & devices.')
    const two = removeUserPasskeysWords('Alex', 2)
    expect(two).toMatchObject({ title: 'Remove Alex’s 2 passkeys?', confirm: 'Remove 2 passkeys', stops: 'Signing in as Alex with either passkey, at once.', done: 'Alex’s 2 passkeys are removed' })
    const one = removeUserPasskeysWords('Chris', 1)
    expect(one).toMatchObject({ title: 'Remove Chris’ passkey?', confirm: 'Remove passkey', stops: 'Signing in as Chris with it, at once.', done: 'Chris’ passkey is removed' })
    expect(removeUserPasskeysWords('Sam', 4).stops).toBe('Signing in as Sam with any of them, at once.')
  })
})
