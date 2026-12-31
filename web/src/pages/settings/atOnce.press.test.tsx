// @vitest-environment happy-dom
// @vitest-environment-options {"url":"https://wmm.test/"}
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { UserLimits } from '../../lib/limits'
import recorded from '../../lib/features.replies.json'
import { serverAI } from '../../lib/ai/standIns'
import { CONFIRM_PASSWORD_TYPE, ConfirmationCancelled, registerPasswordPrompt } from '../../api/withConfirm'
import { answerDialog, draw, fakeServer, held, json, person, pick, press, select, toggle, type } from '../../testing/press'
import { AudioSubtitlesSettings } from './AudioSubtitles'
import { HistorySettings } from './History'
import { IntegrationsHub } from './integrations/Hub'
import { ChannelsPage } from './liveTV/Channels'
import { TunerPage } from './liveTV/Tuner'
import { NotificationsSettings } from './Notifications'
import { PlaybackSettings } from './Playback'
import { SecurityHub } from './security/Hub'
import { ServerAiHub } from './serverAi/Hub'
import { SettingsLayout } from './SettingsLayout'
import { PersonPage } from './users/Person'

// Settings pages pressed against a stand-in server: a switch or a choice
// from a list says how its save went in its own row, and shows what was
// chosen from the press until the page has read it back.

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  server = fakeServer()
  server.on('GET', '/api/server', () => ({ status: 200, body: { ...recorded.server, apiLevel: 52 } }))
})
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() })

const words = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
/** The row a control sits in: the nearest box around it that holds `title`. */
function rowOf(control: Element, title: string) {
  let el: Element | null = control
  while (el && !words(el).includes(title)) el = el.parentElement
  return words(el)
}
const refuse = (status: number, detail: string) => ({ status, body: { title: 'No', status, detail } })
const on = (el: Element) => el.getAttribute('aria-checked') === 'true'

describe('Playback', () => {
  const page = async (put: () => Promise<unknown> | unknown) => {
    let prefs = { audio: { languages: [] }, subtitles: { languages: [], mode: 'forced', automaticDownload: false }, skip: { intro: 'ask', recap: 'ask', credits: 'ask', preview: 'none', commercial: 'ask' }, autoplayNext: true }
    server.on('GET', '/api/me/preferences', () => ({ status: 200, body: prefs }))
    server.on('PUT', '/api/me/preferences', async ({ body }) => {
      const no = await put()
      if (no) return no as never
      const b = body as { skip?: object; autoplayNext?: boolean }
      prefs = { ...prefs, ...b, skip: { ...prefs.skip, ...b.skip } }
      return { status: 200, body: prefs }
    })
    return draw(<PlaybackSettings />)
  }

  it('shows the new choice while it saves, then what it did, in that row only', async () => {
    const reply = held()
    await page(() => reply.wait)
    const label = 'Intro'
    const row = (kind: string) => words(document.querySelector(`[data-setting="skip-${kind}"]`))
    await pick(label, 'auto')
    expect(row('intro')).toContain('Saving…')
    expect(select(label).value).toBe('auto')
    expect(select(label).disabled).toBe(true)
    expect(select('Recap').disabled).toBe(false)
    await reply.go()
    expect(row('intro')).toMatch(/Saved\. Intros .*right away/)
    expect(select(label).value).toBe('auto')
    expect(row('recap')).not.toContain('Saved.')
  })

  it('says to reload when the server doesn’t know the choice, and that it is back as it was', async () => {
    await page(() => refuse(422, 'unknown mode'))
    await pick('Intro', 'auto')
    expect(words(document.querySelector('[data-setting="skip-intro"]'))).toContain('The server didn’t accept this choice. This page may be older than the server: reload it and choose again. It’s back as it was.')
    expect(select('Intro').value).toBe('ask')
  })

  it('the next episode’s switch is back on when it couldn’t be turned off', async () => {
    await page(() => refuse(500, 'the disk is full'))
    await press(toggle('Play the next episode by itself'))
    expect(words(document.querySelector('[data-setting="autoplay"]'))).toContain('The disk is full. It’s back as it was.')
    expect(on(toggle('Play the next episode by itself'))).toBe(true)
  })
})

