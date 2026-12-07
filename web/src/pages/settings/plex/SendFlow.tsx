import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { plexPeopleQuery, type PlexConnection } from '../../../api/plex'
import {
  plexSendCheckQuery,
  plexSendingQuery,
  useSavePlexSending,
  useSendPlexSendCheck,
  useStartPlexSendCheck,
  type PlexSendCheck,
} from '../../../api/plexSending'
import { FlowFrame } from '../../../components/settings/Flow'
import { Button, Card, ItemRow, LoadingRows, Message, Pill, Switch } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { count, nameList, plexPersonKind, reconnectBanner, type PlexMessage } from '../../../lib/plexSettings'
import {
  checkExamples,
  checkMetrics,
  checkMinutesLeft,
  checkTotals,
  nobodyCanSend,
  notSentLine,
  orList,
  SEND_STEPS,
  sendChanges,
  sendCheckMessage,
  sendDraft,
  sendQueueMessage,
  sendRow,
  sendSaved,
  sendSaveLabel,
  sendSaveMessage,
  sendStep,
  turningOffMessage,
  verb,
  type SendKept,
  type SendSaved,
} from '../../../lib/plexSending'
import { FlowWaiting, ListCard, Metrics, PlexNote, RowTable, Working } from './parts'
import { plexCrumbs, plexHref, sendKey, useClock, usePlexConnection, useStored } from './state'

/**
 * Send to Plex: Who sends → Earlier marks → Turned on. Saving Who sends
 * turns sending on at once; Earlier marks offers, once, what the people just
 * turned on watched here before, and is skipped when nobody new was turned
 * on. Back never undoes a save.
 */
export function SendFlow({ step }: { step?: string }) {
  const { query, connection } = usePlexConnection()
  const crumbs = plexCrumbs('send')
  if (query.isPending || query.isError)
    return <FlowWaiting crumbs={crumbs} steps={SEND_STEPS} title="Who sends to Plex?" error={query.isError} retry={() => void query.refetch()} />
  if (!connection) return <FlowWaiting crumbs={crumbs} steps={SEND_STEPS} title="Who sends to Plex?" missing />
  return <Send key={connection.id} connection={connection} step={step} />
}

type Crumbs = ReturnType<typeof plexCrumbs>

function Send({ connection, step }: { connection: PlexConnection; step?: string }) {
  const go = useGo()
  const id = connection.id
  const crumbs = plexCrumbs('send')
  // Opening the task (no step in the address) starts afresh.
  const [kept, setKept] = useStored<SendKept>(sendKey(id), {}, !step)
  const current = sendStep(step, kept)
  useEffect(() => {
    if (current !== step) go(plexHref('send', current), { replace: true })
  }, [current, step, go])

  if (current === 'done' && kept.saved) return <Done crumbs={crumbs} server={connection.name} kept={kept} />
  if (current === 'earlier' && kept.saved)
    return <Earlier crumbs={crumbs} connection={connection} saved={kept.saved} kept={kept} setKept={setKept} />
  return (
    <WhoSends
      crumbs={crumbs}
      connection={connection}
      onSaved={(saved) => {
        setKept({ saved, finished: saved.on.length === 0 })
        go(plexHref('send', saved.on.length ? 'earlier' : 'done'))
      }}
    />
  )
}

// ---------------------------------------------------------------------------
// 1 · Who sends

