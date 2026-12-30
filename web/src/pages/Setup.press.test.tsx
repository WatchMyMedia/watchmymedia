// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://localhost/setup"}
import { useRouterState } from '@tanstack/react-router'
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answerDialog, dialog, draw, fakeServer, person, press, settle, type, type Drawn } from '../testing/press'
import { validateSetupSearch } from '../lib/setupRules'
import { router as appRouter } from '../router'
import { Setup } from './Setup'

// First-run setup on a stand-in server: what each step saves, what Skip
// for now and Back leave alone, the leave check on every way off a step,
// and what the last screen says.

/** Setup at /setup, as the router hands it the step; anywhere else is somewhere setup was left for. */
function App() {
  const at = useRouterState({ select: (s) => s.location })
  if (at.pathname !== '/setup') return <p>Somewhere else: {at.pathname}</p>
  return <Setup step={validateSetupSearch(at.search as Record<string, unknown>).step} />
}

type Library = { id: number; type: 'movie' | 'tv'; name: string; path: string; folders: { path: string }[] }

const caps = { hwaccel: 'software', maxHeight: 2160, detected: '2026-12-01T10:00:00Z', encoders: [] }

function baseSettings() {
  return {
    tmdbConfigured: false, trailersYouTube: true, hwaccel: 'auto', hwDevice: -1, backupKeep: 7, capabilities: caps,
    subtitles: { available: true, username: '', languages: ['en'], downloads: 'everyone' },
    householdLanguages: { audio: [] as string[], subtitles: [] as string[] },
    away: { answer: '' as '' | 'home' | 'away', reachedFromOutside: false },
    outsideAddress: undefined as string | undefined,
    challenge: { enabled: false },
    // As a new server has it.
    remoteAdmin: { enabled: true, fromConfig: false },
  }
}

/** A hold on a reply: the route waits until `release`. */
function held() {
  let release!: () => void
  const until = new Promise<void>((r) => { release = r })
  return { until, release: async () => { await act(async () => { release(); await until }); await settle() } }
}

function stand({ libraries = [] as Library[], settings = {} as Partial<ReturnType<typeof baseSettings>> } = {}) {
  const s = fakeServer()
  const st = { libraries: [...libraries], sources: [] as unknown[], settings: { ...baseSettings(), ...settings } }
  const holds: { settings?: Promise<void> } = {}
  let refuse: { settings?: number; put?: number; login?: number } = {}
  s.on('GET', '/api/libraries', () => ({ status: 200, body: { items: st.libraries } }))
  s.on('GET', '/api/live-tv/capabilities', () => ({ status: 200, body: { setupComplete: st.sources.length > 0 } }))
  s.on('GET', '/api/settings/live-tv', () => ({ status: 200, body: { sources: st.sources, channels: [] } }))
  s.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: 'v3.6.0', apiLevel: 52, platform: 'linux' } }))
  s.on('GET', '/api/activity', () => ({ status: 200, body: { plays: [], transcoder: { sessions: 0, max: 4, encoder: 'libx264' } } }))
  s.on('GET', '/api/settings', async () => {
    await holds.settings
    if (refuse.settings) return { status: refuse.settings, body: { title: 'The server didn’t answer', status: refuse.settings, detail: 'The server didn’t answer.' } }
    return { status: 200, body: st.settings }
  })
  s.on('PUT', '/api/settings', ({ body }) => {
    const b = body as { tmdbApiKey?: string; householdLanguages?: { audio: string[]; subtitles: string[] }; awayAnswer?: 'home' | 'away'; subtitles?: { username: string; password: string } }
    if (b.subtitles && refuse.login) return { status: refuse.login, body: { title: 'Unprocessable Entity', status: refuse.login, detail: 'OpenSubtitles refused the login.' } }
    if (refuse.put) return { status: refuse.put, body: { title: 'Internal Server Error', status: refuse.put, detail: 'The database is busy.' } }
    if (b.tmdbApiKey) Object.assign(st.settings, { tmdbConfigured: true, tmdbKeyHint: '…3f9a' })
    if (b.householdLanguages) st.settings.householdLanguages = b.householdLanguages
    if (b.awayAnswer) st.settings.away = { ...st.settings.away, answer: b.awayAnswer }
    if (b.subtitles) st.settings.subtitles = { ...st.settings.subtitles, username: b.subtitles.username, account: { level: 'Free', allowed: 20, remaining: 20 } } as never
    return { status: 200, body: st.settings }
  })
  s.on('POST', '/api/libraries', ({ body }) => {
    const b = body as { type: 'movie' | 'tv'; name: string; path: string }
    const lib = { id: st.libraries.length + 1, ...b, folders: [{ path: b.path }] }
    st.libraries.push(lib)
    return { status: 201, body: lib }
  })
  s.on('POST', '/api/settings/live-tv/test', () => ({ status: 422, body: { title: 'Unprocessable Entity', status: 422, detail: 'Nothing answered at that address.' } }))
  s.on('POST', '/api/auth/me/features-seen', () => ({ status: 204 }))
  return {
    s, st, holds,
    refuse: (r: typeof refuse) => { refuse = r },
    puts: () => s.to('PUT', '/api/settings').map((r) => r.body),
  }
}

