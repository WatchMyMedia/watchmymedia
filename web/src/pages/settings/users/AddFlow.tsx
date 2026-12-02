import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../../../api/client'
import { limitsCheckQuery, userLimitsQuery } from '../../../api/limits'
import { serverQuery } from '../../../api/queries'
import { visibleConfirmationError, withConfirm } from '../../../api/withConfirm'
import { FlowFrame } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Choice, Field, HrefLink, Message, SectionLabel, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { BANDS, OPEN_DRAFT, addWatchDraft, addWatchWords, canLimit, draftBody, draftFrom, moviesAndShows, summaryLine, type LimitsDraft } from '../../../lib/limits'
import { addRefusal, addSteps, nameList, nameProblem, passwordProblem, possessive, resolveAddStep, type AddWatch, type FieldError, type StepError } from '../../../lib/usersSettings'
import { usePeople } from './data'
import { clearAddDraft, noteDeleted, setAddDraft, useAddDraft } from './store'
import { ChoiceCounts, Ratings, RatingsAnd, Tally } from './WatchParts'
import { DoneTick, Icon } from '../../../components/Icon'

const crumbs = settingsCrumbs('users', { label: 'Add a person' })
const stepHref = (key: string) => settingsHref('users', 'add', key)

/** Whether this server keeps limits, so a member's step for what they can watch is there. */
function useLimits() {
  const server = useQuery(serverQuery)
  return { limits: canLimit(server.data?.apiLevel), known: !server.isPending }
}

/**
 * Add a person: Name and role → What they can watch (members, on a server
 * that keeps limits) → Password → Added. Name and role and what they can
 * watch are only collected; Password adds them, with their limits, so there
 * is never a moment when everything is open. A role can't be changed later,
 * so it is a choice with what it means, and Admin makes Password ask for the
 * password away from home. There are no invites, so Added says what to tell them.
 */
export function AddPersonFlow({ step: requested }: { step?: string }) {
  const go = useGo()
  const draft = useAddDraft()
  const { limits, known } = useLimits()
  const step = resolveAddStep(requested, draft, limits)
  useEffect(() => { noteDeleted(null) }, [])
  useEffect(() => {
    if (known && step.key !== requested) go(stepHref(step.key), { replace: true })
  }, [go, known, requested, step.key])
  if (!known) return null
  if (step.key === 'name') return <NameStep limits={limits} />
  if (step.key === 'watch') return <WatchStep />
  if (step.key === 'password') return <PasswordStep limits={limits} />
  return <AddedStep limits={limits} />
}

function NameStep({ limits }: { limits: boolean }) {
  const go = useGo()
  const draft = useAddDraft()
  const people = usePeople()
  const names = people.users.data?.items.map((u) => u.name) ?? []
  const [problem, setProblem] = useState<StepError | null>(null)
  const steps = addSteps(draft.admin, limits)
  const watchNext = steps[1].key === 'watch'
  const name = draft.name.trim() || 'them'
  return (
    <FlowFrame
      tab="users"
      crumbs={crumbs}
      steps={steps}
      current="name"
      stepHref={stepHref}
      title="Who are you adding?"
      next={{
        label: watchNext ? 'Continue to what they can watch' : 'Continue to password',
        onClick: () => {
          const p = nameProblem(draft.name, names)
          setProblem(p)
          if (!p) go(stepHref(watchNext ? 'watch' : 'password'))
        },
      }}
    >
      <Field label="Name" hint="What they type to sign in." error={problem ? <><b className="font-semibold">{problem.title}</b>. {problem.text}</> : draft.nameError}>
        {(props) => (
          <input
            {...props}
            value={draft.name}
            onChange={(e) => { setAddDraft({ name: e.target.value, nameError: undefined }); setProblem(null) }}
            maxLength={64}
            autoComplete="off"
            autoCapitalize="words"
            spellCheck={false}
            autoFocus
            className={`${fieldInput} max-w-md`}
          />
        )}
      </Field>
      <fieldset className="mt-6 max-w-2xl">
        <legend className="mb-2"><SectionLabel>Role · can’t be changed later</SectionLabel></legend>
        <Choice name="role" value="member" checked={!draft.admin} onChange={(on) => on && setAddDraft({ admin: false })} title="Member">
          Watches, keeps their own history and settings, and can request if you allow it.
        </Choice>
        <Choice name="role" value="admin" checked={draft.admin} onChange={(on) => on && setAddDraft({ admin: true })} title="Admin">
          Everything a member can do, plus all of Settings › Server, and everyone’s history, devices and addresses under Activity.
        </Choice>
      </fieldset>
      <p className="sr-only" aria-live="polite">{draft.admin ? `${name} will be an admin.` : `${name} will be a member.`}</p>
    </FlowFrame>
  )
}

