import type { ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { PageChevron } from './Icon'

/**
 * Horizontal scroller with heading, muted sub-label and See all with its
 * chevron, read aloud as seeAllLabel. A category ("Recently added" beside
 * "Movies") is drawn as the sub-label is, and is part of the heading for a
 * screen reader, so two rows of movies don't both read as "Movies".
 */
export function Row({
  title,
  category,
  subtitle,
  seeAll,
  seeAllLabel,
  children,
}: {
  title: string
  category?: string
  subtitle?: ReactNode
  seeAll?: LinkProps
  seeAllLabel?: string
  children: ReactNode
}) {
  return (
    <section>
      <div className="rowh">
        <h2>
          {title}
          {category && <span className="sr-only">, {category}</span>}
        </h2>
        {category && (
          <span aria-hidden="true" className="note">
            {category}
          </span>
        )}
        {subtitle && <span className="note">{subtitle}</span>}
        {seeAll && (
          <Link {...seeAll} aria-label={seeAllLabel} className="more">
            See all
            <PageChevron />
          </Link>
        )}
      </div>
      <div className="scrollbar-hide -mx-1 mt-3.5 flex snap-x snap-mandatory gap-3 overflow-x-auto px-1 pb-1.5 pt-1 md:gap-4">{children}</div>
    </section>
  )
}