const movies: Library = { id: 1, type: 'movie', name: 'Movies', path: '/srv/movies', folders: [{ path: '/srv/movies' }] }

const step = (d: Drawn) => (d.router.state.location.search as { step?: string }).step
const heading = () => document.querySelector('main h2')?.textContent ?? ''
const radio = (value: string) => document.querySelector<HTMLInputElement>(`input[name="away"][value="${value}"]`)!

/** Typing into a field the press helpers find by its label's words, for a label with words of its own beside the field. */
function field(label: string, nth = 0) {
  const found = [...document.querySelectorAll('label')].filter((l) => (l.textContent ?? '').trim().startsWith(label))[nth]
  const el = found && (found.htmlFor ? document.getElementById(found.htmlFor) : found.querySelector('input'))
  if (!(el instanceof HTMLInputElement)) throw new Error(`No field "${label}"`)
  return el
}

beforeEach(() => sessionStorage.clear())
afterEach(() => sessionStorage.clear())

describe('forms on setup’s steps', () => {
  it('has no form inside a form on any step', async () => {
    stand({ libraries: [movies], settings: { tmdbConfigured: true } })
    for (const at of ['sources', 'tmdb', 'subtitles', 'away', 'transcode', 'done']) {
      await draw(<App />, { path: `/setup?step=${at}` })
      expect(document.querySelector('form form'), at).toBeNull()
    }
    stand()
    await draw(<App />, { path: '/setup' })
    expect(document.querySelector('form form')).toBeNull()
  })

  it('Add library adds the folder once and stays on step one', async () => {
    const { s } = stand()
    const d = await draw(<App />, { path: '/setup' })
    expect(step(d)).toBe('sources')
    await type(field('Folder on the server'), '/srv/movies')
    await press(d.button('Add library'))
    expect(s.to('POST', '/api/libraries').map((r) => r.body)).toEqual([{ type: 'movie', name: 'Movies', path: '/srv/movies' }])
    expect(d.path()).toBe('/setup')
    expect(step(d)).toBe('sources')
    expect(d.words()).toContain('Movies — /srv/movies')
  })

  it('Test this address tests the tuner, keeps the address typed and stays on step one', async () => {
    // With a library saved the frame's own button would go on, so a press that reached it would leave step one.
    const { s } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=sources' })
    await type(d.input('HDHomeRun address'), '192.0.2.40')
    await press(d.button('Test this address'))
    expect(s.to('POST', '/api/settings/live-tv/test').map((r) => r.body)).toEqual([{ address: '192.0.2.40' }])
    expect(s.to('POST', '/api/libraries')).toEqual([])
    expect(step(d)).toBe('sources')
    expect(d.input('HDHomeRun address').value).toBe('192.0.2.40')
  })

  it('the filled button adds what step one has typed and goes on, without asking', async () => {
    const { s } = stand()
    const d = await draw(<App />, { path: '/setup' })
    await type(field('Folder on the server'), '/srv/movies')
    await press(d.button('Add Movies and continue'))
    expect(s.to('POST', '/api/libraries')).toHaveLength(1)
    expect(dialog()).toBeNull()
    expect(step(d)).toBe('tmdb')
    expect(heading()).toBe('Posters, details and trailers')
    expect(document.activeElement).toBe(document.querySelector('main h2'))
  })
})

