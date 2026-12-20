import { createContext, useContext, useEffect, useRef, useState, type ComponentProps, type ReactNode, type RefObject } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ApprovalEnded } from '../../../api/approvalEnded'
import { approvalEndedBy } from '../../../api/problems'
import { serverQuery } from '../../../api/queries'
import { cancelWorkerGrant, workersHubQuery, WORKERS_LOOK_EVERY_MS, type JoinGrant, type JoinRequest, type Worker } from '../../../api/workers'
import { useAuth } from '../../../authContext'
import { useApprovalLink } from '../../../components/approvalLink'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { Button, Card, HrefLink, LoadingRows, Message, Spinner } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { dropClosed, dropHandBacks, forgetApprovalAnswered, handBack, holdClosed, noteApprovalAnswered, noteApprovingMachine, oweClosed, takeClosed } from '../../../lib/appLink'
import { approvalEndedWords } from '../../../lib/approvalWords'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { whyNot } from '../../../lib/signOut'
import {
  APP_ANSWER_MS, APP_RETURN, approvedWords, approveWords, askedAtWords, GRANT_MS, grantInUseWords, grantKeptWords, grantReturn, grantStandsWords, grantWords, notApprovedWords,
  requestGoneWords, requestOutcome, signOutFailedWords,
} from '../../../lib/workers'
import { useAnswerRequest } from './useAnswerRequest'
import { AskingMachine, CodeField, NameLikeNote, Stated } from './Workers'

const hubHref = settingsHref('transcoding')
const crumbs = settingsCrumbs('transcoding', { label: 'Approve a worker' })

type Answer = { title: string; lede: string }
/**
 * How the page ended, said here too for a browser where the hand-back came
 * to nothing; `watch` while a grant it couldn't take back may still be
 * used. What Not now and Close then owe the app is kept in lib/appLink.ts
 * (`oweClosed`), since the sign-in card can take the page's place.
 */
type Ended = { tone: 'ok' | 'partial'; words: Answer; watch?: Granted }
/** The grant the machine's app holds for a request, until it is used, taken back or runs out. */
type Granted = { request: JoinRequest; until: number }

/** What the whole page shares, whichever of its screens is up. */
type Page = {
  /** Exit, the breadcrumb and every link to Transcoding, while something must end first: a grant out, or a sign-in made here. */
  leaving?: (href: string) => void
  /** A sign-out that didn't work, said on whichever screen is up. */
  notice: ReactNode
  /** Says a change of screen to a screen reader. */
  say: (text: string) => void
  /** The title of the screen that replaced another last: its heading takes focus. */
  arrived: string
  /** Signs out for someone else to sign in, from the page for members: says so if it didn't work. */
  switchAccount: () => void
  /** Signing out is on its way. */
  signingOut: boolean
}
const PageContext = createContext<Page>({ notice: null, say: () => {}, arrived: '', switchAccount: () => {}, signingOut: false })

/** The flow's frame, with what the page shares: the sign-in card's words, the ways out, and a failed sign-out above its own. */
function Frame({ children, ...props }: Omit<ComponentProps<typeof FlowFrame>, 'tab' | 'crumbs' | 'forMembers' | 'leaving'>) {
  const page = useContext(PageContext)
  const auth = useAuth()
  const forMembers = {
    body: (
      <>
        {page.notice && <div className="mb-4">{page.notice}</div>}
        <Message title="Only an admin can approve a worker">
          {auth.user ? `You’re signed in as ${auth.user.name}. ` : ''}Sign in as an admin of this server to let the machine convert for it.
        </Message>
      </>
    ),
    next: { label: 'Sign in as someone else', busy: page.signingOut, onClick: page.switchAccount },
  }
  return (
    <FlowFrame tab="transcoding" crumbs={crumbs} forMembers={forMembers} leaving={page.leaving} arrived={page.arrived} {...props}>
      {page.notice && <div className="mb-4 max-w-2xl">{page.notice}</div>}
      {children}
    </FlowFrame>
  )
}

