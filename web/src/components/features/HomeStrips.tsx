import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { markFeaturesSeen, putAwayOf, useFeaturesSeen, type SeenPart } from '../../api/features'
import { librariesQuery, serverQuery } from '../../api/queries'
import { useAuth } from '../../authContext'
import { BASICS, CARDS } from '../../lib/features'
import { setupGuide } from '../../lib/featuresPage'
import { FEATURES_HREF } from '../../lib/flowOrigin'
import { addedWords, homeStrip, setupStripDismissed, stepsLeftWords } from '../../lib/featuresSeen'
import { HrefLink } from '../settings/Frame'
import { useNow } from '../useNow'
import { entryView, useReplies } from './replies'

// A server that keeps no record of the setup strip's dismissal with the
// account has it kept in this browser, for this admin.
const STEPS_DISMISSED = 'wmm.homeSetupStepsDismissed'

function dismissedHere(user: number | undefined): boolean {
  try {
    return user !== undefined && (JSON.parse(localStorage.getItem(STEPS_DISMISSED) ?? '[]') as unknown[]).includes(user)
  } catch {
    return false
  }
}
function dismissHere(user: number | undefined) {
  if (user === undefined) return
  try {
    const kept = JSON.parse(localStorage.getItem(STEPS_DISMISSED) ?? '[]') as unknown
    const ids = Array.isArray(kept) ? kept : []
    localStorage.setItem(STEPS_DISMISSED, JSON.stringify([...new Set([...ids, user])]))
  } catch { /* Blocked storage: dismissed until the page is reloaded. */ }
}

/**
 * Home's strips for an admin after the TMDB one, one at a time: setup steps
 * left, a version that added a feature, and the page introducing itself
 * once. Each opens Setup & features, and Dismiss ends it, for this admin
 * in every browser where the server keeps it.
 *
 * What was seen comes with the auth status, and the libraries and the
 * server's version are the frame's own replies, so the strips ask for
 * nothing of their own once the setup strip is dismissed: only the setup
 * steps read the settings and Live TV's, while that strip can show.
 */
export function HomeStrips() {
  const auth = useAuth()
  const user = auth.user?.id
  const seen = useFeaturesSeen()
  const kept = setupStripDismissed(seen)
  const [hidden, setHidden] = useState<'steps' | 'strip' | null>(null)
  const [failed, setFailed] = useState(false)
  const stepsDismissed = hidden === 'steps' || (kept ?? dismissedHere(user))
  const replies = useReplies(BASICS, !stepsDismissed, { libraries: librariesQuery })
  const server = useQuery(serverQuery)
  const now = useNow()
  const guide = setupGuide(BASICS.map((basic) => {
    const v = entryView(basic, replies, now, user)
    return { basic, view: v.kind === 'state' ? v : { kind: v.kind } }
  }), putAwayOf(replies.data.settings) ?? [])
  if (hidden === 'strip' || (!stepsDismissed && guide.waiting) || server.isPending) return null
  const strip = homeStrip({
    libraries: 0, tmdb: true,
    stepsLeft: stepsDismissed ? [] : guide.left.map((b) => b.short),
    stepsDismissed,
    seen: seen ?? undefined,
    running: server.data?.version,
    cards: CARDS,
  })
  if (!strip || strip.kind === 'tmdb') return null
  const dismiss = () => {
    setFailed(false)
    const steps = strip.kind === 'steps'
    if (steps && kept === null) { dismissHere(user); setHidden('steps'); return }
    const part: SeenPart = steps ? { setupStrip: true } : { strip: true }
    setHidden(steps ? 'steps' : 'strip')
    markFeaturesSeen(part).then(() => auth.refresh(), () => { setHidden(null); setFailed(true) })
  }
  const gold = strip.kind !== 'steps'
  const open = strip.kind === 'steps' ? 'See them' : strip.kind === 'version' ? 'See what’s new' : 'Open it'
  return (
    <div role="status" className={`mb-5 flex flex-wrap items-center gap-x-4 gap-y-2.5 rounded-xl border p-4 text-sm text-neutral-300 ${gold ? 'border-accent/40 bg-accent/10' : 'border-line bg-surface'}`}>
      <p className="min-w-0 flex-1 basis-64">
        {strip.kind === 'steps' && <><strong className="text-neutral-100">{strip.left.length === 1 ? '1 setup step left:' : `${strip.left.length} setup steps left:`}</strong> {stepsLeftWords(strip.left)}.</>}
        {strip.kind === 'version' && <><strong className="text-neutral-100">New in {strip.version}:</strong> {addedWords(strip.names)}.</>}
        {strip.kind === 'page' && <><strong className="text-neutral-100">New: Setup &amp; features</strong> shows what this server can do and what is left to set up.</>}
        {failed && <span className="mt-1 block text-warn">Couldn’t dismiss this. Try again.</span>}
      </p>
      <div className="flex flex-wrap gap-2">
        <HrefLink href={FEATURES_HREF} className="btn">{open}</HrefLink>
        <button type="button" className="inline-flex min-h-[44px] items-center rounded-md px-3.5 text-sm text-neutral-300 hover:bg-surface-2 hover:text-neutral-100" onClick={dismiss}>Dismiss</button>
      </div>
    </div>
  )
}
