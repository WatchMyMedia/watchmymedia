import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { awayAnswerOf, awayChange } from '../../api/setup'
import { Button, Card, Choice, LoadingRows, Message, SectionLabel } from '../../components/settings/Frame'
import { errorText, useGo } from '../../components/settings/hooks'
import { Icon } from '../../components/Icon'
import { AWAY_TASK_FROM_SETUP } from '../../lib/setupRules'
import { AWAY_GUIDE } from '../../lib/webPush'
import { SetupFrame } from './SetupFrame'
import { backTo, nextLabel, useSetupMove, type SetupContext } from './move'

/**
 * Step four, Away from home: the question, and nothing set up here.
 * Only at home for now ends the step. Away from home too lists what that
 * takes, and Set it up now opens the Away from home task, which comes back
 * to setup's last step; Keep it for later saves the answer and goes on.
 */
export function AwayStep({ ctx }: { ctx: SetupContext }) {
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const move = useSetupMove()
  const go = useGo()
  const saved = awayAnswerOf(settings.data)
  // The saved answer until one is chosen here: a step opened before the settings arrive shows it once they do.
  const [picked, setPicked] = useState<'home' | 'away' | null>(null)
  const answer = picked ?? (saved || 'home')
  const [going, setGoing] = useState<'later' | 'now' | null>(null)
  const next = nextLabel(ctx)
  const ready = ctx.facts?.awayReady ?? false
  const saveThen = (value: 'home' | 'away', then: () => void, which: 'later' | 'now' | null = null) => {
    setGoing(which)
    if (saved === value) return then()
    update.mutate(awayChange(value), { onSuccess: () => { setPicked(null); then() }, onSettled: () => setGoing(null) })
  }
  const continueLabel = `Save and continue to ${next.label ?? 'the last screen'}`
  const away = answer === 'away'
  if (!settings.data) {
    // Until the saved answer is known nothing is chosen, so nothing can be saved over it.
    return (
      <SetupFrame ctx={ctx} title="Will anyone watch away from home?" lede="On another network: at work, on a trip, at a relative’s." back={backTo(ctx)}>
        {settings.isError ? (
          <Message tone="err" title="Couldn’t load the server’s settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>
            {errorText(settings.error)} The answer can be saved once they load.
          </Message>
        ) : <LoadingRows rows={2} />}
      </SetupFrame>
    )
  }
  return (
    <SetupFrame
      ctx={ctx}
      title="Will anyone watch away from home?"
      lede="On another network: at work, on a trip, at a relative’s."
      back={backTo(ctx)}
      skipCaption={away && !ready ? 'Keep it for later saves your answer. The step stays open in Setup & features.' : undefined}
      skip={away && !ready ? { label: 'Keep it for later', onClick: () => saveThen('away', () => move(next.key), 'later'), busy: update.isPending && going === 'later', disabled: update.isPending } : undefined}
      next={away && !ready
        ? { label: 'Set it up now', onClick: () => saveThen('away', () => go(AWAY_TASK_FROM_SETUP), 'now'), busy: update.isPending && going === 'now', disabled: update.isPending, onward: true }
        : { label: continueLabel, onClick: () => saveThen(answer, () => move(next.key)), busy: update.isPending, busyLabel: 'Saving…' }}
    >
      <fieldset className="border-0 p-0">
        <legend className="sr-only">Will anyone watch away from home?</legend>
        <Choice name="away" value="home" checked={answer === 'home'} disabled={update.isPending} onChange={() => { setPicked('home'); update.reset() }} title="Only at home for now">
          Phones, TVs and browsers on your home network, or on your tailnet. Nothing more to set up, and you can change the answer in Setup &amp; features.
        </Choice>
        <Choice name="away" value="away" checked={away} disabled={update.isPending} onChange={() => { setPicked('away'); update.reset() }} title="Away from home too">
          People sign in from other networks, at a name that reaches this server.
        </Choice>
      </fieldset>
      {away && (
        <section className="mt-6 settings-fade">
          <SectionLabel>What that takes</SectionLabel>
          <Card className="mt-2">
            <Need n={1} done={ready} title="A name that reaches this server over https">
              Such as <span className="font-mono">watch.example.com</span>, through a reverse proxy, a tunnel or a tailnet.{' '}
              <a href={AWAY_GUIDE} target="_blank" rel="noreferrer" className="underline">The guide walks through each</a>.
            </Need>
            <Need n={2} done={ready} title="Sign-in protection">
              A check on the sign-in page before a password is tried, with free keys from Cloudflare or Google. About three minutes.
            </Need>
            <Need n={3} title="Admin settings from anywhere, if you want them">
              Off unless you turn it on: server settings open only on your home network or tailnet.
            </Need>
          </Card>
          <p className="mt-3 text-sm text-neutral-400">
            {ready
              ? 'The name and sign-in protection are in place. Admin settings from anywhere stay as they are, in Settings › Security.'
              : 'Sign-in protection can only be tried at the name people will sign in at, so all three are one task of their own. It brings you back here to finish.'}
          </p>
        </section>
      )}
      {update.isError && <Message tone="err" focus title="The answer wasn’t saved" className="mt-4">{errorText(update.error)}</Message>}
    </SetupFrame>
  )
}

function Need({ n, title, done, children }: { n: number; title: string; done?: boolean; children: React.ReactNode }) {
  return (
    <div className="flex items-start gap-3 px-5 py-3">
      <span aria-hidden="true" className={`mt-px grid h-[22px] w-[22px] shrink-0 place-items-center rounded-full text-xs ${done ? 'border border-emerald-800 bg-emerald-950 text-emerald-300' : 'border-[1.5px] border-dashed border-line-2 text-neutral-400'}`}>
        {done ? <Icon name="check" size={13} strokeWidth={2.6} /> : n}
      </span>
      <div className="min-w-0 flex-1">
        <b className="text-[14.5px] font-semibold">{title}{done && <span className="sr-only"> (done)</span>}</b>
        <p className="mt-px text-[13.5px] text-neutral-400">{children}</p>
      </div>
    </div>
  )
}