/**
 * What can Riley watch? Everything (what it opens on), the three bands, or
 * the same as someone else, with the no-rating tick and the count. Folders,
 * quality and single titles are set afterwards, from their page.
 */
function WatchStep() {
  const go = useGo()
  const draft = useAddDraft()
  const people = usePeople()
  const name = draft.name.trim()
  const watch: AddWatch = draft.watch ?? { choice: 'everything', hideUnrated: false }
  const set = (change: Partial<AddWatch>) => setAddDraft({ watch: { ...watch, ...change } })
  const limited = (people.users.data?.items ?? []).filter((u) => u.limits && !u.isAdmin)
  const copied = useQuery({ ...userLimitsQuery(watch.copyFrom ?? 0), enabled: watch.choice === 'copy' && !!watch.copyFrom })
  const copiedDraft = copied.data ? draftFrom(copied.data.limits) : undefined
  const base = useQuery({ ...limitsCheckQuery(0, draftBody({ ...OPEN_DRAFT, hideUnrated: watch.hideUnrated })), placeholderData: keepPreviousData })
  const chosen = addWatchDraft(watch, copiedDraft) ?? OPEN_DRAFT
  const check = useQuery({ ...limitsCheckQuery(0, draftBody(chosen)), enabled: watch.choice !== 'copy' || !!copiedDraft, placeholderData: keepPreviousData })
  const unrated = base.data?.unrated
  const band = BANDS.find((b) => b.id === watch.choice)
  const needsPerson = watch.choice === 'copy' && !watch.copyFrom
  return (
    <FlowFrame
      tab="users"
      crumbs={crumbs}
      steps={addSteps(false, true)}
      wide
      current="watch"
      stepHref={stepHref}
      title={`What can ${name} watch?`}
      lede={`The choice applies from the moment the account is made, so there is never a time when everything is open. Folders, quality and single titles can be set afterwards, from ${possessive(name)} page.`}
      help={<>
        <h4>Where the ratings come from</h4>
        <p>The US rating TMDB gives each movie and show. Every episode follows its show.</p>
        <h4>One title in the wrong place?</h4>
        <p>After {name} is added, any title can be allowed or hidden for {name} by name, from {possessive(name)} page or the title’s own.</p>
        <h4>Admins</h4>
        <p>An admin can always watch everything, so this step is skipped for one.</p>
      </>}
      back={{ label: 'Name and role', href: stepHref('name') }}
      next={{
        label: 'Continue to password',
        disabled: needsPerson || (watch.choice === 'copy' && copied.isError),
        reason: needsPerson ? 'Choose whose limits to copy.' : undefined,
        onClick: () => { setAddDraft({ watchPassed: true }); go(stepHref('password')) },
      }}
    >
      <fieldset className="max-w-3xl">
        <legend className="sr-only">What {name} can watch</legend>
        <Choice name="watch" value="everything" checked={watch.choice === 'everything'} onChange={(on) => on && set({ choice: 'everything' })} title="Everything"
          aside={<ChoiceCounts counts={base.data?.library} />}>
          Every folder, quality and rating, and Live TV. This is what the step opens on.
        </Choice>
        {BANDS.slice(0, 3).map((b, i) => (
          <Choice key={b.id} name="watch" value={b.id} checked={watch.choice === b.id} onChange={(on) => on && set({ choice: b.id as AddWatch['choice'] })} title={b.name}
            aside={<ChoiceCounts counts={base.data?.bands.find((x) => x.band === b.id)?.counts} />}>
            {i > 0 && 'Adds '}<Ratings list={b.adds} /> · {b.age}
          </Choice>
        ))}
        <Choice name="watch" value="copy" checked={watch.choice === 'copy'} disabled={!limited.length} reason="No one has limits yet."
          onChange={(on) => on && set({ choice: 'copy', copyFrom: watch.copyFrom ?? limited[0]?.id })} title="The same as someone else">
          Copies their folders, quality, rating and titles by name.{limited.length > 0 && ` ${nameList(limited.map((u) => u.name))} ${limited.length === 1 ? 'has' : 'have'} limits.`}
        </Choice>
        {watch.choice === 'copy' && limited.length > 0 && (
          <div className="mt-2.5 pl-1 sm:pl-[46px]">
            <label className="flex flex-wrap items-center gap-2 text-sm">Copy the limits of
              <select value={watch.copyFrom ?? ''} onChange={(e) => {
                const id = Number(e.target.value)
                const from = limited.find((u) => u.id === id)
                set({ copyFrom: id || undefined, hideUnrated: from?.limits?.hideUnrated ?? watch.hideUnrated })
              }} className={`${fieldInput} w-auto min-w-[12rem]`}>
                {limited.map((u) => <option key={u.id} value={u.id}>{u.name}: {u.limits && summaryLine(u.limits, base.data?.folders.length)}</option>)}
              </select>
            </label>
            {copied.isError && <p role="alert" className="mt-1.5 text-sm text-red-300">Couldn’t read those limits. {errorText(copied.error)}</p>}
          </div>
        )}
      </fieldset>
      <div className="mt-5 max-w-3xl">
        <Choice name="hide-unrated" type="checkbox" checked={watch.hideUnrated} onChange={(on) => set({ hideUnrated: on })} title="Hide titles with no rating too">
          {unrated && unrated.movies + unrated.shows > 0 ? `${moviesAndShows(unrated)} ${unrated.movies + unrated.shows === 1 ? 'has' : 'have'} no rating: home videos, files that weren’t matched, recordings.` : 'Home videos, files that weren’t matched and recordings have no rating.'} They are shown unless you tick this.
        </Choice>
      </div>
      <div className="max-w-3xl">
        <Tally live label={`${name} will be able to watch`} counts={check.data?.visible} library={check.data?.library}
          note={band ? <>Rated up to <RatingsAnd list={band.highest ?? []} />{watch.hideUnrated ? '.' : unrated && unrated.movies + unrated.shows ? `, and the ${moviesAndShows(unrated)} with no rating.` : '.'}</>
            : watch.choice === 'copy' ? (copiedDraft ? 'Their folders, quality, rating and titles by name.' : undefined)
            : watch.hideUnrated ? 'Everything with a rating.' : 'Everything on this server.'} />
      </div>
      {(base.isError || check.isError) && (
        <Message tone="err" className="mt-4 max-w-3xl" title="Couldn’t count what each choice leaves" actions={<Button small onClick={() => { void base.refetch(); void check.refetch() }}>Try again</Button>}>
          The server didn’t answer. Your choice is kept, and no one has been added yet.
        </Message>
      )}
    </FlowFrame>
  )
}