describe('Live TV', () => {
  const channel = { id: 'c1', number: '7.1', name: 'Harbor', sourceId: 's1', available: true, enabled: true }
  const source = { id: 's1', name: 'Attic', address: '192.0.2.20', enabled: true, lastError: '', device: { id: '10AB23CD', name: 'Attic', model: 'HDHomeRun FLEX 4K', firmware: '20260301', tuners: 4 } }
  let live: { access: string; sources: (typeof source)[]; channels: (typeof channel)[] }
  let listings: boolean
  beforeEach(() => {
    live = { access: 'everyone', sources: [source], channels: [channel, { ...channel, id: 'c2', number: '9.2', name: 'Kiln' }] }
    listings = true
    server.on('GET', '/api/settings/live-tv', () => ({ status: 200, body: live }))
    server.on('GET', '/api/settings/live-tv/guide', () => ({ status: 200, body: { ...recorded.liveTVGuide, enabled: true, channels: live.channels.map((c) => ({ id: c.id, number: c.number, name: c.name, match: 'name', listings })) } }))
  })

  it('a channel says in its own row that it is hidden, once the page has read it back', async () => {
    server.on('PUT', '/api/settings/live-tv/channels/{id}', ({ params, body }) => {
      live = { ...live, channels: live.channels.map((c) => (c.id === params.id ? { ...c, ...(body as object) } : c)) }
      return { status: 204 }
    })
    await draw(<ChannelsPage />)
    const show = toggle('Show 7.1 Harbor')
    await press(show)
    expect(words(show.closest('[role="row"]'))).toContain('Saved. It’s hidden now, and anyone watching it was stopped.')
    expect(on(toggle('Show 7.1 Harbor'))).toBe(false)
    expect(words(toggle('Show 9.2 Kiln').closest('[role="row"]'))).not.toContain('Saved.')
  })

  it('a channel that couldn’t be hidden says why in its row, and nowhere else', async () => {
    server.on('PUT', '/api/settings/live-tv/channels/{id}', () => refuse(500, 'the disk is full'))
    const page = await draw(<ChannelsPage />)
    await press(toggle('Show 7.1 Harbor'))
    expect(words(toggle('Show 7.1 Harbor').closest('[role="row"]'))).toContain('The disk is full. It’s back as it was.')
    expect(on(toggle('Show 7.1 Harbor'))).toBe(true)
    expect(page.words().match(/The disk is full/g)).toHaveLength(1)
  })

  it('a channel’s listings say they are off', async () => {
    server.on('PUT', '/api/settings/live-tv/guide/channels/{id}', ({ body }) => { listings = (body as { listings: boolean }).listings; return { status: 204 } })
    await draw(<ChannelsPage />)
    const turn = document.querySelector('[aria-label="Turn off listings for 7.1 Harbor"]')!
    await press(turn)
    expect(words(turn.closest('[role="row"]'))).toContain('Saved. Its listings are off; it still plays.')
    expect(turn.getAttribute('aria-label')).toBe('Turn on listings for 7.1 Harbor')
  })

  it('a tuner’s switch stays off while the page reads it back', async () => {
    const reply = held()
    server.on('PUT', '/api/settings/live-tv/sources/{id}', ({ body }) => { live = { ...live, sources: [{ ...source, ...(body as object) }] }; return { status: 200, body: live.sources[0] } })
    await draw(<TunerPage id="s1" />)
    server.on('GET', '/api/settings/live-tv', async () => { await reply.wait; return { status: 200, body: live } })
    await press(toggle('Use this tuner'))
    expect(on(toggle('Use this tuner'))).toBe(false)
    expect(rowOf(toggle('Use this tuner'), 'Use this tuner')).toContain('Saving…')
    await reply.go()
    expect(rowOf(toggle('Use this tuner'), 'Use this tuner')).toContain('Saved. Its channels are off, and anyone watching on it was stopped.')
    expect(on(toggle('Use this tuner'))).toBe(false)
  })
})

