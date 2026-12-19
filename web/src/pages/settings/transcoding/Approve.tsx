import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { ApiError } from '../../../api/client'
import { serverQuery } from '../../../api/queries'
import { joinRequestQuery, workersHubQuery, type JoinRequest, type Worker } from '../../../api/workers'
import { useAuth } from '../../../authContext'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { Button, Card, HrefLink, LoadingRows, Message, Spinner } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { forgetAnsweredForApp, forgetSignedInForApp, handBack, noteAnsweredForApp, signedInForApp, signsOutAfterApproval } from '../../../lib/appLink'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import {
  APP_ANSWER_MS, APP_RETURN, approvedWords, approveSearch, approveWords, askedAtWords, codeLabel, codeMatchWords, grantOutcome, grantReturn, grantWords, notApprovedWords,
  requestGoneWords, signOutFailedWords,
} from '../../../lib/workers'
import { useAnswerRequest } from './useAnswerRequest'
import { AskingMachine, CodeField, NameLikeNote, Stated } from './Workers'

const hubHref = settingsHref('transcoding')
const crumbs = settingsCrumbs('transcoding', { label: 'Approve a worker' })
const frame = { tab: 'transcoding' as const, crumbs }

type Answer = { title: string; lede: string }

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

/**
 * The sign-in this page made for the app's link (lib/appLink.ts): every
 * ending ends it (approved, Not now, Close, Exit and the breadcrumb), only
 * that session, so a browser that arrived signed in stays signed in. The
 * sign-in card then says how it was answered. A sign-out that fails is
 * said on the page, with what to do.
 */
function useAppSignIn(fromApp: boolean, code: string | null) {
  const auth = useAuth()
  const go = useGo()
  const [failed, setFailed] = useState<{ title: string; body: string } | null>(null)
  const made = !!code && signsOutAfterApproval({ fromApp, code, signedInFor: signedInForApp() })
  /** Ends it, if this page made it; false when signing out failed. */
  const end = async (words: Answer): Promise<boolean> => {
    if (!code || !signsOutAfterApproval({ fromApp, code, signedInFor: signedInForApp() })) return true
    const admin = auth.user?.name
    noteAnsweredForApp(words)
    forgetSignedInForApp()
    try {
      await auth.logout()
      return true
    } catch (e) {
      forgetAnsweredForApp()
      setFailed(signOutFailedWords(admin, errorText(e, 'The server didn’t answer.')))
      return false
    }
  }
  /** Exit and the breadcrumb, while a sign-in made here lasts: it ends, then the page goes. */
  const leaving = made ? (href: string) => void end(notApprovedWords()).then((ok) => ok && go(href)) : undefined
  return { made, end, failed, leaving }
}

type Ended = { tone: 'ok' | 'partial'; words: Answer }

/** How the page ended for an app, after handing back to it: said here too, for a browser where nothing came of it. */
function EndedPage({ ended, failed }: { ended: Ended; failed: { title: string; body: string } | null }) {
  return (
    <FlowFrame {...frame} finished={ended.tone} title={ended.words.title} lede={ended.words.lede}>
      {failed && <Message tone="err" focus title={failed.title}>{failed.body}</Message>}
    </FlowFrame>
  )
}

/**
 * The approval page, /settings/transcoding/approve?code=XXXX. The Mac and
 * Windows apps open it for the machine they run on, with from=app: the
 * page shows the machine and its code to compare, and Approve asks for a
 * grant that the machine's own app redeems, so a link sent from another
 * machine approves nothing. It watches the request, and if the app
 * doesn't finish within APP_ANSWER_MS asks for the code the machine shows.
 * Any other link only finds the request: its code is typed. Turn away is
 * on the Transcoding page only. Someone signed out signs in at this
 * address and comes back to it; someone who isn't an admin is offered a
 * sign-in as someone else.
 */
export function ApproveWorkerPage() {
  const auth = useAuth()
  // Read from the address as typed: the router's own parsing turns a code like 2E99 into a number.
  const searchStr = useRouterState({ select: (s) => s.location.searchStr })
  const { code, fromApp } = approveSearch(searchStr)
  const signIn = useAppSignIn(fromApp, code)
  const [approved, setApproved] = useState<{ request: JoinRequest; worker: Worker } | null>(null)
  const [ended, setEnded] = useState<Ended | null>(null)
  // Each ending says what happened here first, then ends the sign-in made for the app, then hands back.
  const endWith = (e: Ended, to?: keyof typeof APP_RETURN) => {
    setEnded(e)
    void signIn.end(e.words).then(() => {
      if (to) handBack(APP_RETURN[to])
    })
  }
  if (ended) return <EndedPage ended={ended} failed={signIn.failed} />
  if (approved) return <ApprovedPage request={approved.request} worker={approved.worker} fromApp={fromApp} />
  if (!code || !auth.user?.isAdmin || !auth.adminAllowed) return <Gone code={null} fromApp={fromApp} leaving={signIn.leaving} onClose={() => endWith({ tone: 'partial', words: notApprovedWords() }, 'closed')} />
  return (
    <Asking code={code} fromApp={fromApp} leaving={signIn.leaving}
      onApproved={(request, worker) => {
        // Approved here or by the machine's app: the sign-in made for it ends, and the card says so.
        if (signIn.made) endWith({ tone: 'ok', words: approvedWords({ ...request, name: worker.name }, fromApp) })
        else setApproved({ request, worker })
      }}
      onNotNow={(r) => endWith({ tone: 'partial', words: notApprovedWords(r) }, 'closed')}
      onClose={() => endWith({ tone: 'partial', words: notApprovedWords() }, 'closed')}
      onGranted={(r, grant) => handBack(grantReturn(r.id, grant))} />
  )
}

