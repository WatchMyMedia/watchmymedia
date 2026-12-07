import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { myPlexSendingQuery, useSaveMyPlexSending } from '../../api/plexSending'
import { useAuth } from '../../authContext'
import { Button, Card, HubPage, ItemRow, LoadingRows, Message, SaveNote, Section, Switch } from '../../components/settings/Frame'
import { useGo, useInstantSave } from '../../components/settings/hooks'
import { myBanner, myLede, mySavedLine, myWaitingLine, outcomeWords, sendTitle, type MySending } from '../../lib/plexSending'
import { settingsCrumbs, settingsHref } from '../../lib/settingsRoutes'
import { ListCard } from './plex/parts'
import { plexHref, useClock } from './plex/state'

/**
 * Settings › You › Plex: the person's own switch for sending what they
 * watch here to the Plex server an admin linked them on, which wins over the
 * admin's. It saves at once in its row. The tab is in the sidebar only while
 * there is something to show; opened by its address otherwise, it says why.
 */
export function MyPlexSettings() {
  const query = useQuery(myPlexSendingQuery())
  const crumbs = settingsCrumbs('plex-sending')
  if (query.isPending)
    return (
      <HubPage crumbs={crumbs} title="Plex" lede="Checking sending to Plex…">
        <LoadingRows rows={2} />
      </HubPage>
    )
  if (query.isError)
    return (
      <HubPage crumbs={crumbs} title="Plex">
        <Message tone="err" title="Couldn’t check sending to Plex" actions={<Button small onClick={() => void query.refetch()}>Try again</Button>}>
          Nothing was changed. Check your connection, then try again.
        </Message>
      </HubPage>
    )
  const mine = query.data
  if (!mine?.available) return <NotForYou />
  return <MySending mine={mine} />
}

function NotForYou() {
  const go = useGo()
  const admin = !!useAuth().user?.isAdmin
  return (
    <HubPage crumbs={settingsCrumbs('plex-sending')} title="Plex">
      <Card padded>
        <h3 className="font-semibold">Sending to Plex isn’t on for you</h3>
        <p className="mt-1 text-sm text-neutral-400">
          An admin turns it on for people linked to a Plex account or profile. Nothing you watch here is sent to Plex.{' '}
          {admin ? 'You can turn it on for yourself under Send to Plex in Settings › Plex.' : 'If you’d like it, ask an admin.'}
        </p>
        <div className="mt-3">
          {admin
            ? <Button onClick={() => go(`${plexHref()}#send-to-plex`)}>Go to Send to Plex</Button>
            : <Button onClick={() => go(settingsHref('playback'))}>Go to Playback</Button>}
        </div>
      </Card>
    </HubPage>
  )
}

function MySending({ mine }: { mine: MySending }) {
  const auth = useAuth()
  const save = useSaveMyPlexSending()
  const note = useInstantSave()
  const now = useClock(30_000)
  // The switch moves as soon as it is pressed, and back if the save is refused.
  const [want, setWant] = useState<boolean | null>(null)
  const on = want ?? mine.on
  const server = mine.server || 'Plex'
  const toggle = (value: boolean) => {
    const waiting = mine.waiting
    setWant(value)
    void note.run(() => save.mutateAsync(value), mySavedLine(value, waiting, server)).then(() => setWant(null))
  }
  const banner = myBanner(mine)
  const week = mine.lastWeek
  const nothingYet = !week.sent && !mine.waiting && !mine.recent.length

  return (
    <HubPage
      crumbs={settingsCrumbs('plex-sending')}
      title="Plex"
      lede={myLede(mine, { name: auth.user?.name, isAdmin: auth.user?.isAdmin })}
      banner={banner && <Message tone={banner.tone} title={banner.title}>{banner.body}</Message>}
    >
      <Section setting="send-what-i-watch">
        <Card>
          <ItemRow
            title="Send what I watch to Plex"
            detail={
              <SaveNote
                state={note.state}
                idle={on
                  ? `When you finish a movie or episode here, or mark one watched, it’s marked played for you on ${server} about two minutes later.`
                  : 'Nothing you watch here is sent to Plex.'}
              />
            }
            control={<Switch checked={on} disabled={note.state.status === 'saving'} label="Send what I watch to Plex" onChange={toggle} />}
          />
        </Card>
        {!on && <p className="mt-3 text-[13.5px] text-neutral-400">Titles you finish while this is off aren’t sent later, if you turn it back on.</p>}
      </Section>

      {on && (
        <>
          <div className="grid gap-4 md:grid-cols-2">
            <ListCard
              title="What goes"
              items={[
                'Movies and episodes you finish, or mark watched, here or on a device that was offline.',
                'A rewatch you finish, even if Plex already shows it watched, so Plex’s next episode follows what you watched.',
              ]}
            />
            <ListCard title="What never goes" items={['Marking something unwatched. Plex is left as it is.', 'Where you stopped. Your place stays here.', `Titles ${server} doesn’t have.`]} />
          </div>
          <Section title="Dates and Plex’s own sync">
            <ListCard
              items={[
                'Plex dates each mark from when it’s sent, not when you watched: usually two minutes later, and for a device that was offline, when it’s back online.',
                `If Plex’s own watch-state sync is on for your Plex account, Plex copies the mark to your account and your other Plex servers. If it’s off, the mark stays on ${server}.`,
                'Marked something watched by mistake? Mark it unwatched within two minutes and nothing is sent.',
              ]}
            />
          </Section>
        </>
      )}

      {(on || week.sent > 0) && (
        <Section title="Last 7 days">
          <Card>
            {!on ? (
              <ItemRow title={`${week.sent.toLocaleString()} sent`} detail="These stay on Plex." />
            ) : nothingYet ? (
              <ItemRow title="Nothing sent yet" detail="When you finish a movie or episode here, it shows here." />
            ) : (
              <>
                <ItemRow
                  title={[(week.sent > 0 || !mine.waiting) && `${week.sent.toLocaleString()} sent`, mine.waiting > 0 && `${mine.waiting.toLocaleString()} waiting`].filter(Boolean).join(' · ')}
                  detail={myWaitingLine(mine, server)}
                />
                {mine.recent.map((e) => (
                  <ItemRow key={`${e.itemType}-${e.itemId}-${e.at}`} title={sendTitle(e)} detail={outcomeWords(e, server, now)} />
                ))}
              </>
            )}
          </Card>
        </Section>
      )}
    </HubPage>
  )
}
