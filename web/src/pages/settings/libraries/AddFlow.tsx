import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { healthQuery, librariesQuery, serverQuery } from '../../../api/queries'
import { useAddLibraryFolder, useCreateLibrary } from '../../../api/settings'
import { useEventState } from '../../../api/events'
import { FlowFrame, type FooterAction } from '../../../components/settings/Flow'
import { Card, Choice, Field, HrefLink, LoadingRows, Message, Outcome, Spinner, fieldInput } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { previousStep } from '../../../lib/flowSteps'
import { addBody, addFlowStep, addSteps, chooseType, emptyAddDraft, folderReady, folderResult, joinsLibrary, libraryRefusal, videoCount, type AddDraft, type Refusal } from '../../../lib/librariesSettings'
import { addedWords, joinNote, joinWords } from '../../../lib/libraryFolders'
import { libraryLabel, type LibraryType } from '../../../lib/setupRules'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { FolderField, FolderResultMessage } from './FolderField'
import { useFolderCheck } from './useFolderCheck'
import { MatchingOff, PathText, RefusalMessage } from './parts'
import type { components } from '../../../api/schema'
import { Icon } from '../../../components/Icon'

type Library = components['schemas']['Library']

const KEY = 'wmm.addLibrary'
const NONE: Library[] = []

function readDraft(key: string): AddDraft {
  try {
    const saved = JSON.parse(sessionStorage.getItem(key) ?? 'null') as Partial<AddDraft> | null
    if (saved && typeof saved === 'object') return { ...emptyAddDraft(), ...saved }
  } catch {
    // Private windows and blocked storage: start afresh.
  }
  return emptyAddDraft()
}

function writeDraft(key: string, draft: AddDraft) {
  try {
    sessionStorage.setItem(key, JSON.stringify(draft))
  } catch {
    // Without storage the draft lasts until the page reloads.
  }
}

/**
 * Add a folder. Every movie folder is meant for one Movies library and
 * every TV folder for one TV Shows library, so a type's first folder makes
 * its library (Movies or TV → Folder → Name and add → Added) and every later
 * one joins it, with nothing to name (Movies or TV → Folder → Added).
 * `into` is the library whose page it was opened from: the folder joins that
 * one, and the type is known. Only the step that adds saves, and away from
 * home it asks for the password. What was chosen lasts for this browser tab,
 * so a reload stays on its step.
 */
