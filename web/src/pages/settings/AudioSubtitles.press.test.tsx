// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://localhost/settings/subtitles"}
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { SaveBarHost } from '../../components/settings/SaveBar'
import { draw, fakeServer, key, pass, person, press, type } from '../../testing/press'
import { AudioSubtitlesSettings } from './AudioSubtitles'

// A person's own audio and subtitle choices: one draft for the page, from its
// first change to Saved or a refusal. How the household's languages show here
// is in ./you/HouseholdLanguages.press.test.tsx.

type Patch = components['schemas']['UpdatePreferencesInputBody']

const chosen = { audio: { languages: ['en', 'es'] }, subtitles: { languages: ['en'], mode: 'on', automaticDownload: false } }
const nothingChosen = { audio: { languages: [] as string[] }, subtitles: { languages: [] as string[], mode: 'forced', automaticDownload: false } }

/** A server that keeps what it is sent. A first audio language also starts subtitles for other audio, as the server does for someone who never chose when they start. */
function stand(start: typeof chosen) {
  const s = fakeServer()
  const prefs = structuredClone(start)
  const answer = { refuse: null as null | (() => { status: number; body: unknown }) }
  s.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: 'v3.6.0', apiLevel: 52 } }))
  s.on('GET', '/api/me/preferences', () => ({ status: 200, body: prefs }))
  s.on('PUT', '/api/me/preferences', ({ body }) => {
    if (answer.refuse) return answer.refuse()
    const patch = body as Patch
    if (!prefs.audio.languages.length && patch.audio?.languages?.length && !patch.subtitles?.mode) Object.assign(prefs.subtitles, { foreignAudio: true })
    Object.assign(prefs.audio, patch.audio)
    Object.assign(prefs.subtitles, patch.subtitles)
    return { status: 200, body: prefs }
  })
  return { answer, sent: () => s.to('PUT', '/api/me/preferences').map((r) => r.body) }
}

const page = () => draw(<><AudioSubtitlesSettings /><SaveBarHost /></>, { path: '/settings/subtitles', auth: person(false) })
const bar = () => document.querySelector('[role="region"]')?.textContent
const starts = (value: string) => document.querySelector<HTMLInputElement>(`input[name="subtitle-start"][value="${value}"]`)!
/** One of a control's few options: Medium for Boost dialogue. */
const option = (control: string, value: string) => document.querySelector<HTMLButtonElement>(`[aria-labelledby="${control}"] [data-value="${value}"]`)!
/** A list's control by its name, the audio list's where both lists have one. */
const named = (name: string) => document.querySelector<HTMLButtonElement>(`[aria-label="${name}"]`)!
/** The headings, names and languages marked as different from what is saved, each with its mark. */
const marked = () => [...document.querySelectorAll('h3, h4, label, li')].flatMap((el) => /^.*?(?:Changed|Added)/.exec(el.textContent ?? '') ?? [])

const BANNER = 'because you hadn’t chosen when they start'

afterEach(() => { vi.useRealTimers() })

describe('Your choices on Audio & subtitles', () => {
  it('show no bar until one changes, mark each one that did, and Discard puts them back', async () => {
    const s = stand(chosen)
    const d = await page()
    expect(bar()).toBeUndefined()
    expect(marked()).toEqual([])
    await press(named('Move Spanish up'))
    await press(option('sound-dialogueBoost', 'medium'))
    await press(starts('foreign'))
    await press(document.querySelector('input[name="automatic-download"]')!)
    await press(option('subtitle-size', 'larger'))
    expect(bar()).toBe('Unsaved changes Audio & subtitlesDiscardSave')
    expect(marked()).toEqual(['Audio languages Changed', 'Boost dialogueChanged', 'When the audio isn’t in my languages Changed', 'Automatic download Changed', 'Subtitle size Changed'])
    await press(d.button('Discard'))
    expect(bar()).toBeUndefined()
    expect(marked()).toEqual([])
    expect(d.words()).toContain('1. English')
    expect(starts('on').checked).toBe(true)
    expect(option('sound-dialogueBoost', 'off').getAttribute('aria-checked')).toBe('true')
    expect(option('subtitle-size', 'normal').getAttribute('aria-checked')).toBe('true')
    expect(s.sent()).toEqual([])
  })

  it('marks a new language Added, and the list it is in Changed', async () => {
    stand(chosen)
    const d = await page()
    const field = d.input('Add a subtitle language')
    await type(field, 'French')
    await key(field, 'Enter')
    expect(marked()).toEqual(['Subtitle languages Changed', '2. FrenchAdded'])
  })

  it('send only what changed, together, and the bar alone says they are saved', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const s = stand(chosen)
    const d = await page()
    await press(option('sound-reduceLoudSounds', 'high'))
    await press(starts('off'))
    await press(d.button('Save'))
    expect(s.sent()).toEqual([{ audio: { reduceLoudSounds: 'high' }, subtitles: { mode: 'off', foreignAudio: false } }])
    expect(bar()).toBe('Saved Your choices follow your account on every device.')
    expect(d.words()).not.toContain('Saved for your account')
    expect(marked()).toEqual([])
    expect(starts('off').checked).toBe(true)
    await pass(6000)
    expect(bar()).toBeUndefined()
  })

  it('say what a first audio language also turned on, in the bar until Got it and in full on the page', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const s = stand(nothingChosen)
    const d = await page()
    await press(d.button(/^Use .*English/))
    await press(d.button('Save'))
    expect(s.sent()).toEqual([{ audio: { languages: ['en-US'] } }])
    expect(bar()).toBe('Saved Subtitles now start when the audio isn’t in your languages.Got it')
    expect(d.words()).toContain(BANNER)
    expect(starts('foreign').checked).toBe(true)
    await pass(8000)
    expect(bar()).toContain('Got it')
    await press(d.button('Got it'))
    expect(bar()).toBeUndefined()
    expect(d.words()).toContain(BANNER)
    // The next change is about something else.
    await press(starts('on'))
    expect(d.words()).not.toContain(BANNER)
    await press(d.button('Save'))
    expect(bar()).toBe('Saved Your choices follow your account on every device.')
    expect(d.words()).not.toContain(BANNER)
  })

  it('are kept when the save is refused, with why on the page and in the bar, and can be tried again', async () => {
    const s = stand(chosen)
    const d = await page()
    await press(starts('off'))
    s.answer.refuse = () => { throw new TypeError('Failed to fetch') }
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved The server didn’t answer, so nothing was changed. Check the connection and try again.DiscardTry again')
    expect(d.words()).toContain('Couldn’t save your choicesThe server didn’t answer. Your changes are still here and nothing was saved. Check your connection and choose Try again.')
    expect(starts('off').checked).toBe(true)
    s.answer.refuse = null
    await press(d.button('Try again'))
    expect(s.sent()).toEqual([{ subtitles: { mode: 'off', foreignAudio: false } }, { subtitles: { mode: 'off', foreignAudio: false } }])
    expect(bar()).toBe('Saved Your choices follow your account on every device.')
    expect(d.words()).not.toContain('Couldn’t save your choices')
  })

  it('go back when a refused save is discarded, and the page’s message with it', async () => {
    const s = stand(chosen)
    const d = await page()
    await press(starts('off'))
    s.answer.refuse = () => ({ status: 422, body: { title: 'Unprocessable Entity', status: 422, detail: 'unknown subtitle mode' } })
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved Unknown subtitle mode.DiscardTry again')
    await press(d.button('Discard'))
    expect(bar()).toBeUndefined()
    expect(d.words()).not.toContain('Couldn’t save your choices')
    expect(starts('on').checked).toBe(true)
  })
})
