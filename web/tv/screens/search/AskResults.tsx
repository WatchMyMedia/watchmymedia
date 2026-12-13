import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { askQuery, filterLibrary, type AskAnswer } from '../../../src/api/ai'
import type { Requestable } from '../../../src/api/requests'
import type { components } from '../../../src/api/schema'
import { canRemovePart, noneWords, resultsNote, unclearWords, withoutPart } from '../../../src/lib/ai/ask'
import { isAIUnavailable } from '../../../src/lib/ai/words'
import { leadFact } from '../../../src/lib/score'
import { useFocus, useMediaUrls } from '../../app/hooks'
import { Button } from '../../ui/Button'
import { Card } from '../../ui/Card'
import { Icon } from '../../ui/Icon'
import { FactText } from '../../ui/Marks'
import { problemWords } from '../../ui/problemWords'
import { AIEyebrow, AIProblem, MadeBy, Waiting } from '../ai/AIParts'
import { useAIRefused, useFeature } from '../ai/useAI'
import { titleMarks } from '../browse/titleMarks'
import { ASK_LANDING, ASK_READING, ASK_TV_MADE_BY, askItemFacts, chipWords } from './askState'
import { NotInLibraryCard } from './NotInLibraryCard'
import { ResultsRow } from './ResultsRow'

type BrowseItem = components['schemas']['BrowseItem']

/**
 * Ask's answer in Search's results column: what the question was read as
 * (chips; OK on one takes it off, which asks the library again and never
 * the AI service), the line that says AI made them, and the library's
 * titles that fit, why none do, or plain title matches when it couldn't be
 * read. Failures are drawn here, in the server's words. The answer is
 * asked once for these words; Return, a redraw or a reconnect never asks
 * again.
 */
