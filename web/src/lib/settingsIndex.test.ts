import { describe, expect, it } from 'vitest'
import { SETTINGS_ENTRIES, settingsSearchGroups } from './settingsIndex'
import { SETTINGS_TABS, type SettingsCondition, type SettingsTab } from './settingsRoutes'
import { searchGroups } from './settingsSearch'
import { CARDS } from './features'

// Search settings must never offer what the menu doesn't have, and never
// point at a row that isn't on its page.

const everything = () => true
/** An admin's settings are read only by an admin, so what they say never holds for a member. */
const member = (c: SettingsCondition) => c !== 'admin' && c !== 'fixTiming'

describe('settingsSearchGroups', () => {
  it('has every tab, in the sidebar’s order, when every condition holds', () => {
    expect(settingsSearchGroups(everything).map((g) => g.id)).toEqual(SETTINGS_TABS.map((t) => t.tab))
  })

  it('gives a member no Server tab and no admin’s setting', () => {
    const groups = settingsSearchGroups(member)
    expect(groups.map((g) => g.id)).toEqual(['playback', 'subtitles', 'notifications', 'ai', 'account', 'requests', 'plex-sending', 'about'])
    expect(groups.flatMap((g) => g.items.map((i) => i.id))).not.toContain('opensubtitles')
    expect(groups.flatMap((g) => g.items.map((i) => i.id))).not.toContain('fix-subtitle-timing')
  })

  it('leaves out what an older server or this person doesn’t have', () => {
    const without = (c: SettingsCondition) => (x: SettingsCondition) => x !== c
    expect(settingsSearchGroups(without('follows')).map((g) => g.id)).not.toContain('notifications')
    expect(settingsSearchGroups(without('requests')).map((g) => g.id)).not.toContain('requests')
    expect(settingsSearchGroups(without('sending')).map((g) => g.id)).not.toContain('plex-sending')
    // AI features off for the server: no You › AI, and Server › AI offers only turning them on.
    expect(settingsSearchGroups(without('ai')).map((g) => g.id)).not.toContain('ai')
    expect(settingsSearchGroups(without('ai')).find((g) => g.id === 'server-ai')?.items.map((i) => i.id)).toEqual(['server-ai-on'])
    const ids = (holds: (c: SettingsCondition) => boolean) => settingsSearchGroups(holds).flatMap((g) => g.items.map((i) => i.id))
    expect(ids(without('sound'))).not.toContain('subtitle-size')
    expect(ids(without('reminders'))).not.toContain('reminders')
    expect(ids(without('passkeys'))).not.toContain('passkeys')
    // Network sign-ins are only on a server that runs as a Windows service.
    expect(ids(without('service'))).not.toContain('network-sign-ins')
    expect(ids(everything)).toContain('network-sign-ins')
    expect(ids(without('fixTiming'))).not.toContain('fix-subtitle-timing')
    expect(ids(everything)).toContain('fix-subtitle-timing')
    expect(ids(without('push'))).not.toContain('new-episodes-closed')
    expect(ids(everything)).toContain('new-episodes-closed')
  })

  it('names each setting once on its tab', () => {
    for (const t of SETTINGS_TABS) {
      const ids = SETTINGS_ENTRIES.filter((e) => e.tab === t.tab).map((e) => e.id)
      expect(new Set(ids).size, t.tab).toBe(ids.length)
    }
  })

  it('finds every subtitle setting for “sub”, and only those', () => {
    const r = searchGroups(settingsSearchGroups(everything), 'sub')
    expect(r.groups.map((g) => [g.id, g.items.map((i) => i.name.text)])).toEqual([
      ['subtitles', ['Subtitle languages', 'Start subtitles', 'Automatic download', 'Subtitle size', 'OpenSubtitles account', 'Fallback languages', 'Fix subtitle timing', 'Who can download']],
    ])
    expect(r.count).toBe(9)
  })

  it('finds the three tasks Setup & features opens by their names, on their tabs', () => {
    const found = (typed: string) => searchGroups(settingsSearchGroups(everything), typed).groups.flatMap((g) => g.items.map((i) => `${g.id}#${i.id}`))
    expect(found('Turn on review scores')).toContain('ratings#ratings-fetch')
    expect(found('Where addresses are')).toContain('history#places')
    expect(found('Turn on Where addresses are')).toContain('history#places')
    expect(found('Away from home')).toContain('security#away-from-home')
    expect(found('outside address')).toContain('security#away-from-home')
  })
})

