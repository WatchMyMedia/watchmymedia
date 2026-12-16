import { useEffect } from 'react'
import { makingLine, recapFailed, recapMadeBy } from '../../../src/lib/ai/recap'
import { isAIUnavailable } from '../../../src/lib/ai/words'
import { useFocus } from '../../app/hooks'
import { Button } from '../../ui/Button'
import { SidePanel } from '../../ui/Overlays'
import { problemWords } from '../../ui/problemWords'
import { AIProblem, MadeBy, Waiting } from './AIParts'
import { RECAP_TV_REST, recapUpTo } from './aiWords'
import type { RecapState } from './useRecap'

/**
 * The story so far, in a wide side panel over the show's page: up to the
 * last episode the person finished, then what happened in it, and the line
 * saying AI made it from what the server has of the show up to there.
 * Resume (the page's Play for the episode on top) is focused; Return or
 * Close goes back to Recap. A story longer than the panel scrolls above
 * the buttons, and ▲ from them reaches it. While it is made, lines stand where the story
 * will be and the line under them says what is read, and after a while that
 * the model is still working; when it couldn't be made, it says so here,
 * with Try again.
 */
export function RecapPanel({ recap, resume, onResume }: { recap: RecapState; resume?: string; onResume(): void }) {
  const r = recap.recap
  const focus = useFocus()
  // Try again goes while the recap is made: focus moves to what is left, not out of the panel.
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body) focus.focusFirst(document.querySelector('.ai-recap'))
  })
  const actions = (first: 'resume' | 'again') => <div className="ai-panel__actions">
    {first === 'again' && <Button id="recap/again" variant="primary" autoFocus onPress={recap.retry}>Try again</Button>}
    {resume && <Button id="recap/resume" variant={first === 'resume' ? 'primary' : 'ghost'} icon="play" autoFocus={first === 'resume'} onPress={() => { recap.close(); onResume() }}>{resume}</Button>}
    <Button id="recap/close" autoFocus={first === 'resume' && !resume} onPress={recap.close}>Close</Button>
  </div>

  let body
  let foot
  if (recap.error !== undefined && !recap.making) {
    const gone = isAIUnavailable(recap.error)
    body = <AIProblem title="Couldn’t make the recap" body={gone ? 'Recap isn’t on for you any more. Nothing was sent.' : `${problemWords(recap.error).body} Nothing was saved, and your place in the show is unchanged.`}/>
    foot = actions(gone ? 'resume' : 'again')
  } else if (recap.making || !r || r.state === 'none') {
    body = <Waiting line={makingLine(r?.summaries ?? 0)} lines={[96, 88, 92, 60]}/>
    foot = actions('resume')
  } else if (r.state === 'failed') {
    const w = recapFailed(r.failure)
    body = <AIProblem title={w.title} body={w.body}/>
    foot = actions('again')
  } else {
    const by = recapMadeBy(r.upTo)
    body = <>
      <h3 className="ai-panel__head">{recapUpTo(r.upTo)}</h3>
      {r.story && <p className="ai-panel__text">{r.story}</p>}
      {r.lastTime && r.upTo && <>
        <h3 className="ai-panel__head">Last time · {r.upTo.title}</h3>
        <p className="ai-panel__text">{r.lastTime}</p>
      </>}
      <MadeBy bold={by.bold} rest={RECAP_TV_REST}/>
    </>
    foot = actions('resume')
  }
  // The story scrolls between the title and the actions, which stay in view.
  return <SidePanel title="The story so far" wide className="ai-recap" onClose={recap.close} foot={foot}>{body}</SidePanel>
}
