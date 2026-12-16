import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { historyGroupQuery } from '../../api/activity'
import { serverQuery } from '../../api/queries'
import { AuthContext, type AuthContextValue } from '../../authContext'
import { askQuery, findMatchesEstimateQuery, findMatchesQuery, matchChangesQuery, matchChecksQuery, playLogQuery, sceneQuery, type AIStatus, type SceneAsk } from '../../api/ai'
import { Waiting } from './Waiting'
import { STILL_WORKING } from '../../lib/ai/waiting'
import { askAnswer, changes, checks, estimate, features, item, LONG_SCENE, LONG_STORY, longRecap, longSceneAnswer, matchRun, NOW, playLog, recap, sceneAnswer, status, tonightRow } from '../../lib/ai/standIns'
import type { ScreenRow } from '../../lib/screenRows'
import { PlayLog } from '../../pages/activity/PlayLog'
import { AskResults } from './AskResults'
import { UnmatchedAI } from './FixMatches'
import { CheckMatchesView, MatchChangesView } from './MatchViews'
import { RecapButton, RecapPanel } from './Recap'
import { SceneAnswerSheet, SceneIcon } from './Scene'
import { TonightRowView } from './Tonight'
import type { ShowRecapState } from './useShowRecap'

// The AI features' screens in each state, drawn from stand-in replies put
// in the cache before drawing. Nothing is fetched and nothing is sent.

// Drawn without a window, so the width a sheet is laid out for is set here.
const screen = vi.hoisted(() => ({ wide: false }))
vi.mock('../settings/hooks', async (original) => ({ ...(await original<typeof import('../settings/hooks')>()), useMedia: () => screen.wide }))

let qc: QueryClient
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', apiLevel: 44 } as never)
})
afterEach(() => vi.useRealTimers())

const adminAI = (over: Partial<AIStatus> = {}) => status('server', { features: features({}, true), ...over })
const person = (ai: AIStatus | undefined, isAdmin = false) =>
  ({ status: 'ready', user: { id: isAdmin ? 1 : 2, name: isAdmin ? 'Robin' : 'Sam', isAdmin, ...(ai ? { ai } : {}) }, adminAllowed: true, onAdminNetwork: true, refresh: async () => {} }) as unknown as AuthContextValue

