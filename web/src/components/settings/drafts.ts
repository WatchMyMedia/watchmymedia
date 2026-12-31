import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent } from 'react'
import { visibleConfirmationError } from '../../api/withConfirm'
import { IDLE, allSaved, cantSave, runAfter, saveDrafts, type DraftView, type Run, type Saved } from '../../lib/saveBar'
import { refusalText } from './hooks'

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
  /** The bar's line for a refusal the page words itself. Null says nothing, as a canceled password dialog does; nothing returned leaves it to the usual words. */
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
  prune()
  emit()
}

const open = () => entries.filter((e) => e.view.dirty)

/**
 * A refusal is kept only for a draft that is still open. One put back by
 * hand, or whose page has gone, has nothing left to say, and would otherwise
 * come back with the next change, long after.
 */
function prune() {
  if (run.status !== 'failed') return
  const names = new Set(open().map((e) => e.view.name))
  const failed = run.failed.filter((f) => names.has(f.name))
  if (!failed.length) run = IDLE
  else if (failed.length !== run.failed.length) run = { ...run, failed }
}

const refusal = (error: unknown) => (visibleConfirmationError(error) ? refusalText(error) : null)

/** The save on its way, if one is. */
let running: Promise<boolean> | null = null
/** The drafts the last save was for. */
let ran: Entry[] = []

function runSaves(jobs: { entry: Entry; save: () => Promise<Saved> | Saved }[]): Promise<boolean> {
  if (running) return running
  if (!jobs.length) return Promise.resolve(true)
  if (jobs.some((j) => j.entry.view.invalid)) return Promise.resolve(false)
  const going = (async () => {
    run = { status: 'saving', names: jobs.map((j) => j.entry.view.name), saveLabel: jobs.length === 1 ? jobs[0].entry.view.saveLabel : undefined }
    emit()
    try {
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
      // The result is said to the page it was saved on, while something draws the bar. One that arrives after
      // its page has gone, or after Settings was left, is nobody's: kept, it would greet the next visit.
      const gone = !listeners.size || jobs.some((j) => !entries.includes(j.entry))
      run = gone ? IDLE : runAfter(outcome)
      ran = jobs.map((j) => j.entry)
      // A change made meanwhile comes first. Saved would wait behind it and show up when that change is undone.
      if (run.status === 'saved' && open().length) run = IDLE
      prune()
      return allSaved(outcome)
    } catch (error) {
      // A page's own code threw where it shouldn't. The bar doesn't stay on Saving… for it, and the error is still reported.
      run = IDLE
      queueMicrotask(() => { throw error })
      return false
    } finally {
      running = null
      emit()
    }
  })()
  running = going
  return going
}

/**
 * Saves every open draft, in the page's order. True when all of them saved.
 * A save already on its way counts: this waits for it, then sends whatever
 * is still open. Nothing is sent while a field has a mistake, or while a
 * draft needs one of its ways out chosen.
 */
export async function saveAll(): Promise<boolean> {
  if (running && !(await running)) return false
  if (cantSave(entries.map((e) => e.view))) return false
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

/** Ends whatever the last save left to say, as Settings is left. A save still on its way ends itself. */
export function forgetRun() {
  if (run.status === 'saving' || run.status === 'idle') return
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
      prune()
      // Saved is said on the page that was saved, and goes with it. News that waits for Got it stays for the
      // rest of Settings: after Save and leave, the bar is the only place left to read it.
      if (run.status === 'saved' && !run.read && ran.includes(e)) run = IDLE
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
