import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { invalidateLimits, limitsCheckQuery, removeUserLimits, saveUserLimits, userLimitsQuery } from '../../../api/limits'
import { visibleConfirmationError, withConfirm } from '../../../api/withConfirm'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, ItemRow, LoadingRows, Message, Pill, SaveNote, Section, Switch, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo, useInstantSave } from '../../../components/settings/hooks'
import {
  aboveQuality, copyOf, draftBody, draftFrom, everythingLine, filmsAndEpisodes, foldersLine, limitsRefusal, moreMoviesAndShows, qualityLine, ratingLine,
  summaryLine, titlesLine, unratedLine, type LimitSummary,
} from '../../../lib/limits'
import { seeAsHref } from '../../../lib/seeAs'
import { settingsHref } from '../../../lib/settingsRoutes'
import { possessive } from '../../../lib/usersSettings'
import { notePerson, openSetup, usePersonNotice } from './watchStore'
import { Path, RatingsAnd, Tally } from './WatchParts'

type Person = { id: number; name: string; isAdmin: boolean }
type Other = { id: number; name: string; isAdmin: boolean; limits?: LimitSummary }

/**
 * What a person can watch, on their page: before any limits, one sentence and
 * the one action (with Copy limits from… beside it); with limits, how much
 * they can watch, a row per part with Change, and the Live TV switch, which
 * saves at once. A folder added since their folders were chosen is a banner
 * at the top with the button that opens Folders.
 */