describe('Notifications', () => {
  // A browser keeps this page's switch only at an address it calls secure.
  beforeEach(() => vi.stubGlobal('isSecureContext', true))
  it('the New episodes switch says what it did in this browser', async () => {
    const page = await draw(<NotificationsSettings />)
    await press(toggle('New episodes'))
    expect(page.words()).toContain('Saved. New episodes are off on this browser. Your other devices each have their own switch.')
    expect(on(toggle('New episodes'))).toBe(false)
    await press(toggle('New episodes'))
    expect(page.words()).toContain('Saved. New episodes are on, on this browser.')
  })

  it('says so when the browser keeps nothing for the site', async () => {
    const page = await draw(<NotificationsSettings />)
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => { throw new Error('blocked') } })
    await press(toggle('New episodes'))
    expect(page.words()).toContain('This browser keeps nothing for this site, so the choice can’t be saved. It’s back as it was.')
    expect(on(toggle('New episodes'))).toBe(true)
  })
})

describe('Audio & subtitles, for the household', () => {
  const FIX = 'Fix subtitle timing'
  const row = () => words(document.querySelector('[data-setting="fix-subtitle-timing"]'))
  const OFF = 'Off. Subtitles show with the timing they came with. You can still move one by hand in the player.'
  const ON = 'When a subtitle runs early, late or too fast for a video, the server shows it in step. Your subtitle files aren’t changed.'
  /** Audio & subtitles on a server that has the setting at `fixTiming`, or doesn't know it. */
  const stand = (fixTiming: boolean | undefined, { put = () => undefined, household = true, available = true }: { put?: () => unknown; household?: boolean; available?: boolean } = {}) => {
    const settings = {
      ...recorded.settings,
      householdLanguages: household ? { audio: ['en'], subtitles: ['en'] } : undefined,
      subtitles: { available, username: '', languages: ['en'], downloads: 'admins', fixTiming },
    }
    server.on('GET', '/api/me/preferences', () => ({ status: 200, body: { audio: { languages: [] }, subtitles: { languages: [], mode: 'forced', automaticDownload: false }, skip: {}, autoplayNext: true } }))
    server.on('GET', '/api/settings', () => ({ status: 200, body: settings }))
    server.on('PUT', '/api/settings', async ({ body }) => {
      const no = await put()
      if (no) return no as never
      Object.assign(settings.subtitles, (body as { subtitles: object }).subtitles)
      return { status: 200, body: settings }
    })
  }
  const page = (auth = person(true)) => draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles', auth })

  it('turning it on says Saving…, then when subtitles are checked, and sends only that', async () => {
    const reply = held()
    stand(false, { put: () => reply.wait })
    const d = await page()
    expect(row()).toBe(`${FIX}${OFF}`)
    expect(on(toggle(FIX))).toBe(false)
    // Under the household's languages, in the same box.
    expect(d.words()).toMatch(/For the householdLanguages for the household.*Fix subtitle timing/)
    await press(toggle(FIX))
    expect(row()).toBe(`${FIX}Saving…`)
    expect(on(toggle(FIX))).toBe(true)
    expect(toggle(FIX).disabled).toBe(true)
    await reply.go()
    expect(row()).toBe(`${FIX}Saved. Each subtitle is checked the next time its video is played.`)
    expect(on(toggle(FIX))).toBe(true)
    expect(server.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ subtitles: { fixTiming: true } }])
  })

  it('says what it does while it is on, and that subtitles are as they came once turned off', async () => {
    stand(true)
    await page()
    expect(row()).toBe(`${FIX}${ON}`)
    await press(toggle(FIX))
    expect(row()).toBe(`${FIX}Saved. Subtitles show with the timing they came with.`)
    expect(on(toggle(FIX))).toBe(false)
    expect(server.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ subtitles: { fixTiming: false } }])
  })

  it('that couldn’t be saved says why, and that it is still as it was', async () => {
    const unreachable = () => { throw new TypeError('Failed to fetch') }
    stand(false, { put: unreachable })
    await page()
    await press(toggle(FIX))
    expect(row()).toBe(`${FIX}Not saved. The server didn’t answer. It’s still off.`)
    expect(on(toggle(FIX))).toBe(false)
    stand(true, { put: unreachable })
    await page()
    await press(toggle(FIX))
    expect(row()).toBe(`${FIX}Not saved. The server didn’t answer. It’s still on.`)
    expect(on(toggle(FIX))).toBe(true)
    stand(false, { put: () => refuse(500, 'the database is busy') })
    await page()
    await press(toggle(FIX))
    expect(row()).toBe(`${FIX}Not saved. The database is busy. It’s still off.`)
  })

  it('is there on a server that keeps no household languages, and in a build with no OpenSubtitles key', async () => {
    stand(false, { household: false, available: false })
    const d = await page()
    expect(row()).toBe(`${FIX}${OFF}`)
    expect(d.words()).toContain('For the household')
    expect(d.words()).not.toContain('Languages for the household')
  })

  it('isn’t there on an older server, for a member, or for an admin away from home', async () => {
    stand(undefined)
    const older = await page()
    expect(older.words()).toContain('Languages for the household')
    expect(row()).toBe('')
    stand(undefined, { household: false })
    expect((await page()).words()).not.toContain('For the household')
    stand(true)
    const { qc } = await page()
    expect(row()).toContain(FIX)
    // Not even with the settings still at hand from when they were let in.
    for (const auth of [person(false), person(true, { adminAllowed: false, adminLimit: 'network' })]) {
      const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles', auth, qc })
      expect(d.words()).not.toContain(FIX)
      expect(d.words()).not.toContain('For the household')
    }
  })

  it('is found by Search settings only where its row is', async () => {
    const found = async (auth = person(true)) => {
      const d = await draw(<SettingsLayout />, { path: '/settings/subtitles', auth })
      await type(document.querySelector<HTMLInputElement>('input[type="search"]')!, 'out of sync')
      return d.words().includes(FIX)
    }
    stand(false)
    expect(await found()).toBe(true)
    expect(await found(person(false))).toBe(false)
    stand(undefined)
    expect(await found()).toBe(false)
  })
})

