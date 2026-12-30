import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { featuresSeenQuery, markFeaturesSeen, putAwayOf } from '../../api/features'
import { serverQuery } from '../../api/queries'
import { useAuth } from '../../authContext'
import { BASICS, CARDS } from '../../lib/features'
import { setupGuide } from '../../lib/featuresPage'
import { addedWords, homeStrip, stepsLeftWords } from '../../lib/featuresSeen'
import { HrefLink } from '../settings/Frame'
import { useNow } from '../useNow'
import { entryView, useReplies } from './replies'

// Dismissing the setup strip is kept in this browser, for this admin: the
// server keeps the version a strip was last dismissed on, which a new
// account starts at, so it can't say this strip was dismissed.
const STEPS_DISMISSED = 'wmm.homeSetupStepsDismissed'

function stepsDismissed(user: number | undefined): boolean {
  try {
    return user !== undefined && (JSON.parse(localStorage.getItem(STEPS_DISMISSED) ?? '[]') as unknown[]).includes(user)
  } catch {
    return false
  }
}
function dismissSteps(user: number | undefined) {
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
 * once. Each opens Setup & features, and Dismiss ends it.
 */
export function HomeStrips() {
  const auth = useAuth()
  const qc = useQueryClient()
  const user = auth.user?.id
  const replies = useReplies(BASICS)
  const seen = useQuery(featuresSeenQuery)
  const server = useQuery(serverQuery)
  const [dismissed, setDismissed] = useState(() => stepsDismissed(user))
  const [gone, setGone] = useState(false)
  const now = useNow()
  const guide = setupGuide(BASICS.map((basic) => {
    const v = entryView(basic, replies, now, user)
    return { basic, view: v.kind === 'state' ? v : { kind: v.kind } }
  }), putAwayOf(replies.data.settings) ?? [])
  if (gone || guide.waiting || seen.isPending) return null
  const strip = homeStrip({
    libraries: 0, tmdb: true,
    stepsLeft: guide.left.map((b) => b.short),
    stepsDismissed: dismissed,
    seen: seen.data ?? undefined,
    running: server.data?.version,
    cards: CARDS,
  })
  if (!strip || strip.kind === 'tmdb') return null
  const dismiss = () => {
    if (strip.kind === 'steps') { dismissSteps(user); setDismissed(true); return }
    setGone(true)
    markFeaturesSeen({ strip: true }).then(() => qc.invalidateQueries({ queryKey: featuresSeenQuery.queryKey }), () => setGone(false))
  }
  const gold = strip.kind !== 'steps'
  const open = strip.kind === 'steps' ? 'See them' : strip.kind === 'version' ? 'See what’s new' : 'Open it'
  return (
    <div role="status" className={`mb-5 flex flex-wrap items-center gap-x-4 gap-y-2.5 rounded-xl border p-4 text-sm text-neutral-300 ${gold ? 'border-accent/40 bg-accent/10' : 'border-line bg-surface'}`}>
      <p className="min-w-0 flex-1 basis-64">
        {strip.kind === 'steps' && <><strong className="text-neutral-100">{strip.left.length === 1 ? '1 setup step left:' : `${strip.left.length} setup steps left:`}</strong> {stepsLeftWords(strip.left)}.</>}
        {strip.kind === 'version' && <><strong className="text-neutral-100">New in {strip.version}:</strong> {addedWords(strip.names)}.</>}
        {strip.kind === 'page' && <><strong className="text-neutral-100">New: Setup &amp; features</strong> shows what this server can do and what is left to set up.</>}
      </p>
      <div className="flex flex-wrap gap-2">
        <HrefLink href="/settings/features" className="btn">{open}</HrefLink>
        <button type="button" className="inline-flex min-h-[44px] items-center rounded-md px-3.5 text-sm text-neutral-300 hover:bg-surface-2 hover:text-neutral-100" onClick={dismiss}>Dismiss</button>
      </div>
    </div>
  )
}