/** No code, or no machine asking with it; and the frame's own words for anyone else. */
function Gone({ code, fromApp, leaving, onClose }: { code: string | null; fromApp: boolean; leaving?: (href: string) => void; onClose: () => void }) {
  const forMembers = useForMembers()
  const gone = requestGoneWords(code)
  const close: FooterAction = { label: 'Close', onClick: onClose }
  return (
    <FlowFrame {...frame} forMembers={forMembers} title={gone.title} lede={gone.body} leaving={leaving}
      back={fromApp ? close : undefined} whenClosed={fromApp ? { ...close, variant: 'secondary' } : undefined}
      next={{ label: 'Open Transcoding', href: hubHref }} />
  )
}

type Props = {
  code: string
  fromApp: boolean
  leaving?: (href: string) => void
  onApproved: (r: JoinRequest, w: Worker) => void
  onNotNow: (r: JoinRequest) => void
  onClose: () => void
  onGranted: (r: JoinRequest, grant: string) => void
}

function Asking({ code, fromApp, leaving, onApproved, onNotNow, onClose, onGranted }: Props) {
  const auth = useAuth()
  const forMembers = useForMembers()
  const query = useQuery(joinRequestQuery(code))
  const server = useQuery(serverQuery)
  const hub = useQuery(workersHubQuery)
  // Once answered here the request goes, and reading it again is a 404: the page keeps the machine it answered for.
  const [held, setHeld] = useState<JoinRequest | null>(null)
  const r = held ?? query.data
  const notNow: FooterAction = fromApp ? { label: 'Not now', onClick: () => (r ? onNotNow(r) : onClose()) } : { label: 'Not now', href: hubHref }
  if (!held && query.isError && query.error instanceof ApiError && query.error.status === 404) return <Gone code={code} fromApp={fromApp} leaving={leaving} onClose={onClose} />
  if (!r && query.isError) {
    return (
      <FlowFrame {...frame} forMembers={forMembers} leaving={leaving} title="Approve a worker" back={notNow}>
        <Message tone="err" title="Couldn’t read the machine’s request" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          {errorText(query.error, 'Nothing was approved. Check your connection, then try again.')}
        </Message>
      </FlowFrame>
    )
  }
  if (!r) return <FlowFrame {...frame} forMembers={forMembers} leaving={leaving} title="Approve a worker"><LoadingRows rows={2} /></FlowFrame>
  const shared = { request: r, code, fromApp, leaving, workers: hub.data?.workers, serverName: server.data?.name, admin: auth.user?.name, notNow, onAnswering: () => setHeld(r), onApproved }
  return fromApp ? <AppQuestion {...shared} hub={hub.data} onGranted={onGranted} /> : <TypedQuestion {...shared} />
}

type QuestionProps = {
  request: JoinRequest
  code: string
  fromApp: boolean
  leaving?: (href: string) => void
  workers?: readonly Worker[]
  serverName?: string
  admin?: string
  notNow: FooterAction
  /** Pressed: from here on the page keeps this request, as answering it makes it go. */
  onAnswering: () => void
  onApproved: (r: JoinRequest, w: Worker) => void
}

/**
 * Any link but the app's own: the address's code only found the request.
 * The admin types the code the machine shows, as on Transcoding.
 */
