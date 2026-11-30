import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { folderMoveQuery, libraryFoldersQuery } from '../../../api/libraryAdmin'
import { useMoveLibraryFolders } from '../../../api/settings'
import { useEventState } from '../../../api/events'
import { FlowFrame } from '../../../components/settings/Flow'
import { Button, Choice, HrefLink, LoadingRows, Message, Outcome } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import {
  MOVE_STEPS,
  browseHref,
  combineChoices,
  combineHref,
  folderPaths,
  foldersOf,
  hubNextStep,
  leftBehind,
  moveCrumb,
  moveHref,
  moveRefusal,
  moveSources,
  moveWords,
  movedWords,
  parseMoveSearch,
  stillSplitWords,
  togetherWords,
  type Line,
  type MoveRefusal,
} from '../../../lib/libraryFolders'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { LinkButton, PathText, RefusalMessage } from './parts'
import type { components } from '../../../api/schema'

type Library = components['schemas']['Library']
type Move = components['schemas']['LibraryFolderMove']
type Frame = Pick<Parameters<typeof FlowFrame>[0], 'tab' | 'steps' | 'current'>

const NONE: Library[] = []
const HUB = settingsHref('libraries')

/** What a finished move leaves on this screen: the server's account of it, and where the folders were. */
type Done = { where: string; at: number; result: Move; from: { name: string }[]; combine: boolean }

/**
 * Moving folders into the library `into`: What changes, then Moved. The
 * folders are in the address, so the review can be reloaded and linked to.
 * It asks the server what the move would do and says it in words; nothing
 * moves before the button here, which asks for the password away from home.
 *
 * Opened from the hub's next step (`combine` in the address) it puts a whole
 * type in one library, and asks first which library the folders join.
 */
export function MoveFoldersFlow({ into }: { into: number }) {
  const go = useGo()
  const search = useRouterState({ select: (s) => s.location.searchStr })
  const asked = parseMoveSearch(search)
  const where = `${into}${search}`
  const libraries = useQuery(libraryFoldersQuery)
  const list = libraries.data?.items ?? NONE
  const target = list.find((l) => l.id === into)
  const live = useEventState()
  const move = useMoveLibraryFolders()
  // A finished move belongs to the address it was made at: another review opened from it starts clean.
  const [finished, setFinished] = useState<Done | null>(null)
  const [refused, setRefused] = useState<{ where: string; refusal: MoveRefusal } | null>(null)
  const done = finished?.where === where ? finished : null
  const refusal = refused?.where === where ? refused.refusal : null

  // Putting a type in one library moves every folder of its other libraries, as the list has them now.
  const choices = asked.combine && target ? combineChoices(target.type, list) : []
  const folders = asked.combine ? choices.find((c) => c.library.id === into)?.folders ?? [] : asked.folders
  const plan = useQuery({
    ...folderMoveQuery(into, folders),
    enabled: !done && libraries.isSuccess && !!target && folders.length > 0,
    // Choosing another library to join asks again. The last answer stays on screen meanwhile, so the
    // choices don't jump; an answer about anything else, such as the move just made, is not shown.
    placeholderData: (previous) => (asked.combine && previous?.library.type === target?.type ? previous : undefined),
  })
  const sources = moveSources(folders, list)
  const type = target?.type ?? 'movie'
  const frame: Frame = { tab: 'libraries', steps: MOVE_STEPS, current: done ? 'moved' : 'review' }

  if (done) return <Moved frame={frame} done={done} target={libraries.dataUpdatedAt > done.at ? target : undefined} libraries={list} />

  // Until the list says which type this is, the task has only its plainest name.
  const crumb = target || !asked.combine ? moveCrumb(type, folders.length, asked.combine) : 'One library'
  const crumbs = settingsCrumbs('libraries', { label: crumb })
  const back = { label: 'Back to Libraries', href: HUB }
  if (libraries.isPending) return <FlowFrame {...frame} crumbs={crumbs} title={crumb} back={back}><LoadingRows rows={3} /></FlowFrame>
  if (!target) {
    return (
      <FlowFrame {...frame} crumbs={crumbs} title={crumb} back={back}>
        <Message tone="info" title={libraries.isError ? 'Couldn’t load the libraries' : 'That library isn’t here'}>
          {libraries.isError ? 'The server didn’t answer. Reload the page to try again. Nothing was moved.' : 'It may have been removed, or its folders moved into another. Nothing was moved. The libraries that are here are on the Libraries page.'}
        </Message>
      </FlowFrame>
    )
  }
  if (folders.length === 0) {
    return (
      <FlowFrame {...frame} crumbs={crumbs} title={crumb} back={back}>
        <Message tone="info" title={asked.combine ? `Your ${type === 'tv' ? 'TV' : 'movie'} folders are in one library already` : 'No folder was chosen to move'}>
          {asked.combine ? `${target.name} holds them all. There is nothing to move.` : 'Choose a folder on the Libraries page: drag it onto a library, or use Move to….'}
        </Message>
      </FlowFrame>
    )
  }

  const paths = plan.data?.folders ?? sources.flatMap((l) => foldersOf(l).filter((f) => folders.includes(f.id)).map((f) => f.path))
  const busy = [target, ...sources].find((l) => live.scans[l.id] ?? l.scan ?? live.matches[l.id] ?? l.match)
  const at = { paths, into: target.name, busy: busy?.name }
  const context = { combine: asked.combine, from: sources, into: { folders: foldersOf(target).length || 1, files: target.fileCount } }
  // While another library is being asked about, the last answer stays on screen, dimmed, and can't be confirmed.
  const stale = plan.isPlaceholderData
  const words = plan.data ? moveWords(plan.data, context) : null
  const said = refusal ?? (plan.isError ? moveRefusal(plan.error, at) : null)
  const together = said && !said.gone ? leftBehind(target, folders, list) : null

  const submit = () => {
    setRefused(null)
    move.mutate({ into, folders }, {
      onSuccess: (result) => setFinished({ where, at: Date.now(), result, from: sources.map((l) => ({ name: l.name })), combine: asked.combine }),
      onError: (error) => {
        const refusal = moveRefusal(error, at)
        if (refusal) setRefused({ where, refusal })
      },
    })
  }
  const retry = () => { if (words) submit(); else { setRefused(null); void plan.refetch() } }

  return (
    <FlowFrame
      {...frame}
      crumbs={crumbs}
      title={words ? <PathText text={words.title} paths={paths} /> : crumb}
      lede={words?.lede}
      back={{ label: words?.cancel ?? back.label, href: HUB }}
      next={words ? { label: words.confirm, onClick: submit, guarded: true, busy: move.isPending, busyLabel: 'Moving…', variant: words.danger ? 'danger' : 'primary', disabled: stale || !!refusal?.gone } : undefined}
    >
      <div className="space-y-5">
        {choices.length > 1 && (
          // Enter on a choice would press the footer's button: the move takes a press of its own.
          <fieldset onKeyDown={(e) => { if (e.key === 'Enter') e.preventDefault() }}>
            <legend className="font-semibold">Which library do the folders join?</legend>
            <p className="mt-0.5 text-sm text-neutral-400">It keeps its name, the rows people arranged on it, and where its requests are sent.</p>
            {choices.map((c) => (
              <Choice
                key={c.library.id}
                name="joins"
                value={String(c.library.id)}
                checked={c.library.id === into}
                onChange={() => go(moveHref(c.library.id, c.folders, true), { replace: true })}
                title={<PathText text={`${c.library.name} · ${folderPaths(c.library)}`} paths={[c.library.path]} />}
              >
                {c.detail}
              </Choice>
            ))}
          </fieldset>
        )}
        {plan.isPending && <div role="status"><span className="sr-only">Working out what changes…</span><LoadingRows rows={2} /></div>}
        {words && (
          <div aria-busy={stale || undefined} className={`space-y-5 ${stale ? 'opacity-50' : ''}`}>
            {words.warning && <Message tone="warn" title={words.warning.title}>{words.warning.body}</Message>}
            {words.cards.map((card) => <ReviewCard key={card.title} title={card.title} intro={card.intro} lines={card.lines} paths={paths} />)}
            {words.note && <p className="text-sm text-neutral-400">{words.note}</p>}
          </div>
        )}
        {said && (
          <RefusalMessage
            refusal={said}
            focus
            actions={
              <>
                {together && <LinkButton small href={moveHref(into, together.folders)}>{togetherWords(together.library, together.folders.length)}</LinkButton>}
                {said.retry && <Button small onClick={retry} busy={move.isPending || plan.isFetching}>Try again</Button>}
                {said.gone && <LinkButton small href={HUB}>Back to Libraries</LinkButton>}
              </>
            }
          />
        )}
      </div>
    </FlowFrame>
  )
}

