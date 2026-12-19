import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'
import { withConfirm } from './withConfirm'

// Transcoding workers, for admins (API level 47): other machines on the
// local network that convert this server's plays. The Transcoding page reads
// them in one request, and a worker's page reads that worker; nothing else
// asks. Every key starts with 'workers', so a change refetches what shows it.

type S = components['schemas']

// Stand-ins until the server's document has them (the server's branch is
// adding each): who approved a machine and when, the machines turned away
// while their hold lasts, and a grant for an app to finish an approval
// with. All optional, as new reply fields are.
type ApprovedBy = { approvedBy?: string; approvedAt?: string }
/** A machine turned away, and the address it asked from: neither may ask again until `until`. */
export type TurnedAway = { id: string; name: string; machine?: string; address: string; until: string }
/** What the asking machine's own app redeems to finish its approval: it approves nothing by itself. */
export type JoinGrant = { grant: string; expiresAt: string }

export type WorkersHub = S['WorkersHub'] & { workers: Worker[]; turnedAway?: TurnedAway[] }
export type Worker = S['Worker'] & ApprovedBy
export type WorkerDetail = S['WorkerDetail'] & ApprovedBy
export type WorkerSystem = S['WorkerSystem']
export type JoinRequest = S['WorkerRequest']
export type WorkerKey = S['WorkerKey']
export type WorkerFolder = S['WorkerFolder']
export type WorkerFile = S['WorkerFile']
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
  queryFn: async (): Promise<WorkersHub> => unwrap(await api.GET('/api/settings/workers')),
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
    queryFn: async (): Promise<WorkerDetail> => unwrap(await api.GET('/api/settings/workers/{name}', { params: { path: { name } } })),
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

/** Forgets a worker that is gone. 409 (worker-joined) while it is connected. */
export async function removeWorker(name: string) {
  return unwrap(await api.DELETE('/api/settings/workers/{name}', { params: { path: { name } } }))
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

// The routes the server's branch is adding, called through the same client
// until its document types them.
type Reply = Promise<{ data?: unknown; error?: unknown; response: Response }>
type Loose = {
  POST: (path: string, init: { params: { path: Record<string, string> }; body?: unknown }) => Reply
  DELETE: (path: string, init: { params: { path: Record<string, string> } }) => Reply
}
const loose = () => api as unknown as Loose

/** One machine asking, for the approval page the apps open: 404 once it has gone or been answered. */
export const joinRequestQuery = (code: string) =>
  queryOptions({
    queryKey: ['workers', 'request', code],
    queryFn: async () => unwrap(await api.GET('/api/settings/workers/requests/by-code/{code}', { params: { path: { code } } })),
    retry: false,
  })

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
 * from another machine approves nothing either. The same password step as
 * approving.
 */
export function grantJoinRequest(id: string, code: string) {
  return withConfirm(async () => unwrap(await loose().POST('/api/settings/workers/requests/{id}/grant', { params: { path: { id } }, body: { code } })) as JoinGrant, 'approve a worker')
}

/** Says no: the request goes, and neither the machine nor its address may ask again for a day. */
export async function turnAwayJoinRequest(id: string) {
  await unwrap(await api.POST('/api/settings/workers/requests/{id}/turn-away', { params: { path: { id } } }))
}

/** Ends a turned-away machine's hold, so it and its address may ask again. */
export async function letAskAgain(id: string) {
  await unwrap(await loose().DELETE('/api/settings/workers/holds/{id}', { params: { path: { id } } }))
}
