import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { serverQuery } from '../../../api/queries'
import { useAuth } from '../../../authContext'
import { FlowFrame } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Choice, Field, LoadingRows, Message, Outcome, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { checkMyAIKey, invalidateAI, myAIQuery, saveMyAIKey, type AIKeyCheck, type MyAI, type Provider } from '../../../api/ai'
import { ADD_KEY_STEPS, addKeyTurnsOn, keyProblem, lastFour, PROVIDERS, suggestedModel } from '../../../lib/ai/settings'
import { aiState, FEATURE_WORDS, isAIUnavailable, nameList, providerName } from '../../../lib/ai/words'
import { resolveStep } from '../../../lib/flowSteps'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { ModelChoices } from './parts'

const hub = settingsHref('ai')
const base = settingsHref('ai', 'add')
const href = (step: string) => settingsHref('ai', 'add', step)

/**
 * Add your key: choose the provider and paste the key, which is checked
 * and nothing saved; choose a model from the ones it can use, and save.
 * The key lives only in this page while the steps are open: a reload
 * starts again at the first step, unless the key was saved.
 */
export function AddKeyFlow({ step }: { step?: string }) {
  const qc = useQueryClient()
  const auth = useAuth()
  const go = useGo()
  const my = useQuery(myAIQuery)
  const server = useQuery(serverQuery).data?.name ?? ''
  const [provider, setProvider] = useState<Provider>('anthropic')
  const [key, setKey] = useState('')
  const [check, setCheck] = useState<AIKeyCheck | null>(null)
  const [model, setModel] = useState('')
  const [saved, setSaved] = useState(false)
  const own = !!my.data?.ownKey
  const current = resolveStep(ADD_KEY_STEPS, step, (k) => (k === 'key' ? (!!check?.ok && !!key) || (step === 'saved' && own) : k === 'model' ? saved || (step === 'saved' && own) : false))
  useEffect(() => {
    if (!my.isPending && current.key !== step) go(href(current.key), { replace: true })
  }, [my.isPending, current.key, step, go])

  const frame = addKeyFrame(current.key)
  if (my.isPending || current.key !== step) return <FlowFrame {...frame} title="Add your key"><LoadingRows rows={3} /></FlowFrame>
  if (my.isError && isAIUnavailable(my.error))
    return (
      <FlowFrame {...frame} title="Add your key" next={{ label: 'Back to AI settings', href: hub }}>
        <Message tone="warn" title="You can’t add a key here now">AI features are off for you on this server, so a key of your own isn’t taken. Nothing was saved.</Message>
      </FlowFrame>
    )

  if (current.key === 'key')
    return (
      <KeyStep
        provider={provider}
        onProvider={(p) => { setProvider(p); setCheck(null) }}
        keyText={key}
        onKey={(k) => { setKey(k); setCheck(null) }}
        check={check}
        server={server}
        admin={my.data?.admin}
        onChecked={(c) => {
          setCheck(c)
          if (c.ok) {
            setModel(suggestedModel(c.models))
            go(href('model'))
          }
        }}
      />
    )
  if (current.key === 'model' && check)
    return (
      <ModelStep
        check={check}
        keyText={key}
        my={my.data}
        model={model}
        onModel={setModel}
        onSave={async () => {
          const next = await saveMyAIKey(provider, key.trim(), model)
          qc.setQueryData(myAIQuery.queryKey, next)
          invalidateAI(qc)
          void auth.refresh()
          setSaved(true)
          setKey('')
          go(href('saved'))
        }}
      />
    )
  return <Saved my={my.data} server={server} />
}

type Frame = Pick<React.ComponentProps<typeof FlowFrame>, 'tab' | 'crumbs' | 'steps' | 'current' | 'stepHref'>

/** Each step's frame: the steps along the top and where they lead. */
function addKeyFrame(current: string): Frame {
  return { tab: 'ai', crumbs: settingsCrumbs('ai', { label: 'Add your key' }), steps: ADD_KEY_STEPS, current, stepHref: href }
}