function WhoSends({ crumbs, connection, onSaved }: { crumbs: Crumbs; connection: PlexConnection; onSaved: (saved: SendSaved) => void }) {
  const id = connection.id
  const server = connection.name
  const sending = useQuery(plexSendingQuery(id))
  // What Plex says of each person now: a profile may have a PIN since it was linked.
  const plexPeople = useQuery({ ...plexPeopleQuery(id, connection.generation), enabled: connection.status === 'connected' })
  const save = useSavePlexSending(id)
  const [draft, setDraft] = useState<{ generation: number; on: Record<number, boolean> } | null>(null)
  const data = sending.data
  // The switches start as saved, and again after a refresh.
  if (data && (!draft || draft.generation !== data.generation)) setDraft({ generation: data.generation, on: sendDraft(data.people) })

  const head = { tab: 'plex' as const, crumbs, steps: SEND_STEPS, current: 'people', stepHref: (k: string) => plexHref('send', k), title: 'Who sends to Plex?' }
  if (sending.isPending || !draft || !data)
    return (
      <FlowFrame {...head} lede={`For each person you turn on, what they finish here is marked played for them on ${server} about two minutes later.`}>
        {sending.isError ? (
          <Message tone="err" title="Couldn’t read who’s linked" actions={<Button small onClick={() => void sending.refetch()}>Try again</Button>}>
            Nothing was changed. Check this server’s connection, then try again.
          </Message>
        ) : (
          <LoadingRows rows={2} />
        )}
      </FlowFrame>
    )

  const people = data.people
  const connected = data.status === 'connected'
  const plexStatus = new Map(plexPeople.data?.users.map((u) => [u.plexUserId, u.status]))
  const rows = people.map((p) => sendRow(p, !!draft.on[p.userId], server, connected, plexStatus.get(p.plexUserId)))
  const { on, off } = sendChanges(people, draft.on)
  const action = sendSaveLabel(people, draft.on)
  const sendingNames = people.filter((p) => p.sending).map((p) => p.userName)
  const blocked = action.first ? nobodyCanSend(people, rows) : null
  const refresh = () => {
    save.reset()
    setDraft(null)
    void sending.refetch()
    void plexPeople.refetch()
  }
  const submit = () =>
    save.mutate(
      { generation: data.generation, people: [...on, ...off].map((p) => ({ userId: p.userId, enabled: !!draft.on[p.userId] })) },
      { onSuccess: (after) => onSaved(sendSaved(people, draft.on, after.people)) },
    )
  const message: PlexMessage | null = sendSaveMessage(save.error, server, action.first)

  return (
    <FlowFrame
      {...head}
      lede={action.first || !sendingNames.length
        ? `For each person you turn on, a movie or episode they finish here, or mark watched, is marked played for them on ${server} about two minutes later. Only people linked to a Plex person are listed.`
        : `Sending is on for ${nameList(sendingNames)}. Switch people on or off, then save.`}
      next={{
        label: action.label,
        onClick: submit,
        busy: save.isPending,
        busyLabel: 'Saving…',
        disabled: !!action.reason || !people.length,
        reason: people.length ? action.reason : undefined,
      }}
    >
      <div className="space-y-4">
        {!connected && <PlexNote message={reconnectBanner(server)} />}
        {people.length === 0 ? (
          <PlexNote message={{ tone: 'warn', title: 'Nobody is linked yet', body: `Sending is for people linked to a Plex person on ${server}. Link people first.`, fix: { do: 'link', label: 'Link people and libraries' } }} />
        ) : (
          <RowTable
            label="Who sends to Plex"
            columns={['On Plex', 'Status', 'Send']}
            rows={people.map((p, i) => ({
              key: p.userId,
              cells: [
                <div key="who">
                  <b className="font-medium">{p.userName}</b>
                  <div className="text-[13px] text-neutral-400">{plexPersonKind(p.kind)}</div>
                </div>,
                <div key="status">
                  <Pill tone={rows[i].pill.tone}>{rows[i].pill.label}</Pill>
                  {rows[i].note && <p className="mt-1 text-[13px] text-neutral-400">{rows[i].note}</p>}
                </div>,
                <Switch
                  key="send"
                  label={`Send what ${p.userName} watches to Plex`}
                  checked={!!draft.on[p.userId]}
                  disabled={save.isPending || (!draft.on[p.userId] && !rows[i].canTurnOn)}
                  onChange={(value) => {
                    save.reset()
                    setDraft({ ...draft, on: { ...draft.on, [p.userId]: value } })
                  }}
                />,
              ],
            }))}
          />
        )}
        {blocked && <PlexNote message={blocked} />}
        <PlexNote message={turningOffMessage(off)} />
        {message && <PlexNote message={message} focus busy={save.isPending} on={{ refresh, 'try-again': submit }} />}
        <div className="grid gap-4 md:grid-cols-2">
          <ListCard
            title="What goes"
            items={[
              'A movie or episode finished here, or marked watched, one at a time or a whole season.',
              'A rewatch finished here, even if Plex already shows it watched, so Plex’s next episode follows what was watched here.',
              'Plex dates each mark from when it’s sent, not when it was watched.',
            ]}
          />
          <ListCard
            title="What never goes"
            items={['Marking something unwatched. Plex is left as it is.', 'Where someone stopped. Positions stay here.', `Marks brought across from Plex, and titles ${server} doesn’t have.`]}
          />
        </div>
        <p className="text-[13.5px] text-neutral-400">
          Each person can turn it off for themselves under Settings › You › Plex. Turning it off later stops new marks; what was already sent stays on Plex.
        </p>
      </div>
    </FlowFrame>
  )
}