/** A way to Transcoding: through `leaving` while something must end first. */
function useToHub(label: string): FooterAction {
  const { leaving } = useContext(PageContext)
  return leaving ? { label, onClick: () => leaving(hubHref) } : { label, href: hubHref }
}

/** Says a screen's arrival to a screen reader, once it has replaced another. */
function useSay(text: string | null) {
  const { say } = useContext(PageContext)
  useEffect(() => {
    if (text) say(text)
  }, [say, text])
}


/**
 * The sign-in made only to approve the request, as the auth status names
 * it (lib/appLink.ts): every ending ends it, and only it, so a browser
 * that arrived signed in, or signed in again since, stays signed in. A
 * sign-out that fails is said, with Try signing out again, and every way
 * out tries again.
 */
function useApprovalSignIn(id: string | null) {
  const auth = useAuth()
  const [failed, setFailed] = useState<{ title: string; body: string; again: () => void } | null>(null)
  const [trying, setTrying] = useState(false)
  const made = !!id && auth.forApproval === id
  /**
   * True once it has ended, or when there was none; `then` goes on after
   * Try signing out again works. An ending already on its way when the
   * server ended the sign-in still says how it was answered.
   */
  const end = async (answered: Answer, then?: () => void): Promise<boolean> => {
    if (!id || !made) return true
    const admin = auth.user?.name
    // The sign-in card says how it was answered, once it is up.
    noteApprovalAnswered(id, answered)
    setTrying(true)
    try {
      await auth.logout()
    } catch (e) {
      forgetApprovalAnswered()
      setTrying(false)
      setFailed({ ...signOutFailedWords(admin, whyNot(e)), again: () => void end(answered, then).then((ok) => ok && then?.()) })
      return false
    }
    return true
  }
  const notice = failed && (
    <Message tone="err" focus title={failed.title} actions={<Button small busy={trying} busyLabel="Signing out…" onClick={failed.again}>Try signing out again</Button>}>
      {failed.body}
    </Message>
  )
  /** Sign in as someone else: signs this browser out, whoever signed it in, and says so when that didn't work. */
  const switchAccount = async () => {
    const who = auth.user?.name
    setTrying(true)
    try {
      await auth.logout()
    } catch (e) {
      setTrying(false)
      setFailed({ ...signOutFailedWords(who, whyNot(e), made), again: () => void switchAccount() })
      return
    }
    setFailed(null)
  }
  return { made, end, notice, switchAccount: () => void switchAccount(), trying }
}

/**
 * The approval page, /settings/transcoding/approve?request=<id>. The Mac
 * and Windows apps open it for the machine they run on, with from=app:
 * Approve asks for a grant that the machine's own app redeems, so a link
 * sent from another machine approves nothing, and the page shows no code.
 * It watches the request, and if the app hasn't finished within
 * APP_ANSWER_MS asks for the code the machine shows. Any other link only
 * finds the request: its code is typed. Turn away is on the Transcoding
 * page only. Someone signed out signs in at this address and comes back to
 * it; someone who isn't an admin is offered a sign-in as someone else.
 */
