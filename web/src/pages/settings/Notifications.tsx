import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { followsQuery, useRemoveFollow, type Follow } from '../../api/follows'
import { serverQuery } from '../../api/queries'
import { DoneTick, Icon } from '../../components/Icon'
import { askForNewEpisodes, newEpisodesChanged, useNotifyPermission, useNotifySwitch, usePerson } from '../../components/newEpisodeHooks'
import { useGuideExtras } from '../../components/liveTV/useGuideExtras'
import { Poster } from '../../components/Poster'
import { Button, Card, HubPage, Message, Pill, SaveNote, Section, Switch } from '../../components/settings/Frame'
import { useInstantSave } from '../../components/settings/hooks'
import { useWebPush } from '../../components/useWebPush'
import { browserState, followLine, notifySwitch, setNotifySwitch, stopFailLine, type BrowserState } from '../../lib/newEpisodes'
import { settingsCrumbs } from '../../lib/settingsRoutes'
import {
  AWAY_GUIDE, browserLine, canWebPush, hereNoun, homeScreenWords, httpWords, pushDescription, pushRow, removedLine, removeFailLine, removeName, type PushNote,
  type WebPushSubscription,
} from '../../lib/webPush'

/**
 * Settings › You › Notifications:
 * this browser's New episodes switch first, then, from API level 45, Even
 * when WatchMyMedia is closed (Web Push) and the browsers it is on in, then
 * the shows the person follows, with Stop notifying. The switches are this
 * browser's own; the follows and the browsers are the server's, the same on
 * every device, and the follows redraw on follows.changed.
 */
export function NotificationsSettings() {
  const reminders = useGuideExtras()
  const server = useQuery(serverQuery)
  const pushLevel = canWebPush(server.data?.apiLevel)
  const permission = useNotifyPermission()
  const push = useWebPush({ enabled: pushLevel, permission })
  const noun = hereNoun(push.device)
  return (
    <HubPage crumbs={settingsCrumbs('notifications')} title="Notifications" lede="The shows you follow are the same on every device. Each device has its own switch.">
      <Section title={`On this ${noun}`} setting="new-episodes">
        <ThisBrowser noun={noun} push={pushLevel ? push : undefined} homeScreen={push.place === 'homeScreen' ? push.device : undefined} permission={permission} />
      </Section>
      {pushLevel && <PushBrowsers push={push} />}
      <Section title="Shows you follow" setting="shows-you-follow">
        <FollowedShows />
      </Section>
      {reminders && (
        <p className="text-[13.5px] text-neutral-400">
          Live TV reminders are in <Link to="/settings/playback" className="text-neutral-200 underline">Playback</Link>.
        </p>
      )}
    </HubPage>
  )
}

// In-tab notices need no permission, so blocked and missing notifications
// say they still come. A browser with no notifications on an iPhone or iPad
// is Safari (or another) in a tab, which gets them only as a Home Screen
// web app, so it says how to add one; a plain http:// page points to the
// guide to an https:// address.
const STILL_IN_TAB = 'New episodes still show as a banner while WatchMyMedia is open in a tab.'
const stateWords: Partial<Record<BrowserState, [string, string]>> = {
  blocked: ['Notifications are blocked for this site.', `Allow them in your browser’s site settings, then come back here. ${STILL_IN_TAB}`],
  unsupported: ['This browser can’t show notifications.', STILL_IN_TAB],
}

type WebPush = ReturnType<typeof useWebPush>

/**
 * The New episodes switch: on by default, for this person in this
 * browser. It governs the banner in a tab in front, which needs no
 * permission, and a hidden tab's system notifications, which do; turned
 * off, it turns Even when WatchMyMedia is closed off here too. Blocked or
 * without notifications, a message says the banner still comes; on a plain
 * http:// address nothing can show, so the switch can't be changed.
 *
 * Below API level 45 there is no push row: while the switch is on and the
 * browser hasn't been asked, a line offers to ask, and another says the
 * notices come only while a tab is open.
 */
