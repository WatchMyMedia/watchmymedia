/** A closed disclosure inside a card: no rim of its own, a line above. */
export const cardTech =
  'tech rounded-none rounded-b-xl border-0 border-t border-line bg-transparent [&>summary]:min-h-[46px] [&>summary]:rounded-none [&>summary]:text-[13.5px] [&>summary]:font-medium [&>summary]:text-neutral-300'

/**
 * A panel of rows split by lines. Its rows restack by the panel's own width,
 * not the window's, as some sit in a page's narrower column. A panel that does
 * so draws as one layer, so the one with a menu open is raised over the rest.
 */
export const rowsPanel = 'panel @container relative divide-y divide-line has-[[role=menu]]:z-20'

/** A link inside words. */
export const quietLink = 'text-neutral-300 underline decoration-line-3 underline-offset-[3px] hover:text-accent'
