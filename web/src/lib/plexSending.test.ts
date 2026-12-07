import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import {
  checkExamples,
  checkMetrics,
  checkTotals,
  exampleLine,
  leavingSenders,
  myBanner,
  myLede,
  mySavedLine,
  myWaitingLine,
  nobodyCanSend,
  notSentLine,
  sendCheckMessage,
  sendQueueMessage,
  sendRow,
  sendSaved,
  sendSaveLabel,
  sendSaveMessage,
  sendStep,
  sendingBanner,
  sendingSummary,
  sendTitle,
  turningOffMessage,
  weekLine,
  type MySending,
} from './plexSending'

type Person = components['schemas']['PlexSendingPerson']
type Sending = components['schemas']['PlexSending']

const counts = (c: Partial<Person['lastWeek']> = {}): Person['lastWeek'] => ({
  sent: 0, alreadyWatched: 0, notOnPlex: 0, needsCloserMatch: 0, noAccess: 0, couldntSend: 0, dropped: 0, ...c,
})

function person(userId: number, userName: string, p: Partial<Person> = {}): Person {
  const enabled = p.enabled ?? false
  const turnedOff = p.turnedOff ?? false
  return {
    userId, userName, plexUserId: userId * 10, kind: 'managed', enabled, turnedOff, sending: enabled && !turnedOff,
    status: 'ready', waiting: 0, retryable: 0, lastWeek: counts(), total: counts(), examples: [], ...p,
  }
}

const sending = (people: Person[], s: Partial<Sending> = {}): Sending => ({
  connectionId: 1, generation: 3, status: 'connected', waiting: people.reduce((n, p) => n + p.waiting, 0), people, ...s,
})

const robin = person(1, 'Robin', { kind: 'owner' })
const alex = person(2, 'Alex')
const sam = person(3, 'Sam', { kind: 'account' })

describe('sendStep', () => {
  it('opens on Who sends until it is saved', () => {
    expect(sendStep(undefined, {})).toBe('people')
    expect(sendStep('done', {})).toBe('people')
  })

  it('offers earlier marks after turning people on, until they are settled', () => {
    const saved = { on: [1, 2], off: [], names: {}, dropped: 0, sentOff: 0, sending: [1, 2] }
    expect(sendStep('earlier', { saved })).toBe('earlier')
    expect(sendStep('done', { saved })).toBe('earlier')
    expect(sendStep('people', { saved })).toBe('people')
    expect(sendStep('earlier', { saved, finished: true })).toBe('done')
    expect(sendStep(undefined, { saved, finished: true, queued: 212 })).toBe('done')
  })

  it('skips earlier marks when nobody new was turned on', () => {
    const saved = { on: [], off: [2], names: {}, dropped: 1, sentOff: 13, sending: [1] }
    expect(sendStep('earlier', { saved })).toBe('done')
    expect(sendStep(undefined, { saved })).toBe('done')
  })
})

