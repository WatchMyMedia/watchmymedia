import { useEffect, useId, useState, type ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { checkOutsideAddress, settingsQuery, useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { useAuth } from '../../../authContext'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Choice, Field, LoadingRows, Message, fieldInput } from '../../../components/settings/Frame'
import { errorText, useAway, useGo } from '../../../components/settings/hooks'
import { useKeepFrom, withFrom } from '../../../components/settings/taskFrom'
import { TickedOutcome } from '../../../components/settings/TickedOutcome'
import { useRouterState } from '@tanstack/react-router'
import {
  addressRefusal,
  addressSave,
  awayDone,
  awayHref,
  awayProtectionHref,
  awaySteps,
  awayStep,
  hereWords,
  hostOf,
  protectionWhere,
  typedMistake,
} from '../../../lib/awayFromHome'
import { CHECKS, checkProvider, type CheckProvider } from '../../../lib/checkProviders'
import { remoteAdminRefusal } from '../../../lib/securitySettings'
import { addressNote, pageOrigin, readAddress } from '../../../lib/serverAddress'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { SignInProtectionFlow, type ProtectionPlace } from './SignInFlow'
import { setLeavingFlow } from './store'
import { TurnOffRemoteAdminDialog } from './TurnOffDialogs'
import type { components } from '../../../api/schema'

type Settings = components['schemas']['Settings']
type Frame = Pick<Parameters<typeof FlowFrame>[0], 'tab' | 'crumbs' | 'steps' | 'current' | 'stepHref'>

const hub = settingsHref('security')
const crumbs = settingsCrumbs('security', { label: 'Away from home' })
const SKIP_ADDRESS = 'If you skip: invitations carry no address, and sign-in protection can’t be tried.'
const SKIP_PROTECTION = 'If you skip: sign-in protection stays off.'

/** An address, drawn as one. */
const Mono = ({ children }: { children: ReactNode }) => <span className="font-mono text-[.93em] [overflow-wrap:anywhere]">{children}</span>

/** A server's name in a heading or a button, which breaks anywhere rather than run past the edge. */
const Host = ({ children }: { children: ReactNode }) => <span className="[overflow-wrap:anywhere]">{children}</span>

/** "If you skip: …", beside Skip for now at the footer's right, and over the buttons on phones. */
function SkipNote({ children }: { children: ReactNode }) {
  return <span className="order-first basis-full text-[12.5px] leading-tight text-neutral-400 sm:order-none sm:max-w-[27rem] sm:basis-auto sm:text-right">{children}</span>
}

/**
 * Away from home: Address → Sign-in protection → Admin settings from
 * anywhere → Done. The address is saved only once the server has found
 * itself at it. Sign-in protection is Security's own task, its steps drawn
 * under this one's second, and can be tried only at that address; admin
 * settings from anywhere can be turned on only from home. Every step can be
 * skipped, and each is still on its own tab.
 */
export function AwayFlow({ step, rest }: { step?: string; rest?: string }) {
  const settings = useQuery(settingsQuery)
  const go = useGo()
  const keep = useKeepFrom()
  const current = awayStep(step)
  useEffect(() => {
    if (current !== step) go(keep(awayHref(current)), { replace: true })
  }, [current, step, go, keep])
  // Turning protection off on its Try it step comes here; nothing is on the way out by now.
  useEffect(() => { if (current !== 'protection') setLeavingFlow(false) }, [current])
  const frame: Frame = { tab: 'security', crumbs, steps: awaySteps(), current, stepHref: (k) => keep(awayHref(k)) }
  const s = settings.data
  if (settings.isError)
    return (
      <FlowFrame {...frame} title="Away from home" next={{ label: 'Try again', onClick: () => void settings.refetch() }}>
        <Message tone="err" title="Couldn’t read the settings">{errorText(settings.error, 'Nothing was changed. Check your connection, then try again.')}</Message>
      </FlowFrame>
    )
  if (!s || current !== step) return <FlowFrame {...frame} title="Away from home"><LoadingRows rows={3} /></FlowFrame>
  if (current === 'address') return <AddressStep frame={frame} s={s} />
  if (current === 'protection') return <ProtectionStep frame={frame} s={s} rest={rest} />
  if (current === 'admin') return <AdminStep frame={frame} s={s} />
  return <DoneStep frame={frame} s={s} />
}

function AddressHelp() {
  return (
    <>
      <h4>Getting a name</h4>
      <p>A name that points at your home, with https in front: a reverse proxy, a tunnel, or your tailnet’s https. <a href="https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/remote-access.md" target="_blank" rel="noreferrer" className="underline">The guide walks through each</a>.</p>
      <h4>No name yet?</h4>
      <p>Skip this step. Sign-in protection and passkeys need the name, so they wait with it.</p>
      <h4>Only on a tailnet?</h4>
      <p>Then nobody reaches this server from the open internet, and Only at home is the right answer.</p>
    </>
  )
}

/** The address: read as typed, then checked by the server, and saved only once it finds itself there. */
function AddressStep({ frame, s }: { frame: Frame; s: Settings }) {
  const go = useGo()
  const keep = useKeepFrom()
  const update = useUpdateSettings()
  const check = useMutation({ mutationFn: checkOutsideAddress })
  const kept = s.outsideAddress ?? ''
  const [typed, setTyped] = useState(kept)
  const [mistake, setMistake] = useState<string>()
  const [refusal, setRefusal] = useState<{ title?: string; body?: string }>()
  const [saved, setSaved] = useState(false)
  const below = useId()
  const origin = readAddress(typed)
  const note = origin ? addressNote(origin, pageOrigin()) : undefined
  const next = keep(awayHref('protection'))
  useEffect(() => { if (saved) go(next) }, [saved, go, next])
  const busy = check.isPending || update.isPending || saved
  const submit = async () => {
    const wrong = typedMistake(typed)
    setRefusal(undefined)
    if (wrong) return setMistake(wrong)
    let answer
    try {
      answer = await check.mutateAsync(origin!)
    } catch (error) {
      return setRefusal({ title: 'The address wasn’t checked', body: errorText(error) })
    }
    if (!answer.ok) {
      const r = addressRefusal(answer, typed)
      if (r.field) return setMistake(r.field)
      return setRefusal(r)
    }
    try {
      // The server keeps the address as it found it, and that people watch away from home.
      await update.mutateAsync(addressSave(answer.address))
      setSaved(true)
    } catch (error) {
      if (visibleConfirmationError(error)) setRefusal({ title: 'The address wasn’t saved', body: errorText(error) })
    }
  }
  return (
    <FlowFrame
      {...frame}
      title="The address people use away from home"
      lede="A name that reaches this server over https. Invitations and links carry it."
      help={<AddressHelp />}
      extra={<SkipNote>{SKIP_ADDRESS}</SkipNote>}
      skip={{ label: 'Skip for now', href: keep(awayHref('admin')), disabled: busy }}
      next={{ label: 'Check and save the address', guarded: true, busy, busyLabel: check.isPending ? 'Checking the address…' : 'Saving…', onClick: () => void submit() }}
    >
      <LeaveCheck when={origin !== kept && typed.trim() !== '' && !saved && !busy} what="The address you typed isn’t saved." />
      <div className="max-w-xl">
        {refusal && <Message tone="err" focus className="mb-4" title={refusal.title}>{refusal.body}</Message>}
        <Field label="Address" hint="With https:// in front." error={mistake}>
          {(p) => (
            <input
              {...p}
              aria-describedby={[p['aria-describedby'], below].filter(Boolean).join(' ')}
              aria-invalid={p['aria-invalid'] || !!refusal || undefined}
              type="text"
              inputMode="url"
              value={typed}
              maxLength={2048}
              placeholder="https://tv.example.net"
              autoFocus
              autoComplete="off"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              disabled={busy}
              onChange={(e) => { setTyped(e.target.value); setMistake(undefined); setRefusal(undefined) }}
              className={`${fieldInput} font-mono`}
            />
          )}
        </Field>
        {note?.tone === 'warn' && <p role="status" className="mt-2 text-sm text-warn">{note.text}</p>}
        <p id={below} className="mt-2 text-[13px] text-neutral-400">The server opens the address itself and checks that it finds itself there. Nothing is saved until it does.</p>
      </div>
    </FlowFrame>
  )
}

/**
 * Sign-in protection, at the address people sign in at: Security's own
 * steps under this one. Opened anywhere else it turns nothing on and sends
 * the admin there; with no address there is nowhere to try it; already on,
 * it says so and goes on.
 */
function ProtectionStep({ frame, s, rest }: { frame: Frame; s: Settings; rest?: string }) {
  const keep = useKeepFrom()
  const from = useRouterState({ select: (r) => new URLSearchParams(r.location.searchStr).get('from') })
  const here = pageOrigin()
  const outside = s.outsideAddress || undefined
  const ch = s.challenge
  const on = ch?.enabled ? checkProvider(ch.provider) : null
  const [part, ...under] = (rest ?? '').split('/').filter(Boolean)
  const skip: FooterAction = { label: 'Skip for now', href: keep(awayHref('admin')) }
  const back: FooterAction = { label: 'Address', href: keep(awayHref('address')) }
  const onward: FooterAction = { label: 'Continue to admin settings', href: keep(awayHref('admin')) }

  if (on && !part)
    return (
      <FlowFrame {...frame} title="Sign-in protection is on" lede={`${CHECKS[on].title} shows on the sign-in page before a password is tried.`} back={back} next={onward}>
        <p className="max-w-2xl text-[13.5px] text-neutral-400">To try it, change its keys or switch the check, open Settings › Security.</p>
      </FlowFrame>
    )
  const where = protectionWhere(here, outside)
  if (where === 'no-address')
    return (
      <FlowFrame {...frame} title="Sign-in protection waits for the address" lede="The check shows only at the name people sign in at, so it is set up there once there is one." extra={<SkipNote>{SKIP_PROTECTION}</SkipNote>} skip={skip} next={{ label: 'Add the address', href: back.href }}>
        <Message tone="info" className="max-w-2xl">Nothing has been turned on. People sign in as before.</Message>
      </FlowFrame>
    )
  if (where === 'elsewhere') {
    const there = readAddress(outside!) || outside!
    return (
      <FlowFrame
        {...frame}
        title={<>Sign-in protection is set up at <Host>{hostOf(there)}</Host></>}
        lede="The check has to pass once before it is left on, and it shows only at the name people sign in at."
        back={back}
        extra={<SkipNote>{SKIP_PROTECTION}</SkipNote>}
        skip={skip}
        next={{ label: <>Continue at <Host>{hostOf(there)}</Host></>, onClick: () => window.location.assign(`${there}${withFrom(awayHref('protection'), from)}`) }}
      >
        <div className="max-w-2xl">
          <Message tone="warn" title="You’re at another address">
            {hereWords(here).replace(here, '\u0000').split('\u0000').map((t, i) => (i ? <span key={i}><Mono>{here}</Mono>{t}</span> : t))} Nothing has been turned on. Carry on at <Mono>{there}</Mono>: you’ll sign in there and land on this step.
          </Message>
          <p className="mt-3 text-[13.5px] text-neutral-400">The address is saved. People at home sign in as before until the check has passed.</p>
        </div>
      </FlowFrame>
    )
  }
  const place: ProtectionPlace = {
    href: (check, p) => keep(awayProtectionHref(check, p)),
    frame: (p, check) => ({ crumbs, steps: awaySteps(p, check), current: 'protection', stepHref: frame.stepHref }),
    firstBack: back,
    leave: skip,
    leaveNote: SKIP_PROTECTION,
    leaveFromKeys: true,
    afterOff: { href: keep(awayHref('admin')), note: false },
    help: (check) => <ProtectionHelp check={check} at={hostOf(outside!)} />,
    backByTitle: true,
    namesCheck: true,
    onward,
  }
  return <SignInProtectionFlow step={part} rest={under.join('/') || undefined} place={place} />
}

function ProtectionHelp({ check, at }: { check: CheckProvider | null; at: string }) {
  return (
    <>
      <h4>The same task as in Security</h4>
      <p>Choose a check, get two keys, enter them, try the check. Its steps are counted under this one.</p>
      <h4>Who sees it?</h4>
      <p>Browsers, on the sign-in and setup pages. The TV and phone apps pair with a code instead.</p>
      <h4>Where it shows</h4>
      <p>At <Mono>{at}</Mono>{check ? `, the name you gave ${CHECKS[check].company}` : ''}.</p>
    </>
  )
}

/** Admin settings from anywhere: turned on only from home; reached from outside, it can only be left as it is or turned off. */
function AdminStep({ frame, s }: { frame: Frame; s: Settings }) {
  const go = useGo()
  const keep = useKeepFrom()
  const update = useUpdateSettings()
  const { away } = useAway()
  const remote = s.remoteAdmin
  const on = !!remote?.enabled
  const [anywhere, setAnywhere] = useState(on)
  const [turningOff, setTurningOff] = useState(false)
  const [refused, setRefused] = useState<string>()
  const done = keep(awayHref('done'))
  const locked = !!remote?.fromConfig
  const cantTurnOn = away && !on
  const save = () => {
    setRefused(undefined)
    if (anywhere === on || locked) return go(done)
    if (!anywhere) return setTurningOff(true)
    update.mutate({ remoteAdmin: true }, {
      onSuccess: () => go(done),
      onError: (error) => { if (visibleConfirmationError(error)) setRefused(remoteAdminRefusal(error)) },
    })
  }
  return (
    <FlowFrame
      {...frame}
      title="Admin settings from anywhere"
      lede="Where admins can change the server’s settings from."
      back={{ label: 'Sign-in protection', href: keep(awayHref('protection')) }}
      next={{ label: 'Save and finish', busy: update.isPending, busyLabel: 'Saving…', onClick: save }}
    >
      <fieldset className="max-w-2xl">
        <legend className="sr-only">Admin settings from anywhere</legend>
        <Choice name="admin-anywhere" value="home" checked={!anywhere} disabled={locked} onChange={() => setAnywhere(false)} title="Keep server settings at home">
          Server settings open only on your home network or tailnet. Away from home, admins watch like everyone else.
        </Choice>
        <Choice name="admin-anywhere" value="anywhere" checked={anywhere} disabled={locked || cantTurnOn} onChange={() => setAnywhere(true)} title="Let admins change server settings from anywhere, over HTTPS">
          Admins signed in over HTTPS can change server settings away from home. Risky actions ask for the password again, and each is written to the server’s log.
        </Choice>
        {locked ? (
          <Message className="mt-4" title="Set by network.remote_admin in config.yaml">This can’t be changed here. Change it in config.yaml and restart the server.</Message>
        ) : cantTurnOn ? (
          <Message tone="warn" className="mt-4" title="This can’t be turned on from here">
            You’re reaching the server from outside your home network. It can only be turned on from your home network or tailnet: that’s what keeps a stolen sign-in from opening it. Leave it off for now, or open this step from your home network or tailnet.
          </Message>
        ) : !away && (
          <p className="mt-3 text-[13.5px] text-neutral-400">This can only be turned on from your home network or tailnet, where you are now. That’s what keeps a stolen sign-in from opening it.</p>
        )}
        {refused && <Message tone="err" focus className="mt-4" title="Admin settings from anywhere stayed off">{refused}</Message>}
      </fieldset>
      {turningOff && <TurnOffRemoteAdminDialog away={away} onClose={() => setTurningOff(false)} onDone={() => { setTurningOff(false); go(done) }} />}
    </FlowFrame>
  )
}

/** Done: what is set up now, part by part, read from the server, and what follows from it. */
function DoneStep({ frame, s }: { frame: Frame; s: Settings }) {
  const auth = useAuth()
  const d = awayDone(s, !!auth.passkeysOn)
  return (
    <FlowFrame
      {...frame}
      finished={d.complete ? 'ok' : 'partial'}
      title={d.title}
      lede={d.address ? <>People can sign in at <Mono>{d.address}</Mono>.</> : 'What is left can be done later, here or on its own tab.'}
      next={{ label: 'Open Security', href: hub }}
    >
      <TickedOutcome changed={d.changed} next={d.next} />
    </FlowFrame>
  )
}