function PasswordStep({ limits }: { limits: boolean }) {
  const qc = useQueryClient()
  const draft = useAddDraft()
  const people = usePeople()
  const names = people.users.data?.items.map((u) => u.name) ?? []
  const [password, setPassword] = useState('')
  const [show, setShow] = useState(false)
  const [recordHistory, setRecordHistory] = useState(true)
  const [fieldError, setFieldError] = useState<string | null>(null)
  const [refusal, setRefusal] = useState<StepError | null>(null)
  const name = draft.name.trim()
  const role = draft.admin ? 'an admin' : 'a member'
  const steps = addSteps(draft.admin, limits)
  const watchStep = steps[1].key === 'watch'
  const create = useMutation({
    mutationFn: async () => {
      // The limits are made with the account: a copy reads the other person's as they are now.
      let copied: LimitsDraft | undefined
      if (watchStep && draft.watch?.choice === 'copy' && draft.watch.copyFrom) copied = draftFrom((await qc.fetchQuery(userLimitsQuery(draft.watch.copyFrom))).limits)
      const made = watchStep ? addWatchDraft(draft.watch, copied) : null
      const body = { name, password, isAdmin: draft.admin, ...(made ? { limits: draftBody(made) } : {}) }
      const add = async () => unwrap(await api.POST('/api/users', { body }))
      const user = draft.admin ? await withConfirm(add, 'add an admin') : await add()
      // There is no history choice on create; it is the person's own switch.
      let historyFailed = false
      if (!recordHistory) {
        try {
          await unwrap(await api.PATCH('/api/users/{id}', { params: { path: { id: user.id } }, body: { recordHistory: false } }))
        } catch {
          historyFailed = true
        }
      }
      return { user, historyFailed }
    },
    onSuccess: ({ user, historyFailed }) => {
      void qc.invalidateQueries({ queryKey: ['users'] })
      void qc.invalidateQueries({ queryKey: ['activity', 'users'] })
      setPassword('')
      // Added is shown by the address effect once this has drawn, so the leave check is already off.
      const copiedFrom = people.users.data?.items.find((u) => u.id === draft.watch?.copyFrom)?.name
      setAddDraft({ created: { id: user.id, name: user.name, admin: user.isAdmin, recordHistory: recordHistory && !historyFailed, historyFailed, watch: watchStep ? addWatchWords(draft.watch, copiedFrom) : undefined } })
    },
    onError: (error) => {
      if (!visibleConfirmationError(error)) return
      const r = addRefusal(error, name, names)
      if (r.field?.field === 'name') {
        // The name was taken in the meantime: Name and role opens again, where it can change.
        setPassword('')
        setAddDraft({ nameError: r.field.text })
        return
      }
      setFieldError(r.field?.text ?? null)
      setRefusal(r.step ?? null)
    },
  })
  const fieldProblem: FieldError | null = fieldError ? { field: 'password', text: fieldError } : null
  return (
    <FlowFrame
      tab="users"
      crumbs={crumbs}
      steps={steps}
      current="password"
      stepHref={stepHref}
      title={`A password for ${name}`}
      lede="You set it and tell them. They can change it later under Account & devices."
      back={watchStep ? { label: 'What they can watch', href: stepHref('watch') } : { label: 'Name and role', href: stepHref('name') }}
      next={{
        label: `Add ${name} as ${role}`,
        guarded: draft.admin,
        busy: create.isPending,
        busyLabel: 'Adding…',
        onClick: () => {
          const short = passwordProblem(password)
          setFieldError(short)
          setRefusal(null)
          if (!short) create.mutate()
        },
      }}
    >
      <LeaveCheck when={password !== '' && !create.isPending} what="The password you typed isn’t saved, and no one has been added yet." />
      <Field label="Password" hint="8 characters or more." error={fieldProblem?.text}>
        {(props) => (
          <div className="flex max-w-md gap-2">
            <input
              {...props}
              type={show ? 'text' : 'password'}
              value={password}
              onChange={(e) => { setPassword(e.target.value); setFieldError(null) }}
              maxLength={256}
              autoComplete="new-password"
              autoFocus
              disabled={create.isPending}
              className={fieldInput}
            />
            <Button small onClick={() => setShow(!show)} aria-pressed={show} className="shrink-0 self-center">{show ? 'Hide' : 'Show'}</Button>
          </div>
        )}
      </Field>
      <div className="mt-6 max-w-2xl">
        <Choice name="record-history" type="checkbox" checked={recordHistory} onChange={setRecordHistory} title={`Record ${possessive(name)} watch history`} disabled={create.isPending}>
          Off: plays aren’t kept and Plex history is hidden for them.
        </Choice>
      </div>
      {refusal && <Message tone="err" title={refusal.title} className="mt-6" focus>{refusal.text}</Message>}
    </FlowFrame>
  )
}

