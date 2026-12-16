// Stand-in replies for the AI features, for tests and for looking at the
// pages before a server answers them. Everyone and everything here is made
// up: the household, the titles, the keys' last four characters.

import type {
  AIFeatureStatus, AIKey, AIModel, AIMySwitch, AIPerson, AIStatus, AIStatusKey, AskAnswer, FindMatchesEstimate, MatchChangeList, MatchCheckList, MatchProposal, MatchRun, MyAI, PlayLog, SceneAnswer, ServerAI, ShowRecap, TonightRow,
} from '../../api/ai'
import type { components } from '../../api/schema'

export const NOW = new Date('2026-12-11T20:00:00Z')
const MONTH_ENDS = '2027-01-01T00:00:00Z'

export const MODELS: AIModel[] = [
  { id: 'model-large', name: 'Model Large 2', note: 'Best answers. Costs the most a question.', pictures: true, forms: true, suggested: true },
  { id: 'model-small', name: 'Model Small 2', note: 'Quicker, and about half the price a question.', pictures: true, forms: true, suggested: false },
  { id: 'model-text', name: 'Model Text 1', pictures: false, forms: true, suggested: false },
]

const statusKey = (whose: 'own' | 'server') => ({ whose, provider: 'anthropic', providerName: 'Anthropic', model: 'model-large', modelName: 'Model Large 2', pictures: true })

export const features = (over: Partial<Record<string, Partial<AIFeatureStatus>>> = {}, admin = false): AIFeatureStatus[] =>
  ['match', 'explain', 'ask', 'recap', 'scene', 'tonight'].map((feature) => ({
    feature,
    available: feature === 'match' || feature === 'explain' ? admin : feature !== 'tonight',
    ...(feature === 'tonight' ? { reason: 'turned-off' } : (feature === 'match' || feature === 'explain') && !admin ? { reason: 'admin-only' } : {}),
    ...over[feature],
  }))

export function status(state: string, over: Partial<AIStatus> = {}): AIStatus {
  return {
    state,
    admin: 'Robin',
    features: state === 'off' || state === 'noaccess' || state === 'none' ? features({}).map((f) => ({ ...f, available: false, reason: state === 'off' ? 'off' : state === 'none' ? 'no-key' : 'no-access' })) : features(),
    ...(state === 'own' || state === 'failing' ? { key: statusKey('own') } : state === 'server' ? { key: statusKey('server'), share: { usedPercent: 38, until: MONTH_ENDS } } : {}),
    ...over,
  }
}

export const switches = (tonight = false): AIMySwitch[] => [
  { feature: 'ask', on: true, sends: 'your question, and this server’s genres and ratings', notSent: 'titles or what you watched' },
  { feature: 'recap', on: true, sends: 'the show’s episode summaries up to where you are', notSent: 'anything you haven’t watched' },
  { feature: 'scene', on: true, sends: 'the subtitles around that moment, the cast list, and a still of the picture', notSent: 'the video or its sound' },
  { feature: 'tonight', on: tonight, sends: 'what you watched lately, and titles you haven’t seen', notSent: 'your name or anyone else’s watching' },
]

export const ownKey = (over: Partial<AIKey> = {}): AIKey => ({
  provider: 'anthropic',
  providerName: 'Anthropic',
  model: 'model-large',
  modelName: 'Model Large 2',
  pictures: true,
  forms: true,
  last4: 'Wq3e',
  addedAt: '2026-12-02T12:00:00Z',
  lastUsedAt: '2026-12-11T19:12:00Z',
  state: 'working',
  ...over,
})

/** Settings › You › AI in each state. */
export function myAI(state: 'own' | 'failing' | 'server' | 'none' | 'off' | 'noaccess', over: Partial<MyAI> = {}): MyAI {
  const base: MyAI = { ...status(state), ownKeysAllowed: state !== 'off' && state !== 'noaccess', serverKey: state === 'server', switches: state === 'off' || state === 'noaccess' ? [] : switches() }
  if (state === 'own')
    return {
      ...base,
      ownKey: ownKey(),
      use: {
        month: '2026-12',
        features: [
          { feature: 'ask', times: 14, tokens: 41_200, costUsd: 0.31 },
          { feature: 'recap', times: 3, tokens: 52_800, costUsd: 0.4 },
          { feature: 'scene', times: 6, tokens: 88_100, costUsd: 0.6 },
        ],
        total: { times: 23, tokens: 182_100, costUsd: 1.31 },
      },
      ...over,
    }
  if (state === 'failing') return { ...base, ownKey: ownKey({ state: 'refused', refusal: 'refused', refusedAt: '2026-12-11T19:40:00Z' }), use: { month: '2026-12', features: [], total: { times: 0, tokens: 0 } }, ...over }
  return { ...base, ...over }
}

