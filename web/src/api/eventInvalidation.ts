import type { InfiniteData, Query, QueryClient } from '@tanstack/react-query'
import { watchEventInvalidator } from './watch'
import { invalidatePlexState, plexHistoryEventInvalidator, resetPlexHistoryPages, type PlexHistoryChanged } from './plex'
import { invalidatePlexSending } from './plexSending'
import { authScope } from '../lib/authScope'
import { invalidatePersonalLiveTV, invalidateRecordings, invalidateRowsAndLists } from './queries'
import { invalidateFollows } from './follows'
import { invalidateWatchlists } from './watchlists'
import { invalidateAI, invalidateMatchRun, invalidateRecap, invalidateTonight } from './ai'
import { invalidateWorkers } from './workers'

/** A server event's name and what it refetches, given the event's parsed data. */
export type EventInvalidations = Readonly<Record<string, (data: unknown) => void>>

/**
 * What a library.changed refetches: everything that shows what the library
 * holds. One that names no library (0) is the server telling this person
 * that what they can see changed (an admin saved their limits): any reply
 * may hold a title that is gone for them now, so everything is read again.
 */
export function invalidateLibrary(qc: QueryClient, libraryId: number) {
  if (!libraryId) {
    void qc.invalidateQueries()
    return
  }
  void qc.invalidateQueries({ queryKey: ['libraries'] })
  void qc.invalidateQueries({ queryKey: ['files', libraryId] })
  void qc.invalidateQueries({ queryKey: ['items', libraryId] })
  void qc.invalidateQueries({ queryKey: ['rows', libraryId] })
  // Several can be deleted from a collection's page and from search, which stay open while they go.
  void qc.invalidateQueries({ queryKey: ['collection', libraryId] })
  void qc.invalidateQueries({ queryKey: ['search'] })
  void qc.invalidateQueries({ queryKey: ['home'] })
  // Lists match the library when read: what they have, and which rows show, moved.
  void qc.invalidateQueries({ queryKey: ['lists'] })
  void qc.invalidateQueries({ queryKey: ['row-layout'] })
  // An open movie or show page: files came or went (an import, a delete).
  void qc.invalidateQueries({ queryKey: ['movie'] })
  void qc.invalidateQueries({ queryKey: ['show'] })
  // Its related rows: a title came, or one they list went.
  void qc.invalidateQueries({ queryKey: ['related'] })
}

/** The replies that show review scores: title pages and their seasons, related rows, Home, a library's rows and grid, collections, a person's titles, lists and search. */
const SCORED = ['movie', 'show', 'related', 'home', 'rows', 'items', 'collection', 'person', 'lists', 'search']

/**
 * What ratings.changed does: a background fetch stored new review scores.
 * They arrive a few titles at a time, so nothing is read again now; each
 * screen that shows scores is marked stale and shows the new ones when it
 * is next opened.
 */
export function markScoresStale(qc: QueryClient) {
  for (const key of SCORED) void qc.invalidateQueries({ queryKey: [key], refetchType: 'none' })
}

/** Whether a list that is read a page at a time holds more than its first one. */
const pastFirstPage = ({ state }: Query) => ((state.data as Partial<InfiniteData<unknown>> | undefined)?.pages?.length ?? 0) > 1

/**
 * What a play ending refetches: everything of Activity, but for a list read
 * past its first page, which would ask for all of its pages again each time
 * anyone stops watching. That is marked stale: it is read again when it is
 * next opened, or once whoever is reading it is back at its top.
 */
export function invalidateActivity(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ['activity'], predicate: (q) => !pastFirstPage(q) })
  void qc.invalidateQueries({ queryKey: ['activity'], predicate: pastFirstPage, refetchType: 'none' })
}

/**
 * Every server event (GET /api/events) that changes what the query cache
 * holds, and the queries each refetches. The web app's EventSource
 * (`events.ts`) and the TV app's fetch reader (`tv/session/events.ts`)
 * both dispatch through this one table, so the two can't drift apart. Events
 * that only move a status line (scan and match progress) are not here.
 */