export function AddLibraryFlow({ step: requested, into }: { step?: string; into?: number }) {
  const go = useGo()
  const libraries = useQuery(librariesQuery)
  const list = libraries.data?.items ?? NONE
  const own = into === undefined ? null : list.find((l) => l.id === into) ?? null
  const key = into === undefined ? KEY : `${KEY}.${into}`
  // What was chosen lasts for this browser tab: Exit and a reload keep it,
  // and Add a folder carries on from it. Nothing is added before the step that says so.
  const [saved, setDraft] = useState<AddDraft>(() => readDraft(key))
  useEffect(() => writeDraft(key, saved), [key, saved])
  // From a library's page the type is that library's.
  const draft = own && saved.type !== own.type ? { ...saved, type: own.type } : saved
  const ready = libraries.isSuccess && (into === undefined || !!own)
  const steps = addSteps(draft, list, own)
  const joins = own ?? joinsLibrary(draft.type, list)
  const { step, reset } = addFlowStep(draft, requested, steps)
  // An added folder can't be reopened: opening the flow again starts afresh.
  if (ready && reset) setDraft(emptyAddDraft())
  const href = (key: string) => (into === undefined ? settingsHref('libraries', 'add', key) : settingsHref('libraries', into, 'folders', 'add', key))
  const at = href(step.key)
  useEffect(() => {
    // The steps depend on which libraries there are: nothing is decided before the list has loaded.
    if (ready && step.key !== requested) go(at, { replace: true })
  }, [go, ready, requested, step.key, at])

  const crumbs = settingsCrumbs('libraries', ...(own ? [{ label: own.name, href: settingsHref('libraries', own.id) }] : []), { label: 'Add a folder' })
  if (!ready) {
    return (
      <FlowFrame tab="libraries" crumbs={crumbs} title="Add a folder" back={{ label: 'Cancel', href: settingsHref('libraries') }}>
        {libraries.isPending ? <LoadingRows rows={2} /> : (
          <Message tone="info" title={libraries.isError ? 'Couldn’t load the libraries' : 'This library isn’t here'}>
            {libraries.isError ? 'The server didn’t answer. Reload the page to try again. Nothing was added.' : 'It may have been removed. The other libraries are on the Libraries page.'}
          </Message>
        )}
      </FlowFrame>
    )
  }

  const back = previousStep(steps, step.key)
  const common = { tab: 'libraries' as const, crumbs, steps, current: step.key, stepHref: href }
  const backAction: FooterAction | undefined = back ? { label: back.label, href: href(back.key) } : own && step.key === 'folder' ? { label: 'Cancel', href: settingsHref('libraries', own.id) } : undefined
  const props = { common, back: backAction, draft, setDraft, href }

  if (step.key === 'type') return <TypeStep {...props} libraries={list} />
  if (step.key === 'folder') return <FolderStep {...props} joins={joins} typeStep={!own} />
  if (step.key === 'name') return <NameStep {...props} />
  return <AddedStep common={common} draft={draft} back={own ? { label: `Back to ${own.name}`, href: settingsHref('libraries', own.id) } : { label: 'Back to Libraries', href: settingsHref('libraries') }} onAnother={() => { setDraft(emptyAddDraft()); go(href(steps[0].key)) }} />
}

type Common = Pick<Parameters<typeof FlowFrame>[0], 'tab' | 'crumbs' | 'steps' | 'current' | 'stepHref'>
type SetDraft = (next: AddDraft | ((prev: AddDraft) => AddDraft)) => void
type StepProps = { common: Common; back?: FooterAction; draft: AddDraft; setDraft: SetDraft; href: (step: string) => string }

function TypeStep({ common, draft, setDraft, href, libraries }: StepProps & { libraries: Library[] }) {
  const go = useGo()
  const pick = (type: LibraryType) => setDraft((d) => chooseType(d, type))
  return (
    <FlowFrame
      {...common}
      title="What’s in the folder?"
      lede="This decides how its files are read and matched, and which library it joins. A folder can be moved to the other kind later, where its files are read again."
      next={{ label: 'Continue to folder', onClick: () => go(href('folder')), disabled: !draft.type, reason: 'Choose Movies or TV Shows.' }}
    >
      <fieldset>
        <legend className="sr-only">Movies or TV</legend>
        <Choice name="library-type" value="movie" checked={draft.type === 'movie'} onChange={() => pick('movie')} title="Movies">
          One movie per file or folder, like <code className="break-all">The Long Field (2019)/The Long Field (2019).mkv</code>. {joinNote('movie', libraries)}
        </Choice>
        <Choice name="library-type" value="tv" checked={draft.type === 'tv'} onChange={() => pick('tv')} title="TV Shows">
          A folder per show with seasons inside, like <code className="break-all">Harbor Lights/Season 02/Harbor Lights S02E03.mkv</code>. {joinNote('tv', libraries)}
        </Choice>
      </fieldset>
    </FlowFrame>
  )
}

/**
 * Folder. For a type's first folder it only checks, and Name and add
 * follows. A folder that joins a library is added here: the button checks
 * the folder first when it hasn't been, and adds at once only when the check
 * found nothing to say; a warning is shown and waits for a second press.
 */
