import { useSyncExternalStore } from 'react'

// Add a passkey's progress, kept in memory while its steps change address.
// Nothing is written to storage, so a reload after the passkey is saved
// forgets it was made: the flow opens again at Create it while the ten
// minutes since checking it's you last, or at Check it's you after them.
// The passkey itself is saved, and Account & devices lists it.

export type MadePasskey = { id: string; name: string; synced: boolean; site: string }

type State = { made: MadePasskey | null; named: boolean }

let state: State = { made: null, named: false }
const listeners = new Set<() => void>()

function set(next: State) {
  state = next
  for (const l of listeners) l()
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

export function useAddPasskey() {
  return useSyncExternalStore(subscribe, () => state)
}

/** The passkey is saved: the flow can only show Name it and Added now. */
export function noteMade(made: MadePasskey) {
  set({ made, named: false })
}

/** Name it is done, with the new name when it changed. */
export function noteNamed(name?: string) {
  set({ made: state.made && name ? { ...state.made, name } : state.made, named: true })
}

/** A finished or left flow: Add a passkey starts again at its first step. */
export function clearAddPasskey() {
  if (state.made || state.named) set({ made: null, named: false })
}