export function WatchSection({ person, others }: { person: Person; others: readonly Other[] }) {
  const go = useGo()
  const name = person.name
  const state = useQuery(userLimitsQuery(person.id))
  const limits = state.data?.limits
  const saved = draftFrom(limits)
  const check = useQuery({ ...limitsCheckQuery(person.id, draftBody(saved)), enabled: !!limits })
  const notice = usePersonNotice(person.id)
  const part = (p: string) => settingsHref('users', person.id, 'watch', p)
  const banner = notice && (
    <Message tone={notice.tone} title={notice.title} actions={<Button small variant="quiet" onClick={() => notePerson(null)}>Dismiss</Button>}>{notice.text}</Message>
  )

  if (state.isPending) {
    return <Section title={`What ${name} can watch`}><LoadingRows rows={3} /></Section>
  }
  if (state.isError) {
    return (
      <Section title={`What ${name} can watch`}>
        <Message tone="err" title={`Couldn’t read what ${name} can watch`} actions={<Button small onClick={() => void state.refetch()}>Try again</Button>}>
          {errorText(state.error)} Nothing has changed for {name}.
        </Message>
      </Section>
    )
  }
  const st = state.data

  if (!limits) {
    return (
      <div className="space-y-3">
        {banner}
        <Section title={`What ${name} can watch`}>
          <Card padded>
            <h4 className="flex flex-wrap items-center gap-2 font-semibold">Everything <Pill>No limits</Pill></h4>
            <p className="mt-1 text-sm text-neutral-300">{everythingLine(name, st.library)}</p>
            <p className="mt-2 text-sm text-neutral-400">
              Limits keep part of the server to yourself: the folders someone can watch from, the highest quality and rating, and single titles allowed or hidden by name. Nothing changes for {name} until you have seen a review.
            </p>
            <div className="mt-3.5 flex flex-wrap items-center gap-2.5">
              <Button variant="primary" onClick={() => { notePerson(null); openSetup(person.id, saved); go(settingsHref('users', person.id, 'watch', 'setup', 'folders')) }}>
                Choose what {name} can watch
              </Button>
              <CopyFrom person={person} others={others} folders={st.folders.length} />
            </div>
          </Card>
        </Section>
      </div>
    )
  }

  const folders = foldersLine(st.folders, limits.allFolders)
  const undecided = st.folders.filter((f) => f.undecided)
  const quality = qualityLine(saved.maxQuality, saved.convertAbove, check.data?.qualityOnly)
  const rating = ratingLine(saved)
  return (
    <div className="space-y-3">
      {banner}
      {undecided.length > 0 && (
        <Message tone="warn" title={undecided.length === 1 ? `A new folder isn’t in ${possessive(name)} limits yet` : `${undecided.length} new folders aren’t in ${possessive(name)} limits yet`}
          actions={<Button small onClick={() => go(part('folders'))}>Choose {possessive(name)} folders</Button>}>
          {undecided.map((f, i) => <span key={f.id}>{i > 0 && ', '}<Path>{f.path}</Path></span>)} {undecided.length === 1 ? 'was' : 'were'} added since {possessive(name)} folders were chosen. {name} won’t be able to watch from {undecided.length === 1 ? 'it' : 'them'} until you check {undecided.length === 1 ? 'it' : 'them'}.
        </Message>
      )}
      <Section title={`What ${name} can watch`} aside={<Button small onClick={() => go(seeAsHref(person.id))}>See as {name}</Button>}>
        <Tally
          label={`${name} can watch`}
          counts={st.visible}
          library={st.library}
          note={`Everything else is absent for ${name}: on Home, in search, in rows and lists, and by link. New titles follow these limits as they arrive.`}
        />
        <Card className="mt-3">
          <ItemRow
            title="Folders"
            detail={<><b className="font-semibold text-neutral-100">{folders.lead}</b> {folders.rest}{folders.off.length > 0 && <> Not {folders.off.slice(0, 2).map((p, i) => <span key={p}>{i > 0 && ' or '}<Path>{p}</Path></span>)}{folders.off.length > 2 && ` or ${folders.off.length - 2} more`}.</>}</>}
            control={<Button small onClick={() => go(part('folders'))} aria-label={`Change ${possessive(name)} folders`}>Change</Button>}
          />
          <ItemRow
            title="Quality"
            detail={<><b className="font-semibold text-neutral-100">{quality.lead}</b> {check.isPending && saved.maxQuality ? '' : quality.rest}</>}
            control={<Button small onClick={() => go(part('quality'))} aria-label={`Change ${possessive(name)} quality`}>Change</Button>}
          />
          <ItemRow
            title="Rating"
            detail={<>
              <span className="block"><b className="font-semibold text-neutral-100">{rating.name}</b>{rating.upTo.length > 0 && (saved.band === 'custom' ? ` ${rating.upTo.join(', ')}.` : <> up to <RatingsAnd list={rating.upTo} />.</>)}</span>
              {check.data && <span className="block">{unratedLine(check.data.unrated, saved.hideUnrated)}</span>}
            </>}
            control={<Button small onClick={() => go(part('rating'))} aria-label={`Change ${possessive(name)} rating`}>Change</Button>}
          />
          <ItemRow
            title="Titles by name"
            detail={<><b className="font-semibold text-neutral-100">{titlesLine(saved.titles)}</b> {saved.titles.length ? 'These win over the rating.' : `Allow or hide a single title for ${name} here, or from the title’s own page.`}</>}
            control={<Button small onClick={() => go(part('titles'))} aria-label={`Change ${possessive(name)} titles by name`}>Change</Button>}
          />
          <LiveTVRow person={person} version={limits.version ?? 0} />
        </Card>
      </Section>
    </div>
  )
}

/** Copy another person's limits into the setup, which opens at Folders with their choices. */
function CopyFrom({ person, others, folders }: { person: Person; others: readonly Other[]; folders: number }) {
  const qc = useQueryClient()
  const go = useGo()
  const [failed, setFailed] = useState<string | null>(null)
  const limited = others.filter((o) => o.id !== person.id && !o.isAdmin && o.limits)
  if (!limited.length) return null
  return (
    <>
      <label>
        <span className="sr-only">Copy another person’s limits</span>
        <select
          value=""
          onChange={(e) => {
            const from = limited.find((o) => o.id === Number(e.target.value))
            if (!from) return
            setFailed(null)
            void qc.fetchQuery(userLimitsQuery(from.id)).then(
              (st) => {
                const copied = copyOf(draftFrom(st.limits))
                openSetup(person.id, draftFrom(undefined), copied)
                go(settingsHref('users', person.id, 'watch', 'setup', 'folders'))
              },
              (error: unknown) => setFailed(`Couldn’t read ${possessive(from.name)} limits. ${errorText(error)}`),
            )
          }}
          className={`${fieldInput} min-w-[12rem] sm:w-auto`}
        >
          <option value="">Copy limits from…</option>
          {limited.map((o) => <option key={o.id} value={o.id}>{o.name}: {o.limits && summaryLine(o.limits, folders)}</option>)}
        </select>
      </label>
      {failed && <p role="alert" className="basis-full text-sm text-red-300">{failed}</p>}
    </>
  )
}