/** A card of the review: what changes, what goes, what happens to the files. */
function ReviewCard({ title, intro, lines, paths }: { title: string; intro?: string; lines: Line[]; paths: readonly string[] }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="rounded-xl border border-line bg-surface p-5">
      <h3 id={id} className="font-semibold">{title}</h3>
      {intro && <p className="mt-1 text-sm text-neutral-400">{intro}</p>}
      <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
        {lines.map((line, i) => (
          <li key={i}>
            {line.lead && <b className="font-semibold text-neutral-100"><PathText text={line.lead} paths={paths} /></b>}
            {line.lead && line.rest ? ' ' : ''}
            {line.rest}
          </li>
        ))}
      </ul>
    </section>
  )
}

/**
 * Moved: what changed and what happens next. `target` is the library as the
 * list has it since the move; until that list arrives the screen says only
 * what the server's own account of the move does.
 */
function Moved({ frame, done, target, libraries }: { frame: Frame; done: Done; target?: Library; libraries: Library[] }) {
  const words = movedWords(done.result, { combine: done.combine, from: done.from, into: target && { folders: foldersOf(target).length || 1, files: target.fileCount } })
  const still = target ? hubNextStep(libraries) : null
  const next: ReactNode[] = [...words.next]
  if (still?.kind === 'combine') next.push(<>{stillSplitWords(still)} <HrefLink href={combineHref(still.type, libraries)}>Put them in one</HrefLink>.</>)
  return (
    <FlowFrame
      {...frame}
      crumbs={settingsCrumbs('libraries', { label: moveCrumb(done.result.library.type, done.result.folders.length, done.combine) })}
      finished="ok"
      title={<PathText text={words.title} paths={done.result.folders} />}
      lede={words.lede}
      skip={{ label: 'Back to Libraries', href: HUB }}
      next={{ label: words.open, href: browseHref(done.result.library, target ? libraries : NONE) }}
    >
      <Outcome changed={words.changed} next={next} />
    </FlowFrame>
  )
}
