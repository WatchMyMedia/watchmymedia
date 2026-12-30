import { useEffect, type ReactNode } from 'react'
import { markFeaturesSeen } from '../../api/setup'
import { HrefLink, SectionLabel } from '../../components/settings/Frame'
import { Icon } from '../../components/Icon'
import { doneScreen, writeDrafts, type SetupFacts } from '../../lib/setupRules'
import { SetupFrame } from './SetupFrame'
import { type SetupContext } from './move'

/**
 * The last screen: what is set up, what is still to do with what each
 * skipped step costs and a link to it, three things to do next, and Go to
 * Home (Open Live TV with a tuner and no folders). Arriving here marks this
 * version's features seen, so nothing is New to someone who has just
 * arrived, and drops the folders typed on step one.
 */
export function DoneScreen({ ctx, facts }: { ctx: SetupContext; facts: SetupFacts }) {
  const screen = doneScreen(ctx.plan, facts)
  useEffect(() => {
    void markFeaturesSeen()
    writeDrafts(null)
  }, [])
  const whatNext = (
    <div>
      <SectionLabel>What next</SectionLabel>
      <ul className="mt-2 divide-y divide-line rounded-xl border border-line bg-surface">
        {screen.next.map((n) => (
          <li key={n.key}>
            <Go href={n.href}>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{n.title}</span>
                <span className="mt-0.5 block text-sm text-neutral-400">{n.detail}</span>
              </span>
            </Go>
          </li>
        ))}
      </ul>
    </div>
  )
  return (
    <SetupFrame ctx={ctx} finished title="Your server is ready" lede={screen.lede} next={{ label: screen.finish.label, href: screen.finish.href }} wide>
      <div className="grid gap-3.5 md:grid-cols-2">
        <Ticks title="What is set up" items={screen.setUp.map((l) => ({ key: l.key, done: true, title: l.title, body: l.detail }))} />
        {screen.toDo.length ? (
          <Ticks
            title="Still to do"
            items={screen.toDo.map((l) => ({
              key: l.key,
              done: false,
              title: l.title,
              body: <>{l.detail} <HrefLink href={l.link.href} className="text-neutral-100 underline underline-offset-2">{l.link.label}</HrefLink></>,
            }))}
          />
        ) : whatNext}
      </div>
      {screen.toDo.length > 0 && <div className="mt-6">{whatNext}</div>}
      {screen.note && <p className="mt-3.5 text-sm text-neutral-400">{screen.note}</p>}
    </SetupFrame>
  )
}

function Ticks({ title, items }: { title: string; items: { key: string; done: boolean; title: string; body: ReactNode }[] }) {
  return (
    <section className="rounded-xl border border-line bg-surface p-5" aria-label={title}>
      <h3 className="text-xs font-semibold tracking-wider text-neutral-400 uppercase">{title}</h3>
      <ul className="mt-1.5">
        {items.map((t) => (
          <li key={t.key} className="flex items-start gap-2.5 py-[7px] text-[14.5px]">
            <span aria-hidden="true" className={`mt-px grid h-5 w-5 shrink-0 place-items-center rounded-full ${t.done ? 'border border-emerald-800 bg-emerald-950 text-emerald-300' : 'border-[1.5px] border-dashed border-neutral-600'}`}>
              {t.done && <Icon name="check" size={12} strokeWidth={2.8} />}
            </span>
            <div className="min-w-0 flex-1 break-words">
              {t.title}
              <span className="sr-only">{t.done ? ': set up.' : ': still to do.'}</span>
              <p className="text-[13.5px] text-neutral-400">{t.body}</p>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** A row of What next: the whole row opens its page; an address outside the app opens in a new tab. */
function Go({ href, children }: { href: string; children: ReactNode }) {
  const look = 'flex min-h-[60px] items-center gap-4 px-5 py-3.5 hover:bg-surface-2 focus-visible:bg-surface-2'
  if (/^https?:/.test(href)) {
    return <a href={href} target="_blank" rel="noreferrer" className={look}>{children}<Icon name="external" size={16} className="shrink-0 text-neutral-500" /><span className="sr-only"> (opens in a new tab)</span></a>
  }
  return <HrefLink href={href} className={look}>{children}<Icon name="chev" size={18} className="shrink-0 text-neutral-500" /></HrefLink>
}