export const people = (): AIPerson[] => [
  { id: 1, name: 'Robin', isAdmin: true, limited: false, access: 'server', ownKey: false, share: { usedPercent: 0, until: MONTH_ENDS } },
  { id: 2, name: 'Sam', isAdmin: false, limited: false, access: 'server', ownKey: false, share: { usedPercent: 38, until: MONTH_ENDS } },
  { id: 3, name: 'Jo', isAdmin: false, limited: false, access: 'own', ownKey: true },
  { id: 4, name: 'Alex', isAdmin: false, limited: true, access: 'none', ownKey: false },
]

const featureSwitches = (on: boolean) =>
  [
    { feature: 'match', admins: true, sends: 'file and folder names, file dates and lengths, TMDB’s candidates and episode lists', notSent: 'the files themselves, or anything about who watches' },
    { feature: 'explain', admins: true, sends: 'that play’s log lines and the file’s technical details', notSent: 'who was watching, or any address' },
    { feature: 'ask', admins: false, sends: 'the question, and this server’s genres and ratings', notSent: 'titles or what anyone watched' },
    { feature: 'recap', admins: false, sends: 'episode summaries up to where the person is', notSent: 'anything they haven’t watched' },
    { feature: 'scene', admins: false, sends: 'subtitles around the moment, the cast list, a still of the picture', notSent: 'the video or its sound' },
    { feature: 'tonight', admins: false, sends: 'what the person watched lately, and titles they haven’t seen', notSent: 'their name or anyone else’s watching' },
  ].map((f) => ({ ...f, on }))

/** Settings › Server › AI: off (as turning on would start), on, on with no server key, or at the limit. */
export function serverAI(state: 'off' | 'on' | 'nokey' | 'limit', over: Partial<ServerAI> = {}): ServerAI {
  const on = state !== 'off'
  const limit = state === 'limit'
  return {
    on,
    ...(on ? { turnedOnAt: '2026-12-01T18:00:00Z' } : {}),
    features: featureSwitches(on).map((f) => (on ? f : { ...f, on: f.feature !== 'tonight' })),
    kept: { ownKeys: on ? 1 : 0, recaps: on ? 4 : 0 },
    ...(on && state !== 'nokey' ? { key: ownKey({ last4: 'p9Kd', addedAt: '2026-12-01T12:00:00Z' }) } : {}),
    limit: {
      monthlyTokens: 5_000_000,
      monthlyCostUsd: 30,
      sharePercent: 20,
      until: MONTH_ENDS,
      usedTokens: limit ? 5_000_000 : on ? 1_840_000 : 0,
      usedCostUsd: limit ? 30 : on ? 11.04 : 0,
      ...(limit ? { reachedAt: '2026-12-10T21:00:00Z' } : {}),
    },
    ownKeysAllowed: true,
    people: people(),
    unmatchedFiles: 12,
    use: {
      month: '2026-12',
      people: on
        ? [
            { id: 1, name: 'Robin', features: [], runs: { feature: 'match', times: 2, tokens: 920_000, costUsd: 5.52 }, other: { times: 9, tokens: 120_000, costUsd: 0.72 } },
            { id: 2, name: 'Sam', features: [], other: { times: 31, tokens: 800_000, costUsd: 4.8 }, share: { usedPercent: 80, until: MONTH_ENDS } },
          ]
        : [],
      total: on ? { times: 42, tokens: 1_840_000, costUsd: 11.04 } : { times: 0, tokens: 0 },
    },
    ...over,
  }
}

// Fix matches, Check matches and Changes.