export function KeyStep({ provider, onProvider, keyText, onKey, check, server, admin, onChecked }: {
  provider: Provider
  onProvider: (p: Provider) => void
  keyText: string
  onKey: (k: string) => void
  check: AIKeyCheck | null
  server: string
  admin?: string
  onChecked: (c: AIKeyCheck) => void
}) {
  const frame = addKeyFrame('key')
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState<string>()
  const [focused, setFocused] = useState(false)
  const name = providerName(provider)
  const trimmed = keyText.trim()
  const run = async () => {
    if (!trimmed) return
    setChecking(true)
    setError(undefined)
    try {
      onChecked(await checkMyAIKey(provider, trimmed))
    } catch (e) {
      setError(errorText(e, 'Couldn’t check the key, and nothing was saved. Try again.'))
    } finally {
      setChecking(false)
    }
  }
  const problem = check && !check.ok ? keyProblem(check, { server, admin }) : undefined
  return (
    <FlowFrame
      {...frame}
      title="Whose AI service do you want to use?"
      lede="Choose where your key is from and paste it. Nothing is saved on this step: the next one checks the key first."
      back={{ label: 'Cancel', href: hub }}
      extra={<span className="text-[13px] text-neutral-400 max-sm:basis-full">Nothing is saved yet.</span>}
      next={{ label: 'Check this key', onClick: () => void run(), busy: checking, busyLabel: 'Checking…', disabled: !trimmed, reason: !trimmed ? 'Paste a key first.' : undefined }}
      help={
        <>
          <h4>Where a key comes from</h4>
          <p>Sign in to the provider’s developer console, create an API key and copy it. Name it for this server, so you can tell it apart later.</p>
          <h4>It isn’t your chat subscription</h4>
          <p>A Claude, ChatGPT or Gemini subscription doesn’t include an API key. A key is billed by use, on its own account.</p>
          <h4>Set a spending limit there</h4>
          <p>The provider’s limit is the only hard stop. This page shows your use, and can’t stop a charge.</p>
          <h4>Who can see it</h4>
          <p>Nobody, once it is saved. {admin || 'This server’s admin'} sees only that you use your own key.</p>
        </>
      }
    >
      <LeaveCheck when={!!trimmed && !checking} what="The key you pasted isn’t saved." within={base} />
      <fieldset>
        <legend className="mb-2 text-sm font-semibold">Provider</legend>
        {PROVIDERS.map((p) => (
          <Choice key={p.value} name="provider" value={p.value} checked={provider === p.value} onChange={() => onProvider(p.value)} title={p.name}>
            {p.models}
          </Choice>
        ))}
      </fieldset>
      <div className="mt-5">
        <Field label={`Your ${name} key`} hint="Paste it whole. It shows as dots once you leave the field, and no page shows it again after it is saved.">
          {(p) => (
            <input
              {...p}
              type={focused ? 'text' : 'password'}
              value={keyText}
              onFocus={() => setFocused(true)}
              onBlur={() => setFocused(false)}
              onChange={(e) => onKey(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              className={`${fieldInput} font-mono`}
            />
          )}
        </Field>
      </div>
      {problem && (
        <Message tone="err" focus title={problem.title} className="mt-4" actions={problem.retry && <Button small busy={checking} onClick={() => void run()}>{problem.retry}</Button>}>
          {problem.body}
        </Message>
      )}
      {error && <Message tone="err" focus className="mt-4">{error}</Message>}
    </FlowFrame>
  )
}

export function ModelStep({ check, keyText, my, model, onModel, onSave }: { check: AIKeyCheck; keyText: string; my?: MyAI; model: string; onModel: (m: string) => void; onSave: () => Promise<void> }) {
  const frame = addKeyFrame('model')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string>()
  const p = providerName(check.provider, check.providerName)
  const onServer = aiState(my) === 'server'
  const save = async () => {
    setSaving(true)
    setError(undefined)
    try {
      await onSave()
    } catch (e) {
      setError(errorText(e, ''))
      setSaving(false)
    }
  }
  return (
    <FlowFrame
      {...frame}
      title="Your key works. Which model should answer?"
      lede={`${p} listed the models this key can use. Asking for that list cost nothing.`}
      back={{ label: 'Key', href: href('key') }}
      next={{ label: 'Save key and use it', onClick: () => void save(), busy: saving, busyLabel: 'Saving…', disabled: !model }}
      help={
        <>
          <h4>You can change this later</h4>
          <p>Change model is on your AI page. Changing it keeps the key.</p>
          <h4>What it costs</h4>
          <p>Each provider prices by the amount read and written. Your AI page adds it up each month, by feature.</p>
        </>
      }
    >
      <LeaveCheck when={!saving} what="The key you pasted isn’t saved." within={base} />
      <h3 className="mb-2 text-sm font-semibold">Model</h3>
      <ModelChoices name="model" models={check.models} value={model} onChange={onModel} />
      <p className="mt-3 text-[13.5px] text-neutral-400">A model that can’t read pictures answers questions while you watch from the subtitles alone, and says so.</p>
      <h3 className="mb-2 mt-6 text-sm font-semibold">What will be saved</h3>
      <dl className="dl">
        <dt>Provider</dt>
        <dd>{p}</dd>
        <dt>Key</dt>
        <dd>Ends in ••••{lastFour(keyText)}. Checked a moment ago.</dd>
        <dt>Used for</dt>
        <dd>
          <b className="font-semibold">Your questions only</b>, on every device you sign in on.{onServer ? ' In place of the server’s key.' : ''}
        </dd>
        <dt>Turns on</dt>
        <dd>{addKeyTurnsOn(my?.switches)}</dd>
      </dl>
      {error !== undefined && (
        <Message tone="err" focus title="Couldn’t save your key" className="mt-4" actions={<Button small onClick={() => void save()}>Try again</Button>}>
          {error ? `${error} ` : ''}
          {onServer ? 'Nothing changed: the server’s key is still the one in use for you. Your choices are kept on this step.' : 'Nothing changed. Your choices are kept on this step.'}
        </Message>
      )}
    </FlowFrame>
  )
}

export function Saved({ my, server }: { my?: MyAI; server: string }) {
  const frame = addKeyFrame('saved')
  const k = my?.ownKey
  const p = providerName(k?.provider, k?.providerName)
  const on = (['ask', 'recap', 'scene'] as const).filter((f) => my?.switches.find((s) => s.feature === f)?.on ?? true).map((f) => FEATURE_WORDS[f].name)
  const tonight = my?.switches.find((s) => s.feature === 'tonight')?.on
  return (
    <FlowFrame
      {...frame}
      finished="ok"
      title={`Your ${p} key is in use`}
      lede={`AI features are on for you on every device signed in to ${server || 'this server'}. There is nothing to enter on a TV or a phone.`}
      extra={<Link to="/search" className="btn">Open search</Link>}
      next={{ label: 'Back to AI settings', href: hub }}
    >
      <Outcome
        changed={[
          <>Your questions now use your key{k ? ` and ${k.modelName}` : ''}.{my?.serverKey ? ' The server’s key is no longer used for you.' : ''}</>,
          <>{on.length ? `${nameList(on)} ${on.length === 1 ? 'is' : 'are'} on.` : ''} {tonight ? 'Tonight is on.' : 'Tonight is off until you turn it on.'}</>,
          <>{my?.admin || 'This server’s admin'} can see <b className="font-semibold">that you use your own key</b>, and nothing more about it.</>,
        ]}
        next={[
          'Your apps pick this up by themselves the next time they open.',
          `Set a spending limit at ${p} if you haven’t. It is the only hard stop.`,
          'Try it: play something and look at the top of the player, or type a question into search.',
        ]}
      />
    </FlowFrame>
  )
}
