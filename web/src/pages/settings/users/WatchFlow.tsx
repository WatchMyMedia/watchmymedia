import { useEffect, useState, type ReactNode } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { invalidateLimits, limitsCheckQuery, saveUserLimits, setUserLimitTitle, userLimitsQuery } from '../../../api/limits'
import { searchQuery, serverQuery } from '../../../api/queries'
import { visibleConfirmationError, withConfirm } from '../../../api/withConfirm'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Card, Choice, Field, HrefLink, ItemRow, LoadingRows, Message, Outcome, Pill, SaveNote, SectionLabel, Switch, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo, useInstantSave } from '../../../components/settings/hooks'
import {
  BANDS, MOVIE_RATINGS, QUALITY_CHOICES, SETUP_STEPS, SHOW_RATINGS, aboveQuality, atTheLine, canLimit, count, countOf, decideFolders, draftBelow, draftBody, draftFrom,
  filmsAndEpisodes, foldersLine, isPart, limitsRefusal, moreMoviesAndShows, moviesAndShows, problemWords, qualityLine, ratingLine, resolveSetupStep, sameLimits, stopsLines,
  titleNow, titlesLine, unratedLine, withTitleRule, type LimitCounts, type LimitsCheck, type LimitsDraft, type LimitsRefusal, type LimitsState, type Part,
  type TitleRule,
} from '../../../lib/limits'
import { seeAsHref } from '../../../lib/seeAs'
import { settingsCrumbs, settingsHref, type Crumb } from '../../../lib/settingsRoutes'
import { possessive } from '../../../lib/usersSettings'
import { usePeople } from './data'
import { changeSetup, closeSetup, notePerson, openSetup, passStep, setupSaved, useSetup } from './watchStore'
import { ChoiceCounts, Kept, Path, Rating, Ratings, RatingsAnd, Tally, TitleLine } from './WatchParts'
import { Icon } from '../../../components/Icon'

type Person = { id: number; name: string; isAdmin: boolean }

const PART_NAMES: Record<Part, string> = { folders: 'folders', quality: 'quality', rating: 'rating', titles: 'titles by name' }

/** A person, their limits, and whether this server can limit them: what every screen here waits for. */
function useWatchPerson(id: number) {
  const server = useQuery(serverQuery)
  const people = usePeople()
  const person = people.users.data?.items.find((u) => u.id === id)
  const state = useQuery({ ...userLimitsQuery(id), enabled: !!person && !person.isAdmin && canLimit(server.data?.apiLevel) })
  return { server, people, person, state }
}

/**
 * The dry run of a draft, kept on screen while the next choice is counted.
 * `fresh` asks again on opening: what saving would stop (plays, Continue
 * watching) changes by the minute.
 */
function useCheck(id: number, draft: LimitsDraft | null, fresh = false) {
  return useQuery({ ...limitsCheckQuery(id, draftBody(draft ?? draftFrom(undefined))), enabled: !!draft, placeholderData: keepPreviousData, refetchOnMount: fresh ? 'always' : true })
}

/**
 * The screens can't open: still loading, no such person, an admin (who
 * can't be limited) or a server too old for limits. Drawn in the flow's
 * frame, with the way back.
 */
function Waiting({ id, crumbs, w }: { id: number; crumbs: Crumb[]; w: ReturnType<typeof useWatchPerson> }) {
  const back = { label: 'Back to Users', href: settingsHref('users') }
  if (w.people.users.isPending || w.server.isPending || (w.person && !w.person.isAdmin && w.state.isPending)) {
    return <FlowFrame tab="users" crumbs={crumbs} title="…"><LoadingRows rows={4} /></FlowFrame>
  }
  if (!canLimit(w.server.data?.apiLevel)) {
    return <FlowFrame tab="users" crumbs={crumbs} title="This server can’t limit what people watch" next={back}><Message>Update the server to choose what each person can watch.</Message></FlowFrame>
  }
  if (!w.person) {
    return (
      <FlowFrame tab="users" crumbs={crumbs} title="This person isn’t here" next={back}>
        <Message tone={w.people.users.isError ? 'err' : 'info'} title={w.people.users.isError ? 'Couldn’t read the people on this server' : 'No one on this server has this address'}>
          {w.people.users.isError ? errorText(w.people.users.error) : 'They may have been deleted.'}
        </Message>
      </FlowFrame>
    )
  }
  if (w.person.isAdmin) {
    return (
      <FlowFrame tab="users" crumbs={crumbs} title={`${w.person.name} is an admin`} next={{ label: `Back to ${w.person.name}`, href: settingsHref('users', id) }}>
        <Message>An admin can always watch everything, so there is nothing to limit.</Message>
      </FlowFrame>
    )
  }
  return (
    <FlowFrame tab="users" crumbs={crumbs} title={`Couldn’t read what ${w.person.name} can watch`} next={{ label: `Back to ${w.person.name}`, href: settingsHref('users', id) }}>
      <Message tone="err" title="The server didn’t answer" actions={<Button small onClick={() => void w.state.refetch()}>Try again</Button>}>{errorText(w.state.error)} Nothing has changed.</Message>
    </FlowFrame>
  )
}

function personCrumbs(id: number, name: string, last: string): Crumb[] {
  return settingsCrumbs('users', { label: name, href: settingsHref('users', id) }, { label: last })
}

/**
 * The guided setup: Folders → Quality → Rating → Titles (optional) →
 * Review → Saved. Each step's counts start from the step before, and
 * nothing is saved until Review, which asks for the password away from
 * home. The step is the address's last segment, so Back is the browser's
 * and a reload stays put; a step opened before the ones ahead of it were
 * passed goes to Folders.
 */
export function WatchSetupFlow({ id, step: requested }: { id: number; step?: string }) {
  const go = useGo()
  const w = useWatchPerson(id)
  const setup = useSetup(id)
  const name = w.person?.name ?? '…'
  const crumbs = personCrumbs(id, name, `What ${name} can watch`)
  const ready = !!w.person && !w.person.isAdmin && !!w.state.data
  // A setup saved earlier starts again when one of its steps is opened, but
  // not from Review, which is where it was just saved (the person's limits
  // read again on the way to Saved).
  const restart = !!setup?.saved && requested !== 'saved' && requested !== 'review'
  useEffect(() => {
    if (ready && w.state.data && (!setup || restart)) {
      if (restart) closeSetup()
      openSetup(id, draftFrom(w.state.data.limits))
    }
  }, [ready, setup, restart, id, w.state.data])
  const step = setup ? resolveSetupStep(requested, setup.passed, !!setup.saved) : null
  useEffect(() => {
    if (step && step.key !== requested) go(settingsHref('users', id, 'watch', 'setup', step.key), { replace: true })
  }, [go, id, requested, step])
  if (!ready || !w.person || !w.state.data) return <Waiting id={id} crumbs={crumbs} w={w} />
  if (!setup || !step) return <FlowFrame tab="users" crumbs={crumbs} title="…"><LoadingRows rows={4} /></FlowFrame>
  return <SetupStep key={step.key} person={w.person} state={w.state.data} setup={setup} step={step.key} crumbs={crumbs} />
}