// Each tab's page files. A tab with settings in the index has at least one.
const PAGES: Record<SettingsTab, string[]> = {
  playback: ['Playback.tsx'],
  subtitles: ['AudioSubtitles.tsx', 'you/SubtitleService.tsx'],
  notifications: ['Notifications.tsx'],
  account: ['Account.tsx', 'you/Passkeys.tsx'],
  requests: ['MyRequests.tsx'],
  'plex-sending': ['MyPlex.tsx'],
  ai: ['ai/Main.tsx'],
  'server-ai': ['serverAi/Hub.tsx'],
  about: ['About.tsx'],
  features: ['features/Hub.tsx', 'features/Parts.tsx'],
  general: ['general/Hub.tsx'],
  inbox: ['Inbox.tsx'],
  libraries: ['libraries/Hub.tsx', 'libraries/ShareSignIn.tsx'],
  lists: ['Lists.tsx'],
  ratings: ['Ratings.tsx'],
  'live-tv': ['liveTV/Hub.tsx'],
  users: ['users/Hub.tsx'],
  integrations: ['integrations/Hub.tsx'],
  plex: ['plex/Hub.tsx', 'plex/Sending.tsx'],
  history: ['History.tsx', 'history/Places.tsx'],
  transcoding: ['transcoding/Hub.tsx', 'transcoding/Workers.tsx'],
  security: ['security/Hub.tsx'],
  backups: ['backups/Hub.tsx'],
}
const sources = import.meta.glob<string>('../pages/settings/**/*.tsx', { query: '?raw', import: 'default', eager: true })
const source = (file: string) => {
  const text = sources[`../pages/settings/${file}`]
  if (text === undefined) throw new Error(`no page ${file}`)
  return text
}

describe('Setup & features in the index', () => {
  it('names every card, by its entry’s id and name', () => {
    const cards = SETTINGS_ENTRIES.filter((e) => e.tab === 'features' && e.id !== 'setup-guide')
    expect(cards.map((e) => [e.id, e.name])).toEqual(CARDS.map((c) => [c.id, c.name]))
  })
})

describe('anchors', () => {
  it('are drawn by their tab’s page', () => {
    for (const e of SETTINGS_ENTRIES) {
      const text = PAGES[e.tab].map(source).join('\n')
      // Literally, or for a row drawn in a loop, as a template of its prefix (`skip-${kind}`).
      const prefix = e.id.slice(0, e.id.lastIndexOf('-') + 1)
      // Setup & features draws a card for each catalog entry, under its id.
      const card = e.tab === 'features' && CARDS.some((c) => c.id === e.id)
      const drawn = card || text.includes(`"${e.id}"`) || text.includes(`'${e.id}'`) || (prefix !== '' && text.includes(`\`${prefix}\${`))
      expect(drawn, `${e.tab} draws ${e.id}`).toBe(true)
    }
  })

  it('are only ever on Settings pages the index knows', () => {
    // A data-setting on a page with no entry would be a row Search settings can't find.
    const known = new Set(SETTINGS_ENTRIES.map((e) => e.id))
    for (const [file, text] of Object.entries(sources)) {
      for (const m of text.matchAll(/(?:data-)?setting="([a-z-]+)"/g)) expect(known.has(m[1]), `${file}: ${m[1]}`).toBe(true)
    }
  })
})
