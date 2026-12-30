import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { visibleConfirmationError } from '../../api/withConfirm'
import { Button, Card, Field, LoadingRows, Message, SaveNote, SectionLabel, Switch, fieldInput } from '../../components/settings/Frame'
import { errorText, useInstantSave } from '../../components/settings/hooks'
import { DoneTick } from '../../components/Icon'
import { keyRefusal, setupHref, skipCost } from '../../lib/setupRules'
import { SetupFrame, SetupLeaveCheck } from './SetupFrame'
import { backTo, nextLabel, useSetupMove, type SetupContext } from './move'

const help = (
  <>
    <h4>Getting a key</h4>
    <p>
      Make a free account at <a href="https://www.themoviedb.org/signup" target="_blank" rel="noreferrer" className="underline">themoviedb.org</a>, open{' '}
      <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noreferrer" className="underline">Settings › API</a>, and copy the API Key.
    </p>
    <h4>What it is used for</h4>
    <p>Matching your files to titles, and fetching posters, descriptions, cast and the list of trailers.</p>
    <h4>One key a server</h4>
    <p>It stays on this server. People who watch never need one.</p>
  </>
)

/**
 * Step two, Posters, details and trailers: the TMDB key, checked with TMDB
 * before it is saved. Once it is saved, Trailers from YouTube shows as the
 * switch it is, with what playing one means.
 */
export function PostersStep({ ctx }: { ctx: SetupContext }) {
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const move = useSetupMove()
  const [key, setKey] = useState('')
  const [empty, setEmpty] = useState(false)
  const [justSaved, setJustSaved] = useState(false)
  const field = useRef<HTMLInputElement>(null)
  const s = settings.data
  const next = nextLabel(ctx)
  const trimmed = key.trim()
  const saved = !!s?.tmdbConfigured
  const refused = update.isError && visibleConfirmationError(update.error)
    ? keyRefusal((update.error as { status?: number }).status ?? 0, errorText(update.error))
    : null
  const save = () => {
    if (!trimmed) {
      setEmpty(true)
      field.current?.focus()
      return
    }
    update.mutate({ tmdbApiKey: trimmed }, { onSuccess: () => { setKey(''); setJustSaved(true) } })
  }
  const frame = { ctx, title: 'Posters, details and trailers', back: backTo(ctx), help }
  if (!s) {
    return (
      <SetupFrame {...frame} skip={settings.isError ? { label: 'Skip for now', onClick: () => move(next.key) } : undefined}>
        {settings.isError ? (
          <Message tone="err" title="Couldn’t load the server’s settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>
            {errorText(settings.error)} Whether a key is saved isn’t known until they load.
          </Message>
        ) : <LoadingRows rows={2} />}
      </SetupFrame>
    )
  }
  if (saved) {
    return (
      <SetupFrame {...frame} next={{ label: `Continue to ${next.label ?? 'the last screen'}`, href: setupHref(next.key) }}>
        <p className="flex items-start gap-2 text-sm text-emerald-300" role="status">
          <DoneTick />
          <span>{savedLine(s.tmdbKeyHint, s.tmdbKeyFromConfig, justSaved)}</span>
        </p>
        <Trailers on={s.trailersYouTube !== false} />
      </SetupFrame>
    )
  }
  return (
    <SetupFrame
      {...frame}
      lede="TMDB supplies titles, posters, cast and trailers. It needs a free key of your own."
      skipCaption={skipCost('tmdb', 'unavailable')}
      skip={{ label: 'Skip for now', onClick: () => move(next.key) }}
      next={{ label: 'Check and save the key', onClick: save, busy: update.isPending, busyLabel: 'Checking with TMDB…' }}
    >
      <SetupLeaveCheck when={!!trimmed} step="tmdb" facts={ctx.facts} typed={{}} />
      {refused && <Message tone="err" focus title={refused.title} className="mb-4">{refused.body}</Message>}
      <Field label="TMDB API key" hint="The short “API Key”, not the long “Read Access Token”." error={empty && !trimmed ? 'Paste the key first, or skip this step for now.' : undefined}>
        {(p) => (
          <input
            {...p}
            ref={field}
            value={key}
            aria-invalid={p['aria-invalid'] || !!refused || undefined}
            onChange={(e) => { setKey(e.target.value); setEmpty(false); update.reset() }}
            placeholder="Paste the key"
            autoComplete="off"
            spellCheck={false}
            className={`${fieldInput} font-mono`}
          />
        )}
      </Field>
      <p className="mt-2 text-[13px] text-neutral-400">The key is checked with TMDB before it is saved.</p>
    </SetupFrame>
  )
}

function savedLine(hint: string | undefined, fromConfig: boolean | undefined, justSaved: boolean) {
  const ending = hint?.replace(/^[…•*.\s]+/, '')
  const key = fromConfig && !justSaved ? 'The TMDB key comes from config.yaml.' : ending ? `TMDB key ending ${ending} is saved.` : 'The TMDB key is saved.'
  return justSaved ? `${key} Your libraries are being matched now.` : key
}

/** Trailers from YouTube: on unless turned off, and saved at once. */
function Trailers({ on }: { on: boolean }) {
  const update = useUpdateSettings()
  const save = useInstantSave()
  return (
    <section className="mt-6">
      <SectionLabel>Trailers</SectionLabel>
      <Card className="mt-2">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
          <div className="min-w-0 flex-1 basis-56">
            <h4 id="setup-trailers" className="font-medium">Trailers from YouTube</h4>
            <p id="setup-trailers-what" className="mt-0.5 text-sm text-neutral-400">Movie and show pages offer the trailers TMDB lists. A trailer plays from YouTube, which then sees the address of whoever plays it.</p>
            <p className="mt-1">
              <SaveNote state={save.state} idle={on ? 'On. Turn it off and nobody is offered a trailer.' : 'Off. Movie and show pages offer no trailers from YouTube. Trailer files in your folders still play.'} />
            </p>
          </div>
          <Switch
            label="Trailers from YouTube"
            describedBy="setup-trailers-what"
            checked={on}
            busy={save.state.status === 'saving'}
            onChange={(next) => void save.run(() => update.mutateAsync({ trailersYouTube: next }), next ? 'Trailers are on, and play from YouTube.' : 'Nobody is offered a trailer from YouTube.')}
          />
        </div>
      </Card>
    </section>
  )
}
