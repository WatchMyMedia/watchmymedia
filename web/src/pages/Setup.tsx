import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useRouter } from '@tanstack/react-router'
import { librariesQuery, liveTVCapabilitiesQuery, liveTVSettingsQuery, serverQuery } from '../api/queries'
import { settingsQuery, useAddLibraryFolder, useCreateLibrary } from '../api/settings'
import { awayAnswerOf, householdList, markFeaturesSeen } from '../api/setup'
import { useSeenOnceSetupIsLeft } from '../api/features'
import { FolderCheckNote, LibraryForm } from '../components/LibraryForm'
import { Panel, secondaryButton } from '../components/SettingsPanel'
import { Button, LoadingRows, Message } from '../components/settings/Frame'
import { errorText } from '../components/settings/hooks'
import { useAuth } from '../authContext'
import { FlowFrame } from '../components/settings/Flow'
import { libraryRefusal } from '../lib/librariesSettings'
import { foldersOf } from '../lib/libraryFolders'
import { liveTVSetupPlan, type LiveSetupStep } from '../lib/liveTVSettingsRules'
import { addFailedHint, folderFailedHint, libraryLabel, libraryTypes, readDrafts, samePath, setupFacts, setupStep, setupWork, sourcesNext, stepDone, writeDrafts, type FolderDraft, type FolderDrafts, type LibraryType, type SetupFacts } from '../lib/setupRules'
import { SetupTuner } from './settings/liveTV/AddTuner'
import { FolderField } from './settings/libraries/FolderField'
import { useFolderCheck } from './settings/libraries/useFolderCheck'
import { DoneTick, Icon } from '../components/Icon'
import { ForMembers, SetupFrame, SetupLeaveCheck } from './setup/SetupFrame'
import { useSetupMove, type SetupContext } from './setup/move'
import { PostersStep } from './setup/PostersStep'
import { LanguagesStep } from './setup/LanguagesStep'
import { AwayStep } from './setup/AwayStep'
import { ConversionStep } from './setup/ConversionStep'
import { DoneScreen } from './setup/DoneScreen'

/** A card's other folder that the server refused, and why. */
type FolderFailure = { path: string; message: string }

/** Whether setup is open in this tab: from a setup drawn at /setup until it is left. */
const visit = { open: false }

/**
 * First-run setup: five steps over the basics in the frame every Settings
 * task uses, and three with a tuner and no folders. The step is in the
 * address (`?step=`), and `/setup?step=<id>` opens that step on a server
 * set up long ago too; with no step, setup opens the first one that isn't
 * done and then names it in the address. Folders typed on step one are kept
 * until they are libraries.
 */