/** The Live TV switch, beside the household's: saves at once, and asks for the password away from home. */
function LiveTVRow({ person, version }: { person: Person; version: number }) {
  const qc = useQueryClient()
  const save = useInstantSave<boolean>()
  const state = useQuery(userLimitsQuery(person.id))
  const on = save.shown(state.data?.limits?.liveTv ?? true)
  const name = person.name
  return (
    <ItemRow
      title="Live TV"
      detail={<>
        <span className="block">{on ? `${name} can watch channels.` : `${name} can’t watch channels.`} Recordings are titles like any other, so the folders, quality and rating above decide them.</span>
        <SaveNote state={save.state} />
      </>}
      control={
        <Switch
          checked={on}
          disabled={save.state.status === 'saving' || !state.data?.limits}
          label={`${name} can watch Live TV`}
          onChange={(next) => {
            const limits = state.data?.limits
            if (!limits) return
            const refusal = (error: unknown) => limitsRefusal(error, name, 'save', 'as before')
            // Asked for again just now; the switch stands as chosen until they are here.
            const readAgain = () => { invalidateLimits(qc, person.id); return state.refetch({ cancelRefetch: false }) }
            void save.run(async () => {
              try {
                await withConfirm(() => saveUserLimits(person.id, { ...draftBody(draftFrom(limits)), liveTv: next, version }), 'change what this person can watch')
              } catch (error) {
                // Another admin saved first. Theirs are read before that is said, so the next press is
                // made on what the page shows, and isn't refused again for the version it was opened at.
                if (refusal(error).reload) {
                  const now = await readAgain()
                  // With no limits left, this row goes too, so the banner says it.
                  if (now.isSuccess && !now.data.limits) notePerson({ id: person.id, tone: 'warn', title: `Another admin removed ${possessive(name)} limits a moment ago`, text: `Your change wasn’t saved. ${name} can watch everything on this server now.` })
                }
                throw error
              }
              await readAgain()
            }, next ? `${name} can watch Live TV now.` : `${name} can’t watch Live TV now. Anything ${name} was watching on it stops.`, {
              value: next,
              why: (error) => refusal(error).reload
                ? { message: `${refusal(error).title}, so yours wasn’t saved.`, now: 'This page shows theirs now.' }
                : `${refusal(error).title}.`,
            })
          }}
        />
      }
    />
  )
}

/** Remove limits, under Remove above Delete: what comes back, in numbers. */
export function RemoveLimitsRow({ person }: { person: Person }) {
  const state = useQuery(userLimitsQuery(person.id))
  const [open, setOpen] = useState(false)
  const st = state.data
  if (!st?.limits) return null
  const more = { movies: st.library.movies - st.visible.movies, shows: st.library.shows - st.visible.shows }
  return (
    <>
      <ItemRow
        title={`Remove ${possessive(person.name)} limits`}
        detail={more.movies || more.shows ? `${person.name} could watch everything again: ${moreMoviesAndShows(more)}.` : `${person.name} could watch everything again.`}
        control={<Button small variant="danger" guarded onClick={() => setOpen(true)}>Remove limits…</Button>}
      />
      {open && <RemoveLimitsDialog person={person} onClose={() => setOpen(false)} />}
    </>
  )
}

/**
 * "Remove Alex's limits?": what shows again, with numbers, which titles by
 * name are deleted, and what stays. No name to type: limits can be set again
 * in a minute.
 */