// ---------------------------------------------------------------------------
// 2 · Earlier marks

function Earlier({ crumbs, connection, saved, kept, setKept }: {
  crumbs: Crumbs
  connection: PlexConnection
  saved: SendSaved
  kept: SendKept
  setKept: (k: SendKept) => void
}) {
  const go = useGo()
  const id = connection.id
  const server = connection.name
  const names = nameList(saved.on.map((u) => saved.names[u] ?? 'them'))
  const check = useQuery(plexSendCheckQuery(id, kept.checkId ?? ''))
  const start = useStartPlexSendCheck(id)
  const send = useSendPlexSendCheck(id)
  const now = useClock(15_000)

  const finish = (queued?: number) => {
    setKept({ ...kept, finished: true, queued })
    go(plexHref('send', 'done'))
  }
  const checkAgain = () => {
    send.reset()
    setKept({ ...kept, checkId: undefined })
    start.mutate(saved.on, { onSuccess: (c) => setKept({ ...kept, checkId: c.id }) })
  }
  const head = {
    tab: 'plex' as const,
    crumbs,
    steps: SEND_STEPS,
    current: 'earlier',
    stepHref: (k: string) => plexHref('send', k),
    back: { label: 'Who sends', href: plexHref('send', 'people') },
  }
  const fixes = { 'check-again': checkAgain, 'try-again': () => kept.checkId && send.mutate(kept.checkId, { onSuccess: (q) => finish(q.queued) }) }
  const result: PlexSendCheck | undefined = kept.checkId ? check.data : undefined

  // Not checked yet, or the check couldn't start.
  if (!kept.checkId || (check.isError && !result)) {
    const message = sendCheckMessage(start.error ?? check.error, server)
    return (
      <FlowFrame
        {...head}
        title="Send what they watched before?"
        lede={message
          ? `Sending is on for ${names} from now, whatever happens on this step.`
          : `Sending is on for ${names} from now. Movies and episodes they finished here before today aren’t sent unless you send them now, once.`}
        skip={{ label: 'Don’t send earlier marks', onClick: () => finish() }}
        next={{ label: message?.fix?.do === 'check-again' ? 'Check again' : 'Check what will be sent', onClick: checkAgain, busy: start.isPending, busyLabel: 'Starting…' }}
      >
        <div className="space-y-4">
          {message ? (
            <PlexNote message={message} focus on={fixes} />
          ) : (
            <>
              <ListCard
                title="What the check looks at"
                items={[
                  `Titles ${names} marked watched here, or finished here.`,
                  `Only those ${server} still shows unwatched for them. Nothing is sent where Plex already has it.`,
                  'Marks that came across from Plex are left out.',
                ]}
              />
              <p className="text-[13.5px] text-neutral-400">Checking reads {server} and sends nothing. You’ll see the numbers first.</p>
            </>
          )}
        </div>
      </FlowFrame>
    )
  }

  if (!result || result.status === 'running')
    return (
      <FlowFrame
        {...head}
        title="Checking what will be sent"
        lede={`Reading ${server} for ${names}. Nothing is sent yet.`}
        skip={{ label: 'Don’t send earlier marks', onClick: () => finish() }}
      >
        <Working title={`Reading ${server}`}>
          Large libraries take a few minutes. You can leave this page; the check carries on, and coming back here picks it up.
        </Working>
      </FlowFrame>
    )

  const minutes = checkMinutesLeft(result, now)
  const ended =
    result.status === 'failed' ? sendCheckMessage(result.reason || 'unreachable', server)
    : result.status === 'stale' ? sendCheckMessage('stale_check', server)
    : result.status === 'complete' && !minutes ? sendCheckMessage('check_not_ready', server)
    : null
  if (result.status === 'sent')
    return (
      <FlowFrame {...head} title="Send what they watched before?" lede={`Sending is on for ${names} from now.`} next={{ label: 'Finish', onClick: () => finish() }}>
        <Message tone="ok" title="These earlier marks were already sent">
          They were sent from this check in another tab. Nothing more to do here.
        </Message>
      </FlowFrame>
    )
  if (ended)
    return (
      <FlowFrame
        {...head}
        title="Send what they watched before?"
        lede={`Sending is on for ${names} from now, whatever happens on this step.`}
        skip={{ label: 'Don’t send earlier marks', onClick: () => finish() }}
        next={{ label: 'Check again', onClick: checkAgain, busy: start.isPending, busyLabel: 'Starting…' }}
      >
        <PlexNote message={ended} focus on={fixes} />
      </FlowFrame>
    )

  const totals = checkTotals(result)
  if (!totals.willSend)
    return (
      <FlowFrame {...head} title="Send what they watched before?" lede={`Sending is on for ${names} from now.`} next={{ label: 'Finish', onClick: () => finish(0) }}>
        <Message tone="ok" title="Nothing to send">
          {notSentLine(totals, server)
            ? `Nothing ${names} watched here is waiting to go. Not sent: ${notSentLine(totals, server)} Only new marks will go.`
            : `${server} already shows every title ${names} watched here. Only new marks will go.`}
        </Message>
      </FlowFrame>
    )

  const queueMessage = sendQueueMessage(send.error, server, minutes)
  const notSent = notSentLine(totals, server)
  return (
    <FlowFrame
      {...head}
      title={
        <span className="flex flex-wrap items-center gap-3">
          What will be sent <Pill tone="now">Check good for {count(minutes, 'more minute')}</Pill>
        </span>
      }
      lede="Nothing below has been sent yet."
      skip={{ label: 'Don’t send them', onClick: () => finish() }}
      next={{
        label: `Send ${count(totals.willSend, 'earlier mark')}`,
        onClick: () => send.mutate(result.id, { onSuccess: (q) => finish(q.queued) }),
        busy: send.isPending,
        busyLabel: 'Sending…',
      }}
    >
      <div className="space-y-4">
        <Metrics items={checkMetrics(totals)} />
        <Card>
          {result.people.map((p) => (
            <ItemRow
              key={p.userId}
              title={`${p.userName} · ${count(p.counts.willSend, 'to send', 'to send')}`}
              detail={
                p.status === 'failed'
                  ? `Nothing could be read for ${p.userName}, so nothing is sent for them.`
                  : `${checkExamples(p.examples, p.counts.willSend) || 'Nothing to send.'}${p.status === 'incomplete' ? ` Some of ${p.userName}’s libraries couldn’t be read, and their titles are left out.` : ''}`
              }
            />
          ))}
          {notSent && <ItemRow title="Not sent" detail={notSent} />}
        </Card>
        <Message tone="warn" title="Sent once, dated today">
          Plex records each one as watched today, when it’s sent, not when it was watched here. Earlier marks aren’t offered again after this.
        </Message>
        {queueMessage && <PlexNote message={queueMessage} focus busy={send.isPending} on={fixes} />}
      </div>
    </FlowFrame>
  )
}