export function Setup({ step: requested }: { step?: LiveSetupStep }) {
  const libraries = useQuery(librariesQuery)
  const capabilities = useQuery(liveTVCapabilitiesQuery)
  const liveSettings = useQuery(liveTVSettingsQuery)
  const settings = useQuery(settingsQuery)
  const navigate = useNavigate({ from: '/setup' })
  const router = useRouter()
  const auth = useAuth()
  // Leaving setup, by Go to Home, Exit or any other way once the leave
  // check has let it go, marks this version's features seen, once a visit
  // and only for an admin let in; moving between steps keeps setup open,
  // and so does a reload. The signed-in account is read again after, so
  // Setup & features and Home's strip know.
  const letIn = !!auth.user?.isAdmin && auth.adminAllowed
  useSeenOnceSetupIsLeft(letIn)
  const who = useRef({ letIn, refresh: auth.refresh })
  useEffect(() => {
    who.current = { letIn, refresh: auth.refresh }
  }, [letIn, auth.refresh])
  useEffect(() => {
    // Leaving a page that takes the whole window draws setup once more,
    // already at the new address, as the frame changes around it; only a
    // setup drawn at its own address opens the visit, so that copy sends
    // nothing.
    if (router.state.location.pathname === '/setup') visit.open = true
    return () => {
      if (router.state.location.pathname === '/setup' || !visit.open) return
      visit.open = false
      const { letIn: admin, refresh } = who.current
      if (admin) void markFeaturesSeen().then(() => refresh())
    }
  }, [router])
  const libs = libraries.data?.items ?? []
  const sources = liveSettings.data?.sources ?? []
  const tunerSaved = capabilities.data?.setupComplete === true || sources.length > 0
  const plan = liveTVSetupPlan(libs.length, tunerSaved)
  const facts: SetupFacts | undefined = settings.data && libraries.data && (liveSettings.data || liveSettings.isError)
    ? setupFacts({ libraries: libs, tuners: sources.length, channels: liveSettings.data?.channels.length, settings: settings.data, household: householdList(settings.data), away: awayAnswerOf(settings.data) })
    : undefined
  // Until the replies are in, only step one can be told; with them, the first step not done.
  const known = libraries.isSuccess && (capabilities.isSuccess || capabilities.isError) && (liveSettings.isSuccess || liveSettings.isError)
  const step = known ? setupStep(requested, plan, (key) => (facts ? stepDone(key, facts) : key === 'sources')) : undefined
  const waiting = !requested && plan.canContinue && settings.isPending
  useEffect(() => {
    // Naming the step in the address isn't leaving it, so a folder typed before a reload doesn't ask.
    if (step && !waiting && requested !== step) void navigate({ search: { step }, replace: true, ignoreBlocker: true })
  }, [step, waiting, requested, navigate])

  if (!step || waiting || (step !== 'sources' && step !== requested)) {
    // The first replies, or the moment before the address names its step.
    return (
      <FlowFrame tab="general" crumbs={[{ label: 'Set up your server' }]} exit={null} title="Set up your server" forMembers={{ body: <ForMembers />, next: { label: 'Go to Home', href: '/' } }}>
        {libraries.isError ? <SourcesError retry={() => void libraries.refetch()} message={libraries.error.message} /> : <LoadingRows rows={3} />}
      </FlowFrame>
    )
  }
  const ctx: SetupContext = { plan, facts, step }
  switch (step) {
    case 'sources': return <SourcesStep ctx={ctx} />
    case 'tmdb': return <PostersStep ctx={ctx} />
    case 'subtitles': return <LanguagesStep ctx={ctx} />
    case 'away': return <AwayStep ctx={ctx} />
    case 'transcode': return <ConversionStep ctx={ctx} />
    case 'done': {
      if (facts) return <DoneScreen ctx={ctx} facts={facts} />
      // Until what is set up is known the screen can't say the server is ready.
      const failed = settings.isError ? settings : libraries.isError ? libraries : null
      return (
        <SetupFrame ctx={ctx} title={failed ? 'Couldn’t check what is set up' : 'Checking what is set up'}>
          {failed ? (
            <Message tone="err" title="Couldn’t load the server’s settings" actions={<Button small onClick={() => void failed.refetch()}>Try again</Button>}>
              {errorText(failed.error)} Everything the steps saved is kept.
            </Message>
          ) : <LoadingRows rows={4} />}
        </SetupFrame>
      )
    }
  }
}

function SourcesError({ message, retry }: { message: string; retry: () => void }) {
  return <div role="alert" className="space-y-2 text-sm text-warn"><p>{message}</p><button type="button" onClick={retry} className={secondaryButton}>Retry libraries</button></div>
}

/**
 * Step one, What to watch: Movies and TV Shows, each in one or more
 * folders, an HDHomeRun tuner, or both. Its button adds every folder left
 * in a card before going on, so nothing typed is dropped.
 */
