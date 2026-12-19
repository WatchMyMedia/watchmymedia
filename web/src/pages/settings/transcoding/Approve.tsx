import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { ApiError } from '../../../api/client'
import { serverQuery } from '../../../api/queries'
import { joinRequestQuery, workersHubQuery, type JoinRequest, type Worker } from '../../../api/workers'
import { useAuth } from '../../../authContext'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { Button, Card, HrefLink, LoadingRows, Message } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { forgetSignedInForApp, noteAnsweredForApp, signedInForApp, signsOutAfterApproval } from '../../../lib/appLink'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { APP_RETURN, approvedWords, approveSearch, approveWords, askedAtWords, awayCodeWords, codeFromLink, notApprovedWords, requestGoneWords } from '../../../lib/workers'
import { useAnswerRequest } from './useAnswerRequest'
import { AskingMachine, CodeField, NameLikeNote, Stated } from './Workers'

const hubHref = settingsHref('transcoding')
const crumbs = settingsCrumbs('transcoding', { label: 'Approve a worker' })
const frame = { tab: 'transcoding' as const, crumbs }

/** Someone signed in who isn't an admin: who they are, and a way to sign in as an admin, back at this address. */
function useForMembers() {
  const auth = useAuth()
  return {
    body: (
      <Message title="Only an admin can approve a worker">
        {auth.user ? `You’re signed in as ${auth.user.name}. ` : ''}Sign in as an admin of this server to let the machine convert for it.
      </Message>
    ),
    next: { label: 'Sign in as someone else', onClick: () => void auth.logout() },
  }
}

/** Back to the app that opened the page, where it waits: approved, or closed with the request still asking. */
function toApp(to: keyof typeof APP_RETURN) {
  window.location.assign(APP_RETURN[to])
}

type Answer = { title: string; lede: string }

/**
 * Handing back to the app. A sign-in this page made for the app's link
 * (lib/appLink.ts) ends first, approved or not: only that session, so a
 * browser that arrived signed in stays signed in. The sign-in card then
 * says how it was answered, in case the browser is still showing.
 */
function useBackToApp(fromApp: boolean, code: string | null) {
  const auth = useAuth()
  const [leaving, setLeaving] = useState(false)
  const endsSignIn = () => !!code && signsOutAfterApproval({ fromApp, code, signedInFor: signedInForApp() })
  const back = (to: keyof typeof APP_RETURN, words: Answer) => {
    if (!endsSignIn()) return toApp(to)
    setLeaving(true)
    noteAnsweredForApp(words)
    forgetSignedInForApp()
    void auth.logout().catch(() => undefined).finally(() => toApp(to))
  }
  return { endsSignIn, back, leaving }
}

/** Leaving without an answer: the app's sheet closes and the request stays, or back to Transcoding. */
function notNow(fromApp: boolean, back: ReturnType<typeof useBackToApp>['back'], words: Answer): FooterAction {
  return fromApp ? { label: 'Not now', onClick: () => back('closed', words) } : { label: 'Not now', href: hubHref }
}

/**
 * The approval page, /settings/transcoding/approve?code=XXXX: the Mac and
 * Windows apps open it for the machine they run on, with from=app. The
 * code comes from the machine, so nothing is typed here; Turn away is on
 * the Transcoding page only. Someone signed out signs in at this address
 * and comes back to it; someone who isn't an admin is offered a sign-in as
 * someone else. A sign-in made here for the app's link ends once the
 * machine is approved (lib/appLink.ts), and the sign-in card then says it
 * was approved.
 */
export function ApproveWorkerPage() {
  const auth = useAuth()
  // Read from the address as typed: the router's own parsing turns a code like 2E99 into a number.
  const searchStr = useRouterState({ select: (s) => s.location.searchStr })
  const { code, fromApp } = approveSearch(searchStr)
  const [approved, setApproved] = useState<{ request: JoinRequest; worker: Worker } | null>(null)
  if (approved) return <ApprovedPage request={approved.request} worker={approved.worker} fromApp={fromApp} />
  if (!code || !auth.user?.isAdmin || !auth.adminAllowed) return <Gone code={null} appCode={code} fromApp={fromApp} />
  return <Asking code={code} fromApp={fromApp} onApproved={(request, worker) => setApproved({ request, worker })} />
}

/** No code, or no machine asking with it; and the frame's own words for anyone else. `appCode` is the address's, for ending a sign-in made for it. */
function Gone({ code, appCode, fromApp }: { code: string | null; appCode: string | null; fromApp: boolean }) {
  const forMembers = useForMembers()
  const gone = requestGoneWords(code)
  const { back } = useBackToApp(fromApp, appCode)
  const close: FooterAction = { label: 'Close', onClick: () => back('closed', notApprovedWords()) }
  return (
    <FlowFrame {...frame} forMembers={forMembers} title={gone.title} lede={gone.body}
      back={fromApp ? close : undefined} whenClosed={fromApp ? { ...close, variant: 'secondary' } : undefined}
      next={{ label: 'Open Transcoding', href: hubHref }} />
  )
}

