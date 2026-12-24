import { useState, type Ref } from 'react'
import { useEndLogKey, useMakeLogKey } from '../../../api/serverLog'
import { AskedLine, AskFirst } from '../../../components/activity/AskFirst'
import { useTakesFocus } from '../../../components/activity/focus'
import { Disclosure } from '../../../components/activity/Parts'
import { askedText, quietLink, smallButton } from '../../../components/activity/styles'
import { DoneTick } from '../../../components/Icon'
import { GuardedCaption } from '../../../components/settings/Frame'
import { useCopy } from '../../../components/useCopy'
import { useNow } from '../../../components/useNow'
import { relativeTime } from '../../../lib/format'
import { assistantPrompt, ENDINGS, followCommand, KEY_VARIABLE, maskedKey, type LogKeyInfo } from '../../../lib/logWords'
import { isThisComputerOnly, pageOrigin } from '../../../lib/serverAddress'

/** The server takes no longer name. */
const LONGEST_NAME = 80

const sameKey = (a: LogKeyInfo | undefined, b: LogKeyInfo | undefined) => !!a && !!b && a.name === b.name && a.hint === b.hint

/**
 * The key that reads the log and nothing else, for an assistant or a script:
 * made while detailed logging is on, told once, and masked from then on. What
 * is copied has the key in it only while it is still being shown.
 */
export function Assistant({ on, info }: { on: boolean; info?: LogKeyInfo }) {
  const [asking, setAsking] = useState<'make' | { end: LogKeyInfo }>()
  const [told, setTold] = useState<{ key: string; info: LogKeyInfo }>()
  // Ended, or another made in its place, it has nothing more to open.
  const key = sameKey(told?.info, info) ? told?.key : undefined
  // Nor is there anything to ask about one that has ended.
  if (typeof asking === 'object' && !sameKey(asking.end, info)) setAsking(undefined)
  // The button pressed goes with the press: focus goes to the key that came, or to the panel it was in.
  const [came, setCame] = useState<'made' | 'hidden' | 'ended'>()
  const close = (then?: 'made' | 'ended') => {
    setAsking(undefined)
    if (then) setCame(then)
  }
  const made = useTakesFocus<HTMLParagraphElement>(came === 'made' && !!key)
  const heading = useTakesFocus<HTMLHeadingElement>(came === 'hidden' || (came === 'ended' && !info))
  return (
    <section aria-labelledby="h-out" className="panel p-4">
      <h2 id="h-out" ref={heading} tabIndex={-1} className="text-[15.5px] font-[650] outline-none">
        Let an assistant follow it
      </h2>
      <p className="mt-1.5 text-[13px] text-neutral-400">
        A key that can read this log and nothing else. Claude Code or a script follows the log with it while you use the apps, and it stops working when detailed logging turns off. What it reads names nobody who has an account here. File names stay, and so can other people’s names.
      </p>
      {info ? (
        <Follow
          // Hidden, it is forgotten here too, with what was copied while it showed.
          key={key ? 'shown' : 'hidden'}
          info={info}
          shown={key}
          words={made}
          onHide={() => {
            setTold(undefined)
            setCame('hidden')
          }}
          onEnd={() => setAsking({ end: info })}
        />
      ) : on ? (
        <button type="button" onClick={() => setAsking('make')} className={`${smallButton} mt-3`}>
          Make a key
        </button>
      ) : (
        <p className="mt-3 text-[13px] text-neutral-300">Turn detailed logging on to make a key.</p>
      )}
      {asking === 'make' && <MakeKey onMade={setTold} onClose={close} />}
      {typeof asking === 'object' && <EndKey name={asking.end.name} onClose={close} />}
    </section>
  )
}

/** The ref of what is there to be copied by hand, selected as it comes. */
const selected = (el: HTMLElement | null) => {
  if (el) window.getSelection()?.selectAllChildren(el)
}

