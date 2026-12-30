import type { ComponentProps, ReactNode } from 'react'
import { mixWords, type DeletableTitle, type SelectedTitle } from '../../lib/bulk'
import { BulkDeleteDialog } from '../DeleteDialog'
import { Icon } from '../Icon'
import { useMedia } from '../settings/hooks'
import { DeleteRunLine } from './DeleteRunLine'
import { PHONE } from './pick'
import { SelectionBar } from './SelectionBar'
import { TitleActions } from './TitleActions'
import type { PageSelection } from './usePageSelection'

type Bar = ComponentProps<typeof SelectionBar>

/**
 * The bar of a page's selection, in the place of its filters. It has the
 * actions for movies, shows and episodes; a page of anything else gives its
 * own as children.
 */
export function PageBar<T extends DeletableTitle>({
  page,
  label,
  allLabel,
  extra,
  more,
  className,
  children,
}: { page: PageSelection<T>; children: ReactNode } & Pick<Bar, 'label' | 'allLabel' | 'extra' | 'more' | 'className'>) {
  const { sel } = page
  return (
    <SelectionBar
      label={label}
      count={sel.count}
      extra={extra}
      full={sel.full}
      allLabel={allLabel}
      onAll={!sel.everything && page.listed > 0 ? sel.all : undefined}
      more={sel.everything ? more : undefined}
      onCancel={sel.cancel}
      className={className}
    >
      {children}
    </SelectionBar>
  )
}

/** PageBar for titles, saying what a mix is made of where there is room: "4 selected · 2 movies, 2 shows". */
export function TitlesBar({
  page,
  watchlist,
  sonarr,
  extra,
  ...bar
}: { page: PageSelection<SelectedTitle> } & Pick<Bar, 'label' | 'allLabel' | 'extra' | 'more' | 'className'> & Pick<ComponentProps<typeof TitleActions>, 'watchlist' | 'sonarr'>) {
  const { sel } = page
  const phone = useMedia(PHONE)
  return (
    <PageBar page={page} extra={extra ?? (phone ? undefined : mixWords(sel.titles))} {...bar}>
      <TitleActions titles={sel.titles} canDelete={page.canDelete} onEnd={sel.cancel} onDelete={() => page.setDeleting(true)} watchlist={watchlist} sonarr={sonarr} />
    </PageBar>
  )
}

/** Under the bar's place: the line of a delete of several, and Delete…'s dialog. */
export function PageRun<T extends DeletableTitle>({ page, show, className }: { page: PageSelection<T>; show?: string; className?: string }) {
  if (!page.selectable) return null
  return (
    <>
      <DeleteRunLine className={className} />
      {page.deleting && (
        <BulkDeleteDialog
          titles={page.sel.titles}
          show={show}
          onClose={() => page.setDeleting(false)}
          onStarted={() => {
            page.setDeleting(false)
            page.sel.cancel()
          }}
        />
      )}
    </>
  )
}

/** Select: starts selecting, where the page lists something that can be ticked. */
export function SelectButton<T extends DeletableTitle>({ page, className = 'max-md:min-h-10' }: { page: PageSelection<T>; className?: string }) {
  if (!page.selectable || page.sel.mode || page.listed === 0) return null
  return (
    <button type="button" onClick={page.sel.start} className={`btn btn-sm ${className}`}>
      <Icon name="select" size={16} />
      Select
    </button>
  )
}
