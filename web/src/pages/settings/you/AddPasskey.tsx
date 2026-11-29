import { useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { addPasskey, renamePasskey, startPasskey } from '../../../api/passkeys'
import { UNAUTHORIZED_EVENT } from '../../../api/client'
import { useAuth } from '../../../authContext'
import { loadCeremony, usePasskeyConfirm, usePasskeySupport, usePasswordConfirm } from '../../../components/passkeys'
import { Button, Card, Field, Message, Outcome, Spinner, fieldInput } from '../../../components/settings/Frame'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { useGo } from '../../../components/settings/hooks'
import { forgetAfterAdd, passkeyFailure, passkeyMessage, type PasskeyMessage } from '../../../lib/passkeys'
import { grantUntil, subscribeGrant } from '../../../lib/passwordGrant'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { ADD_PASSKEY_STEPS, cantUseHere, resolveAddPasskeyStep } from '../../../lib/youSettings'
import { clearAddPasskey, noteMade, noteNamed, useAddPasskey } from './passkeyStore'

const crumbs = settingsCrumbs('account', { label: 'Add a passkey' })
const stepHref = (key?: string) => settingsHref('account', 'passkeys', 'add', key)
const GUIDE = 'https://watchmy.media/guide/own-domain'

/**
 * Add a passkey: Check it's you → Create it → Name it → Added. A passkey
 * is a way in that outlives this sign-in, so the flow first asks who the
 * person is, at home too; someone who confirmed in the last ten minutes on
 * this sign-in starts at Create it. The passkey is saved at Create it, so
 * Name it only renames it, and leaving there loses nothing.
 */
export function AddPasskeyFlow({ step: requested }: { step?: string }) {
  const auth = useAuth()
  const go = useGo()
  const { support } = usePasskeySupport()
  const flow = useAddPasskey()
  const until = useSyncExternalStore(subscribeGrant, grantUntil)
  // Confirmed when the flow opened, or since: the step doesn't move under
  // the person when the ten minutes run out; Create it says so instead.
  const [opened] = useState(() => Date.now())
  const step = resolveAddPasskeyStep(requested, { confirmed: until > opened, made: !!flow.made, named: flow.named })
  // Only while the server has passkeys on: older servers and config's switch hide them.
  const on = !!auth.passkeysOn
  useEffect(() => {
    if (!on) go(settingsHref('account'), { replace: true })
    else if (support.ok && step.key !== requested) go(stepHref(step.key), { replace: true })
  }, [go, on, requested, step.key, support.ok])
  if (!on) return null
  if (!support.ok) return <CantAddHere />
  if (step.key === 'check') return <CheckStep />
  if (step.key === 'create') return <CreateStep />
  if (step.key === 'name') return <NameStep />
  return <AddedStep />
}

function Frame({ current, ...rest }: { current: string; title: ReactNode; lede?: ReactNode; help?: ReactNode; back?: FooterAction; skip?: FooterAction; next?: FooterAction; extra?: ReactNode; finished?: 'ok'; children?: ReactNode }) {
  return <FlowFrame tab="account" crumbs={crumbs} steps={ADD_PASSKEY_STEPS} current={current} stepHref={stepHref} {...rest} />
}

const cancel: FooterAction = { label: 'Cancel', href: settingsHref('account') }

function signedOut(e: unknown) {
  if (passkeyFailure(e) !== 'signed-out') return false
  window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
  return true
}

/** Opened at an address or in a browser where no passkey can be made. */
function CantAddHere() {
  const { support } = usePasskeySupport()
  const why = cantUseHere(support, location.origin, false)!
  return (
    <FlowFrame tab="account" crumbs={crumbs} title="A passkey can’t be added here" next={{ label: 'Back to Account & devices', href: settingsHref('account') }}>
      <Message title={why.title} className="max-w-xl">
        {why.body}{why.guide && <> <a href={GUIDE} target="_blank" rel="noreferrer">How to give the server an https address<span className="sr-only"> (opens in a new tab)</span></a></>}
      </Message>
    </FlowFrame>
  )
}

const whatItIs = (
  <>
    <h4>What a passkey is</h4>
    <p>Your phone, computer or password manager keeps it, and unlocks it with your fingerprint, face or screen lock. This server keeps only its public half, which can’t sign in by itself.</p>
  </>
)

/** Step 1: the password again, or a passkey already made here. */
function CheckStep() {
  const auth = useAuth()
  const go = useGo()
  const { support } = usePasskeySupport()
  const hasOne = support.ok && (auth.passkeysHere ?? 0) > 0
  const [mode, setMode] = useState<'passkey' | 'password'>(hasOne ? 'passkey' : 'password')
  const pw = usePasswordConfirm()
  const pk = usePasskeyConfirm('confirm')
  const onwards = () => go(stepHref('create'))
  const name = auth.user?.name ?? ''
  const switchTo = (to: 'passkey' | 'password') => { pk.clear(); setMode(to) }
  return (
    <Frame
      current="check"
      title="Check it’s you"
      lede={mode === 'password'
        ? 'A passkey is a new way in to your account, so first enter your password. This is asked at home too.'
        : 'A passkey is a new way in to your account, so first check it’s you. This is asked at home too.'}
      help={whatItIs}
      back={cancel}
      next={mode === 'password'
        ? { label: 'Continue', busy: pw.checking, busyLabel: 'Checking…', disabled: pw.wait > 0, onClick: () => void pw.submit().then((ok) => { if (ok) onwards() }) }
        : undefined}
    >
      {mode === 'password' ? (
        <div className="max-w-md">
          {/* Lets a password manager tell which account the password is for. */}
          <input type="text" name="username" autoComplete="username" value={name} readOnly hidden />
          <Field label={`Password for ${name}`} error={pw.wait > 0 ? undefined : pw.error || undefined}>
            {(p) => <input {...p} type="password" value={pw.password} onChange={(e) => pw.setPassword(e.target.value)} autoComplete="current-password" maxLength={256} autoFocus readOnly={pw.checking} className={fieldInput} />}
          </Field>
          {hasOne && (
            <p className="mt-3 text-sm text-neutral-400">
              <button type="button" onClick={() => switchTo('passkey')} className="min-h-[32px] font-medium text-neutral-100 underline underline-offset-2">Use a passkey instead</button>
            </p>
          )}
          {pw.wait > 0 && <Message tone="warn" title={pw.error} className="mt-4">Continue is off until the countdown ends.</Message>}
        </div>
      ) : (
        <div className="max-w-xl space-y-4">
          <Card padded>
            <h3 className="font-semibold">Use a passkey you already have</h3>
            <p className="mt-1 text-sm text-neutral-400">Or enter your password.</p>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button variant="primary" busy={pk.busy} busyLabel="Waiting…" onClick={() => void pk.run().then((ok) => { if (ok) onwards() })}>Use a passkey</Button>
              <Button disabled={pk.busy} onClick={() => switchTo('password')}>Use your password instead</Button>
            </div>
          </Card>
          {pk.busy && <Waiting>Follow its window to choose your passkey.</Waiting>}
          {pk.problem && <Message tone={pk.problem.tone} title={pk.problem.title} focus>{pk.problem.body}</Message>}
        </div>
      )}
    </Frame>
  )
}

/** While the browser's own window is open, which the page can't draw. */
function Waiting({ children }: { children: ReactNode }) {
  return (
    <Message title={<span className="inline-flex items-center gap-2"><Spinner className="text-accent" />Waiting for your browser</span>}>
      {children}
    </Message>
  )
}

/** Step 2: the browser makes the passkey, and the server keeps its public half. */
function CreateStep() {
  const auth = useAuth()
  const go = useGo()
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<PasskeyMessage | null>(null)
  const site = location.hostname
  const create = async () => {
    setBusy(true)
    setProblem(null)
    try {
      const ceremony = await loadCeremony()
      const { result } = await ceremony.runCeremony({ kind: 'create', start: startPasskey, finish: addPasskey })
      noteMade({ id: result.id, name: result.name, synced: result.synced, site: result.site })
      void qc.invalidateQueries({ queryKey: ['passkeys'] })
      void auth.refresh()
      go(stepHref('name'))
    } catch (e) {
      // Refused for certain, signed out included: the password manager can drop what it just made.
      const made = forgetAfterAdd(e)
      const told = made ? await loadCeremony().then((m) => m.forgetPasskey(made), () => false) : false
      if (signedOut(e)) return
      setProblem(passkeyMessage(e, 'add', site, told))
      setBusy(false)
    }
  }
  const again = problem && ['closed', 'exists', 'unknown', 'refused', 'taken', 'unreachable', 'expired', 'browser', 'other', 'throttled'].includes(problem.failure)
  return (
    <Frame
      current="create"
      title="Create your passkey"
      lede="Your browser asks where to keep it, then for your fingerprint, face or screen lock. Nothing is added to your account until you finish."
      help={
        <>
          <h4>Where to keep it</h4>
          <p>One kept by iCloud Keychain, Google Password Manager or another password manager follows you to your other devices. One kept on a security key stays on that key.</p>
        </>
      }
      back={cancel}
      next={{ label: 'Create passkey', busy, busyLabel: 'Creating…', onClick: () => void create() }}
    >
      <div className="max-w-xl space-y-4">
        <Card padded>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-sm">
            <dt className="text-neutral-400">For</dt>
            <dd className="break-words">{auth.user?.name}</dd>
            <dt className="text-neutral-400">Works at</dt>
            <dd className="break-words [overflow-wrap:anywhere]">{site}</dd>
          </dl>
        </Card>
        {busy && <Waiting>Follow its window. This page moves on when you finish.</Waiting>}
        {problem && (
          <Message tone={problem.tone} title={problem.title} focus
            actions={problem.failure === 'confirm'
              ? <Button small onClick={() => go(stepHref('check'))}>Check it’s you</Button>
              : again && <Button small onClick={() => void create()}>Try again</Button>}>
            {problem.body}
          </Message>
        )}
      </div>
    </Frame>
  )
}

/** Step 3: the passkey is saved; a name tells it apart later. */
function NameStep() {
  const go = useGo()
  const qc = useQueryClient()
  const made = useAddPasskey().made ?? { id: '', name: '', synced: false, site: '' }
  const [name, setName] = useState(made.name)
  const [saving, setSaving] = useState(false)
  const [problem, setProblem] = useState<'empty' | 'failed' | null>(null)
  const done = () => go(stepHref('added'))
  const keep = () => { noteNamed(); done() }
  const save = async () => {
    const wanted = name.trim()
    if (!wanted) return setProblem('empty')
    if (wanted === made.name) return keep()
    setSaving(true)
    setProblem(null)
    try {
      const p = await renamePasskey(made.id, wanted)
      noteNamed(p.name)
      void qc.invalidateQueries({ queryKey: ['passkeys'] })
      done()
    } catch {
      setProblem('failed')
      setSaving(false)
    }
  }
  return (
    <Frame
      current="name"
      title="Name it"
      lede="So you can tell your passkeys apart later. Only you see the name."
      skip={{ label: 'Keep this name', onClick: keep, disabled: saving }}
      next={{ label: 'Save name', busy: saving, busyLabel: 'Saving…', onClick: () => void save() }}
    >
      <div className="max-w-xl space-y-5">
        <Message tone="ok" title="Your passkey is saved">It’s on your account now, whatever you do on this step.</Message>
        <div className="max-w-md">
          <Field label="Name" hint="Up to 64 characters." error={problem === 'empty' ? 'Type a name, or choose Keep this name.' : undefined}>
            {(p) => <input {...p} value={name} onChange={(e) => { setName(e.target.value); setProblem(null) }} maxLength={64} autoFocus autoComplete="off" spellCheck={false} className={fieldInput} />}
          </Field>
        </div>
        {problem === 'failed' && (
          <Message tone="err" title="Couldn’t save the name" focus>
            Your passkey is saved as {made.name}. Try again, or rename it later under Account &amp; devices.
          </Message>
        )}
      </div>
    </Frame>
  )
}

/** Step 4: what changed, and the two things people get wrong. */
function AddedStep() {
  const auth = useAuth()
  const go = useGo()
  const made = useAddPasskey().made
  if (!made) return null
  return (
    <Frame
      current="added"
      finished="ok"
      title="Passkey added"
      lede={`${made.name} · ${made.synced ? 'synced' : 'on one device'} · works at ${made.site}.`}
      extra={<Button onClick={() => { clearAddPasskey(); go(stepHref()) }} className="flex-1 sm:flex-none">Add another</Button>}
      next={{ label: 'Back to Account & devices', href: settingsHref('account') }}
    >
      <Outcome
        changed={[
          `You can sign in at ${made.site} with this passkey.`,
          auth.user?.isAdmin && 'Away from home, you can use it where server settings ask for your password.',
          'Your password still works.',
        ]}
        next={[
          'Next time, choose Sign in with a passkey, or pick it from the name field.',
          'It works at this address only. If you open the server at another address, add one there.',
          'On a device that doesn’t hold it, use your phone by QR code, or your password.',
        ]}
      />
    </Frame>
  )
}