describe('the frame setup draws', () => {
  it('has no Exit on step one until there is something to watch, and Exit to Setup & features after', async () => {
    stand()
    const d = await draw(<App />, { path: '/setup' })
    expect(d.maybeButton(/Exit/)).toBeUndefined()
    stand({ libraries: [movies] })
    const again = await draw(<App />, { path: '/setup?step=sources' })
    expect(again.button(/Exit/).getAttribute('href')).toBe('/settings/features')
  })

  it('says on a phone which step this is and what comes next, and Done once finished', async () => {
    stand({ libraries: [movies] })
    await draw(<App />, { path: '/setup?step=tmdb' })
    expect(document.body.textContent).toContain('Step 2 of 5 · Posters, details and trailers · next: Languages and subtitles')
    await draw(<App />, { path: '/setup?step=transcode' })
    expect(document.body.textContent).toContain('Step 5 of 5 · Video conversion · the last step')
    // The last step is current until the last screen, which comes after it.
    expect(document.querySelector('[aria-current="step"]')?.textContent).toContain('Video conversion')
    await draw(<App />, { path: '/setup?step=done' })
    expect(document.body.textContent).toContain('Done · 5 steps')
    expect(document.querySelector('[aria-current="step"]')).toBeNull()
  })

  it('shows a member who opens setup where their own settings are', async () => {
    stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup', auth: person(false) })
    expect(d.words()).toContain('Only admins can change the server’s settings.')
    expect(d.button('Audio & subtitles').getAttribute('href')).toBe('/settings/subtitles')
    expect(d.button('Playback').getAttribute('href')).toBe('/settings/playback')
    await press(d.button('Go to Home'))
    expect(d.path()).toBe('/')
  })

  it('tells an admin away from home that settings closed, and keeps what was saved', async () => {
    stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=tmdb', auth: person(true, { adminAllowed: false, adminLimit: 'network' }) })
    expect(d.words()).toContain('Server settings just closed for this browser')
    expect(d.words()).toContain('Steps that had already saved stay saved.')
  })
})