const serverKey: AIStatusKey = { provider: 'anthropic', providerName: 'Anthropic', model: 'model-large-2', modelName: 'Model Large 2', pictures: true, whose: 'server' }

export const estimate = (over: Partial<FindMatchesEstimate> = {}): FindMatchesEstimate => ({
  files: 38,
  groups: 9,
  sends: 'file and folder names, file dates and lengths, and TMDB’s candidates and episode lists',
  notSent: 'who watched what',
  tokensLow: 60_000,
  tokensHigh: 90_000,
  costLowUsd: 0.4,
  costHighUsd: 0.6,
  key: serverKey,
  ...over,
})

export const proposals = (): MatchProposal[] => [
  {
    id: 11,
    runId: 7,
    kind: 'season',
    verdict: 'ready',
    state: 'open',
    headline: 'Harbor Lights, Season 4 is Harbor Lights: Low Tide, Season 1',
    folder: 'TV/Harbor Lights/Season 04',
    files: 8,
    fileIds: [101, 102, 103, 104, 105, 106, 107, 108],
    from: { kind: 'unmatched', words: 'Harbor Lights, Season 4' },
    fromNote: 'Not on TMDB: the show has three seasons',
    to: { kind: 'season', words: 'Harbor Lights: Low Tide, Season 1', episodeCount: 8, airedFrom: '2024-03-02', airedTo: '2024-04-20' },
    reason: 'The files are dated 2024, after Harbor Lights ended, and the spin-off’s first season has eight episodes with these titles.',
    checks: [
      { check: 'candidate', result: 'pass', words: 'On TMDB’s list' },
      { check: 'free', result: 'pass', words: 'No other file there' },
      { check: 'title', result: 'pass', words: 'Titles agree · 8 of 8', passed: 8, of: 8 },
      { check: 'date', result: 'pass', words: 'Dates fit' },
    ],
    remember: true,
  },
  {
    id: 12,
    runId: 7,
    kind: 'episodes',
    verdict: 'look',
    state: 'open',
    headline: 'Westward Signals, Season 4 starts at Episode 7',
    folder: 'TV/Westward Signals/Season 04',
    files: 6,
    fileIds: [201, 202, 203, 204, 205, 206],
    from: { kind: 'episodes', words: 'Season 4, Episodes 1 to 6' },
    to: { kind: 'episodes', words: 'Season 4, Episodes 7 to 12', episodeTitle: 'Relay', airedFrom: '2025-10-04', runtimeMin: 52 },
    reason: 'The names carry the titles of Episodes 7 to 12.',
    leaves: 'Episodes 1 to 6 would have no file.',
    checks: [
      { check: 'candidate', result: 'pass', words: 'On TMDB’s list' },
      { check: 'free', result: 'fail', words: 'Episode 7 has a file' },
      { check: 'title', result: 'pass', words: 'Titles agree · 6 of 6', passed: 6, of: 6 },
    ],
    remember: false,
  },
  {
    id: 13,
    runId: 7,
    kind: 'file',
    verdict: 'unsure',
    state: 'open',
    headline: 'Saltmarsh - Behind the Tide.mkv',
    folder: 'TV/Saltmarsh/Extras',
    files: 1,
    fileIds: [301],
    from: { kind: 'unmatched', words: 'Saltmarsh - Behind the Tide.mkv' },
    reason: 'Nothing on TMDB’s lists for Saltmarsh has this name.',
    checks: [],
    remember: false,
  },
]

export function matchRun(state: 'running' | 'done' | 'failed', over: Partial<MatchRun> = {}): MatchRun {
  return {
    id: 7,
    libraryId: 2,
    by: 'Robin',
    scope: 'unmatched',
    state,
    files: 38,
    groups: 9,
    groupsDone: state === 'running' ? 3 : 9,
    ...(state === 'running' ? { current: 'Reading Westward Signals, Season 4' } : {}),
    startedAt: '2026-12-11T19:40:00Z',
    tokens: 74_200,
    costUsd: 0.47,
    key: serverKey,
    discarded: false,
    counts: { applied: 0, dismissed: 0, ready: 1, readyFiles: 8, look: 1, lookFiles: 6, unsure: 1, unsureFiles: 1 },
    proposals: state === 'running' ? [] : proposals(),
    ...over,
  }
}