export function ApproveWorkerPage() {
  const auth = useAuth()
  const qc = useQueryClient()
  const go = useGo()
  const { request: id, fromApp } = useApprovalLink()
  const signIn = useApprovalSignIn(id)
  const [said, setSaid] = useState('')
  const [ended, setEnded] = useState<Ended | null>(null)
  const [approved, setApproved] = useState<{ request: JoinRequest; worker: Worker } | null>(null)
  const [granted, setGranted] = useState<Granted | null>(null)
  const told = useRef(false)
  // Whether the page is drawn and not going, and whether an ending has begun: a grant that arrives after any of them is taken back, never handed to the app.
  const live = useRef({ drawn: false, hidden: false, ending: false, finishing: false })
  // One ending at a time: a second press while one runs does nothing, and its button says it is busy.
  const [finishing, setFinishing] = useState(false)
  // The request on screen, for a way out that takes back a grant this page doesn't hold.
  const shown = useRef<JoinRequest | null>(null)
  // A grant already handed to the app is left to it as the page goes, by
  // any way: only the machine's key can redeem it, it lapses within two
  // minutes, and taking it back as the app's window closes on the hand-back
  // could reach the server before the app's redeem. Only the person's own
  // endings (Not now, Close, Exit, the breadcrumb, Open Transcoding) take
  // one back.
  useEffect(() => {
    const page = live.current
    const going = () => { page.hidden = true }
    const back = () => { page.hidden = false }
    page.drawn = true
    window.addEventListener('pagehide', going)
    window.addEventListener('pageshow', back)
    return () => {
      page.drawn = false
      window.removeEventListener('pagehide', going)
      window.removeEventListener('pageshow', back)
    }
  }, [])

  /** An ending's last steps: the sign-in made here ends, then the app is handed back to, then the page goes. */
  const end = async (e: Ended, to?: keyof typeof APP_RETURN, href?: string) => {
    const out = await signIn.end(e.words, href ? () => go(href) : undefined)
    if (to) handBack(APP_RETURN[to])
    if (out && href) go(href)
  }

  /** The sign-in made here ended with the request, as a call found: how the server says it ended. */
  const endedBy = (ended: ApprovalEnded, r: JoinRequest): Ended => {
    const { tone, title, lede } = approvalEndedWords(ended.outcome, r, fromApp)
    return { tone, words: { title, lede } }
  }

  /** Takes back the grant the machine's app holds, before anything is said: what to say then. */
  const takeBack = async (g: Granted): Promise<Ended> => {
    const r = g.request
    let res: 'cancelled' | 'gone'
    try {
      res = await cancelWorkerGrant(r.id)
    } catch (e) {
      // The sign-in made here ended with the request, so no grant is out: the server says how it ended.
      const ended = approvalEndedBy(e)
      if (ended) return endedBy(ended, r)
      // Until it runs out the grant may still be used, so it is watched; after, it can't be, and the list says how the request stands.
      if (Date.now() < g.until) return { tone: 'partial', words: grantKeptWords(r, whyNot(e)), watch: g }
      res = 'gone'
    } finally {
      setGranted(null)
    }
    if (res === 'cancelled') return { tone: 'partial', words: notApprovedWords(r) }
    // None was out: the app used it, is using it, or the request has ended. The list says which, or the server, for a sign-in that ended with it.
    let ended: ApprovalEnded | undefined
    const outcome = await qc.fetchQuery({ ...workersHubQuery, staleTime: 0 }).then((hub) => requestOutcome(r, hub), (e: unknown) => {
      ended = approvalEndedBy(e)
      return null
    })
    if (ended) return endedBy(ended, r)
    if (outcome?.state === 'approved') return { tone: 'ok', words: approvedWords({ ...r, name: outcome.worker.name }, fromApp) }
    if (outcome?.state === 'gone') {
      const gone = requestGoneWords(true)
      return { tone: 'partial', words: { title: gone.title, lede: gone.body } }
    }
    // Still asking once the grant has run out: the app didn't use it in time.
    if (outcome?.state === 'asking' && Date.now() >= g.until) return { tone: 'partial', words: notApprovedWords(r) }
    // Still listed, as while the app's approval is being finished, or the list unread: watched until it ends.
    return { tone: 'partial', words: grantInUseWords(r), watch: g }
  }

  /**
   * Every ending but an approval: a grant the app holds is taken back
   * first, and "wasn't approved" said only once it is; then the sign-in
   * made here ends; then the app is handed back to (Not now, Close) or
   * the page goes (Exit, the breadcrumb, Open Transcoding).
   */
  const finish = async (r: JoinRequest | undefined, way: { back?: boolean; href?: string }) => {
    if (live.current.finishing) return
    // What an earlier Not now or Close owed the app, this ending hands back, unless it finds the request approved.
    const owed = takeClosed()
    live.current.finishing = true
    live.current.ending = true
    setFinishing(true)
    try {
      await finishSteps(r, way, owed)
    } finally {
      live.current.finishing = false
      setFinishing(false)
    }
  }
  const finishSteps = async (r: JoinRequest | undefined, way: { back?: boolean; href?: string }, owed: boolean) => {
    // The grant handed out, or the one watched, with when it runs out. On the app's page a grant may be out that this page doesn't hold (drawn again, or another tab's): it is taken back all the same.
    const held = granted ?? ended?.watch ?? (fromApp && r ? { request: r, until: Math.min(Date.parse(r.expiresAt), Date.now() + GRANT_MS) } : null)
    const e: Ended = held ? await takeBack(held) : { tone: 'partial', words: notApprovedWords(r) }
    const goes = !!way.href && !e.watch
    if (!goes) {
      setEnded(e)
      setSaid(e.words.title)
    }
    // A grant it couldn't take back may still be used: the sign-in made here and the hand-back wait until the page knows how it ended.
    if (e.watch) {
      if (way.back) oweClosed(e.watch.request.id, e.watch.until)
      else if (owed) handBack(APP_RETURN.closed)
      return
    }
    await end(e, (way.back || owed) && e.tone !== 'ok' ? 'closed' : undefined, goes ? way.href : undefined)
  }

  /**
   * A grant the page couldn't take back ran out, or its request ended,
   * without an approval: said, then the ending goes on as it would have.
   * Called once: the watch ends with it.
   */
  const onNotApproved = (r: JoinRequest, words: Answer) => {
    const owes = takeClosed(r.id)
    const done: Ended = { tone: 'partial', words }
    setEnded(done)
    setSaid(done.words.title)
    void end(done, owes ? 'closed' : undefined)
  }

  /** Approved here, by the machine's app, or by someone else: the sign-in made for it ends, and the card says so. */
  const onApproved = (r: JoinRequest, w: Worker) => {
    if (told.current) return
    told.current = true
    // Approved owes the app nothing.
    takeClosed(r.id)
    setGranted(null)
    dropHandBacks()
    const words = approvedWords({ ...r, name: w.name }, fromApp)
    setSaid(words.title)
    if (!signIn.made) {
      setEnded(null)
      setApproved({ request: r, worker: w })
      return
    }
    const e: Ended = { tone: 'ok', words }
    setEnded(e)
    void end(e)
  }

  // Every way out of the app's page takes back a grant first, until it has ended.
  const takesBack = fromApp && !approved && (!ended || !!ended.watch)
  const page: Page = {
    leaving: takesBack || granted || signIn.made ? (href) => void finish(granted?.request ?? shown.current ?? undefined, { href }) : undefined,
    notice: signIn.notice,
    say: setSaid,
    arrived: said,
    switchAccount: signIn.switchAccount,
    signingOut: signIn.trying,
  }
  let screen: ReactNode
  if (approved) screen = <ApprovedPage request={approved.request} worker={approved.worker} fromApp={fromApp} />
  else if (ended) screen = <EndedPage ended={ended} onApproved={onApproved} onNotApproved={onNotApproved} />
  else if (!id || !auth.user?.isAdmin || !auth.adminAllowed) screen = <Gone named={false} fromApp={fromApp} onClose={() => void finish(undefined, { back: true })} />
  else {
    screen = (
      <Asking id={id} fromApp={fromApp} granted={granted} shownRef={shown} finishing={finishing} onApproved={onApproved}
        onGranted={(r, g) => {
          // Before the hand-back the page went, is going or is ending: taken back, sent to outlast the page.
          if (!live.current.drawn || live.current.hidden || live.current.ending) {
            void cancelWorkerGrant(r.id, true).catch(() => {})
            return
          }
          setGranted({ request: r, until: Date.parse(g.expiresAt) })
          // A new grant takes the place of what an earlier ending owed the app.
          dropClosed()
          handBack(grantReturn(r.id, g.grant))
        }}
        onNotNow={(r) => void finish(r, { back: true })}
        onClose={() => void finish(undefined, { back: true })} />
    )
  }
  return (
    <PageContext.Provider value={page}>
      {screen}
      <p aria-live="polite" aria-atomic="true" className="sr-only">{said}</p>
    </PageContext.Provider>
  )
}

