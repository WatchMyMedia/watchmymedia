import { useCallback, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useRouterState } from '@tanstack/react-router'
import { problemOf } from '../api/problems'
import { serverQuery } from '../api/queries'
import { useAuth, type User } from '../authContext'
import { BrandLockup } from '../components/BrandMark'
import { Icon } from '../components/Icon'
import { usePasskeySupport } from '../components/passkeys'
import { SignInCheck } from '../components/SignInCheck'
import { usePasskeySignIn } from '../components/usePasskeySignIn'
import { useApprovalLink } from '../components/approvalLink'
import {
  approvalAnsweredHere, approvalRefusalWords, approvalSignInEnded, forgetApprovalAnswered, forgetApprovalSignIns, appLinkCode, forgetSignedInForApp, forgetSignedInToApprove, linkSearch,
  noteSignedInForApp, noteSignedInToApprove,
} from '../lib/appLink'
import { approvalEndedWords, stillAskingWords } from '../lib/approvalWords'
import { gaveToken, tokenToSend, type CheckToken } from '../lib/checkToken'
import { parseSettingsPath } from '../lib/settingsRoutes'

/** Sign-in, or first-run admin creation when no account exists yet. */
export function Login({ mode }: { mode: 'login' | 'setup' }) {
  const auth = useAuth()
  // Watch in this browser, on the page of the link someone was sent: their name is filled in, and the password is next.
  const signInAs = useRouterState({ select: (s) => (mode === 'login' ? s.location.state.signInAs : undefined) }) ?? ''
  const [name, setName] = useState(signInAs)
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  // Sign-in protection's check, while the server asks for one. A token
  // works once, so every attempt gets a fresh check, and only with the
  // check that gave it: one switched or given new keys since asks again.
  const [held, setHeld] = useState<CheckToken | null>(null)
  const [widget, setWidget] = useState(0)
  const check = auth.challenge
  const token = tokenToSend(held, check)
  const setup = mode === 'setup'
  // Reached from a TV's QR code or the app's link page: say why a sign-in comes first.
  const path = useRouterState({ select: (s) => s.location.pathname })
  const linking = path === '/link'
  // The approval page, which the Mac and Windows apps open for the machine they run on.
  const approving = parseSettingsPath(path)?.task === 'approve-worker'
  // An app's link for its own sign-in: remember that this page signed in
  // here for that code. A sign-in on the approval page is for the request
  // it names alone, and is noted for the tab (lib/appLink.ts).
  const appCode = useRouterState({ select: (s) => appLinkCode(linkSearch(s.location.search)) })
  const approval = useApprovalLink(approving)
  const forApp = linking ? appCode : null
  const forApproval = approving ? approval.request : null
  // Passkeys show once someone has made one at this address, in a browser
  // that can use them here. The passkey path doesn't wait for the check.
  const { support } = usePasskeySupport()
  const passkeys = !setup && !!auth.passkeys && support.ok
  const { signedIn: passkeySignedIn } = auth
  // Whichever way someone signs in here: what it is for is noted, and how
  // an earlier approval was answered, or ended, is no longer this tab's to say.
  const noteSigningIn = useCallback(() => {
    forgetApprovalAnswered()
    forgetApprovalSignIns()
    if (forApp) noteSignedInForApp(forApp)
    if (forApproval) noteSignedInToApprove(forApproval)
  }, [forApp, forApproval])
  const signedIn = useCallback(async (user: User) => {
    noteSigningIn()
    await passkeySignedIn(user, forApproval ?? undefined)
  }, [noteSigningIn, passkeySignedIn, forApproval])
  const passkey = usePasskeySignIn(passkeys, signedIn, forApproval)

  const server = useQuery(serverQuery)
  const serverName = server.data?.name

  // Answered on the approval page, which ended the sign-in made for it: say so, with nothing to sign in to.
  const answeredHere = approving ? approvalAnsweredHere(forApproval) : null
  // The server ended the sign-in made here for the approval, with its
  // request, before the page could say how: as the server said in the
  // refusal that ended it, or, when no call heard, that it ended. Read
  // once, as signing in here notes it again. It stays for a reload, and the
  // page's own ending, if it is still on its way, says how it was
  // answered, which this card then shows instead.
  const [ended] = useState(() => (approving && forApproval && !approvalAnsweredHere(forApproval) ? approvalSignInEnded(forApproval) : null))
  if (answeredHere) {
    return (
      <Card serverName={serverName} title={answeredHere.title} sub={answeredHere.lede}>
        <p className="text-[13px] text-neutral-400">This browser is signed out again: you signed in only to approve it.</p>
      </Card>
    )
  }

  // Only the sign-in ended while the machine still asks: it may sign in again, below. Said on the approval page alone, which its link to Transcoding leaves.
  const stillAsking = approving && ended?.outcome?.state === 'waiting' ? stillAskingWords(ended.machine) : null
  if (approving && ended && !stillAsking) {
    const words = approvalEndedWords(ended.outcome, ended.machine, approval.fromApp)
    return (
      <Card serverName={serverName} title={words.title} sub={words.lede}>
        {ended.outcome && <p className="text-[13px] text-neutral-400">This browser is signed out: you signed in only to approve it.</p>}
        <Link to="/settings/transcoding" className="btn btn-primary btn-lg w-full">Sign in to Transcoding</Link>
      </Card>
    )
  }

  if (setup && !auth.adminAllowed) {
    return (
      <Card serverName={serverName} title="This server isn’t set up yet" sub="For safety, the first account can only be created from the server’s home network or tailnet.">
        {null}
      </Card>
    )
  }

  const title = setup ? 'Create the first admin' : linking ? 'Sign in to link a device' : approving ? 'Sign in to approve a worker' : 'Sign in'
  const sub = setup
    ? 'This server is new. The first account runs it and adds everyone else.'
    : linking
      ? 'Your TV or the WatchMyMedia app is showing a code. Sign in, then check it matches before you approve it.'
      : approving
        ? 'A machine is asking to convert video for this server. Sign in as an admin to approve it.'
        : 'Your movies, shows and live TV, on this server.'
  const foot = setup
    ? 'Next: choose your Movies and TV folders.'
    : passkeys
      ? 'Forgot your password? Sign in with a passkey and set a new one, or ask an admin of this server.'
      : 'Forgot your password? An admin of this server can set a new one.'
  return (
    <Card serverName={serverName} title={title} sub={sub} foot={foot}>
      {stillAsking && (
        <p role="status" className={`rounded-lg border px-3 py-2.5 text-[13px] ${problemLook.info}`}>
          <b className="block font-semibold">{stillAsking.title}</b>
          {stillAsking.body}
        </p>
      )}
      {passkey.problem && (
        <p role={passkey.problem.tone === 'err' ? 'alert' : 'status'} className={`rounded-lg border px-3 py-2.5 text-[13px] ${problemLook[passkey.problem.tone]}`}>
          <b className="block font-semibold">{passkey.problem.title}</b>
          {passkey.problem.body}
        </p>
      )}
      <form
        className="flex flex-col gap-[18px]"
        onSubmit={async (e) => {
          e.preventDefault()
          setError(null)
          if (setup && password !== confirm) {
            setError('Passwords do not match.')
            return
          }
          setBusy(true)
          try {
            if (setup) await auth.setup(name, password, token ?? undefined)
            else {
              noteSigningIn()
              await auth.login(name, password, token ?? undefined, forApproval ?? undefined)
            }
          } catch (err) {
            if (forApp) forgetSignedInForApp()
            if (forApproval) forgetSignedInToApprove(forApproval)
            const problem = problemOf(err)
            const refused = problem === 'approval-ended' || problem === 'approval-needs-admin' ? approvalRefusalWords(problem) : null
            setError(refused ? `${refused.title}. ${refused.body}` : err instanceof Error ? err.message : String(err))
            setHeld(null)
            setWidget((n) => n + 1)
            // Protection may have been turned on or off since this page
            // loaded, switched to the other check, or given new keys: a new
            // site key draws in place, and a new company's check, which this
            // page's security policy doesn't let in yet, asks for a reload.
            void auth.refresh()
          } finally {
            setBusy(false)
          }
        }}
      >
        <label className={fieldClass}>
          Name
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            // "webauthn" lets the browser list passkeys here, for the wait the passkey hook keeps.
            autoComplete={passkeys ? 'username webauthn' : 'username'}
            autoFocus={!signInAs}
            required
            placeholder={setup ? 'What people will see, such as Robin' : undefined}
            className={inputClass}
          />
        </label>
        <label className={fieldClass}>
          Password
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={setup ? 'new-password' : 'current-password'}
            autoFocus={!!signInAs}
            required
            minLength={setup ? 8 : undefined}
            className={inputClass}
          />
        </label>
        {setup && (
          <label className={fieldClass}>
            Confirm password
            <input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" required className={inputClass} />
          </label>
        )}
        {check && (
          <div className="flex flex-col gap-1.5">
            <SignInCheck provider={check.provider} siteKey={check.siteKey} action={setup ? 'setup' : 'login'} onToken={(t) => setHeld(gaveToken(t, check))} resetKey={widget} />
            {passkeys && <p className="text-xs text-neutral-400">This check is for your password. A passkey doesn’t need it.</p>}
          </div>
        )}
        {setup && <p className="rounded-lg border border-line-2 px-3.5 py-3 text-[13px] text-neutral-300">The first admin is made from the home network. You’re on it.</p>}
        {error && (
          <p role="alert" className="text-sm text-red-400">
            {error}
          </p>
        )}
        <button type="submit" disabled={busy || passkey.waiting || (!!check && !token)} className="btn btn-primary btn-lg w-full">
          {busy ? '…' : setup ? 'Create admin and continue' : 'Sign in'}
        </button>
      </form>
      {passkeys && (
        <>
          <p className="flex items-center gap-3 text-xs text-neutral-400 before:h-px before:flex-1 before:bg-line-2 after:h-px after:flex-1 after:bg-line-2">or</p>
          {passkey.waiting ? (
            <p role="status" className="btn btn-lg w-full cursor-default text-neutral-300">
              <span aria-hidden="true" className="inline-block h-[15px] w-[15px] shrink-0 animate-spin rounded-full border-2 border-neutral-500 border-t-accent motion-reduce:animate-none" />
              Waiting for your browser…
            </p>
          ) : (
            <button type="button" onClick={() => void passkey.signIn()} disabled={busy} className="btn btn-lg w-full">
              <Icon name="key" className="shrink-0 text-accent" />
              Sign in with a passkey
            </button>
          )}
        </>
      )}
    </Card>
  )
}

