import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { askQuery, myAIQuery, sceneQuery, type AIStatus, type SceneAnswer, type SceneAsk } from '../../../src/api/ai'
import { ApiError } from '../../../src/api/client'
import { askAnswer, LONG_SCENE, LONG_STORY, longRecap, longSceneAnswer, myAI, NOW, recap, sceneAnswer, status, tonightRow } from '../../../src/lib/ai/standIns'
import { STILL_WORKING } from '../../../src/lib/ai/waiting'
import { ME_KEY } from '../../session/viewer'
import { ReadArea } from '../../ui/ReadArea'
import { AskResults } from '../search/AskResults'
import { AIPane } from '../settings/AIPane'
import { row } from '../browse/testData'
import { Waiting } from './AIParts'
import { RecapPanel } from './RecapPanel'
import { ScenePanel, SceneIcon, SceneUpHint } from './Scene'
import { TonightOfferRow, TonightOfferWords } from './TonightOffer'
import type { RecapState } from './useRecap'

// The AI features' TV screens in each state, drawn from the stand-in
// replies put in the cache first. Nothing is fetched and nothing is sent.
// The parts that need a TV (focus, keys, the media token, the side panel's
// portal) are stood in for; the words, the order and what has focus first
// are the screens' own.

const fake = vi.hoisted(() => ({
  session: { server: { id: 'srv-1', name: 'Lantern House', apiLevel: 44 }, isAdmin: false, api: {}, media: {} },
  /** What the last side panel drawn does on Return. */
  panelClose: undefined as (() => void) | undefined,
}))

vi.mock('../../app/hooks', async (importOriginal) => {
  const real = await importOriginal<typeof import('../../app/hooks')>()
  const focus = { focusFirst: () => false, focusId: () => false, focus: () => {}, find: () => null }
  return {
    ...real,
    useSession: () => fake.session,
    useKeys: () => {},
    useBack: () => {},
    useHold: () => {},
    useFocus: () => focus,
    useGroupMemory: () => undefined,
    useMediaUrls: () => ({ mediaUrl: (p?: string | null) => (p ? `https://media.test${p}?access_token=m` : undefined), imageUrl: (p?: string | null) => (p ? `https://media.test/img${p}` : undefined) }),
  }
})
vi.mock('../../ui/Overlays', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../ui/Overlays')>()),
  // The panel's own frame without its portal: the title, the body that scrolls, and the foot.
  SidePanel: ({ title, children, foot, className, onClose, busy }: { title: string; children: ReactNode; foot?: ReactNode; className?: string; onClose(): void; busy?: boolean }) => {
    fake.panelClose = onClose
    return <aside aria-label={title} className={className}><h2>{title}</h2>
      <ReadArea id="panel/read" label={title} className="tv-panel__read" viewClass="tv-panel__body" busy={busy}>{children}</ReadArea>
      {foot && <div className="tv-panel__foot">{foot}</div>}
    </aside>
  },
}))
vi.mock('../live/clock', () => ({ useNow: () => Date.UTC(2026, 11, 11, 20) }))

let qc: QueryClient
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  fake.session.isAdmin = false
  fake.session.server.apiLevel = 44
})

const person = (ai?: AIStatus) => qc.setQueryData(ME_KEY, { id: 2, name: 'Sam', isAdmin: false, ...(ai ? { ai } : {}) } as never)

function draw(node: ReactNode) {
  const html = renderToStaticMarkup(<QueryClientProvider client={qc}>{node}</QueryClientProvider>)
  const words = html.replace(/<[^>]+>/g, ' ').replace(/&#x27;/g, '\'').replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim()
  return { html, words }
}

/** The focus ids drawn, in order, and the one marked to take focus first. */
const focusIds = (html: string) => [...html.matchAll(/data-focus="([^"]+)"/g)].map((m) => m[1])
const firstFocus = (html: string) => /data-focus="([^"]+)"[^>]*data-autofocus="true"/.exec(html)?.[1]

/**
 * Where a panel's words end and its foot begins: everything before is in
 * the body that scrolls, everything after stays in view under it.
 */
