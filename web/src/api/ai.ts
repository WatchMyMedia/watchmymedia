import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

// The AI features' calls and their query options, from API level 44: the
// person's key and switches, the server's, matching, a play's log, Recap,
// Ask the library, Tonight and questions while watching. Every key starts
// with 'ai', so one change of key or switch refetches all of them, except
// the answers that cost a call each (Ask, questions while watching): those
// are 'static', which no invalidation refetches.
//
// Nothing here imports the browser, so the TV app can read it too.

type S = components['schemas']
export type AIStatus = S['AIStatus']
export type AIFeatureStatus = S['AIFeatureStatus']
export type AIStatusKey = S['AIStatusKey']
export type AIFailure = S['AIFailure']
export type AIKey = S['AIKey']
export type AIKeyCheck = S['AIKeyCheck']
export type AIModel = S['AIModel']
export type AIMySwitch = S['AIMySwitch']
export type AIUse = S['AIUse']
export type AIUseRow = S['AIUseRow']
export type AIShare = S['AIShare']
export type MyAI = S['MyAI']
export type ServerAI = S['ServerAI']
export type AIPerson = S['AIPerson']
export type AIPersonUse = S['AIPersonUse']
export type AIFeatureSwitch = S['AIFeatureSwitch']
export type AILimit = S['AILimit']
export type TurnOnAIBody = S['TurnOnAIInputBody']
export type ServerAIKeyBody = S['ServerAIKeyBody']
export type ServerAIKeyWithModel = S['ServerAIKeyWithModel']
export type MatchTarget = S['MatchTarget']
export type MatchProposal = S['MatchProposal']
export type MatchRun = S['MatchRun']
export type MatchApplied = S['MatchApplied']
export type MatchChange = S['MatchChange']
export type MatchChangeList = S['MatchChangeList']
export type MatchRunSummary = S['MatchRunSummary']
export type MatchCheckFile = S['MatchCheckFile']
export type MatchCheckList = S['MatchCheckList']
export type MatchUndo = S['MatchUndo']
export type FindMatchesEstimate = S['FindMatchesEstimate']
export type FindMatchesScope = S['FindMatchesScope']
export type PlayLog = S['PlayLog']
export type PlayLogLine = S['PlayLogLine']
export type PlayExplanation = S['PlayExplanation']
export type PlayExplained = S['PlayExplained']
export type ShowRecap = S['ShowRecap']
export type AskAnswer = S['AskAnswer']
export type AskFilter = S['AskFilter']
export type AskPart = S['AskPart']
export type Tonight = S['Tonight']
export type TonightRow = S['TonightRow']
export type TonightAsk = S['TonightAsk']
export type SceneAnswer = S['SceneAnswer']
export type ScenePerson = S['ScenePerson']
export type SceneQuestion = S['AskAboutSceneInputBody']['question']
export type Provider = S['AIKeyBody']['provider']
export type ServerProvider = S['ServerAIKeyBody']['provider']
export type Access = S['AIPerson']['access']

/** Every AI query's key starts here. */
export const AI_KEY = ['ai'] as const

/** What the signed-in person has: each feature, and the key in use for them. */
export const aiStatusQuery = queryOptions({
  queryKey: ['ai', 'status'],
  queryFn: async () => unwrap(await api.GET('/api/ai')),
})

/** Settings › You › AI: the person's key, switches and use. */
export const myAIQuery = queryOptions({
  queryKey: ['ai', 'me'],
  queryFn: async () => unwrap(await api.GET('/api/me/ai')),
})

export async function updateMyAI(switches: Record<string, boolean>) {
  return unwrap(await api.PUT('/api/me/ai', { body: { switches } }))
}

export async function checkMyAIKey(provider: Provider, key: string) {
  return unwrap(await api.POST('/api/me/ai/key/check', { body: { provider, key } }))
}

export async function saveMyAIKey(provider: Provider, key: string, model: string) {
  return unwrap(await api.PUT('/api/me/ai/key', { body: { provider, key, model } }))
}

export const myAIKeyModelsQuery = queryOptions({
  queryKey: ['ai', 'me', 'models'],
  queryFn: async () => unwrap(await api.GET('/api/me/ai/key/models')),
})

export async function setMyAIKeyModel(model: string) {
  return unwrap(await api.PUT('/api/me/ai/key/model', { body: { model } }))
}

export async function recheckMyAIKey() {
  return unwrap(await api.POST('/api/me/ai/key/recheck'))
}

export async function removeMyAIKey() {
  return unwrap(await api.DELETE('/api/me/ai/key'))
}

/** Settings › Server › AI, for admins. */
export const serverAIQuery = queryOptions({
  queryKey: ['ai', 'server'],
  queryFn: async () => unwrap(await api.GET('/api/settings/ai')),
})

export async function turnOnAI(body: TurnOnAIBody) {
  return unwrap(await api.POST('/api/settings/ai/on', { body }))
}

export async function turnOffAI() {
  return unwrap(await api.POST('/api/settings/ai/off'))
}

