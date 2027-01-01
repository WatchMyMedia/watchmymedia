import { useEffect, useLayoutEffect, useRef } from 'react'
import { nothingFocused } from '../../app/focus'
import { useFocus } from '../../app/hooks'

/**
 * Focus never rests on nothing in either player while there is something to
 * hold it: the next key would do nothing that is seen. What has it can go by
 * itself (Skip, Go live once a recording has ended, Don't record it once it is
 * pressed), and focus then goes to the control before it in its row, else to
 * `holder`: the id of what holds focus now, or nothing while the controls are
 * hidden or something is open over them. It looks after every change to the
 * screen, so call it after whatever puts focus somewhere on purpose.
 */
export function useKeepFocus(holder: string | undefined) {
  const focus = useFocus()
  const before = useRef<string>(undefined)
  // Not as the screen first draws: the shell gives it its focus memory after this, and focuses the first control itself.
  const drawn = useRef(false)
  useEffect(() => {
    drawn.current = true
    const onFocus = (e: FocusEvent) => { before.current = ((e.target as Element).previousElementSibling as HTMLElement | null)?.dataset?.focus }
    document.addEventListener('focusin', onFocus)
    return () => document.removeEventListener('focusin', onFocus)
  }, [])
  useLayoutEffect(() => {
    // The controls went, not one of them: they start again from `holder`.
    if (!holder) before.current = undefined
    else if (drawn.current && nothingFocused() && !(before.current && focus.focusId(before.current))) focus.focusId(holder)
  })
}
