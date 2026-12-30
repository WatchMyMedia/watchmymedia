import { useEffect, useRef, useState } from 'react'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { mediaListsQuery } from '../../api/queries'
import { ratingSourcesQuery } from '../../api/ratings'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { Dialog } from '../../components/Dialog'
import { DoneTick, Icon, IconButton } from '../../components/Icon'
import { ScoresLine } from '../../components/Marks'
import { ConfirmDialog, LeaveCheck } from '../../components/settings/Dialogs'
import { MdblistKeyPill } from '../../components/settings/MdblistKeyPill'
import { Button, Card, Field, HubPage, ItemRow, LoadingRows, Message, NextStep, SaveBar, SaveNote, Section, Switch, fieldInput } from '../../components/settings/Frame'
import { errorText, useGo, useInstantSave, useSettingsPage } from '../../components/settings/hooks'
import { useNow } from '../../components/useNow'
import { mdblistKeyState, mdblistSaveError } from '../../lib/listsSettings'
import { movedWords } from '../../lib/rowLayout'
import {
  RATINGS_PILL,
  chooseSource,
  coverageWords,
  keyDetail,
  moveSource,
  previewLine,
  ratingsBanner,
  ratingsState,
  ratingsStatus,
  sameOrder,
  savedOrder,
  sourceDetail,
  sourceRows,
  type RatingsState,
} from '../../lib/ratingsSettings'
import { fetchingSave, orderSave } from '../../lib/ratingsActions'
import { settingsCrumbs, settingsHref } from '../../lib/settingsRoutes'
import type { components } from '../../api/schema'
import { ServerOnly } from './SettingsLayout'
import { ScoresTurnOnFlow } from './ratings/TurnOn'

type Settings = components['schemas']['Settings']
type Overview = components['schemas']['RatingsOverview']

/**
 * Settings › Server › Ratings: the MDBList key, shared with Lists; Fetch
 * review scores, off until an admin turns it on with Turn on review scores,
 * which gets the key first where there is none; how fetching is going; and
 * the scores movie and show pages show, in order, a draft kept with the save
 * bar.
 */
export function RatingsSettings() {
  const page = useSettingsPage()
  return (
    <ServerOnly tab="ratings">
      {page?.task === 'turn-on' ? <ScoresTurnOnFlow step={page.params.step} /> : <RatingsHub />}
    </ServerOnly>
  )
}

const turnOnHref = settingsHref('ratings', 'turn-on')

const LEDE = 'Review scores from Rotten Tomatoes, IMDb, Metacritic and others on movie and show pages, fetched from MDBList with your key.'

function RatingsHub() {
  const settings = useQuery(settingsQuery)
  const now = useNow()
  const go = useGo()
  const [adding, setAdding] = useState(false)
  const s = settings.data
  // Asked again every half minute while titles are being fetched, so the counts move.
  const overview = useQuery({ ...ratingSourcesQuery, refetchInterval: (q) => (s?.ratingsEnabled && q.state.data?.fetching ? 30_000 : false) })
  const state = s ? ratingsState(s, overview.data) : null
  if (!s || !state) {
    return (
      <HubPage crumbs={settingsCrumbs('ratings')} title="Ratings" lede={LEDE}>
        {settings.isError ? <Message tone="err" title="Couldn’t load the settings">{errorText(settings.error)}</Message> : <LoadingRows rows={3} />}
      </HubPage>
    )
  }
  const banner = ratingsBanner(state, overview.data?.lastError)
  return (
    <HubPage
      crumbs={settingsCrumbs('ratings')}
      title="Ratings"
      lede={LEDE}
      pill={RATINGS_PILL[state]}
      banner={banner && (
        <Message tone={banner.tone} title={banner.title} actions={state === 'refused' && <Button small onClick={() => setAdding(true)}>Replace key</Button>}>
          {banner.body}
        </Message>
      )}
      help={<RatingsHelp />}
    >
      {(state === 'nokey' || state === 'off') && (
        <NextStep title="Turn on review scores" action={<Button variant="primary" onClick={() => go(turnOnHref)}>Turn on review scores</Button>}>
          {state === 'nokey'
            ? 'Scores come from MDBList, with your own free account’s key. The steps say where to get one, check it with MDBList and let you choose the scores.'
            : 'The MDBList key is saved, so the steps start at choosing the scores to show.'}
        </NextStep>
      )}
      <KeySection s={s} adding={adding} setAdding={setAdding} />
      <FetchSection s={s} state={state} overview={overview.data} now={now} />
      <SourcesSection s={s} state={state} overview={overview} />
    </HubPage>
  )
}

