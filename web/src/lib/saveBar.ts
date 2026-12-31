// The save bar's rules, without React: which drafts are open, what the bar
// says about them in each state, which buttons it holds, the order a save
// goes in and what is left after a refusal. One bar serves every Settings
// page, so the words and the conditions are written here once.

/** A draft a page declares, as the bar reads it. */
export type DraftView = {
  /** What the draft is called: "Server name". */
  name: string
  /** Differs from what is saved. */
  dirty: boolean
  /** Why Save can't be pressed yet: "Fix the address first." */
  invalid?: string
  /** Away from home, its save asks for the password. */
  guarded?: boolean
  /** Its own word for Save, used while it is the only draft open. */
  saveLabel?: string
  /** Something only a choice settles: someone else changed it meanwhile. Its fixes are the bar's buttons. */
  problem?: { why: string; fixes: { label: string; guarded?: boolean }[] }
}

/** What the last press of Save did. */
export type Run =
  | { status: 'idle' }
  | { status: 'saving'; names: string[]; saveLabel?: string }
  | { status: 'saved'; said?: string; read?: boolean }
  | { status: 'failed'; saved: string[]; failed: { name: string; why: string }[] }

export const IDLE: Run = { status: 'idle' }

export type BarAct = 'discard' | 'save' | 'retry' | 'got-it' | { fix: number }

export type BarButton = { act: BarAct; label: string; primary?: boolean; disabled?: boolean; busy?: boolean; guarded?: boolean }

export type Bar = {
  /** Waiting to be saved, saved, or not saved. */
  tone: 'waiting' | 'ok' | 'err'
  /** "Unsaved changes", "Saving…", "Saved", "Not saved". */
  head: string
  /** What the head is about: the drafts by name, or what the save did, or why it failed. */
  what?: string
  /** The head at phone width when it differs: "2 unsaved changes", which stands for `head` and `what`. */
  short?: string
  /** Why Save is off. */
  why?: string
  busy?: boolean
  /** A button here asks for the password away from home. */
  guarded: boolean
  buttons: BarButton[]
  /** Ctrl+S and Enter have something to do. */
  canSave: boolean
  /** What a screen reader hears, politely. A refusal is an alert of its own. */
  announce?: string
}