export function eventInvalidations(qc: QueryClient): EventInvalidations {
  const libraries = () => void qc.invalidateQueries({ queryKey: ['libraries'] })
  const livePlays = () => void qc.invalidateQueries({ queryKey: ['activity', 'live'] })
  const requests = () => void qc.invalidateQueries({ queryKey: ['requests'] })
  const plexHistory = plexHistoryEventInvalidator(qc)
  return {
    // Finishing a scan or a match updates the status line and the library's
    // counts; what the library holds is refetched on library.changed, which
    // the server sends once per change, after matching when there is any.
    'scan.finished': libraries,
    'scan.failed': libraries,
    'match.finished': libraries,
    'library.changed': (e) => invalidateLibrary(qc, (e as { libraryId?: number }).libraryId ?? 0),
    'ratings.changed': () => markScoresStale(qc),
    // Plays starting, changing and ending: Now playing refetches; history and
    // statistics change only when a play ends.
    'activity.started': livePlays,
    'activity.updated': livePlays,
    'activity.stopped': () => invalidateActivity(qc),
    // The user's progress or watched marks changed, on this screen or another:
    // sent once saved, so Continue watching refetches what was just stored.
    'watch.changed': watchEventInvalidator(qc),
    // A request was made, decided or arrived; a problem was reported or
    // resolved: lists, counts and the pages showing request state refetch.
    'requests.changed': () => {
      requests()
      void qc.invalidateQueries({ queryKey: ['show'] })
    },
    'problems.changed': requests,
    'plex.changed': () => invalidatePlexState(qc),
    'plex.history.changed': (e) => plexHistory(e as PlexHistoryChanged),
    // Who sends to Plex changed, or a mark was sent or couldn't be: the Plex
    // page and the person's own You › Plex refetch. Both poll as well.
    'plex.sending.changed': () => invalidatePlexSending(qc),
    // This person starred a channel or set a reminder, here or on another
    // device; reminders also change when a listings refresh moves or loses
    // their programme.
    'live.favourites.changed': () => invalidatePersonalLiveTV(qc),
    'live.reminders.changed': () => invalidatePersonalLiveTV(qc),
    'live.recordings.changed': () => invalidateRecordings(qc),
    // This person's rows were arranged on another device, or an admin changed
    // the household's default; a list was made, changed or deleted, or a fetch
    // changed what is on it. A watchlist is a list: made, renamed or deleted
    // sends rows.changed, and a title saved or removed (watching it included)
    // lists.changed, so the watchlists and an open title page's button redraw.
    'rows.changed': () => {
      invalidateRowsAndLists(qc)
      invalidateWatchlists(qc)
    },
    'lists.changed': () => {
      invalidateRowsAndLists(qc)
      invalidateWatchlists(qc)
    },
    // This person followed or stopped following a show, here or on another
    // device: the bell, Settings › Notifications and Home's row redraw.
    'follows.changed': () => invalidateFollows(qc),
    // A file's seek thumbnails are made (sent to admins): Settings › Transcoding's count moves on.
    'trickplay.ready': () => void qc.invalidateQueries({ queryKey: ['trickplay'] }),
    // The AI features (API level 44). A key, a switch or the server's AI
    // changed: what this person has, and every AI reply but the paid answers.
    'ai.changed': () => invalidateAI(qc),
    // A search for matches moved on, finished, was applied or undone (sent to admins).
    'match.run.changed': (e) => invalidateMatchRun(qc, (e as { libraryId?: number }).libraryId ?? 0),
    // A recap someone asked for is made, or couldn't be.
    'recap.changed': (e) => invalidateRecap(qc, (e as { showId?: number }).showId ?? 0),
    // This person's picks for tonight came, or Tonight was turned on or off.
    'tonight.changed': () => invalidateTonight(qc),
    // A machine asked to join as a worker, was answered or lapsed, or a
    // worker joined or left (sent to admins, API level 48): Transcoding and
    // Add a worker learn of it here, with nothing asked on a timer.
    'workers.changed': () => void invalidateWorkers(qc),
    // Detailed logging was turned on or off or found something, or the log's
    // key was made or ended (sent to admins): Activity's Log tab.
    'log.changed': () => void qc.invalidateQueries({ queryKey: ['log'] }),
    // A delete of several moved on or ended: the line in the bar's place.
    // Titles leave the grids on library.changed, as their folders are scanned.
    'delete.progress': () => void qc.invalidateQueries({ queryKey: ['delete-bulk'] }),
    'delete.finished': () => void qc.invalidateQueries({ queryKey: ['delete-bulk'] }),
  }
}

/**
 * The stream came back after a drop. Events sent while it was down (the
 * computer slept, the server restarted) are lost: refetch what is shown, and
 * discard the manual Plex history snapshots without replaying older pages.
 */
export function invalidateAfterReconnect(qc: QueryClient) {
  void resetPlexHistoryPages(qc, undefined, authScope())
  void qc.invalidateQueries()
}
