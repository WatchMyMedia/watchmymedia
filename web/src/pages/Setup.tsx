import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { librariesQuery, liveTVCapabilitiesQuery, liveTVSettingsQuery, serverQuery } from '../api/queries'
import { settingsQuery, useAddLibraryFolder, useCreateLibrary } from '../api/settings'
import { FolderCheckNote, LibraryForm } from '../components/LibraryForm'
import { BackupSection, OpenSubtitlesSection, TMDBSection } from '../components/SettingsSections'
import { HardwareSettings } from '../components/HardwareSettings'
import { Panel, secondaryButton } from '../components/SettingsPanel'
import { libraryRefusal } from '../lib/librariesSettings'
import { foldersOf } from '../lib/libraryFolders'
import { liveTVSetupPlan, type LiveSetupStep } from '../lib/liveTVSettingsRules'
import { addFailedHint, folderFailedHint, libraryLabel, libraryTypes, readDrafts, samePath, setupStep, setupWork, sourcesNext, writeDrafts, type FolderDraft, type FolderDrafts, type LibraryType } from '../lib/setupRules'
import { SetupTuner } from './settings/liveTV/AddTuner'
import { FolderField } from './settings/libraries/FolderField'
import { useFolderCheck } from './settings/libraries/useFolderCheck'

/** A card's other folder that the server refused, and why. */
type FolderFailure = { path: string; message: string }

/**
 * First run accepts libraries, a tuner, or both. File-only setup steps stay with libraries.
 * The step is in the URL (`?step=`), and folders typed on step one are kept until they are libraries.
 * Movies and TV Shows each take more than one folder: the first makes the library and the others join it.
 */
