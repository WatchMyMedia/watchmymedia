import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { ApiError } from '../../../api/client'
import { serverQuery } from '../../../api/queries'
import { joinRequestQuery, type JoinRequest, type Worker } from '../../../api/workers'
import { useAuth } from '../../../authContext'
import { FlowFrame } from '../../../components/settings/Flow'
import { Button, Card, HrefLink, LoadingRows, Message } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { approvedWords, approveWords, askedAtWords, joinCode, requestGoneWords, turnedAwayWords } from '../../../lib/workers'
import { useAnswerRequest } from './useAnswerRequest'
import { AskingMachine, CodeField } from './Workers'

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

/** How the page ended: the request is gone from the server then, so what it was is kept here. */
type Answered = { request: JoinRequest } & ({ approved: Worker } | { approved?: undefined })

/**
 * The approval page, /settings/transcoding/approve?code=XXXX: the Mac and
 * Windows apps open it for the machine they run on. Someone signed out signs
 * in at this address and comes back to it; someone who isn't an admin is
 * offered a sign-in as someone else.
 */
export function ApproveWorkerPage() {
  const auth = useAuth()
  // Read from the address as typed: the router's own parsing turns a code like 2E99 into a number.
  const code = useRouterState({ select: (s) => joinCode(new URLSearchParams(s.location.searchStr).get('code')) })
  const [answered, setAnswered] = useState<Answered | null>(null)
  if (answered) return <AnsweredPage answered={answered} />
  if (!code || !auth.user?.isAdmin || !auth.adminAllowed) return <Gone code={null} />
  return <Asking code={code} onAnswered={setAnswered} />
}

/** No code, or no machine asking with it; and the frame's own words for anyone else. */
function Gone({ code }: { code: string | null }) {
  const forMembers = useForMembers()
  const gone = requestGoneWords(code)
  return <FlowFrame {...frame} forMembers={forMembers} title={gone.title} lede={gone.body} next={{ label: 'Open Transcoding', href: hubHref }} />
}

function Asking({ code, onAnswered }: { code: string; onAnswered: (a: Answered) => void }) {
  const auth = useAuth()
  const forMembers = useForMembers()
  const query = useQuery(joinRequestQuery(code))
  const server = useQuery(serverQuery)
  const r = query.data
  if (query.isError && query.error instanceof ApiError && query.error.status === 404) return <Gone code={code} />
  if (query.isError) {
    return (
      <FlowFrame {...frame} forMembers={forMembers} title="Approve a worker" back={{ label: 'Not now', href: hubHref }}>
        <Message tone="err" title="Couldn’t read the machine’s request" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          {errorText(query.error, 'Nothing was approved. Check your connection, then try again.')}
        </Message>
      </FlowFrame>
    )
  }
  if (!r) return <FlowFrame {...frame} forMembers={forMembers} title="Approve a worker"><LoadingRows rows={2} /></FlowFrame>
  return <Question request={r} code={code} serverName={server.data?.name} admin={auth.user?.name} onAnswered={onAnswered} />
}

/** Approve or turn away; the code comes filled in from the machine that opened the page, and is checked like a typed one. */
function Question({ request: r, code, serverName, admin, onAnswered }: {
  request: JoinRequest
  code: string
  serverName?: string
  admin?: string
  onAnswered: (a: Answered) => void
}) {
  const forMembers = useForMembers()
  const words = approveWords(r, serverName, admin)
  const answer = useAnswerRequest(r, {
    approved: (w) => onAnswered({ request: r, approved: w }),
    turnedAway: () => onAnswered({ request: r }),
  })
  const [typed, setTyped] = useState(code)
  return (
    <FlowFrame
      {...frame}
      forMembers={forMembers}
      title={words.title}
      lede={words.lede}
      back={{ label: 'Not now', href: hubHref }}
      extra={<Button busy={answer.turnAway.isPending} disabled={answer.busy} onClick={() => answer.turnAway.mutate()} className="flex-1 sm:flex-none">Turn it away</Button>}
      next={{ label: 'Approve', guarded: true, busy: answer.approve.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: () => answer.approveWith(typed) }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)} />
        </Card>
        <CodeField request={r} value={typed} onChange={setTyped} onEnter={() => answer.approveWith(typed)} error={answer.codeError} />
        {answer.error && <Message tone="err" focus>{answer.error}</Message>}
        <p className="text-[13px] text-neutral-400">{words.fine}</p>
      </div>
    </FlowFrame>
  )
}

function AnsweredPage({ answered: { request: r, approved } }: { answered: Answered }) {
  const go = useGo()
  if (approved) {
    const words = approvedWords(r)
    const page = settingsHref('transcoding', 'workers', approved.name)
    return (
      <FlowFrame {...frame} finished="ok" title={words.title} lede={words.lede}
        extra={<Button onClick={() => go(page)} className="flex-1 sm:flex-none">Open its page</Button>}
        next={{ label: 'Done', href: hubHref }}>
        <p className="text-sm text-neutral-400">It is listed on the <HrefLink href={hubHref} className="text-neutral-100 underline">Transcoding page</HrefLink> with the other machines that convert.</p>
      </FlowFrame>
    )
  }
  const words = turnedAwayWords(r)
  return <FlowFrame {...frame} title={words.title} lede={words.lede} next={{ label: 'Back to Transcoding', href: hubHref }} />
}
