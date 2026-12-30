// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://localhost/settings/subtitles"}
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { draw, fakeServer, person, press } from '../../../testing/press'
import { AudioSubtitlesSettings } from '../AudioSubtitles'
import { HouseholdLanguageList } from './HouseholdLanguages'

// The household's languages: the list setup's step three and the task
// share, the task at Settings › Audio & subtitles › Languages for the
// household, and how Audio & subtitles shows them.

/** The list on its own, holding what it is changed to. */
function List({ start }: { start: string[] }) {
  const [languages, setLanguages] = useState(start)
  return <HouseholdLanguageList languages={languages} onChange={setLanguages} />
}

const focused = () => document.activeElement?.getAttribute('aria-label') ?? document.activeElement?.tagName

describe('the list keeps focus on a control that works', () => {
  it('Remove goes on to the next row’s Remove, the one before at the end, and the menu once none is left', async () => {
    const d = await draw(<List start={['en', 'es', 'fr']} />)
    await press(d.button('Remove Spanish'))
    expect(focused()).toBe('Remove French')
    await press(d.button('Remove French'))
    expect(focused()).toBe('Remove English')
    await press(d.button('Remove English'))
    expect(document.activeElement?.tagName).toBe('SELECT')
  })

  it('moving a language to the top or the foot leaves focus on its other arrow', async () => {
    const d = await draw(<List start={['en', 'es', 'fr', 'de']} />)
    await press(d.button('Move Spanish up'))
    expect(focused()).toBe('Move Spanish down')
    await press(d.button('Move English down'))
    expect(focused()).toBe('Move English down')
    await press(d.button('Move English down'))
    expect(focused()).toBe('Move English up')
  })

  it('this browser’s language in one press leaves focus on the row it made', async () => {
    const d = await draw(<List start={[]} />)
    await press(d.button(/^Use English/))
    expect(focused()).toBe('Remove English')
  })

  it('keeps every name that shows on hover inside the row’s right edge', async () => {
    await draw(<List start={['en', 'es']} />)
    const tips = [...document.querySelectorAll('li .tip')].map((t) => t.className)
    expect(tips).toHaveLength(6)
    expect(tips.every((c) => c.includes('tip-below-end'))).toBe(true)
  })
})

type Household = { audio: string[]; subtitles: string[]; people?: number; following?: number }

function stand({ household = { audio: ['en', 'es'], subtitles: ['en', 'es'] } as Household | null, prefsFromHousehold = true, searched = ['en', 'es'] } = {}) {
  const s = fakeServer()
  const settings = {
    tmdbConfigured: true, hwaccel: 'auto', backupKeep: 7,
    subtitles: { available: true, username: 'river', account: { level: 'Free', allowed: 20, remaining: 20 }, languages: searched, downloads: 'everyone' },
    ...(household ? { householdLanguages: household } : {}),
  }
  s.on('GET', '/api/settings', () => ({ status: 200, body: settings }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const h = (body as { householdLanguages: Household }).householdLanguages
    Object.assign(settings, { householdLanguages: { ...settings.householdLanguages, ...h } })
    settings.subtitles.languages = searched
    return { status: 200, body: settings }
  })
  s.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: 'v3.6.0', apiLevel: 52 } }))
  const prefs = {
    audio: { languages: ['en', 'es'], ...(prefsFromHousehold ? { languagesFromHousehold: true } : {}) },
    subtitles: { languages: ['en', 'es'], mode: 'forced', automaticDownload: false, ...(prefsFromHousehold ? { languagesFromHousehold: true } : {}) },
  }
  s.on('GET', '/api/me/preferences', () => ({ status: 200, body: prefs }))
  s.on('PUT', '/api/me/preferences', ({ body }) => {
    // A list saved empty is the household's again, as the server gives it.
    const b = body as { audio?: { languages?: string[] } }
    if (b.audio?.languages?.length === 0) prefs.audio = { languages: household?.audio ?? [], languagesFromHousehold: true }
    else if (b.audio?.languages) prefs.audio = { languages: b.audio.languages }
    return { status: 200, body: prefs }
  })
  return s
}

const TASK = '/settings/subtitles/household-languages'

/** A list's control by its name, the audio list's where both lists have one. */
const named = (name: string) => document.querySelector<HTMLButtonElement>(`[aria-label="${name}"]`)!

