import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent } from 'react'
import { visibleConfirmationError } from '../../api/withConfirm'
import { IDLE, allSaved, runAfter, saveDrafts, type DraftView, type Run, type Saved } from '../../lib/saveBar'
import { errorText } from './hooks'

// The drafts open on the Settings page in view, and the one way they are
// saved. A page declares a draft with `useDraft`; the save bar, the leave
// check, Ctrl+S and Enter all act on this list, so no page draws or wires
// any of them itself. The words and the rules are `lib/saveBar.ts`.

/** A way out of a problem only a choice settles: drop the draft, or save it another way. */
export type DraftFix = { label: string; guarded?: boolean } & ({ discard: true } | { save: () => Promise<Saved> | Saved })

export type DraftOptions = {
  /** What the bar calls it: "Server name". */
  name: string
  /** Whether it differs from what is saved. */
  dirty: boolean
  /**
   * Sends it, and resolves once it is saved, by when the page shows what was
   * saved. Rejects when it is refused. Answers `false` when nothing was sent
   * and the page itself now says why, and `{ said }` to say what this save
   * did in place of `saved`; with `read`, the bar keeps that until Got it.
   */
  save: () => Promise<Saved> | Saved
  /** Puts back what is saved. */
  discard: () => void
  /** Why Save can't be pressed yet. The mistake itself is under its field. */
  invalid?: string | false | null
  /** Away from home, the save asks for the password. */
  guarded?: boolean
  /** Its own word for Save, used while it is the only draft open. */
  saveLabel?: string
  /** What a save did, in a sentence, for the bar and the line beside the field. */
  saved?: string
  /** Something only a choice settles, with the ways out as the bar's buttons. */
  problem?: { why: string; fixes: DraftFix[] } | false | null
  /** The bar's line for a refusal the page words itself. Null says nothing, as a cancelled password dialog does; nothing returned leaves it to the usual words. */
  why?: (error: unknown) => string | null | undefined
}

type Entry = {
  get: () => DraftOptions
  view: DraftView
  key: string
  /** Saved a moment ago: not open, whatever the page's last drawing says, until the page has caught up. */
  settled: boolean
  setSaved: (said: string | null) => void
}

const entries: Entry[] = []
let run: Run = IDLE
let state: { drafts: DraftView[]; run: Run } = { drafts: [], run }
const listeners = new Set<() => void>()

function emit() {
  state = { drafts: entries.map((e) => e.view), run }
  for (const listener of listeners) listener()
}

function viewOf(o: DraftOptions, settled: boolean): DraftView {
  return {
    name: o.name,
    dirty: o.dirty && !settled,
    invalid: o.invalid || undefined,
    guarded: o.guarded || undefined,
    saveLabel: o.saveLabel,
    problem: o.problem ? { why: o.problem.why, fixes: o.problem.fixes.map((f) => ({ label: f.label, guarded: f.guarded })) } : undefined,
  }
}

/** Takes a draft's latest drawing into the list. */
function sync(e: Entry) {
  const o = e.get()
  if (!o.dirty) e.settled = false
  const view = viewOf(o, e.settled)
  const key = JSON.stringify(view)
  if (key === e.key) return
  const opened = view.dirty && !e.view.dirty
  e.view = view
  e.key = key
  if (opened) {
    // A change after a save ends Saved at once, in the bar and beside the field.
    e.setSaved(null)
    if (run.status === 'saved') run = IDLE
  }
  // A refusal whose draft was put back by hand has nothing left to say.
  if (run.status === 'failed' && !entries.some((x) => x.view.dirty)) run = IDLE
  emit()
}

const refusal = (error: unknown) => (visibleConfirmationError(error) ? errorText(error) : null)

async function runSaves(jobs: { entry: Entry; save: () => Promise<Saved> | Saved }[]): Promise<boolean> {
  if (run.status === 'saving') return false
  if (!jobs.length) return true
  if (jobs.some((j) => j.entry.view.invalid)) return false
  run = { status: 'saving', names: jobs.map((j) => j.entry.view.name), saveLabel: jobs.length === 1 ? jobs[0].entry.view.saveLabel : undefined }
  emit()
  const outcome = await saveDrafts(
    jobs.map((j) => ({ ...j, name: j.entry.view.name, said: j.entry.get().saved })),
    async (job) => {
      const answer = await job.save()
      if (answer !== false) {
        const e = job.entry
        e.settled = true
        e.view = viewOf(e.get(), true)
        e.key = JSON.stringify(e.view)
        e.setSaved(answer?.said ?? job.said ?? '')
      }
      return answer
    },
    (error, job) => {
      const own = job.entry.get().why?.(error)
      return own === undefined ? refusal(error) : own
    },
  )
  run = runAfter(outcome)
  emit()
  return allSaved(outcome)
}

const open = () => entries.filter((e) => e.view.dirty)

/** Saves every open draft, in the page's order. True when all of them saved. */
export function saveAll(): Promise<boolean> {
  return runSaves(open().map((entry) => ({ entry, save: () => entry.get().save() })))
}

/** Puts every open draft back to what is saved. */
export function discardAll() {
  if (run.status === 'saving') return
  for (const e of open()) e.get().discard()
  run = IDLE
  emit()
}

/** Takes one of a problem's ways out, by its place among the bar's buttons. */
export function takeFix(index: number): Promise<boolean> | void {
  const [entry] = open()
  const problem = entry?.get().problem
  const fix = problem ? problem.fixes[index] : undefined
  if (!entry || !fix) return
  if ('discard' in fix) return discardAll()
  return runSaves([{ entry, save: fix.save }])
}

/** Ends Saved: Got it, or its time is up. */
export function dismissSaved() {
  if (run.status !== 'saved') return
  run = IDLE
  emit()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}
const read = () => state

/** The drafts on the page in view and what the last save did, for whatever draws the bar. */
export function useDrafts() {
  return useSyncExternalStore(subscribe, read, read)
}

/**
 * A page's one call for a draft: its name, whether it differs from what is
 * saved, and how to save and discard it. The bar, the leave check and the
 * keys come from the frame. `saved` is the sentence of its last save, for
 * `SavedLine`, until it is changed again; null before.
 */
export function useDraft(options: DraftOptions) {
  const [saved, setSaved] = useState<string | null>(null)
  const latest = useRef(options)
  const entry = useRef<Entry | null>(null)
  useEffect(() => {
    latest.current = options
    if (entry.current) sync(entry.current)
  })
  useEffect(() => {
    const view = viewOf(latest.current, false)
    const e: Entry = { get: () => latest.current, view, key: JSON.stringify(view), settled: false, setSaved }
    entry.current = e
    entries.push(e)
    emit()
    return () => {
      entry.current = null
      entries.splice(entries.indexOf(e), 1)
      if (run.status === 'failed' && !entries.some((x) => x.view.dirty)) run = IDLE
      emit()
    }
  }, [])
  return { saved: options.dirty ? null : saved }
}

export type Draft = ReturnType<typeof useDraft>

/** Enter in a one-line field of a draft saves, as a form does. */
export function saveOnEnter(e: KeyboardEvent<HTMLInputElement>) {
  if (e.key !== 'Enter' || e.nativeEvent.isComposing || e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return
  e.preventDefault()
  void saveAll()
}