function SetupStep({ person, state, setup, step, crumbs }: { person: Person; state: LimitsState; setup: NonNullable<ReturnType<typeof useSetup>>; step: string; crumbs: Crumb[] }) {
  const go = useGo()
  const id = person.id
  const name = person.name
  const draft = setup.draft
  const check = useCheck(id, setup.saved ? null : draft, step === 'review')
  const below = step === 'rating' ? draftBelow(draft) : null
  const checkBelow = useQuery({ ...limitsCheckQuery(id, draftBody(below ?? draft)), enabled: !!below, placeholderData: keepPreviousData })
  const href = (key: string) => settingsHref('users', id, 'watch', 'setup', key)
  const set = (change: Partial<LimitsDraft>) => changeSetup(id, change)
  const at = SETUP_STEPS.findIndex((s) => s.key === step)
  const nextKey = SETUP_STEPS[at + 1]?.key
  const prev = at > 0 ? SETUP_STEPS[at - 1] : null
  const advance = () => {
    passStep(id, step)
    if (nextKey) go(href(nextKey))
  }
  const chosen = !sameLimits(setup.base, draft)
  const leave = (
    <LeaveCheck
      when={chosen && !setup.saved}
      within={settingsHref('users', id, 'watch', 'setup')}
      what={`Nothing is saved until the review, so the choices you made for ${name} are lost. ${name} can still watch ${state.limits ? 'what they could before' : 'everything'}.`}
    />
  )
  const common = { tab: 'users' as const, crumbs, steps: SETUP_STEPS, current: step, stepHref: href, wide: true }
  const back: FooterAction | undefined = prev && step !== 'saved' ? { label: prev.label, href: href(prev.key) } : undefined
  const problems = check.data?.problems ?? []

  if (step === 'folders') {
    const none = problems.some((p) => p.code === 'noFolders')
    return (
      <FlowFrame {...common} title={`Which folders can ${name} watch from?`}
        lede={`A title shows for ${name} when at least one of its files is in a folder you leave checked. Nothing is saved until the review.`}
        help={<FoldersHelp name={name} />}
        next={{ label: 'Continue to quality', onClick: advance, disabled: none || (!draft.allFolders && draft.folderIds.length === 0), reason: 'Check at least one folder.' }}>
        {leave}
        <FoldersBody name={name} draft={draft} set={set} state={state} check={check.data} />
        <Tally live label="From these folders" counts={check.data?.afterFolders} library={check.data?.library ?? state.library} note="Before quality, the rating and any titles by name, which come next." />
        <CheckFailed check={check} title="Couldn’t count what’s in these folders" kept="What you checked is kept, and nothing is saved until the review." />
      </FlowFrame>
    )
  }
  if (step === 'quality') {
    return (
      <FlowFrame {...common} title={`What’s the highest quality ${name} can watch?`}
        lede={`A file above the limit isn’t offered to ${name}: not to play, not as a version to pick, not to download. The player’s quality menu stops at the limit as well.`}
        help={<QualityHelp />} back={back} next={{ label: 'Continue to rating', onClick: advance }}>
        {leave}
        <QualityBody name={name} draft={draft} set={set} check={check.data} />
        <Tally live label="At this quality" counts={check.data?.afterQuality} library={check.data?.library ?? state.library} note={`From ${possessive(name)} folders, before the rating and any titles by name.`} />
        <CheckFailed check={check} title="Couldn’t count the files at each quality" kept="Your choice is kept, and nothing is saved until the review." />
      </FlowFrame>
    )
  }
  if (step === 'rating') {
    return (
      <FlowFrame {...common} title={`What’s the highest rating ${name} can watch?`}
        lede={`Each band includes the ones above it. The counts are what ${possessive(name)} folders and quality leave, and they follow your choice.`}
        help={<RatingHelp name={name} />} back={back} next={{ label: 'Continue to titles', onClick: advance }}>
        {leave}
        <RatingBody name={name} draft={draft} set={set} check={check.data} below={below ? checkBelow.data : undefined} onWrongSide={`Allow or hide it by name on the next step.`} />
        <Tally live label="With this rating" counts={check.data?.afterRating} library={check.data?.library ?? state.library} note={ratingTallyNote(check.data, draft.hideUnrated)} />
        <CheckFailed check={check} title="Couldn’t count the titles at each rating" kept="Your choice is kept, and nothing is saved until the review." />
      </FlowFrame>
    )
  }
  if (step === 'titles') {
    return (
      <FlowFrame {...common} title="Any titles to allow or hide by name?"
        lede={`A title you name here wins over the rating, in either direction. Skip this if the rating is enough: you can come back from ${possessive(name)} page, or from any title’s own page.`}
        help={<TitlesHelp name={name} />} back={back}
        skip={{ label: 'Skip for now', onClick: advance }}
        next={{ label: 'Continue to review', onClick: advance }}>
        {leave}
        <TitlesBody name={name} draft={draft} check={check.data} onRule={(t, rule) => set({ titles: withTitleRule(draft, t, rule).titles })} toQuality={href('quality')} />
        <Tally live label="With these titles" counts={check.data?.visible} library={check.data?.library ?? state.library} note={titlesTallyNote(draft)} />
      </FlowFrame>
    )
  }
  if (step === 'review') return <ReviewStep person={person} state={state} setup={setup} common={common} back={back} leave={leave} check={check} />
  return <SavedStep person={person} setup={setup} common={common} />
}

function ReviewStep({ person, state, setup, common, back, leave, check }: {
  person: Person
  state: LimitsState
  setup: NonNullable<ReturnType<typeof useSetup>>
  common: { tab: 'users'; crumbs: Crumb[]; steps: typeof SETUP_STEPS; current: string; stepHref: (k: string) => string; wide: boolean }
  back?: FooterAction
  leave: ReactNode
  check: ReturnType<typeof useCheck>
}) {
  const qc = useQueryClient()
  const go = useGo()
  const name = person.name
  const draft = setup.draft
  const [refusal, setRefusal] = useState<LimitsRefusal | null>(null)
  const save = useMutation({
    mutationFn: () => withConfirm(() => saveUserLimits(person.id, draftBody(draft)), 'save what this person can watch'),
    onSuccess: (after) => {
      setupSaved(person.id, { draft, visible: after.visible, library: after.library, check: check.data })
      invalidateLimits(qc, person.id)
      go(settingsHref('users', person.id, 'watch', 'setup', 'saved'))
    },
    onError: (error) => {
      if (visibleConfirmationError(error)) setRefusal(limitsRefusal(error, name, 'save', state.limits ? 'as before' : 'everything'))
    },
  })
  const c = check.data
  const problems = (c?.problems ?? []).map((p) => problemWords(p.code, p.message, name))
  const blocking = problems.find((p) => p.step === 'folders')
  return (
    <FlowFrame {...common} title={`Check what ${name} will be able to watch`}
      lede={`Nothing has changed yet. Saving applies this at once, on every device ${name} is signed in on.`}
      back={back}
      next={{ label: `Save ${possessive(name)} limits`, guarded: true, busy: save.isPending, busyLabel: 'Saving…', disabled: !c || !!blocking, reason: blocking?.title, onClick: () => { setRefusal(null); save.mutate() } }}>
      {leave}
      <div className="max-w-3xl">
        <Tally label={`${name} will be able to watch`} counts={c?.visible} library={c?.library ?? state.library} note={`Everything else is absent for ${name}: on Home, in search, in rows and lists, and by link.`} />
        <Card padded className="mt-4">
          <h3 className="font-semibold">What you chose</h3>
          {c ? <Chosen name={name} draft={draft} check={c} /> : <p className="mt-2 text-sm text-neutral-400">Counting…</p>}
        </Card>
        <Card padded className="mt-4">
          <h3 className="font-semibold">What happens the moment you save</h3>
          <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
            {stopsLines(name, c?.stops).map((l) => <li key={l}>{l}</li>)}
            <li><b className="font-semibold text-neutral-100">{name} isn’t told.</b> Nothing in {possessive(name)} apps says limits were set. The titles are simply not there.</li>
          </ul>
        </Card>
        {problems.map((p) => (
          <Message key={p.title} tone={p.step === 'folders' ? 'err' : 'warn'} title={p.title} className="mt-4"
            actions={p.step && <HrefLink href={common.stepHref(p.step)} className="inline-flex min-h-[36px] items-center gap-1.5 rounded-md border border-line-2 px-3 text-sm"><Icon name="arrow-left" size={16} />{p.step === 'folders' ? 'Folders' : 'Titles'}</HrefLink>}>
            {p.text}
          </Message>
        ))}
        <CheckFailed check={check} title="Couldn’t count what these limits leave" kept="Your choices are kept, and nothing is saved." />
        {refusal && (
          <Message tone="err" title={refusal.title} className="mt-4" focus
            actions={refusal.reload
              ? <Button small onClick={() => { closeSetup(); void qc.invalidateQueries({ queryKey: ['users', person.id, 'limits'] }); go(settingsHref('users', person.id)) }}>Reload</Button>
              : <Button small onClick={() => { setRefusal(null); save.mutate() }}>Try again</Button>}>
            {refusal.text}
          </Message>
        )}
      </div>
    </FlowFrame>
  )
}