/** No request named, or the one named has gone; and the frame's own words for anyone else. */
function Gone({ named, fromApp, finished, onClose }: { named: boolean; fromApp: boolean; finished?: 'partial'; onClose: () => void }) {
  const gone = requestGoneWords(named)
  const toHub = useToHub('Open Transcoding')
  const close: FooterAction = { label: 'Close', onClick: onClose }
  useSay(finished ? gone.title : null)
  return (
    <Frame finished={finished} title={gone.title} lede={gone.body}
      back={fromApp ? close : undefined} whenClosed={fromApp ? { ...close, variant: 'secondary' } : undefined} next={toHub} />
  )
}

type Props = {
  id: string
  fromApp: boolean
  granted: Granted | null
  /** Kept up to date with the request on screen. */
  shownRef: RefObject<JoinRequest | null>
  /** An ending is on its way: Not now says so, and waits. */
  finishing: boolean
  onApproved: (r: JoinRequest, w: Worker) => void
  onGranted: (r: JoinRequest, g: JoinGrant) => void
  onNotNow: (r: JoinRequest) => void
  onClose: () => void
}

/**
 * The request the address names, found in the Transcoding page's own
 * reply, which the server's events read again. While the machine's app
 * holds a grant it is read every few seconds too, in case an event goes
 * missing, until the grant runs out.
 */