function RemoveLimitsDialog({ person, onClose }: { person: Person; onClose: () => void }) {
  const qc = useQueryClient()
  const state = useQuery(userLimitsQuery(person.id))
  const limits = state.data?.limits
  const saved = draftFrom(limits)
  const check = useQuery({ ...limitsCheckQuery(person.id, draftBody(saved)), enabled: !!limits })
  const name = person.name
  const remove = useMutation({
    mutationFn: () => withConfirm(() => removeUserLimits(person.id), 'remove this person’s limits'),
    onSuccess: () => {
      const st = state.data
      const more = st ? { movies: st.library.movies - st.visible.movies, shows: st.library.shows - st.visible.shows } : undefined
      notePerson({ id: person.id, tone: 'ok', title: `${possessive(name)} limits are removed`, text: `${name} can watch everything on this server again${more && (more.movies || more.shows) ? `: ${moreMoviesAndShows(more)}` : ''}, on every device.` })
      invalidateLimits(qc, person.id)
      onClose()
    },
  })
  const st = state.data
  const back: React.ReactNode[] = []
  if (st && limits) {
    const more = { movies: st.library.movies - st.visible.movies, shows: st.library.shows - st.visible.shows }
    const why: React.ReactNode[] = []
    const off = st.folders.filter((f) => !f.allowed)
    if (!limits.allFolders && off.length) why.push(<>everything in {off.slice(0, 2).map((f, i) => <span key={f.id}>{i > 0 && ' and '}<Path>{f.path}</Path></span>)}{off.length > 2 && ` and ${off.length - 2} more folders`}</>)
    if (saved.maxQuality && !saved.convertAbove && check.data && (check.data.qualityOnly.movies || check.data.qualityOnly.episodes)) why.push(`the ${filmsAndEpisodes(check.data.qualityOnly)} that are only in ${aboveQuality(saved.maxQuality)}`)
    if (saved.band !== 'none') {
      const r = ratingLine(saved)
      why.push(saved.band === 'custom' ? 'everything above the ratings you chose' : <>everything rated above <RatingsAnd list={r.upTo} /></>)
    }
    if (saved.hideUnrated) why.push('the titles with no rating')
    const hidden = saved.titles.filter((t) => !t.allow).length
    if (hidden) why.push(`${hidden === 1 ? 'the title' : `the ${hidden} titles`} hidden by name`)
    back.push(<><b className="font-semibold text-neutral-100">{more.movies || more.shows ? `${moreMoviesAndShows(more)}.` : 'Nothing more to watch now.'}</b>{why.length > 0 && <> That is {why.map((w, i) => <span key={i}>{i > 0 && (i === why.length - 1 ? ', and ' : ', ')}{w}</span>)}.</>}{saved.maxQuality && saved.maxQuality !== '4K' && ` The ${aboveQuality(saved.maxQuality)} files of the other titles come back too.`}</>)
    if (!saved.liveTv) back.push(`Live TV, which is off for ${name} now.`)
  }
  const allowed = saved.titles.filter((t) => t.allow).length
  const hiddenNames = saved.titles.length - allowed
  const refusal = remove.isError && visibleConfirmationError(remove.error) ? limitsRefusal(remove.error, name, 'remove', 'as before') : null
  return (
    <ConfirmDialog
      title={`Remove ${possessive(name)} limits?`}
      lede={`${name} will be able to watch everything on this server again, at once, on every device.`}
      back={back}
      deleted={saved.titles.length ? [`The list of ${[allowed && `${allowed} ${allowed === 1 ? 'title' : 'titles'} allowed by name`, hiddenNames && `${hiddenNames} hidden by name`].filter(Boolean).join(' and ')}.`] : undefined}
      stays={[`${possessive(name)} account, watch history, progress and downloads.${saved.liveTv ? ' Live TV stays as it is.' : ''}`]}
      confirmLabel="Remove limits"
      cancelLabel="Keep limits"
      guarded
      busy={remove.isPending}
      error={refusal && <><b className="block font-semibold">{refusal.title}</b>{refusal.text}</>}
      onConfirm={() => remove.mutate()}
      onClose={onClose}
    >
      <p className="mt-4 text-sm text-neutral-400">You can set limits again at any time, and copy them from another person to save the steps.</p>
    </ConfirmDialog>
  )
}