describe('Security', () => {
  const NAME = 'Let admins change server settings from anywhere, over HTTPS'
  const page = async (enabled: boolean, answer?: () => ReturnType<typeof json>) => {
    const settings = { ...recorded.settings, remoteAdmin: { enabled, fromConfig: false } }
    server.on('GET', '/api/settings', () => ({ status: 200, body: settings }))
    server.on('PUT', '/api/settings', ({ body }) => {
      if (answer) return answer()
      settings.remoteAdmin = { ...settings.remoteAdmin, enabled: (body as { remoteAdmin: boolean }).remoteAdmin }
      return { status: 200, body: settings }
    })
    return draw(<SecurityHub />)
  }

  it('turned on and then off, the row stops saying what on did', async () => {
    const d = await page(false)
    await press(toggle(NAME))
    expect(d.words()).toContain('Saved. Admins can now change server settings away from home, over HTTPS.')
    await press(toggle(NAME))
    await answerDialog(/^Turn off/)
    expect(on(toggle(NAME))).toBe(false)
    expect(d.words()).toContain('Off: server settings open only on your home network or tailnet.Saved.')
    expect(d.words()).not.toContain('Admins can now change')
  })

  it('says a refusal in the page’s own words', async () => {
    const d = await page(false, () => json(409, { title: 'No', status: 409, detail: 'locked' }))
    await press(toggle(NAME))
    expect(d.words()).toContain('It’s set by network.remote_admin in config.yaml. Change it there and restart the server. It’s back as it was.')
    expect(on(toggle(NAME))).toBe(false)
  })

  it('says nothing when the password step is canceled', async () => {
    const d = await page(false, () => json(403, { title: 'Confirm', status: 403, type: CONFIRM_PASSWORD_TYPE, detail: 'enter your password' }))
    const away = registerPasswordPrompt(() => Promise.reject(new ConfirmationCancelled()))
    await press(toggle(NAME))
    away()
    expect(server.to('PUT', '/api/settings')).toHaveLength(1)
    expect(on(toggle(NAME))).toBe(false)
    expect(d.words()).not.toMatch(/Saving…|Saved\.|back as it was/)
  })
})

