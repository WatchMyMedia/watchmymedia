import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { serverQuery } from '../api/queries'
import { useAuth, type User } from '../authContext'
import { BrandLockup } from '../components/BrandMark'
import { KeyIcon } from '../components/icons'
import { usePasskeySupport } from '../components/passkeys'
import { SignInCheck } from '../components/SignInCheck'
import { usePasskeySignIn } from '../components/usePasskeySignIn'
import { appLinkCode, forgetSignedInForApp, forgetSignedOutAfterLink, linkSearch, noteSignedInForApp, signedOutAfterLink } from '../lib/appLink'
import { gaveToken, tokenToSend, type CheckToken } from '../lib/checkToken'
import { APP_LINK, onAppPlatform } from '../lib/pairing'

/** Sign-in, or first-run admin creation when no account exists yet. */
export function Login({ mode }: { mode: 'login' | 'setup' }) {
  const auth = useAuth()
  const [name, setName] = useState('')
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
  const linking = useRouterState({ select: (s) => s.location.pathname }) === '/link'
  // An app's link for its own sign-in: this page signs out again once the
  // app is approved, so the browser isn't left signed in (lib/appLink.ts).
  const appCode = useRouterState({ select: (s) => appLinkCode(linkSearch(s.location.search)) })
  const forApp = linking ? appCode : null
  // That sign-out happened: say the app is signing in, once.
  const [linkedApp, setLinkedApp] = useState(signedOutAfterLink)
  useEffect(() => { forgetSignedOutAfterLink() }, [])
  // Passkeys show once someone has made one at this address, in a browser
  // that can use them here, with the form. The passkey path doesn't wait for the check.
  const { support } = usePasskeySupport()
  const passkeys = !setup && !linkedApp && !!auth.passkeys && support.ok
  const { signedIn: passkeySignedIn } = auth
  const signedIn = useCallback(async (user: User) => {
    if (forApp) noteSignedInForApp(forApp)
    await passkeySignedIn(user)
  }, [forApp, passkeySignedIn])
  const passkey = usePasskeySignIn(passkeys, signedIn)

  const server = useQuery(serverQuery)
  const serverName = server.data?.name

  if (setup && !auth.adminAllowed) {
    return (
      <Card serverName={serverName} title="This server isn’t set up yet" sub="For safety, the first account can only be created from the server’s home network or tailnet.">
        {null}
      </Card>
    )
  }

  if (linkedApp) return <SignedOutAfterLink serverName={serverName} app={linkedApp} onSignIn={() => setLinkedApp(null)} />

  const title = setup ? 'Create the first admin' : linking ? 'Sign in to link a device' : 'Sign in'
  const sub = setup
    ? 'This server is new. The first account runs it and adds everyone else.'
    : linking
      ? 'Your TV or the WatchMyMedia app is showing a code. Sign in, then check it matches before you approve it.'
      : 'Your movies, shows and live TV, on this server.'
  const foot = setup
    ? 'Next: choose your Movies and TV folders.'
    : passkeys
      ? 'Forgot your password? Sign in with a passkey and set a new one, or ask an admin of this server.'
      : 'Forgot your password? An admin of this server can set a new one.'
  return (
    <Card serverName={serverName} title={title} sub={sub} foot={foot}>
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
              if (forApp) noteSignedInForApp(forApp)
              await auth.login(name, password, token ?? undefined)
            }
          } catch (err) {
            if (forApp) forgetSignedInForApp()
            setError(err instanceof Error ? err.message : String(err))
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
            autoFocus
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
              <KeyIcon className="shrink-0 text-accent" />
              Sign in with a passkey
            </button>
          )}
        </>
      )}
    </Card>
  )
}

/**
 * After approving an app whose link this page signed in on, it signed out:
 * the app is signing in, and this browser isn't left signed in for the next
 * person. Back to the app where it can open; Sign in for anyone else.
 */
function SignedOutAfterLink({ serverName, app, onSignIn }: { serverName?: string; app: { name?: string; platform?: string }; onSignIn: () => void }) {
  const here = onAppPlatform(app.platform, navigator.userAgent, navigator.maxTouchPoints)
  return (
    <Card serverName={serverName} title={`${app.name || 'The app'} is signed in`} sub="The app is signing in now, and this page has signed out.">
      <div className="flex flex-col gap-3">
        {here && <a href={APP_LINK} className="btn btn-primary btn-lg w-full">Back to the app</a>}
        <button type="button" onClick={onSignIn} className={`btn btn-lg w-full${here ? '' : ' btn-primary'}`}>Sign in</button>
      </div>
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