describe('Who sends', () => {
  it('lets nobody turn on a person who needs a PIN or whose access was refused', () => {
    expect(sendRow(person(5, 'Jordan', { status: 'needs_pin' }), false, 'Maple House', true)).toMatchObject({ pill: { label: 'Needs a PIN' }, canTurnOn: false })
    expect(sendRow(person(5, 'Jordan'), false, 'Maple House', true, 'needs_pin')).toMatchObject({ pill: { label: 'Needs a PIN' }, canTurnOn: false })
    const casey = sendRow(person(4, 'Casey', { kind: 'account', status: 'access_refused' }), false, 'Maple House', true)
    expect(casey).toMatchObject({ pill: { tone: 'warn', label: 'Needs reconnecting' }, canTurnOn: false })
    expect(casey.note).toBe('Plex refused Casey’s access. Reconnect Plex on the hub, or check Maple House is still shared with Casey.')
  })

  it('lets nobody new be turned on while the connection needs reconnecting', () => {
    expect(sendRow(alex, false, 'Maple House', false).canTurnOn).toBe(false)
    expect(sendRow(person(2, 'Alex', { enabled: true }), true, 'Maple House', false).canTurnOn).toBe(true)
  })

  it('says a person turned it off for themselves, and keeps the admin’s switch usable', () => {
    const row = sendRow(person(3, 'Sam', { enabled: true, turnedOff: true }), true, 'Maple House', true)
    expect(row).toMatchObject({ pill: { tone: 'off', label: 'Off · Sam’s choice' }, canTurnOn: true })
    expect(row.note).toBe('Your switch is on, but Sam turned sending off under You › Plex. Only Sam can turn it back on.')
  })

  it('says what an invited account’s own sync does, and which switches are being turned off', () => {
    expect(sendRow(sam, false, 'Maple House', true).note).toBe('Sam’s own Plex account. With Plex’s sync on, marks reach every Plex server Sam uses.')
    expect(sendRow(person(2, 'Alex', { enabled: true }), false, 'Maple House', true).pill).toEqual({ tone: 'now', label: 'Turning off' })
    expect(sendRow(person(2, 'Alex', { enabled: true }), true, 'Maple House', true).pill).toEqual({ tone: 'ok', label: 'Sending' })
  })

  it('names who the first save turns on, and says why the button is off', () => {
    const people = [robin, alex, sam]
    expect(sendSaveLabel(people, { 1: false, 2: false, 3: false })).toMatchObject({ first: true, reason: 'Turn on at least one person to continue. To leave sending off, choose Exit.' })
    expect(sendSaveLabel(people, { 1: true, 2: true, 3: false })).toEqual({ label: 'Turn on for Robin and Alex', first: true })
    const on = [person(1, 'Robin', { enabled: true }), alex]
    expect(sendSaveLabel(on, { 1: true, 2: false })).toMatchObject({ label: 'Save who sends', first: false, reason: expect.any(String) })
    expect(sendSaveLabel(on, { 1: false, 2: false })).toEqual({ label: 'Save who sends', first: false })
  })

  it('warns before turning someone off, with what is dropped and what stays', () => {
    expect(turningOffMessage([person(2, 'Alex', { enabled: true, waiting: 1 })])).toEqual({
      tone: 'warn',
      title: 'Turning sending off for Alex',
      body: 'Nothing more is sent for Alex. 1 mark still waiting is dropped. What was already sent stays on Plex.',
    })
    expect(turningOffMessage([])).toBeNull()
  })

  it('records what a save did for the steps after it', () => {
    const before = [person(1, 'Robin', { enabled: true }), person(2, 'Alex', { enabled: true, waiting: 1, total: counts({ sent: 13 }) }), sam]
    const after = [person(1, 'Robin', { enabled: true }), person(2, 'Alex'), person(3, 'Sam', { enabled: true })]
    expect(sendSaved(before, { 1: true, 2: false, 3: true }, after)).toEqual({
      on: [3], off: [2], names: { 1: 'Robin', 2: 'Alex', 3: 'Sam' }, dropped: 1, sentOff: 13, sending: [1, 3],
    })
  })

  it('says why nobody linked can send yet', () => {
    const people = [person(5, 'Jordan', { status: 'needs_pin' }), person(4, 'Casey', { status: 'access_refused' })]
    const rows = people.map((p) => sendRow(p, false, 'Maple House', true))
    expect(nobodyCanSend(people, rows)?.body).toBe('Jordan needs a PIN and Casey needs reconnecting. Link someone else, or fix those first.')
    expect(nobodyCanSend([robin], [sendRow(robin, false, 'Maple House', true)])).toBeNull()
  })
})

