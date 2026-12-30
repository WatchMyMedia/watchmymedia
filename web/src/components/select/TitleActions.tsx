import { useState } from 'react'
import { createPortal } from 'react-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { bulkWatch, bulkWatchlist, undoBulkWatch, undoWatchlistBulk } from '../../api/bulk'
import { askSonarr } from '../../api/requests'
import { settingsQuery } from '../../api/settings'
import { createWatchlist, watchlistsQuery } from '../../api/watchlists'
import { MAX_SCORES, barOffers, bulkWatchWords, scoredTitles, sonarrSeasons, sonarrWords, unlistedWords, watchBody, watchlistTitles, watchlistWords, type BulkAction, type SelectedTitle, type SonarrAction } from '../../lib/bulk'
import { plural } from '../../lib/format'
import { fetchScoresOfSeveral } from '../../lib/ratingsActions'
import { showToast } from '../../lib/toast'
import { FIRST_WATCHLIST } from '../../lib/watchlists'
import { Icon } from '../Icon'
import { MoreMenu, type MoreItem } from '../MoreMenu'
import { errorText, useMedia } from '../settings/hooks'
import { failed, undoing } from './answers'
import { PHONE } from './pick'
import { useIsAdmin } from './useSelection'
import { WhoCanWatchThese } from './WhoCanWatchThese'

type TitleActionsProps = {
  titles: readonly SelectedTitle[]
  canDelete: boolean
  onEnd: () => void
  onDelete: () => void
  /** The watchlist whose page this is: the bar takes titles off it, and adds them to another. */
  watchlist?: { id: number; name: string }
  /** The show whose page this is, and the Sonarr that has it, for its admins. */
  sonarr?: { showId: number; app: string }
}

/**
 * The bar's actions for movies, shows and episodes: Mark watched or Mark
 * unwatched, Add to watchlist… (on a watchlist's page Remove from it comes
 * first), Remove from Continue watching, and More with the admin's own and
 * Delete… last, each offered when it applies to at least one title ticked.
 * Every one but Who can watch… and Delete… ends the mode and answers with a
 * toast. The bar shows four at most, and at phone width two and More.
 */
