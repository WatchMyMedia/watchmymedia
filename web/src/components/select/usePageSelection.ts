import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { bulkDeleteRunQuery } from '../../api/bulk'
import { useCanManage } from '../../api/delete'
import { runWaiting, type DeletableTitle } from '../../lib/bulk'
import type { CardPick } from './pick'
import { useCanSelect, useIsAdmin, useSelection, type Listed } from './useSelection'

/**
 * Selecting several on a page of titles: its selection, each card's part in
 * it, and whether Delete… is offered (admins with Radarr or Sonarr
 * connected). PageBar and PageRun draw it.
 */
export function usePageSelection<T extends DeletableTitle>(listed: readonly Listed<T>[], options?: { settled?: boolean; hold?: string }) {
  const selectable = useCanSelect()
  const admin = useIsAdmin()
  const canDelete = useCanManage() && admin
  const sel = useSelection(listed, options)
  const [deleting, setDeleting] = useState(false)
  const run = useQuery({ ...bulkDeleteRunQuery, enabled: admin && selectable })
  const waiting = useMemo(() => runWaiting(run.data), [run.data])
  /** A card's circle, by its key and its title's name; none where the server can't select. */
  const pick = (key: string, name: string, year?: number): CardPick | undefined =>
    selectable ? { on: sel.isOn(key), mode: sel.mode, label: `Select ${name}${year ? `, ${year}` : ''}`, onPress: (e) => sel.press(key, e), waiting: waiting.has(key) } : undefined
  return { selectable, canDelete, sel, listed: listed.length, deleting, setDeleting, pick }
}

export type PageSelection<T extends DeletableTitle> = ReturnType<typeof usePageSelection<T>>