function RatingsHelp() {
  return (
    <>
      <h4>What people see</h4>
      <p>Every score chosen here, on a line under a movie’s or show’s facts. Episodes keep TMDB’s score.</p>
      <h4>Labels, not logos</h4>
      <p>Scores are labeled in words: RT is Rotten Tomatoes. Screen readers say each source’s name in full.</p>
      <h4>MDBList’s quota</h4>
      <p>A free account has 1,000 requests a day. A library of 3,400 titles takes about 34 to fetch, and fewer after that. Ratings use at most half of what’s left each day and stop with 200 left, so lists still refresh.</p>
      <h4>One title</h4>
      <p>To fetch a title’s scores again, use Fetch scores again in the More menu <Icon name="more" size={14} className="inline-block align-[-2px]" /> on its page.</p>
    </>
  )
}

/** The MDBList key: shared with Lists, added, replaced or removed here. */
function KeySection({ s, adding, setAdding }: { s: Settings; adding: boolean; setAdding: (on: boolean) => void }) {
  const go = useGo()
  const lists = useQuery(mediaListsQuery)
  const update = useUpdateSettings()
  const [removing, setRemoving] = useState(false)
  const [done, setDone] = useState('')
  const key = mdblistKeyState(s)
  const using = (lists.data?.items ?? []).filter((l) => l.source.kind === 'mdblist').length
  const open = () => {
    update.reset()
    setDone('')
    setAdding(true)
  }
  return (
    <Section title="MDBList">
      <Card>
        <ItemRow
          setting="mdblist-key"
          title="MDBList key"
          pill={<MdblistKeyPill s={s} />}
          detail={keyDetail(key, using)}
          control={key === 'none' ? (
            <Button small onClick={() => go(turnOnHref)}><Icon name="plus" size={16} />Add a key</Button>
          ) : (
            <>
              <Button small onClick={open}>Replace key</Button>
              <Button small variant="danger" onClick={() => { update.reset(); setDone(''); setRemoving(true) }}>Remove key…</Button>
            </>
          )}
        >
          {done && <p role="status" className="settings-fade mt-1 text-sm text-emerald-300"><DoneTick />{done}</p>}
        </ItemRow>
      </Card>
      {adding && (
        <MdblistKeyDialog
          replacing={key !== 'none'}
          onClose={() => setAdding(false)}
          onSaved={() => { setAdding(false); setDone(key === 'none' ? 'Saved. Make a list offers MDBList, and review scores can be turned on.' : 'Saved. Lists and review scores use the new key.') }}
        />
      )}
      {removing && (
        <ConfirmDialog
          title="Remove the MDBList key?"
          stops={['Review scores stop being fetched, and movie and show pages show TMDB’s score again.', 'Lists from MDBList stop being fetched again, and Make a list no longer offers MDBList.']}
          stays={['The titles those lists already hold, and the scores fetched so far, for when a key is added again.']}
          confirmLabel="Remove key"
          busy={update.isPending}
          error={update.isError ? errorText(update.error) : undefined}
          onClose={() => setRemoving(false)}
          onConfirm={() => update.mutate({ listsMdblistKey: '' }, { onSuccess: () => { setRemoving(false); setDone('Removed. Review scores and lists from MDBList stop being fetched.') } })}
        />
      )}
    </Section>
  )
}

