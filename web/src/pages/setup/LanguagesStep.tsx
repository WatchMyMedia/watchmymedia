import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { householdChange, householdList } from '../../api/setup'
import { LeaveCheck } from '../../components/settings/Dialogs'
import { Button, Card, Field, Message, Pill, SectionLabel, fieldInput } from '../../components/settings/Frame'
import { errorText } from '../../components/settings/hooks'
import { sameValue } from '../../lib/drafts'
import { accountRefusal, leaveWords, skipCost } from '../../lib/setupRules'
import { accountLine } from '../../lib/youSettings'
import { HouseholdHelp, HouseholdLanguageList } from '../settings/you/HouseholdLanguages'
import { SetupFrame } from './SetupFrame'
import { backTo, nextLabel, useSetupMove, type SetupContext } from './move'

const status = (e: unknown) => (e as { status?: number }).status ?? 0

/**
 * Step three, Languages and subtitles: the household's languages, which
 * Languages for the household changes later, then the OpenSubtitles account
 * where this build can use one. The account is signed in on its own button,
 * so a refused login never touches the languages.
 */
export function LanguagesStep({ ctx }: { ctx: SetupContext }) {
  const settings = useQuery(settingsQuery)
  const save = useUpdateSettings()
  const move = useSetupMove()
  const [draft, setDraft] = useState<string[] | null>(null)
  const [account, setAccount] = useState({ username: '', password: '' })
  const s = settings.data
  const saved = householdList(s)
  const list = draft ?? saved
  const changed = draft !== null && !sameValue(draft, saved)
  const next = nextLabel(ctx)
  const openSubtitles = ctx.facts?.openSubtitles ?? 'unavailable'
  const typedAccount = !!account.username.trim() || !!account.password
  const go = () => {
    if (!list.length) return
    if (!changed) return move(next.key)
    save.mutate(householdChange(list), { onSuccess: () => { setDraft(null); move(next.key) } })
  }
  const caption = list.length ? skipCost('subtitles', openSubtitles) : `${skipCost('subtitles', openSubtitles)} Choose a language to save.`
  return (
    <SetupFrame
      ctx={ctx}
      title="Which languages does your household watch in?"
      lede="In order. The first one a title has is used."
      help={<HouseholdHelp />}
      back={backTo(ctx)}
      skipCaption={caption}
      skip={{ label: 'Skip for now', onClick: () => move(next.key) }}
      next={{ label: 'Save languages and continue', onClick: go, busy: save.isPending, busyLabel: 'Saving…', disabled: !list.length || !s }}
    >
      {ctx.facts && <LeaveCheck when={(changed || typedAccount) && !save.isPending} words={leaveWords('subtitles', ctx.facts, { languages: changed, account: typedAccount })} />}
      {s ? (
        <>
          <HouseholdLanguageList languages={list} disabled={save.isPending} onChange={(n) => { setDraft(n); save.reset() }} />
          {save.isError && <Message tone="err" focus title="The languages weren’t saved" className="mt-4">{errorText(save.error)} Nothing else on this step changed.</Message>}
          {s.subtitles.available && <OpenSubtitlesCard account={account} onAccount={setAccount} />}
        </>
      ) : settings.isError ? (
        <Message tone="err" title="Couldn’t load the server’s settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>{errorText(settings.error)}</Message>
      ) : null}
    </SetupFrame>
  )
}

/** The OpenSubtitles account: optional, signed in here and checked with OpenSubtitles first. */
function OpenSubtitlesCard({ account, onAccount }: { account: { username: string; password: string }; onAccount: (a: { username: string; password: string }) => void }) {
  const settings = useQuery(settingsQuery)
  const update = useUpdateSettings()
  const s = settings.data!.subtitles
  const signedIn = !!s.username && !!s.account
  const refused = update.isError ? accountRefusal(status(update.error), errorText(update.error)) : null
  const ready = !!account.username.trim() && !!account.password
  const signIn = () => {
    if (!ready) return
    update.mutate({ subtitles: { username: account.username.trim(), password: account.password } }, { onSuccess: () => onAccount({ username: '', password: '' }) })
  }
  return (
    <section className="mt-6">
      <SectionLabel>Subtitle downloads</SectionLabel>
      <Card padded className="mt-2">
        <h4 className="flex flex-wrap items-center gap-2 font-semibold">
          OpenSubtitles account
          {signedIn ? <Pill tone="ok">Signed in</Pill> : <Pill tone="off">Optional</Pill>}
        </h4>
        {signedIn ? (
          <p className="mt-1 text-sm text-neutral-400" role="status">{accountLine(s)}</p>
        ) : (
          <>
            <p className="mt-1 text-sm text-neutral-400">When a title has no subtitles in your languages, the server can fetch them from OpenSubtitles. Without an account, downloads stay at 5 a day.</p>
            {s.username && !s.account && !refused && (
              <Message tone="warn" title={`OpenSubtitles stopped accepting the login for ${s.username}`} className="mt-3">Sign in again below, or carry on without an account.</Message>
            )}
            {refused && <Message tone="err" focus title={refused.title} className="mt-3">{refused.body}</Message>}
            <div className="mt-4 grid gap-x-4 sm:grid-cols-2">
              <div>
                <Field label="Username">
                  {(p) => <input {...p} value={account.username} onChange={(e) => { onAccount({ ...account, username: e.target.value }); update.reset() }} autoComplete="off" spellCheck={false} autoCapitalize="none" className={fieldInput} />}
                </Field>
              </div>
              <div className="max-sm:mt-4">
                <Field label="Password">
                  {(p) => <input {...p} type="password" value={account.password} onChange={(e) => { onAccount({ ...account, password: e.target.value }); update.reset() }} autoComplete="new-password" className={fieldInput} />}
                </Field>
              </div>
            </div>
            <div className="mt-3.5 flex flex-wrap items-center gap-3">
              <Button onClick={signIn} busy={update.isPending} busyLabel="Checking with OpenSubtitles…" disabled={!ready}>Sign in to OpenSubtitles</Button>
              {!ready && !update.isPending && <span className="text-[13px] text-neutral-400">Type the username and password first.</span>}
            </div>
          </>
        )}
      </Card>
    </section>
  )
}
