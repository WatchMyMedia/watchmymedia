import createClient, { type Client, type Middleware } from 'openapi-fetch'
import type { paths } from './schema'
import { approvalEndedIn, type ApprovalEnded } from './approvalEnded'
import { SEE_AS_READ_ONLY, seeAsRequest } from '../lib/seeAs'

export type ApiClient = Client<paths>

/**
 * Fired on any 401 outside the auth routes so the app can show the sign-in
 * screen. For a sign-in made only to approve a machine, which ended with
 * its request, its `detail` says how the request ended (an ApprovalEnded).
 */
export const UNAUTHORIZED_EVENT = 'watchmymedia:unauthorized'

// Typed client generated from the server's OpenAPI document (pnpm gen:api),
// for the page's own server with its cookie.
const pageClient = createClient<paths>({ baseUrl: '/' })

// See as a person: an admin's reads name them with X-View-As, so the server
// answers as they would see it; what would change something is refused here.
let viewAs = 0

/** Sees the server as a person from now on (0 stops). The web app's See as sets it. */
export function setViewAs(id: number) {
  viewAs = id
}

export function viewingAs() {
  return viewAs
}

pageClient.use({
  onRequest({ request }) {
    if (!viewAs) return undefined
    const path = new URL(request.url, 'http://local').pathname
    const how = seeAsRequest(request.method, path, typeof window === 'undefined' ? '/' : window.location.pathname)
    if (how === 'plain') return undefined
    if (how === 'refuse') {
      return new Response(JSON.stringify({ title: 'Forbidden', status: 403, detail: SEE_AS_READ_ONLY }), { status: 403, headers: { 'Content-Type': 'application/problem+json' } })
    }
    request.headers.set('X-View-As', String(viewAs))
    return request
  },
})

/**
 * Fires UNAUTHORIZED_EVENT for a 401 outside the auth routes: the session
 * has ended, and for a sign-in made to approve a machine, how its request
 * did (read from a copy of the reply). The tests' stand-in server uses it too.
 */
export const signedOutWatch: Middleware = {
  async onResponse({ response }) {
    if (response.status === 401 && !response.url.includes('/api/auth/') && !response.url.includes('/api/setup')) {
      const body: unknown = await response.clone().json().catch(() => null)
      window.dispatchEvent(new CustomEvent<ApprovalEnded | null>(UNAUTHORIZED_EVENT, { detail: approvalEndedIn(response.status, body) ?? null }))
    }
    return response
  },
}
pageClient.use(signedOutWatch)

/**
 * The client every query and mutation here calls. The web app and the Cast
 * receiver never change it. An app outside the browser app (the Samsung TV
 * app, `tv/`) reuses these queries with its own client, for another
 * server and a bearer token, through setApiClient; ES modules see the new
 * value wherever `api` was imported.
 */
export let api: ApiClient = pageClient

/** Swaps the client for one outside the browser app; the web app never calls it. */
export function setApiClient(client: ApiClient) {
  api = client
}

/** Keep the problem type and retry delay for password confirmation and throttling. */
export class ApiError extends Error {
  readonly status: number
  readonly type?: string
  readonly retryAfter: number
  /** The reply's problem as sent, for what a type carries besides its words. */
  readonly problem: unknown
  constructor(response: Response, problem: unknown) {
    super(typeof problem === 'object' && problem && 'detail' in problem ? String(problem.detail) : `Request failed with status ${response.status}`)
    this.name = 'ApiError'
    this.status = response.status
    this.type = typeof problem === 'object' && problem && 'type' in problem ? String(problem.type) : undefined
    this.retryAfter = Math.max(1, Number(response.headers.get('Retry-After')) || 30)
    this.problem = problem
  }
}

/**
 * Unwraps an openapi-fetch result for use as a TanStack Query queryFn. Any 2xx
 * succeeds, and one without a body (a 204, or a 202 that only says the work
 * started, as Search now's does) gives undefined; anything else throws.
 */
export function unwrap<T>(res: { data?: T; error?: unknown; response: Response }): T {
  if (res.error !== undefined || !res.response.ok) {
    throw new ApiError(res.response, res.error)
  }
  return res.data as T
}