/** The MDBList key: one field, checked with MDBList before it is kept. */
function MdblistKeyDialog({ replacing, onClose, onSaved }: { replacing: boolean; onClose: () => void; onSaved: () => void }) {
  const update = useUpdateSettings()
  const [key, setKey] = useState('')
  const trimmed = key.trim()
  const refused = update.isError ? mdblistSaveError(update.error, errorText) : null
  return (
    <Dialog title={replacing ? 'Replace the MDBList key' : 'Add an MDBList key'} onClose={() => { if (!update.isPending) onClose() }} width="max-w-lg">
      <form className="px-6 pt-2 pb-6" onSubmit={(e) => { e.preventDefault(); if (trimmed) update.mutate({ listsMdblistKey: trimmed }, { onSuccess: onSaved }) }}>
        <p className="text-sm text-neutral-300">
          Make a free account at <a href="https://mdblist.com" target="_blank" rel="noreferrer" className="underline">mdblist.com</a>, then copy the API key from your preferences there. The server checks it with MDBList before saving it.
        </p>
        <div className="mt-4">
          <Field label="MDBList API key">
            {(p) => <input {...p} value={key} maxLength={200} autoComplete="off" spellCheck={false} onChange={(e) => { setKey(e.target.value); update.reset() }} className={`${fieldInput} font-mono`} />}
          </Field>
        </div>
        {refused && <Message tone="err" focus className="mt-4" title={refused.title}>{refused.body}</Message>}
        <div className="mt-5 flex flex-wrap justify-end gap-3 border-t border-line pt-4">
          <Button onClick={onClose} disabled={update.isPending} className="flex-1 sm:flex-none">Cancel</Button>
          <Button type="submit" variant="primary" busy={update.isPending} busyLabel="Checking with MDBList…" disabled={!trimmed} className="flex-1 sm:flex-none">Save key</Button>
        </div>
      </form>
    </Dialog>
  )
}

/**
 * Fetch review scores: its privacy sentence, and how fetching is going. Off,
 * it opens Turn on review scores; on, it is a switch that saves at once.
 */
function FetchSection({ s, state, overview, now }: { s: Settings; state: RatingsState; overview?: Overview; now: number }) {
  const go = useGo()
  const update = useUpdateSettings()
  const note = useInstantSave()
  const on = !!s.ratingsEnabled
  return (
    <Section title="Review scores" setting="ratings-fetch">
      <Card>
        <ItemRow
          title="Fetch review scores"
          detail="When this is on, the server sends MDBList the TMDB id of every movie and show in your libraries, and again as scores go stale, so MDBList can see what your libraries hold. Nothing about who watches what is sent."
          control={on
            ? <Switch label="Fetch review scores" checked={on} disabled={note.state.status === 'saving'} onChange={(next) => { const save = fetchingSave(next); void note.run(() => update.mutateAsync(save.body), save.saved) }} />
            // Just turned off here, the button takes the switch's focus.
            : <Button small autoFocus={note.state.status === 'saved'} onClick={() => go(turnOnHref)}>Turn on…</Button>}
        >
          {note.state.status !== 'idle' && <p className="mt-2"><SaveNote state={note.state} /></p>}
        </ItemRow>
        {on && overview && (
          <div className="px-5 py-3">
            <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-[18px] gap-y-1.5 text-[13.5px]">
              {ratingsStatus(state, overview, now).map((r) => (
                <div key={r.label} className="contents">
                  <dt className="text-neutral-400">{r.label}</dt>
                  <dd className={r.tone === 'warn' ? 'text-warn' : r.tone === 'err' ? 'text-red-300' : 'text-neutral-100'}>{r.value}</dd>
                </div>
              ))}
            </dl>
          </div>
        )}
      </Card>
    </Section>
  )
}

