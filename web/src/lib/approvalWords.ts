import type { ApprovalOutcome } from '../api/approvalEnded'

// The words for a machine asking to join and how its approval ended. They
// are apart from lib/workers.ts, which re-exports them, because the
// sign-in card says how an approval ended and is in the app's first
// bundle, which the rest of the workers' words stay out of.

/** What kind of machine asked, from how it was installed, else its system. */
export type MachineKind = 'mac' | 'pc' | 'linux' | 'docker' | 'other'

export function machineKind(install?: string, os?: string): MachineKind {
  switch (install) {
    case 'macos-app': return 'mac'
    case 'windows-app':
    case 'windows-service': return 'pc'
    case 'deb':
    case 'rpm': return 'linux'
    case 'docker': return 'docker'
  }
  switch (os?.toLowerCase()) {
    case 'darwin':
    case 'macos': return 'mac'
    case 'windows': return 'pc'
    case 'linux': return 'linux'
  }
  return 'other'
}

/** The app's own installs: approved by signing in on the machine, and set up in its Settings there too. */
export function isApp(install?: string): boolean {
  return install === 'macos-app' || install === 'windows-app' || install === 'windows-service'
}

/** A machine asking or joined, as the words name it. */
export type Named = { name: string; install?: string; system?: { os?: string } }

/**
 * "Mac" or "PC" for a machine the WatchMyMedia app runs on, by how it was
 * installed; null for any other, whatever it is called.
 */
export function appMachine(r: Pick<Named, 'install'>): 'Mac' | 'PC' | null {
  if (!isApp(r.install)) return null
  return machineKind(r.install) === 'mac' ? 'Mac' : 'PC'
}

/**
 * "the Mac", "the PC", "nas-box": what the approval's words call the
 * machine, on a page its own app opened. Never "this Mac": the app opens
 * the page on the machine asking, but its link can be opened anywhere.
 */
export function theMachine(r: Named): string {
  const app = appMachine(r)
  return app ? `the ${app}` : r.name
}

/** The machine at the start of a sentence: "The Mac", or its name as it is ("the den" stays so). */
export function machineAtStart(r: Named): string {
  const app = appMachine(r)
  return app ? `The ${app}` : r.name
}

/** Once approved: what happens now, said where it was approved. */
export function approvedWords(r: Named, fromApp = false): { title: string; lede: string } {
  const app = appMachine(r)
  const tests = 'It tests what it converts with, about a minute, then takes plays.'
  return {
    title: `${r.name} is approved`,
    lede: [app ? `The ${app} moves on by itself.` : '', tests, fromApp ? 'You can close this tab.' : app ? '' : 'Its page says how the test went.'].filter(Boolean).join(' '),
  }
}

/**
 * The approval page left with Not now, for an app that opened it: the
 * request stays, so it can still be approved on Transcoding. Without the
 * request (gone, or unreadable), only that nothing was approved.
 */
export function notApprovedWords(r?: { name: string }): { title: string; lede: string } {
  const back = 'If the WatchMyMedia app didn’t come back by itself, switch to it. You can close this tab.'
  if (!r) return { title: 'Nothing was approved', lede: back }
  return { title: `${r.name} wasn’t approved`, lede: `Its request stays on the Transcoding page for 10 minutes from when it asked, and can be approved there. ${back}` }
}

/** Once turned away. */
export function turnedAwayWords(r: { name: string }): { title: string; lede: string } {
  return { title: `${r.name} was turned away`, lede: 'It can’t ask again for a day. Nothing was made for it.' }
}

/** A request that isn't there any more: it ran out, or someone answered it. A link that names none was cut short. */
export function requestGoneWords(named: boolean): { title: string; body: string } {
  if (!named) {
    return {
      title: 'This link names no machine',
      body: 'The app that opened it names one. The machines asking now are on the Transcoding page.',
    }
  }
  return {
    title: 'That machine is no longer asking',
    body: 'A request goes away after 10 minutes, or once someone approves it or turns it away. If the machine still shows a code, it has asked again: approve that one on the Transcoding page.',
  }
}

/**
 * The sign-in made to approve a request ended with it before the page
 * could say how, and the server doesn't say how: it was approving it as
 * the sign-in ended, or has forgotten. Transcoding says.
 */
export const APPROVAL_SIGN_IN_ENDED = {
  title: 'This sign-in has ended',
  lede: 'It was only for approving a machine, so it ended when the machine’s request did. Transcoding says how it went.',
}

/**
 * How a request ended, as the server tells the browser whose sign-in for
 * it ended with it: approved, as the worker the server names (else the
 * machine as the page last showed it, else "The machine"); turned away;
 * gone (withdrawn, asked again, run out or removed); waiting, when only
 * the sign-in ended, so the machine wasn't approved and is still asking;
 * or without an outcome, that the sign-in has ended. `ok` only once
 * approved.
 */
export function approvalEndedWords(outcome: ApprovalOutcome | undefined, machine: Named | undefined, fromApp = false):
  { tone: 'ok' | 'partial'; title: string; lede: string } {
  const named = { ...machine, name: machine?.name ?? 'The machine' }
  switch (outcome?.state) {
    case 'approved': return { tone: 'ok', ...approvedWords({ ...named, name: outcome.worker ?? named.name }, fromApp) }
    case 'turned-away': return { tone: 'partial', ...turnedAwayWords(named) }
    case 'gone': {
      const gone = requestGoneWords(true)
      return { tone: 'partial', title: gone.title, lede: gone.body }
    }
    case 'waiting': return { tone: 'partial', ...notApprovedWords(named) }
    default: return { tone: 'partial', ...APPROVAL_SIGN_IN_ENDED }
  }
}

/** The sign-in card, once the sign-in made to approve a request ended while the request still waits: it may sign in again for it. */
export function stillAskingWords(machine: Named | undefined): { title: string; body: string } {
  return {
    title: `${machine?.name ?? 'The machine'} is still asking`,
    body: 'The sign-in made to approve it ended before it was answered. Sign in again to approve it.',
  }
}