function FolderStep({ common, back, draft, setDraft, href, joins, typeStep }: StepProps & { joins: Library | null; typeStep: boolean }) {
  const go = useGo()
  const type = draft.type ?? 'movie'
  const server = useQuery(serverQuery).data
  const platform = server?.platform
  const add = useAddLibraryFolder()
  const [refusal, setRefusal] = useState<Refusal | null>(null)
  // The check is kept for the folder as typed: the server may write it its own way.
  const folder = useFolderCheck(draft.check, (check) => setDraft((d) => ({ ...d, check: check && { ...check, path: d.path.trim() } })))
  const ready = folderReady(draft)
  // Typing clears the check, so the one kept is for the folder typed now.
  const current = draft.check
  const setPath = (path: string) => { setRefusal(null); setDraft((d) => ({ ...d, path, check: null })) }
  const words = joins ? joinWords(joins) : null

  const join = (into: Library) => {
    const path = draft.path.trim()
    setRefusal(null)
    add.mutate({ id: into.id, path }, {
      onSuccess: (lib) => {
        setDraft((d) => ({ ...d, added: { id: lib.id, name: lib.name, path, joined: true } }))
        go(href('added'))
      },
      onError: (error) => setRefusal(libraryRefusal(error, path, 'folder', into.name)),
    })
  }
  const next: FooterAction = {
    label: words ? words.action : 'Continue',
    guarded: !!joins,
    busy: folder.checking || add.isPending,
    busyLabel: add.isPending ? 'Adding…' : 'Checking…',
    disabled: !draft.path.trim(),
    reason: 'Type a folder, or use Browse to pick one.',
    onClick: async () => {
      if (ready) return joins ? join(joins) : go(href('name'))
      const result = await folder.run(draft.path)
      if (!result || !result.exists || !result.readable) return
      if (!joins) go(href('name'))
      else if (folderResult(type, result).kind === 'ok') join(joins)
    },
  }
  return (
    <FlowFrame
      {...common}
      title={words ? words.title : type === 'tv' ? 'Where are the shows?' : 'Where are the movies?'}
      lede={words && joins ? <PathText text={words.lede} paths={[joins.path]} /> : 'A folder on the server, as the server sees it. In Docker that’s the path inside the container.'}
      back={back}
      next={next}
      help={
        <>
          <h4>Which folder?</h4>
          <p>{joins ? `One that holds ${type === 'tv' ? 'shows' : 'movies'}, such as another drive’s, not one ${type === 'tv' ? 'show' : 'movie'}’s folder.` : `The one that holds all your ${type === 'tv' ? 'shows' : 'movies'}, not one ${type === 'tv' ? 'show' : 'movie'}’s folder.`}</p>
          <h4>Running in Docker?</h4>
          <p>Use the path inside the container, such as {type === 'tv' ? '/media/tv' : '/media/movies'}, not the path on the host.</p>
          <h4>On Windows?</h4>
          <p>Network drives need the full \\server\share path. Mapped letters aren’t seen by the server.</p>
        </>
      }
    >
      <FolderField type={type} path={draft.path} onPath={setPath} folder={folder}>
        {current && !folder.checking && (
          <FolderResultMessage
            type={type}
            check={current}
            platform={platform}
            install={server?.install}
            found={words?.found}
            onRecheck={() => void folder.run(draft.path)}
            onUseParent={(parent) => { setPath(parent); void folder.run(parent) }}
            onChooseTV={typeStep ? () => { setDraft((d) => chooseType(d, 'tv')); go(href('type')) } : undefined}
          />
        )}
      </FolderField>
      {words && joins && (
        <Card className="mt-6">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3.5">
            <div className="min-w-0 flex-1">
              <h4 className="font-medium">Joins</h4>
              <p className="text-sm text-neutral-400">{words.joins}</p>
            </div>
            {typeStep && <HrefLink href={href('type')} className="text-sm text-neutral-300 underline hover:text-neutral-100">Change<span className="sr-only"> Movies or TV</span></HrefLink>}
          </div>
        </Card>
      )}
      {refusal && <div className="mt-5"><RefusalMessage refusal={refusal} focus /></div>}
    </FlowFrame>
  )
}

