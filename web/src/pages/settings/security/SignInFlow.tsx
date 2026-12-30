import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { checkChallenge, settingsQuery, useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Card, Choice, Field, HrefLink, LoadingRows, Message, Outcome, Pill, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { SignInCheck } from '../../../components/SignInCheck'
import { PROTECTION_STEPS, keysRefusal, protectionAddress, protectionHref, protectionTitle, resolveProtection, type KeysRefusal } from '../../../lib/securitySettings'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { CHECKS, CHECK_PROVIDERS, checkProvider, type CheckProvider } from '../../../lib/checkProviders'
import { leavingFlow, noteTurnedOff, setFlowFlags, setLeavingFlow, useFlowFlags } from './store'
import { TurnOffProtectionDialog } from './TurnOffDialogs'
import { Icon, OpensElsewhere } from '../../../components/Icon'

const hub = settingsHref('security')

type Common = Pick<Parameters<typeof FlowFrame>[0], 'tab' | 'crumbs' | 'steps' | 'stepHref' | 'current' | 'arrived' | 'phoneLine'>

/**
 * Where these steps are drawn: Security's own task, or a step of another
 * that holds them (Away from home), with its own addresses, stepper and ways
 * out. The steps and their rules are the same in both.
 */
export type ProtectionPlace = {
  /** A step's address, as `protectionHref` is Security's. */
  href: (check: CheckProvider | null, step: string) => string
  /** The breadcrumb and stepper a step is drawn with, in place of Security's. */
  frame?: (step: string, check: CheckProvider | null) => Omit<Common, 'tab'>
  /** Back from Choose a check, which Security's task starts with. */
  firstBack?: FooterAction
  /** Leaving before the keys are saved: Security's Cancel, or the other task's Skip for now. */
  leave: FooterAction
  /** Said beside `leave`: what leaving now leaves. */
  leaveNote?: ReactNode
  /** Offers `leave` on Enter the keys too. */
  leaveFromKeys?: boolean
  /**
   * Where turning protection off again on Try it goes, whether Security's
   * hub says it's off, and what the other task notes of it on the way.
   */
  afterOff: { href: string; note: boolean; then?: () => void }
  /** Help beside every step, in place of each step's own. */
  help?: (check: CheckProvider | null) => ReactNode
  /** Back names the step before by its title, as another task's steps do. */
  backByTitle?: boolean
  /** Enter the keys names the check chosen, with a link to choose another. */
  namesCheck?: boolean
  /** Where to go on from a check set in config.yaml, in place of Back to Security. */
  onward?: FooterAction
}

const SECURITY: ProtectionPlace = { href: protectionHref, leave: { label: 'Cancel', href: hub }, afterOff: { href: hub, note: true } }
const Place = createContext<ProtectionPlace>(SECURITY)
const usePlace = () => useContext(Place)

/** The step before, by its label in Security's stepper or by its title in another task's. */
function backLabel(place: ProtectionPlace, step: string, check: CheckProvider | null) {
  return place.backByTitle ? protectionTitle(step, check) : PROTECTION_STEPS.find((s) => s.key === step)!.label
}

/** The line beside Skip for now, at the footer's right and over the buttons on phones. */
function LeaveNote({ children }: { children: ReactNode }) {
  return <span className="order-first basis-full text-[12.5px] leading-tight text-neutral-400 sm:order-none sm:max-w-[27rem] sm:basis-auto sm:text-right">{children}</span>
}

/**
 * Turn on sign-in protection: Choose a check → Get keys → Enter keys →
 * Try it → On, in the chosen check's words. Switching to the other check is
 * the same flow from its Get keys. Enter keys saves (the server checks the
 * secret with the check's company first, so a wrong key can't lock anyone
 * out, and forgets the other check's keys in the same write). Try it comes
 * while still signed in, as the safeguard against a key that passes the
 * check but fails for this address.
 */
export function SignInProtectionFlow({ step: requestedStep, rest, place = SECURITY }: { step?: string; rest?: string; place?: ProtectionPlace }) {
  const go = useGo()
  const settings = useQuery(settingsQuery)
  const flags = useFlowFlags()
  const ch = settings.data?.challenge
  const saved = checkProvider(ch?.provider)
  const address = protectionAddress(requestedStep, rest)
  // While Try it turns protection off on the way back to the hub, it stays on screen.
  const holding = leavingFlow() && address.check ? PROTECTION_STEPS.find((s) => s.key === address.step) : undefined
  const resolved = ch ? (holding ? { check: address.check, step: holding } : resolveProtection(address, { saved, enabled: ch.enabled, ...flags })) : null
  const offered = ch && !ch.fromConfig && !ch.disabled
  const target = resolved && place.href(resolved.check, resolved.step.key)
  // The address as it is, not as this flow would write it: a check it doesn't
  // know, or a step another task draws as its own (Away from home's On is its
  // next step), is written like the step it opens, and has to be moved there.
  const at = useRouterState({ select: (s) => s.location.pathname })
  useEffect(() => {
    if (target && offered && new URL(target, window.location.origin).pathname !== at) go(target, { replace: true })
  }, [go, offered, at, target])

  if (!ch || !offered || !resolved) {
    const block = saved ? `auth.${saved}` : 'auth.turnstile or auth.recaptcha'
    return (
      <FlowFrame tab="security" crumbs={settingsCrumbs('security', { label: 'Turn on sign-in protection' })} {...place.frame?.('choose', saved)} title={ch ? 'Sign-in protection is set in config.yaml' : 'Turn on sign-in protection'} next={place.onward ?? { label: 'Back to Security', href: hub }}>
        {settings.isPending ? <LoadingRows rows={2} />
          : settings.isError ? <Message tone="err" title="Couldn’t read the security settings">{errorText(settings.error)}</Message>
          : ch?.fromConfig ? <Message title="Set in config.yaml">The keys come from <code>{block}</code> in config.yaml or the environment, so they can’t be changed here, nor the check switched. Change them there and restart the server.</Message>
          : <Message tone="warn" title="Turned off in config.yaml"><code>auth.turnstile.disabled</code> or <code>auth.recaptcha.disabled</code> is set in config.yaml or the environment, so sign-in protection stays off whatever keys are saved. Remove it there and restart the server first.</Message>}
      </FlowFrame>
    )
  }

  const check = resolved.check
  // Switching: another check is on, and this flow is for the other.
  const switchingFrom = ch.enabled && saved && check && saved !== check ? saved : null
  const crumbs = settingsCrumbs('security', { label: switchingFrom && check ? `Switch to ${CHECKS[check].title}` : 'Turn on sign-in protection' })
  const common = (step: string): Common => ({ tab: 'security', crumbs, steps: PROTECTION_STEPS, current: step, stepHref: (key) => place.href(check, key), ...place.frame?.(step, check) })
  const on = ch.enabled ? saved : null
  const mine = saved === check
  let body: ReactNode
  if (!check || resolved.step.key === 'choose') body = <ChooseStep common={common('choose')} on={on} />
  else if (resolved.step.key === 'get') body = <GetKeysStep common={common('get')} check={check} />
  else if (resolved.step.key === 'keys') body = <KeysStep common={common('keys')} check={check} siteKey={mine ? ch.siteKey ?? '' : ''} secretHint={mine ? ch.secretKeyHint : undefined} switchingFrom={switchingFrom} />
  else if (resolved.step.key === 'try') body = <TryStep common={common('try')} check={check} siteKey={ch.siteKey ?? ''} />
  else body = <OnStep common={common('on')} check={check} />
  return <Place.Provider value={place}>{body}</Place.Provider>
}

/** Choose a check: two cards, neither marked as the one to pick. */
function ChooseStep({ common, on }: { common: Common; on: CheckProvider | null }) {
  const go = useGo()
  const place = usePlace()
  const [chosen, setChosen] = useState<CheckProvider | null>(null)
  const words: Record<CheckProvider, string> = {
    turnstile: 'Free with no monthly limit. Needs a Cloudflare account.',
    recaptcha: 'Free for 10,000 sign-in checks a month. Needs a Google Cloud project.',
  }
  return (
    <FlowFrame
      {...common}
      title={protectionTitle('choose', null)}
      lede="The sign-in page shows it before a password is tried. One is on at a time, and you can switch later."
      back={place.firstBack}
      skip={place.leave}
      extra={place.leaveNote && <LeaveNote>{place.leaveNote}</LeaveNote>}
      help={place.help?.(chosen)}
      next={{ label: 'Continue to keys', disabled: !chosen, reason: 'Choose a check.', onClick: () => chosen && go(place.href(chosen, 'get')) }}
    >
      <fieldset className="max-w-xl">
        <legend className="sr-only">Sign-in check</legend>
        {CHECK_PROVIDERS.map((p) => (
          <Choice key={p} name="sign-in-check" value={p} checked={chosen === p} onChange={() => setChosen(p)} title={<>{CHECKS[p].title}{on === p && <span className="ml-2 align-middle"><Pill tone="ok">On now</Pill></span>}</>}>
            {words[p]}
          </Choice>
        ))}
      </fieldset>
    </FlowFrame>
  )
}

/** The link to where each check's keys are made, opening in a new tab. */
function Outside({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="text-neutral-100 underline">
      {children}
      <OpensElsewhere />
    </a>
  )
}

function GetKeysStep({ common, check }: { common: Common; check: CheckProvider }) {
  const go = useGo()
  const place = usePlace()
  const host = window.location.hostname
  const address = <code className="break-all text-neutral-100">{host}</code>
  const google = check === 'recaptcha'
  return (
    <FlowFrame
      {...common}
      title={protectionTitle('get', check)}
      lede={google
        ? 'reCAPTCHA is free for 10,000 sign-in checks a month. You need a Google account and a Google Cloud project, which making the key sets up if you have none.'
        : 'Turnstile is free. You need a Cloudflare account and about three minutes.'}
      back={{ label: backLabel(place, 'choose', check), href: place.href(null, 'choose') }}
      skip={place.leave}
      extra={place.leaveNote && <LeaveNote>{place.leaveNote}</LeaveNote>}
      next={{ label: 'I have my keys', onClick: () => { setFlowFlags({ gotKeys: check }); go(place.href(check, 'keys')) } }}
      help={place.help ? place.help(check) : <>
        <h4>Who sees it?</h4>
        <p>Browsers, on the sign-in and setup pages. The TV and phone apps pair with a code instead.</p>
        <h4>Home network only?</h4>
        <p>You don’t need this if the server can’t be reached from the internet.</p>
        {google && <>
          <h4>Google’s free checks</h4>
          <p>The 10,000 a month are shared by every site in your Google organization. Past them, without billing, sign-in is refused until the month turns.</p>
        </>}
      </>}
    >
      <Card padded>
        <ol className="list-decimal space-y-2 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
          {google ? <>
            <li>Open <Outside href="https://console.cloud.google.com/security/recaptcha">Google Cloud › Fraud Defense</Outside>, or <Outside href="https://www.google.com/recaptcha/admin/create">google.com/recaptcha/admin/create</Outside>, and create a key.</li>
            <li>Choose Challenge (v2), then the “I’m not a robot” checkbox.</li>
            <li>Add the address people use to reach this server, such as {address}, and leave domain verification on.</li>
            <li>Open the key’s Integration tab › Use legacy key, and keep the page open: the next step asks for the site key and the legacy secret key.</li>
          </> : <>
            <li>Open <Outside href="https://dash.cloudflare.com/?to=/:account/turnstile">dash.cloudflare.com › Turnstile</Outside> and choose Add widget.</li>
            <li>Add the address people use to reach this server, such as {address}.</li>
            <li>Choose Managed, then Create.</li>
            <li>Keep the page open: the next step asks for the site key and the secret key.</li>
          </>}
        </ol>
      </Card>
    </FlowFrame>
  )
}

function KeysStep({ common, check, siteKey, secretHint, switchingFrom }: { common: Common; check: CheckProvider; siteKey: string; secretHint?: string; switchingFrom: CheckProvider | null }) {
  const update = useUpdateSettings()
  const place = usePlace()
  const [site, setSite] = useState(siteKey)
  const [secret, setSecret] = useState('')
  const [refusal, setRefusal] = useState<KeysRefusal | null>(null)
  const [saved, setSaved] = useState(false)
  const dirty = !saved && (site !== siteKey || secret !== '')
  const { company, title } = CHECKS[check]
  // A full load, so the page's Content-Security-Policy lets the check's
  // widget in now that it is on. It runs once the leave check is off.
  const tryIt = place.href(check, 'try')
  useEffect(() => {
    if (saved) window.location.assign(tryIt)
  }, [tryIt, saved])
  const save = () => {
    if (!site.trim()) return setRefusal({ field: 'site', text: 'Enter the site key.' })
    if (!secret.trim() && !secretHint) return setRefusal({ field: 'secret', text: 'Enter the secret key too.' })
    setRefusal(null)
    update.mutate(
      { challenge: { provider: check, siteKey: site.trim(), secretKey: secret.trim() || undefined } },
      {
        onSuccess: () => { setFlowFlags({ tried: false }); setSaved(true) },
        onError: (error) => { if (visibleConfirmationError(error)) setRefusal(keysRefusal(error, check)) },
      },
    )
  }
  // A refusal with a title is the step's message, above the footer; one without is the field's.
  const fieldError = (f: 'site' | 'secret') => (refusal?.field === f && !refusal.title ? refusal.text : undefined)
  const secretHelp = [
    check === 'recaptcha' ? 'The legacy secret key, from the key’s Integration tab › Use legacy key.' : '',
    secretHint ? `Leave it empty to keep the saved one, ending ${secretHint.replace(/^…/, '')}.` : '',
  ].filter(Boolean).join(' ')
  return (
    <FlowFrame
      {...common}
      title={protectionTitle('keys', check)}
      lede={`The secret key is checked with ${company} before anything is saved, so a wrong key can’t lock anyone out.`}
      back={{ label: backLabel(place, 'get', check), href: place.href(check, 'get') }}
      skip={place.leaveFromKeys ? { ...place.leave, disabled: update.isPending || saved } : undefined}
      extra={place.leaveFromKeys && place.leaveNote && <LeaveNote>{place.leaveNote}</LeaveNote>}
      help={place.help?.(check)}
      next={{ label: 'Check and save', guarded: true, busy: update.isPending || saved, busyLabel: saved ? 'Opening the check…' : `Checking with ${company}…`, onClick: save }}
    >
      <LeaveCheck when={dirty && !update.isPending} what="The keys you typed aren’t saved, and sign-in works as before." />
      {switchingFrom && (
        <Message className="mb-5 max-w-2xl">Saving replaces {CHECKS[switchingFrom].title} with {title}. Until {company} accepts the secret key, {CHECKS[switchingFrom].title} stays on.</Message>
      )}
      <div className="max-w-xl">
        {place.namesCheck && (
          <p className="mb-4 text-[13.5px] text-neutral-400">
            Sign-in check: <b className="font-semibold text-neutral-100">{title}</b> · <HrefLink href={place.href(null, 'choose')} className="underline decoration-line-2 underline-offset-[3px] hover:text-neutral-100">Choose another</HrefLink>
          </p>
        )}
        <Field label="Site key" error={fieldError('site')}>
          {(props) => <input {...props} value={site} onChange={(e) => { setSite(e.target.value); setRefusal(null) }} autoComplete="off" spellCheck={false} disabled={update.isPending} className={`${fieldInput} font-mono`} />}
        </Field>
        <Field label="Secret key" hint={secretHelp || undefined} error={fieldError('secret')}>
          {(props) => <input {...props} type="password" value={secret} onChange={(e) => { setSecret(e.target.value); setRefusal(null) }} autoComplete="off" spellCheck={false} disabled={update.isPending} className={`${fieldInput} font-mono`} />}
        </Field>
      </div>
      {refusal && refusal.title && (
        <Message tone={refusal.title === 'Set in config.yaml' ? 'info' : 'err'} title={refusal.title} className="mt-6 max-w-2xl" focus>{refusal.text}</Message>
      )}
    </FlowFrame>
  )
}

type CheckResult = { ok: true; message: string } | { ok: false; message: string; widget?: boolean }

function TryStep({ common, check, siteKey }: { common: Common; check: CheckProvider; siteKey: string }) {
  const go = useGo()
  const place = usePlace()
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<CheckResult | null>(null)
  const [turningOff, setTurningOff] = useState(false)
  const host = <code>{window.location.hostname}</code>
  const { company, title } = CHECKS[check]
  const google = check === 'recaptcha'
  const again = () => { setResult(null); setAttempt((n) => n + 1) }
  return (
    <FlowFrame
      {...common}
      title={protectionTitle('try', check)}
      lede="This is what people will see on the sign-in page. If it doesn’t pass, turn protection off again before you sign out."
      skip={{ label: 'Turn it off again', onClick: () => setTurningOff(true) }}
      next={{
        label: 'It works, finish',
        disabled: !result?.ok,
        reason: 'Finish once the check passes.',
        onClick: () => { setFlowFlags({ tried: true }); go(place.href(check, 'on')) },
      }}
      help={place.help?.(check)}
    >
      <Card padded className="max-w-sm">
        <SignInCheck
          provider={check}
          siteKey={siteKey}
          action="settings"
          resetKey={attempt}
          onToken={(token) => {
            if (!token) return
            void checkChallenge(token)
              .then((r) => setResult(r.ok ? { ok: true, message: r.message } : { ok: false, message: r.message }))
              .catch((e: unknown) => setResult({ ok: false, message: errorText(e) }))
          }}
          onError={() => setResult({ ok: false, widget: true, message: '' })}
        />
        {result?.ok && <p className="mt-2 flex flex-wrap items-center gap-2 text-sm text-neutral-300" role="status"><Pill tone="ok"><Icon name="check" size={12} strokeWidth={2.8} />Success</Pill> {title}</p>}
        {google && !result?.ok && (
          <p className="mt-2 text-[13px] text-neutral-400">If the box shows an error for the site owner, the key isn’t set up for {host}, or it isn’t an “I’m not a robot” checkbox key.</p>
        )}
      </Card>
      {result && !result.ok && (
        <Message
          tone="err"
          className="mt-6 max-w-2xl"
          focus
          title={result.widget ? 'The check didn’t load' : `${company} didn’t accept the check`}
          actions={<Button small onClick={again}>Try again</Button>}
        >
          {result.widget
            ? google
              ? <>The key isn’t set up for {host}, or it isn’t an “I’m not a robot” checkbox key. Add that address to the key in Google Cloud, or make a Challenge (v2) checkbox key, and try again, or turn protection off.</>
              : <>The widget isn’t set up for {host}. Add that address to the widget in Cloudflare and try again, or turn protection off.</>
            : <>{result.message} Try again, or turn protection off.</>}
        </Message>
      )}
      {turningOff && (
        <TurnOffProtectionDialog
          check={check}
          onClose={() => setTurningOff(false)}
          onStart={() => setLeavingFlow(true)}
          onFailed={() => setLeavingFlow(false)}
          onDone={() => { if (place.afterOff.note) noteTurnedOff(check); place.afterOff.then?.(); go(place.afterOff.href, { replace: true }) }}
        />
      )}
    </FlowFrame>
  )
}

function OnStep({ common, check }: { common: Common; check: CheckProvider }) {
  return (
    <FlowFrame
      {...common}
      finished="ok"
      title={protectionTitle('on', check)}
      lede={CHECKS[check].title}
      next={{ label: 'Back to Security', href: hub }}
    >
      <Outcome
        changed={['The sign-in page shows the check before the password is sent.', 'The sidebar shows Security · On.']}
        next={[
          'People already signed in aren’t affected.',
          'The TV and phone apps pair with a code and never see the check.',
          check === 'recaptcha' && 'Google gives 10,000 checks a month free, across your Google organization. Security shows about how many this server has used.',
          <>If sign-in ever breaks, <code>auth.{check}.disabled</code> in config.yaml turns it off.</>,
        ]}
      />
    </FlowFrame>
  )
}
