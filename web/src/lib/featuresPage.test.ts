import { describe, expect, it } from 'vitest'
import { BASICS, CARDS, type FeatureState } from './features'
import { backupsLine, buttonFor, closedBrowserWords, headWords, setupGuide, troubles, walkHref, type View } from './featuresPage'

const task = { label: 'Set up', href: '/settings/x' }
const state = (s: FeatureState): View => ({ kind: 'state', state: s })
const notSetUp = state({ state: 'not-set-up', task })
const on = state({ state: 'on', line: 'On', task })
const broken = (tone: 'err' | 'warn', title: string) => state({ state: 'attention', line: title, task: { label: title, href: '/settings/x' }, problem: { tone, title, body: 'Body.' } })
const basic = (id: string) => BASICS.find((b) => b.id === id)!
const guideOf = (views: Record<string, View>, putAway: string[] = []) => setupGuide(BASICS.map((b) => ({ basic: b, view: views[b.id] ?? on })), putAway)

describe('the setup guide', () => {
  it('marks the first basic not done as Now and counts what is done', () => {
    const g = guideOf({ posters: notSetUp, languages: notSetUp })
    expect(g.rows.map((r) => r.kind)).toEqual(['done', 'now', 'todo', 'done', 'done'])
    expect([g.done, g.total]).toEqual([3, 5])
    expect(g.left.map((b) => b.id)).toEqual(['posters', 'languages'])
  })

  it('counts a basic set in config.yaml as done', () => {
    const g = guideOf({ posters: state({ state: 'config', on: true, line: 'Set in config.yaml', task }) })
    expect(g.rows[1].kind).toBe('config')
    expect(g.done).toBe(5)
  })

  it('leaves an optional basic put away out of what is left, but never one that needs attention', () => {
    const g = guideOf({ posters: notSetUp, languages: notSetUp }, ['posters'])
    expect(g.rows[1].kind).toBe('put-away')
    expect(g.left.map((b) => b.id)).toEqual(['languages'])
    expect(guideOf({ languages: broken('warn', 'Refused') }, ['languages']).rows[2].kind).toBe('bad')
  })

  it('ignores Not now on a basic that isn’t optional', () => {
    expect(guideOf({ away: notSetUp }, ['away']).rows[3].kind).toBe('now')
  })

  it('waits, and says nothing of counts, while a reply is out', () => {
    const g = guideOf({ conversion: { kind: 'waiting' } })
    expect(g.waiting).toBe(true)
    expect(headWords({ name: 'den', guide: g, cards: [], attention: 0, newCount: 0 })).toEqual({ lede: 'Checking how this server stands…' })
  })

  it('walks through the rest from the first basic left, once two or more are', () => {
    expect(walkHref([basic('posters'), basic('away')])).toBe('/setup?step=tmdb')
    expect(walkHref([basic('away')])).toBeNull()
  })
})

describe('Needs attention', () => {
  it('lists what stops something first, then the rest, in the catalog’s order', () => {
    const t = troubles([
      { entry: CARDS[0], view: broken('warn', 'A warning') },
      { entry: CARDS[1], view: on },
      { entry: CARDS[2], view: broken('err', 'An error') },
      { entry: CARDS[3], view: { kind: 'failed' } },
    ])
    expect(t.map((x) => x.problem.title)).toEqual(['An error', 'A warning'])
  })

  it('names a fix as a fix', () => {
    expect(buttonFor({ state: 'attention', line: '', task: { label: 'Check the key', href: '/x' }, problem: { tone: 'err', title: '', body: '' } })?.label).toBe('Fix: Check the key')
    expect(buttonFor({ state: 'cant', line: '' })).toBeNull()
  })
})

describe('the head', () => {
  const g = guideOf({})
  it('says the update and what needs attention first', () => {
    expect(headWords({ name: 'den', guide: g, cards: [on], attention: 2, newCount: 1, version: '3.6.0' })).toEqual({
      lede: 'den · Updated to 3.6.0, with 1 new feature. 2 things need attention.',
      pill: { tone: 'warn', label: 'Needs attention' },
    })
  })

  it('says how far setup is while basics are left', () => {
    expect(headWords({ name: 'den', guide: guideOf({ posters: notSetUp }), cards: [notSetUp, notSetUp, on], attention: 0, newCount: 0 })).toEqual({
      lede: 'den · 4 of 5 setup steps done. 2 features you can add.',
      pill: { tone: 'now', label: '1 step left' },
    })
  })

  it('says what is on once set up', () => {
    expect(headWords({ name: '', guide: g, cards: [on, on, notSetUp, { kind: 'failed' }], attention: 0, newCount: 0 })).toEqual({
      lede: 'Set up. 2 features on, 1 more you can add.',
      pill: { tone: 'ok', label: 'Set up' },
    })
  })
})

describe('the foot and the notifications panel', () => {
  const now = Date.parse('2026-12-29T15:00:00Z')
  it('says how backups stand', () => {
    expect(backupsLine(7, [{ modTime: '2026-12-29T12:00:00Z' }, { modTime: '2026-12-28T12:00:00Z' }], now)).toBe('Backups run nightly, 7 kept, the last one 3 h ago.')
    expect(backupsLine(7, [], now)).toBe('Backups run nightly, 7 kept, and none made yet.')
    expect(backupsLine(0, [], now)).toBe('Nightly backups are off.')
  })

  it('says where notifications reach a closed browser', () => {
    expect(closedBrowserWords({ origin: 'https://watch.example.com', secure: true }).ok).toBe(true)
    expect(closedBrowserWords({ origin: 'http://192.0.2.10:27587', secure: false, outside: 'https://watch.example.com/' })).toMatchObject({ ok: true, body: 'Works at https://watch.example.com, where each person turns it on per browser.' })
    expect(closedBrowserWords({ origin: 'http://192.0.2.10:27587', secure: false })).toMatchObject({ ok: false, title: 'With the browser closed: not at this address' })
  })
})
