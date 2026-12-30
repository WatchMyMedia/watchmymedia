import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { currentNotesOf, featuresSeenQuery, markFeaturesSeen, putAwayOf, usePutAway } from '../../../api/features'
import { serverQuery } from '../../../api/queries'
import { settingsQuery, updateStatusQuery } from '../../../api/settings'
import { useAuth } from '../../../authContext'
import { Button, HrefLink, HubPage, Message, Pill, SectionLabel } from '../../../components/settings/Frame'
import { errorText, useAway, useGo } from '../../../components/settings/hooks'
import { entryView, useReplies, type ReplyState } from '../../../components/features/replies'
import { useNow } from '../../../components/useNow'
import { BASICS, CARDS, FEATURE_GROUPS, FEATURES, type Feature } from '../../../lib/features'
import { backupsLine, buttonFor, headWords, putAwayLine, setupGuide, SHOWN_TROUBLES, STATE_PILL, troubles, walkHref, type GuideRow, type View } from '../../../lib/featuresPage'
import { isNew, newEntries, plainVersion, releaseVersion } from '../../../lib/featuresSeen'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { Bar, FeatureCard, RowLink, StepMark, TaskButton } from './Parts'
import { NotificationsPanel } from './NotificationsPanel'

function viewOf(entry: Feature, replies: ReplyState, now: number, me?: number): View {
  const v = entryView(entry, replies, now, me)
  return v.kind === 'state' ? v : { kind: v.kind }
}

/**
 * Setup & features: what this server can do and what is left to set up.
 * Each entry asks for its own replies side by side, draws its shape while
 * they come, and says Couldn’t check when one fails, leaving the rest.
 */
export function FeaturesHub() {
  const auth = useAuth()
  const now = useNow()
  const replies = useReplies(FEATURES)
  const settings = useQuery(settingsQuery)
  const server = useQuery(serverQuery)
  const updates = useQuery(updateStatusQuery)
  const seen = useQuery(featuresSeenQuery)
  const running = server.data?.version
  const release = releaseVersion(running)
  const version = release && running ? plainVersion(running) : undefined
  const putAway = putAwayOf(settings.data) ?? []

  const views = new Map(FEATURES.map((e) => [e.id, viewOf(e, replies, now, auth.user?.id)]))
  const view = (e: Feature) => views.get(e.id) ?? { kind: 'waiting' as const }
  const guide = setupGuide(BASICS.map((basic) => ({ basic, view: view(basic) })), putAway)
  const found = troubles(FEATURES.map((entry) => ({ entry, view: view(entry) })))
  const fresh = newEntries(CARDS, seen.data ?? undefined, running)
  const head = headWords({ name: server.data?.name ?? '', guide, cards: CARDS.map(view), attention: found.length, newCount: fresh.length, version })

  useMarkSeenOnLeave(seen.data !== null && seen.data !== undefined)
  const [panel, setPanel] = useState(false)
  const { away } = useAway()

  return (
    <HubPage crumbs={settingsCrumbs('features')} title="Setup & features" lede={head.lede} pill={head.pill}>
      {away && <p className="-mt-3 text-[13.5px] text-amber-300">Buttons with a lock ask for your password again, because you’re away from home. One entry lasts 10 minutes on this browser.</p>}
      {found.length > 0 && <Attention found={found} />}
      {fresh.length > 0 && version && <NewBox entries={fresh.slice(0, 3)} views={view} version={version} notes={!!currentNotesOf(updates.data)} />}
      <SetupList rows={guide.rows} done={guide.done} total={guide.total} left={guide.left.length} walk={walkHref(guide.left)} waiting={guide.waiting} />
      <section aria-labelledby="features-more">
        <h3 id="features-more" className="mb-3 text-lg font-semibold tracking-tight">More this server can do</h3>
        <div className="space-y-6">
          {FEATURE_GROUPS.map((g) => (
            <div key={g.id}>
              <SectionLabel>{g.label}</SectionLabel>
              <div className="mt-2 grid gap-3 md:grid-cols-2">
                {CARDS.filter((c) => c.group === g.id).map((c) => (
                  <FeatureCard
                    key={c.id}
                    card={c}
                    view={view(c)}
                    fresh={isNew(c.since, seen.data ?? undefined, running)}
                    onRetry={() => replies.retry(c.reads)}
                    open={c.id === 'notifications' && panel}
                    onOpen={() => setPanel(true)}
                  >
                    <NotificationsPanel outside={settings.data?.outsideAddress} onClose={() => setPanel(false)} />
                  </FeatureCard>
                ))}
              </div>
            </div>
          ))}
        </div>
      </section>
      <Foot
        backups={settings.data ? backupsLine(settings.data.backupKeep, settings.data.backups, now) : null}
        version={running ? plainVersion(running) : undefined}
        notes={!!currentNotesOf(updates.data)}
        checks={updates.data?.enabled !== false}
      />
    </HubPage>
  )
}

