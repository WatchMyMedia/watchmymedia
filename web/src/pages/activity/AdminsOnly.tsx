import type { ReactNode } from 'react'
import { useActivityAdmin } from './shared'

/** A page only admins see: anyone else is told whose it is, and nothing on it is drawn or asked for. */
export function AdminsOnly({ what, children }: { what: string; children: ReactNode }) {
  return useActivityAdmin() ? children : <p className="mt-6 text-neutral-400">Only the server’s admins see {what}.</p>
}
