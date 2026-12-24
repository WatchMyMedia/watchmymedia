import { Icon } from '../../../components/Icon'

/** What stands beside something that went wrong, so its colour isn't the only thing that says how badly. */
export function SeverityIcon({ severity, size, label, className = '' }: { severity: 'error' | 'warning' | 'mark'; size: number; label?: string; className?: string }) {
  const shared = { size, label, strokeWidth: 2.2 }
  // A circle with an exclamation mark is the i's, turned over.
  if (severity === 'error') return <Icon {...shared} name="info" className={`rotate-180 ${className}`} />
  return <Icon {...shared} name={severity === 'warning' ? 'warning' : 'flag'} className={className} />
}