const problemLook = {
  err: 'border-red-900 bg-red-950/40 text-red-200',
  warn: 'border-orange-900 bg-orange-950/30 text-orange-200',
  info: 'border-line-2 bg-ground text-neutral-100',
}
const fieldClass = 'flex flex-col gap-1.5 text-[13px] font-medium text-neutral-300'
const inputClass = 'min-h-[46px] w-full rounded-lg border border-line-2 bg-ground px-3 text-[15px] font-normal text-neutral-100 placeholder:text-neutral-500 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent'

/** One card in the middle of the window: the mark, the server's name, what this is, then the form. */
function Card({ serverName, title, sub, foot, children }: { serverName?: string; title: string; sub: string; foot?: string; children: ReactNode }) {
  return (
    <div className="grid min-h-screen place-items-center px-4 py-10">
      <main className="flex w-full max-w-[424px] flex-col gap-4">
        <div className="panel flex flex-col gap-[18px] border-line-2 px-7 pb-7 pt-[30px] shadow-[0_30px_70px_rgba(0,0,0,.65)]">
          <BrandLockup size={30} textClass="text-lg" />
          <div className="flex flex-col gap-1.5">
            {serverName && <p className="eyebrow">{serverName}</p>}
            <h1 className="text-2xl font-bold leading-tight tracking-[-.02em]">{title}</h1>
            <p className="text-sm text-neutral-400">{sub}</p>
          </div>
          {children}
        </div>
        {foot && <p className="text-center text-[13px] text-neutral-400">{foot}</p>}
      </main>
    </div>
  )
}
