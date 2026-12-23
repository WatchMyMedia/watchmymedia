import type { MoreItem } from '../MoreMenu'

/** A filter's choices, the one in force ticked, for its chip's menu. */
export function choices<T>(options: readonly (readonly [T, string])[], current: T, onPick: (value: T) => void): MoreItem[] {
  return options.map(([value, label]) => ({ label, id: `${label} ${String(value)}`, one: true, checked: value === current, onSelect: () => onPick(value) }))
}
