import { useQuery } from '@tanstack/react-query'
import { preferencesQuery, useUpdatePreferences } from '../../api/queries'
import { Button, Card, HubPage, LoadingRows, Message, SaveNote, Section, Switch } from '../../components/settings/Frame'
import { errorText, useInstantSave, useInstantSaves } from '../../components/settings/hooks'
import { useGuideExtras } from '../../components/liveTV/useGuideExtras'
import { LEAD_OPTIONS, leadMinutes } from '../../lib/liveReminders'
import { settingsCrumbs } from '../../lib/settingsRoutes'
import { SKIP_KINDS, SKIP_MODES, choiceSaveError, playbackLede, skipModeOf, skipSavedLine } from '../../lib/youSettings'
import { ChoiceRow } from './you/ChoiceRow'

const why = (e: unknown) => choiceSaveError(e, errorText(e))

/**
 * Settings › You › Playback: how this
 * person's episodes skip and carry on, on every device. Every control is a
 * choice, so each saves at once and confirms in its own row; only that row
 * waits while it saves.
 */
export function PlaybackSettings() {
  const prefs = useQuery(preferencesQuery)
  // Reminders come with listings at API level 15, for someone who may watch Live TV.
  const reminders = useGuideExtras()
  const update = useUpdatePreferences()
  const choices = useInstantSaves<string>()
  const autoplay = useInstantSave<boolean>()
  const p = prefs.data
  const crumbs = settingsCrumbs('playback')

  if (!p) {
    return (
      <HubPage crumbs={crumbs} title="Playback" lede="Yours, on every device.">
        {prefs.isError ? (
          <Message tone="err" title="Couldn’t load your playback choices" actions={<Button small onClick={() => void prefs.refetch()}>Try again</Button>}>
            The server didn’t answer. Nothing has changed. Your players keep using the choices you saved.
          </Message>
        ) : (
          <LoadingRows rows={5} />
        )}
      </HubPage>
    )
  }

  const skip = (kind: string, mode: string) => {
    void choices.run(`skip-${kind}`, () => update.mutateAsync({ skip: { [kind]: mode } }), skipSavedLine(kind, mode), { value: mode, why })
  }
  const playNext = (on: boolean) => {
    void autoplay.run(() => update.mutateAsync({ autoplayNext: on }),
      on ? 'The next episode now plays by itself, on every device.' : 'The Next Episode card now waits for you, on every device.',
      { value: on, why })
  }
  const lead = leadMinutes(p.liveTVReminderMinutes)
  const leadLabel = (m: number) => LEAD_OPTIONS.find((o) => o.minutes === m)?.label ?? `${m} minutes before`
  const remind = (value: string) => {
    const minutes = Number(value)
    void choices.run('reminder', () => update.mutateAsync({ liveTVReminderMinutes: minutes }), `Reminders now come ${leadLabel(minutes).toLowerCase()}, on every device.`, { value, why })
  }

  return (
    <HubPage
      crumbs={crumbs}
      title="Playback"
      lede={`Yours, on every device. ${playbackLede(p)}`}
      help={
        <>
          <h4>What the choices do</h4>
          <p><b className="text-neutral-200">Show a Skip button</b> appears for parts 3 seconds or longer.</p>
          <p><b className="text-neutral-200">Skip after 3 seconds</b> shows the button, then skips by itself.</p>
          <p><b className="text-neutral-200">Skip right away</b> doesn’t skip a part you seeked into, or while the Next Episode card is up.</p>
          <p><b className="text-neutral-200">Do nothing</b> shows no button; the part plays through.</p>
          <h4>Where parts come from</h4>
          <p>Chapter marks in the file, and comparing the audio across a season.</p>
        </>
      }
    >
      <Section title="Skipping">
        <Card>
          {SKIP_KINDS.map((k) => (
            <ChoiceRow key={k.kind} setting={`skip-${k.kind}`} label={k.label} hint={k.hint} state={choices.rows[`skip-${k.kind}`]}
              value={choices.shown(`skip-${k.kind}`, skipModeOf(p.skip, k.kind))}
              options={SKIP_MODES.map((m) => ({ value: m.value, label: m.label }))}
              onChange={(v) => skip(k.kind, v)} />
          ))}
        </Card>
      </Section>
      <Section title="Next episode">
        <Card>
          <div data-setting="autoplay" className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
            <div className="min-w-0 flex-1 basis-60">
              <h4 className="font-medium">Play the next episode by itself</h4>
              <div className="mt-0.5 text-sm text-neutral-400">
                <SaveNote state={autoplay.state} idle="The Next Episode card counts down 10 seconds from the credits. Off, it waits for you." />
              </div>
            </div>
            <Switch label="Play the next episode by itself" checked={autoplay.shown(p.autoplayNext)} disabled={autoplay.state.status === 'saving'} onChange={playNext} />
          </div>
        </Card>
      </Section>
      {reminders && (
        <Section title="Live TV reminders">
          <Card>
            <ChoiceRow setting="reminders" label="Remind me" hint="Before a program you asked to be reminded of. Shows while WatchMyMedia is open in a tab." state={choices.rows.reminder}
              value={choices.shown('reminder', String(lead))}
              options={LEAD_OPTIONS.map((o) => ({ value: String(o.minutes), label: o.label }))}
              onChange={remind} />
          </Card>
        </Section>
      )}
    </HubPage>
  )
}