describe('Languages for the household', () => {
  it('counts who plays with the list where the server does, and says so in the banner once saved', async () => {
    const s = stand({ household: { audio: ['en', 'es'], subtitles: ['en', 'es'], people: 4, following: 2 } })
    const d = await draw(<AudioSubtitlesSettings />, { path: TASK })
    expect(document.querySelector('form form')).toBeNull()
    expect(d.words()).toContain('2 of 4 people haven’t chosen their own, and will play with these.')
    await press(d.button('Remove Spanish'))
    await press(d.button('Save languages'))
    expect(s.to('PUT', '/api/settings').map((r) => r.body)).toEqual([{ householdLanguages: { audio: ['en'], subtitles: ['en'] } }])
    expect(d.path()).toBe('/settings/subtitles')
    expect(d.words()).toContain('The 2 people who haven’t chosen their own now play with them.')
  })

  it('words it without counts on a server that doesn’t count, and compares searches as the server names them', async () => {
    stand({ household: { audio: ['en'], subtitles: ['en'] }, searched: ['pt-br', 'zh'] })
    const d = await draw(<AudioSubtitlesSettings />, { path: TASK })
    expect(d.words()).not.toContain('of 4 people')
    await press(d.button('Remove English'))
    const menu = document.querySelector<HTMLSelectElement>('select')!
    for (const tag of ['pt-BR', 'zh-Hant']) {
      menu.value = tag
      menu.dispatchEvent(new Event('change', { bubbles: true }))
      await press(d.button('Add'))
    }
    await press(d.button('Save languages'))
    expect(d.words()).toContain('Anyone who hasn’t chosen their own now plays with them, and subtitle searches look for the same languages.')
  })

  it('goes back where it was opened from: Exit, Cancel, and the banner’s link once saved', async () => {
    for (const [from, exit, link] of [['features', '/settings/features', 'Back to Setup & features'], ['setup', '/setup?step=transcode', 'Continue to Video conversion'], ['constructor', '/settings/subtitles', null]] as const) {
      stand()
      const left = await draw(<AudioSubtitlesSettings />, { path: `${TASK}?from=${from}` })
      expect(left.button(/^Exit/).getAttribute('href'), from).toBe(exit)
      await press(left.button('Cancel'))
      expect(left.router.state.location.href, from).toBe(exit)
      const d = await draw(<AudioSubtitlesSettings />, { path: `${TASK}?from=${from}` })
      await press(d.button('Remove Spanish'))
      await press(d.button('Save languages'))
      expect(d.path()).toBe('/settings/subtitles')
      if (link) expect(d.button(link).getAttribute('href')).toBe(exit)
      else expect(d.words()).not.toContain('Setup & features')
    }
  })

  it('tells a member it is an admin’s, and an admin away from home that it waits', async () => {
    stand()
    const member = await draw(<AudioSubtitlesSettings />, { path: TASK, auth: person(false) })
    expect(member.words()).toContain('Only admins can change the server’s settings.')
    const away = await draw(<AudioSubtitlesSettings />, { path: TASK, auth: person(true, { adminAllowed: false, adminLimit: 'network' }) })
    expect(away.maybeButton('Save languages')).toBeUndefined()
    expect(away.button('Back to Audio & subtitles')).toBeDefined()
  })
})

describe('Audio & subtitles', () => {
  it('shows someone with none of their own the household’s, under Yours, with Choose my own', async () => {
    stand()
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    expect(d.words()).toContain('YoursYour languagesThe household’s: English, then Spanish.Choose my own')
    expect(document.querySelector('[data-setting="audio-languages"]')).not.toBeNull()
    expect(d.maybeButton('Add an audio language')).toBeUndefined()
    await press(d.button('Choose my own'))
    expect(d.words()).toContain('Audio languages')
    expect(d.words()).not.toContain('The household’s: English, then Spanish.')
  })

  it('saving anything else sends only that, so the household’s never become their own', async () => {
    const s = stand()
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    await press(document.querySelector('input[name="subtitle-start"][value="on"]')!)
    await press(d.button('Save'))
    expect(s.to('PUT', '/api/me/preferences').map((r) => r.body)).toEqual([{ subtitles: { mode: 'on', foreignAudio: false } }])
  })

  it('starts Choose my own from the household’s, and Keep the household’s goes back without saving', async () => {
    const s = stand()
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    await press(d.button('Choose my own'))
    expect(d.words()).toContain('These start as the household’s. Change them to make them your own.')
    await press(d.button('Keep the household’s'))
    expect(d.words()).toContain('The household’s: English, then Spanish.')
    expect(s.to('PUT', '/api/me/preferences')).toEqual([])
    await press(d.button('Choose my own'))
    await press(named('Remove Spanish'))
    // Once changed, they are being made the person's own, and Discard is the way back.
    expect(d.maybeButton('Keep the household’s')).toBeUndefined()
    // Emptied and saved, they are the household's again, and drawn so.
    await press(named('Remove English'))
    await press(d.button('Save'))
    expect(s.to('PUT', '/api/me/preferences').map((r) => r.body)).toEqual([{ audio: { languages: [] } }])
    expect(d.button('Choose my own')).toBeDefined()
  })

  it('says an emptied list of one’s own plays with the household’s, and shows it so once saved', async () => {
    const s = stand({ prefsFromHousehold: false })
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    await press(named('Remove English'))
    await press(named('Remove Spanish'))
    expect(d.words()).toContain('None of your own, so the household’s are used, or each file’s own audio where it has none.')
    await press(d.button('Save'))
    expect(s.to('PUT', '/api/me/preferences').map((r) => r.body)).toEqual([{ audio: { languages: [] } }])
    expect(d.words()).toContain('Audio: the household’s, English, then Spanish. Subtitles: your own, English, then Spanish.')
    expect(d.button('Choose my own')).toBeDefined()
  })

  it('shows someone with their own languages their lists, as before', async () => {
    stand({ prefsFromHousehold: false })
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    expect(d.words()).not.toContain('Your languages')
    expect(d.words()).toContain('Audio languages')
  })

  it('gives an admin the household’s row For the household, and says OpenSubtitles fetches in its languages', async () => {
    stand()
    const d = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles' })
    expect(d.words()).toContain('For the householdLanguages for the householdEnglish, then Spanish. For people added from now on, and anyone who hasn’t chosen their own.Change')
    expect(d.words()).toContain('Fetches subtitles a title doesn’t have, in the household’s languages.')
    const member = await draw(<AudioSubtitlesSettings />, { path: '/settings/subtitles', auth: person(false) })
    expect(member.words()).not.toContain('For the household')
  })
})