// ---------------------------------------------------------------------------
// The finished screen.

function Done({ crumbs, server, kept }: { crumbs: Crumbs; server: string; kept: SendKept }) {
  const saved = kept.saved!
  const name = (u: number) => saved.names[u] ?? 'Someone'
  const on = saved.on.map(name)
  const off = saved.off.map(name)
  const still = saved.sending.filter((u) => !saved.on.includes(u)).map(name)
  const notSending = Object.keys(saved.names).map(Number).filter((u) => !saved.sending.includes(u) && !saved.off.includes(u)).map(name)
  const head = { tab: 'plex' as const, crumbs, steps: SEND_STEPS, current: 'done', finished: 'ok' as const }
  const offLines = off.length
    ? [
        `Nothing more is sent for ${nameList(off)}.`,
        saved.dropped > 0 && `${count(saved.dropped, 'mark')} that ${saved.dropped === 1 ? 'was' : 'were'} waiting for ${nameList(off)} ${saved.dropped === 1 ? 'was' : 'were'} dropped.`,
        saved.sentOff > 0 && `The ${count(saved.sentOff, 'mark')} already sent for ${nameList(off)} ${saved.sentOff === 1 ? 'stays' : 'stay'} on Plex.`,
      ]
    : []

  if (!on.length)
    return (
      <FlowFrame
        {...head}
        title={off.length ? `Sending is off for ${nameList(off)}` : 'Who sends is saved'}
        lede={still.length ? `${nameList(still)} still ${verb(still, 'sends', 'send')} to ${server}.` : `Nobody sends to ${server} now.`}
        next={{ label: 'Back to Plex', href: plexHref() }}
      >
        <div className="grid gap-4 md:grid-cols-2">
          <ListCard title="What changed" items={offLines} />
          <ListCard
            title="What happens next"
            items={off.length ? [`What ${nameList(off)} ${verb(off, 'finishes', 'finish')} here stays here.`, `Turn ${nameList(off)} back on any time. Titles ${nameList(off)} ${verb(off, 'finishes', 'finish')} while it’s off aren’t sent later.`] : []}
          />
        </div>
      </FlowFrame>
    )

  const queued = kept.queued ?? 0
  const earlier = kept.queued === undefined
    ? `Titles ${nameList(on)} watched here before today weren’t sent.`
    : queued
      ? `${count(queued, 'earlier mark')} ${queued === 1 ? 'is' : 'are'} queued and go over the next few minutes. The Plex page counts them.`
      : `${server} already had everything ${nameList(on)} watched here before today.`
  return (
    <FlowFrame
      {...head}
      title={`Sending is on for ${nameList(on)}`}
      lede={queued ? `${count(queued, 'earlier mark')} ${queued === 1 ? 'is' : 'are'} on ${queued === 1 ? 'its' : 'their'} way to ${server}.` : `What ${nameList(on)} ${verb(on, 'finishes', 'finish')} from now on is sent to ${server}.`}
      skip={{ label: 'Back to Plex', href: plexHref() }}
      next={{ label: 'See what was sent', href: `${plexHref()}#send-to-plex` }}
    >
      <div className="grid gap-4 md:grid-cols-2">
        <ListCard
          title="What changed"
          items={[
            `${nameList(on)} ${verb(on, 'sends', 'send')} what they finish here to ${server}.`,
            earlier,
            ...offLines,
            notSending.length > 0 && `${nameList(notSending)} ${verb(notSending, 'doesn’t', 'don’t')} send.`,
          ]}
        />
        <ListCard
          title="What happens next"
          items={[
            `About two minutes after ${orList(on)} ${verb(on, 'finishes', 'finish')} something here, or ${verb(on, 'marks', 'mark')} it watched, it’s marked played for them on ${server}. Unwatched again in those two minutes, nothing is sent.`,
            `If Plex’s own sync is on for their Plex account, Plex copies the mark to the account and their other servers. If it’s off, the mark stays on ${server}.`,
            `${nameList(on)} can turn it off for themselves under Settings › You › Plex.`,
          ]}
        />
      </div>
    </FlowFrame>
  )
}

