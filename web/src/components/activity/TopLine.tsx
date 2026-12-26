import type { ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'

/** What a request tells of whether what is here answers what was asked. */
export type Answering = { isPending: boolean; isPlaceholderData: boolean }

/** One of a tab's views, by its name, and the way to it. */
type View = { name: string; link: Pick<LinkProps, 'to' | 'search'>; on: boolean }

/**
 * The first line of a tab that is seen more than one way: which view is
 * shown, and what it adds up to. That isn't said until `of` has answered, as
 * the sum still here is of what was asked before.
 */
export function TopLine({ label, views, of, children }: { label: string; views: readonly View[]; of: Answering; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-2.5 pt-5">
      <nav className="seg max-md:[&>*]:min-h-11" aria-label={label}>
        {views.map((v) => (
          // Two views can share a path: the router would mark both, so each view's own `on` decides.
          <Link key={v.name} {...v.link} activeProps={{}} activeOptions={{ exact: true }} aria-current={v.on ? 'page' : undefined} className={v.on ? 'on' : ''}>
            {v.name}
          </Link>
        ))}
      </nav>
      <p aria-live="polite" className="ml-auto text-[13.5px] text-neutral-400 max-md:ml-0 max-md:basis-full [&_b]:font-semibold [&_b]:text-neutral-100">
        {of.isPending || of.isPlaceholderData ? 'Loading…' : children}
      </p>
    </div>
  )
}
