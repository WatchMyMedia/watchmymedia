import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'
import { withConfirm } from './withConfirm'

// Transcoding workers, for admins (API level 47): other machines on the
// local network that convert this server's plays. The Transcoding page reads
// them in one request, and a worker's page reads that worker; nothing else
// asks. Every key starts with 'workers', so a change refetches what shows it.

type S = components['schemas']

/** A machine turned away, and the address it asked from: neither may ask again until `until`. Its id is its request's. */
export type TurnedAway = S['WorkerHold']
export type WorkersHub = S['WorkersHub']
export type Worker = S['Worker']
export type WorkerDetail = S['WorkerDetail']
export type WorkerSystem = S['WorkerSystem']
export type JoinRequest = S['WorkerRequest']
export type WorkerKey = S['WorkerKey']
export type WorkerFolder = S['WorkerFolder']
export type WorkerFile = S['WorkerFile']
/** What the asking machine's own app redeems to finish its approval: it approves nothing by itself. */
export type JoinGrant = S['GrantWorkerRequestOutputBody']
export type MadeWorkerKey = S['MadeWorkerKey']
export type ServerMachine = S['ServerMachine']
export type WorkerState = Worker['state']
export type Placement = WorkersHub['placement']
export type WorkerFileRequest = Omit<S['WriteWorkerFileInputBody'], 'key'>
export type WorkerChange = S['UpdateWorkerInputBody']
export type WorkerCommands = S['WorkerCommands']
export type WorkerUpdateCommand = S['WorkerUpdateCommand']

export const WORKERS_KEY = ['workers'] as const

/** This server, the workers, the keys and which machine takes a play: the Transcoding page's one request. */
export const workersHubQuery = queryOptions({
  queryKey: ['workers', 'hub'],
  queryFn: async () => unwrap(await api.GET('/api/settings/workers')),
})

/**
 * The same request, asked again every few seconds: only Add a worker's
 * check step uses it, so it runs while that step is on screen and the tab
 * is in front, and stops when the step is left.
 */
export const WORKERS_LOOK_EVERY_MS = 3000
export const workersHubLookingQuery = queryOptions({ ...workersHubQuery, refetchInterval: WORKERS_LOOK_EVERY_MS })

/** One worker, with what it is converting now. */
export const workerQuery = (name: string) =>
  queryOptions({
    queryKey: ['workers', 'worker', name],
    queryFn: async () => unwrap(await api.GET('/api/settings/workers/{name}', { params: { path: { name } } })),
  })

/** Reads every worker reply again after a change. */
export function invalidateWorkers(qc: QueryClient) {
  return qc.invalidateQueries({ queryKey: WORKERS_KEY })
}

/** Take new plays, the limit, and whether it may convert on its processor. Saved at once; never asks for the password. */
export async function updateWorker(name: string, body: WorkerChange) {
  return unwrap(await api.PATCH('/api/settings/workers/{name}', { params: { path: { name } }, body }))
}

/** Tests the worker again: about half a minute, its plays carry on. 409 while it isn't connected. */
export async function testWorker(name: string) {
  return unwrap(await api.POST('/api/settings/workers/{name}/test', { params: { path: { name } } }))
}

/** Forgets a worker that is gone, or revokes the key of one approved with its own. 409 (worker-joined) while one on a shared key is connected. Away from home it asks for the password first. */
export function removeWorker(name: string) {
  return withConfirm(async () => unwrap(await api.DELETE('/api/settings/workers/{name}', { params: { path: { name } } })), 'remove a worker')
}

/** Which machine takes a play. 409 (placement-configured) while the configuration sets it. */
export async function setWorkerPlacement(placement: Placement) {
  return unwrap(await api.PUT('/api/settings/worker-placement', { body: { placement } }))
}

/** Makes a key and the file that starts a worker with it: the key is in the reply this once. Asks for the password away from home. */
export function makeWorkerKey(body: WorkerFileRequest & { name: string }) {
  return withConfirm(async () => unwrap(await api.POST('/api/settings/worker-keys', { body })), 'make a workers key')
}

/** The file again for a key this page still holds, started another way. Nothing is made. */
export async function writeWorkerFile(key: string, body: WorkerFileRequest) {
  return unwrap(await api.POST('/api/settings/worker-files', { body: { ...body, key } }))
}

/** Revokes a key: every worker joined with it is cut off at once. Asks for the password away from home. */
export function revokeWorkerKey(id: number) {
  return withConfirm(async () => unwrap(await api.DELETE('/api/settings/worker-keys/{id}', { params: { path: { id } } })), 'revoke a workers key')
}

// Machines asking to join. A machine with no key asks from the local
// network and shows a four-character code; an admin approves it once, here
// or by signing in on the machine, and the server makes it a key of its
// own. A request lasts 10 minutes. The hub's reply lists the waiting ones,
// so the Transcoding page still needs one request.

/**
 * Lets the machine in with the code typed from it: it gets a key of its
 * own, kept on it, and tests itself. The server refuses another code
 * (problem wrong-code). Asks for the password away from home.
 */
export function approveJoinRequest(id: string, code: string) {
  return withConfirm(async () => unwrap(await api.POST('/api/settings/workers/requests/{id}/approve', { params: { path: { id } }, body: { code } })), 'approve a worker')
}

/**
 * For the page an app opened: a grant the asking machine's own app
 * redeems to finish the approval. It approves nothing here, so a link sent
 * from another machine approves nothing either, and it takes no code: the
 * machine proves itself by redeeming it with its own key. The same
 * password step as approving.
 */
export function grantJoinRequest(id: string) {
  return withConfirm(async () => unwrap(await api.POST('/api/settings/workers/requests/{id}/grant', { params: { path: { id } }, body: {} })), 'approve a worker')
}

/**
 * Takes back a grant the machine's app hasn't redeemed, for a page left
 * without it: `cancelled` once none is out (the request waits on as it
 * was), `gone` once the request has (the hub says how it ended).
 * `keepalive` for a page that is closing, so the call outlasts it.
 */
export async function cancelWorkerGrant(id: string, keepalive = false): Promise<'cancelled' | 'gone'> {
  const res = await api.DELETE('/api/settings/workers/requests/{id}/grant', { params: { path: { id } }, keepalive })
  if (res.response.status === 404) return 'gone'
  unwrap(res)
  return 'cancelled'
}

/** Says no: the request goes, and neither the machine nor its address may ask again for a day. */
export async function turnAwayJoinRequest(id: string) {
  await unwrap(await api.POST('/api/settings/workers/requests/{id}/turn-away', { params: { path: { id } } }))
}

/** Ends a turned-away machine's hold, so it and its address may ask again. */
export async function letAskAgain(id: string) {
  const res = await api.DELETE('/api/settings/workers/holds/{id}', { params: { path: { id } } })
  // Not there: another admin lifted it, or its time is up. Either way it can ask again, as asked.
  if (res.response.status === 404) return
  unwrap(res)
}