/** Leaving the page records the version it was seen on, so the New marks go. A server without the record keeps nothing. */
function useMarkSeenOnLeave(kept: boolean) {
  const qc = useQueryClient()
  const keptNow = useRef(kept)
  useEffect(() => { keptNow.current = kept }, [kept])
  useEffect(() => () => {
    if (!keptNow.current) return
    markFeaturesSeen({ page: true })
      .then(() => qc.invalidateQueries({ queryKey: featuresSeenQuery.queryKey }))
      .catch(() => undefined)
  }, [qc])
}

function Attention({ found }: { found: ReturnType<typeof troubles> }) {
  const id = useId()
  const shown = found.slice(0, SHOWN_TROUBLES)
  const more = found.slice(SHOWN_TROUBLES)
  return (
    <section aria-labelledby={id} className="space-y-3">
      <h3 id={id} className="text-lg font-semibold tracking-tight">Needs attention</h3>
      {shown.map((t) => (
        <Message key={t.entry.id} tone={t.problem.tone} title={t.problem.title} actions={<TaskButton task={t.task} primary small />}>
          {t.problem.body}
        </Message>
      ))}
      {more.length > 0 && (
        <p className="text-[13.5px] text-neutral-400">
          And {more.length} more:{' '}
          {more.map((t, i) => (
            <span key={t.entry.id}>
              {i > 0 && <span aria-hidden="true"> · </span>}
              <a href={`#${t.entry.id}`} className="text-neutral-200 underline hover:text-neutral-100">{t.problem.title}</a>
            </span>
          ))}
        </p>
      )}
    </section>
  )
}

function NewBox({ entries, views, version, notes }: { entries: Feature[]; views: (e: Feature) => View; version: string; notes: boolean }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="rounded-xl border border-accent/40 bg-accent/5 p-4">
      <h3 id={id} className="text-lg font-semibold tracking-tight">New in {version}</h3>
      <ul className="mt-2 divide-y divide-line">
        {entries.map((e) => {
          const v = views(e)
          const button = v.kind === 'state' ? buttonFor(v.state) : null
          return (
            <li key={e.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
              <div className="min-w-0 flex-1 basis-64">
                <h4 className="font-semibold [overflow-wrap:anywhere]"><a href={`#${e.id}`} className="hover:underline">{e.name}</a></h4>
                <p className="text-[13.5px] text-neutral-400">{e.gives}</p>
              </div>
              {button && <TaskButton task={button} small full />}
            </li>
          )
        })}
      </ul>
      <p className="mt-2 text-[13px] text-neutral-400">
        {notes && <><HrefLink href={settingsHref('features', 'whats-new')} className="text-neutral-200 underline hover:text-neutral-100">Everything in {version}</HrefLink> · </>}
        The New marks go when you leave this page.
      </p>
    </section>
  )
}

function SetupList({ rows, done, total, left, walk, waiting }: { rows: GuideRow[]; done: number; total: number; left: number; walk: string | null; waiting: boolean }) {
  const id = useId()
  const go = useGo()
  const putAway = usePutAway()
  return (
    <section aria-labelledby={id} data-setting="setup-guide">
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <h3 id={id} className="text-lg font-semibold tracking-tight">Setup</h3>
        {waiting ? <Bar w="w-20" /> : (
          <>
            <span className="text-sm text-neutral-400">{done} of {total} done</span>
            <span className="meter w-28" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={done} aria-label="Setup">
              <i style={{ width: `${total ? (done / total) * 100 : 0}%` }} />
            </span>
          </>
        )}
      </div>
      <ol className="divide-y divide-line rounded-xl border border-line bg-surface">
        {rows.map((row, i) => (
          <GuideStep key={row.basic.id} row={row} n={i + 1} busy={putAway.isPending && putAway.variables?.add?.includes(row.basic.id) ? 'put' : putAway.isPending && putAway.variables?.remove?.includes(row.basic.id) ? 'back' : undefined}
            onNotNow={() => putAway.mutate({ add: [row.basic.id] })}
            onBringBack={() => putAway.mutate({ remove: [row.basic.id] })} />
        ))}
      </ol>
      {putAway.isError && <Message tone="err" className="mt-3" title="Couldn’t save that">{errorText(putAway.error)}</Message>}
      {walk && (
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <p className="text-[13.5px] text-neutral-400">{left} steps left. Each opens by itself, or go through them in order.</p>
          <Button className="w-full sm:w-auto" onClick={() => go(walk)}>Walk through the rest</Button>
        </div>
      )}
    </section>
  )
}