export function AskResults({ question, edited, onEdited, onOpen, onRequest, onSearchTitles }: {
  question: string
  /** The answer after filters came off, kept with the Search. */
  edited?: AskAnswer
  onEdited(answer: AskAnswer | undefined): void
  onOpen(item: BrowseItem): void
  onRequest(item: Requestable): void
  /** Turn the offer down for these words: the plain results come back. */
  onSearchTitles(): void
}) {
  const qc = useQueryClient()
  const focus = useFocus()
  const media = useMediaUrls()
  const refused = useAIRefused()
  // Ask again goes once Ask has gone for this person, as after a refused key; the answer stays to say why.
  const askOn = useFeature('ask')
  // Kept for the session: a Search left and come back to finds it without asking again.
  const asked = useQuery({ ...askQuery(question), gcTime: Infinity, retry: false, retryOnMount: false })
  const [busy, setBusy] = useState<string>()
  const [error, setError] = useState<string>()
  const [focused, setFocused] = useState<BrowseItem>()
  const a = edited ?? asked.data
  const gone = asked.isError && isAIUnavailable(asked.error)
  useEffect(() => { if (asked.isError) refused(asked.error) }, [asked.isError, asked.error, refused])

  // Ask was pressed on the offer's row: its waiting row, drawn in its place, keeps focus.
  useEffect(() => {
    if (asked.isPending && (!document.activeElement || document.activeElement === document.body)) focus.focusId('search/ask/go')
  }, [asked.isPending, focus])

  // The answer took the place of the waiting row that had focus: focus goes to what came, not back to the keyboard.
  useEffect(() => {
    if (!a && !asked.isError) return
    if (document.activeElement && document.activeElement !== document.body) return
    for (const group of ASK_LANDING) {
      const el = document.querySelector<HTMLElement>(`[data-ask-land="${group}"]`)
      if (el && focus.focusFirst(el)) return
    }
  }, [a, asked.isError, focus])

  const askAgain = () => { onEdited(undefined); void qc.resetQueries({ queryKey: askQuery(question).queryKey }) }
  const takeOff = (part: string) => {
    if (!a?.filter || busy) return
    setBusy(part)
    setError(undefined)
    filterLibrary(withoutPart(a.filter, part), question).then((next) => {
      onEdited(next)
      // The chip went: focus moves to the one now in its place, else the first title.
      requestAnimationFrame(() => {
        const chips = document.querySelector<HTMLElement>('[data-ask-land="search/ask/chips"]')
        if (!focus.focusFirst(chips)) focus.focusFirst(document.querySelector<HTMLElement>('[data-ask-land="search/ask/items"]'))
      })
    }, (e: unknown) => {
      if (!refused(e)) setError('Couldn’t take that filter off. The titles shown are unchanged.')
    }).finally(() => setBusy(undefined))
  }

  // While it is read: the row that was pressed keeps focus, and under it
  // lines stand where the answer will be, with what is being done.
  if (asked.isPending && !edited) {
    return <div className="search-askq" data-vitem>
      <button type="button" data-focus="search/ask/go" data-edge aria-busy="true" className="search-rowi search-rowi--busy">
        <Icon name="ai"/>
        <span className="search-rowi__text"><span className="search-rowi__title">Ask: {question}</span></span>
      </button>
      <Waiting line={ASK_READING} lines={[62, 94, 78]} className="search-ask__wait"/>
    </div>
  }

  if (!a) {
    return <div className="search-askq" data-vitem data-ask-land="search/ask/again">
      <AIProblem title="Couldn’t turn that into a search" body={gone ? 'Ask the library isn’t on for you any more. Nothing was sent.' : problemWords(asked.error).body}>
        <div className="tv-actions search-ask__actions" data-edge>
          {!gone && <Button id="search/ask/again" variant="primary" onPress={askAgain}>Ask again</Button>}
          <Button id="search/ask/titles" onPress={onSearchTitles}>Search titles instead</Button>
        </div>
      </AIProblem>
    </div>
  }

  const read = a.outcome !== 'unclear' && a.filter
  const shown = focused && a.items.includes(focused) ? focused : a.items[0]
  const card = (item: BrowseItem, id: string) => {
    const marks = titleMarks(item)
    return <span className="search-ask__cell" onFocus={() => setFocused(item)}>
      <Card id={id} variant="poster" title={item.title} image={media.imageUrl(item.posterPath, 'w342')} progress={marks.progress} count={marks.count} done={marks.done}
        label={[item.title, askItemFacts(item), marks.spoken].filter(Boolean).join(', ')} onPress={() => onOpen(item)}/>
    </span>
  }
  const score = shown ? leadFact(shown) : ''
  const facts = shown && <div className="search-ask__focused" aria-hidden="true">
    <p className="search-ask__focused-title">{shown.title}</p>
    <p className="search-ask__focused-facts">{askItemFacts(shown)}{score ? <>{askItemFacts(shown) ? ' · ' : ''}<FactText fact={score}/></> : null}</p>
  </div>

  return <>
    {read && <div className="search-readas" data-vitem>
      <div className="search-readas__chips" data-group="search/ask/chips" data-ask-land="search/ask/chips" data-edge role="group" aria-label="What your question was read as">
        <AIEyebrow>Read as</AIEyebrow>
        {a.parts.map((p) => {
          const w = chipWords(p)
          const body = <>{w.label && <small>{w.label}</small>}{w.value}</>
          return canRemovePart(p.part)
            ? <button key={`${p.part}-${p.value}`} type="button" data-focus={`search/ask/chip/${p.part}`} className="search-chip" aria-label={w.spoken} aria-busy={busy === p.part || undefined}
              onClick={() => takeOff(p.part)}>{busy === p.part && <span className="tv-spinner" aria-hidden="true"/>}{body}</button>
            : <span key={`${p.part}-${p.value}`} className="search-chip search-chip--fixed">{body}</span>
        })}
      </div>
      <MadeBy bold={ASK_TV_MADE_BY.bold} rest={ASK_TV_MADE_BY.rest}/>
      {error && <p role="alert" className="search-ask__error">{error}</p>}
    </div>}

    {a.outcome === 'unclear' && <div className="search-askq" data-vitem data-ask-land="search/ask/again">
      <AIProblem title={unclearWords(a.failure).title} body={unclearWords(a.failure).body}>
        {askOn && <div className="tv-actions search-ask__actions" data-edge>
          <Button id="search/ask/again" variant="primary" onPress={askAgain}>Ask again</Button>
        </div>}
      </AIProblem>
    </div>}

    {a.items.length > 0 && <div data-ask-land={a.outcome === 'unclear' ? 'search/ask/plain' : 'search/ask/items'} style={{ display: 'contents' }}>
      <ResultsRow id="search/ask/items" title={a.outcome === 'unclear' ? 'Titles with these words' : 'In your library'} count={a.outcome === 'unclear' ? String(a.items.length) : resultsNote(a)}
        items={a.items} itemKey={(i) => `${i.kind}-${i.id}`} cell="var(--poster-w)" visible={4} renderItem={card} foot={facts}/>
    </div>}

    {a.outcome === 'none' && <NoneFits a={a} busy={busy} onWiden={takeOff}/>}

    {a.requestable.length > 0 && <section className="search-nil" data-vitem aria-label="Not in your library">
      <ResultsRow id="search/ask/nil" title="Not in your library" items={a.requestable} itemKey={(r) => `${r.mediaType}-${r.tmdbId}`} cell="var(--poster-w)" visible={4}
        renderItem={(r, id) => <NotInLibraryCard item={r} focusId={id} onPress={() => onRequest(r)}/>}/>
    </section>}
  </>
}

/** Nothing fits every part: why, and a button for each part whose removal finds something. */
function NoneFits({ a, busy, onWiden }: { a: AskAnswer; busy?: string; onWiden(part: string): void }) {
  const w = noneWords(a)
  return <div className="search-askq" data-vitem data-ask-land="search/ask/widen">
    <AIProblem title={w.title} body={w.body}>
      {w.offers.length > 0 && <div className="tv-actions search-ask__actions search-ask__widen" data-edge>
        {w.offers.map((o) => <Button key={o.part} id={`search/ask/widen/${o.part}`} busy={busy === o.part} onPress={() => onWiden(o.part)}>{o.label}</Button>)}
      </div>}
    </AIProblem>
  </div>
}
