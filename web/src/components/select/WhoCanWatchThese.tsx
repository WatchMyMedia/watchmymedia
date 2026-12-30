import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { invalidateLimits, setUserLimitTitles, severalViewers, severalViewersQuery } from '../../api/limits'
import { usersQuery } from '../../api/queries'
import { visibleConfirmationError, withConfirm } from '../../api/withConfirm'
import { kindCounts, limitedTitles, type SelectedTitle } from '../../lib/bulk'
import { limitsRefusal, type TitleRule } from '../../lib/limits'
import { afterRule, canWatchWords, severalLede, severalMembers, severalReason, severalRule, severalSavedWords, severalTitle, watchable, type Member, type Seen } from '../../lib/limitsSeveral'
import { possessive } from '../../lib/usersSettings'
import { Avatar } from '../activity/Avatar'
import { Dialog } from '../Dialog'
import { DoneTick } from '../Icon'
import { Button, LoadingRows, LockIcon, Message } from '../settings/Frame'
import { errorText, useAway } from '../settings/hooks'

type Limited = ReturnType<typeof limitedTitles>

/**
 * Who can watch…, for admins with several movies and shows ticked: every
 * member with how many of them they can watch and why, and a choice that is
 * made for all of them at once and saves as it is made. Nothing is pressed
 * for someone the titles differ for.
 */