export async function updateServerAI(body: S['UpdateServerAIInputBody']) {
  return unwrap(await api.PUT('/api/settings/ai', { body }))
}

export async function checkServerAIKey(body: ServerAIKeyBody) {
  return unwrap(await api.POST('/api/settings/ai/key/check', { body }))
}

export async function saveServerAIKey(body: ServerAIKeyWithModel) {
  return unwrap(await api.PUT('/api/settings/ai/key', { body }))
}

export const serverAIKeyModelsQuery = queryOptions({
  queryKey: ['ai', 'server', 'models'],
  queryFn: async () => unwrap(await api.GET('/api/settings/ai/key/models')),
})

export async function setServerAIKeyModel(model: string) {
  return unwrap(await api.PUT('/api/settings/ai/key/model', { body: { model } }))
}

export async function recheckServerAIKey() {
  return unwrap(await api.POST('/api/settings/ai/key/recheck'))
}

export async function removeServerAIKey() {
  return unwrap(await api.DELETE('/api/settings/ai/key'))
}

export async function setUserAI(id: number, access: Access) {
  return unwrap(await api.PUT('/api/users/{id}/ai', { params: { path: { id } }, body: { access } }))
}

// Matching, for admins.

export const matchChangesQuery = (libraryId: number) =>
  queryOptions({
    queryKey: ['ai', 'match-changes', libraryId],
    queryFn: async () => unwrap(await api.GET('/api/libraries/{id}/match-changes', { params: { path: { id: libraryId }, query: { limit: 100 } } })),
  })

export async function undoMatchChange(id: number) {
  return unwrap(await api.POST('/api/match-changes/{id}/undo', { params: { path: { id } } }))
}

export async function undoMatchRun(id: number) {
  return unwrap(await api.POST('/api/match-runs/{id}/undo', { params: { path: { id } } }))
}

export const matchChecksQuery = (libraryId: number) =>
  queryOptions({
    queryKey: ['ai', 'match-checks', libraryId],
    queryFn: async () => unwrap(await api.GET('/api/libraries/{id}/match-checks', { params: { path: { id: libraryId } } })),
  })

export async function runMatchChecks(libraryId: number) {
  return unwrap(await api.POST('/api/libraries/{id}/match-checks', { params: { path: { id: libraryId } } }))
}

export async function acceptFileMatch(fileId: number) {
  return unwrap(await api.POST('/api/files/{id}/match/accept', { params: { path: { id: fileId } } }))
}

export const findMatchesEstimateQuery = (libraryId: number, scope: FindMatchesScope) =>
  queryOptions({
    queryKey: ['ai', 'find-matches', libraryId, 'estimate', scope],
    queryFn: async () => unwrap(await api.POST('/api/libraries/{id}/find-matches/estimate', { params: { path: { id: libraryId } }, body: scope })),
  })

export const findMatchesQuery = (libraryId: number) =>
  queryOptions({
    queryKey: ['ai', 'find-matches', libraryId],
    queryFn: async () => unwrap(await api.GET('/api/libraries/{id}/find-matches', { params: { path: { id: libraryId } } })),
  })

export async function startFindMatches(libraryId: number, scope: FindMatchesScope) {
  return unwrap(await api.POST('/api/libraries/{id}/find-matches', { params: { path: { id: libraryId } }, body: scope }))
}

export async function stopFindMatches(runId: number) {
  return unwrap(await api.POST('/api/match-runs/{id}/stop', { params: { path: { id: runId } } }))
}

export async function applyMatchProposal(id: number, anyway = false) {
  return unwrap(await api.POST('/api/match-proposals/{id}/apply', { params: { path: { id } }, body: anyway ? { anyway } : {} }))
}

export async function applyReadyMatchProposals(runId: number) {
  return unwrap(await api.POST('/api/match-runs/{id}/apply-ready', { params: { path: { id: runId } } }))
}

export async function dismissMatchProposal(id: number) {
  return unwrap(await api.POST('/api/match-proposals/{id}/dismiss', { params: { path: { id } } }))
}

export async function discardMatchProposals(runId: number) {
  return unwrap(await api.POST('/api/match-runs/{id}/discard', { params: { path: { id: runId } } }))
}

// A play's log and its explanation, for admins.

export const playLogQuery = (playId: number, all: boolean) =>
  queryOptions({
    queryKey: ['ai', 'play-log', playId, all],
    queryFn: async () => unwrap(await api.GET('/api/history/plays/{id}/log', { params: { path: { id: playId }, query: all ? { all } : {} } })),
  })

export async function explainPlay(playId: number) {
  return unwrap(await api.POST('/api/history/plays/{id}/explain', { params: { path: { id: playId } } }))
}

// What viewers see.

export const showRecapQuery = (showId: number, language?: string) =>
  queryOptions({
    queryKey: ['ai', 'recap', showId, language ?? ''],
    queryFn: async () => unwrap(await api.GET('/api/shows/{id}/recap', { params: { path: { id: showId }, query: language ? { language } : {} } })),
  })