/** "What you chose", part by part, with what each leaves out. */
function Chosen({ name, draft, check }: { name: string; draft: LimitsDraft; check: LimitsCheck }) {
  // Every folder in a draft is decided: ticked or not.
  const folders = foldersLine(check.folders.map((f) => ({ ...f, undecided: false })), draft.allFolders)
  const off = check.folders.filter((f) => !f.allowed)
  const quality = qualityLine(draft.maxQuality, draft.convertAbove, check.qualityOnly)
  const rating = ratingLine(draft)
  const unrated = draft.hideUnrated ? check.unrated : { movies: 0, shows: 0, episodes: 0 }
  const above = { movies: Math.max(0, check.afterQuality.movies - check.afterRating.movies - unrated.movies), shows: Math.max(0, check.afterQuality.shows - check.afterRating.shows - unrated.shows) }
  const rows: [string, ReactNode][] = [
    ['Folders', <><b className="font-semibold text-neutral-100">{folders.lead}</b> {folders.rest} {off.length > 0 && !draft.allFolders && <>Not {off.slice(0, 2).map((f, i) => <span key={f.id}>{i > 0 && ' or '}<Path>{f.path}</Path> ({f.libraryType === 'tv' ? countOf(f.shows, 'show') : f.movies ? countOf(f.movies, 'movie') : countOf(f.files, 'file')})</span>)}{off.length > 2 && ` or ${off.length - 2} more`}.</>}</>],
    ['Quality', <><b className="font-semibold text-neutral-100">{quality.lead}</b> {quality.rest}</>],
    ['Rating', <><b className="font-semibold text-neutral-100">{rating.name}</b>{rating.upTo.length > 0 && (draft.band === 'custom' ? ` ${rating.upTo.join(', ')}.` : <> up to <RatingsAnd list={rating.upTo} />.</>)} {(above.movies > 0 || above.shows > 0) && `${moviesAndShows(above)} ${above.movies + above.shows === 1 ? 'is' : 'are'} above it.`}</>],
    ['No rating', <><b className="font-semibold text-neutral-100">{draft.hideUnrated ? 'Hidden.' : 'Shown.'}</b> {check.unrated.movies + check.unrated.shows > 0 ? `${moviesAndShows(check.unrated)}.` : 'Every title has a rating.'}</>],
    ['By name', <b className="font-semibold text-neutral-100">{titlesLine(draft.titles)}</b>],
    ['Live TV', <><b className="font-semibold text-neutral-100">{draft.liveTv ? 'Can watch.' : 'Can’t watch.'}</b> That switch is on {possessive(name)} page.</>],
  ]
  return (
    <dl className="mt-3 grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[8.5rem_minmax(0,1fr)] sm:gap-y-2.5">
      {rows.map(([k, v]) => <div key={k} className="contents"><dt className="text-neutral-400">{k}</dt><dd className="mb-2 text-neutral-300 sm:mb-0">{v}</dd></div>)}
    </dl>
  )
}

function SavedStep({ person, setup, common }: { person: Person; setup: NonNullable<ReturnType<typeof useSetup>>; common: { tab: 'users'; crumbs: Crumb[]; steps: typeof SETUP_STEPS; current: string; stepHref: (k: string) => string; wide: boolean } }) {
  const name = person.name
  const s = setup.saved
  if (!s) return null
  const draft = s.draft
  const c = s.check
  const folders = c ? foldersLine(c.folders.map((f) => ({ ...f, undecided: false })), draft.allFolders) : null
  const rating = ratingLine(draft)
  const what = [
    draft.allFolders ? 'every folder' : folders ? `${folders.lead.replace(/[.,]$/, '')} folders` : 'the folders chosen',
    draft.maxQuality && draft.maxQuality !== '4K' ? `at up to ${draft.maxQuality}` : 'at every quality',
    draft.band === 'none' ? 'at every rating' : draft.band === 'custom' ? `rated ${rating.upTo.join(' and ')}` : `rated up to ${rating.upTo.join(' and ')}`,
  ]
  const stops = c?.stops
  const changed = [
    `${name} watches from ${what[0]}, ${what[1]}, ${what[2]}.`,
    draft.titles.length > 0 && `${titlesLine(draft.titles).replace(/\.$/, '')} by name.`,
    stops?.plays ? `${stops.plays === 1 ? 'A play' : `${stops.plays} plays`} of ${possessive(name)} stopped.` : '',
    stops?.continueWatching ? `${countOf(stops.continueWatching, 'title')} left ${possessive(name)} Continue watching.` : '',
  ].filter(Boolean) as string[]
  const next = [
    'New titles follow these limits as they arrive. There is nothing to redo.',
    stops?.downloads ? `${countOf(stops.downloads, 'download')} leave ${possessive(name)} devices the next time the app is opened.` : '',
    !draft.allFolders && `A folder you add to the server later starts unchecked for ${name}, and ${possessive(name)} page will say so.`,
    c && (c.unrated.movies || c.unrated.shows) ? `${moviesAndShows(c.unrated)} with no rating ${draft.hideUnrated ? 'are hidden' : 'are shown'}.` : '',
  ].filter(Boolean) as string[]
  return (
    <FlowFrame {...common} finished="ok" title={`${possessive(name)} limits are saved`}
      lede={`${name} can watch ${count(s.visible.movies)} of ${countOf(s.library.movies, 'movie')} and ${count(s.visible.shows)} of ${countOf(s.library.shows, 'show')}.`}
      extra={<HrefLink href={seeAsHref(person.id)} onClick={() => closeSetup()} className="inline-flex min-h-[44px] flex-1 items-center justify-center rounded-md border border-line-2 px-3.5 text-sm hover:bg-surface-2 sm:flex-none">See as {name}</HrefLink>}
      next={{ label: `Back to ${name}`, onClick: () => { closeSetup() }, href: settingsHref('users', person.id) }}>
      <Outcome changed={changed} next={next} />
    </FlowFrame>
  )
}