function Follow({ info, shown, words, onHide, onEnd }: { info: LogKeyInfo; shown?: string; words: Ref<HTMLParagraphElement>; onHide: () => void; onEnd: () => void }) {
  const now = useNow(30_000)
  const { copied, refused, copy } = useCopy()
  const origin = pageOrigin()
  const inPlace = `"$${KEY_VARIABLE}"`
  const command = followCommand(shown ?? inPlace, origin)
  const prompt = assistantPrompt(command, origin, !!shown)
  const button = (text: string, label: string) => (
    <button type="button" onClick={(e) => void copy(text, e.currentTarget)} className={smallButton}>
      {copied === text ? <span><DoneTick />Copied</span> : label}
    </button>
  )
  return (
    <>
      {shown && (
        <div className="mt-3 rounded-lg border border-accent/40 bg-accent/[.06] px-3.5 py-3">
          <p ref={words} tabIndex={-1} className="text-[13px] text-neutral-200 outline-none">
            <b className="font-semibold">This is the only time the key is shown.</b> Copy it now, or one of the two under it, which have it in them.
          </p>
          <p className="mt-2 select-all font-mono text-[12.5px] text-neutral-100 [overflow-wrap:anywhere]">{shown}</p>
          <div className="mt-2.5 flex flex-wrap gap-2">
            {button(shown, 'Copy the key')}
            <button type="button" onClick={onHide} className={smallButton}>
              Hide it
            </button>
          </div>
        </div>
      )}
      <pre aria-label="The command that follows the log" tabIndex={0} className="mt-3 overflow-x-auto rounded-lg border border-line-2 bg-ground px-3.5 py-3 font-mono text-xs leading-[1.6] text-neutral-300">
        {followCommand(shown ? maskedKey(info) : inPlace, origin, ' \\\n  ')}
      </pre>
      {/* One above the other: side by side, one that turns to Copied would move the other under the pointer. */}
      <div className="mt-2.5 flex flex-col items-start gap-2">
        {button(command, 'Copy the command')}
        {button(prompt, 'Copy a prompt for Claude')}
      </div>
      <p role="status" className="sr-only">
        {copied === undefined ? '' : copied === shown ? 'Key copied.' : copied === command ? 'Command copied.' : 'Prompt copied.'}
      </p>
      {refused && (
        <>
          <p role="alert" className="mt-2.5 text-[13px] text-red-400">
            This browser didn’t let the page copy it. It’s selected here, to copy yourself.
          </p>
          <pre key={refused} ref={selected} tabIndex={0} aria-label="What to copy" className="mt-2 max-h-48 select-all overflow-y-auto whitespace-pre-wrap rounded-lg border border-line-2 bg-ground px-3.5 py-3 font-mono text-xs leading-[1.6] text-neutral-100 [overflow-wrap:anywhere]">
            {refused}
          </pre>
        </>
      )}
      {!shown && (
        <p className="mt-2.5 text-[13px] text-neutral-400">
          The key, <span className="whitespace-nowrap font-mono text-xs">{maskedKey(info)}</span>, was shown once, so {KEY_VARIABLE} stands in its place. If you didn’t keep it, end this one and make another.
        </p>
      )}
      {isThisComputerOnly(origin) && <p className="mt-2.5 text-[13px] text-warn">That address only works on this computer. To follow the log from another, open this page at the address your apps use, and copy it there.</p>}
      <p className="mt-3 text-[13px] text-neutral-400">
        {info.lastUsedAt ? `Read ${relativeTime(info.lastUsedAt, now)} by ` : 'Not read yet by '}
        <b className="font-semibold text-neutral-300 [overflow-wrap:anywhere]">{info.name}</b>.{' '}
        <button type="button" onClick={onEnd} className={quietLink}>
          End this key…
        </button>
      </p>
      <Disclosure name="If it stops reading">
        <div className="tech-body text-[13px]">
          <p className="text-neutral-400">Its last line says why.</p>
          <dl className="mt-2.5 flex flex-col gap-2.5">
            {ENDINGS.map((e) => (
              <div key={e.ended}>
                <dt className="font-mono text-xs text-neutral-400">{e.ended}</dt>
                <dd className="mt-0.5 text-neutral-300">{[e.why, e.then, e.again && 'Run it again from the last line it read.'].filter(Boolean).join(' ')}</dd>
              </div>
            ))}
          </dl>
        </div>
      </Disclosure>
    </>
  )
}

function MakeKey({ onMade, onClose }: { onMade: (made: { key: string; info: LogKeyInfo }) => void; onClose: (then?: 'made') => void }) {
  const make = useMakeLogKey()
  const [name, setName] = useState('')
  return (
    <AskFirst title="Make a key for the log" confirm="Make the key" doing="Making the key…" act={async () => onMade(await make.mutateAsync(name.trim()))} onDone={() => onClose('made')} onClose={() => onClose()}>
      <AskedLine label="Where will you use it?" value={name} onChange={setName} most={LONGEST_NAME} needed placeholder="Robin’s MacBook" />
      <p className="text-[13px] text-neutral-400">The name tells you later what reads the log. The key is shown once, and there is one at a time.</p>
      <GuardedCaption className="block" />
    </AskFirst>
  )
}

function EndKey({ name, onClose }: { name: string; onClose: (then?: 'ended') => void }) {
  const end = useEndLogKey()
  return (
    <AskFirst title="End this key?" confirm="End the key" doing="Ending…" act={() => end.mutateAsync()} onDone={() => onClose('ended')} onClose={() => onClose()}>
      <p className={askedText}>Whatever reads the log with the key for {name} stops at once. You can make another while detailed logging is on.</p>
    </AskFirst>
  )
}