function bodyAndFoot(html: string) {
  const at = html.indexOf('class="tv-panel__foot"')
  expect(at, 'the panel has a foot').toBeGreaterThan(-1)
  const words = (part: string) => part.replace(/<[^>]+>/g, ' ').replace(/&#x27;/g, '\'').replace(/&amp;/g, '&').replace(/\s+/g, ' ')
  const body = html.slice(0, at)
  expect(body).toContain('class="tv-read tv-panel__read"')
  return { body: words(body), foot: words(html.slice(at)), footIds: focusIds(html.slice(at)) }
}

/** Each paragraph of a long text, as the words of the page read it. */
const paragraphs = (text: string) => text.split('\n\n')

const unavailable = () => new ApiError(new Response(null, { status: 403 }), { type: 'https://watchmy.media/problems/ai-unavailable', detail: 'Off for you.' })
const failedWith = (options: { queryKey: readonly unknown[] }, error: Error) =>
  qc.getQueryCache().build(qc, options as never).setState({ status: 'error', error, fetchStatus: 'idle', data: undefined })

describe('Settings › AI', () => {
  it('draws nothing while the server’s AI is off, or below API level 44', () => {
    person(status('off'))
    expect(draw(<AIPane first={false}/>).html).toBe('')
    person(status('server'))
    fake.session.server.apiLevel = 43
    expect(draw(<AIPane first={false}/>).html).toBe('')
  })

  it('on the server’s key: whose key, the switches nearest the picture first, the share used, and where to add a key', () => {
    person(status('server'))
    qc.setQueryData(myAIQuery.queryKey, myAI('server'))
    const { html, words } = draw(<AIPane first/>)
    expect(words).toMatch(/^On for you, using this server’s Anthropic key\./)
    expect(focusIds(html)).toEqual(['pane/ai/switch/scene', 'pane/ai/switch/recap', 'pane/ai/switch/ask', 'pane/ai/switch/tonight'])
    expect(firstFocus(html)).toBe('pane/ai/switch/scene')
    expect(words).toContain('38% of your share used')
    expect(words).toContain('Add a key of your own on the web or your phone')
    // A key is never typed on a TV: there is no field and no button for one.
    expect(html).not.toMatch(/<input|Add your key/)
  })

  it('with a refused key, says so first; kept out, says why and draws no switch', () => {
    person(status('failing'))
    qc.setQueryData(myAIQuery.queryKey, myAI('failing'))
    const failing = draw(<AIPane first={false}/>)
    expect(failing.html).toContain('role="alert"')
    expect(failing.words).toContain('Anthropic refused your key')
    expect(failing.words).toContain('Refused')
    person(status('noaccess'))
    qc.setQueryData(myAIQuery.queryKey, myAI('noaccess'))
    const kept = draw(<AIPane first={false}/>)
    expect(kept.words).toContain('Robin has turned AI features off for your account')
    expect(focusIds(kept.html)).toEqual([])
  })
})

describe('Ask in Search', () => {
  const QUESTION = 'a funny movie under two hours that nobody here has seen'
  const ask = (node?: Partial<Parameters<typeof AskResults>[0]>) =>
    draw(<AskResults question={QUESTION} onEdited={() => {}} onOpen={() => {}} onRequest={() => {}} onSearchTitles={() => {}} {...node}/>)

  it('while it reads the question: the row asked keeps focus, with lines where the answer will be and what is being done', () => {
    const { html, words } = ask()
    expect(words).toBe('Ask: a funny movie under two hours that nobody here has seen Reading your question…')
    expect(focusIds(html)).toEqual(['search/ask/go'])
    expect(html).toContain('aria-busy="true"')
    expect(html.match(/<i style="width:/g)).toHaveLength(3)
    expect(html).toContain('class="ai-doing" role="status"')
  })

  it('shows the filters it read, each one to take off, the line that AI made them, and the titles', () => {
    qc.setQueryData(askQuery(QUESTION).queryKey, askAnswer('results'))
    const { html, words } = ask()
    expect(words).toContain('Read as')
    expect(focusIds(html).filter((id) => id.startsWith('search/ask/chip/'))).toEqual(['search/ask/chip/kind', 'search/ask/chip/genres', 'search/ask/chip/length'])
    expect(words).toContain('AI turned your words into these filters.')
    expect(words).toContain('The Lighthouse Keeper’s Cat')
  })

  it('when nothing fits, offers to widen it; when it couldn’t be read, offers to ask again', () => {
    qc.setQueryData(askQuery(QUESTION).queryKey, askAnswer('none'))
    expect(focusIds(ask().html)).toContain('search/ask/widen/length')
    person(status('server'))
    qc.setQueryData(askQuery(QUESTION).queryKey, askAnswer('unclear'))
    expect(focusIds(ask().html)).toContain('search/ask/again')
  })

  it('a refused key took Ask away: says why, with no Ask again', () => {
    person(status('failing', { features: [] }))
    qc.setQueryData(askQuery(QUESTION).queryKey, askAnswer('unclear', { failure: { reason: 'key-refused', whose: 'own', providerName: 'Anthropic' } }))
    const { html, words } = ask()
    expect(words).toContain('Anthropic refused your key')
    expect(words).toContain('plain title matches for your words')
    expect(focusIds(html)).not.toContain('search/ask/again')
  })

  it('draws a refusal in place, with no server words, and says when Ask went away', () => {
    failedWith(askQuery(QUESTION), unavailable())
    const { words } = ask()
    expect(words).toContain('Couldn’t turn that into a search')
    expect(words).toContain('Ask the library isn’t on for you any more. Nothing was sent.')
    expect(words).not.toContain('Off for you.')
  })
})

describe('Recap on a show’s page', () => {
  const state = (over: Partial<RecapState>): RecapState => ({ offered: true, recap: recap('ready'), open: true, making: false, error: undefined, show: () => {}, close: () => {}, retry: () => {}, ...over })

  it('ready: the story up to the place, last time, the made-by line, and Resume focused', () => {
    const { html, words } = draw(<RecapPanel recap={state({})} resume="Resume S3 E7" onResume={() => {}}/>)
    expect(words).toContain('The story so far')
    expect(words).toContain('Up to Season 3, Episode 6')
    expect(words).toContain('Last time · Slack Water')
    expect(words).toContain('Made by AI from what the server has of the show up to S3 E6. Nothing after your place was sent. It can be wrong.')
    expect(firstFocus(html)).toBe('recap/resume')
  })

  it('a story longer than the panel: all of it in the body that scrolls, with Resume and Close in the foot under it', () => {
    const { html } = draw(<RecapPanel recap={state({ recap: longRecap() })} resume="Resume S3 E7" onResume={() => {}}/>)
    const { body, foot, footIds } = bodyAndFoot(html)
    for (const p of paragraphs(LONG_STORY)) expect(body).toContain(p)
    expect(body).toContain('Tobias took the night run in her place, and came back without the logbook.')
    expect(body).toContain('Made by AI')
    expect(foot).not.toContain('Maren')
    expect(footIds).toEqual(['recap/resume', 'recap/close'])
    expect(firstFocus(html)).toBe('recap/resume')
    // Nothing cuts it: no line limit, and the body is the panel's own read area.
    expect(html).not.toContain('line-clamp')
  })

  it('while it is made, lines where the story will be and what is read; when it failed, says why with Try again focused', () => {
    const making = draw(<RecapPanel recap={state({ recap: recap('making'), making: true })} resume="Resume S3 E7" onResume={() => {}}/>)
    expect(making.html).toContain('aria-busy="true"')
    expect(making.html.match(/<i style="width:/g)).toHaveLength(4)
    expect(making.words).toContain('Made once, the first time anyone asks at this episode.')
    expect(making.words).not.toContain(STILL_WORKING)
    expect(firstFocus(making.html)).toBe('recap/resume')
    const failed = draw(<RecapPanel recap={state({ recap: recap('failed') })} resume="Resume S3 E7" onResume={() => {}}/>)
    expect(failed.words).toContain('Anthropic')
    expect(firstFocus(failed.html)).toBe('recap/again')
    const gone = draw(<RecapPanel recap={state({ error: unavailable() })} resume="Resume S3 E7" onResume={() => {}}/>)
    expect(gone.words).toContain('Recap isn’t on for you any more. Nothing was sent.')
    expect(focusIds(gone.html)).not.toContain('recap/again')
  })
})

describe('Tonight’s offer on Home', () => {
  it('says what it does and sends, with Turn on Tonight and Not now', () => {
    person(status('server'))
    const offer = row({ id: 'tonight', style: 'offer', title: 'Tonight', items: undefined, tonight: tonightRow('offer') })
    const words = draw(<TonightOfferWords row={offer}/>).words
    expect(words).toContain('Tonight · not turned on')
    expect(words).toContain('150')
    const { html } = draw(<TonightOfferRow row={offer}/>)
    expect(focusIds(html)).toEqual(['row/tonight/on', 'row/tonight/off'])
    expect(draw(<TonightOfferRow row={offer}/>).words).toContain('Turn on Tonight Not now')
  })
})

describe('questions while watching', () => {
  const asked = (over: Partial<SceneAsk> = {}): SceneAsk => ({ question: 'who', positionMs: 1_420_000, n: 0, ...over })
  const panel = (ask: SceneAsk, answer?: SceneAnswer) => {
    person(status('server'))
    if (answer) qc.setQueryData(sceneQuery(12, ask, {}).queryKey, answer)
    return draw(<ScenePanel fileId={12} ask={ask} episodeId={306} onAsk={() => {}} onAgain={() => {}} onResume={() => {}} onClose={() => {}} onKey={() => false}/>)
  }

  const icon = (o: Partial<Parameters<typeof SceneIcon>[0]> = {}) =>
    draw(<SceneIcon out={false} iconFocused={false} questionFocused={false} onAsk={() => {}} onIcon={() => {}} {...o}/>)

  it('folds the questions into one icon at the top: the spark alone, named, and the hint under the controls says the same', () => {
    const folded = icon()
    expect(focusIds(folded.html)).toEqual(['sceneIcon'])
    expect(folded.words).toBe('')
    expect(folded.html).toContain('aria-label="Ask about this moment"')
    expect(folded.html).toContain('aria-expanded="false"')
    expect(folded.html).toContain('pl-btn--round')
    expect(folded.html.match(/<svg/g)).toHaveLength(1)
    const up = draw(<SceneUpHint/>)
    expect(up.words).toBe('Ask about this moment')
    expect(up.html).toContain('aria-label="Up"')
  })

  it('out: the icon’s name beside it, then the three questions, and the keys only while one has focus', () => {
    const out = icon({ out: true })
    expect(focusIds(out.html)).toEqual(['sceneIcon', 'scene/who', 'scene/happened', 'scene/missed'])
    expect(out.words).toBe('Ask about this moment Who is in this scene? What just happened? What have I missed?')
    expect(out.html).toContain('aria-expanded="true"')
    // The spark is the icon's alone now.
    expect(out.html.match(/<svg/g)).toHaveLength(1)
    const focused = icon({ out: true, questionFocused: true })
    expect(focused.words).toContain('OK Ask. The picture pauses while you read. Back to the controls')
    // ▼ and the remote's Return both fold them.
    expect([...focused.html.matchAll(/aria-label="(Down|Return)"/g)].map((m) => m[1])).toEqual(['Down', 'Return'])
  })

  it('LG’s pointer resting on the icon: it widens to hold its name, and the name isn’t drawn twice', () => {
    const rest = icon({ out: true, iconFocused: true })
    expect(rest.html).not.toContain('pl-btn--round')
    expect(rest.words).toBe('Ask about this moment Who is in this scene? What just happened? What have I missed?')
    expect(rest.words).not.toContain('Back to the controls')
  })

  it('while it asks: the frame to come, lines where the answer will be, what it reads, Resume focused, and what Back does', () => {
    const { html, words } = panel(asked())
    expect(words).toContain('Looking at this frame, the subtitles up to 23:40 and the cast. Paused while you wait.')
    expect(words).not.toContain(STILL_WORKING)
    expect(html).toContain('class="ai-frame"')
    expect(html).toContain('aria-busy="true"')
    // Three lines beside the frame, then three for each of two people to come.
    expect(html.match(/<i style="width:/g)).toHaveLength(9)
    expect(focusIds(html)).toEqual(['answer/resume'])
    expect(firstFocus(html)).toBe('answer/resume')
    expect(words).toMatch(/Resume .*Stops waiting and plays on$/)
  })

  it('Back while it asks stops waiting and plays on; once answered, it closes the answer and stays paused', () => {
    const resume = vi.fn()
    const close = vi.fn()
    const at = (answer?: SceneAnswer) => {
      person(status('server'))
      if (answer) qc.setQueryData(sceneQuery(12, asked(), {}).queryKey, answer)
      draw(<ScenePanel fileId={12} ask={asked()} onAsk={() => {}} onAgain={() => {}} onResume={resume} onClose={close} onKey={() => false}/>)
      fake.panelClose?.()
    }
    at()
    expect(resume).toHaveBeenCalledOnce()
    expect(close).not.toHaveBeenCalled()
    at(sceneAnswer('answer'))
    expect(close).toHaveBeenCalledOnce()
    expect(resume).toHaveBeenCalledOnce()
    expect(panel(asked(), sceneAnswer('answer')).words).not.toContain('Stops waiting and plays on')
  })

  it('says it is still working once the wait has run long', () => {
    expect(draw(<Waiting line="Reading your question…" lines={[60, 90]}/>).words).toBe('Reading your question…')
    expect(draw(<Waiting line="Reading your question…" lines={[60, 90]} startSlow/>).words).toBe(`Reading your question… ${STILL_WORKING}`)
  })

  it('who: the frame with the numbers, the scene, each person’s story before what picks them out, the made-by line, Resume and the next question', () => {
    const scene = 'Maren is checking her father’s logbook against the tide tables when Tobias comes in from the quay.'
    const { html, words } = panel(asked(), sceneAnswer('answer', { text: scene }))
    expect(html).toContain('src="https://media.test/api/files/12/frames/1420000.jpg?access_token=m"')
    const place = (part: string) => {
      const i = words.indexOf(part)
      expect(i, part).toBeGreaterThan(-1)
      return i
    }
    // The scene beside the frame, then each person: name, why they are here, then what picks them out, smaller.
    expect(place(scene)).toBeLessThan(place('Maren Voss · Ines Calder'))
    expect(place('Maren Voss · Ines Calder')).toBeLessThan(place('The harbour pilot.'))
    expect(place('The harbour pilot.')).toBeLessThan(place('The woman in the yellow oilskin at the chart table. Tobias called her by name a moment ago.'))
    expect(html).toContain('<p class="ai-who__story">The harbour pilot.</p><p class="ai-who__how">The woman in the yellow oilskin')
    // Someone with no story still has what picks them out, at the story's size.
    expect(html).toContain('<p class="ai-who__how ai-who__how--alone">The man by the door with the radio. Named in the subtitles at 22:51.</p>')
    expect(words).toContain('Made by AI from this frame, the subtitles up to 23:40, 6 earlier episodes’ summaries and the cast list. Nothing after this moment was sent. It can be wrong.')
    expect(focusIds(html)).toEqual(['answer/resume', 'answer/happened'])
    expect(firstFocus(html)).toBe('answer/resume')
  })

  it('an answer longer than the panel: all of it in the body that scrolls, with Resume and the next question in the foot under it', () => {
    const { html } = panel(asked({ question: 'happened' }), longSceneAnswer())
    const { body, foot, footIds } = bodyAndFoot(html)
    for (const p of paragraphs(LONG_SCENE)) expect(body).toContain(p)
    expect(foot).not.toContain('Tobias')
    expect(foot).toContain('Made by AI')
    expect(footIds).toEqual(['answer/resume', 'answer/who'])
    expect(firstFocus(html)).toBe('answer/resume')
    // The words keep their paragraphs.
    expect(html).toContain('ai-panel__text--lines')
  })

  it('who, answered without naming anyone: the words, not an empty list', () => {
    const { words } = panel(asked(), sceneAnswer('answer', { people: [], text: 'Nobody is on screen: only the empty harbour at night.' }))
    expect(words).toContain('Nobody is on screen: only the empty harbour at night.')
  })

  it('unsure: its first sentence in bold, why it had less to go on, and the cast', () => {
    const { html, words } = panel(asked(), sceneAnswer('unsure'))
    expect(html).toContain('<b>Two people are in the shot, and I can’t tell you which characters they are.</b>')
    expect(words).toContain('Less to go on for this file')
    expect(words).toContain('In this episode Ines Calder as Maren Voss · Okon Bassey as Tobias Voss')
  })

  it('at the limit: until when, and the own-key line with no button for a key', () => {
    const { html, words } = panel(asked(), sceneAnswer('failed', { failure: { reason: 'limit', whose: 'server', until: '2027-01-01T00:00:00Z' } }))
    expect(words).toContain('Answers are paused until')
    expect(words).toContain('Add one in Settings › You › AI, on the web or your phone.')
    expect(focusIds(html)).toEqual(['answer/resume'])
  })

  it('failed: the server’s whole sentences, the place kept, and Ask again', () => {
    const { html, words } = panel(asked(), sceneAnswer('failed', { failure: { reason: 'provider', providerName: 'Anthropic', detail: 'Anthropic is busy. Try again in a minute.' } }))
    expect(words).toContain('Couldn’t get an answer')
    expect(words).toContain('Anthropic is busy. Try again in a minute. Your place is kept at 23:40.')
    // The line over the paused picture names the same moment as the answer.
    expect(words).toMatch(/^Paused at 23:40 /)
    expect(focusIds(html)).toEqual(['answer/resume', 'answer/again'])
  })

  it('taken away: says so, asks nothing again, and keeps Resume', () => {
    person(status('server'))
    failedWith(sceneQuery(12, asked(), {}), unavailable())
    const { html, words } = draw(<ScenePanel fileId={12} ask={asked()} onAsk={() => {}} onAgain={() => {}} onResume={() => {}} onClose={() => {}} onKey={() => false}/>)
    expect(words).toContain('Questions while watching aren’t on for you any more. Nothing was sent.')
    expect(focusIds(html)).toEqual(['answer/resume'])
  })
})