function AddedStep({ limits }: { limits: boolean }) {
  const draft = useAddDraft()
  const people = usePeople()
  const [copied, setCopied] = useState(false)
  const created = draft.created
  if (!created) return null
  const address = window.location.origin
  const canCopy = typeof navigator !== 'undefined' && !!navigator.clipboard
  const plexConnected = people.plex?.status === 'connected'
  const next = [
    people.hasSeerr && <>{created.name} can’t request yet. <HrefLink href={settingsHref('users', created.id)} className="text-neutral-100 underline">Link a Seerr user</HrefLink>.</>,
    plexConnected && <>To bring {possessive(created.name)} Plex history across, <HrefLink href={settingsHref('plex', 'link')} className="text-neutral-100 underline">link them in Plex</HrefLink>.</>,
    created.historyFailed && <>{possessive(created.name)} history is still recorded: turning it off didn’t save. <HrefLink href={settingsHref('users', created.id)} className="text-neutral-100 underline">Turn it off on their page</HrefLink>.</>,
    created.watch && <>Folders, quality and single titles {created.name} can watch are set on <HrefLink href={settingsHref('users', created.id)} className="text-neutral-100 underline">{possessive(created.name)} page</HrefLink>.</>,
    <>Their history, Seerr user and password are on <HrefLink href={settingsHref('users', created.id)} className="text-neutral-100 underline">{possessive(created.name)} page</HrefLink>.</>,
  ].filter(Boolean)
  return (
    <FlowFrame
      tab="users"
      crumbs={crumbs}
      steps={addSteps(created.admin, limits)}
      current="added"
      finished="ok"
      title={`${created.name} is added`}
      lede={[created.admin ? 'Admin' : 'Member', created.watch, created.recordHistory ? 'history recorded' : 'history not recorded'].filter(Boolean).join(' · ')}
      // Clearing the draft opens Name and role again; Users clears it on the way in.
      skip={{ label: <><Icon name="plus" size={16} />Add another person</>, onClick: clearAddDraft }}
      next={{ label: 'Back to Users', href: settingsHref('users') }}
    >
      <div className="grid gap-4 md:grid-cols-2">
        <div className="rounded-xl border border-line bg-surface p-5">
          <h3 className="font-semibold">What to tell {created.name}</h3>
          <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
            <li>The address: <code className="break-all text-neutral-100">{address}</code></li>
            <li>Their name, {created.name}, and the password you chose.</li>
            <li>On a TV, open the app and enter the code at <code className="text-neutral-100">/link</code>.</li>
          </ul>
          {canCopy && (
            <div className="mt-3">
              <Button small onClick={() => void navigator.clipboard.writeText(address).then(() => setCopied(true), () => setCopied(false))}>{copied ? <><DoneTick />Copied</> : 'Copy address'}</Button>
            </div>
          )}
        </div>
        <div className="rounded-xl border border-line bg-surface p-5">
          <h3 className="font-semibold">What happens next</h3>
          <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
            {next.map((item, i) => <li key={i}>{item}</li>)}
          </ul>
        </div>
      </div>
    </FlowFrame>
  )
}