/**
 * One part on one screen, afterwards: the setup's step without the stepper,
 * with Cancel and a Save named for the part. With no review step, the screen
 * says what saving changes against how things are now, and saving ends on a
 * banner on the person's page. Titles by name saves each choice at once.
 */
export function WatchPartFlow({ id, part }: { id: number; part?: string }) {
  const go = useGo()
  const w = useWatchPerson(id)
  const name = w.person?.name ?? '…'
  const which: Part = isPart(part) ? part : 'folders'
  const crumbs = personCrumbs(id, name, which === 'titles' ? 'Titles by name' : which.charAt(0).toUpperCase() + which.slice(1))
  const ready = !!w.person && !w.person.isAdmin && !!w.state.data
  // A person without limits sets them up first; an unknown part opens Folders.
  const setUp = ready && !w.state.data?.limits && which !== 'titles'
  useEffect(() => {
    if (!isPart(part)) go(settingsHref('users', id, 'watch', 'folders'), { replace: true })
    else if (setUp) go(settingsHref('users', id, 'watch', 'setup', 'folders'), { replace: true })
  }, [go, id, part, setUp])
  if (!ready || !w.person || !w.state.data || setUp) return <Waiting id={id} crumbs={crumbs} w={w} />
  if (which === 'titles') return <TitlesPart person={w.person} state={w.state.data} crumbs={crumbs} />
  return <PartScreen key={`${id}-${which}`} person={w.person} state={w.state.data} part={which} crumbs={crumbs} />
}

function PartScreen({ person, state, part, crumbs }: { person: Person; state: LimitsState; part: Exclude<Part, 'titles'>; crumbs: Crumb[] }) {
  const qc = useQueryClient()
  const go = useGo()
  const name = person.name
  const saved = draftFrom(state.limits)
  const [draft, setDraft] = useState<LimitsDraft>(saved)
  const set = (change: Partial<LimitsDraft>) => setDraft((d) => ({ ...d, ...change }))
  const check = useCheck(person.id, draft, true)
  const below = part === 'rating' ? draftBelow(draft) : null
  const checkBelow = useQuery({ ...limitsCheckQuery(person.id, draftBody(below ?? draft)), enabled: !!below, placeholderData: keepPreviousData })
  const changed = !sameLimits(saved, draft)
  // Folders new since they were chosen are decided by saving this screen, changed or not.
  const deciding = part === 'folders' && saved.undecidedFolderIds.length > 0
  const body = part === 'folders' ? decideFolders(draft) : draft
  const [refusal, setRefusal] = useState<LimitsRefusal | null>(null)
  const c = check.data
  // What saving changes waits for this draft's own count, not the last one's.
  const settled = !!c && !check.isPlaceholderData
  const save = useMutation({
    mutationFn: () => withConfirm(() => saveUserLimits(person.id, draftBody(body)), 'save what this person can watch'),
    onSuccess: (after) => {
      notePerson({ id: person.id, tone: 'ok', title: `${possessive(name)} ${PART_NAMES[part]} ${part === 'folders' ? 'are' : 'is'} saved`, text: savedWords(name, part, draft, state.visible, after.visible) })
      invalidateLimits(qc, person.id)
      go(settingsHref('users', person.id), { replace: true })
    },
    onError: (error) => {
      if (visibleConfirmationError(error)) setRefusal(limitsRefusal(error, name, 'save', 'as before'))
    },
  })
  const blocking = (c?.problems ?? []).find((p) => p.code === 'noFolders')
  const tally = part === 'folders' ? 'With these folders' : part === 'quality' ? `At ${draft.maxQuality || 'every quality'}` : `On ${draft.band === 'custom' ? 'the ratings you chose' : BANDS.find((b) => b.id === draft.band)?.name}`
  const titles: Record<typeof part, string> = { folders: `${possessive(name)} folders`, quality: `${possessive(name)} quality`, rating: `${possessive(name)} rating` }
  const ledes: Record<typeof part, string> = {
    folders: `Check the folders ${name} can watch from, and see what it changes before you save.`,
    quality: `${name} is on ${qualityLine(saved.maxQuality, saved.convertAbove, undefined).lead.replace(/\.$/, '').toLowerCase().replace(/^up/, 'up')}. Pick another and see what it changes before you save.`,
    rating: `${name} is on ${saved.band === 'custom' ? 'ratings you chose' : BANDS.find((b) => b.id === saved.band)?.name}. Pick another band and see what it changes before you save. Folders, quality and titles by name each have a screen like this one.`,
  }
  return (
    <FlowFrame tab="users" wide crumbs={crumbs} title={titles[part]} lede={ledes[part]}
      help={part === 'folders' ? <FoldersHelp name={name} /> : part === 'quality' ? <QualityHelp /> : <RatingPartHelp />}
      back={{ label: 'Cancel', href: settingsHref('users', person.id) }}
      next={{ label: `Save ${possessive(name)} ${PART_NAMES[part]}`, guarded: true, busy: save.isPending, busyLabel: 'Saving…', disabled: (!changed && !deciding) || !c || !!blocking, reason: blocking ? 'Check at least one folder.' : undefined, onClick: () => { setRefusal(null); save.mutate() } }}>
      <LeaveCheck when={changed && !save.isPending && !save.isSuccess} what={`Your changes to ${possessive(name)} ${PART_NAMES[part]} aren’t saved. Nothing changes for ${name}.`} />
      {part === 'folders' && <FoldersBody name={name} draft={draft} set={set} state={state} check={c} />}
      {part === 'quality' && <QualityBody name={name} draft={draft} set={set} check={c} saved={saved.maxQuality} />}
      {part === 'rating' && <RatingBody name={name} draft={draft} set={set} check={c} below={below ? checkBelow.data : undefined} saved={saved.band} onWrongSide={<>Allow or hide it by name under <HrefLink href={settingsHref('users', person.id, 'watch', 'titles')} className="text-neutral-200 underline">Titles by name</HrefLink>.</>} />}
      {(changed || deciding) && settled && c && (
        <Card padded className="mt-5">
          <h3 className="font-semibold">What saving changes</h3>
          <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
            {changeLines(name, part, saved, draft, state, c).map((l, i) => <li key={i}>{l}</li>)}
            {deciding && <li>{newFoldersLine(name, state.folders.filter((f) => f.undecided), draft.folderIds)}</li>}
          </ul>
        </Card>
      )}
      <Tally live label={tally} counts={c?.visible} library={c?.library ?? state.library} note={settled && c && changed ? movedNote(state.visible, c.visible) : `What ${name} can watch now.`} />
      <CheckFailed check={check} title="Couldn’t count what this changes" kept={`Your choice is kept. Nothing changes for ${name} until you save.`} />
      {refusal && (
        <Message tone="err" title={refusal.title} className="mt-4" focus
          actions={refusal.reload
            ? <Button small onClick={() => {
                // Theirs, on this screen: the choices start again from what they saved.
                void qc.fetchQuery({ ...userLimitsQuery(person.id), staleTime: 0 }).then((fresh) => {
                  setRefusal(null)
                  setDraft(draftFrom(fresh.limits))
                })
              }}>Reload</Button>
            : <Button small onClick={() => { setRefusal(null); save.mutate() }}>Try again</Button>}>
          {refusal.text}
        </Message>
      )}
    </FlowFrame>
  )
}

