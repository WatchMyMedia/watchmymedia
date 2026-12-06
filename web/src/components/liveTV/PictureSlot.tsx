import { useContext } from 'react'
import { LiveSlotContext } from './liveChrome'

/** The place in the guide's side panel the playing picture lies over, 16:9 while it is there. */
export function PictureSlot({ shown }: { shown: boolean }) {
  const slot = useContext(LiveSlotContext)
  return <div ref={slot} aria-hidden="true" className={shown ? 'aspect-video bg-black' : 'hidden'} />
}