function SourcesStep({ ctx }: { ctx: SetupContext }) {
  const libraries = useQuery(librariesQuery)
  const capabilities = useQuery(liveTVCapabilitiesQuery)
  const liveSettings = useQuery(liveTVSettingsQuery)
  // One mutation per card, so a failure or a save in progress shows on its own card.
  const createMovie = useCreateLibrary()
  const createTV = useCreateLibrary()
  const create = { movie: createMovie, tv: createTV }
  const addFolder = useAddLibraryFolder()
  const move = useSetupMove()
  const [drafts, setDrafts] = useState<FolderDrafts>(readDrafts)
  const [adding, setAdding] = useState<LibraryType | null>(null)
  const [failedHint, setFailedHint] = useState<string | null>(null)
  const [failedFolder, setFailedFolder] = useState<Partial<Record<LibraryType, FolderFailure>>>({})
  const [tunerTyped, setTunerTyped] = useState(false)
  useEffect(() => writeDrafts(drafts), [drafts])
  const libs = libraries.data?.items ?? []
  const sources = liveSettings.data?.sources ?? []
  const tunerSaved = capabilities.data?.setupComplete === true || sources.length > 0
  const has = (type: LibraryType) => libs.find((l) => l.type === type)
  const next = sourcesNext(libraryTypes.filter((t) => has(t)), drafts, tunerSaved, { movie: has('movie'), tv: has('tv') })
  // Step one shows the path the server takes once its typed folders are added.
  const shown: SetupContext = { ...ctx, plan: next.shown, saved: ctx.plan }

  const editDraft = (type: LibraryType, draft: FolderDraft) => {
    setDrafts((d) => ({ ...d, [type]: draft }))
    create[type].reset()
    setFailedHint(null)
    setFailedFolder((f) => ({ ...f, [type]: undefined }))
  }
  // A card's folders: the first makes the library when the type has none,
  // and each other one joins it. An added folder leaves the card, so trying
  // again never adds it twice. Says which part failed, if one did.
  const addCard = async (type: LibraryType): Promise<'added' | 'library' | 'folder'> => {
    let library = has(type)
    const work = setupWork(type, drafts[type], library)
    setFailedFolder((f) => ({ ...f, [type]: undefined }))
    // A folder that is in the library now is no longer one of the card's others.
    const settled = (path: string) => setDrafts((d) => ({ ...d, [type]: { ...d[type], more: (d[type].more ?? []).filter((p) => !samePath(p, path)) } }))
    if (work.create) {
      try {
        library = await create[type].mutateAsync(work.create)
        settled(work.create.path)
      } catch {
        return 'library'
      }
    }
    for (const path of work.folders) {
      if (!library) break
      try {
        await addFolder.mutateAsync({ id: library.id, path })
        settled(path)
      } catch (error) {
        const refusal = libraryRefusal(error, path, 'folder', library.name)
        setFailedFolder((f) => ({ ...f, [type]: { path, message: refusal ? `${refusal.title}. ${refusal.body}` : 'It wasn’t added.' } }))
        return 'folder'
      }
    }
    return 'added'
  }

  // A card's own button adds that card and stays on step one.
  const addOne = async (type: LibraryType) => {
    setAdding(type)
    setFailedHint(null)
    await addCard(type)
    setAdding(null)
  }

  // Next adds every folder left in a card, one at a time so an error lands
  // on its own card, and moves on only when all of them are in a library.
  const addAndContinue = async () => {
    const added: LibraryType[] = []
    setFailedHint(null)
    for (const type of next.toAdd) {
      setAdding(type)
      const result = await addCard(type)
      if (result !== 'added') {
        setAdding(null)
        setFailedHint(result === 'folder' ? folderFailedHint(type) : addFailedHint(added, type))
        void libraries.refetch()
        return
      }
      added.push(type)
    }
    await libraries.refetch()
    setAdding(null)
    // Everything typed is in a library now; only a tuner's address left typed would ask.
    move(next.plan.nextStep, { saved: !tunerTyped })
  }

  const go = () => (next.toAdd.length ? void addAndContinue() : move(next.plan.nextStep))
  // What leaving would lose: a folder typed and not yet added, and a tuner's address not yet saved.
  const typed = {
    folders: next.toAdd.reduce((n, type) => {
      const work = setupWork(type, drafts[type], has(type))
      return n + (work.create ? 1 : 0) + work.folders.length
    }, 0),
    tuner: tunerTyped && sources.length === 0,
  }
  return (
    <SetupFrame
      ctx={shown}
      ownForms
      title="What will this server play?"
      lede={<>Add movie or TV folders, an HDHomeRun antenna tuner, or both. A tuner alone is enough. In Docker, library folders are the ones you mounted, usually <code>/movies</code> and <code>/tv</code>.</>}
      skipCaption={failedHint ? <span role="alert" className="text-neutral-300">{failedHint}</span> : undefined}
      next={{
        label: adding ? `Adding ${libraryLabel(adding)}…` : next.label,
        onClick: go,
        busy: adding !== null,
        disabled: !libraries.isSuccess || !next.enabled,
        reason: libraries.isSuccess && !next.enabled ? 'Add a folder or save a tuner to carry on.' : undefined,
      }}
    >
      <SetupLeaveCheck when={typed.folders > 0 || typed.tuner} step="sources" facts={ctx.facts} typed={typed} />
      <div className="space-y-6">
      {libraries.isPending && <p role="status" className="text-sm text-neutral-400">Loading libraries…</p>}
      {libraries.isError && <div role="alert" className="space-y-2 text-sm text-warn"><p>{libraries.error.message}</p><button type="button" onClick={() => void libraries.refetch()} className={secondaryButton}>Retry libraries</button></div>}
      {libraries.isSuccess && (['movie', 'tv'] as const).map((type) => {
        const existing = has(type)
        const busy = adding !== null || create[type].isPending
        const more = (
          <MoreFolders
            type={type}
            paths={drafts[type].more ?? []}
            onChange={(paths) => editDraft(type, { ...drafts[type], more: paths })}
            failed={failedFolder[type]}
            disabled={busy}
          />
        )
        return (
          <div key={type} className="rounded-lg border border-line bg-surface p-4">
            <h2 className="mb-3 text-lg font-semibold">{libraryLabel(type)}</h2>
            {existing ? (
              <div className="space-y-3">
                <ul className="space-y-1 text-sm text-emerald-400">
                  {(foldersOf(existing).length ? foldersOf(existing).map((f) => f.path) : [existing.path]).map((path, i) => (
                    <li key={path}>
                      <DoneTick />{i === 0 ? `${existing.name} — ` : ''}<code className="[overflow-wrap:anywhere]">{path}</code>
                    </li>
                  ))}
                </ul>
                {more}
              </div>
            ) : (
              <LibraryForm
                type={type}
                value={drafts[type]}
                onChange={(v) => editDraft(type, { ...drafts[type], ...v })}
                note={drafts[type].path.trim() && !busy ? 'Not added yet. Next adds it, or press Add library.' : null}
                submitLabel="Add library"
                busy={busy}
                error={create[type].isError ? create[type].error.message : null}
                onSubmit={() => void addOne(type)}
              >
                {more}
              </LibraryForm>
            )}
          </div>
        )
      })}
      <Panel title="Live TV" description="Watch your antenna channels through an HDHomeRun tuner. This server connects to the tuner; viewers only need to reach this server.">
        <div className="space-y-3 border-t border-line p-5">
          {liveSettings.isPending ? <p role="status" className="text-sm text-neutral-400">Loading tuner settings…</p>
            : liveSettings.isError ? <div role="alert" className="space-y-2 text-sm text-warn"><p>{liveSettings.error.message}</p><button type="button" onClick={() => void liveSettings.refetch()} className={secondaryButton}>Retry tuner settings</button></div>
              : sources.length > 0 ? <>
                {sources.map((source) => <p key={source.id} className="break-words text-sm text-emerald-400"><DoneTick />{source.name} — {source.device.model}{source.enabled ? '' : ' (disabled)'}</p>)}
                <p className="text-sm text-neutral-400">Tuner saved. Admins can watch for now. Choose who can watch, which channels show and guide listings in Settings › Live TV.</p>
              </> : <SetupTuner onTyped={setTunerTyped} />}
        </div>
      </Panel>
      </div>
    </SetupFrame>
  )
}

