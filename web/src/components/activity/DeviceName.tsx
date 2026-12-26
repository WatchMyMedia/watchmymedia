import type { components } from '../../api/schema'
import { deviceName } from '../../lib/activityWords'

/** A device where Stats names one: what a reason for converting mostly came from, and how soon plays start on each. */
export function DeviceName({ device }: { device: Pick<components['schemas']['ActivityDevice'], 'id' | 'name'> }) {
  return <>{deviceName(device)}</>
}