describe('the server’s AI features', () => {
  let ai: ReturnType<typeof serverAI>
  beforeEach(() => {
    ai = serverAI('on')
    server.on('GET', '/api/settings/ai', () => ({ status: 200, body: ai }))
  })

  it('the monthly limit and each person’s share report in their own rows', async () => {
    server.on('PUT', '/api/settings/ai', ({ body }) => {
      ai = { ...ai, limit: { ...ai.limit, ...(body as { limit: object }).limit } }
      return { status: 200, body: ai }
    })
    await draw(<ServerAiHub />)
    await pick('Each person’s share', '50')
    expect(server.to('PUT', '/api/settings/ai').at(-1)?.body).toEqual({ limit: { monthlyTokens: 5_000_000, sharePercent: 50 } })
    const share = () => rowOf(select('Each person’s share'), 'Each person’s share')
    const limit = () => rowOf(select('Monthly limit'), 'Monthly limit')
    expect(share()).toContain('Saved. Each person can use up to 50% of it.')
    expect(limit()).not.toContain('Saved.')
    await pick('Monthly limit', '0')
    expect(limit()).toContain('Saved. The server’s key has no monthly limit now.')
  })

  it('a person’s access stays as chosen while the page reads it back', async () => {
    const reply = held()
    await draw(<ServerAiHub />)
    server.on('PUT', '/api/users/{id}/ai', ({ params, body }) => {
      const people = ai.people.map((p) => (p.id === Number(params.id) ? { ...p, ...(body as object) } : p))
      ai = { ...ai, people }
      return { status: 200, body: people.find((p) => p.id === Number(params.id)) }
    })
    server.on('GET', '/api/settings/ai', async () => { await reply.wait; return { status: 200, body: ai } })
    await pick('AI features for Sam', 'none')
    expect(select('AI features for Sam').value).toBe('none')
    expect(rowOf(select('AI features for Sam'), 'Sam')).toContain('Saving…')
    await reply.go()
    expect(rowOf(select('AI features for Sam'), 'Sam')).toContain('Saved. Sam: No AI features.')
    expect(select('AI features for Sam').value).toBe('none')
  })
})