describe('the refusals', () => {
  it('says nothing was saved, and how to go on', () => {
    expect(sendSaveMessage(new Error('stale_generation'), 'Maple House', true)).toMatchObject({ title: 'Maple House’s people changed while you were here', fix: { do: 'refresh' } })
    expect(sendSaveMessage(new Error('needs_reconnect'), 'Maple House', true)).toMatchObject({ fix: { do: 'reconnect' } })
    expect(sendSaveMessage(new Error('plex_user_not_ready'), 'Maple House', false)).toMatchObject({ fix: { do: 'refresh' } })
    expect(sendSaveMessage(new Error('timeout'), 'Maple House', false)).toMatchObject({ title: 'Couldn’t reach Maple House' })
    expect(sendSaveMessage(new TypeError('Failed to fetch'), 'Maple House', true)).toEqual({
      tone: 'err',
      title: 'Couldn’t turn sending on',
      body: 'Nothing was saved: sending is still off for everyone. Your switches are kept. Check this server’s connection, then try again.',
      fix: { do: 'try-again', label: 'Try again' },
    })
    expect(sendSaveMessage(null, 'Maple House', true)).toBeNull()
  })

  it('words each way a check can end without numbers', () => {
    expect(sendCheckMessage('stale_check', 'Maple House')?.title).toBe('Who sends changed since this check')
    expect(sendCheckMessage('check_not_ready', 'Maple House')?.title).toBe('This check is more than 15 minutes old')
    expect(sendCheckMessage(new Error('check_running'), 'Maple House')?.title).toBe('A check is already running')
    expect(sendCheckMessage(new Error('nobody_sending'), 'Maple House')?.fix?.do).toBe('choose-who')
    expect(sendCheckMessage('unreachable', 'Maple House')).toMatchObject({ title: 'Couldn’t reach Maple House', fix: { do: 'check-again' } })
  })

  it('offers to try a send again while the check is still good', () => {
    expect(sendQueueMessage(new TypeError('x'), 'Maple House', 9)).toMatchObject({
      title: 'Couldn’t queue the earlier marks',
      body: 'Nothing was sent. The check is still good for 9 minutes: try again, or check again if it keeps failing.',
      fix: { do: 'try-again' },
    })
    expect(sendQueueMessage(new TypeError('x'), 'Maple House', 0)?.fix?.do).toBe('check-again')
    expect(sendQueueMessage(new Error('stale_check'), 'Maple House', 9)?.title).toBe('Who sends changed since this check')
  })
})

describe('the check’s numbers', () => {
  const check = {
    people: [
      { userId: 1, userName: 'Robin', plexUserId: 10, status: 'complete' as const, reason: '', counts: { willSend: 148, alreadyWatched: 300, notOnPlex: 10, needsCloserMatch: 2, noAccess: 0, fromPlex: 500 }, examples: [] },
      { userId: 2, userName: 'Alex', plexUserId: 20, status: 'complete' as const, reason: '', counts: { willSend: 64, alreadyWatched: 40, notOnPlex: 8, needsCloserMatch: 1, noAccess: 0, fromPlex: 90 }, examples: [] },
    ],
  }

  it('adds up every person, and draws five tiles', () => {
    const t = checkTotals(check)
    expect(t).toEqual({ willSend: 212, alreadyWatched: 340, notOnPlex: 18, needsCloserMatch: 3, noAccess: 0, fromPlex: 590 })
    expect(checkMetrics(t).map(([n]) => n)).toEqual([212, 340, 18, 3, 590])
    expect(notSentLine(t, 'Maple House')).toBe('18 titles Maple House doesn’t have and 3 with more than one version on Plex.')
  })

  it('lists a few titles to send, and how many more', () => {
    const examples = [
      { category: 'willSend' as const, itemType: 'movie' as const, itemId: 1, title: 'The Long Field', show: '', season: 0, episode: 0 },
      { category: 'willSend' as const, itemType: 'episode' as const, itemId: 2, title: 'Pilot', show: 'Harbor Lights', season: 1, episode: 1 },
      { category: 'notOnPlex' as const, itemType: 'movie' as const, itemId: 3, title: 'Gone', show: '', season: 0, episode: 0 },
    ]
    expect(checkExamples(examples, 148)).toBe('The Long Field · Harbor Lights S01E01 · and 146 more')
  })
})