function GuideStep({ row, n, busy, onNotNow, onBringBack }: { row: GuideRow; n: number; busy?: 'put' | 'back'; onNotNow: () => void; onBringBack: () => void }) {
  const { basic } = row
  const state = 'state' in row ? row.state : null
  const line = state && 'line' in state ? state.line : undefined
  const done = row.kind === 'done' || row.kind === 'config'
  return (
    <li id={basic.id} data-setting={basic.id} aria-current={row.kind === 'now' ? 'step' : undefined} aria-busy={row.kind === 'waiting' || undefined}
      className={`flex scroll-mt-24 gap-3 px-4 py-3.5 ${row.kind === 'put-away' ? 'opacity-70' : ''}`}>
      <StepMark n={n} done={done} tone={row.kind === 'now' ? 'now' : row.kind === 'bad' ? 'bad' : undefined} />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <h4 className="font-semibold">{basic.name}</h4>
          {row.kind === 'now' && <Pill tone="now">Now</Pill>}
          {row.kind === 'bad' && <Pill tone="warn">{STATE_PILL.attention.label}</Pill>}
          {row.kind === 'config' && <Pill tone="ok">{STATE_PILL.config.label}</Pill>}
          {row.kind === 'failed' && <Pill tone="off">Couldn’t check</Pill>}
        </div>
        {row.kind === 'waiting' && <div className="mt-1.5"><Bar w="w-64" /></div>}
        {row.kind === 'failed' && <p className="mt-0.5 text-[13.5px] text-neutral-400">The server didn’t answer about this step. The rest of the page is as it stands.</p>}
        {row.kind === 'put-away' && <p className="mt-0.5 text-[13.5px] text-neutral-400">{putAwayLine(basic)}</p>}
        {line && <p className={`mt-0.5 text-[13.5px] [overflow-wrap:anywhere] ${row.kind === 'bad' ? 'text-warn' : 'text-neutral-400'}`}>{line}</p>}
        {state && (row.kind === 'now' || row.kind === 'todo' || row.kind === 'bad') && 'task' in state && (
          <div className="mt-2.5 flex flex-wrap items-center gap-2">
            <TaskButton task={row.kind === 'bad' ? { ...state.task, label: `Fix: ${state.task.label}` } : state.task} primary={row.kind !== 'todo'} small full />
            {basic.optional && row.kind !== 'bad' && <Button small variant="quiet" busy={busy === 'put'} onClick={onNotNow}>Not now</Button>}
          </div>
        )}
      </div>
      {done && state && 'task' in state && <div className="shrink-0"><RowLink href={state.task.href}>{row.kind === 'config' ? state.task.label : 'Change'}</RowLink></div>}
      {row.kind === 'put-away' && <div className="shrink-0"><Button small variant="quiet" busy={busy === 'back'} onClick={onBringBack}>Bring back</Button></div>}
    </li>
  )
}

function Foot({ backups, version, notes, checks }: { backups: string | null; version?: string; notes: boolean; checks: boolean }) {
  const link = 'text-neutral-200 underline hover:text-neutral-100'
  return (
    <footer className="space-y-1 border-t border-line pt-4 text-[13.5px] text-neutral-400">
      {backups && <p>{backups} <HrefLink href={settingsHref('backups')} className={link}>Open Backups</HrefLink></p>}
      {version && (
        <p>
          Version {version}
          {notes && <> · <HrefLink href={settingsHref('features', 'whats-new')} className={link}>What’s new in this version</HrefLink></>}
          {checks && <> · <HrefLink href="/settings/general#updates" className={link}>Check for updates</HrefLink></>}
        </p>
      )}
    </footer>
  )
}
