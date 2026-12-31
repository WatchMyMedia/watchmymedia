import type { ReactNode } from 'react'

// Buttons, a field and a titled card for dialogs and the pages outside
// Settings. A Settings page is made of what is in settings/Frame.tsx.

export const primaryButton = 'min-h-[40px] rounded-md btn-primary px-4 text-sm font-semibold disabled:opacity-50'
export const secondaryButton = 'min-h-[40px] rounded-md border border-line-2 px-3.5 text-sm text-neutral-100 hover:bg-surface-2 disabled:opacity-50'
export const textInput = 'min-h-[40px] rounded-md border border-line-2 bg-ground px-3 text-sm text-neutral-100 placeholder:text-neutral-500'

/** A titled card. Rows inside it are divided by lines; free content brings its own padding. */
export function Panel({ title, description, actions, tone = 'plain', children }: { title?: ReactNode; description?: ReactNode; actions?: ReactNode; tone?: 'plain' | 'warn'; children?: ReactNode }) {
  const frame = tone === 'warn' ? 'border-orange-900/70 bg-orange-950/25' : 'border-line bg-surface'
  return (
    <section className={`rounded-xl border ${frame}`}>
      {(title || description || actions) && (
        <div className="flex flex-wrap items-start justify-between gap-3 px-5 pb-3 pt-4">
          <div className="min-w-0 flex-1 basis-72">
            {title && <h3 className="text-[15px] font-semibold">{title}</h3>}
            {description && <p className="mt-1 text-sm text-neutral-400">{description}</p>}
          </div>
          {actions && <div className="flex flex-wrap items-center gap-3">{actions}</div>}
        </div>
      )}
      {children}
    </section>
  )
}