describe('the hub’s section', () => {
  it('waits for links, then is off, then counts', () => {
    expect(sendingSummary(sending([]))).toEqual({ kind: 'waiting' })
    expect(sendingSummary(sending([robin, alex]))).toEqual({ kind: 'off' })
    const on = sending([
      person(1, 'Robin', { enabled: true, lastWeek: counts({ sent: 26, alreadyWatched: 3 }), total: counts({ sent: 60 }) }),
      person(2, 'Alex', { enabled: true, waiting: 1, lastWeek: counts({ sent: 13 }) }),
      person(4, 'Casey', { enabled: true, lastWeek: counts({ sent: 2, couldntSend: 2 }) }),
      person(3, 'Sam', { enabled: true, turnedOff: true }),
      person(5, 'Jordan'),
    ])
    expect(sendingSummary(on)).toMatchObject({
      kind: 'on',
      title: 'Sending for 3 of 5 people',
      on: true,
      line: '41 sent in the last 7 days · 2 couldn’t send · 1 waiting, goes in about 2 minutes',
    })
  })

  it('says when nobody sends, after everyone was turned off', () => {
    expect(sendingSummary(sending([person(1, 'Robin', { enabled: true, turnedOff: true }), alex]))).toMatchObject({
      title: 'Sending for 0 of 2 people',
      on: false,
      line: 'Nobody sends now. What was already sent stays on Plex.',
    })
  })

  it('says nothing was sent yet before anything was', () => {
    expect(sendingSummary(sending([person(1, 'Robin', { enabled: true }), person(2, 'Alex', { enabled: true }), sam]))).toMatchObject({
      title: 'Sending for 2 of 3 people',
      line: 'Nothing sent yet. When Robin or Alex finish something here, it shows here.',
    })
  })

  it('writes a person’s week and a few recent titles', () => {
    expect(weekLine(counts({ sent: 26, alreadyWatched: 3, notOnPlex: 1 }), 0)).toBe('26 sent · 3 already watched on Plex · 1 not on Plex')
    expect(weekLine(counts({ sent: 2, couldntSend: 2, needsCloserMatch: 1 }), 0)).toBe('2 sent · 1 needs a closer match · 2 couldn’t send')
    const now = Date.parse('2026-12-07T15:00:00Z')
    const examples = [
      { outcome: 'sent' as const, kind: 'play' as const, itemType: 'episode' as const, itemId: 1, title: 'Fog', show: 'Harbor Lights', season: 2, episode: 5, at: '2026-12-07T14:00:00Z' },
      { outcome: 'needs_closer_match' as const, kind: 'mark' as const, itemType: 'movie' as const, itemId: 2, title: 'Paper Moons', show: '', season: 0, episode: 0, at: '2026-12-07T13:00:00Z' },
    ]
    expect(exampleLine(examples, 'Maple House', now, 'Casey')).toBe('Harbor Lights S02E05, 1 hour ago · Paper Moons: more than one version on Plex')
    expect(sendTitle({ ...examples[1], title: '' })).toBe('A title no longer here')
  })
})

describe('the banners', () => {
  it('puts the connection first, then someone refused, then what couldn’t be sent', () => {
    const casey = person(4, 'Casey', { enabled: true, status: 'access_refused', waiting: 3 })
    const robinOn = person(1, 'Robin', { enabled: true, waiting: 10, retryable: 2 })
    const hold = sendingBanner(sending([robinOn, casey], { status: 'needs_reconnect' }), 'Maple House')
    expect(hold).toMatchObject({ kind: 'hold', message: { title: 'Sending is on hold: Plex needs you to sign in again', fix: { do: 'reconnect' } } })
    expect(hold?.message.body).toBe('Maple House stopped accepting this server. 13 marks for Robin and Casey are waiting and go once you reconnect. They wait up to 7 days. Reconnecting keeps your links.')
    const refused = sendingBanner(sending([robinOn, casey]), 'Maple House')
    expect(refused?.message).toMatchObject({
      title: 'Plex refused Casey’s access, so sending for Casey stopped',
      body: '3 marks for Casey are waiting. Check Maple House is still shared with Casey in Plex, then reconnect. Robin still sends.',
    })
    expect(sendingBanner(sending([robinOn]), 'Maple House')).toMatchObject({ kind: 'couldnt', count: 2, people: [1], message: { title: '2 marks couldn’t be sent to Maple House' } })
    expect(sendingBanner(sending([robin]), 'Maple House')).toBeNull()
  })

  it('warns in Link’s review before someone who sends is left out', () => {
    const casey = person(4, 'Casey', { enabled: true, waiting: 3 })
    expect(leavingSenders([casey], { 40: 0 })).toEqual({
      tone: 'warn',
      title: 'Leaving Casey out stops sending for Casey',
      body: '3 marks waiting for Casey are dropped. What was already sent stays on Plex.',
    })
    expect(leavingSenders([casey], { 40: 9 })?.title).toBe('Changing Casey’s link stops sending for Casey')
    expect(leavingSenders([casey], { 40: 4 })).toBeNull()
    expect(leavingSenders([person(5, 'Jordan')], { 50: 0 })).toBeNull()
  })
})