export function Setup({ step: requested }: { step?: LiveSetupStep }) {
  const libraries = useQuery(librariesQuery)
  const capabilities = useQuery(liveTVCapabilitiesQuery)
  const liveSettings = useQuery(liveTVSettingsQuery)
  const settings = useQuery(settingsQuery)
  // One mutation per card, so a failure or a save in progress shows on its own card.
  const createMovie = useCreateLibrary()
  const createTV = useCreateLibrary()
  const create = { movie: createMovie, tv: createTV }
  const addFolder = useAddLibraryFolder()
  const navigate = useNavigate({ from: '/setup' })
  const [drafts, setDrafts] = useState<FolderDrafts>(readDrafts)
  const [adding, setAdding] = useState<LibraryType | null>(null)
  const [failedHint, setFailedHint] = useState<string | null>(null)
  const [failedFolder, setFailedFolder] = useState<Partial<Record<LibraryType, FolderFailure>>>({})
  useEffect(() => writeDrafts(drafts), [drafts])
  const libs = libraries.data?.items ?? []
  const sources = liveSettings.data?.sources ?? []
  const tunerSaved = capabilities.data?.setupComplete === true || sources.length > 0
  const plan = liveTVSetupPlan(libs.length, tunerSaved)
  const step = setupStep(requested, plan)
  const has = (type: LibraryType) => libs.find((l) => l.type === type)
  const next = sourcesNext(libraryTypes.filter((t) => has(t)), drafts, tunerSaved, { movie: has('movie'), tv: has('tv') })
  // Step one shows the path the server takes once its typed folders are added.
  const shownSteps = step === 'sources' ? next.plan.steps : plan.steps
  const setStep = (s: LiveSetupStep) => void navigate({ search: { step: s === 'sources' ? undefined : s } })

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
    setStep(next.plan.nextStep)
  }

  return (
    <div className="mx-auto max-w-3xl space-y-8">
      <header>
        <h1 className="text-3xl font-bold">Set up your server</h1>
        <ol className="mt-3 flex flex-wrap gap-2 text-sm">
          {shownSteps.map(([s, label], i) => (
            <li key={s} aria-current={step === s ? 'step' : undefined} className={`rounded-full border px-3 py-1 ${step === s ? 'border-accent text-neutral-100' : 'border-line-2 text-neutral-400'}`}>
              {i + 1}. {label}
            </li>
          ))}
        </ol>
      </header>

      {step === 'sources' && (
        <section className="space-y-6">
          <p className="text-neutral-400">
            Add movie or TV folders, an HDHomeRun antenna tuner, or both. A tuner alone is enough. In Docker, library folders are the ones you mounted, usually <code>/movies</code> and <code>/tv</code>. Movies and TV Shows can each be in more than one folder, such as one per drive: they are listed together.
          </p>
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
                          ✓ {i === 0 ? `${existing.name} — ` : ''}<code className="[overflow-wrap:anywhere]">{path}</code>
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
                    {sources.map((source) => <p key={source.id} className="break-words text-sm text-emerald-400">✓ {source.name} — {source.device.model}{source.enabled ? '' : ' (disabled)'}</p>)}
                    <p className="text-sm text-neutral-400">Tuner saved. Admins can watch for now. Choose who can watch, which channels show and guide listings in Settings › Live TV.</p>
                  </> : <SetupTuner />}
            </div>
          </Panel>
          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={!libraries.isSuccess || !next.enabled || adding !== null}
              onClick={() => (next.toAdd.length ? void addAndContinue() : setStep(next.plan.nextStep))}
              className="min-h-[44px] rounded-md btn-primary px-4 text-sm font-semibold disabled:opacity-50"
            >
              {adding ? `Adding ${libraryLabel(adding)}…` : next.label}
            </button>
            {failedHint ? <p role="alert" className="text-sm text-neutral-300">{failedHint}</p>
              : !next.enabled && <p className="text-sm text-neutral-400">Add a folder or save a tuner to carry on.</p>}
          </div>
        </section>
      )}

      {step === 'tmdb' && (
        <section className="space-y-6">
          <TMDBSection onSaved={() => setStep('subtitles')} />
          <div className="flex gap-2">
            <button type="button" onClick={() => setStep('sources')} className="min-h-[40px] rounded-md border border-line-2 px-4 text-sm">
              Back
            </button>
            <button type="button" onClick={() => setStep('subtitles')} className="min-h-[40px] rounded-md border border-line-2 px-4 text-sm">
              Skip for now
            </button>
          </div>
        </section>
      )}

      {step === 'subtitles' && (
        <section className="space-y-6">
          <OpenSubtitlesSection onSaved={() => setStep('transcode')} />
          <div className="flex gap-2">
            <button type="button" onClick={() => setStep('tmdb')} className="min-h-[40px] rounded-md border border-line-2 px-4 text-sm">
              Back
            </button>
            <button type="button" onClick={() => setStep('transcode')} className="min-h-[40px] rounded-md border border-line-2 px-4 text-sm">
              {settings.data?.subtitles.available === false ? 'Next' : 'Skip for now'}
            </button>
          </div>
        </section>
      )}

      {step === 'transcode' && (
        <section className="space-y-6">
          <HardwareSettings setup />
          <div className="flex gap-2">
            <button type="button" onClick={() => setStep(plan.backFromTranscode)} className="min-h-[40px] rounded-md border border-line-2 px-4 text-sm">
              Back
            </button>
            <button type="button" onClick={() => setStep('done')} className="min-h-[40px] rounded-md btn-primary px-4 text-sm font-semibold">
              Next
            </button>
          </div>
        </section>
      )}

      {step === 'done' && (
        <section className="space-y-6">
          <h2 className="text-2xl font-semibold">Your server is ready</h2>
          <p className="text-neutral-300">
            {plan.hasLibraries
              ? settings.data?.tmdbConfigured ? 'Your folders are saved. Titles and posters appear as your files are scanned. Check progress with the ⟳ button.' : 'Your folders are saved. You can watch files now and add posters and title details later.'
              : 'Your server opens on Live TV. Add movie or TV folders any time in Settings › Libraries; setup won’t ask again.'}
            {' '}Backups run nightly and can be changed in Settings.
          </p>
          {plan.hasLibraries && settings.data && !settings.data.tmdbConfigured && <div className="space-y-3 rounded-lg border border-warn/40 bg-warn/10 p-4">
            <h3 className="font-semibold">Posters and title details are off</h3>
            <p className="text-sm text-neutral-300">TMDB supplies posters, descriptions and episode details. Add your free TMDB key now, or add it later in Settings › General.</p>
            <button type="button" onClick={() => setStep('tmdb')} className={secondaryButton}>Add a key</button>
          </div>}
          {plan.hasLibraries && <p className="text-sm text-neutral-400">Your scan has already started. Go to Home does not start it again.</p>}
          <BackupSection />
          <button
            type="button"
            onClick={() => {
              writeDrafts(null)
              void navigate({ to: plan.destination })
            }}
            className="min-h-[40px] rounded-md btn-primary px-4 text-sm font-semibold"
          >
            {plan.hasLibraries ? 'Go to Home' : 'Open Live TV'}
          </button>
        </section>
      )}
    </div>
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
      <button type="button" disabled={disabled} onClick={() => onChange([...paths, ''])} className={secondaryButton}>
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