function NameStep({ common, back, draft, setDraft, href }: StepProps) {
  const go = useGo()
  const create = useCreateLibrary()
  const [refusal, setRefusal] = useState<Refusal | null>(null)
  const type = draft.type ?? 'movie'
  const body = addBody(draft)
  const add = () => {
    setRefusal(null)
    create.mutate(body, {
      onSuccess: (lib) => {
        setDraft((d) => ({ ...d, added: { id: lib.id, name: lib.name, path: lib.path } }))
        go(href('added'))
      },
      onError: (error) => setRefusal(libraryRefusal(error, body.path, 'add')),
    })
  }
  const count = draft.check ? videoCount(draft.check.videoFiles, draft.check.truncated) : ''
  return (
    <FlowFrame
      {...common}
      title="Name it and add it"
      back={back}
      next={{ label: 'Add library', onClick: add, guarded: true, busy: create.isPending, busyLabel: 'Adding…' }}
    >
      <Field label="Name" hint="Shown in the top bar and on Home.">
        {(props) => (
          <input {...props} value={draft.name} placeholder={libraryLabel(type)} onChange={(e) => { const name = e.target.value; setDraft((d) => ({ ...d, name })) }} autoComplete="off" className={fieldInput} />
        )}
      </Field>
      <Card className="mt-6">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3.5">
          <div className="min-w-0 flex-1">
            <h4 className="font-medium">Type</h4>
            <p className="text-sm text-neutral-400">{libraryLabel(type)} · can’t be changed later</p>
          </div>
          <HrefLink href={href('type')} className="text-sm text-neutral-300 underline hover:text-neutral-100">Change<span className="sr-only"> the type</span></HrefLink>
        </div>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-5 py-3.5">
          <div className="min-w-0 flex-1">
            <h4 className="font-medium">Folder</h4>
            <p className="font-mono text-sm break-all text-neutral-400">{body.path}{count && <span className="font-sans"> · {count}</span>}</p>
          </div>
          <HrefLink href={href('folder')} className="text-sm text-neutral-300 underline hover:text-neutral-100">Change<span className="sr-only"> the folder</span></HrefLink>
        </div>
      </Card>
      {refusal && (
        <div className="mt-5">
          <RefusalMessage refusal={refusal} focus actions={refusal.fix === 'folder' && <HrefLink href={href('folder')} className="text-sm font-medium text-neutral-100 underline">Go back to Folder</HrefLink>} />
        </div>
      )}
    </FlowFrame>
  )
}

/** Added: follows the scan and the matching from the live events, because
 * that's when the next task (the unmatched review) appears. */