function ThisBrowser({ noun, push, homeScreen, permission }: { noun: string; push?: WebPush; homeScreen?: WebPush['device']; permission: NotificationPermission | 'unsupported' }) {
  const person = usePerson()
  const on = useNotifySwitch(person)
  const note = useInstantSave()
  const [asking, setAsking] = useState(false)
  const state = browserState(permission, typeof window !== 'undefined' && window.isSecureContext)
  const why = stateWords[state]
  const ask = () => {
    setAsking(true)
    void askForNewEpisodes(person).finally(() => setAsking(false))
  }
  const change = (next: boolean) => {
    if (!person) return
    setNotifySwitch(person, next)
    // It is kept in this browser, which can be set to keep nothing for a site.
    const kept = notifySwitch(person) === next
    void note.run(async () => {
      if (!kept) throw new Error(`This ${noun} keeps nothing for this site, so the choice can’t be saved.`)
    }, next ? `New episodes are on, on this ${noun}.` : `New episodes are off on this ${noun}. Your other devices each have their own switch.`)
    if (!kept) return
    newEpisodesChanged()
    if (!next && push?.on) void push.turnOff()
    if (next && state === 'ask' && !push) ask()
  }
  return (
    <div className="space-y-2.5">
      {state === 'http' ? <HttpMessage /> : homeScreen ? <HomeScreenMessage device={homeScreen} /> : why && <Message tone="warn" title={why[0]}>{why[1]}</Message>}
      <Card>
        <div className={`flex items-center gap-4 px-5 py-3.5 ${state === 'http' ? 'opacity-55' : ''}`}>
          <div className="min-w-0 flex-1">
            <h4 className="font-medium">New episodes</h4>
            <p className="mt-0.5 text-sm text-neutral-400"><SaveNote state={note.state} idle="A notification when a show you follow gets a new episode" /></p>
          </div>
          <Switch label="New episodes" checked={state !== 'http' && on} disabled={state === 'http' || asking || !person} onChange={change} />
        </div>
        {push && <PushRow push={push} permission={permission} newEpisodes={state !== 'http' && on} />}
      </Card>
      {!push && state === 'ask' && on && (
        // Not on the boards: the switch is on by default, so asking needs its own button.
        <Message actions={<Button small busy={asking} onClick={ask}>Allow notifications</Button>}>
          Allow notifications to hear about new episodes from a background tab too.
        </Message>
      )}
      {!push && (state === 'granted' || state === 'ask') && <p className="text-[13.5px] text-neutral-400">Only while WatchMyMedia is open in a tab.</p>}
    </div>
  )
}

function HttpMessage() {
  const w = httpWords(window.location.origin)
  return (
    <Message tone="warn" title={w.title}>
      {w.before}
      <a href={AWAY_GUIDE} target="_blank" rel="noreferrer">{w.link}<span className="sr-only"> (opens in a new tab)</span></a>
      {w.after}
    </Message>
  )
}

function HomeScreenMessage({ device }: { device: WebPush['device'] }) {
  const w = homeScreenWords(device)
  return (
    <Message title={w.title}>
      <p>{w.body}</p>
      <ol className="mt-2 list-decimal space-y-1 pl-5">
        {w.steps.map((step) => <li key={step}>{step}</li>)}
      </ol>
    </Message>
  )
}

/**
 * Even when WatchMyMedia is closed: off until turned on here. Turning on
 * asks the browser when it hasn't been asked, then subscribes and tells the
 * server; turning off tells the server, then ends the subscription. What
 * the row says in each state is `pushRow` in src/lib/webPush.ts.
 */