type Props = { code: string; fromApp: boolean; onApproved: (r: JoinRequest, w: Worker) => void }

function Asking({ code, fromApp, onApproved }: Props) {
  const auth = useAuth()
  const forMembers = useForMembers()
  const query = useQuery(joinRequestQuery(code))
  const server = useQuery(serverQuery)
  const hub = useQuery(workersHubQuery)
  const { back } = useBackToApp(fromApp, code)
  const r = query.data
  if (query.isError && query.error instanceof ApiError && query.error.status === 404) return <Gone code={code} appCode={code} fromApp={fromApp} />
  if (query.isError) {
    return (
      <FlowFrame {...frame} forMembers={forMembers} title="Approve a worker" back={notNow(fromApp, back, notApprovedWords())}>
        <Message tone="err" title="Couldn’t read the machine’s request" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          {errorText(query.error, 'Nothing was approved. Check your connection, then try again.')}
        </Message>
      </FlowFrame>
    )
  }
  if (!r) return <FlowFrame {...frame} forMembers={forMembers} title="Approve a worker"><LoadingRows rows={2} /></FlowFrame>
  return <Question request={r} code={code} fromApp={fromApp} workers={hub.data?.workers} serverName={server.data?.name} admin={auth.user?.name} onApproved={onApproved} />
}

/**
 * Approve, or Not now. On the asking machine itself the code in the address
 * is the machine's, so nothing is typed; anywhere else it only found the
 * request, and the admin types the code the machine shows (codeFromLink).
 */
function Question({ request: r, code, fromApp, workers, serverName, admin, onApproved }: Props & {
  request: JoinRequest
  workers?: readonly Worker[]
  serverName?: string
  admin?: string
}) {
  const forMembers = useForMembers()
  const words = approveWords(r, serverName, admin)
  const app = useBackToApp(fromApp, code)
  const leaving = app.leaving
  const answer = useAnswerRequest(r, {
    // Signed in here only for this: the sign-in ends, and its card says what was approved.
    // The server may number the name, so it is the worker's.
    approved: (w) => (app.endsSignIn() ? app.back('approved', approvedWords({ ...r, name: w.name }, true)) : onApproved(r, w)),
  })
  const filled = codeFromLink(r, code)
  const [typed, setTyped] = useState('')
  const approve = () => answer.approveWith(filled ?? typed)
  // A typed code's refusal is said under its field; the address's, here.
  const problem = (filled !== null && answer.codeError) || answer.error
  return (
    <FlowFrame
      {...frame}
      forMembers={forMembers}
      title={<Stated text={words.title} stated={[r.name]} />}
      lede={words.lede}
      back={notNow(fromApp, app.back, notApprovedWords(r))}
      next={{ label: 'Approve', guarded: true, busy: answer.approve.isPending || leaving, busyLabel: 'Approving…', disabled: answer.busy || leaving, onClick: approve }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)}>
            {filled === null && (
              <div className="mt-3">
                <p className="mb-3 text-[13.5px] text-neutral-300">{awayCodeWords(r)}</p>
                <CodeField request={r} value={typed} onChange={setTyped} onEnter={approve} error={answer.codeError} autoFocus />
              </div>
            )}
          </AskingMachine>
        </Card>
        <NameLikeNote request={r} workers={workers} />
        {problem && <Message tone="err" focus>{problem}</Message>}
        <p className="text-[13px] text-neutral-400">{words.fine}</p>
      </div>
    </FlowFrame>
  )
}

/** Approved while signed in already: the app's sheet closes; a browser tab says it can be closed. */
function ApprovedPage({ request: r, worker, fromApp }: { request: JoinRequest; worker: Worker; fromApp: boolean }) {
  const go = useGo()
  useEffect(() => {
    if (fromApp) toApp('approved')
  }, [fromApp])
  const words = approvedWords({ ...r, name: worker.name }, fromApp)
  const page = settingsHref('transcoding', 'workers', worker.name)
  return (
    <FlowFrame {...frame} finished="ok" title={<Stated text={words.title} stated={[worker.name]} />} lede={words.lede}
      extra={<Button onClick={() => go(page)} className="flex-1 sm:flex-none">Open its page</Button>}
      next={{ label: 'Done', href: hubHref }}>
      <p className="text-sm text-neutral-400">It is listed on the <HrefLink href={hubHref} className="text-neutral-100 underline">Transcoding page</HrefLink> with the other machines that convert.</p>
    </FlowFrame>
  )
}
