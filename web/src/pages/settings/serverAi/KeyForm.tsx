import { useState } from 'react'
import { Button, Field, Message, fieldInput } from '../../../components/settings/Frame'
import { errorText } from '../../../components/settings/hooks'
import { checkServerAIKey, type ServerProvider } from '../../../api/ai'
import { keyProblem, SERVER_PROVIDERS, serverKeyBody, suggestedModel, type ServerKeyDraft } from '../../../lib/ai/settings'
import { capital, providerName } from '../../../lib/ai/words'

/**
 * The server's key: the provider, or another address for a model an admin
 * runs; the key (an address may need none); Check, which saves nothing;
 * then the model to answer with. Shared by Turn on and Replace key.
 */
export function ServerKeyForm({ draft, onChange, server }: { draft: ServerKeyDraft; onChange: (d: ServerKeyDraft) => void; server: string }) {
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState<string>()
  const [focused, setFocused] = useState(false)
  const address = draft.provider === 'compatible'
  const can = address ? !!draft.address.trim() : !!draft.key.trim()
  const set = (patch: Partial<ServerKeyDraft>) => onChange({ ...draft, check: null, model: '', ...patch })
  const run = async () => {
    if (!can) return
    setChecking(true)
    setError(undefined)
    try {
      const check = await checkServerAIKey(serverKeyBody(draft))
      onChange({ ...draft, check, model: check.ok ? suggestedModel(check.models) : '' })
    } catch (e) {
      setError(errorText(e, 'Couldn’t check the key, and nothing was saved. Try again.'))
    } finally {
      setChecking(false)
    }
  }
  const c = draft.check
  const problem = c && !c.ok ? keyProblem(c, { server, forServer: true }) : undefined
  return (
    <div className="space-y-4">
      <Field label="Provider" hint="Where the key is from.">
        {(p) => (
          <select {...p} value={draft.provider} onChange={(e) => set({ provider: e.target.value as ServerProvider })} className={fieldInput}>
            {SERVER_PROVIDERS.map((o) => (
              <option key={o.value} value={o.value}>{o.label}</option>
            ))}
          </select>
        )}
      </Field>
      {address && (
        <Field label="Address" hint="Where the model answers, with its port. It must speak the OpenAI format.">
          {(p) => <input {...p} value={draft.address} onChange={(e) => set({ address: e.target.value })} placeholder="http://" autoComplete="off" spellCheck={false} className={`${fieldInput} font-mono`} />}
        </Field>
      )}
      <Field label="The key" hint="Shown as dots, and never shown again once saved." optional={address}>
        {(p) => (
          <input
            {...p}
            type={focused ? 'text' : 'password'}
            value={draft.key}
            onFocus={() => setFocused(true)}
            onBlur={() => setFocused(false)}
            onChange={(e) => set({ key: e.target.value })}
            autoComplete="off"
            spellCheck={false}
            className={`${fieldInput} font-mono`}
          />
        )}
      </Field>
      {!c?.ok && (
        <Button onClick={() => void run()} disabled={!can} busy={checking} busyLabel="Checking…">
          Check this key
        </Button>
      )}
      {c?.ok && (
        <>
          <Message tone="ok" title={`${capital(providerName(c.provider, c.providerName))} accepted this key`}>
            It can use {c.models.length} model{c.models.length === 1 ? '' : 's'}. Checking cost nothing, and nothing is saved yet.
          </Message>
          <Field label="Model" hint="One model answers everything on this key. A bigger one costs more for each question; a match run shows its cost before it starts.">
            {(p) => (
              <select {...p} value={draft.model} onChange={(e) => onChange({ ...draft, model: e.target.value })} className={fieldInput}>
                {c.models.map((m) => (
                  <option key={m.id} value={m.id}>{m.suggested ? `${m.name} · suggested` : m.name}</option>
                ))}
              </select>
            )}
          </Field>
        </>
      )}
      {problem && (
        <Message tone="err" focus title={problem.title} actions={problem.retry && <Button small busy={checking} onClick={() => void run()}>{problem.retry}</Button>}>
          {problem.body}
        </Message>
      )}
      {error && <Message tone="err" focus>{error}</Message>}
    </div>
  )
}