export const checks = (over: Partial<MatchCheckList> = {}): MatchCheckList => ({
  total: 12,
  running: false,
  checkedAt: '2026-12-11T18:30:00Z',
  items: [
    {
      fileId: 401,
      relativePath: 'Westward Signals/Season 04/Westward Signals - S04E01 - Relay.mkv',
      matched: { kind: 'episodes', words: 'Westward Signals · S4 E1 · “The Harbor Run”', title: 'Westward Signals', season: 4, firstEpisode: 1 },
      failures: [{ check: 'title', words: 'The name says “Relay”, which is Episode 7’s title.' }],
    },
    {
      fileId: 402,
      relativePath: 'Glass Harbor/Season 01/Glass Harbor - 1x03.mkv',
      matched: { kind: 'episodes', words: 'Glass Harbor · S1 E3 · aired 14 March 2021', title: 'Glass Harbor', season: 1, firstEpisode: 3 },
      failures: [{ check: 'date', words: 'The file is from 2 March 2021, twelve days before the episode aired.' }],
    },
  ],
  ...over,
})

export const changes = (): MatchChangeList => ({
  total: 5,
  runs: [{ id: 7, appliedAt: '2026-12-11T19:14:00Z', by: 'Robin', proposals: 5, files: 24, whose: 'server', marksFiles: 3, canUndo: true }],
  items: [
    { id: 31, libraryId: 2, runId: 7, at: '2026-12-11T19:14:00Z', by: { kind: 'proposal', name: 'Robin', userId: 1, whose: 'server' }, subject: 'Harbor Lights, Season 4', before: { kind: 'unmatched', words: 'unmatched' }, after: { kind: 'season', words: 'Harbor Lights: Low Tide, Season 1' }, files: 8, fileIds: [], marksMoved: 2, canUndo: true },
    { id: 30, libraryId: 2, at: '2026-12-10T19:00:00Z', by: { kind: 'hand', name: 'Robin', userId: 1 }, subject: 'Glass Harbor - 2x05.mkv', before: { kind: 'episodes', words: 'Season 2, Episode 6' }, after: { kind: 'episodes', words: 'Glass Harbor, Season 2, Episode 5' }, files: 1, fileIds: [], marksMoved: 1, canUndo: true },
    { id: 29, libraryId: 2, at: '2026-12-08T11:00:00Z', by: { kind: 'hand', name: 'Robin', userId: 1 }, subject: 'Copperline, Season 2', before: { kind: 'unmatched', words: 'unmatched' }, after: { kind: 'season', words: 'Copperline, Season 2' }, files: 10, fileIds: [], marksMoved: 0, canUndo: false, undoneAt: '2026-12-08T12:00:00Z', undoneBy: 'Robin' },
    { id: 28, libraryId: 2, at: '2026-12-02T09:00:00Z', by: { kind: 'scan' }, subject: 'The Lantern House, Season 2', before: { kind: 'unmatched', words: 'unmatched' }, after: { kind: 'season', words: 'Season 2' }, files: 2, fileIds: [], marksMoved: 0, canUndo: true },
  ],
})

// A play's log lines.

export function playLog(state: 'explained' | 'lines', over: Partial<PlayLog> = {}): PlayLog {
  const marked = state === 'explained'
  return {
    playId: 501,
    total: 212,
    sends: 'this play’s record, the file’s format, what the TV said it can play and the 212 log lines',
    notSent: 'addresses, folder paths or the person’s name',
    waits: [
      { positionMs: 1_390_000, waitedMs: 9_100, afterSeekMs: 1_390_000 },
      { positionMs: 1_452_000, waitedMs: 6_400, afterSeekMs: 1_390_000 },
    ],
    lines: [
      { n: 1, at: '2026-12-11T20:02:11Z', area: 'play', text: 'start S03E07 The Long Dark · Android TV · at home', marked: false },
      { n: 90, at: '2026-12-11T20:19:48Z', area: 'seek', text: 'to 23:10', marked: false },
      { n: 93, at: '2026-12-11T20:19:57Z', area: 'convert', text: 'run 2: first segment after 9.1 s (limit 6 s)', marked },
      { n: 120, at: '2026-12-11T20:21:02Z', area: 'serve', text: 'segment 361 sent 6.4 s after it was asked for', marked },
    ],
    ...(marked
      ? {
          explanation: {
            summary: 'After the jump to 23:10, the server had to start converting again from that point while two other conversions were running.',
            cause: 'Three conversions at once on this server.',
            try: 'Turn on hardware conversion in Settings › Transcoding.',
            notCause: 'The network: the play was at home.',
            lines: [93, 120],
            linesIn: 212,
            madeAt: '2026-12-11T20:40:00Z',
          },
        }
      : {}),
    ...over,
  }
}