export async function makeShowRecap(showId: number, language?: string) {
  return unwrap(await api.POST('/api/shows/{id}/recap', { params: { path: { id: showId }, query: language ? { language } : {} } }))
}

export async function reportShowRecap(showId: number, kind: 'spoiler' | 'mistake', note?: string, language?: string) {
  return unwrap(await api.POST('/api/shows/{id}/recap/report', { params: { path: { id: showId } }, body: { kind, ...(note ? { note } : {}), ...(language ? { language } : {}) } }))
}

/** How many titles Ask shows at once. */
export const ASK_LIMIT = 24

export const askQuery = (question: string, language?: string) =>
  queryOptions({
    queryKey: ['ai', 'ask', question, language ?? ''],
    queryFn: async () => unwrap(await api.POST('/api/ask', { body: { question, limit: ASK_LIMIT, ...(language ? { language } : {}) } })),
    // An answer costs a call: asked once for these words, and never again
    // because an event or a reconnect refetched everything.
    staleTime: 'static',
  })

export async function filterLibrary(filter: AskFilter, question: string, language?: string) {
  return unwrap(await api.POST('/api/ask/filter', { body: { filter, limit: ASK_LIMIT, ...(question ? { question } : {}), ...(language ? { language } : {}) } }))
}

export const tonightQuery = queryOptions({
  queryKey: ['ai', 'tonight'],
  queryFn: async () => unwrap(await api.GET('/api/me/tonight')),
})

export async function setTonight(on: boolean) {
  return unwrap(await api.PUT('/api/me/tonight', { body: { on } }))
}

export async function askAboutScene(fileId: number, body: S['AskAboutSceneInputBody']) {
  return unwrap(await api.POST('/api/files/{id}/questions', { params: { path: { id: fileId } }, body }))
}

/** A question asked at a moment in the player; n counts Ask again. */
export type SceneAsk = { question: SceneQuestion; text?: string; positionMs: number; n: number }

/** Questions asked within the same three seconds are about one moment. */
export const SCENE_MOMENT_MS = 3_000
/** How long an answer is kept once its sheet closes. */
export const SCENE_KEPT_MS = 30 * 60_000

export const sceneMoment = (positionMs: number) => Math.floor(positionMs / SCENE_MOMENT_MS)

/**
 * One question at one moment, asked once: an answer costs a call, so the same
 * question at the same moment shows the answer kept for it for half an hour
 * after its sheet closes. Only Ask again's count (n) asks anew.
 */
export const sceneQuery = (fileId: number, ask: SceneAsk, extra: { episodeId?: number; subtitleLanguage?: string }) =>
  queryOptions({
    queryKey: ['ai', 'scene', fileId, sceneMoment(ask.positionMs), ask.question, ask.text ?? '', ask.n],
    queryFn: () =>
      askAboutScene(fileId, {
        question: ask.question,
        text: ask.question === 'own' ? ask.text : undefined,
        positionMs: Math.round(ask.positionMs),
        episodeId: extra.episodeId,
        subtitleLanguage: extra.subtitleLanguage,
      }),
    staleTime: 'static',
    gcTime: SCENE_KEPT_MS,
    retry: false,
  })

/**
 * The n to ask a question with: that of the last try at this question at this
 * moment while it is kept, asked or still asking, so asking again shows it and
 * calls nothing; one past it after Ask again (again), or when it failed, which
 * cost no answer.
 */
export function sceneAskCount(qc: QueryClient, fileId: number, ask: Omit<SceneAsk, 'n'>, again = false): number {
  const tries = qc.getQueryCache().findAll({ queryKey: ['ai', 'scene', fileId, sceneMoment(ask.positionMs), ask.question, ask.text ?? ''] })
  let last = -1
  let kept = false
  for (const q of tries) {
    const n = Number(q.queryKey[6])
    if (n <= last) continue
    last = n
    const reply = q.state.data as SceneAnswer | undefined
    kept = q.state.status === 'pending' || (q.state.status === 'success' && reply?.outcome !== 'failed')
  }
  return kept && !again ? last : last + 1
}

/**
 * After a key, a switch or the server's AI changed (ai.changed): every AI
 * reply but the paid answers, and Home's rows, where Tonight comes and goes.
 * The auth status's user.ai is read again by the auth provider.
 */
export function invalidateAI(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: AI_KEY })
  void qc.invalidateQueries({ queryKey: ['home'] })
}

/** A search for matches moved on, was applied or undone (match.run.changed): that library's run, changes and checks. */
export function invalidateMatchRun(qc: QueryClient, libraryId: number) {
  for (const part of ['find-matches', 'match-changes', 'match-checks']) void qc.invalidateQueries({ queryKey: ['ai', part, libraryId] })
}

/** A show's recap was made, failed or reported (recap.changed). */
export function invalidateRecap(qc: QueryClient, showId: number) {
  void qc.invalidateQueries({ queryKey: ['ai', 'recap', showId] })
}

/** New picks, or Tonight turned on or off (tonight.changed): the row is on Home. */
export function invalidateTonight(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ['ai', 'tonight'] })
  void qc.invalidateQueries({ queryKey: ['home'] })
}
