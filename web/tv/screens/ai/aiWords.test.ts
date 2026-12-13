import { describe, expect, it } from 'vitest'
import { myAI, NOW, sceneAnswer, status, switches, tonightRow } from '../../../src/lib/ai/standIns'
import { aiOf, featureOn } from './aiStatus'
import {
  aiGroupLine, aiKeyNote, aiKeyRow, aiPaneTop, aiSwitchRows, nextQuestion, pausedAt, personWords, recapResume, recapUpTo, TONIGHT_KICKER, tonightLine,
} from './aiWords'

// What the TV says about the AI features, from the stand-in replies the
// web's tests use. Everyone and everything in them is made up.

describe('whether the AI features are there', () => {
  it('reads them from auth/me only from API level 44, and only while AI is on', () => {
    const me = { ai: status('server') }
    expect(aiOf(me, 44)).toBe(me.ai)
    expect(aiOf(me, 43)).toBeUndefined()
    expect(aiOf(me, undefined)).toBeUndefined()
    expect(aiOf({ ai: status('off') }, 44)).toBeUndefined()
    expect(aiOf({}, 44)).toBeUndefined()
    expect(aiOf(null, 44)).toBeUndefined()
  })

  it('shows an entry point only for a feature the server says is the person’s', () => {
    expect(featureOn(status('server'), 'ask')).toBe(true)
    // Tonight waits to be turned on: its switch is in Settings, and Home offers it.
    expect(featureOn(status('server'), 'tonight')).toBe(false)
    expect(featureOn(status('none'), 'scene')).toBe(false)
    expect(featureOn(status('noaccess'), 'recap')).toBe(false)
    expect(featureOn(undefined, 'ask')).toBe(false)
  })
})

describe('Settings’ AI group', () => {
  it('says at the left whose key is in use, or why it is off', () => {
    expect(aiGroupLine(status('own'))).toBe('On · your own key')
    expect(aiGroupLine(status('server'))).toBe('On · the server’s key')
    expect(aiGroupLine(status('failing'))).toBe('Your key isn’t working')
    expect(aiGroupLine(status('none'))).toBe('Needs a key of your own')
    expect(aiGroupLine(status('noaccess'))).toBe('Off for you')
  })

  it('opens on whose key it uses, a refused key’s notice, or why it is off', () => {
    expect(aiPaneTop(myAI('own'), status('own'), false, NOW)).toEqual({ lede: 'On for you, using your own Anthropic key. The same on every device you sign in on.' })
    expect(aiPaneTop(myAI('server'), status('server'), false, NOW).lede).toBe('On for you, using this server’s Anthropic key. The same on every device you sign in on.')
    const failing = aiPaneTop(myAI('failing'), status('failing'), false, NOW)
    expect(failing.notice).toMatchObject({ tone: 'warn', title: expect.stringContaining('Anthropic refused your key') })
    expect(aiPaneTop(myAI('none'), status('none'), false, NOW).lede).toContain('hasn’t shared the server’s key with you')
    expect(aiPaneTop(myAI('noaccess'), status('noaccess'), false, NOW)).toEqual({ notice: expect.objectContaining({ tone: 'plain', title: 'Robin has turned AI features off for your account' }) })
  })

  it('lists the switches nearest the picture first, each with where it is and what it sends', () => {
    const rows = aiSwitchRows(switches())
    expect(rows.map((r) => r.feature)).toEqual(['scene', 'recap', 'ask', 'tonight'])
    expect(rows[0].detail).toMatch(/^At the top of the player\. /)
    expect(rows[2].detail).toContain('your question, and this server’s genres and ratings')
    expect(rows[2].detail).toContain('titles or what you watched')
    expect(rows[3]).toMatchObject({ on: false, detail: expect.stringMatching(/Off until you turn it on\.$/) })
    expect(aiSwitchRows([...switches(true), { feature: 'song', on: true, sends: 'a few seconds of sound', notSent: '' }]).map((r) => r.feature)).not.toContain('song')
  })

  it('tells which key is in use and never asks for one', () => {
    expect(aiKeyRow(myAI('own'), status('own'))).toEqual({ label: 'Your key', detail: expect.stringContaining('ends in Wq3e'), value: 'Working', warn: false })
    expect(aiKeyRow(myAI('failing'), status('failing'))).toMatchObject({ value: 'Refused', warn: true })
    expect(aiKeyRow(myAI('server'), status('server'))).toMatchObject({ label: 'Key in use', detail: expect.stringMatching(/^This server’s key · /), value: '38% of your share used' })
    expect(aiKeyRow(myAI('none'), status('none'))).toBeUndefined()
    // A model the server runs is the server's, not "your own model" as the person would read it.
    const runs = { ...status('server'), key: { whose: 'server' as const, provider: 'compatible', providerName: 'your own model', model: 'local-7b', modelName: 'local-7b', pictures: false } }
    expect(aiKeyRow(undefined, runs)?.detail).toBe('This server’s own model · local-7b')
    expect(aiPaneTop(undefined, runs, false, NOW).lede).toBe('On for you, using this server’s own model. The same on every device you sign in on.')
    expect(aiKeyNote(myAI('server'))?.title).toBe('Add a key of your own on the web or your phone')
    expect(aiKeyNote(myAI('own'))?.title).toBe('Add, replace or remove a key on the web or your phone')
    expect(aiKeyNote(myAI('own'))?.body).toContain('never typed or shown on a TV')
    expect(aiKeyNote(myAI('noaccess'))).toBeUndefined()
  })
})

describe('Tonight on Home', () => {
  it('says which evening the picks are for, or why they are yesterday’s', () => {
    expect(tonightLine(tonightRow('on'), NOW)).toBe('for Friday evening · from what you could watch and what you finished')
    expect(tonightLine(tonightRow('stale'), NOW)).toMatch(/^yesterday’s picks · today’s couldn’t be made/)
    expect(TONIGHT_KICKER).toBe('Tonight · picked for you by AI')
  })
})

describe('the recap', () => {
  it('names the place it goes up to, and Resume with the page’s own word', () => {
    expect(recapUpTo({ seasonNumber: 3, episodeNumber: 6 })).toBe('Up to Season 3, Episode 6')
    expect(recapUpTo(undefined)).toBe('')
    expect(recapResume('Resume', 3, 7)).toBe('Resume S3 E7')
  })
})

describe('the answer in the player', () => {
  it('names each person by their character with the actor after, then why they are here, then what picks them out', () => {
    const [maren, tobias] = sceneAnswer('answer').people
    // The story comes first: who they are and why they are in the scene. What
    // they look like, and how the answer knows, are kept apart, to come after.
    expect(personWords(maren)).toEqual({ name: 'Maren Voss', actor: 'Ines Calder', story: 'The harbour pilot.', how: 'The woman in the yellow oilskin at the chart table. Tobias called her by name a moment ago.' })
    expect(personWords({ ...maren, story: '  ' }).story).toBeUndefined()
    expect(personWords(tobias)).toEqual({ name: 'Tobias Voss', actor: 'Okon Bassey', story: undefined, how: 'The man by the door with the radio. Named in the subtitles at 22:51.' })
    expect(personWords({ number: 3, description: 'At the window' })).toEqual({ name: 'Person 3', actor: undefined, story: undefined, how: 'At the window.' })
  })

  it('offers one other question beside Resume, and says where the picture stopped', () => {
    expect(nextQuestion('who')?.words).toBe('What just happened?')
    expect(nextQuestion('happened')?.words).toBe('Who is in this scene?')
    expect(pausedAt(1_420_000)).toBe('Paused at 23:40')
  })
})