function AddedStep({ common, draft, back, onAnother }: { common: Common; draft: AddDraft; back: FooterAction; onAnother: () => void }) {
  const added = draft.added!
  const type = draft.type ?? 'movie'
  const live = useEventState()
  const health = useQuery(healthQuery)
  const libraries = useQuery(librariesQuery)
  const lib = libraries.data?.items.find((l) => l.id === added.id)
  const tmdb = health.data?.tmdbConfigured ?? true
  const scan = live.scans[added.id] ?? lib?.scan
  const match = live.matches[added.id] ?? lib?.match
  const lastScan = live.lastScan[added.id]
  const lastMatch = live.lastMatch[added.id]
  const what = type === 'tv' ? 'shows' : 'movies'
  // A library that was there has been scanned before: only a scan seen ending here says this folder was read.
  const scanned = !!lastScan?.finished || (!added.joined && !!lib?.lastScannedAt && !scan)
  const matchingDone = !match && scanned && (!tmdb || !!lastMatch || (lib ? lib.pendingCount === 0 : false))
  const unmatched = lib?.unmatchedCount ?? 0
  const words = addedWords(added, lib)

  let progress
  if (lastScan?.failed) {
    progress = (
      <Message tone="err" title={`Couldn’t scan ${added.name}`} actions={<HrefLink href={settingsHref('libraries', added.id)} className="text-sm font-medium text-neutral-100 underline">Open {added.name}</HrefLink>}>
        {added.path} can’t be read right now. Check the drive is connected, then scan again from the library’s page.
      </Message>
    )
  } else if (scan) {
    const pct = scan.total ? Math.round((scan.scanned / scan.total) * 100) : 0
    progress = <ProgressCard title={scan.total ? `Reading files · ${scan.scanned.toLocaleString()} of ${scan.total.toLocaleString()}` : 'Collecting files…'} pct={pct} note={`${tmdb ? 'Matching to TMDB follows. ' : ''}You can leave. It carries on, and ${what} appear as they’re read.`} />
  } else if (match) {
    const pct = match.total ? Math.round((match.done / match.total) * 100) : 0
    progress = <ProgressCard title={`Matching to TMDB · ${match.done.toLocaleString()} of ${match.total.toLocaleString()}`} pct={pct} note={`You can leave. It carries on, and ${what} get their posters and details as they’re matched.`} />
  } else if (matchingDone) {
    progress = (
      <Message tone={unmatched > 0 ? 'warn' : 'ok'} title={unmatched > 0 ? `Scanned · ${unmatched.toLocaleString()} file${unmatched === 1 ? '' : 's'} couldn’t be matched` : `Scanned · ${(lib?.fileCount ?? 0).toLocaleString()} files`}>
        {!tmdb ? 'Files play now, without posters or details.' : unmatched > 0 ? 'They play, but have no poster or details until you say what they are.' : `Every file is matched, and the ${what} are on Home.`}
      </Message>
    )
  } else {
    progress = <ProgressCard title="Starting the scan…" pct={0} note={`You can leave. It carries on, and ${what} appear as they’re read.`} />
  }

  const review = matchingDone && unmatched > 0
  return (
    <FlowFrame
      {...common}
      finished="ok"
      title={<PathText text={words.title} paths={[added.path]} />}
      lede={<PathText text={scan || !scanned ? `Scanning ${added.path} now.` : `${added.path} is scanned.`} paths={[added.path]} />}
      skip={{ label: <><Icon name="plus" size={16} />Add another folder</>, onClick: onAnother }}
      next={review
        ? { label: `Review ${unmatched.toLocaleString()} unmatched`, href: settingsHref('libraries', added.id, 'unmatched') }
        : back}
    >
      <div className="space-y-5">
        {progress}
        {!tmdb && <MatchingOff />}
        <Outcome
          changed={words.changed}
          next={[
            tmdb ? 'When matching ends, files that couldn’t be matched wait for you under Review unmatched.' : 'Once a TMDB key is added, files are matched and any that can’t be wait for you under Review unmatched.',
            added.joined
              ? `Every app shows them in ${libraryLabel(type)} the next time it opens it. No update is needed.`
              : <>To let people request {what}, <HrefLink href={settingsHref('integrations', 'add', type === 'tv' ? 'sonarr' : 'radarr')}>add {type === 'tv' ? 'Sonarr' : 'Radarr'}</HrefLink>.</>,
          ]}
        />
      </div>
    </FlowFrame>
  )
}

function ProgressCard({ title, pct, note }: { title: string; pct: number; note: string }) {
  return (
    <div className="rounded-xl border border-line bg-surface p-5" role="status">
      <h3 className="flex items-center gap-2 font-semibold"><Spinner className="text-accent" />{title}</h3>
      <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-line" aria-hidden="true">
        <div className="h-full rounded-full bg-accent transition-[width] motion-reduce:transition-none" style={{ width: `${pct}%` }} />
      </div>
      <p className="mt-2 text-sm text-neutral-400">{note}</p>
    </div>
  )
}
