import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { Button, Card, HubPage, ItemRow, LoadingRows, Message, Pill, SaveNote, Section, Switch } from '../../../components/settings/Frame'
import { errorText, useAway, useGo, useInstantSave } from '../../../components/settings/hooks'
import { ASKS_PASSWORD_AWAY, checksUsed, protectionHref, remoteAdminRefusal, whereYouAre } from '../../../lib/securitySettings'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { CHECKS, checkProvider, otherCheck, type CheckProvider } from '../../../lib/checkProviders'
import { noteTurnedOff, setLeavingFlow, useTurnedOffNotice } from './store'
import { TurnOffProtectionDialog, TurnOffRemoteAdminDialog } from './TurnOffDialogs'

/**
 * Settings › Security: where this browser is and what that means,
 * then sign-in protection and admin settings away from home, with the
 * complete list of what asks for the password away from home.
 */
export function SecurityHub() {
  const settings = useQuery(settingsQuery)
  const turnedOff = useTurnedOffNotice()
  useEffect(() => { setLeavingFlow(false) }, [])
  return (
    <HubPage
      crumbs={settingsCrumbs('security')}
      title="Security"
      lede="Who can sign in, and where admins can change the server’s settings from."
      banner={turnedOff && (
        <Message tone="ok" title="Sign-in protection is off" actions={<Button small variant="quiet" onClick={() => noteTurnedOff(null)}>Dismiss</Button>}>
          The sign-in page no longer shows the {CHECKS[turnedOff].company} check, and TV and phone apps can sign in with a password again.
        </Message>
      )}
    >
      <WhereYouAre />
      <Section setting="away-from-home"><AwayFromHome /></Section>
      {settings.isPending ? (
        <LoadingRows rows={2} />
      ) : settings.isError ? (
        <Message tone="err" title="Couldn’t read the security settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>
          {errorText(settings.error)}
        </Message>
      ) : (
        <>
          <Section title="Sign-in protection" setting="sign-in-protection"><SignInProtection /></Section>
          <Section title="Admin settings away from home" setting="remote-admin"><RemoteAdmin /></Section>
        </>
      )}
    </HubPage>
  )
}

/** The first card answers "why was I asked for my password?" before it is asked. */
function WhereYouAre() {
  const { away, minutes } = useAway()
  const words = whereYouAre({ away, minutes })
  return (
    <Card padded>
      <h3 className="font-semibold">Where you are now</h3>
      <p className="mt-1.5 text-sm text-neutral-400">
        This browser is <b className={away ? 'text-amber-300' : 'text-neutral-100'}>{words.where}</b>, {words.text}
      </p>
    </Card>
  )
}

/** The task that sets up the address, sign-in protection and admin settings from anywhere, in that order. */
function AwayFromHome() {
  const go = useGo()
  return (
    <Card>
      <ItemRow
        title="Away from home"
        detail="The address people use away from home, sign-in protection and admin settings from anywhere, one after the other. Each step can be skipped."
        control={<Button small onClick={() => go(settingsHref('security', 'away'))}>Set up…</Button>}
      />
    </Card>
  )
}