/** What saving the Folders screen does to the folders still to decide. */
function newFoldersLine(name: string, fresh: readonly { id: number; path: string }[], ticked: readonly number[]) {
  const on = fresh.filter((f) => ticked.includes(f.id)).length
  const off = fresh.length - on
  return [on && `${on === 1 ? 'The new folder is' : `${on} new folders are`} ${possessive(name)} from now on.`, off && `${off === 1 ? 'The new folder stays' : `${off} new folders stay`} unchecked, and ${possessive(name)} page stops asking.`].filter(Boolean).join(' ')
}

/** "Up from 414 movies and 121 shows." */
function movedNote(before: LimitCounts, after: LimitCounts) {
  if (after.movies === before.movies && after.shows === before.shows) return `The same as now: ${moviesAndShows(before)}.`
  const up = after.movies + after.shows >= before.movies + before.shows
  return `${up ? 'Up' : 'Down'} from ${moviesAndShows(before)}.`
}

/** What saving one part changes against how things are now. */
function changeLines(name: string, part: Part, saved: LimitsDraft, draft: LimitsDraft, state: LimitsState, c: LimitsCheck): ReactNode[] {
  const out: ReactNode[] = []
  const more = { movies: c.visible.movies - state.visible.movies, shows: c.visible.shows - state.visible.shows }
  const gain = { movies: Math.max(0, more.movies), shows: Math.max(0, more.shows) }
  const loss = { movies: Math.max(0, -more.movies), shows: Math.max(0, -more.shows) }
  if (gain.movies || gain.shows) out.push(<><b className="font-semibold text-neutral-100">{sentenceStart(moreMoviesAndShows(gain))} appear for {name}.</b></>)
  if (loss.movies || loss.shows) out.push(<><b className="font-semibold text-neutral-100">{moviesAndShows(loss)} {loss.movies + loss.shows === 1 ? 'goes' : 'go'} from {possessive(name)} Home, search and rows.</b></>)
  if (!gain.movies && !gain.shows && !loss.movies && !loss.shows) out.push(`What ${name} can watch stays the same: ${moviesAndShows(c.visible)}.`)
  if (part === 'rating') {
    const within = c.titles.filter((t) => t.allow && t.rating && !draft.titles.some(() => false) && ratingWithin(draft, t))
    if (within.length) out.push(<><b className="font-semibold text-neutral-100">{within.slice(0, 2).map((t) => t.title).join(' and ')}{within.length > 2 ? ` and ${within.length - 2} more` : ''} {within.length === 1 ? 'is' : 'are'} within the rating now.</b> {within.length === 1 ? 'It stays' : 'They stay'} on {possessive(name)} always allowed list until you take {within.length === 1 ? 'it' : 'them'} off.</>)
    const hidden = draft.titles.filter((t) => !t.allow).length
    if (hidden) out.push(`The ${hidden === 1 ? 'title' : `${hidden} titles`} hidden by name stay${hidden === 1 ? 's' : ''} hidden.`)
    if (saved.hideUnrated !== draft.hideUnrated) out.push(draft.hideUnrated ? `Titles with no rating are hidden from ${name} now.` : `Titles with no rating are shown to ${name} now.`)
  }
  if (part === 'quality' && draft.maxQuality && !draft.convertAbove && (c.qualityOnly.movies || c.qualityOnly.episodes)) out.push(`${filmsAndEpisodes(c.qualityOnly)} that ${c.qualityOnly.movies + c.qualityOnly.episodes === 1 ? 'is' : 'are'} only in ${aboveQuality(draft.maxQuality)} ${c.qualityOnly.movies + c.qualityOnly.episodes === 1 ? 'is' : 'are'} hidden.`)
  return [...out, ...stopsLines(name, c.stops)]
}

/** "15 more movies" at the start of a sentence: a number needs no capital. */
function sentenceStart(text: string) {
  return text.charAt(0).toUpperCase() + text.slice(1)
}

function ratingWithin(d: LimitsDraft, t: { type: 'movie' | 'show'; rating?: string }) {
  return titleNow('', { type: t.type, tmdbId: -1, rating: t.rating }, { ...d, titles: [] }).shown
}

/** The banner on the person's page after one part is saved. */
function savedWords(name: string, part: Part, d: LimitsDraft, before: LimitCounts, after: LimitCounts) {
  const lead = part === 'rating'
    ? d.band === 'none' ? 'No rating limit now.' : d.band === 'custom' ? `${ratingLine(d).upTo.join(', ')} now.` : `Up to ${ratingLine(d).upTo.join(' and ')} now.`
    : part === 'quality' ? d.maxQuality ? `Up to ${d.maxQuality} now.` : 'Every quality now.'
    : d.allFolders ? 'Every folder now.' : 'The folders you checked now.'
  const diff = { movies: after.movies - before.movies, shows: after.shows - before.shows }
  const gain = { movies: Math.max(0, diff.movies), shows: Math.max(0, diff.shows) }
  const loss = { movies: Math.max(0, -diff.movies), shows: Math.max(0, -diff.shows) }
  if (gain.movies || gain.shows) return `${lead} ${sentenceStart(moreMoviesAndShows(gain))} are on ${possessive(name)} Home, in search and in rows.`
  if (loss.movies || loss.shows) return `${lead} ${moviesAndShows(loss)} left ${possessive(name)} Home, search and rows.`
  return lead
}

/** Titles by name afterwards: each Always allow, Always hide or Stop saves at once in its row. */
function TitlesPart({ person, state, crumbs }: { person: Person; state: LimitsState; crumbs: Crumb[] }) {
  const qc = useQueryClient()
  const name = person.name
  const saved = draftFrom(state.limits)
  const check = useCheck(person.id, saved)
  const note = useInstantSave()
  const [refusal, setRefusal] = useState<LimitsRefusal | null>(null)
  const onRule = (t: { type: 'movie' | 'show'; tmdbId: number; title?: string }, rule: TitleRule) => {
    setRefusal(null)
    void note.run(async () => {
      try {
        await withConfirm(() => setUserLimitTitle(person.id, t, rule === 'follow' ? 'clear' : rule), 'change what this person can watch')
      } catch (error) {
        if (visibleConfirmationError(error)) {
          const refused = limitsRefusal(error, name, 'title', 'as before')
          setRefusal(refused)
          if (refused.reload) invalidateLimits(qc, person.id)
        }
        throw error
      }
      invalidateLimits(qc, person.id)
    }, `${t.title ?? 'The title'} ${rule === 'allow' ? `is always allowed for ${name} now` : rule === 'hide' ? `is always hidden from ${name} now` : `follows ${possessive(name)} limits again`}.`)
  }
  return (
    <FlowFrame tab="users" wide crumbs={crumbs} title={`${possessive(name)} titles by name`}
      lede={`A title you name here wins over the rating, in either direction. Each choice saves as you make it.`}
      help={<TitlesHelp name={name} />}
      next={{ label: `Back to ${name}`, href: settingsHref('users', person.id) }}>
      <div aria-live="polite" className="mb-3 min-h-[1.25rem]">{note.state.status !== 'failed' && <SaveNote state={note.state} />}</div>
      {refusal && <Message tone="err" title={refusal.title} className="mb-4" focus>{refusal.text}</Message>}
      <TitlesBody name={name} draft={saved} check={check.data} onRule={onRule} busy={note.state.status === 'saving'} toQuality={settingsHref('users', person.id, 'watch', 'quality')} />
      <Tally live label={`${name} can watch`} counts={state.visible} library={state.library} note={titlesTallyNote(saved)} />
    </FlowFrame>
  )
}

// The bodies the setup's steps and the single screens share.

