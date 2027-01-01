import { useRef, type HTMLAttributes, type RefObject } from 'react'
import { useSlide, type SlideName } from './motion'

/** An element that slides or fades in when it is drawn and out when it goes (motion.ts); with no `how`, at once. */
export function Slide({ as = 'div', how, ...props }: { as?: 'div' | 'aside' | 'section' | 'header' | 'p' | 'span'; how?: SlideName } & HTMLAttributes<HTMLElement>) {
  const ref = useRef<HTMLElement>(null)
  useSlide(ref, how)
  const Tag = as as 'div'
  return <Tag {...props} ref={ref as RefObject<HTMLDivElement | null>}/>
}

/** The shade behind the controls at the top or the foot, which gives their bare words their contrast. */
export function Shade({ at, moves = true }: { at: 'top' | 'bottom'; moves?: boolean }) {
  return <Slide how={!moves ? undefined : at === 'top' ? 'shadeTop' : 'shadeBottom'} className={`pc-shade pc-shade--${at}`} aria-hidden="true"/>
}
