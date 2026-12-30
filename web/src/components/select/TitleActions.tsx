import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { bulkWatch, bulkWatchlist, undoBulkWatch, undoWatchlistBulk } from '../../api/bulk'
import { createWatchlist, watchlistsQuery } from '../../api/watchlists'
import { barOffers, bulkWatchWords, watchBody, watchlistTitles, watchlistWords, type BulkAction, type SelectedTitle } from '../../lib/bulk'
import { plural } from '../../lib/format'
import { showToast } from '../../lib/toast'
import { FIRST_WATCHLIST } from '../../lib/watchlists'
import { Icon } from '../Icon'
import { MoreMenu, type MoreItem } from '../MoreMenu'
import { useMedia } from '../settings/hooks'
import { failed, undoing } from './answers'

const PHONE = '(max-width: 767.98px)'

/**
 * The bar's actions for movies, shows and episodes: Mark watched or Mark
 * unwatched, Add to watchlist…, Remove from Continue watching, and More
 * with Delete… last, each offered when it applies to at least one title
 * ticked. Marks, Continue watching and watchlists end the mode and answer
 * with a toast and Undo. At phone width the bar shows two actions and More.
 */
export function TitleActions({ titles, canDelete, onEnd, onDelete }: { titles: readonly SelectedTitle[]; canDelete: boolean; onEnd: () => void; onDelete: () => void }) {
  const qc = useQueryClient()
  const phone = useMedia(PHONE)
  const offers = barOffers(titles, { admin: canDelete })
  const [busy, setBusy] = useState(false)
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

  const continueItem: MoreItem = { label: 'Remove from Continue watching', onSelect: () => void act('hide') }
  const more: MoreItem[] = [...(offers.continue && phone ? [continueItem] : []), ...(offers.delete ? [{ label: 'Delete…', divider: phone && offers.continue, onSelect: onDelete }] : [])]

  return (
    <>
      {offers.mark && (
        <button type="button" disabled={busy || none} onClick={() => void act(offers.mark!)} className="btn">
          <Icon name={offers.mark === 'watched' ? 'watched' : 'undo'} size={16} />
          {offers.mark === 'watched' ? 'Mark watched' : 'Mark unwatched'}
        </button>
      )}
      {offers.watchlist && <WatchlistChoice disabled={busy} onPick={(id) => void save(id)} />}
      {offers.continue && !phone && (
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
    </>
  )
}

/** Add to watchlist…: the person's watchlists, the one chosen taking every title ticked. */
function WatchlistChoice({ disabled, onPick }: { disabled: boolean; onPick: (listId: number | null) => void }) {
  const lists = useQuery(watchlistsQuery)
  const mine = lists.data?.items ?? []
  const items: MoreItem[] = mine.length
    ? mine.map((w) => ({ label: w.name, id: String(w.id), detail: plural(w.titles, 'title'), onSelect: () => onPick(w.id) }))
    : [{ label: FIRST_WATCHLIST, onSelect: () => onPick(null) }]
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