export function WhoCanWatchThese({ titles, onClose }: { titles: readonly SelectedTitle[]; onClose: () => void }) {
  // The titles as they were when it opened: a scan or a filter behind it doesn't change what it asks about.
  const [limited] = useState(() => limitedTitles(titles))
  const [ticked] = useState(titles.length)
  const [read, setRead] = useState(0)
  const viewers = useQuery(severalViewersQuery(limited, setRead))
  const users = useQuery(usersQuery)
  const { away, confirmed } = useAway()
  // What a save changed, by person; the rest is as it was read.
  const [saved, setSaved] = useState<ReadonlyMap<number, Seen[]>>(new Map())
  const members = useMemo(() => severalMembers(viewers.data ?? []), [viewers.data])
  const n = limited.length
  const left = ticked - n
  const again = () => {
    setSaved(new Map())
    setRead(0)
    void viewers.refetch()
  }

  return (
    <Dialog title={severalTitle(kindCounts(limited.map((t) => ({ ...t, watched: false, partway: false }))), n === 1 ? limited[0].title : undefined)} subtitle={severalLede(n)} onClose={onClose} width="max-w-[52rem]">
      <div className="px-6 pt-3 pb-6 max-sm:px-4">
        {left > 0 && (
          <p className="mb-3 text-sm text-warn">
            {left} of the {ticked} selected {left === 1 ? 'isn’t' : 'aren’t'} here: only a movie or show in the library, matched to its details, can be allowed or hidden by name.
          </p>
        )}
        {viewers.isFetching ? (
          <>
            <LoadingRows rows={3} />
            {n > 10 && (
              <div role="status" className="mt-3 flex items-center gap-3 text-sm text-neutral-400">
                Checking who can watch: {read} of {n}
                <span className="meter max-w-60 flex-1" aria-hidden="true">
                  <i style={{ width: `${Math.round((read / n) * 100)}%` }} />
                </span>
              </div>
            )}
          </>
        ) : viewers.isError ? (
          <Message tone="err" title="Couldn’t read who can watch these" actions={<Button small onClick={again}>Try again</Button>}>
            {errorText(viewers.error)}
          </Message>
        ) : members.length === 0 ? (
          <Message>Everyone on this server is an admin, and admins can always watch everything.</Message>
        ) : (
          <div className="divide-y divide-line-2 rounded-[10px] border border-line-2 bg-ground">
            {members.map((m) => (
              <MemberRow
                key={m.userId}
                member={{ ...m, seen: saved.get(m.userId) ?? m.seen }}
                titles={limited}
                limits={users.data?.items.find((u) => u.id === m.userId)?.limits}
                onSaved={(seen) => setSaved((was) => new Map(was).set(m.userId, seen))}
                onLost={again}
              />
            ))}
          </div>
        )}
        <p className="mt-3.5 text-sm leading-relaxed text-neutral-400">A title in a folder that is off for someone stays hidden for them: a name wins over the rating, not over folders or quality.</p>
        <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-4">
          <p className="mr-auto text-[13px] text-neutral-400">
            Each choice saves as you make it.
            {away && !confirmed && (
              <span className="ml-1.5 inline-flex items-center gap-1.5 text-amber-300">
                <LockIcon />
                Away from home, the first change asks for your password.
              </span>
            )}
          </p>
          <Button variant="primary" onClick={onClose} className="max-sm:w-full">
            Done
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

const RULES: readonly TitleRule[] = ['follow', 'allow', 'hide']

/** One person: how many of the titles they can watch, why, and the choice for all of them. */
function MemberRow({ member: m, titles, limits, onSaved, onLost }: { member: Member; titles: Limited; limits?: { ratingBand?: string; maxQuality?: string }; onSaved: (seen: Seen[]) => void; onLost: () => void }) {
  const qc = useQueryClient()
  const [pending, setPending] = useState<TitleRule | null>(null)
  const [done, setDone] = useState<string | null>(null)
  const [failed, setFailed] = useState<{ title: string; text: string; rule: TitleRule } | null>(null)
  const rule = pending ?? severalRule(m.seen)
  const n = titles.length
  const none = m.seen.every((s) => s.reason === 'noLimits')
  const allNamed = severalRule(m.seen) === 'allow' && watchable(m.seen) === n

  const choose = async (next: TitleRule) => {
    if (pending !== null) return
    setPending(next)
    setDone(null)
    setFailed(null)
    try {
      const state = await withConfirm(() => setUserLimitTitles(m.userId, titles, next === 'follow' ? 'clear' : next), 'change what this person can watch')
      invalidateLimits(qc, m.userId)
      const seen = await afterSave(m, titles, next, !!state.limits)
      if (!seen) return onLost()
      onSaved(seen)
      setDone(severalSavedWords(m.name, next, seen))
    } catch (error) {
      if (!visibleConfirmationError(error)) return
      const r = limitsRefusal(error, m.name, 'title', 'as before')
      setFailed({ title: r.title, text: r.reload ? 'Your choice wasn’t saved. Try again to make it over theirs.' : r.text, rule: next })
    } finally {
      setPending(null)
    }
  }

  const label = (r: TitleRule) => (r === 'allow' ? 'Always allow' : r === 'hide' ? 'Always hide' : none ? 'No limits' : `Follow ${possessive(m.name)} limits`)
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3.5">
      <Avatar name={m.name} />
      <div className="min-w-0 flex-[1_1_220px]">
        <h3 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[15px] font-semibold">
          {m.name}
          <span className={`pill min-h-[22px] text-xs ${allNamed ? 'pill-gold' : ''}`}>{canWatchWords(m.seen)}</span>
        </h3>
        {done ? (
          <p role="status" className="mt-0.5 text-[13px] text-accent">
            <DoneTick />
            Saved. {done}
          </p>
        ) : (
          <p className="mt-0.5 text-[13px] text-neutral-400">{severalReason(m.name, m.seen, { band: limits?.ratingBand, maxQuality: limits?.maxQuality })}</p>
        )}
        {failed && (
          <Message tone="err" className="mt-2" title={failed.title} actions={<Button small onClick={() => void choose(failed.rule)}>Try again</Button>}>
            {failed.text}
          </Message>
        )}
      </div>
      <span role="group" aria-label={n === 1 ? `${titles[0].title} for ${m.name}` : `These ${n} for ${m.name}`} className="seg max-md:flex max-md:w-full max-md:flex-wrap max-md:[&>*]:min-h-11 max-md:[&>*]:flex-auto max-md:[&>*]:justify-center md:[&>*]:min-h-9">
        {RULES.filter((r) => r !== 'allow' || !none).map((r) => (
          <button key={r} type="button" aria-pressed={rule === r} disabled={pending !== null} onClick={() => void (rule === r || choose(r))} className="disabled:cursor-default">
            {label(r)}
          </button>
        ))}
      </span>
    </div>
  )
}

/** The person's titles after a save, asking the server only about those it alone knows; none when it didn't answer. */
async function afterSave(m: Member, titles: Limited, rule: TitleRule, limited: boolean): Promise<Seen[] | undefined> {
  const seen = m.seen.map((s) => afterRule(s, rule, limited))
  const ask = titles.filter((_, i) => !seen[i])
  if (ask.length === 0) return seen as Seen[]
  try {
    const fresh = severalMembers(await severalViewers(ask)).find((x) => x.userId === m.userId)
    if (!fresh) return undefined
    let next = 0
    return seen.map((s) => s ?? fresh.seen[next++])
  } catch {
    return undefined
  }
}