/** Every folder, or only the ones ticked, listed under Movies and TV Shows with what each holds. */
function FoldersBody({ name, draft, set, state, check }: { name: string; draft: LimitsDraft; set: (c: Partial<LimitsDraft>) => void; state: LimitsState; check?: LimitsCheck }) {
  const folders = check?.folders ?? state.folders
  // New is a folder added since the saved folders were chosen: the dry run of a draft can't tell.
  const isNew = (id: number) => !!state.limits && !state.limits.allFolders && !!state.folders.find((f) => f.id === id)?.undecided
  const groups = [
    { label: 'Movies', items: folders.filter((f) => f.libraryType !== 'tv') },
    { label: 'TV Shows', items: folders.filter((f) => f.libraryType === 'tv') },
  ].filter((g) => g.items.length)
  const ticked = (id: number) => draft.folderIds.includes(id)
  const none = !draft.allFolders && draft.folderIds.length === 0
  return (
    <>
      <fieldset className="max-w-3xl">
        <legend className="sr-only">Folders</legend>
        <Choice name="folders-mode" value="all" checked={draft.allFolders} onChange={(on) => on && set({ allFolders: true })} title="Every folder">
          And any folder you add to the server later.
        </Choice>
        <Choice name="folders-mode" value="ticked" checked={!draft.allFolders}
          onChange={(on) => on && set({ allFolders: false, folderIds: draft.folderIds.length ? draft.folderIds : folders.filter((f) => f.allowed || draft.allFolders).map((f) => f.id) })}
          title="Only the folders I check">
          A folder you add later starts unchecked, and {possessive(name)} page tells you so.
        </Choice>
      </fieldset>
      {!draft.allFolders && groups.map((g) => (
        <fieldset key={g.label} className="mt-6 max-w-3xl">
          <legend className="mb-2"><SectionLabel>{g.label}</SectionLabel></legend>
          {g.items.map((f) => (
            <Choice key={f.id} name={`folder-${f.id}`} type="checkbox" checked={ticked(f.id)}
              onChange={(on) => set({ folderIds: on ? [...draft.folderIds, f.id] : draft.folderIds.filter((x) => x !== f.id) })}
              title={<Path>{f.path}</Path>}
              aside={f.libraryType === 'tv' ? (f.shows ? countOf(f.shows, 'show') : countOf(f.files, 'file')) : f.movies ? countOf(f.movies, 'movie') : countOf(f.files, 'file')}>
              {isNew(f.id) ? `New since ${possessive(name)} folders were chosen. ${ticked(f.id) ? `${name} can watch from it once you save.` : 'Saving leaves it unchecked unless you check it.'}` : !ticked(f.id) ? `Hidden from ${name}.` : undefined}
            </Choice>
          ))}
        </fieldset>
      ))}
      {!draft.allFolders && folders.length === 0 && <Message className="mt-4">There are no folders on this server yet.</Message>}
      {none && <Message tone="warn" className="mt-4" title="Check at least one folder">With none checked, {name} would have nothing to watch. Continue is off until one is checked.</Message>}
    </>
  )
}

function QualityBody({ name, draft, set, check, saved }: { name: string; draft: LimitsDraft; set: (c: Partial<LimitsDraft>) => void; check?: LimitsCheck; saved?: string }) {
  const q = draft.maxQuality === '4K' ? '' : draft.maxQuality
  const only = check?.qualityOnly
  const above = aboveQuality(q)
  return (
    <>
      <fieldset className="max-w-3xl">
        <legend className="sr-only">Highest quality</legend>
        {QUALITY_CHOICES.map((c) => (
          <Choice key={c.id || 'any'} name="quality" value={c.id || 'any'} checked={q === c.id} onChange={(on) => on && set({ maxQuality: c.id })}
            title={<>{c.name}{saved !== undefined && (saved === '4K' ? '' : saved) === c.id && <span className="ml-2 align-[2px]"><Pill>Now</Pill></span>}</>}
            aside={<ChoiceCounts counts={check?.qualities.find((x) => x.quality === c.check)?.counts} />}>
            {c.detail}
          </Choice>
        ))}
      </fieldset>
      {q && (
        <>
          <fieldset className="mt-6 max-w-3xl">
            <legend className="mb-2"><SectionLabel>Titles that are only in {above}</SectionLabel></legend>
            <Choice name="above" value="hide" checked={!draft.convertAbove} onChange={(on) => on && set({ convertAbove: false })} title={`Hide them from ${name}`}>
              {only && (only.movies || only.episodes) ? `${filmsAndEpisodes(only)} ${only.movies + only.episodes === 1 ? 'has' : 'have'} no file at ${q} or under.` : `Nothing is only in ${above} now.`}
            </Choice>
            <Choice name="above" value="convert" checked={draft.convertAbove} onChange={(on) => on && set({ convertAbove: true })} title={`Play them converted down to ${q}`}>
              {name} sees them, and the server converts each one as it plays. Converting 4K is the heaviest work the server does.
            </Choice>
          </fieldset>
          <Card padded className="mt-5 max-w-3xl">
            <h3 className="font-semibold">What {q} does for {name}</h3>
            <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
              <li><b className="font-semibold text-neutral-100">A film with a {above} file and a {q} one</b> plays its {q} one for {name}, and the {above} one isn’t listed.</li>
              {only && (only.movies || only.episodes) ? (
                <li><b className="font-semibold text-neutral-100">{filmsAndEpisodes(only)} {only.movies + only.episodes === 1 ? 'is' : 'are'} only in {above}.</b> {draft.convertAbove ? `They play converted down to ${q}, as chosen above.` : 'Hidden, as chosen above.'}</li>
              ) : null}
              <li><b className="font-semibold text-neutral-100">HDR isn’t part of this.</b> A {q} file in HDR is within the limit.</li>
            </ul>
          </Card>
        </>
      )}
    </>
  )
}