describe('one person', () => {
  const limits: UserLimits = { allFolders: true, ratingBand: 'olderKids', hideUnrated: false, liveTv: true, version: 4, titles: [] }
  let sam: { id: number; name: string; isAdmin: boolean; recordHistory: boolean; seerrUserId?: number }
  beforeEach(() => {
    sam = { id: 2, name: 'Sam', isAdmin: false, recordHistory: true }
    server.on('GET', '/api/users', () => ({ status: 200, body: { items: [recorded.users.items[0], sam] } }))
    server.on('GET', '/api/integrations', () => ({ status: 200, body: { items: [{ id: 9, kind: 'seerr', name: 'Seerr', url: 'http://192.0.2.30' }], serverAddresses: [] } }))
    server.on('GET', '/api/integrations/seerr/users', () => ({ status: 200, body: { items: [{ id: 41, name: 'Pine', names: ['Pine'], canRequest: true }] } }))
    server.on('GET', '/api/users/{id}/limits', () => ({ status: 200, body: { userId: 2, folders: [], library: { movies: 8, shows: 2 }, visible: { movies: 6, shows: 2 }, undecidedFolders: 0, limits } }))
  })

  it('their history’s switch shows what was saved', async () => {
    server.on('PATCH', '/api/users/{id}', ({ body }) => { sam = { ...sam, ...(body as object) }; return { status: 200, body: sam } })
    const d = await draw(<PersonPage id={2} />)
    const name = 'Record Sam’s watch history'
    await press(toggle(name))
    expect(d.words()).toContain('Saved. Sam’s plays aren’t kept from now on.')
    expect(on(toggle(name))).toBe(false)
  })

  it('a Seerr user that couldn’t be saved says why in its row', async () => {
    const d = await draw(<PersonPage id={2} />)
    server.on('PATCH', '/api/users/{id}', () => refuse(422, 'Seerr has no user 41'))
    await pick('Seerr user', '41')
    expect(rowOf(select('Seerr user'), 'Seerr user')).toContain('Seerr has no user “Pine” any more. The choice wasn’t saved. Pick another Seerr user, or None and Sam can’t request. It’s back as it was.')
    expect(select('Seerr user').value).toBe('0')
    expect(d.words().match(/It’s back as it was/g)).toHaveLength(1)
  })

  describe('Live TV, when another admin saved their limits first', () => {
    const live = 'Sam can watch Live TV'
    /** A server that has `theirs` by now, and keeps a save only when it was made on what it has. */
    const elsewhere = (theirs: UserLimits | undefined) => {
      let kept: UserLimits | undefined = limits
      const versions: (number | undefined)[] = []
      server.on('GET', '/api/users/{id}/limits', () => ({ status: 200, body: { userId: 2, folders: [], library: { movies: 8, shows: 2 }, visible: { movies: 6, shows: 2 }, undecidedFolders: 0, limits: kept } }))
      server.on('PUT', '/api/users/{id}/limits', ({ body }) => {
        const sent = body as UserLimits
        versions.push(sent.version)
        if (sent.version !== kept?.version) return refuse(409, 'someone else changed these limits')
        kept = { ...sent, version: (kept?.version ?? 0) + 1 }
        return { status: 200, body: { userId: 2, folders: [], library: { movies: 8, shows: 2 }, visible: { movies: 6, shows: 2 }, undecidedFolders: 0, limits: kept } }
      })
      return { versions, change: () => { kept = theirs }, kept: () => kept }
    }

    it('says so, shows theirs, and saves on them at the next press', async () => {
      const s = elsewhere({ ...limits, version: 5, ratingBand: 'littleKids' })
      const d = await draw(<PersonPage id={2} />)
      s.change()
      await press(toggle(live))
      expect(rowOf(toggle(live), 'Live TV')).toContain('Another admin changed Sam’s limits a moment ago, so yours wasn’t saved. This page shows theirs now.')
      expect(d.words()).not.toContain('back as it was')
      expect(on(toggle(live))).toBe(true)
      await press(toggle(live))
      expect(s.versions).toEqual([4, 5])
      expect(s.kept()).toMatchObject({ liveTv: false, ratingBand: 'littleKids' })
      expect(rowOf(toggle(live), 'Live TV')).toContain('Saved. Sam can’t watch Live TV now.')
      expect(on(toggle(live))).toBe(false)
    })

    it('shows their choice where they changed the same switch', async () => {
      const s = elsewhere({ ...limits, version: 5, liveTv: false })
      await draw(<PersonPage id={2} />)
      s.change()
      await press(toggle(live))
      expect(on(toggle(live))).toBe(false)
      expect(rowOf(toggle(live), 'Live TV')).toContain('This page shows theirs now.')
    })

    it('says in a banner that they removed the limits, since the row goes with them', async () => {
      const s = elsewhere(undefined)
      const d = await draw(<PersonPage id={2} />)
      s.change()
      await press(toggle(live))
      expect(d.words()).toContain('Another admin removed Sam’s limits a moment ago')
      expect(d.words()).toContain('Your change wasn’t saved. Sam can watch everything on this server now.')
      expect(document.querySelector(`[aria-label="${live}"]`)).toBeNull()
    })

    it('says so for the whole section when theirs can’t be read, with a way to try again', async () => {
      const s = elsewhere({ ...limits, version: 5 })
      const d = await draw(<PersonPage id={2} />)
      s.change()
      server.on('GET', '/api/users/{id}/limits', () => refuse(500, 'the database is busy'))
      await press(toggle(live))
      expect(d.words()).toContain('Couldn’t read what Sam can watch')
      expect(d.words()).toContain('Nothing has changed for Sam.')
      expect(d.button('Try again')).toBeDefined()
    })
  })
})

