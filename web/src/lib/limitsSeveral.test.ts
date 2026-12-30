import { describe, expect, it } from 'vitest'
import { afterRule, canWatchWords, severalLede, severalMembers, severalReason, severalRule, severalSavedWords, severalTitle, type Seen } from './limitsSeveral'
import type { TitleViewer } from './limits'

const viewer = (userId: number, name: string, o: Partial<TitleViewer> = {}): TitleViewer => ({ userId, name, isAdmin: false, canWatch: true, reason: 'withinLimits', ...o }) as TitleViewer
const robin = viewer(1, 'Robin', { isAdmin: true, reason: 'admin' })
const seen = (reason: string, o: Partial<Seen> = {}): Seen => ({ canWatch: !['rating', 'folders', 'quality', 'unrated', 'hiddenByName', 'notInLibrary'].includes(reason), reason, ...o })
const times = (n: number, s: Seen) => Array.from({ length: n }, () => s)

describe('who can watch several titles', () => {
  it('gathers each member’s answer for every title, admins left out', () => {
    const members = severalMembers([
      [robin, viewer(3, 'Alex'), viewer(4, 'Sam', { reason: 'noLimits' })],
      [robin, viewer(3, 'Alex', { canWatch: false, reason: 'rating' }), viewer(4, 'Sam', { reason: 'noLimits' }), viewer(9, 'New')],
    ])
    expect(members.map((m) => [m.name, canWatchWords(m.seen)])).toEqual([['Alex', 'Can watch 1 of 2'], ['Sam', 'Can watch both']])
  })

  it('counts and says why', () => {
    const nine = [...times(6, seen('withinLimits')), ...times(3, seen('rating'))]
    expect(canWatchWords(nine)).toBe('Can watch 6 of 9')
    expect(severalReason('Alex', nine, { band: 'older-kids' })).toMatch(/^3 are above Alex’s rating/)
    expect(canWatchWords(times(9, seen('noLimits')))).toBe('Can watch all 9')
    expect(severalReason('Sam', times(9, seen('noLimits')))).toBe('Sam has no limits. Hiding these would be Sam’s first.')
    expect(canWatchWords(times(9, seen('rating')))).toBe('Can’t watch any')
    expect(severalReason('Alex', [seen('folders'), seen('quality')], { maxQuality: '1080p' })).toBe('1 is in a folder that’s off for Alex; 1 is above Alex’s quality, 1080p.')
    expect(severalReason('Alex', times(2, seen('withinLimits')))).toBe('Within Alex’s limits.')
  })

  it('presses the choice every title has, and none when they differ', () => {
    const allowed = seen('allowedByName', { rule: 'allow' })
    const hidden = seen('hiddenByName', { rule: 'hide' })
    expect(severalRule(times(3, allowed))).toBe('allow')
    expect(severalRule(times(3, seen('rating')))).toBe('follow')
    expect(severalRule([allowed, hidden])).toBeUndefined()
    expect(severalReason('Alex', [allowed, hidden, seen('withinLimits')])).toBe('Mixed: 1 always allowed, 1 always hidden, 1 follows Alex’s limits. A choice here replaces all three.')
    expect(severalReason('Alex', [allowed, allowed, hidden])).toBe('Mixed: 2 always allowed, 1 always hidden. A choice here replaces both.')
  })

  it('works out what a choice does: a name wins over the rating, not over folders or quality', () => {
    expect(afterRule(seen('rating'), 'allow', true)).toMatchObject({ canWatch: true, reason: 'allowedByName', rule: 'allow' })
    expect(afterRule(seen('withinLimits'), 'hide', true)).toMatchObject({ canWatch: false, reason: 'hiddenByName', rule: 'hide' })
    expect(afterRule(seen('folders'), 'allow', true)).toMatchObject({ canWatch: false, reason: 'folders', rule: 'allow' })
    // Back to limits read before: known. Under a name since before the dialog opened: only the server knows.
    const [alex] = severalMembers([[viewer(3, 'Alex', { canWatch: false, reason: 'rating' })]])
    expect(afterRule(afterRule(alex.seen[0], 'allow', true)!, 'follow', true)).toMatchObject({ canWatch: false, reason: 'rating', rule: undefined })
    const [named] = severalMembers([[viewer(3, 'Alex', { reason: 'allowedByName', rule: 'allow' })]])
    expect(afterRule(named.seen[0], 'follow', true)).toBeUndefined()
    // No limits left at all: everything.
    expect(afterRule(named.seen[0], 'follow', false)).toMatchObject({ canWatch: true, reason: 'noLimits' })
    // Someone's first rule gives them limits: what followed none now follows those.
    const [sam] = severalMembers([[viewer(4, 'Sam', { reason: 'noLimits' })]])
    expect(afterRule(afterRule(sam.seen[0], 'hide', true)!, 'follow', true)).toMatchObject({ canWatch: true, reason: 'withinLimits' })
  })

  it('says what was saved, and what stays hidden all the same', () => {
    const allowed = seen('allowedByName', { rule: 'allow' })
    expect(severalSavedWords('Alex', 'allow', times(9, allowed))).toBe('You allowed all 9 by name; they are on Alex’s Home and in search now.')
    expect(severalSavedWords('Alex', 'allow', [allowed, allowed, seen('folders', { rule: 'allow' })])).toBe('You allowed all 3 by name; 2 are on Alex’s Home and in search now. Still hidden: 1 is in a folder that’s off for Alex.')
    expect(severalSavedWords('Alex', 'hide', times(2, seen('hiddenByName', { rule: 'hide' })))).toBe('You hid both by name; they are gone from Alex’s Home and search now.')
    expect(severalSavedWords('Alex', 'follow', [seen('withinLimits'), seen('rating')])).toBe('Alex’s limits decide, and Alex can watch 1 of 2.')
  })

  it('names what it asks about', () => {
    expect(severalTitle({ movies: 9, shows: 0, episodes: 0 })).toBe('Who can watch these 9 movies?')
    expect(severalTitle({ movies: 1, shows: 0, episodes: 0 }, 'Low Orbit')).toBe('Who can watch Low Orbit?')
    expect(severalLede(9)).toBe('A choice here is made for all nine at once. Admins always can.')
    expect(severalLede(1)).toBe('Admins always can.')
  })
})