function TypedQuestion({ request: r, fromApp, leaving, workers, serverName, admin, notNow, onAnswering, onApproved, lede, title }: QuestionProps & { title?: string; lede?: string }) {
  const forMembers = useForMembers()
  const words = approveWords(r, serverName, admin, fromApp)
  const answer = useAnswerRequest(r, { approved: (w) => onApproved(r, { ...w }) })
  const [typed, setTyped] = useState('')
  const approve = () => {
    onAnswering()
    answer.approveWith(typed)
  }
  return (
    <FlowFrame
      {...frame}
      forMembers={forMembers}
      leaving={leaving}
      title={<Stated text={title ?? words.title} stated={[r.name]} />}
      lede={lede ?? words.lede}
      back={notNow}
      next={{ label: 'Approve', guarded: true, busy: answer.approve.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: approve }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)}>
            <div className="mt-3">
              {!lede && words.typed && <p className="mb-3 text-[13.5px] text-neutral-300"><Stated text={words.typed} stated={[r.name]} /></p>}
              <CodeField request={r} value={typed} onChange={setTyped} onEnter={approve} error={answer.codeError} errorAt={answer.codeErrorAt} autoFocus />
            </div>
          </AskingMachine>
        </Card>
        <NameLikeNote request={r} workers={workers} />
        {answer.error && <Message tone="err" focus>{answer.error}</Message>}
        <p className="text-[13px] text-neutral-400"><Stated text={words.fine} stated={[r.name]} /></p>
      </div>
    </FlowFrame>
  )
}

/**
 * The page the machine's own app opened: the machine with its code to
 * compare, Approve and Not now. Approve asks for a grant and hands it to
 * the app, which finishes; the page watches the request. If the app
 * doesn't finish in time, the code the machine shows is typed instead.
 */
function AppQuestion(props: QuestionProps & { hub?: { requests?: JoinRequest[]; workers: Worker[] }; onGranted: (r: JoinRequest, grant: string) => void }) {
  const { request: r, code, leaving, workers, serverName, admin, notNow, onAnswering, onApproved, hub, onGranted } = props
  const forMembers = useForMembers()
  const words = approveWords(r, serverName, admin, true)
  const said = grantWords(r)
  // The workers with keys of their own when Approve was pressed: a new one is this machine, approved.
  const [keysBefore, setKeysBefore] = useState<number[] | null>(null)
  const [silent, setSilent] = useState(false)
  const answer = useAnswerRequest(r, {
    granted: (g) => {
      setKeysBefore(hub?.workers.filter((w) => w.ownKey).map((w) => w.keyId) ?? [])
      onGranted(r, g.grant)
    },
  })
  const outcome = keysBefore ? grantOutcome(r.id, hub, keysBefore) : null
  // Once, when the server's events show the app finished, whichever screen this is on.
  const approvedAs = outcome?.state === 'approved' ? outcome.worker : null
  const [told, setTold] = useState(false)
  if (approvedAs && !told) setTold(true)
  useEffect(() => {
    if (told && approvedAs) onApproved(r, approvedAs)
    // Only when it turns: the page moves on from here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [told])
  // A deadline, not a poll: the server's events say when the request is answered.
  useEffect(() => {
    if (!keysBefore || silent) return
    const t = setTimeout(() => setSilent(true), APP_ANSWER_MS)
    return () => clearTimeout(t)
  }, [keysBefore, silent])
  if (outcome?.state === 'gone') {
    const gone = requestGoneWords(code)
    return <FlowFrame {...frame} forMembers={forMembers} leaving={leaving} finished="partial" title={gone.title} lede={gone.body} back={notNow} next={{ label: 'Open Transcoding', href: hubHref }} />
  }
  if (silent) return <TypedQuestion {...props} fromApp title={said.silent.title} lede={said.silent.lede} />
  if (keysBefore) {
    return (
      <FlowFrame {...frame} forMembers={forMembers} leaving={leaving} title={<Stated text={said.finishing.title} stated={[r.name]} />} lede={said.finishing.lede} back={notNow}>
        <Card className="max-w-2xl">
          <p role="status" className="flex items-center gap-2.5 px-4 py-3.5 text-sm text-neutral-300 sm:px-5"><Spinner />{said.finishing.wait}</p>
        </Card>
      </FlowFrame>
    )
  }
  const approve = () => {
    onAnswering()
    answer.grant.mutate(code)
  }
  return (
    <FlowFrame
      {...frame}
      forMembers={forMembers}
      leaving={leaving}
      title={<Stated text={words.title} stated={[r.name]} />}
      lede={words.lede}
      back={notNow}
      next={{ label: 'Approve', guarded: true, busy: answer.grant.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: approve }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)}
            aside={<span aria-label={codeLabel(code)} className="font-mono text-xl leading-none font-bold tracking-[0.2em] text-neutral-100">{code}</span>} />
        </Card>
        <p className="text-[13px] text-neutral-400"><Stated text={codeMatchWords(r)} stated={[r.name]} /></p>
        <NameLikeNote request={r} workers={workers} />
        {answer.error && <Message tone="err" focus>{answer.error}</Message>}
        <p className="text-[13px] text-neutral-400">{words.fine}</p>
      </div>
    </FlowFrame>
  )
}

/** Approved while signed in already, here or by the machine's app: a browser tab says it can be closed. */
function ApprovedPage({ request: r, worker, fromApp }: { request: JoinRequest; worker: Worker; fromApp: boolean }) {
  const go = useGo()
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