/** The scores to show, ticked and in order, with how many titles have each and a preview of a movie page's line; Save keeps the order. */
function SourcesSection({ s, state, overview }: { s: Settings; state: RatingsState; overview: UseQueryResult<Overview> }) {
  const update = useUpdateSettings()
  const sources = overview.data?.sources ?? []
  const saved = savedOrder(s, sources)
  const [draft, setDraft] = useState<string[] | null>(null)
  const [said, setSaid] = useState('')
  const [note, setNote] = useState('')
  const order = draft ?? saved
  const dirty = !!draft && !sameOrder(draft, saved)
  const { chosen, others } = sourceRows(sources, order)
  const fetching = state === 'fetching'
  // After a move, focus stays on the arrow that moved the source, or the other one at either end.
  const list = useRef<HTMLDivElement>(null)
  const refocus = useRef<{ source: string; dir: 'up' | 'down' } | null>(null)
  useEffect(() => {
    const r = refocus.current
    refocus.current = null
    if (!r || !list.current) return
    const row = list.current.querySelector<HTMLElement>(`[data-source="${r.source}"]`)
    const want = row?.querySelector<HTMLButtonElement>(`[data-dir="${r.dir}"]`)
    const other = row?.querySelector<HTMLButtonElement>(`[data-dir="${r.dir === 'up' ? 'down' : 'up'}"]`)
    ;(want && !want.disabled ? want : other)?.focus()
  }, [order])

  const change = (next: string[]) => {
    setDraft(next)
    setNote('')
    update.reset()
  }
  const move = (source: string, label: string, by: -1 | 1) => {
    refocus.current = { source, dir: by < 0 ? 'up' : 'down' }
    const next = moveSource(order, source, by)
    change(next)
    setSaid(movedWords(label, next.indexOf(source), next.length))
  }
  const save = () => {
    const { body, saved } = orderSave(order)
    update.mutate(body, { onSuccess: () => { setDraft(null); setNote(saved) } })
  }

  return (
    <Section title="Scores to show, in this order" setting="ratings-sources" aside={<span className="text-[13px] text-dim">For everyone on this server</span>}>
      <LeaveCheck when={dirty} what="The order of the review scores isn’t saved." />
      <SaveBar dirty={dirty} saving={update.isPending} error={update.isError ? errorText(update.error) : undefined} onDiscard={() => { setDraft(null); update.reset() }} onSave={save} />
      {overview.isPending ? (
        <LoadingRows rows={4} />
      ) : overview.isError ? (
        <Message tone="err" title="Couldn’t load the review score sources" actions={<Button small onClick={() => void overview.refetch()}>Try again</Button>}>
          {errorText(overview.error)}
        </Message>
      ) : (
        <Card>
          <div ref={list}>
            {chosen.map((src, i) => (
              <div key={src.source} data-source={src.source} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line px-5 py-2.5">
                <SourceName label={src.label} detail={sourceDetail(src)} checked disabled={chosen.length === 1} onChange={() => change(chooseSource(order, src.source, false))} />
                <span className="text-sm text-neutral-300 tabular-nums">{coverageWords(src.titles, fetching)}</span>
                <span className="flex gap-2">
                  <IconButton data-dir="up" icon="arrow-up" size={16} tip="below-end" label={`Move ${src.label} up`} disabled={i === 0} onClick={() => move(src.source, src.label, -1)} className={square} />
                  <IconButton data-dir="down" icon="arrow-down" size={16} tip="below-end" label={`Move ${src.label} down`} disabled={i === chosen.length - 1} onClick={() => move(src.source, src.label, 1)} className={square} />
                </span>
              </div>
            ))}
            {others.length > 0 && (
              <div className="border-b border-line pb-1">
                <h4 className="px-5 pt-2.5 pb-1 text-xs font-semibold tracking-[.06em] text-dim uppercase">Not shown</h4>
                {others.map((src) => (
                  <div key={src.source} data-source={src.source} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-1.5">
                    <SourceName label={src.label} detail={sourceDetail(src)} checked={false} onChange={() => change(chooseSource(order, src.source, true))} />
                    <span className="text-sm text-neutral-300 tabular-nums sm:mr-[100px]">{coverageWords(src.titles, fetching)}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
          <div className="px-5 py-3.5">
            <p className="text-[13px] text-neutral-400">On a movie page</p>
            <ScoresLine ratings={previewLine(chosen)} className="mt-1 text-[15px]" />
            <p className="mt-2 text-[13px] text-dim">A title with none of these shows TMDB’s score, as now. Cards, the list view and search show the first one a title has.</p>
          </div>
        </Card>
      )}
      <p className="sr-only" aria-live="polite">{said}</p>
      {note && !dirty && <p role="status" className="settings-fade mt-3 text-sm text-emerald-300"><DoneTick />{note}</p>}
    </Section>
  )
}

const square = 'grid h-10 w-10 shrink-0 place-items-center rounded-md border border-line-2 text-neutral-200 hover:bg-surface-2 hover:text-accent disabled:border-line disabled:bg-transparent disabled:text-neutral-600'

/** A source's tick box, its label and what the label stands for: "RT Rotten Tomatoes". */
function SourceName({ label, detail, checked, disabled, onChange }: { label: string; detail: string; checked: boolean; disabled?: boolean; onChange: () => void }) {
  return (
    <label className={`flex min-h-10 min-w-0 flex-1 basis-56 items-center gap-3 ${disabled ? '' : 'cursor-pointer'}`}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} className="h-[18px] w-[18px] shrink-0 accent-accent" />
      <span className="min-w-0">
        <b className={`font-semibold ${checked ? '' : 'text-neutral-300'}`}>{label}</b>
        {detail && <span className="text-neutral-400"> {detail}</span>}
      </span>
    </label>
  )
}
