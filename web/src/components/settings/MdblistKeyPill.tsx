import { mdblistKeyState } from '../../lib/listsSettings'
import type { components } from '../../api/schema'
import { Pill } from './Frame'

type KeyFields = Pick<components['schemas']['Settings'], 'listsMdblistConfigured' | 'listsMdblistKeyRefused' | 'listsMdblistKeyHint'>

/**
 * The MDBList key's state, drawn the same on Lists and Ratings, which share
 * the key. A refused key is an error: nothing is fetched from MDBList until
 * it accepts one.
 */
export function MdblistKeyPill({ s }: { s: KeyFields }) {
  const key = mdblistKeyState(s)
  if (key === 'refused') return <Pill tone="err">Key refused</Pill>
  if (key === 'saved') return <Pill tone="ok">Key saved{s.listsMdblistKeyHint ? ` · ${s.listsMdblistKeyHint}` : ''}</Pill>
  return <Pill tone="off">No key</Pill>
}