/**
 * A card's other folders: a field each with Browse and Remove, and the way
 * to add one more. They join the card's library when it is made, or the one
 * it has.
 */
function MoreFolders({ type, paths, onChange, failed, disabled }: { type: LibraryType; paths: string[]; onChange: (paths: string[]) => void; failed?: FolderFailure; disabled: boolean }) {
  return (
    <div className="space-y-3">
      {paths.map((path, i) => (
        <AnotherFolder
          // Fields are told apart by their place; each shows only the check made for what it holds now.
          key={i}
          type={type}
          path={path}
          onPath={(p) => onChange(paths.map((old, j) => (j === i ? p : old)))}
          onRemove={() => onChange(paths.filter((_, j) => j !== i))}
          error={failed && samePath(failed.path, path) ? failed.message : undefined}
          disabled={disabled}
        />
      ))}
      <button type="button" disabled={disabled} onClick={() => onChange([...paths, ''])} className={`inline-flex items-center gap-2 ${secondaryButton}`}>
        <Icon name="plus" size={16} />
        Add another {type === 'tv' ? 'TV' : 'movies'} folder
      </button>
    </div>
  )
}

function AnotherFolder({ type, path, onPath, onRemove, error, disabled }: { type: LibraryType; path: string; onPath: (path: string) => void; onRemove: () => void; error?: string; disabled: boolean }) {
  const server = useQuery(serverQuery).data
  const folder = useFolderCheck()
  // The check is for the folder it was run on: a field that now holds another says nothing until it is checked.
  const [checked, setChecked] = useState('')
  const run = (p: string) => {
    setChecked(p.trim())
    return folder.run(p)
  }
  const current = folder.check && samePath(checked, path) ? folder.check : null
  return (
    <div>
      <FolderField
        type={type}
        label="Another server folder"
        path={path}
        onPath={onPath}
        folder={{ ...folder, check: current, run }}
        error={error}
        actions={<button type="button" disabled={disabled} onClick={onRemove} className="min-h-[44px] rounded-md border border-line-2 px-3.5 text-sm text-neutral-100 hover:bg-surface-2 disabled:opacity-50">Remove<span className="sr-only"> {path.trim() || 'this folder'}</span></button>}
      >
        {current && !folder.checking && <FolderCheckNote type={type} check={current} platform={server?.platform} install={server?.install} />}
      </FolderField>
    </div>
  )
}