describe('each step', () => {
  it('Posters: a refused key keeps the step, says why with focus on it, and saves nothing', async () => {
    const { refuse, puts } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    refuse({ put: 422 })
    await type(d.input('TMDB API key'), 'not-a-key')
    await press(d.button('Check and save the key'))
    expect(step(d)).toBe('tmdb')
    expect(d.words()).toContain('TMDB didn’t accept this key')
    expect(document.activeElement?.textContent).toContain('TMDB didn’t accept this key')
    expect(puts()).toEqual([{ tmdbApiKey: 'not-a-key' }])
  })

  it('Posters: a key that is saved shows Trailers and Continue', async () => {
    stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    await type(d.input('TMDB API key'), '0123456789abcdef0123456789abcdef')
    await press(d.button('Check and save the key'))
    expect(d.words()).toContain('TMDB key ending 3f9a is saved. Your libraries are being matched now.')
    await press(d.button('Continue to Languages and subtitles'))
    expect(step(d)).toBe('subtitles')
    expect(dialog()).toBeNull()
  })

  it('Posters: settings that don’t load say so and can be tried again', async () => {
    const { refuse } = stand({ libraries: [movies] })
    refuse({ settings: 500 })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    expect(d.words()).toContain('Couldn’t load the server’s settings')
    refuse({})
    await press(d.button('Try again'))
    expect(d.maybeButton('Check and save the key')).toBeDefined()
  })

  it('Languages: saves the list and goes on; a failed save stays and says so', async () => {
    const { refuse, puts } = stand({ libraries: [movies], settings: { tmdbConfigured: true } })
    const d = await draw(<App />, { path: '/setup?step=subtitles' })
    await press(d.button(/^Use English/))
    refuse({ put: 500 })
    await press(d.button('Save languages and continue'))
    expect(step(d)).toBe('subtitles')
    expect(d.words()).toContain('The languages weren’t saved')
    refuse({})
    await press(d.button('Save languages and continue'))
    expect(puts()).toEqual([{ householdLanguages: { audio: ['en'], subtitles: ['en'] } }, { householdLanguages: { audio: ['en'], subtitles: ['en'] } }])
    expect(step(d)).toBe('away')
    expect(dialog()).toBeNull()
  })

  it('Languages: the filled button signs in a typed login too, and a refused one keeps the step', async () => {
    const { refuse, puts } = stand({ libraries: [movies], settings: { tmdbConfigured: true, householdLanguages: { audio: ['en'], subtitles: ['en'] } } })
    const d = await draw(<App />, { path: '/setup?step=subtitles' })
    await type(d.input('Username'), 'river')
    await type(d.input('Password'), 'wrong')
    refuse({ login: 422 })
    await press(d.button('Save languages and continue'))
    expect(puts()).toEqual([{ subtitles: { username: 'river', password: 'wrong' } }])
    expect(step(d)).toBe('subtitles')
    expect(d.words()).toContain('OpenSubtitles didn’t accept that username and password')
    expect(document.activeElement?.textContent).toContain('OpenSubtitles didn’t accept that username and password')
    refuse({})
    await type(d.input('Password'), 'right')
    await press(d.button('Save languages and continue'))
    expect(puts().at(-1)).toEqual({ subtitles: { username: 'river', password: 'right' } })
    expect(step(d)).toBe('away')
  })

  it('Languages: half a login is asked for, not dropped', async () => {
    const { puts } = stand({ libraries: [movies], settings: { tmdbConfigured: true, householdLanguages: { audio: ['en'], subtitles: ['en'] } } })
    const d = await draw(<App />, { path: '/setup?step=subtitles' })
    await type(d.input('Username'), 'river')
    await press(d.button('Save languages and continue'))
    expect(step(d)).toBe('subtitles')
    expect(d.words()).toContain('Type the password too, or clear the username to carry on without an account.')
    expect(document.activeElement).toBe(d.input('Password'))
    expect(puts()).toEqual([])
  })

  it('Languages: a sign-in already being checked is waited for', async () => {
    const t = stand({ libraries: [movies], settings: { tmdbConfigured: true, householdLanguages: { audio: ['en'], subtitles: ['en'] } } })
    const hold = held()
    t.s.on('PUT', '/api/settings', async ({ body }) => {
      await hold.until
      Object.assign(t.st.settings.subtitles, { username: 'river', account: { level: 'Free', allowed: 20, remaining: 20 } })
      return { status: 200, body: { ...t.st.settings, ...(body as object) } }
    })
    const d = await draw(<App />, { path: '/setup?step=subtitles' })
    await type(d.input('Username'), 'river')
    await type(d.input('Password'), 'right')
    await press(d.button('Sign in to OpenSubtitles'))
    await press(d.button('Save languages and continue'))
    expect(step(d)).toBe('subtitles')
    await hold.release()
    expect(t.puts()).toEqual([{ subtitles: { username: 'river', password: 'right' } }])
    expect(step(d)).toBe('away')
  })

  it('Away: opened before the settings arrive, it shows the saved answer and saves nothing over it', async () => {
    const t = stand({ libraries: [movies], settings: { away: { answer: 'away', reachedFromOutside: false } } })
    const hold = held()
    t.holds.settings = hold.until
    const d = await draw(<App />, { path: '/setup?step=away' })
    expect(document.querySelector('input[name="away"]')).toBeNull()
    await hold.release()
    expect(radio('away').checked).toBe(true)
    expect(radio('home').checked).toBe(false)
    await press(d.button('Keep it for later'))
    expect(t.puts()).toEqual([])
    expect(step(d)).toBe('transcode')
  })

  it('Away: Only at home saves and goes on; a failed save stays', async () => {
    const { refuse, puts } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=away' })
    refuse({ put: 500 })
    await press(d.button('Save and continue to Video conversion'))
    expect(step(d)).toBe('away')
    expect(d.words()).toContain('The answer wasn’t saved')
    refuse({})
    await press(d.button('Save and continue to Video conversion'))
    expect(puts()).toEqual([{ awayAnswer: 'home' }, { awayAnswer: 'home' }])
    expect(step(d)).toBe('transcode')
  })

  it('Away: settings that don’t load say so, with Try again, and nothing to save', async () => {
    const { refuse } = stand({ libraries: [movies] })
    refuse({ settings: 500 })
    const d = await draw(<App />, { path: '/setup?step=away' })
    expect(d.words()).toContain('Couldn’t load the server’s settings')
    expect(d.maybeButton(/Save and continue/)).toBeUndefined()
    refuse({})
    await press(d.button('Try again'))
    expect(radio('home').checked).toBe(true)
  })

  describe('Away: admin settings from anywhere say what this server’s switch is', () => {
    const at = async (settings: Partial<ReturnType<typeof baseSettings>>) => {
      stand({ libraries: [movies], settings: { away: { answer: 'away', reachedFromOutside: false }, ...settings } })
      return (await draw(<App />, { path: '/setup?step=away' })).words()
    }

    it('on, as a new server has it: the task’s last step asks whether to keep it', async () => {
      const words = await at({ remoteAdmin: { enabled: true, fromConfig: false } })
      expect(words).toContain('On: admins signed in over HTTPS can change server settings away from home. The task’s last step asks whether to keep that.')
      expect(words).not.toContain('server settings open only on your home network')
    })

    it('off: the task’s last step can turn it on', async () => {
      const words = await at({ remoteAdmin: { enabled: false, fromConfig: false } })
      expect(words).toContain('Off: server settings open only on your home network or tailnet. The task’s last step can turn it on.')
    })

    it('under a heading that claims neither, so the two don’t disagree', async () => {
      for (const [enabled, starts] of [[true, 'On: '], [false, 'Off: ']] as const) {
        await at({ remoteAdmin: { enabled, fromConfig: false } })
        const line = [...document.querySelectorAll('p')].find((p) => p.textContent?.startsWith(starts))
        expect(line?.previousElementSibling?.textContent, starts).toBe('Admin settings from anywhere')
      }
    })

    it('set by the config file or the environment: on or off, and changed there', async () => {
      const there = 'Set by network.remote_admin in config.yaml or by WATCHMYMEDIA_REMOTE_ADMIN: change it there and restart the server.'
      expect(await at({ remoteAdmin: { enabled: true, fromConfig: true } })).toContain(`On: admins signed in over HTTPS can change server settings away from home. ${there}`)
      const off = await at({ remoteAdmin: { enabled: false, fromConfig: true } })
      expect(off).toContain(`Off: server settings open only on your home network or tailnet. ${there}`)
      expect(off).not.toContain('The task’s last step')
    })

    it('with the name and sign-in protection in place, says nothing of a task the step doesn’t open', async () => {
      const words = await at({ outsideAddress: 'https://watch.example.com', challenge: { enabled: true } })
      expect(words).toContain('On: admins signed in over HTTPS can change server settings away from home.')
      expect(words).toContain('Admin settings from anywhere stay as they are, in Settings › Security.')
      expect(words).not.toContain('The task’s last step')
    })
  })

  it('Video conversion: says the encoder, how many plays at once, and finishes', async () => {
    stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=transcode' })
    expect(d.words()).toContain('Chosen automatically. The test converted a short clip with this server’s processor: up to 4K, 4 plays at once.')
    await press(d.button('Finish setup'))
    expect(step(d)).toBe('done')
  })
})