function Asking({ id, fromApp, granted, shownRef, finishing, onApproved, onGranted, onNotNow, onClose }: Props) {
  const auth = useAuth()
  const server = useQuery(serverQuery)
  const hub = useQuery({ ...workersHubQuery, refetchInterval: granted ? () => (Date.now() < granted.until ? WORKERS_LOOK_EVERY_MS : false) : false })
  const listed = hub.data?.requests?.find((q) => q.id === id)
  // Once answered the request leaves the list: the page keeps the machine it showed.
  const [seen, setSeen] = useState<JoinRequest | null>(null)
  if (listed && listed !== seen) setSeen(listed)
  const r = listed ?? seen
  useEffect(() => {
    if (!r) return
    shownRef.current = r
    // For the sign-in card's words, should the sign-in made here end before the page says how.
    noteApprovingMachine(r.id, r)
  }, [r, shownRef])
  const outcome = r && hub.data ? requestOutcome(r, hub.data) : null
  const approvedAs = outcome?.state === 'approved' ? outcome.worker : null
  useEffect(() => {
    if (r && approvedAs) onApproved(r, approvedAs)
    // Only when it turns: the page moves on from here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [approvedAs])
  const toHub = useToHub('Not now')
  const notNow: FooterAction = fromApp ? { label: 'Not now', busy: finishing, onClick: () => (r ? onNotNow(r) : onClose()) } : toHub
  if (hub.isPending) return <Frame title="Approve a worker"><LoadingRows rows={2} /></Frame>
  if (!r && hub.isError) {
    return (
      <Frame title="Approve a worker" back={notNow}>
        <Message tone="err" title="Couldn’t read the machine’s request" actions={<Button small onClick={() => void hub.refetch()}>Try again</Button>}>
          {errorText(hub.error, 'Nothing was approved. Check your connection, then try again.')}
        </Message>
      </Frame>
    )
  }
  if (!r || outcome?.state === 'gone') return <Gone named fromApp={fromApp} finished={r ? 'partial' : undefined} onClose={onClose} />
  const shared = { request: r, fromApp, workers: hub.data?.workers, serverName: server.data?.name, admin: auth.user?.name, notNow, onApproved }
  return fromApp ? <AppQuestion {...shared} granted={granted} approving={!!approvedAs} onGranted={onGranted} /> : <TypedQuestion {...shared} />
}

type QuestionProps = {
  request: JoinRequest
  fromApp: boolean
  workers?: readonly Worker[]
  serverName?: string
  admin?: string
  notNow: FooterAction
  onApproved: (r: JoinRequest, w: Worker) => void
}

/**
 * Any link but the app's own, and the app's page once the app hasn't
 * finished in time: the admin types the code the machine shows, as on
 * Transcoding. The field starts empty: nothing the address said goes in.
 */
function TypedQuestion({ request: r, fromApp, workers, serverName, admin, notNow, onApproved, lede, title }: QuestionProps & { title?: string; lede?: string }) {
  const words = approveWords(r, serverName, admin, fromApp)
  const answer = useAnswerRequest(r, { approved: (w) => onApproved(r, { ...w }) })
  const [typed, setTyped] = useState('')
  return (
    <Frame
      title={<Stated text={title ?? words.title} stated={[r.name]} />}
      lede={lede ?? words.lede}
      back={{ ...notNow, disabled: notNow.disabled || answer.busy }}
      next={{ label: 'Approve', guarded: true, busy: answer.approve.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: () => answer.approveWith(typed) }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)}>
            <div className="mt-3">
              {!lede && words.typed && <p className="mb-3 text-[13.5px] text-neutral-300"><Stated text={words.typed} stated={[r.name]} /></p>}
              <CodeField request={r} value={typed} onChange={setTyped} onEnter={() => answer.approveWith(typed)} error={answer.codeError} errorAt={answer.codeErrorAt} autoFocus />
            </div>
          </AskingMachine>
        </Card>
        <NameLikeNote request={r} workers={workers} />
        {answer.error && <Message tone="err" focus>{answer.error}</Message>}
        <p className="text-[13px] text-neutral-400"><Stated text={words.fine} stated={[r.name]} /></p>
      </div>
    </Frame>
  )
}

/**
 * The page the machine's own app opened: the machine, Approve and Not
 * now, and no code. Approve asks for a grant and hands it to the app,
 * which finishes; the page watches the request. If the app hasn't
 * finished in time, the page looks once more, then asks for the code the
 * machine shows, and goes on watching while the grant lasts.
 */
function AppQuestion(props: QuestionProps & { granted: Granted | null; approving: boolean; onGranted: (r: JoinRequest, g: JoinGrant) => void }) {
  const { request: r, workers, serverName, admin, notNow, granted, approving, onGranted } = props
  const qc = useQueryClient()
  const words = approveWords(r, serverName, admin, true)
  const said = grantWords(r)
  const answer = useAnswerRequest(r, { granted: (g) => onGranted(r, g) })
  // A deadline, not a poll: the server's events say when the app has finished.
  const [late, setLate] = useState(false)
  useEffect(() => {
    if (!granted || late) return
    let looking: ReturnType<typeof setTimeout> | undefined
    const t = setTimeout(() => {
      // Look before saying anything: the event may not have come. A look that doesn't answer in a few seconds is waited for no longer.
      const gaveUp = new Promise<void>((done) => { looking = setTimeout(done, WORKERS_LOOK_EVERY_MS) })
      void Promise.race([qc.refetchQueries({ queryKey: workersHubQuery.queryKey, exact: true }), gaveUp]).finally(() => setLate(true))
    }, APP_ANSWER_MS)
    return () => {
      clearTimeout(t)
      clearTimeout(looking)
    }
  }, [granted, late, qc])
  const stage = !granted ? 'ask' : late && !approving ? 'late' : 'finishing'
  useSay(stage === 'finishing' ? said.finishing.title : stage === 'late' ? said.silent.title : null)
  if (stage === 'late') return <TypedQuestion {...props} fromApp title={said.silent.title} lede={said.silent.lede} />
  if (stage === 'finishing') {
    return (
      <Frame title={<Stated text={said.finishing.title} stated={[r.name]} />} lede={said.finishing.lede} back={notNow}>
        <Card className="max-w-2xl">
          <p role="status" className="flex items-center gap-2.5 px-4 py-3.5 text-sm text-neutral-300 sm:px-5"><Spinner />{said.finishing.wait}</p>
        </Card>
      </Frame>
    )
  }
  return (
    <Frame
      title={<Stated text={words.title} stated={[r.name]} />}
      lede={words.lede}
      back={{ ...notNow, disabled: notNow.disabled || answer.busy }}
      next={{ label: 'Approve', guarded: true, busy: answer.grant.isPending, busyLabel: 'Approving…', disabled: answer.busy, onClick: () => answer.grant.mutate() }}
    >
      <div className="max-w-2xl space-y-3">
        <Card>
          <AskingMachine request={r} asked={askedAtWords(r.askedAt)} />
        </Card>
        <p className="text-[13px] text-neutral-400"><Stated text={words.only} stated={[r.name]} /></p>
        <NameLikeNote request={r} workers={workers} />
        {answer.error && <Message tone="err" focus>{answer.error}</Message>}
        <p className="text-[13px] text-neutral-400"><Stated text={words.fine} stated={[r.name]} /></p>
      </div>
    </Frame>
  )
}

/**
 * How the page ended, after handing back to the app, for a browser where
 * nothing came of that. When the grant couldn't be taken back, it goes on
 * showing how the request stands until the grant runs out, and moves on
 * if the app finishes after all: to approved, or, once the request has
 * gone or the grant has run out with the request still asking, to not
 * approved. A list it can't read then leaves it saying the machine may
 * still be approved. While it watches, it decides whether the `closed`
 * Not now or Close owes is handed back; once it stops, as the sign-in
 * card takes its place or the page goes, lib/appLink.ts does.
 */
function EndedPage({ ended, onApproved, onNotApproved }: { ended: Ended; onApproved: (r: JoinRequest, w: Worker) => void; onNotApproved: (r: JoinRequest, words: Answer) => void }) {
  const g = ended.watch
  const qc = useQueryClient()
  const hub = useQuery({ ...workersHubQuery, enabled: !!g, refetchInterval: g ? () => (Date.now() < g.until ? WORKERS_LOOK_EVERY_MS : false) : false })
  const outcome = g && hub.data ? requestOutcome(g.request, hub.data) : null
  const approvedAs = outcome?.state === 'approved' ? outcome.worker : null
  useEffect(() => {
    if (g && approvedAs) onApproved(g.request, approvedAs)
    // Only when it turns: the page moves on from here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [approvedAs])
  const gone = outcome?.state === 'gone'
  useEffect(() => {
    if (!g || !gone) return
    const words = requestGoneWords(true)
    onNotApproved(g.request, { title: words.title, lede: words.body })
    // Only when it turns, as above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [gone])
  // Once the grant has run out, the list read then says whether the app used it in time.
  useEffect(() => {
    if (!g) return
    let left = false
    const release = holdClosed(g.request.id)
    const t = setTimeout(() => {
      void qc.fetchQuery({ ...workersHubQuery, staleTime: 0 }).then((h) => {
        if (!left && requestOutcome(g.request, h).state === 'asking') onNotApproved(g.request, notApprovedWords(g.request))
        // A read that fails lets go: what Not now or Close owed is handed back, as the grant has run out.
      }, () => release())
    }, Math.max(0, g.until - Date.now()))
    return () => {
      left = true
      clearTimeout(t)
      release()
    }
    // Each ending, which may watch the same grant again: an ending after the grant has run out reads the list again at once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ended])
  return (
    <Frame finished={ended.tone} title={ended.words.title} lede={ended.words.lede}>
      {g && outcome?.state === 'asking' && <p role="status" className="text-sm text-neutral-300"><Stated text={grantStandsWords(g.request)} stated={[g.request.name]} /></p>}
    </Frame>
  )
}

/** Approved while signed in already, here or by the machine's app: a browser tab says it can be closed. */
function ApprovedPage({ request: r, worker, fromApp }: { request: JoinRequest; worker: Worker; fromApp: boolean }) {
  const go = useGo()
  const words = approvedWords({ ...r, name: worker.name }, fromApp)
  const page = settingsHref('transcoding', 'workers', worker.name)
  return (
    <Frame finished="ok" title={<Stated text={words.title} stated={[worker.name]} />} lede={words.lede}
      extra={<Button onClick={() => go(page)} className="flex-1 sm:flex-none">Open its page</Button>}
      next={{ label: 'Done', href: hubHref }}>
      <p className="text-sm text-neutral-400">It is listed on the <HrefLink href={hubHref} className="text-neutral-100 underline">Transcoding page</HrefLink> with the other machines that convert.</p>
    </Frame>
  )
}