/** "A", "A and B", "A, B and C". */
export function listNames(names: string[]): string {
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

const UNSAVED = 'Unsaved changes'
const HEARD = `${UNSAVED}. Save and Discard are at the end of the page.`

/** The bar for these drafts after this run, or null when there is nothing to say. */
/** Why the open drafts can't be sent as they are: a mistake in a field, or a draft that needs one of its ways out chosen. */
export function cantSave(drafts: DraftView[]): string | undefined {
  const open = drafts.filter((d) => d.dirty)
  return open.find((d) => d.invalid)?.invalid ?? open.find((d) => d.problem)?.problem?.why
}

export function saveBar(drafts: DraftView[], run: Run): Bar | null {
  const open = drafts.filter((d) => d.dirty)
  const names = open.map((d) => d.name)
  const guarded = open.some((d) => d.guarded)
  const saveLabel = (open.length === 1 && open[0].saveLabel) || 'Save'

  if (run.status === 'saving') {
    const label = run.saveLabel ?? 'Save'
    return {
      tone: 'waiting', head: 'Saving…', what: listNames(run.names), busy: true, guarded: false, canSave: false, announce: 'Saving…',
      buttons: [{ act: 'discard', label: 'Discard', disabled: true }, { act: 'save', label, primary: true, busy: true, disabled: true }],
    }
  }

  if (open.length === 0) {
    if (run.status !== 'saved') return null
    return {
      tone: 'ok', head: 'Saved', what: run.said, guarded: false, canSave: false, announce: run.said ? `Saved. ${run.said}` : 'Saved.',
      buttons: run.read ? [{ act: 'got-it', label: 'Got it' }] : [],
    }
  }

  const unsaved = (why?: string): Bar => ({
    tone: 'waiting', head: UNSAVED, what: listNames(names), short: open.length > 1 ? `${open.length} unsaved changes` : undefined, why, guarded, canSave: !why, announce: HEARD,
    buttons: [{ act: 'discard', label: 'Discard' }, { act: 'save', label: saveLabel, primary: true, disabled: !!why, guarded }],
  })

  // A mistake under a field comes first: nothing can be sent until it is fixed.
  const invalid = open.find((d) => d.invalid)?.invalid
  if (invalid) return unsaved(invalid)

  const failed = run.status === 'failed' ? run.failed.filter((f) => names.includes(f.name)) : []
  const savedNames = run.status === 'failed' ? run.saved : []
  const head = savedNames.length ? `Saved ${listNames(savedNames)}.` : 'Not saved'

  const problem = open.find((d) => d.problem)
  if (problem?.problem) {
    const { why, fixes } = problem.problem
    // The fix is the bar's buttons while its draft is the only one open; with others open, Try again saves the rest too.
    const buttons: BarButton[] = open.length === 1 && fixes.length
      ? fixes.map((f, i) => ({ act: { fix: i }, label: f.label, guarded: f.guarded }))
      : [{ act: 'discard', label: 'Discard' }, { act: 'retry', label: 'Try again', primary: true, guarded }]
    return { tone: 'err', head, what: why, guarded: buttons.some((b) => b.guarded), buttons, canSave: false }
  }

  if (failed.length) {
    // With everything refused, the reason alone; with some saved, or several refused, each by name.
    const alone = failed.length === 1 && !savedNames.length && open.length === 1
    const what = alone ? failed[0].why : failed.map((f) => `${f.name} wasn’t saved. ${f.why}`).join(' ')
    return {
      tone: 'err', head, what, guarded, canSave: true,
      buttons: [{ act: 'discard', label: 'Discard' }, { act: 'retry', label: 'Try again', primary: true, guarded }],
    }
  }

  return unsaved()
}

/** The leave check on a page with drafts: what it asks. */
export function leaveWords(names: string[]) {
  return { title: 'Leave without saving?', body: `Your changes to ${listNames(names)} aren’t saved.` }
}

/**
 * What a draft's save may answer: nothing (saved), what the change did, or
 * `false` when nothing was sent and the page itself now says why (a mistake
 * shown under its field).
 */
export type Saved = void | undefined | false | { said?: string; read?: boolean }

export type SaveOutcome = {
  saved: { name: string; said?: string; read?: boolean }[]
  failed: { name: string; why: string }[]
  /** A draft stopped the run without a word: a mistake the page shows, or a password dialog that was canceled. */
  stopped: boolean
}

/**
 * Saves each draft in order. One that is refused is kept and named, and the
 * rest still go. One that stops without a word (its `why` is null: the
 * password dialog was canceled) ends the run there, so the dialog isn't
 * opened again for the next.
 */
export async function saveDrafts<D extends { name: string; said?: string }>(
  drafts: D[],
  save: (draft: D) => Promise<Saved> | Saved,
  why: (error: unknown, draft: D) => string | null,
): Promise<SaveOutcome> {
  const out: SaveOutcome = { saved: [], failed: [], stopped: false }
  for (const draft of drafts) {
    try {
      const answer = await save(draft)
      if (answer === false) { out.stopped = true; break }
      out.saved.push({ name: draft.name, said: answer?.said ?? draft.said, read: answer?.read })
    } catch (error) {
      const reason = why(error, draft)
      if (reason === null) { out.stopped = true; break }
      out.failed.push({ name: draft.name, why: reason })
    }
  }
  return out
}

/** What the bar holds once a run has ended. */
export function runAfter(outcome: SaveOutcome): Run {
  if (outcome.failed.length) return { status: 'failed', saved: outcome.saved.map((s) => s.name), failed: outcome.failed }
  if (outcome.stopped || !outcome.saved.length) return IDLE
  // Something to read wins the bar, since it stays until Got it.
  const read = outcome.saved.find((s) => s.read)
  if (read) return { status: 'saved', said: read.said, read: true }
  return { status: 'saved', said: outcome.saved.length === 1 ? outcome.saved[0].said : `${listNames(outcome.saved.map((s) => s.name))}.` }
}

/** Whether a run saved everything it was asked to: Save and leave leaves only then. */
export function allSaved(outcome: SaveOutcome) {
  return !outcome.failed.length && !outcome.stopped
}

/** How long Saved stays in the bar when there is nothing to read. */
export const SAVED_MS = 5000
