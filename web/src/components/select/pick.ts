/** A card's or a row's part in a selection: ticked or not, and its press. */
export type CardPick = {
  on: boolean
  /** Selecting: a press anywhere ticks it, and its links don't open. */
  mode: boolean
  label: string
  onPress: (e: { shiftKey: boolean }) => void
  /** Waiting its turn in a delete of several. */
  waiting?: boolean
}

/** What a card keeps in its picture's top-left corner (New, a list's rank) gives way to the circle. */
export const cornerClass = (pick?: CardPick) => (pick ? (pick.mode ? 'hidden' : 'group-hover/pick:hidden') : '')

/** Phone width, where the bar shows less and wraps. */
export const PHONE = '(max-width: 767.98px)'
