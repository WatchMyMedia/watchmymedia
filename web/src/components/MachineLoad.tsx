import { loadWords } from '../lib/workers'
import { Icon } from './Icon'

/**
 * A machine's share in use: "2 of 3 at once" over a bar, grey while it
 * converts nothing. On phones it drops under the machine's words, as wide
 * as they are; beside them it keeps one width so the bars line up.
 */
export function MachineLoad({ used, limit, className = '' }: { used: number; limit: number; className?: string }) {
  const w = loadWords(used, limit)
  return (
    <span className={`block text-[13px] text-neutral-300 ${className}`}>
      <b className="font-semibold text-neutral-100">{w.text}</b> at once
      <span className="meter mt-1.5" role="img" aria-label={w.label}>
        <i className={used === 0 ? 'bg-dim' : ''} style={{ width: `${w.percent}%` }} />
      </span>
    </span>
  )
}

/** This server's rack, a worker's chip, or a Mac or PC running the app, in its tile. */
export function MachineIcon({ worker, computer }: { worker?: boolean; computer?: boolean }) {
  return (
    <span aria-hidden="true" className="grid size-10 shrink-0 place-items-center rounded-lg bg-surface-2 text-neutral-300">
      <Icon name={computer ? 'computer' : worker ? 'worker' : 'server'} size={20} />
    </span>
  )
}