describe('You › Plex', () => {
  const mine = (m: Partial<MySending> = {}): MySending => ({ available: true, on: true, sending: true, server: '', turnedOnBy: '', status: 'ready', waiting: 0, lastWeek: counts(), recent: [], ...m })

  it('says who turned it on, and that the person has the last word', () => {
    expect(myLede(mine({ server: 'Maple House', turnedOnBy: 'Robin' }), { name: 'Alex' })).toBe(
      'Robin, an admin here, turned on sending what you watch to Maple House, the Plex server this one reads from. You have the last word.',
    )
    expect(myLede(mine({ server: 'Maple House', turnedOnBy: 'Robin' }), { name: 'Robin', isAdmin: true })).toBe('You turned on sending what you watch to Maple House. You can turn it off here.')
    expect(myLede(mine(), { name: 'Alex' })).toBe('An admin here turned on sending what you watch to the Plex server this one reads from. You have the last word.')
  })

  it('says what turning it off dropped, and what stays', () => {
    expect(mySavedLine(false, 1)).toBe('Nothing you watch here is sent now. 1 mark that was waiting was dropped. What was already sent stays on Plex.')
    expect(mySavedLine(false, 0)).toBe('Nothing you watch here is sent now. What was already sent stays on Plex.')
    expect(mySavedLine(true, 0, 'Maple House')).toBe('What you finish from now on is sent to Maple House.')
  })

  it('says what is on hold and who can fix it', () => {
    expect(myBanner(mine({ status: 'on_hold', waiting: 3, server: 'Maple House' }))).toMatchObject({
      title: 'On hold: Maple House needs an admin to reconnect it',
      body: '3 of your marks are waiting, and go once it’s reconnected. They wait up to 7 days. Nothing is lost here.',
    })
    expect(myBanner(mine({ status: 'access_refused' }))?.title).toBe('Plex refused your access')
    expect(myBanner(mine({ lastWeek: counts({ couldntSend: 2 }), server: 'Maple House' }))).toMatchObject({
      title: '2 of your marks couldn’t be sent',
      body: 'Maple House didn’t take them for 7 days. They’re still watched here. An admin can send them again from Settings › Plex.',
    })
    expect(myBanner(mine({ status: 'needs_pin', waiting: 1 }))).toMatchObject({
      title: 'Your Plex profile has a PIN now',
      body: 'Nothing can be sent for a profile with a PIN. 1 of your marks is waiting, and goes once the PIN is removed in Plex. It waits up to 7 days.',
    })
    expect(myBanner(mine({ on: false, sending: false, status: 'on_hold' }))).toBeNull()
  })

  it('says when waiting marks go, or why they haven’t', () => {
    expect(myWaitingLine(mine(), 'Maple House')).toBeUndefined()
    expect(myWaitingLine(mine({ waiting: 1 }), 'Maple House')).toBe('It goes in about 2 minutes.')
    expect(myWaitingLine(mine({ waiting: 4 }), 'Maple House')).toBe('They go over the next few minutes.')
    expect(myWaitingLine(mine({ waiting: 4, status: 'retrying' }), 'Maple House')).toBe('Maple House didn’t answer the last try. They go when it does, and wait up to 7 days.')
    expect(myWaitingLine(mine({ waiting: 4, status: 'on_hold' }), 'Maple House')).toBeUndefined()
  })
})