// What viewers see.

type BrowseItem = components['schemas']['BrowseItem']

export const item = (id: number, title: string, over: Partial<BrowseItem> = {}): BrowseItem => ({
  id,
  title,
  kind: 'movie',
  libraryId: 1,
  addedAt: '2026-11-01T12:00:00Z',
  genres: [],
  hdr: false,
  isNew: false,
  overview: '',
  totalSize: 0,
  watched: false,
  ...over,
})

export function askAnswer(outcome: 'results' | 'none' | 'unclear', over: Partial<AskAnswer> = {}): AskAnswer {
  return {
    question: 'a funny movie under two hours that nobody here has seen',
    outcome,
    total: outcome === 'results' ? 2 : 0,
    items: outcome === 'results' ? [item(1, 'The Lighthouse Keeper’s Cat', { year: 1998 }), item(2, 'Ninety Fathoms', { year: 2004 })] : [],
    parts:
      outcome === 'unclear'
        ? []
        : [
            { part: 'kind', label: 'Kind', value: 'Movies' },
            { part: 'genres', label: 'Genre', value: 'Comedy' },
            { part: 'length', label: 'Length', value: 'Under 2 h' },
          ],
    ...(outcome === 'unclear' ? {} : { filter: { kind: 'movie', genres: ['Comedy'], runtimeMax: 120 } }),
    widen: outcome === 'none' ? [{ part: 'length', label: 'Any length', total: 7 }] : [],
    requestable: [],
    ...over,
  }
}

export function recap(state: ShowRecap['state'], over: Partial<ShowRecap> = {}): ShowRecap {
  return {
    state,
    summaries: 6,
    lastWatchedAt: '2026-11-19T21:00:00Z',
    upTo: { episodeId: 306, seasonNumber: 3, episodeNumber: 6, title: 'Slack Water' },
    ...(state === 'ready' ? { story: 'Maren found two channel markers moved and told no one.', lastTime: 'Tobias signed for a delivery he won’t explain.', madeAt: '2026-12-11T19:59:00Z' } : {}),
    ...(state === 'failed' ? { failure: { reason: 'provider', providerName: 'Anthropic' } } : {}),
    ...over,
  }
}

export function tonightRow(state: TonightRow['state'], over: Partial<TonightRow> = {}): TonightRow {
  return {
    state,
    sendsTitles: 150,
    sendsFinished: 30,
    ...(state === 'on' || state === 'stale' ? { day: state === 'on' ? '2026-12-11' : '2026-12-10', evening: true, pickedAt: state === 'on' ? '2026-12-11T17:00:00Z' : '2026-12-10T17:00:00Z' } : {}),
    ...(state === 'stale' ? { failure: { reason: 'provider', providerName: 'Anthropic' } } : {}),
    requestable:
      state === 'on'
        ? [{ mediaType: 'movie', tmdbId: 9001, title: 'The Quiet Shoal', year: 1987, overview: '', reason: 'Like the two sea stories you finished this month.', state: 'requestable' }]
        : [],
    ...over,
  }
}

// Questions while watching.

