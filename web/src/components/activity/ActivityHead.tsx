import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { useActivityAdmin } from '../../pages/activity/shared'

/** One of the section's tabs; `on` for the one shown, or for a page inside it. */
export type ActivityTab = { to: LinkProps['to']; label: string; on: boolean; count?: number }

/** The section by the name it goes by for whoever reads it: an admin's is the household's, a member's their own. */
const useSectionName = () => (useActivityAdmin() ? 'Activity' : 'Your activity')

/** The section's head: its name and its tabs on one line, and a quiet word at the end of it. */
export function ActivityHead({ tabs, note }: { tabs: readonly ActivityTab[]; note?: string }) {
  const name = useSectionName()
  const row = useRef<HTMLElement>(null)
  // A count that arrives widens the tabs before the one shown.
  const shown = tabs.map((t) => `${t.label}${t.count || ''}${t.on}`).join()
  // On a phone the row is wider than the page: the tab shown is brought into it, without moving the page.
  useLayoutEffect(() => {
    const tab = row.current?.querySelector<HTMLElement>('[aria-current="page"]')
    if (row.current && tab) row.current.scrollLeft = tab.offsetLeft - row.current.offsetLeft - (row.current.clientWidth - tab.offsetWidth) / 2
  }, [shown])
  return (
    <header className="-mt-5 flex flex-wrap items-end gap-x-7 border-b border-line pt-[18px] max-md:pt-3">
      <h1 className="whitespace-nowrap pb-[11px] text-2xl font-bold tracking-[-.02em] max-md:basis-full max-md:pb-0.5 max-md:text-[22px]">{name}</h1>
      <nav ref={row} className="tabs min-w-0 flex-auto border-b-0 max-md:order-last" aria-label="Activity">
        {tabs.map((t) => (
          // The router marks a link to a parent path active on its children; the tab's own rule decides here.
          <Link key={t.label} to={t.to} activeProps={{}} activeOptions={{ exact: true }} aria-current={t.on ? 'page' : undefined} className="tab">
            {t.label}
            {!!t.count && <span className="n">{t.count}</span>}
          </Link>
        ))}
      </nav>
      {note && <p className="ml-auto pb-3.5 text-[13px] text-neutral-400 max-md:ml-0 max-md:basis-full max-md:pb-1">{note}</p>}
    </header>
  )
}

/** A page inside a tab has a trail back to it in place of the head: "Activity › History › Paper Kites, S1 E7". It starts with the name the head has, and `search` says which of the tab's views it goes back to. */
export function Trail({ up, here }: { up: Pick<LinkProps, 'to' | 'search'> & { label: string }; here: ReactNode }) {
  const name = useSectionName()
  const sep = <span aria-hidden="true" className="text-dim">›</span>
  return (
    <nav aria-label="You are here" className="-mt-5 flex min-h-[52px] flex-wrap items-center gap-x-2 gap-y-1 border-b border-line pt-1.5 text-[13.5px] text-neutral-400">
      <Link to="/activity" className="text-neutral-300 hover:text-accent">
        {name}
      </Link>
      {sep}
      <Link to={up.to} search={up.search} className="text-neutral-300 hover:text-accent">
        {up.label}
      </Link>
      {sep}
      <b aria-current="page" className="font-semibold text-neutral-100">
        {here}
      </b>
    </nav>
  )
}
