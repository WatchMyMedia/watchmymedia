import { useEffect, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { placesSettingQuery, useFetchPlaces, WHILE_FETCHING_MS } from '../../../api/places'
import { useUpdateSettings } from '../../../api/settings'
import { PlacesCredit } from '../../../components/activity/PlacesCredit'
import { FlowFrame } from '../../../components/settings/Flow'
import { Card, LoadingRows, Message } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { useTaskReturn } from '../../../components/settings/taskFrom'
import { TickedOutcome } from '../../../components/settings/TickedOutcome'
import {
  PLACES_OFF_AGAIN,
  PLACES_TASK_LEDE,
  PLACES_TASK_TITLE,
  UNAVAILABLE,
  placesFailedWords,
  placesFetchingWords,
  placesOnWords,
  placesScreen,
  placesTaskFacts,
  type PlacesScreen,
  type PlacesSetting,
} from '../../../lib/addressWords'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'

const hub = settingsHref('history')
const frame = { tab: 'history' as const, crumbs: settingsCrumbs('history', { label: 'Turn on Where addresses are' }) }

/** `**…**` with weight and `` `…` `` as an address, as the words for this task mark them. */
function Marked({ text }: { text: string }) {
  return (
    <>
      {text.split(/(\*\*[^*]+\*\*|`[^`]+`)/).map((part, i): ReactNode => {
        if (part.startsWith('**')) return <b key={i} className="font-semibold text-neutral-100">{part.slice(2, -2)}</b>
        if (part.startsWith('`')) return <span key={i} className="font-mono text-[.93em] [overflow-wrap:anywhere]">{part.slice(1, -1)}</span>
        return part
      })}
    </>
  )
}

/**
 * Turn on Where addresses are: what is fetched and that no address leaves
 * the server, then Turn on and fetch; the databases on their way, which can
 * be left running or turned off; and the end, when they are in place or
 * couldn't be fetched. Opened with it already on and in place, it goes to
 * Watch history, which is where to change it then.
 */
export function PlacesTurnOnFlow() {
  const go = useGo()
  const back = useTaskReturn(hub)
  const setting = useQuery({ ...placesSettingQuery, refetchInterval: (q) => (q.state.data?.places?.state === 'fetching' ? WHILE_FETCHING_MS : false) })
  const p = setting.data
  const screen = p ? placesScreen(p) : null
  // How it stood as the task opened: in place already means there is nothing to do here.
  const [opened, setOpened] = useState<PlacesScreen | 'none' | null>(null)
  if (setting.isSuccess && opened === null) setOpened(screen ?? 'none')
  const elsewhere = opened === 'on' || opened === 'none'
  useEffect(() => { if (elsewhere) go(hub, { replace: true }) }, [elsewhere, go])
  const [offAgain, setOffAgain] = useState(false)

  if (setting.isError)
    return (
      <FlowFrame {...frame} title={PLACES_TASK_TITLE} next={{ label: 'Try again', onClick: () => void setting.refetch() }}>
        <Message tone="err" title="Couldn’t read the settings">{errorText(setting.error, 'Nothing was changed. Check your connection, then try again.')}</Message>
      </FlowFrame>
    )
  if (!p || !screen || elsewhere) return <FlowFrame {...frame} title={PLACES_TASK_TITLE}><LoadingRows rows={3} /></FlowFrame>
  if (screen === 'turn-on' || screen === 'unavailable') return <TurnOnScreen p={p} back={back} offAgain={offAgain} />
  if (screen === 'fetching') return <FetchingScreen p={p} back={back} onOff={() => setOffAgain(true)} />
  if (screen === 'failed') return <FailedScreen p={p} onOff={() => setOffAgain(true)} />
  return <OnScreen p={p} />
}