describe('Skip for now and Back', () => {
  it('save nothing', async () => {
    const { puts } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    await press(d.button('Skip for now'))
    expect(step(d)).toBe('subtitles')
    await press(d.button(/Posters, details and trailers$/))
    expect(step(d)).toBe('tmdb')
    await press(d.button('Skip for now'))
    await press(d.button('Skip for now'))
    expect(step(d)).toBe('away')
    await press(d.button(/Languages and subtitles$/))
    expect(step(d)).toBe('subtitles')
    expect(puts()).toEqual([])
    expect(dialog()).toBeNull()
  })
})

describe('the leave check', () => {
  it('asks before Skip for now drops a typed key, and Stay keeps it', async () => {
    const { puts } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    await type(d.input('TMDB API key'), 'abc')
    await press(d.button('Skip for now'))
    expect(dialog()?.textContent).toContain('Leave this step without saving the key?')
    await answerDialog(/Stay on this step/)
    expect(step(d)).toBe('tmdb')
    expect(d.input('TMDB API key').value).toBe('abc')
    await press(d.button('Skip for now'))
    await answerDialog(/Leave without saving/)
    expect(step(d)).toBe('subtitles')
    expect(puts()).toEqual([])
  })

  it('asks before Back and a step above drop typed languages', async () => {
    stand({ libraries: [movies], settings: { tmdbConfigured: true } })
    const d = await draw(<App />, { path: '/setup?step=tmdb' })
    await press(d.button('Continue to Languages and subtitles'))
    await press(d.button(/^Use English/))
    await press(d.button(/Posters, details and trailers$/))
    expect(dialog()?.textContent).toContain('Leave this step without saving the languages?')
    await answerDialog(/Stay on this step/)
    await press(d.button('What to watch'))
    expect(dialog()?.textContent).toContain('Leave this step without saving the languages?')
    await answerDialog(/Stay on this step/)
    expect(step(d)).toBe('subtitles')
  })

  it('asks before Exit drops a folder typed on step one', async () => {
    const { s } = stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=sources' })
    await type(field('Folder on the server'), '/srv/tv')
    await press(d.button(/Exit/))
    expect(dialog()?.textContent).toContain('Leave setup without adding the folder?')
    expect(dialog()?.textContent).toContain('Lost: the folder you typed.')
    await answerDialog(/Leave without saving/)
    expect(d.path()).toBe('/settings/features')
    expect(s.to('POST', '/api/libraries')).toEqual([])
  })

  it('asks before a typed tuner address is dropped', async () => {
    stand({ libraries: [movies] })
    const d = await draw(<App />, { path: '/setup?step=sources' })
    await type(d.input('HDHomeRun address'), '192.0.2.40')
    await press(d.button(/Exit/))
    expect(dialog()?.textContent).toContain('Leave setup without saving the tuner?')
  })

  it('never asks when nothing is typed', async () => {
    stand({ libraries: [movies], settings: { tmdbConfigured: true } })
    const d = await draw(<App />, { path: '/setup?step=subtitles' })
    await press(d.button('Skip for now'))
    expect(step(d)).toBe('away')
    await press(d.button(/Languages and subtitles$/))
    await press(d.button(/Posters, details and trailers$/))
    await press(d.button(/Exit/))
    expect(dialog()).toBeNull()
    expect(d.path()).toBe('/settings/features')
  })
})

