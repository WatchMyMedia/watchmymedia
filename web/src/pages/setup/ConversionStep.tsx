import { useId } from 'react'
import { useQuery } from '@tanstack/react-query'
import { liveActivityQuery } from '../../api/activity'
import { serverQuery } from '../../api/queries'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { Button, Card, Message, Pill, SaveNote } from '../../components/settings/Frame'
import { errorText, useInstantSave } from '../../components/settings/hooks'
import { Icon } from '../../components/Icon'
import { conversionWords } from '../../lib/setupRules'
import { encoderChoices, type Backend } from '../../lib/transcodingSettings'
import { hardwarePoll } from '../settings/transcoding/shared'
import { selectInput } from '../settings/you/hooks'
import { SetupFrame } from './SetupFrame'
import { backTo, useSetupMove, type SetupContext } from './move'

/**
 * Step five, Video conversion: what this server converts video with and
 * whether its test passed, with the choice that saves at once. It has an
 * answer by itself, so it can't be skipped, and a failed test doesn't hold
 * setup back.
 */
export function ConversionStep({ ctx }: { ctx: SetupContext }) {
  const settings = useQuery({ ...settingsQuery, refetchInterval: hardwarePoll })
  const server = useQuery(serverQuery)
  // How many it converts at once, as Activity says; this step needs no more of the reply than that.
  const activity = useQuery({ ...liveActivityQuery, select: (a) => (a.transcoder.serverTakesPlays === false ? undefined : a.transcoder.max) })
  const update = useUpdateSettings()
  const save = useInstantSave()
  const move = useSetupMove()
  const id = useId()
  const s = settings.data
  const words = conversionWords(s?.hwaccel ?? 'auto', s?.capabilities, activity.data)
  const testing = words.pill.label === 'Testing'
  const { choices } = encoderChoices(server.data?.platform, s?.hwaccel, s?.capabilities?.encoders)
  const checkAgain = () => s && update.mutate({ hwaccel: s.hwaccel, hwDevice: s.hwDevice ?? -1 })
  return (
    <SetupFrame
      ctx={ctx}
      title="Video conversion"
      lede="Conversion lets devices play files they cannot play as they are."
      back={backTo(ctx)}
      next={{ label: 'Finish setup', onClick: () => move('done') }}
    >
      {s ? (
        <>
          {words.failed && <Message tone="warn" title={words.failed.title} className="mb-4">{words.failed.body}</Message>}
          <Card>
            <div className="flex flex-wrap items-center gap-3.5 px-5 py-3.5 sm:flex-nowrap">
              <span aria-hidden="true" className="grid h-10 w-10 shrink-0 place-items-center rounded-lg border border-line-2 bg-surface-2 text-neutral-300"><Icon name="server" size={20} /></span>
              <div className="min-w-0 flex-1 basis-[calc(100%-54px)] sm:basis-auto">
                <h4 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold">{words.name}<Pill tone={words.pill.tone}>{words.pill.label}</Pill></h4>
                <p className="mt-0.5 text-[13.5px] text-neutral-400" role="status">{words.line}</p>
                <div className="mt-2.5">
                  <Button small onClick={checkAgain} busy={update.isPending || testing} busyLabel="Checking…">Check again</Button>
                </div>
                {update.isError && <p role="alert" className="mt-2 text-sm text-red-300">{errorText(update.error)}</p>}
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3.5">
              <div className="min-w-0 flex-1 basis-56">
                <label htmlFor={id} className="font-medium">Hardware acceleration</label>
                <p className="mt-0.5 text-sm text-neutral-400"><SaveNote state={save.state} idle="Leave Auto selected to use the best option this server has." /></p>
              </div>
              <select
                id={id}
                value={s.hwaccel}
                disabled={save.state.status === 'saving' || testing}
                onChange={(e) => void save.run(() => update.mutateAsync({ hwaccel: e.target.value as Backend }), 'The server is testing it now.')}
                className={selectInput}
              >
                {choices.map((c) => <option key={c.backend} value={c.backend}>{c.backend === 'auto' ? 'Auto (best available)' : c.label}</option>)}
              </select>
            </div>
          </Card>
        </>
      ) : settings.isError ? (
        <Message tone="err" title="Couldn’t load the transcoding settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>{errorText(settings.error)}</Message>
      ) : null}
    </SetupFrame>
  )
}