function TurnOnScreen({ p, back, offAgain }: { p: PlacesSetting; back: string; offAgain: boolean }) {
  const update = useUpdateSettings()
  const can = p.available
  return (
    <FlowFrame
      {...frame}
      arrived="turn-on"
      title={PLACES_TASK_TITLE}
      lede={PLACES_TASK_LEDE}
      skip={{ label: 'Cancel', href: back }}
      next={{
        label: 'Turn on and fetch',
        busy: update.isPending,
        busyLabel: 'Turning on…',
        disabled: !can,
        reason: can ? undefined : 'This server can’t fetch the databases.',
        onClick: () => update.mutate({ placesEnabled: true }),
      }}
    >
      <div className="max-w-2xl">
        {offAgain && !update.isPending && <Message tone="ok" className="mb-4" title={PLACES_OFF_AGAIN.title}>{PLACES_OFF_AGAIN.body}</Message>}
        {!can && <Message tone="warn" className="mb-4" title="Not on this server">{UNAVAILABLE}</Message>}
        <Card padded>
          <dl className="grid gap-x-4 gap-y-2.5 text-sm sm:grid-cols-[8.5rem_minmax(0,1fr)]">
            {placesTaskFacts(p.source).map((f) => (
              <div key={f.term} className="contents">
                <dt className="text-neutral-400">{f.term}</dt>
                <dd className="mb-1.5 text-neutral-200 sm:mb-0"><Marked text={f.text} /></dd>
              </div>
            ))}
          </dl>
        </Card>
        <PlacesCredit source={p.source} className="mt-3" />
        {update.isError && <Message tone="err" focus className="mt-4" title="Where addresses are wasn’t turned on">{errorText(update.error)}</Message>}
      </div>
    </FlowFrame>
  )
}

/** Turns the lookup off from a screen where no database is in place yet, so there is nothing to delete or ask about. */
function useTurnOff(onOff: () => void) {
  const update = useUpdateSettings()
  return { update, turnOff: () => update.mutate({ placesEnabled: false }, { onSuccess: onOff }) }
}

function FetchingScreen({ p, back, onOff }: { p: PlacesSetting; back: string; onOff: () => void }) {
  const { update, turnOff } = useTurnOff(onOff)
  const words = placesFetchingWords(p.source)
  return (
    <FlowFrame
      {...frame}
      arrived="fetching"
      title={words.title}
      lede={words.lede}
      skip={{ label: 'Turn off and stop', busy: update.isPending, busyLabel: 'Turning off…', onClick: turnOff }}
      next={{ label: 'Leave it running', href: back }}
    >
      <div className="max-w-2xl">
        <Card padded>
          <h3 className="font-semibold">{words.size}</h3>
          <div role="progressbar" aria-label="Fetching the databases" aria-valuetext="On its way" className="ai-wait-line mt-3 mb-1.5 h-1.5 rounded-full" />
          <p className="text-[13.5px] text-neutral-400"><Marked text={words.from} /></p>
        </Card>
        <p className="mt-3 text-[13.5px] text-neutral-400">{words.leave}</p>
        {update.isError && <Message tone="err" focus className="mt-4" title="Where addresses are is still on">{errorText(update.error)}</Message>}
      </div>
    </FlowFrame>
  )
}

function FailedScreen({ p, onOff }: { p: PlacesSetting; onOff: () => void }) {
  const { update, turnOff } = useTurnOff(onOff)
  const fetch = useFetchPlaces()
  const words = placesFailedWords(p.error)
  return (
    <FlowFrame
      {...frame}
      arrived="failed"
      title="Fetching the databases"
      skip={{ label: 'Turn it off', busy: update.isPending, busyLabel: 'Turning off…', disabled: fetch.isPending, onClick: turnOff }}
      next={{ label: 'Try again now', busy: fetch.isPending, busyLabel: 'Asking again…', disabled: update.isPending, onClick: () => fetch.mutate() }}
    >
      <div className="max-w-2xl">
        <Message tone="err" title={words.title}>{words.body}</Message>
        <p className="mt-3 text-[13.5px] text-neutral-400">{words.offline}</p>
        {(update.isError || fetch.isError) && <Message tone="err" focus className="mt-4" title={update.isError ? 'Where addresses are is still on' : 'The server wasn’t asked again'}>{errorText(update.error ?? fetch.error)}</Message>}
      </div>
    </FlowFrame>
  )
}

function OnScreen({ p }: { p: PlacesSetting }) {
  const words = placesOnWords(p)
  return (
    <FlowFrame {...frame} arrived="on" finished="ok" title={words.title} lede={words.lede} next={{ label: 'Open Watch history', href: hub }}>
      <TickedOutcome changed={words.changed.map((text) => ({ text, done: true }))} next={words.next} />
    </FlowFrame>
  )
}