function RatingBody({ name, draft, set, check, below, saved, onWrongSide }: { name: string; draft: LimitsDraft; set: (c: Partial<LimitsDraft>) => void; check?: LimitsCheck; below?: LimitsCheck; saved?: string; onWrongSide: ReactNode }) {
  const [showUnrated, setShowUnrated] = useState(false)
  const line = check ? atTheLine(check.hiddenByRating, draftBelow(draft) ? below?.hiddenByRating : undefined) : null
  const unrated = check?.unrated
  const unratedCount = unrated ? unrated.movies + unrated.shows : 0
  return (
    <>
      <fieldset className="max-w-3xl">
        <legend className="sr-only">Highest rating</legend>
        {BANDS.map((b, i) => (
          <Choice key={b.id} name="band" value={b.id} checked={draft.band === b.id} onChange={(on) => on && set({ band: b.id })}
            title={<>{b.name}{saved === b.id && <span className="ml-2 align-[2px]"><Pill>Now</Pill></span>}</>}
            aside={<ChoiceCounts counts={check?.bands.find((x) => x.band === b.id)?.counts} />}>
            {i > 0 && 'Adds '}<Ratings list={b.adds} /> · {b.age}
          </Choice>
        ))}
        <Choice name="band" value="custom" checked={draft.band === 'custom'}
          onChange={(on) => on && set({ band: 'custom', highestMovieRating: draft.highestMovieRating || 'PG', highestShowRating: draft.highestShowRating || 'TV-PG' })}
          title={<>Choose ratings myself{saved === 'custom' && <span className="ml-2 align-[2px]"><Pill>Now</Pill></span>}</>}>
          A highest rating for movies and another for shows.
        </Choice>
        {draft.band === 'custom' && (
          <div className="mt-2.5 flex flex-wrap gap-x-6 gap-y-2.5 pl-1 sm:pl-[46px]">
            <label className="flex items-center gap-2 text-sm whitespace-nowrap">Movies up to
              <select value={draft.highestMovieRating} onChange={(e) => set({ highestMovieRating: e.target.value })} className={`${fieldInput} w-auto min-w-[7rem]`}>
                {MOVIE_RATINGS.map((r) => <option key={r} value={r}>{r}</option>)}
                <option value="">Any rating</option>
              </select>
            </label>
            <label className="flex items-center gap-2 text-sm whitespace-nowrap">Shows up to
              <select value={draft.highestShowRating} onChange={(e) => set({ highestShowRating: e.target.value })} className={`${fieldInput} w-auto min-w-[7rem]`}>
                {SHOW_RATINGS.map((r) => <option key={r} value={r}>{r}</option>)}
                <option value="">Any rating</option>
              </select>
            </label>
          </div>
        )}
      </fieldset>

      <div className="mt-7 max-w-3xl">
        <SectionLabel>At the line, from your library</SectionLabel>
        <div className="mt-2 grid gap-3.5 md:grid-cols-2">
          <Card>
            <div className="px-4 py-3"><Kept tone="keep" word="Stays">the highest {name} can watch</Kept></div>
            {!line ? <LoadingRows rows={1} /> : line.stays.length ? line.stays.map((t) => (
              <TitleLine key={`${t.type}-${t.id}`} title={t.title} poster={t.posterPath} line={<>{t.type === 'movie' ? 'Movie' : 'Show'} · {t.rating && <Rating r={t.rating} />}</>} />
            )) : (
              <p className="px-4 py-3 text-sm text-neutral-400">{draft.band === 'littleKids' ? <>Everything {name} can watch with a rating is rated <RatingsAnd list={BANDS[0].adds} />.</> : draft.band === 'none' ? 'Every rating stays.' : 'No title in these folders is rated at the line.'}</p>
            )}
          </Card>
          <Card>
            <div className="px-4 py-3"><Kept tone="gone" word="Goes">the first {name} can’t</Kept></div>
            {!line ? <LoadingRows rows={1} /> : line.goes.length ? line.goes.map((t) => (
              <TitleLine key={`${t.type}-${t.id}`} title={t.title} poster={t.posterPath} line={<>{t.type === 'movie' ? 'Movie' : 'Show'} · {t.rating && <Rating r={t.rating} />}</>} />
            )) : <p className="px-4 py-3 text-sm text-neutral-400">Nothing is hidden by rating.</p>}
          </Card>
        </div>
        <p className="mt-2.5 text-[13.5px] text-neutral-400">One of these on the wrong side? {onWrongSide}</p>
      </div>

      <div className="mt-7 max-w-3xl">
        <SectionLabel>Titles with no rating</SectionLabel>
        <Card className="mt-2">
          <ItemRow
            title={`Hide them from ${name}`}
            detail={<>
              <span className="block">
                {unratedCount ? `${moviesAndShows(unrated!)} in ${possessive(name)} folders ${unratedCount === 1 ? 'has' : 'have'} no rating: files that weren’t matched, recordings, and titles TMDB has no US rating for.` : `Every title in ${possessive(name)} folders has a rating.`}
                {unratedCount > 0 && !draft.hideUnrated && (check?.unratedShown.length ?? 0) > 0 && (
                  <> <button type="button" aria-expanded={showUnrated} onClick={() => setShowUnrated(!showUnrated)} className="min-h-[32px] font-medium text-neutral-200 underline underline-offset-2">{showUnrated ? 'Hide the list' : `See the ${count(unratedCount)}`}</button></>
                )}
              </span>
              <b className="mt-1 block font-semibold text-neutral-100">{draft.hideUnrated ? `Hidden from ${name}.` : `Shown to ${name}.`}</b>
            </>}
            control={<Switch checked={draft.hideUnrated} onChange={(on) => set({ hideUnrated: on })} label={`Hide titles with no rating from ${name}`} />}
          />
          {showUnrated && !draft.hideUnrated && check && (
            <div className="max-h-80 overflow-y-auto border-t border-line">
              {check.unratedShown.map((t) => <TitleLine key={`${t.type}-${t.id}`} title={t.title} poster={t.posterPath} line={`${t.type === 'movie' ? 'Movie' : 'Show'}${t.year ? ` · ${t.year}` : ''} · no rating`} />)}
              {unratedCount > check.unratedShown.length && <p className="px-4 py-3 text-[13px] text-neutral-400">The first {check.unratedShown.length} by name, of {count(unratedCount)}.</p>}
            </div>
          )}
        </Card>
        {check && <p className="sr-only" aria-live="polite">{unratedLine(check.unrated, draft.hideUnrated)}</p>}
      </div>
    </>
  )
}

function ratingTallyNote(c: LimitsCheck | undefined, hide: boolean) {
  if (!c) return undefined
  const n = c.unrated.movies + c.unrated.shows
  if (!n) return 'Before any titles by name.'
  return hide ? `The ${count(n)} with no rating are hidden. Before any titles by name.` : `Including the ${count(n)} with no rating. Before any titles by name.`
}

function titlesTallyNote(d: LimitsDraft) {
  const allowed = d.titles.filter((t) => t.allow).length
  const hidden = d.titles.length - allowed
  if (!d.titles.length) return 'No titles by name yet: the rating decides.'
  return [allowed && `${allowed} allowed by name`, hidden && `${hidden} hidden by name`].filter(Boolean).join(', ') + '.'
}

/**
 * Search the library, and each result says what applies to it now with
 * Always allow or Always hide; the two lists sit below with Stop allowing and
 * Stop hiding.
 */
