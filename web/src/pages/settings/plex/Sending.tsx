import type { ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { PlexSending } from '../../../api/plexSending'
import { Button, Card, ItemRow, LoadingRows, Message, Pill, Section } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { plexPersonKind } from '../../../lib/plexSettings'
import { exampleLine, personQuiet, sendingPill, sendingSummary, weekLine } from '../../../lib/plexSending'
import { RowTable } from './parts'
import { plexHref, useClock } from './state'

/**
 * The hub's Send to Plex section: waiting for links, off for everyone, or
 * who sends with what was sent in the last 7 days and, behind Details, a
 * row per linked person. Only this section waits or fails; sending carries on
 * whatever it shows, since the counts are only a report.
 */
export function SendingSection({ server, linked, sending, optional, primary, open, setOpen }: {
  server: string
  /** Somebody is linked, so there is anyone to send for. */
  linked: boolean
  sending?: UseQueryResult<PlexSending>
  /** Not set up yet: the section says it is optional. */
  optional: boolean
  /** No Next step on the hub, so this section has the one filled button. */
  primary: boolean
  open: boolean
  setOpen: (open: boolean) => void
}) {
  const go = useGo()
  const now = useClock(30_000)
  const title = optional ? 'Send to Plex · optional' : 'Send to Plex'
  if (!linked || !sending)
    return (
      <Section title={title} setting="send-to-plex">
        <Card className="opacity-60">
          <ItemRow title="After linking people" detail={`Send what people finish here back to ${server}, for the people you choose. Off until you turn it on.`} />
        </Card>
      </Section>
    )
  if (sending.isPending)
    return (
      <Section title={title} setting="send-to-plex">
        <LoadingRows rows={1} />
      </Section>
    )
  if (sending.isError || !sending.data)
    return (
      <Section title={title} setting="send-to-plex">
        <Message tone="err" title="Couldn’t read what was sent" actions={<Button small onClick={() => void sending.refetch()}>Try again</Button>}>
          Sending carries on; only this report is missing. Try again.
        </Message>
      </Section>
    )

  const data = sending.data
  const summary = sendingSummary(data)
  if (summary.kind === 'waiting')
    return (
      <Section title={title} setting="send-to-plex">
        <Card className="opacity-60">
          <ItemRow title="After linking people" detail={`Send what people finish here back to ${server}, for the people you choose. Off until you turn it on.`} />
        </Card>
      </Section>
    )
  if (summary.kind === 'off')
    return (
      <Section title={title} setting="send-to-plex">
        <Card>
          <ItemRow
            title="Off for everyone"
            detail={`Send what people finish here back to ${server}, marked played for them with their own Plex sign-in. You choose who; each of them can turn it off for themselves.`}
            control={<Beside><Button variant={primary ? 'primary' : 'secondary'} small={!primary} onClick={() => go(plexHref('send'))}>Choose who sends</Button></Beside>}
          >
            <Under><Button variant={primary ? 'primary' : 'secondary'} small={!primary} onClick={() => go(plexHref('send'))}>Choose who sends</Button></Under>
          </ItemRow>
        </Card>
      </Section>
    )

  const buttons = (
    <>
      <Button small onClick={() => go(plexHref('send'))}>Change who sends</Button>
      <Button small aria-expanded={open} onClick={() => setOpen(!open)}>{open ? 'Hide details' : 'Details'}</Button>
    </>
  )
  return (
    <Section title={title} setting="send-to-plex">
      <Card>
        <ItemRow
          title={summary.title}
          pill={<Pill tone={summary.on ? 'ok' : 'off'}>{summary.on ? 'On' : 'Off'}</Pill>}
          detail={summary.line}
          control={<Beside>{buttons}</Beside>}
        >
          <Under>{buttons}</Under>
        </ItemRow>
        {open && <SendingDetails data={data} server={server} now={now} />}
      </Card>
    </Section>
  )
}

// The row's buttons sit beside its words from the sm width up, and under
// them on phones, where beside them they would squeeze the words to a letter
// a line. One of the two copies is hidden at each width.
function Beside({ children }: { children: ReactNode }) {
  return <div className="hidden flex-wrap items-center gap-2 sm:flex">{children}</div>
}

function Under({ children }: { children: ReactNode }) {
  return <div className="mt-3 flex flex-wrap gap-2 sm:hidden">{children}</div>
}

function SendingDetails({ data, server, now }: { data: PlexSending; server: string; now: number }) {
  return (
    <div className="space-y-3 px-5 py-4">
      <RowTable
        label="What was sent for each person"
        columns={['Person', 'Sending', 'Last 7 days']}
        rows={data.people.map((p) => {
          const pill = sendingPill(p)
          const quiet = personQuiet(p, server)
          const week = weekLine(p.lastWeek, p.waiting)
          const examples = exampleLine(p.examples, server, now, p.userName)
          return {
            key: p.userId,
            cells: [
              <div key="who">
                <b className="font-medium">{p.userName}</b>
                <div className="text-[13px] text-neutral-400">{plexPersonKind(p.kind)}</div>
              </div>,
              <Pill key="pill" tone={pill.tone}>{pill.label}</Pill>,
              <div key="week" className="text-neutral-200">
                {quiet ? <span className="text-[13px] text-neutral-400">{quiet}</span> : (week || (p.sending ? 'Nothing sent yet' : '—'))}
                {!quiet && examples && <div className="mt-0.5 text-[13px] text-neutral-400">{examples}</div>}
              </div>,
            ],
          }
        })}
      />
      <p className="text-[13px] text-neutral-400">
        Not on Plex: {server} doesn’t have the title. Needs a closer match: Plex has more than one version and none is clearly the one. Neither is sent.
      </p>
    </div>
  )
}