function SignInProtection() {
  const go = useGo()
  const settings = useQuery(settingsQuery)
  const ch = settings.data!.challenge ?? { enabled: false, fromConfig: false, disabled: false }
  const check = checkProvider(ch.provider)
  const [turningOff, setTurningOff] = useState(false)
  const open = (to: CheckProvider | null, step: string) => { noteTurnedOff(null); go(protectionHref(to, step)) }
  const used = ch.enabled ? checksUsed(ch) : null
  const pill = ch.disabled ? <Pill tone="warn">Off in config</Pill> : ch.enabled ? <Pill tone="ok">On</Pill> : <Pill>Off</Pill>
  // While a check is on, its four actions sit on a line of their own under
  // the description, which beside them would be squeezed to a narrow column.
  const actions = !ch.fromConfig && ch.enabled && check && (
    <div className="mt-3 flex flex-wrap gap-2">
      <Button small onClick={() => open(check, 'try')}>Try it</Button>
      <Button small guarded onClick={() => open(check, 'keys')}>Change keys</Button>
      <Button small guarded onClick={() => open(otherCheck(check), 'get')}>Switch to {CHECKS[otherCheck(check)].title}</Button>
      <Button small variant="danger" guarded onClick={() => setTurningOff(true)}>Turn off</Button>
    </div>
  )
  const control = ch.fromConfig || actions ? null : ch.disabled ? (
    ch.siteKey ? <Button small variant="danger" guarded onClick={() => setTurningOff(true)}>Remove keys</Button> : null
  ) : (
    <Button small guarded onClick={() => open(null, 'choose')}>Turn on</Button>
  )
  return (
    <Card>
      <ItemRow
        title={check ? CHECKS[check].title : 'Sign-in protection'}
        pill={pill}
        detail={<>
          A check on the sign-in page that keeps scripts from guessing passwords. Worth having if this server can be reached from the internet.
          {ch.enabled && ' While it’s on, TV and phone apps sign in by linking with a code rather than a password.'}
          {used && <span className={`mt-1 block ${used.warn ? 'text-warn' : ''}`}>{used.text} Only this server’s are counted: other sites in your Google organization share the limit.</span>}
        </>}
        control={control}
      >
        {actions}
      </ItemRow>
      {ch.enabled && ch.overQuota && check && (
        <div className="px-5 py-3">
          <Message tone="warn" title={`${CHECKS[check].company}’s free checks for this month are used up`}>
            Password sign-in is refused until a check passes. Link billing in Google Cloud, wait for the month to turn, or switch to {CHECKS[otherCheck(check)].title}. People already signed in, and signed-in TVs and phones, aren’t affected.
          </Message>
        </div>
      )}
      {ch.fromConfig && (
        <div className="px-5 py-3">
          <Message title="Set in config.yaml">
            The keys come from <code>auth.{check ?? 'turnstile'}</code> in config.yaml or the environment. Change them there and restart the server.
          </Message>
        </div>
      )}
      {ch.disabled && (
        <div className="px-5 py-3">
          <Message tone="warn" title="Turned off in config.yaml">
            <code>auth.turnstile.disabled</code> or <code>auth.recaptcha.disabled</code> is set in config.yaml or the environment, so sign-in protection stays off whatever keys are saved.
          </Message>
        </div>
      )}
      {turningOff && check && <TurnOffProtectionDialog check={check} onClose={() => setTurningOff(false)} onDone={() => { setTurningOff(false); noteTurnedOff(check) }} />}
    </Card>
  )
}

function RemoteAdmin() {
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const save = useInstantSave()
  const { away } = useAway()
  const [turningOff, setTurningOff] = useState(false)
  const value = settings.data!.remoteAdmin
  if (!value) return null
  const enabled = value.enabled
  const offAway = !enabled && away
  return (
    <Card>
      <ItemRow
        title="Let admins change server settings from anywhere, over HTTPS"
        detail={<>
          <span className="block">
            {enabled
              ? 'On: admins signed in over HTTPS can change server settings away from home. First-run setup still needs your home network or tailnet.'
              : 'Off: server settings open only on your home network or tailnet.'}
          </span>
          <SaveNote state={save.state} />
        </>}
        control={
          <Switch
            checked={enabled}
            label="Let admins change server settings from anywhere, over HTTPS"
            disabled={value.fromConfig || offAway || save.state.status === 'saving' || update.isPending}
            onChange={(on) => {
              if (!on) return setTurningOff(true)
              void save.run(async () => {
                try {
                  await update.mutateAsync({ remoteAdmin: true })
                } catch (error) {
                  throw visibleConfirmationError(error) ? new Error(remoteAdminRefusal(error)) : error
                }
              }, 'Admins can now change server settings away from home, over HTTPS.')
            }}
          />
        }
      />
      {value.fromConfig && (
        <div className="px-5 py-3">
          <Message title="Set by network.remote_admin in config.yaml">The switch is read-only. Change it in config.yaml and restart the server.</Message>
        </div>
      )}
      {offAway && !value.fromConfig && (
        <div className="px-5 py-3">
          <Message title="Off, and you’re away from home">It can only be turned on from your home network or tailnet. That’s what keeps a stolen sign-in from opening it.</Message>
        </div>
      )}
      {enabled && (
        <div className="px-5 py-4 text-sm">
          <h4 className="font-medium">Away from home, these ask for your password again</h4>
          <ul className="mt-2 list-disc space-y-1 pl-5 text-neutral-300 marker:text-neutral-500">
            {ASKS_PASSWORD_AWAY.map((g) => <li key={g.words}>{g.words}</li>)}
          </ul>
          <p className="mt-3 text-neutral-400">One entry lasts 10 minutes on this browser. Each of these actions taken away from home is written to the server’s log.</p>
        </div>
      )}
      {turningOff && <TurnOffRemoteAdminDialog away={away} onClose={() => setTurningOff(false)} />}
    </Card>
  )
}
