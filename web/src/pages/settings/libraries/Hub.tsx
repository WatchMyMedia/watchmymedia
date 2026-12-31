import { useId, useRef, useState, type DragEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { healthQuery } from '../../../api/queries'
import { libraryFoldersQuery } from '../../../api/libraryAdmin'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import { useEventState } from '../../../api/events'
import { MoreMenu, type MoreItem } from '../../../components/MoreMenu'
import { Card, HrefLink, HubPage, ItemRow, LoadingRows, Message, NextStep, Pill, SaveNote, Section, Switch, fieldInput } from '../../../components/settings/Frame'
import { useGo, useInstantSave, useMedia } from '../../../components/settings/hooks'
import { libraryState, nextScanIn, scanIntervalOptions, sortingSaved } from '../../../lib/librariesSettings'
import {
  combineHref,
  combineStepWords,
  dropHint,
  dropKind,
  folderLine,
  foldersOf,
  heldWords,
  hubNextStep,
  inTopBar,
  librariesByType,
  libraryLine,
  moveHref,
  moveTargets,
} from '../../../lib/libraryFolders'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { GripIcon, LinkButton, MatchingOff } from './parts'
import { NetworkSignIns } from './ShareSignIn'
import { useFlash } from './flash'
import type { components } from '../../../api/schema'
import { Icon, PageChevron } from '../../../components/Icon'

type Library = components['schemas']['Library']
type Folder = components['schemas']['LibraryFolder']

/** The folder held over the page, and the library it is in. */
type Held = { folder: Folder; from: Library }

const NONE: Library[] = []

/**
 * The Libraries hub: the one next step, then every folder under its
 * library, under Movies and TV Shows. A folder moves to another library by
 * Move to… or, on wide screens, by dragging it there; either opens the
 * review, and nothing moves before it is confirmed there.
 */
export function LibrariesHub() {
  const libraries = useQuery(libraryFoldersQuery)
  const health = useQuery(healthQuery)
  const [flash, dismiss] = useFlash(settingsHref('libraries'))
  // Dragging needs a pointer and room: below the md width Move to… is the way.
  const wide = useMedia('(min-width: 768px)')
  const [held, setHeld] = useState<Held | null>(null)
  // The library the held folder is over. Letting go, anywhere, clears both.
  const [over, setOver] = useState<number | null>(null)
  const hold = (next: Held | null) => {
    setHeld(next)
    if (!next) setOver(null)
  }
  const list = libraries.data?.items ?? NONE
  const step = libraries.data ? hubNextStep(list) : null
  const tmdbOff = health.data ? !health.data.tmdbConfigured : false
  const movable = list.length > 1

  const banner = (
    <>
      {flash && <Message tone={flash.tone} title={flash.title} actions={<button type="button" onClick={dismiss} className="min-h-[32px] text-sm text-neutral-400 underline hover:text-neutral-100">Dismiss</button>}>{flash.text}</Message>}
      {libraries.isError && <Message tone="err" title="Couldn’t load the libraries">The server didn’t answer. Reload the page to try again.</Message>}
      {tmdbOff && list.length > 0 && <MatchingOff />}
    </>
  )

  return (
    <HubPage
      crumbs={settingsCrumbs('libraries')}
      title="Libraries"
      lede="Movies and TV Shows, and the folders on the server that fill them."
      actions={<LinkButton href={settingsHref('libraries', 'add')} small setting="add-folder"><Icon name="plus" size={16} />Add a folder</LinkButton>}
      banner={flash || libraries.isError || (tmdbOff && list.length > 0) ? banner : undefined}
    >
      {step?.kind === 'combine' && <CombineStep step={step} href={combineHref(step.type, list)} />}
      {step?.kind === 'unmatched' && (
        <NextStep
          title={`${step.library.unmatchedCount.toLocaleString()} file${step.library.unmatchedCount === 1 ? '' : 's'} in ${step.library.name} couldn’t be matched`}
          action={<LinkButton variant="primary" href={settingsHref('libraries', step.library.id, 'unmatched')}>Review {step.library.unmatchedCount.toLocaleString()} unmatched</LinkButton>}
        >
          They play, but have no poster or {step.library.type === 'tv' ? 'episode' : 'movie'} details until you say what they are.
        </NextStep>
      )}
      {step?.kind === 'first' && (
        <NextStep title="Add your first library" action={<LinkButton variant="primary" href={settingsHref('libraries', 'add')}>Add a library</LinkButton>}>
          Choose a folder on the server that holds your movies or shows. It’s scanned and matched to TMDB as soon as it’s added.
        </NextStep>
      )}
      {movable && (
        <div className="hidden text-sm md:block">
          <p role="status" className={held ? 'font-semibold text-neutral-100' : 'sr-only'}>{held ? heldWords(held.folder.path) : ''}</p>
          {!held && (
            <p className="flex items-center gap-2 text-neutral-400">
              <GripIcon className="text-neutral-500" />
              Drag a folder onto another library to move it there, or use Move to…. Nothing moves until you have seen what changes.
            </p>
          )}
        </div>
      )}
      {libraries.isPending ? (
        <LoadingRows rows={2} />
      ) : librariesByType(list).map((group) => (
        <Section key={group.type} title={group.label}>
          <div className="space-y-3">
            {group.libraries.map((lib) => (
              <LibraryGroup key={lib.id} lib={lib} libraries={list} held={held} onHold={hold} over={over === lib.id} onOver={(on) => setOver((now) => (on ? lib.id : now === lib.id ? null : now))} draggable={wide && movable} />
            ))}
          </div>
        </Section>
      ))}
      <ScanSchedule />
      <SortingSection />
      <NetworkSignIns />
    </HubPage>
  )
}

/** A type that is in several libraries: only its first can be browsed, so putting it in one comes before anything else. */
function CombineStep({ step, href }: { step: Extract<ReturnType<typeof hubNextStep>, { kind: 'combine' }>; href: string }) {
  const words = combineStepWords(step)
  return (
    <NextStep title={words.title} action={<LinkButton variant="primary" href={href}>{words.action}</LinkButton>}>
      <p>{words.body}</p>
      {words.next && <p className="mt-2">{words.next}</p>}
    </NextStep>
  )
}

/**
 * A library with its folders. While a folder of another library is held it
 * is a place to drop it: outlined, and saying what the drop would do, in gold
 * for its own type and more quietly for the other, where the files would be
 * read again.
 */
function LibraryGroup({ lib, libraries, held, onHold, over, onOver, draggable }: {
  lib: Library
  libraries: Library[]
  held: Held | null
  onHold: (held: Held | null) => void
  over: boolean
  onOver: (over: boolean) => void
  draggable: boolean
}) {
  const id = useId()
  const go = useGo()
  const live = useEventState()
  // True from a drag's start to its end, however it ends.
  const dragging = useRef(false)
  const state = libraryState(lib, { scan: live.scans[lib.id], match: live.matches[lib.id], lastScan: live.lastScan[lib.id] })
  const kind = held ? dropKind(held.from, lib) : null
  const targets = moveTargets(lib, libraries)
  const menu = (folder: Folder): MoreItem[] => [
    ...targets.same.map((t) => ({ id: String(t.library.id), label: t.library.name, detail: t.detail, onSelect: () => go(moveHref(t.library.id, [folder.id])) })),
    ...targets.other.map((t) => ({ id: String(t.library.id), label: t.library.name, detail: t.detail, detailMono: true, group: targets.otherHeading, onSelect: () => go(moveHref(t.library.id, [folder.id])) })),
  ]
  const outline = kind === 'same'
    ? `border-dashed border-accent ${over ? 'bg-accent/[0.06]' : 'bg-surface'}`
    : kind === 'other'
      ? `border-dashed border-line-3 ${over ? 'bg-surface-2' : 'bg-surface'}`
      : 'border-line bg-surface'
  const drop = kind && held ? {
    onDragOver: (e: DragEvent) => { e.preventDefault(); e.dataTransfer.dropEffect = 'move'; if (!over) onOver(true) },
    onDragLeave: (e: DragEvent) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) onOver(false) },
    onDrop: (e: DragEvent) => {
      e.preventDefault()
      onHold(null)
      go(moveHref(lib.id, [held.folder.id]))
    },
  } : {}

  return (
    <section aria-labelledby={id} {...drop} className={`rounded-xl border ${outline}`}>
      <div className="flex items-start gap-x-3 px-5 py-3.5">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h4 id={id} className="min-w-0 font-semibold break-words">{lib.name}</h4>
            <Pill tone={state.tone}>{state.label}</Pill>
            {!inTopBar(lib, libraries) && <Pill tone="warn">Not in the top bar</Pill>}
          </div>
          <p className={`mt-0.5 text-sm [overflow-wrap:anywhere] ${kind ? 'text-neutral-200' : 'text-neutral-400'}`}>
            {kind && held ? dropHint(held.folder.path, held.from, lib) : libraryLine(lib, libraries)}
          </p>
        </div>
        <HrefLink href={settingsHref('libraries', lib.id)} aria-label={`Manage ${lib.name}, ${lib.path}`} className="inline-flex min-h-[44px] shrink-0 items-center rounded-md px-2 text-sm text-neutral-300 hover:bg-surface-2 hover:text-neutral-100">
          Manage
          <PageChevron />
        </HrefLink>
      </div>
      <ul className="divide-y divide-line border-t border-line">
        {foldersOf(lib).map((folder) => {
          const line = folderLine(folder)
          const moving = held?.folder.id === folder.id
          return (
            <li key={folder.id} className={`flex items-center gap-3 py-2.5 pr-5 ${draggable ? 'pl-2' : 'pl-5'} ${moving ? 'opacity-50' : ''}`}>
              {/* The handle is for a pointer only: Move to… does the same with the keyboard and a screen reader. */}
              <span
                aria-hidden="true"
                draggable={draggable}
                onDragStart={(e) => {
                  e.dataTransfer.effectAllowed = 'move'
                  e.dataTransfer.setData('text/plain', folder.path)
                  const row = e.currentTarget.closest('li')
                  if (row) e.dataTransfer.setDragImage(row, 16, 22)
                  // After this frame: a page that changes under the pointer as a drag starts can end the drag.
                  // A drag that has ended by then holds nothing.
                  dragging.current = true
                  requestAnimationFrame(() => { if (dragging.current) onHold({ folder, from: lib }) })
                }}
                onDragEnd={() => { dragging.current = false; onHold(null) }}
                className={draggable ? 'grid h-11 w-7 shrink-0 cursor-grab place-items-center rounded text-neutral-500 hover:text-neutral-200 active:cursor-grabbing' : 'hidden'}
              >
                <GripIcon />
              </span>
              <div className="min-w-0 flex-1">
                <p className="font-mono text-sm [overflow-wrap:anywhere]">{folder.path}</p>
                <p className={`mt-0.5 text-sm ${line.unreachable && !moving ? 'text-red-300' : 'text-neutral-400'}`}>{moving ? 'Being moved' : line.text}</p>
              </div>
              <MoreMenu
                text="Move to…"
                label={`Move ${folder.path} to another library`}
                heading={`Move ${folder.path} to`}
                note="Choosing one opens what will change. Nothing moves yet."
                align="right"
                items={menu(folder)}
              />
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** How often every folder is read in full: a choice, so it saves at once. */
function ScanSchedule() {
  const id = useId()
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const save = useInstantSave<number>()
  const value = settings.data?.scanIntervalMinutes
  return (
    <Section title="Scanning" setting="scan">
      <Card>
        <ItemRow
          title={<label htmlFor={id}>Scan every folder</label>}
          detail="Changes in the folders are also noticed within a minute. This scan finds the rest: network shares written to by other computers, and folders past the system’s limit on watches. Each scan reads every folder, which can wake sleeping drives."
          control={
            <select
              id={id}
              value={save.shown(value ?? 15)}
              disabled={!settings.data || save.state.status === 'saving'}
              onChange={(e) => {
                const minutes = Number(e.target.value)
                void save.run(() => update.mutateAsync({ scanIntervalMinutes: minutes }), `The next scan is in ${nextScanIn(minutes)}.`, { value: minutes })
              }}
              className={`${fieldInput} min-w-[11rem] px-2 sm:w-auto`}
            >
              {scanIntervalOptions(value).map(([m, l]) => <option key={m} value={m}>{l}</option>)}
            </select>
          }
        >
          <div className="mt-1.5"><SaveNote state={save.state} /></div>
        </ItemRow>
      </Card>
    </Section>
  )
}

/** Leave out The, A and An: how every library sorts titles by name, for everyone. A switch, so it saves at once. */
function SortingSection() {
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const save = useInstantSave<boolean>()
  const on = save.shown(settings.data?.sortSkipArticles !== false)
  return (
    <Section title="Sorting" setting="sorting">
      <Card>
        <ItemRow
          title="Leave out The, A and An"
          detail="On, The Matrix is listed under M. Off, under T. Applies to every library, for everyone."
          control={<Switch label="Leave out The, A and An" checked={on} disabled={!settings.data || save.state.status === 'saving'}
            onChange={(next) => void save.run(() => update.mutateAsync({ sortSkipArticles: next }), sortingSaved(next), { value: next })} />}
        >
          <div className="mt-1.5"><SaveNote state={save.state} /></div>
        </ItemRow>
      </Card>
    </Section>
  )
}