export function TitleActions({ titles, canDelete, onEnd, onDelete, watchlist, sonarr }: TitleActionsProps) {
  const qc = useQueryClient()
  const phone = useMedia(PHONE)
  const admin = useIsAdmin()
  const settings = useQuery({ ...settingsQuery, enabled: admin && scoredTitles(titles).length > 0 })
  const lists = useQuery(watchlistsQuery)
  const offers = barOffers(titles, { admin: canDelete, limits: admin, scores: admin && !!settings.data?.ratingsEnabled, sonarr: admin && !!sonarr })
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const none = titles.length === 0

  const act = async (action: BulkAction) => {
    setBusy(true)
    try {
      const r = await bulkWatch(qc, watchBody(action, titles))
      onEnd()
      showToast({ text: bulkWatchWords(action, r, titles), undo: r.undo ? undoing(() => undoBulkWatch(qc, r.undo!)) : undefined })
    } catch (e) {
      showToast({ text: failed(action === 'hide' ? 'take them off Continue watching' : `mark them ${action}`, e) })
    } finally {
      setBusy(false)
    }
  }

  const save = async (listId: number | null) => {
    setBusy(true)
    try {
      const id = listId ?? (await createWatchlist(qc, { name: FIRST_WATCHLIST })).id
      const r = await bulkWatchlist(qc, id, 'add', watchlistTitles(titles))
      onEnd()
      showToast({ text: watchlistWords(r), icon: r.changed ? 'saved' : undefined, undo: r.undo ? undoing(() => undoWatchlistBulk(qc, r.undo!)) : undefined })
    } catch (e) {
      showToast({ text: failed('save them', e) })
    } finally {
      setBusy(false)
    }
  }

  const unlist = async (list: { id: number; name: string }) => {
    setBusy(true)
    try {
      const r = await bulkWatchlist(qc, list.id, 'remove', watchlistTitles(titles))
      onEnd()
      showToast({ text: unlistedWords(r), undo: r.undo ? undoing(() => undoWatchlistBulk(qc, r.undo!)) : undefined })
    } catch (e) {
      showToast({ text: failed(`remove them from ${list.name}`, e) })
    } finally {
      setBusy(false)
    }
  }

  const ask = async (action: SonarrAction, { showId, app }: { showId: number; app: string }) => {
    setBusy(true)
    const seasons = sonarrSeasons(action, titles)
    const { done, error } = await askSonarr(qc, showId, action, seasons)
    setBusy(false)
    // Refused before any season went ahead: what is ticked stays, to try again.
    if (done.length) onEnd()
    showToast({ text: sonarrWords(action, app, seasons, done, titles.length, error ? errorText(error) : undefined) })
  }

  const fetchScores = async () => {
    setBusy(true)
    const text = await fetchScoresOfSeveral(qc, titles)
    setBusy(false)
    onEnd()
    showToast({ text })
  }

  // On its own page a watchlist takes titles off, so what it adds to is another; on a phone those are in More.
  const others = watchlist ? (lists.data?.items ?? []).filter((w) => w.id !== watchlist.id) : undefined
  const choices: MoreItem[] = (others ?? lists.data?.items ?? []).map((w) => ({ label: w.name, id: String(w.id), detail: plural(w.titles, 'title'), onSelect: () => void save(w.id) }))
  const addTo = offers.watchlist && (!others || others.length > 0)
  const scored = scoredTitles(titles).length

  const inSonarr: MoreItem[] = sonarr
    ? [
        ...(offers.search ? [{ label: 'Search now', onSelect: () => void ask('search', sonarr) }] : []),
        ...(offers.monitor ? [{ label: offers.monitor === 'monitor' ? 'Monitor' : 'Unmonitor', onSelect: () => void ask(offers.monitor!, sonarr) }] : []),
      ]
    : []
  const before: MoreItem[] = [
    ...(addTo && watchlist && phone ? choices.map((c) => ({ ...c, group: 'Add to watchlist' })) : []),
    ...(offers.continue && (phone || watchlist) ? [{ label: 'Remove from Continue watching', onSelect: () => void act('hide') }] : []),
    ...(offers.who ? [{ label: 'Who can watch…', onSelect: () => setAsking(true) }] : []),
    ...(offers.scores ? [{ label: 'Fetch scores again', detail: scored > MAX_SCORES ? `The first ${MAX_SCORES} of ${scored}` : undefined, onSelect: () => void fetchScores() }] : []),
    ...inSonarr.map((i) => ({ ...i, group: `In ${sonarr!.app}` })),
  ]
  const more = [...before, ...(offers.delete ? [{ label: 'Delete…', divider: before.length > 0, onSelect: onDelete }] : [])]

  return (
    <>
      {offers.mark && (
        <button type="button" disabled={busy || none} onClick={() => void act(offers.mark!)} className="btn">
          <Icon name={offers.mark === 'watched' ? 'watched' : 'undo'} size={16} />
          {offers.mark === 'watched' ? 'Mark watched' : 'Mark unwatched'}
        </button>
      )}
      {watchlist && offers.watchlist && (
        <button type="button" disabled={busy} onClick={() => void unlist(watchlist)} className="btn min-w-0">
          <Icon name="minus" size={16} />
          <span className="max-w-60 truncate max-md:max-w-44">Remove from {watchlist.name}</span>
        </button>
      )}
      {addTo && !(watchlist && phone) && <WatchlistChoice disabled={busy} items={choices.length ? choices : [{ label: FIRST_WATCHLIST, onSelect: () => void save(null) }]} />}
      {offers.continue && !phone && !watchlist && (
        <button type="button" disabled={busy} onClick={() => void act('hide')} className="btn">
          <Icon name="row-off" size={16} />
          Remove from Continue watching
        </button>
      )}
      {more.length > 0 && (
        <MoreMenu
          label="More for the titles selected"
          align="right"
          items={more}
          button={{
            className: `btn ${busy ? 'pointer-events-none opacity-50' : ''}`,
            children: (
              <>
                More
                <Icon name="chev-down" size={12} />
              </>
            ),
          }}
        />
      )}
      {/* The bar stays at the top in a layer of its own, below the app's header: a dialog inside it would be too. */}
      {asking && createPortal(<WhoCanWatchThese titles={titles} onClose={() => setAsking(false)} />, document.body)}
    </>
  )
}

/** Add to watchlist…: the person's watchlists, the one chosen taking every title ticked. */
function WatchlistChoice({ disabled, items }: { disabled: boolean; items: MoreItem[] }) {
  return (
    <MoreMenu
      label="Add to watchlist"
      heading="Add to watchlist"
      items={items}
      button={{
        className: `btn ${disabled ? 'pointer-events-none opacity-50' : ''}`,
        children: (
          <>
            <Icon name="bookmark" size={16} />
            <span className="max-md:hidden">Add to watchlist…</span>
            <span className="md:hidden">Watchlist</span>
          </>
        ),
      }}
    />
  )
}