describe('Watch history', () => {
  it('how long plays are kept says Saving… in place of the row’s words', async () => {
    const reply = held()
    const settings = { ...recorded.settings, activity: { groupPlays: true, household: false, minPlaySeconds: 60, retentionDays: 0, trimStats: false } }
    server.on('GET', '/api/settings', () => ({ status: 200, body: settings }))
    server.on('PUT', '/api/settings', async ({ body }) => { await reply.wait; Object.assign(settings, body); return { status: 200, body: settings } })
    await draw(<HistorySettings />)
    const name = [...document.querySelectorAll('[role="switch"]')].map((s) => s.getAttribute('aria-label')!).find((l) => /resumed/i.test(l))!
    const before = rowOf(toggle(name), name)
    await press(toggle(name))
    expect(on(toggle(name))).toBe(false)
    expect(rowOf(toggle(name), name)).toBe(`${name}Saving…`)
    await reply.go()
    expect(rowOf(toggle(name), name)).toContain('Saved.')
    expect(on(toggle(name))).toBe(false)
    expect(before).not.toContain('Sav')
  })

  describe('two rows changed together', () => {
    const everyone = 'Let everyone see what’s playing'
    const together = async (answers: ((kept: object) => ReturnType<typeof refuse> | undefined)[]) => {
      let activity = { groupPlays: true, household: false, minPlaySeconds: 60, retentionDays: 0, trimStats: false }
      const sent: object[] = []
      const replies = answers.map(() => held())
      server.on('GET', '/api/settings', () => ({ status: 200, body: { ...recorded.settings, activity } }))
      server.on('PUT', '/api/settings', async ({ body }) => {
        const n = sent.push((body as { activity: object }).activity) - 1
        await replies[n].wait
        const no = answers[n](activity)
        if (no) return no
        activity = { ...activity, ...sent[n] }
        return { status: 200, body: { ...recorded.settings, activity } }
      })
      await draw(<HistorySettings />)
      await pick('Keep plays longer than', '0')
      await press(toggle(everyone))
      return { sent, replies, kept: () => activity }
    }

    it('are saved one after the other, and the second carries what the first changed', async () => {
      const { sent, replies, kept } = await together([() => undefined, () => undefined])
      // Both rows say Saving… at once, though the second waits its turn.
      expect(sent).toHaveLength(1)
      expect(rowOf(select('Keep plays longer than'), 'Keep plays')).toContain('Saving…')
      expect(rowOf(toggle(everyone), everyone)).toContain('Saving…')
      await replies[0].go()
      expect(sent).toHaveLength(2)
      expect(sent[1]).toMatchObject({ minPlaySeconds: 0, household: true })
      await replies[1].go()
      expect(kept()).toMatchObject({ minPlaySeconds: 0, household: true })
      expect(select('Keep plays longer than').value).toBe('0')
      expect(on(toggle(everyone))).toBe(true)
      expect(rowOf(toggle(everyone), everyone)).toContain('Saved.')
    })

    it('leave the second to save by itself when the first is refused', async () => {
      const { sent, replies, kept } = await together([() => refuse(500, 'the database is busy'), () => undefined])
      await replies[0].go()
      expect(sent[1]).toMatchObject({ minPlaySeconds: 60, household: true })
      await replies[1].go()
      expect(kept()).toMatchObject({ minPlaySeconds: 60, household: true })
      expect(rowOf(select('Keep plays longer than'), 'Keep plays')).toContain('The database is busy. It’s back as it was.')
      expect(rowOf(toggle(everyone), everyone)).toContain('Saved.')
    })
  })
})

describe('Requests', () => {
  it('who needs approval says it is saved, with the way to the Inbox', async () => {
    let approval = 'admins'
    server.on('GET', '/api/integrations', () => ({ status: 200, body: { items: [{ id: 3, kind: 'radarr', name: 'Radarr', url: 'http://192.0.2.31', apiKeyHint: '…9f2c', pathMap: [], targets: [], status: { ok: true, version: '5.14.0', checkedAt: '2026-12-29T09:00:00Z', webhook: { outside: 0 } } }], serverAddresses: [] } }))
    server.on('GET', '/api/requests/settings', () => ({ status: 200, body: { approval } }))
    server.on('PATCH', '/api/requests/settings', ({ body }) => { approval = (body as { approval: string }).approval; return { status: 200, body: { approval } } })
    await draw(<IntegrationsHub />)
    const no = document.querySelector<HTMLInputElement>('input[name="request-approval"][value="everyone"]')!
    await press(no)
    const said = [...document.querySelectorAll('[role="status"]')].find((x) => words(x).startsWith('Saved.'))
    expect(words(said)).toBe('Saved. Requests already waiting in the Inbox still wait there.')
    expect(said?.querySelector('a')?.getAttribute('href')).toBe('/settings/inbox')
    expect(document.querySelector<HTMLInputElement>('input[name="request-approval"][value="everyone"]')!.checked).toBe(true)
  })
})