function PushRow({ push, permission, newEpisodes }: { push: WebPush; permission: NotificationPermission | 'unsupported'; newEpisodes: boolean }) {
  const described = useId()
  const view = pushRow({ place: push.place, permission, newEpisodes, known: push.known, on: push.on, task: push.task, device: push.device, owner: push.owner })
  return (
    <div data-setting="new-episodes-closed" className={`flex items-start gap-4 px-5 py-3.5 ${view.dim ? 'opacity-55' : ''}`}>
      <div className="min-w-0 flex-1">
        <h4 className="font-medium">Even when WatchMyMedia is closed</h4>
        <p id={described} className="mt-0.5 text-sm text-neutral-400">{pushDescription(push.device, push.owner)}</p>
        {view.note && <PushNoteLine note={view.note} onRetry={() => void push.turnOn()} />}
      </div>
      <Switch
        className="mt-0.5"
        label="Even when WatchMyMedia is closed"
        describedBy={described}
        checked={view.checked}
        busy={view.busy}
        disabled={view.disabled}
        onChange={(next) => void (next ? push.turnOn() : push.turnOff())}
      />
    </div>
  )
}

function PushNoteLine({ note, onRetry }: { note: PushNote; onRetry: () => void }) {
  switch (note.tone) {
    case 'warn': return <p className="mt-1.5 text-[13.5px] text-warn">{note.text}</p>
    case 'wait': return <p role="status" className="mt-2 text-sm text-neutral-300">{note.text}</p>
    case 'ok': return <p role="status" className="mt-2 text-sm text-emerald-300"><DoneTick />{note.text}</p>
    case 'err':
      return (
        <div role="alert">
          <p className="mt-2 text-sm text-red-300">{note.text}</p>
          {note.retry && <Button small className="mt-2.5" onClick={onRetry}>Try again</Button>}
        </div>
      )
  }
}

/**
 * The browsers the person has it on in, this one first when it is: each
 * with when it was turned on and last sent to, and Remove, which needs no
 * dialog, as turning it on again is a switch. Removing this browser turns
 * its switch off. Not drawn on a plain http:// page, nor before there is one.
 */
function PushBrowsers({ push }: { push: WebPush }) {
  if (push.place === 'http' || push.list.isPending) return null
  const title = 'Browsers that get new episodes when closed'
  if (push.list.isError) {
    return (
      <Section title={title}>
        <Message tone="err" title="Couldn’t load the browsers" actions={<Button small onClick={() => void push.list.refetch()}>Try again</Button>}>
          The server didn’t answer. Check your connection and try again.
        </Message>
      </Section>
    )
  }
  const items = [...push.list.data].sort((a, b) => Number(b.current) - Number(a.current))
  if (!items.length && !push.removal) return null
  const removal = push.removal
  return (
    <Section title={title}>
      <Card>
        {items.map((s) => (
          <BrowserRow key={s.id} subscription={s} push={push} />
        ))}
        {removal && (
          <div className="px-5 py-3.5">
            <p role={removal.ok ? 'status' : 'alert'} className={`text-sm ${removal.ok ? 'text-neutral-300' : 'text-red-300'}`}>
              {removal.ok ? removedLine(removal.subscription) : removeFailLine(removal.subscription.label)}
            </p>
          </div>
        )}
      </Card>
    </Section>
  )
}

function BrowserRow({ subscription: s, push }: { subscription: WebPushSubscription; push: WebPush }) {
  const phone = /iPhone|iPad|Android/i.test(s.label)
  return (
    <div className="flex items-center gap-3 px-5 py-3.5 sm:gap-4">
      <span aria-hidden="true" className="grid size-10 shrink-0 place-items-center rounded-lg bg-surface-2 text-neutral-300">
        <Icon name={phone ? 'phone' : 'computer'} size={20} />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <h4 className="min-w-0 font-medium break-words">{s.label}</h4>
          {s.current && <Pill tone="now">This {hereNoun(push.device)}</Pill>}
        </div>
        <p className="mt-0.5 text-sm text-neutral-400">{browserLine(s)}</p>
      </div>
      <Button small className="shrink-0" busy={push.removing === s.id} disabled={!!push.removing} onClick={() => void push.remove(s)} aria-label={removeName(s, push.device)}>Remove</Button>
    </div>
  )
}