describe('the last screen', () => {
  it('says what Away from home still needs once it is begun, as started rather than skipped', async () => {
    stand({ libraries: [movies], settings: { tmdbConfigured: true, householdLanguages: { audio: ['en'], subtitles: ['en'] }, away: { answer: 'away', reachedFromOutside: false }, outsideAddress: 'https://watch.example.com' } })
    const d = await draw(<App />, { path: '/setup?step=done' })
    expect(d.words()).toContain('Away from home too. Still to do: sign-in protection.')
    expect(d.words()).not.toContain('can’t sign in safely')
    expect(d.words()).not.toContain('skipped')
    expect(document.querySelector('ol[aria-label="Steps"]')?.textContent).toContain('Started')
  })

  it('says what failed when the settings don’t load, rather than that the server is ready', async () => {
    const { refuse } = stand({ libraries: [movies] })
    refuse({ settings: 500 })
    const d = await draw(<App />, { path: '/setup?step=done' })
    expect(d.words()).not.toContain('Your server is ready')
    expect(d.words()).toContain('Couldn’t load the server’s settings')
    refuse({})
    await press(d.button('Try again'))
    expect(d.words()).toContain('Your server is ready')
  })
})

describe('features seen', () => {
  it('are marked once, on leaving, and the account is read again', async () => {
    const { s } = stand({ libraries: [movies] })
    const auth = person(true)
    const d = await draw(<App />, { path: '/setup?step=done', auth })
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
    // A reload draws it again without the page before leaving.
    await draw(<App />, { path: '/setup?step=done', auth, reload: true })
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
    await press(d.button('Go to Home'))
    await settle()
    expect(s.to('POST', '/api/auth/me/features-seen').map((r) => r.body)).toEqual([{ page: true, strip: true }])
    expect(auth.refresh).toHaveBeenCalled()
  })

  it('are marked once in the app’s own frame, which draws setup again as it closes', async () => {
    // Connected, with nothing to say.
    vi.stubGlobal('EventSource', class { constructor() { queueMicrotask(() => (this as { onopen?: () => void }).onopen?.()) } addEventListener() {} close() {} })
    try {
      const { s } = stand({ libraries: [movies] })
      const d = await draw(appRouter.routeTree, { path: '/setup?step=done' })
      await press(d.button('Go to Home'))
      await settle()
      expect(d.path()).toBe('/')
      expect(s.to('POST', '/api/auth/me/features-seen')).toHaveLength(1)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('are left alone for a member, and for an admin kept out away from home', async () => {
    const { s } = stand({ libraries: [movies] })
    const member = await draw(<App />, { path: '/setup', auth: person(false) })
    await press(member.button('Go to Home'))
    const away = await draw(<App />, { path: '/setup?step=done', auth: person(true, { adminAllowed: false, adminLimit: 'network' }) })
    await press(away.button('Back to Settings'))
    expect(s.to('POST', '/api/auth/me/features-seen')).toEqual([])
  })
})
