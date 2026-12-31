import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { invalidateLimits, setUserLimitTitle, titleViewersQuery } from '../api/limits'
import { usersQuery } from '../api/queries'
import { visibleConfirmationError, withConfirm } from '../api/withConfirm'
import { limitsRefusal, nameCanHelp, ruleOf, ruleSavedWords, viewerReason, type TitleRule, type TitleViewer } from '../lib/limits'
import { possessive } from '../lib/usersSettings'
import { Dialog } from './Dialog'
import { Button, HrefLink, LoadingRows, LockIcon, Message, Pill, fieldInput } from './settings/Frame'
import { errorText, useAway } from './settings/hooks'
import { DoneTick } from './Icon'

type Title = { kind: 'movie' | 'show'; id: number; tmdbId: number; title: string; year?: number; rating?: string }

/**
 * More › Who can watch this, for admins on a movie's or a show's page: every
 * member with Can watch or Can't watch and the reason in words, and a choice
 * per person that saves as it is made. Where a name can't help (a folder or
 * the quality is the reason) the row offers that person's folders or
 * quality instead.
 */
export function WhoCanWatchDialog({ title, onClose }: { title: Title; onClose: () => void }) {
  const viewers = useQuery(titleViewersQuery(title.kind, title.id))
  const users = useQuery(usersQuery)
  const { away, confirmed } = useAway()
  const members = (viewers.data?.items ?? []).filter((v) => !v.isAdmin)
  return (
    <Dialog title={`Who can watch ${title.title}?`} onClose={onClose} width="max-w-2xl">
      <div className="px-6 pt-2 pb-6">
        <p className="text-sm text-neutral-400">
          {title.kind === 'movie' ? 'Movie' : 'Show'}{title.year ? ` · ${title.year}` : ''}{title.rating ? <> · <span className="tag text-xs" aria-label={`Rated ${title.rating}`}>{title.rating}</span></> : ' · no rating'}. Admins always can.
        </p>
        {viewers.isPending ? (
          <div className="mt-4"><LoadingRows rows={3} /></div>
        ) : viewers.isError ? (
          <Message tone="err" className="mt-4" title="Couldn’t read who can watch this" actions={<Button small onClick={() => void viewers.refetch()}>Try again</Button>}>{errorText(viewers.error)}</Message>
        ) : members.length === 0 ? (
          <Message className="mt-4">Everyone on this server is an admin, and admins can always watch everything.</Message>
        ) : (
          <div className="mt-4 divide-y divide-line rounded-[10px] border border-line-2 bg-ground">
            {members.map((v) => (
              <ViewerRow key={v.userId} v={v} title={title} limits={users.data?.items.find((u) => u.id === v.userId)?.limits} />
            ))}
          </div>
        )}
        {!title.tmdbId && <p className="mt-3 text-[13px] text-warn">This title isn’t matched yet, so it can’t be allowed or hidden by name.</p>}
        <p className="mt-3.5 text-[13px] text-neutral-400">
          {away && !confirmed && <span className="mr-1 inline-flex items-center gap-1.5 text-amber-300"><LockIcon />Away from home, the first change asks for your password.</span>}
          Each choice saves as you make it.
        </p>
        <div className="mt-4 flex justify-end border-t border-line pt-4">
          <Button variant="primary" onClick={onClose} className="flex-1 sm:flex-none">Done</Button>
        </div>
      </div>
    </Dialog>
  )
}

function ViewerRow({ v, title, limits }: { v: TitleViewer; title: Title; limits?: { ratingBand?: string; maxQuality?: string } }) {
  const qc = useQueryClient()
  const [pending, setPending] = useState<TitleRule | null>(null)
  const [saved, setSaved] = useState<string | null>(null)
  const [failed, setFailed] = useState<{ title: string; text: string; rule: TitleRule } | null>(null)
  const rule = pending ?? ruleOf(v)
  const reason = viewerReason(v, title, { band: limits?.ratingBand, maxQuality: limits?.maxQuality })
  const choose = (next: TitleRule) => {
    setPending(next)
    setSaved(null)
    setFailed(null)
    void withConfirm(() => setUserLimitTitle(v.userId, { type: title.kind, tmdbId: title.tmdbId }, next === 'follow' ? 'clear' : next), 'change what this person can watch')
      .then(async () => {
        invalidateLimits(qc, v.userId)
        const fresh = await qc.fetchQuery(titleViewersQuery(title.kind, title.id))
        const now = fresh.items.find((x) => x.userId === v.userId)
        setSaved(ruleSavedWords(v.name, title.title, next, now?.canWatch ?? next !== 'hide'))
      })
      .catch((error: unknown) => {
        if (!visibleConfirmationError(error)) return
        const r = limitsRefusal(error, v.name, 'title', 'as before')
        // Who can watch it may have changed with theirs.
        if (r.reload) invalidateLimits(qc, v.userId)
        setFailed({ title: r.title, text: r.reload ? r.text : `${v.name} ${v.canWatch ? 'can still' : 'still can’t'} watch ${title.title}. Try again.`, rule: next })
      })
      .finally(() => setPending(null))
  }
  // A folder or the quality is the reason: a name can't bring it back, so the row offers the part that can.
  const part = v.reason === 'folders' ? 'folders' : v.reason === 'quality' ? 'quality' : null
  const select = nameCanHelp(v.reason) || !!v.rule
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
      <div className="min-w-0 flex-[1_1_16rem]">
        <h4 className="flex flex-wrap items-center gap-2 font-medium">{v.name} {v.canWatch ? <Pill tone="ok">Can watch</Pill> : <Pill tone="warn">Can’t watch</Pill>}</h4>
        <p className="mt-0.5 text-sm text-neutral-400">{reason}</p>
        {saved && <p role="status" className="mt-0.5 text-sm font-semibold text-emerald-300"><DoneTick />Saved. {saved}</p>}
        {failed && (
          <Message tone="err" className="mt-2" title={failed.title} actions={<Button small onClick={() => choose(failed.rule)}>Try again</Button>}>{failed.text}</Message>
        )}
      </div>
      {part && !v.rule ? (
        <HrefLink href={`/settings/users/${v.userId}/watch/${part}`} className="inline-flex min-h-[44px] flex-1 items-center justify-center rounded-md border border-line-2 px-3.5 text-sm hover:bg-surface-2 sm:flex-none">
          {possessive(v.name)} {part}
        </HrefLink>
      ) : select && title.tmdbId ? (
        <label className="flex-1 sm:flex-none">
          <span className="sr-only">{title.title} for {v.name}</span>
          <select value={rule} disabled={pending !== null} onChange={(e) => choose(e.target.value as TitleRule)} className={`${fieldInput} sm:w-auto sm:min-w-[12rem]`}>
            <option value="follow">{v.reason === 'noLimits' ? 'No limits' : `Follow ${possessive(v.name)} limits`}</option>
            {v.reason !== 'noLimits' && <option value="allow">Always allow</option>}
            <option value="hide">Always hide</option>
          </select>
        </label>
      ) : null}
    </div>
  )
}