/** Newest follow first; Stop notifying removes a row at once, with no dialog, and puts it back if the server refuses. */
function FollowedShows() {
  const follows = useQuery(followsQuery)
  // Refusals by show, from the hook's own callbacks, which come for every press.
  const [failed, setFailed] = useState<ReadonlySet<number>>(new Set())
  const mark = (tmdbId: number, on: boolean) =>
    setFailed((s) => {
      const next = new Set(s)
      if (on) next.add(tmdbId)
      else next.delete(tmdbId)
      return next
    })
  const remove = useRemoveFollow({ onFailed: (tmdbId) => mark(tmdbId, true) })
  const stop = (f: Follow) => {
    mark(f.tmdbId, false)
    remove.mutate(f.tmdbId)
  }

  if (follows.isPending) return <LoadingFollows />
  if (follows.isError) {
    return (
      <Message tone="err" title="Couldn’t load the shows you follow" actions={<Button small onClick={() => void follows.refetch()}>Try again</Button>}>
        The server didn’t answer. Check your connection and try again.
      </Message>
    )
  }
  if (!follows.data.follows.length) {
    return (
      <Card padded>
        <p>You don’t follow any shows yet. Choose Notify me on a show’s page.</p>
      </Card>
    )
  }
  return (
    <Card>
      {follows.data.follows.map((f) => (
        <FollowRow key={f.tmdbId} follow={f} failed={failed.has(f.tmdbId)} onStop={() => stop(f)} />
      ))}
    </Card>
  )
}

function FollowRow({ follow: f, failed, onStop }: { follow: Follow; failed: boolean; onStop: () => void }) {
  const line = followLine(f)
  const showId = f.show ? String(f.show.id) : undefined
  return (
    <div className="flex items-center gap-4 px-5 py-3.5">
      <div className="flex min-w-0 flex-1 items-center gap-3">
        {showId ? (
          <Link to="/shows/$showId" params={{ showId }} tabIndex={-1} aria-hidden="true" className="w-10 shrink-0">
            <Poster path={f.show?.posterPath} size="w92" alt="" className="rounded" />
          </Link>
        ) : (
          <span aria-hidden="true" className="aspect-[2/3] w-10 shrink-0 rounded border border-dashed border-line-2" />
        )}
        <div className="min-w-0">
          <h4 className="font-medium break-words">
            {showId ? <Link to="/shows/$showId" params={{ showId }} className="hover:underline">{f.title}</Link> : f.title}
          </h4>
          {failed ? (
            <p role="alert" className="mt-0.5 text-sm text-red-400">{stopFailLine(f.title)}</p>
          ) : (
            <p className={`mt-0.5 text-sm ${line.gone ? 'text-warn' : 'text-neutral-400'}`}>{line.text}</p>
          )}
        </div>
      </div>
      <Button small className="shrink-0" onClick={onStop} aria-label={`Stop notifying me of new episodes of ${f.title}`}>Stop notifying</Button>
    </div>
  )
}

/** The list's shape while it loads. */
function LoadingFollows() {
  return (
    <div aria-busy="true" aria-label="Loading" className="divide-y divide-line rounded-xl border border-line bg-surface">
      {[0, 1].map((i) => (
        <div key={i} className="flex items-center gap-3 px-5 py-3.5">
          <span className="h-[60px] w-10 shrink-0 rounded bg-line" />
          <div className="flex-1">
            <div className="h-3.5 w-36 rounded bg-line-2" />
            <div className="mt-2 h-3 w-28 rounded bg-line" />
          </div>
          <span className="h-9 w-28 rounded-md bg-line" />
        </div>
      ))}
    </div>
  )
}