export function sceneAnswer(outcome: 'answer' | 'unsure' | 'failed', over: Partial<SceneAnswer> = {}): SceneAnswer {
  return {
    question: 'who',
    outcome,
    positionMs: 1_420_000,
    text: outcome === 'unsure' ? 'Two people are in the shot, and I can’t tell you which characters they are. Nobody has been named in this scene.' : '',
    ...(outcome === 'failed' ? {} : { frame: '/api/files/12/frames/1420000.jpg' }),
    frameWidth: 1280,
    frameHeight: 720,
    madeFrom: { picture: true, subtitles: outcome === 'unsure' ? 'none' : 'file', summaries: 6, cast: true, lessToGoOn: outcome === 'unsure' },
    people:
      outcome === 'answer'
        ? [
            { number: 1, character: 'Maren Voss', actor: 'Ines Calder', personId: 801, description: 'The woman in the yellow oilskin at the chart table', how: 'Tobias called her by name a moment ago', story: 'The harbour pilot.', box: { x: 0.2, y: 0.3, width: 0.2, height: 0.5 }, alsoIn: [item(3, 'Cold Harbor Road')] },
            { number: 2, character: 'Tobias Voss', actor: 'Okon Bassey', description: 'The man by the door with the radio', how: 'Named in the subtitles at 22:51', alsoIn: [] },
          ]
        : [],
    cast: outcome === 'unsure' ? [{ actor: 'Ines Calder', character: 'Maren Voss' }, { actor: 'Okon Bassey', character: 'Tobias Voss' }] : [],
    ...(outcome === 'failed' ? { failure: { reason: 'provider', providerName: 'Anthropic' } } : {}),
    ...over,
  }
}

// Answers longer than any panel they are drawn in, to check that the rest
// can be read and the panel's actions stay where they are. The TV's fakes
// give them with ?fakes=ailong.

/** What just happened, at length: six paragraphs. */
export const LONG_SCENE = [
  'Tobias came in from the quay while Maren was checking their father’s logbook against the tide tables. He asked whether she had been out to the channel, and she said only that the tables don’t match the notes.',
  'He picked up the logbook and turned to the week the markers were moved. Three pages are missing there, cut close to the spine, and he asked her who else has had the key to the office since the funeral.',
  'Maren told him the harbourmaster had it for a month, and that the dredging company’s surveyor came with him twice. Tobias said nothing to that, and put the book back on the chart table face down.',
  'She asked him about the delivery he signed for on the night of the storm. He said it was engine parts for the ferry, and that the paperwork is with the company. She pointed out that the ferry was in dry dock that week.',
  'The radio on the wall came on then: a boat calling the harbour office by its old name, which nobody has used since their father retired. Both of them looked at it, and neither answered.',
  'When it went quiet, Tobias said he would take the night pilotage himself, so she can rest. Maren said she would rather go, and that she wants to see the markers in the dark. The scene ends with her taking her oilskin from the hook.',
].join('\n\n')

/** The story so far, at length. */
export const LONG_STORY = [
  'Maren Voss came home to pilot ships through the harbour her father ran for thirty years, and found that his logbooks don’t match the tide tables. The first season follows her through a winter of storms, learning the channel again and the people who work it.',
  'Her brother Tobias stayed when she left, and he runs the ferry their father bought the year she was born. He is the one everyone in town trusts, and the one who signed for a delivery he still won’t explain.',
  'In the second season the dredging company arrived to build the town a new quay, paid for by contracts nobody has read. Its surveyor, Edda Rask, has been seen at the harbour office after dark, and three pages are missing from the logbook for the week she came.',
  'This season opened with two channel markers moved a boat’s width east, which nearly put a coaster on the bar. Maren found it on a night run and told no one. The harbourmaster has stopped answering his radio after dark, and the coastguard has asked twice why the markers were reset.',
  'Tobias and Maren have argued about the quay since the first episode. He thinks it will keep the town alive; she thinks it is being built over something their father wanted left alone.',
].join('\n\n')

/** A question in the player whose answer runs past the panel. */
export const longSceneAnswer = (over: Partial<SceneAnswer> = {}): SceneAnswer =>
  sceneAnswer('answer', { question: 'happened', text: LONG_SCENE, people: [], ...over })

/** A story so far that runs past the panel. */
export const longRecap = (over: Partial<ShowRecap> = {}): ShowRecap =>
  recap('ready', {
    story: LONG_STORY,
    lastTime: 'Maren found the markers moved a boat’s width east, and chose not to report it until she knows who was on the water that night. Tobias took the night run in her place, and came back without the logbook.',
    ...over,
  })
