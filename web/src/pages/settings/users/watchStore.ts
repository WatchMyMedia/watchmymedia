import { useSyncExternalStore } from 'react'
import type { LimitCounts, LimitsCheck, LimitsDraft } from '../../../lib/limits'

// What a person can watch, while it is being chosen: the setup's choices
// kept in memory as its steps change address, and the banner a person's page
// shows after a save or a removal. Nothing is written to storage: a reload
// starts the setup again at Folders, and nothing was saved before Review.

export type Setup = {
  /** The person the choices are for. */
  id: number
  /** The limits as they were opened, to tell whether anything was chosen. */
  base: LimitsDraft
  draft: LimitsDraft
  /** Steps Continue has left on this visit. */
  passed: string[]
  /** After Save: what was saved and what it did, for Saved. */
  saved?: { draft: LimitsDraft; visible: LimitCounts; library: LimitCounts; check?: LimitsCheck }
}

export type PersonNotice = { id: number; tone: 'ok' | 'warn'; title: string; text: string }

let setup: Setup | null = null
let notice: PersonNotice | null = null
const listeners = new Set<() => void>()

function emit() {
  for (const l of listeners) l()
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

/** The setup's choices for this person, or null when none are open. */
export function useSetup(id: number) {
  const s = useSyncExternalStore(subscribe, () => setup)
  return s && s.id === id ? s : null
}

/**
 * Opens the setup for a person from their limits as they are (`base`), with
 * `draft` as the choices to start from: a copy of someone else's, or the
 * same. Leaving the setup discards its choices, so opening it starts again.
 */
export function openSetup(id: number, base: LimitsDraft, draft: LimitsDraft = base) {
  setup = { id, base, draft, passed: [] }
  emit()
}

export function changeSetup(id: number, change: Partial<LimitsDraft>) {
  if (!setup || setup.id !== id) return
  setup = { ...setup, draft: { ...setup.draft, ...change } }
  emit()
}

export function passStep(id: number, step: string) {
  if (!setup || setup.id !== id || setup.passed.includes(step)) return
  setup = { ...setup, passed: [...setup.passed, step] }
  emit()
}

export function setupSaved(id: number, saved: NonNullable<Setup['saved']>) {
  if (!setup || setup.id !== id) return
  setup = { ...setup, saved }
  emit()
}

export function closeSetup() {
  setup = null
  emit()
}

export function usePersonNotice(id: number) {
  const n = useSyncExternalStore(subscribe, () => notice)
  return n && n.id === id ? n : null
}

export function notePerson(n: PersonNotice | null) {
  notice = n
  emit()
}