async function draw(node: ReactNode, auth: AuthContextValue): Promise<{ html: string; words: string }> {
  const router = createRouter({ routeTree: createRootRoute({ component: () => node }), history: createMemoryHistory({ initialEntries: ['/'] }) })
  await router.load()
  const html = renderToStaticMarkup(
    <AuthContext.Provider value={auth}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
  const words = html.replace(/<[^>]+>/g, ' ').replace(/&#x27;/g, '\'').replace(/&amp;/g, '&').replace(/&quot;/g, '"').replace(/\s+/g, ' ').trim()
  return { html, words }
}

const LIST = <p>The unmatched folders</p>

describe('Unmatched, with Fix matches', () => {
  const unmatched = (ai: AIStatus) => draw(<UnmatchedAI libraryId={2} type="tv" unmatched={38} list={LIST} />, person(ai, true))

  it('before a run: what it would send and cost, and the button', async () => {
    qc.setQueryData(findMatchesQuery(2).queryKey, {})
    qc.setQueryData(findMatchesEstimateQuery(2, { scope: 'unmatched' }).queryKey, estimate())
    const { words } = await unmatched(adminAI())
    expect(words).toContain('38 files have no match')
    expect(words).toContain('about $0.40 to $0.60 on the server’s key')
    expect(words).toContain('Find matches for 38 files')
    expect(words).toContain('The unmatched folders')
  })

  it('running: how far it is, Stop after this group, and the list stays', async () => {
    qc.setQueryData(findMatchesQuery(2).queryKey, { run: matchRun('running') })
    const { html, words } = await unmatched(adminAI())
    expect(words).toContain('Finding matches · group 4 of 9')
    expect(words).toContain('Stop after this group')
    expect(html).toContain('aria-busy="true"')
    expect(words).toContain('The unmatched folders')
  })

  it('proposals: the counts, Apply all, each verdict’s buttons and the checks, in place of the list', async () => {
    qc.setQueryData(findMatchesQuery(2).queryKey, { run: matchRun('done') })
    const { words } = await unmatched(adminAI())
    expect(words).toContain('Proposals for 38 files in 9 groups')
    expect(words).toContain('8 files ready · 6 need a look · 1 can’t be told')
    expect(words).toContain('Nothing has changed yet. Every applied match can be undone from Changes.')
    expect(words).toContain('Apply all 8 that are ready')
    expect(words).toContain('Discard the proposals')
    expect(words).toContain('All 3 Ready 1 Needs a look 1 Can’t tell 1')
    expect(words).toContain('Harbor Lights, Season 4 is Harbor Lights: Low Tide, Season 1')
    expect(words).toContain('TV/Harbor Lights/Season 04 · 8 files')
    expect(words).toContain('Apply See the files Not this')
    expect(words).toContain('See the files Apply anyway Not this')
    expect(words).toContain('Match by hand Ignore this file')
    expect(words).toContain('Titles agree · 8 of 8')
    expect(words).toContain('Episodes 1 to 6 would have no file.')
    expect(words).toContain('Proposed by AI from names, dates, lengths and TMDB’s lists.')
    expect(words).toContain('This run used 74,200 tokens, about $0.47.')
    expect(words).not.toContain('The unmatched folders')
  })

  it('without a key: why Fix matches is missing, and the list as it was', async () => {
    qc.setQueryData(findMatchesQuery(2).queryKey, {})
    const { words } = await unmatched(adminAI({ features: features({ match: { available: false, reason: 'no-key' } }, true) }))
    expect(words).toContain('Fix matches needs a key')
    expect(words).not.toContain('Find matches for')
    expect(words).toContain('The unmatched folders')
  })

  it('Check matches: the files that fail, why, and what to do', async () => {
    qc.setQueryData(matchChecksQuery(2).queryKey, checks())
    const { words } = await draw(<CheckMatchesView libraryId={2} type="tv" />, person(adminAI(), true))
    expect(words).toContain('12 matched files look wrong')
    expect(words).toContain('Find matches for these 12')
    expect(words).toContain('Check again')
    expect(words).toContain('Westward Signals/Season 04/Westward Signals - S04E01 - Relay.mkv')
    expect(words).toContain('Matched to Westward Signals · S4 E1 · “The Harbor Run”')
    expect(words).toContain('Title differs The name says “Relay”, which is Episode 7’s title.')
    expect(words).toContain('Older than the air date')
    expect(words).toContain('Match again It’s right')
    expect(words).toContain('Showing 2 of 12.')
  })

  it('Changes: today’s run with its undo, and earlier changes, one undone', async () => {
    qc.setQueryData(matchChangesQuery(2).queryKey, changes())
    const { words } = await draw(<MatchChangesView libraryId={2} />, person(adminAI(), true))
    expect(words).toContain('Every change to what a file is matched to, whoever made it.')
    expect(words).toContain('Today one run, 8 files')
    expect(words).toContain('Robin applied 5 proposals · 24 files')
    expect(words).toContain('Undo the whole run')
    expect(words).toContain('Robin · AI proposal Harbor Lights, Season 4 → Harbor Lights: Low Tide, Season 1 8 files · were unmatched 2 moved Undo')
    expect(words).toContain('Earlier')
    expect(words).toContain('Undone 8 Dec')
    expect(words).toContain('The server · a scan')
  })
})

describe('A play’s log lines', () => {
  const sitting = {
    id: 501, groupId: 9, groupCount: 1, groupStartedAt: '2026-12-11T19:02:00Z', startedAt: '2026-12-11T19:02:00Z', stoppedAt: '2026-12-11T19:33:00Z',
    completed: false, durationMs: 3_132_000, positionMs: 1_872_000, playedMs: 1_800_000, pausedMs: 0, percent: 60, endReason: 'stopped', mode: 'transcode', network: 'local', ip: '',
    item: { type: 'episode', title: 'The Long Dark', showTitle: 'Harbor Lights', seasonNumber: 3, episodeNumber: 7 }, user: { id: 5, name: 'Casey' }, device: { name: 'Living room TV' },
  }
  const page = async (state: 'explained' | 'lines', ai: AIStatus) => {
    qc.setQueryData(historyGroupQuery(9).queryKey, { items: [sitting] } as never)
    qc.setQueryData(playLogQuery(501, false).queryKey, playLog(state))
    return draw(<PlayLog groupId={9} playId={501} />, person(ai, true))
  }

  it('explained: what happened, the cause and what to try, and the lines it marks', async () => {
    const { html, words } = await page('explained', adminAI())
    expect(words).toContain('Harbor Lights · S3 E7 · The Long Dark')
    expect(words).toContain('Casey · Living room TV')
    expect(words).toContain('stopped at 31:12 of 52:12')
    expect(words).toContain('Stalled twice')
    expect(words).toContain('Waits Two, of 9 s and 6 s, both after a jump to 23:10')
    expect(words).toContain('Why it stalled')
    expect(words).toContain('Likely cause Three conversions at once on this server.')
    expect(words).toContain('What to try')
    expect(words).toContain('Not the cause')
    expect(words).toContain('Made by AI from this play’s record and 212 log lines.')
    expect(words).toContain('4 of 212 shown · kept as long as Activity keeps the play')
    expect(words).toContain('Show all · Download')
    expect(words).not.toContain('Explain this play')
    expect(html).toContain('bg-accent/15')
  })

  it('lines: Explain this play with what it sends', async () => {
    const { words } = await page('lines', adminAI())
    expect(words).toContain('Why did it stall?')
    expect(words).toContain('Explain this play sends this play’s record')
    expect(words).toContain('to Anthropic. It never sends addresses, folder paths or the person’s name.')
  })

  it('without the feature: the lines alone', async () => {
    const { words } = await page('lines', adminAI({ features: features({ explain: { available: false, reason: 'no-key' } }, true) }))
    expect(words).not.toContain('Explain this play')
    expect(words).toContain('Log lines for this play')
  })
})

describe('Ask the library', () => {
  const ask = async (outcome: 'results' | 'none' | 'unclear') => {
    qc.setQueryData(askQuery('a funny movie').queryKey, askAnswer(outcome, { question: 'a funny movie' }))
    return draw(<AskResults q="a funny movie" />, person(status('server')))
  }

  it('results: what it was read as, the titles, and what made the filters', async () => {
    const { words } = await ask('results')
    expect(words).toContain('“A funny movie” 2 movies')
    expect(words).toContain('Movies')
    expect(words).toContain('Comedy')
    expect(words).toContain('Under 2 h')
    expect(words).toContain('The Lighthouse Keeper’s Cat')
    expect(words).toContain('AI turned your words into these filters.')
  })

  it('none: the parts that rule everything out, and a way to widen', async () => {
    const { words } = await ask('none')
    expect(words).toContain('nothing fits')
    expect(words).toContain('Any length · 7 movies')
  })

  it('unclear: Ask again and a way on', async () => {
    const { words } = await ask('unclear')
    expect(words).toContain('not understood')
    expect(words).toContain('Ask again')
  })
})

describe('Recap', () => {
  const state = (over: Partial<ShowRecapState>): ShowRecapState => ({ offered: true, recap: recap('ready'), open: true, making: false, error: undefined, toggle: () => {}, close: () => {}, retry: () => {}, showId: 5, ...over })

  it('the button stands out after two weeks away, and is absent when not offered', async () => {
    const closed = await draw(<RecapButton state={state({ open: false, recap: recap('none') })} panelId="r" />, person(status('server')))
    expect(closed.words).toBe('Recap')
    expect(closed.html).toContain('border-accent')
    const none = await draw(<RecapButton state={state({ offered: false })} panelId="r" />, person(status('server')))
    expect(none.words).toBe('')
  })

  it('open: the story so far, the last episode and Report', async () => {
    const { words } = await draw(<RecapPanel state={state({})} id="r" />, person(status('server')))
    expect(words).toContain('The story so far up to Season 3, Episode 6')
    expect(words).toContain('Maren found two channel markers moved and told no one.')
  })

  it('a long story: all of it, with nothing cut to a few lines', async () => {
    const { html, words } = await draw(<RecapPanel state={state({ recap: longRecap() })} id="r" />, person(status('server')))
    for (const p of LONG_STORY.split('\n\n')) expect(words).toContain(p)
    expect(words).toContain('and came back without the logbook.')
    expect(html).not.toContain('line-clamp')
  })

  it('making and failed', async () => {
    const making = await draw(<RecapPanel state={state({ making: true, recap: recap('making') })} id="r" />, person(status('server')))
    expect(making.html).toContain('aria-busy="true"')
    const failed = await draw(<RecapPanel state={state({ recap: recap('failed') })} id="r" />, person(status('server')))
    expect(failed.words).toContain('Couldn’t make the recap')
  })
})

describe('Tonight on Home', () => {
  const row = (t: ReturnType<typeof tonightRow>): ScreenRow => ({ id: 'tonight', title: 'Tonight', style: t.state === 'offer' ? 'offer' : 'poster', items: t.state === 'offer' ? [] : [item(1, 'Ninety Fathoms', { reason: 'Short, and you liked the last two sea stories.' })], tonight: t })

  it('on: the picks with their reasons, Why these?, and what is worth asking for', async () => {
    const { words } = await draw(<TonightRowView row={row(tonightRow('on', { pickedAt: new Date(2026, 11, 11, 12).toISOString(), day: '2026-12-11' }))} />, person(status('server')))
    expect(words).toContain('Tonight')
    expect(words).toContain('Why these?')
    expect(words).toContain('Ninety Fathoms')
    expect(words).toContain('Short, and you liked the last two sea stories.')
    expect(words).toContain('Picked by AI from up to 150 titles you could watch')
    expect(words).toContain('and the last 30 you finished')
    expect(words).toContain('Worth asking for')
    expect(words).toContain('The Quiet Shoal')
  })

  it('offer: what it sends, Turn on Tonight and Not now', async () => {
    const { words } = await draw(<TonightRowView row={row(tonightRow('offer'))} />, person(status('server')))
    expect(words).toContain('Get picks for tonight, with a reason for each')
    expect(words).toContain('Turn on Tonight')
    expect(words).toContain('Not now')
  })

  it('stale: yesterday’s picks, said so', async () => {
    const { words } = await draw(<TonightRowView row={row(tonightRow('stale', { pickedAt: new Date(2026, 11, 10, 17).toISOString(), day: '2026-12-10' }))} />, person(status('server')))
    expect(words).toContain('today’s couldn’t be made')
  })

  it('off: nothing', async () => {
    const { words } = await draw(<TonightRowView row={row(tonightRow('off'))} />, person(status('server')))
    expect(words).toBe('')
  })
})

describe('Questions while watching', () => {
  const asked: SceneAsk = { question: 'who', positionMs: 1_420_000, n: 1 }
  const sheet = async (answer: ReturnType<typeof sceneAnswer> | null, ask: SceneAsk = asked) => {
    if (answer) qc.setQueryData(sceneQuery(12, ask, {}).queryKey, answer)
    return draw(<SceneAnswerSheet fileId={12} ask={ask} onAsk={() => {}} onResume={() => {}} />, person(status('server')))
  }

  it('the icon: one named button, folded, the questions behind it', async () => {
    const { html, words } = await draw(<SceneIcon asked={false} onAsk={() => {}} />, person(status('server')))
    expect(html).toContain('aria-label="Ask about this moment"')
    expect(html).toContain('aria-expanded="false"')
    expect(html).not.toContain('aria-controls')
    expect(words).toBe('Ask about this moment')
    expect(html).not.toContain('ring-accent')
  })

  it('the icon while an answer is open: lit, and still folded', async () => {
    const { html } = await draw(<SceneIcon asked onAsk={() => {}} />, person(status('server')))
    expect(html).toContain('ring-accent')
    expect(html).toContain('aria-expanded="false"')
  })

  it('asking: the frame’s moment and what it looks at, paused', async () => {
    const { html, words } = await sheet(null)
    expect(html).toContain('aria-busy="true"')
    expect(words).toContain('Looking at this frame, the subtitles up to 23:40 and the cast. Paused while you wait.')
    expect(words).toContain('Resume at 23:40')
  })

  it('a model that reads no pictures: no frame while it waits or after', async () => {
    const noPictures = status('server')
    noPictures.key = { ...noPictures.key!, pictures: false }
    const waiting = await draw(<SceneAnswerSheet fileId={12} ask={asked} onAsk={() => {}} onResume={() => {}} />, person(noPictures))
    expect(waiting.words).toContain('Reading the subtitles up to 23:40 and the cast.')
    expect(waiting.html).not.toContain('The picture at 23:40')
    const answered = await sheet(sceneAnswer('answer', { frame: undefined, people: [], madeFrom: { picture: false, subtitles: 'none', summaries: 1, cast: true, lessToGoOn: true } }))
    expect(answered.html).not.toContain('The picture at 23:40')
    expect(answered.words).toContain('Made without the picture')
  })

  it('answer: the people by number, who plays them and how it knows, and what else they are in', async () => {
    const { html, words } = await sheet(sceneAnswer('answer'))
    expect(html).toContain('aria-label="The picture at 23:40"')
    expect(words).toContain('Maren Voss · played by Ines Calder')
    expect(words).toContain('The woman in the yellow oilskin at the chart table. Tobias called her by name a moment ago.')
    expect(words).toContain('Also in your library')
    expect(words).toContain('Ines Calder · Cold Harbor Road')
    expect(words).toContain('Made by AI from this frame, the subtitles up to 23:40, 6 earlier episodes’ summaries and the cast list.')
    expect(words).toContain('What just happened? What have I missed?')
    expect(words).toContain('Resume at 23:40')
  })

  it('answer: the scene and each person’s story come before what they look like', async () => {
    const scene = 'The storm has shut the harbour, and Maren has to decide whether to bring the ferry in.'
    const { words } = await sheet(sceneAnswer('answer', { text: scene }))
    const at = (part: string) => words.indexOf(part)
    expect(at(scene)).toBeGreaterThan(-1)
    expect(at(scene)).toBeLessThan(at('Maren Voss · played by Ines Calder'))
    // Her story sits under her name, and what picks her out in the shot after it.
    expect(at('Maren Voss · played by Ines Calder')).toBeLessThan(at('The harbour pilot.'))
    expect(at('The harbour pilot.')).toBeLessThan(at('The woman in the yellow oilskin at the chart table.'))
    // Someone with no story still has what picks them out.
    expect(words).toContain('The man by the door with the radio. Named in the subtitles at 22:51.')
  })

  describe('a long answer', () => {
    afterEach(() => { screen.wide = false })
    // Where the sheet's body that scrolls starts, and where its foot starts.
    const parts = (html: string) => ({ body: html.indexOf('class="read-view"'), foot: html.indexOf('class="shrink-0 px-5 pb-6') })

    it('all of it in the body that scrolls, the title above it, and the next questions, the field and Resume under it', async () => {
      const { html, words } = await sheet(longSceneAnswer({ question: 'who' }))
      for (const p of LONG_SCENE.split('\n\n')) expect(words).toContain(p)
      const { body, foot } = parts(html)
      expect(body).toBeGreaterThan(-1)
      expect(html.indexOf('Who is in this scene?')).toBeLessThan(body)
      expect(html.lastIndexOf('and that she wants to see the markers in the dark.')).toBeGreaterThan(body)
      expect(html.lastIndexOf('and that she wants to see the markers in the dark.')).toBeLessThan(foot)
      expect(html.indexOf('Resume at 23:40')).toBeGreaterThan(foot)
      expect(html.indexOf('What just happened?')).toBeGreaterThan(foot)
      expect(html.indexOf('Ask something else')).toBeGreaterThan(foot)
      expect(html).not.toContain('line-clamp')
      // The frame keeps its shape and never squeezes to make room.
      expect(html).toMatch(/aria-label="The picture at 23:40" class="[^"]*shrink-0/)
    })

    it('at phone width, what it was made from ends the answer, leaving the foot to the next steps', async () => {
      const { html } = await sheet(longSceneAnswer({ question: 'who' }))
      const { foot } = parts(html)
      expect(html.match(/Made by AI/g)).toHaveLength(1)
      expect(html.indexOf('Made by AI')).toBeGreaterThan(html.lastIndexOf('and that she wants to see the markers in the dark.'))
      expect(html.indexOf('Made by AI')).toBeLessThan(foot)
    })

    it('beside the picture, what it was made from sits in the foot over the next questions', async () => {
      screen.wide = true
      const { html } = await sheet(longSceneAnswer({ question: 'who' }))
      const { foot } = parts(html)
      expect(html.match(/Made by AI/g)).toHaveLength(1)
      expect(html.indexOf('Made by AI')).toBeGreaterThan(foot)
      expect(html.indexOf('Made by AI')).toBeLessThan(html.indexOf('What just happened?'))
    })
  })

  it('unsure: what it can see, less to go on, and the cast', async () => {
    const { words } = await sheet(sceneAnswer('unsure'))
    expect(words).toContain('Two people are in the shot, and I can’t tell you which characters they are.')
    expect(words).toContain('Less to go on for this file')
    expect(words).toContain('In this film Ines Calder as Maren Voss · Okon Bassey as Tobias Voss')
  })

  it('limit: paused until the month turns, with Add your key', async () => {
    const { words } = await sheet(sceneAnswer('failed', { failure: { reason: 'limit', until: '2027-01-01T12:00:00Z', whose: 'server' } }))
    expect(words).toContain('Answers are paused until 1 January')
    expect(words).toContain('Nothing was sent for this question.')
    expect(words).toContain('Add your key')
  })

  it('failed: why, the place kept, and Ask again', async () => {
    const { words } = await sheet(sceneAnswer('failed'))
    expect(words).toContain('Couldn’t get an answer')
    expect(words).toContain('Anthropic didn’t reply in time. Your place is kept at 23:40.')
    expect(words).toContain('Ask again')
    expect(words).not.toContain('Made by AI')
  })
})

describe('Waiting for a model', () => {
  it('says what is being done, over lines where the answer will be', async () => {
    const { html, words } = await draw(<Waiting line="Reading your question…" lines={[46, 38]} />, person(status('server')))
    expect(words).toContain('Reading your question…')
    expect(words).not.toContain(STILL_WORKING)
    expect(html).toContain('aria-busy="true"')
    expect(html).toContain('role="status"')
    expect(html.match(/ai-wait-line/g)).toHaveLength(2)
    expect(html).toContain('ai-wait-spark')
  })

  it('says it is still working once the wait has run long', async () => {
    const { words } = await draw(<Waiting line="Reading your question…" startSlow />, person(status('server')))
    expect(words).toContain(`Reading your question… ${STILL_WORKING}`)
  })
})