function TitlesBody({ name, draft, check, onRule, busy, toQuality }: {
  name: string
  draft: LimitsDraft
  check?: LimitsCheck
  onRule: (t: { type: 'movie' | 'show'; tmdbId: number; title?: string }, rule: TitleRule) => void
  busy?: boolean
  toQuality: string
}) {
  const [typed, setTyped] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const t = window.setTimeout(() => setQ(typed.trim()), 250)
    return () => window.clearTimeout(t)
  }, [typed])
  const search = useQuery({ ...searchQuery(q), enabled: q.length >= 2, placeholderData: keepPreviousData })
  const results = [
    ...(search.data?.movies ?? []).filter((m) => m.tmdbId).map((m) => ({ type: 'movie' as const, id: m.id, tmdbId: m.tmdbId, title: m.title, year: m.year, rating: m.contentRating || undefined, poster: m.posterPath })),
    ...(search.data?.shows ?? []).filter((s) => s.tmdbId).map((s) => ({ type: 'show' as const, id: s.id, tmdbId: s.tmdbId, title: s.title, year: s.firstAirDate ? Number(s.firstAirDate.slice(0, 4)) : undefined, rating: s.contentRating || undefined, poster: s.posterPath })),
  ].slice(0, 8)
  const named = (allow: boolean) => draft.titles.filter((t) => t.allow === allow).map((t) => {
    const known = check?.titles.find((x) => x.type === t.type && x.tmdbId === t.tmdbId) ?? results.find((r) => r.type === t.type && r.tmdbId === t.tmdbId)
    const k = known as { title?: string; rating?: string; posterPath?: string; poster?: string; noFiles?: boolean; id?: number } | undefined
    return { ...t, title: k?.title, rating: k?.rating, poster: k?.posterPath ?? k?.poster, noFiles: !!k?.noFiles, gone: !!check && !k?.id && !results.some((r) => r.type === t.type && r.tmdbId === t.tmdbId) }
  })
  const allowed = named(true)
  const hidden = named(false)
  const stuck = allowed.filter((t) => t.noFiles)
  const kind = (t: string) => (t === 'movie' ? 'Movie' : 'Show')
  return (
    <>
      <Field label="Find a title in your library">
        {(props) => <input {...props} type="search" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} placeholder="Type two letters or more" className={`${fieldInput} max-w-md`} />}
      </Field>
      {q.length >= 2 && (
        search.isError ? (
          <Message tone="err" className="mt-3 max-w-3xl" title="Couldn’t search your library" actions={<Button small onClick={() => void search.refetch()}>Try again</Button>}>
            The server didn’t answer. The titles you’ve already chosen are kept, and nothing is saved until you choose.
          </Message>
        ) : (
          <Card className="mt-3 max-w-3xl">
            <div aria-label="Search results" aria-busy={search.isFetching || undefined}>
              {search.isPending ? <LoadingRows rows={2} /> : results.length === 0 ? (
                <p className="px-4 py-3 text-sm text-neutral-400">No movie or show matches “{q}”.</p>
              ) : results.map((r) => {
                const now = titleNow(name, r, draft)
                const rule = now.rule
                return (
                  <TitleLine key={`${r.type}-${r.id}`} title={r.title} poster={r.poster}
                    line={<>{kind(r.type)}{r.year ? ` · ${r.year}` : ''} · {r.rating ? <Rating r={r.rating} /> : 'no rating'} · {now.words}</>}
                    action={rule === 'allow' ? <Button small disabled={busy} onClick={() => onRule(r, 'follow')}>Stop allowing</Button>
                      : rule === 'hide' ? <Button small disabled={busy} onClick={() => onRule(r, 'follow')}>Stop hiding</Button>
                      : now.shown ? <Button small disabled={busy} onClick={() => onRule(r, 'hide')} aria-label={`Always hide ${r.title} from ${name}`}>Always hide</Button>
                      : <Button small disabled={busy} onClick={() => onRule(r, 'allow')} aria-label={`Always allow ${r.title} for ${name}`}>Always allow</Button>} />
                )
              })}
            </div>
          </Card>
        )
      )}
      <div className="mt-6 grid max-w-3xl gap-3.5">
        <Card>
          <div className="px-4 py-3"><Kept tone="keep" word="Always allowed">{allowed.length}</Kept></div>
          {allowed.length ? allowed.map((t) => (
            <TitleLine key={`${t.type}-${t.tmdbId}`} title={t.title ?? 'A title no longer in the library'} poster={t.poster}
              line={<>{kind(t.type)}{t.rating && <> · <Rating r={t.rating} /></>}{t.noFiles && ` · no file within ${possessive(name)} folders and quality`}</>}
              action={<Button small disabled={busy} onClick={() => onRule(t, 'follow')} aria-label={`Stop allowing ${t.title ?? 'this title'}`}>Stop allowing</Button>} />
          )) : <p className="px-4 pb-3 text-sm text-neutral-400">None yet.</p>}
        </Card>
        <Card>
          <div className="px-4 py-3"><Kept tone="gone" word="Always hidden">{hidden.length}</Kept></div>
          {hidden.length ? hidden.map((t) => (
            <TitleLine key={`${t.type}-${t.tmdbId}`} title={t.title ?? 'A title no longer in the library'} poster={t.poster}
              line={<>{kind(t.type)}{t.rating ? <> · <Rating r={t.rating} /></> : ' · no rating'}{t.type === 'show' && ' · every season'}</>}
              action={<Button small disabled={busy} onClick={() => onRule(t, 'follow')} aria-label={`Stop hiding ${t.title ?? 'this title'}`}>Stop hiding</Button>} />
          )) : <p className="px-4 pb-3 text-sm text-neutral-400">None yet.</p>}
        </Card>
      </div>
      {stuck.map((t) => (
        <Message key={`${t.type}-${t.tmdbId}`} tone="warn" className="mt-4 max-w-3xl" title={`${t.title ?? 'A title'} has no file within ${possessive(name)} folders and quality`}
          actions={<HrefLink href={toQuality} className="inline-flex min-h-[36px] items-center gap-1.5 rounded-md border border-line-2 px-3 text-sm"><Icon name="arrow-left" size={16} />Quality</HrefLink>}>
          Allowing it by name won’t show it: a name wins over the rating, not over folders or quality. Let titles only above {possessive(name)} quality play converted, check its folder, or leave it hidden.
        </Message>
      ))}
    </>
  )
}

/** The server didn't answer a count: the choice is kept, with Try again. */
function CheckFailed({ check, title, kept }: { check: ReturnType<typeof useCheck>; title: string; kept: string }) {
  if (!check.isError) return null
  return (
    <Message tone="err" className="mt-4" title={title} actions={<Button small onClick={() => void check.refetch()}>Try again</Button>}>
      {errorText(check.error, 'The server didn’t answer.')} {kept}
    </Message>
  )
}

function FoldersHelp({ name }: { name: string }) {
  return <>
    <h4>Why folders</h4>
    <p>Movies and TV Shows each list every folder together. A folder is the part of the server you can keep back: home videos, a drive of recordings, a shelf for the kids.</p>
    <h4>A film in two folders</h4>
    <p>It shows if either folder is checked, and {name} is offered only the versions in checked folders.</p>
    <h4>4K in a folder of its own</h4>
    <p>To keep 4K back, leave its folder ticked: quality decides that.</p>
    <h4>Recordings</h4>
    <p>A recording is saved to a folder like any other file, so it follows that folder.</p>
  </>
}

function QualityHelp() {
  return <>
    <h4>Why limit quality</h4>
    <p>A 4K file played away from home can take most of a home connection’s upload, and converting one is slow on a server without a graphics card.</p>
    <h4>The same words as the app</h4>
    <p>4K, 1080p, 720p and SD are what each title’s page already says about its files.</p>
    <h4>Downloads</h4>
    <p>A download to watch offline follows the same limit.</p>
  </>
}

function RatingHelp({ name }: { name: string }) {
  return <>
    <h4>Where ratings come from</h4>
    <p>The US rating TMDB gives each movie and show: G to NC-17 for movies, TV-Y to TV-MA for shows. Every episode follows its show.</p>
    <h4>A band is a blunt tool</h4>
    <p>A PG film that is too much, or a PG-13 one that is fine, is what the next step is for.</p>
    <h4>Later on</h4>
    <p>New titles follow the rating as they arrive. To move {name} up a band, change it on {possessive(name)} page.</p>
  </>
}

function RatingPartHelp() {
  return <>
    <h4>Going down a band</h4>
    <p>Lowering the rating can stop something being watched and remove downloads. This screen names them before you save.</p>
    <h4>Leaving without saving</h4>
    <p>Exit asks first when a different band is picked. Nothing changes until Save.</p>
  </>
}

function TitlesHelp({ name }: { name: string }) {
  return <>
    <h4>From a title’s own page</h4>
    <p>On any movie or show, More › Who can watch this lists everyone and the reason, and changes it for one person.</p>
    <h4>Shows</h4>
    <p>A show is allowed or hidden whole, with every season and episode.</p>
    <h4>What stays hidden</h4>
    <p>A title with no file in {possessive(name)} folders or within {possessive(name)} quality. Those two come first.</p>
  </>
}
