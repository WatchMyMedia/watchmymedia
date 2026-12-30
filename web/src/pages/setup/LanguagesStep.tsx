import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../api/settings'
import { householdChange, householdList } from '../../api/setup'
import { Button, Card, Field, LoadingRows, Message, Pill, SectionLabel, fieldInput } from '../../components/settings/Frame'
import { errorText } from '../../components/settings/hooks'
import { sameValue } from '../../lib/drafts'
import { accountRefusal, skipCost } from '../../lib/setupRules'
import { accountLine } from '../../lib/youSettings'
import { HouseholdHelp, HouseholdLanguageList } from '../settings/you/HouseholdLanguages'
import { SetupFrame, SetupLeaveCheck } from './SetupFrame'
import { backTo, nextLabel, useSetupMove, type SetupContext } from './move'

const status = (e: unknown) => (e as { status?: number }).status ?? 0

type Account = { username: string; password: string }

/**
 * Step three, Languages and subtitles: the household's languages, which
 * Languages for the household changes later, then the OpenSubtitles account
 * where this build can use one. The account signs in on its own button, and
 * the filled button signs in a login typed and not yet signed in too (or
 * waits for one already being checked), after the languages are saved, so a
 * refused login never touches the languages and keeps the step open.
 */
export function LanguagesStep({ ctx }: { ctx: SetupContext }) {
  const settings = useQuery(settingsQuery)
  const save = useUpdateSettings()
  const signIn = useUpdateSettings()
  const move = useSetupMove()
  const [draft, setDraft] = useState<string[] | null>(null)
  const [account, setAccount] = useState<Account>({ username: '', password: '' })
  const [missing, setMissing] = useState<'username' | 'password' | null>(null)
  const [going, setGoing] = useState(false)
  // The sign-in being checked, which the filled button waits for.
  const checking = useRef<Promise<unknown> | null>(null)
  const s = settings.data
  const saved = householdList(s)
  const list = draft ?? saved
  const changed = draft !== null && !sameValue(draft, saved)
  const next = nextLabel(ctx)
  const openSubtitles = ctx.facts?.openSubtitles ?? 'unavailable'
  const offersAccount = !!s?.subtitles.available && !(s.subtitles.username && s.subtitles.account)
  const typedAccount = offersAccount && (!!account.username.trim() || !!account.password)
  const ready = !!account.username.trim() && !!account.password
  const startSignIn = () => {
    const p = signIn.mutateAsync({ subtitles: { username: account.username.trim(), password: account.password } })
      .then(() => setAccount({ username: '', password: '' }))
      .finally(() => { if (checking.current === p) checking.current = null })
    checking.current = p
    return p
  }
  const onSignIn = () => {
    if (!ready) return
    setMissing(null)
    void startSignIn().catch(() => undefined)
  }
  const go = async () => {
    if (!list.length || going) return
    // Half a login can't be signed in: say what is missing rather than drop it.
    if (typedAccount && !checking.current && !ready) {
      setMissing(account.username.trim() ? 'password' : 'username')
      return
    }
    setGoing(true)
    try {
      if (changed) {
        await save.mutateAsync(householdChange(list))
        setDraft(null)
      }
      if (checking.current) await checking.current
      else if (typedAccount) await startSignIn()
      move(next.key, { saved: true })
    } catch {
      // The step says what was refused, and stays open.
    } finally {
      setGoing(false)
    }
  }
  const caption = list.length ? skipCost('subtitles', openSubtitles) : `${skipCost('subtitles', openSubtitles)} Choose a language to save.`
  const busyLabel = save.isPending ? 'Saving…' : 'Checking with OpenSubtitles…'
  return (
    <SetupFrame
      ctx={ctx}
      title="Which languages does your household watch in?"
      lede="In order. The first one a title has is used."
      help={<HouseholdHelp />}
      back={backTo(ctx)}
      skipCaption={caption}
      skip={{ label: 'Skip for now', onClick: () => move(next.key), disabled: going }}
      next={{ label: 'Save languages and continue', onClick: () => void go(), busy: going, busyLabel, disabled: !list.length || !s }}
    >
      <SetupLeaveCheck when={changed || typedAccount} step="subtitles" facts={ctx.facts} typed={{ languages: changed, account: typedAccount }} />
      {s ? (
        <>
          <HouseholdLanguageList languages={list} disabled={save.isPending || going} onChange={(n) => { setDraft(n); save.reset() }} />
          {save.isError && <Message tone="err" focus title="The languages weren’t saved" className="mt-4">{errorText(save.error)} Nothing else on this step changed.</Message>}
          {s.subtitles.available && (
            <OpenSubtitlesCard
              account={account}
              onAccount={(a) => { setAccount(a); setMissing(null); signIn.reset() }}
              signIn={signIn}
              onSignIn={onSignIn}
              missing={missing}
            />
          )}
        </>
      ) : settings.isError ? (
        <Message tone="err" title="Couldn’t load the server’s settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>{errorText(settings.error)}</Message>
      ) : <LoadingRows rows={3} />}
    </SetupFrame>
  )
}

/** The OpenSubtitles account: optional, signed in here and checked with OpenSubtitles first. */
function OpenSubtitlesCard({ account, onAccount, signIn, onSignIn, missing }: {
  account: Account
  onAccount: (a: Account) => void
  signIn: ReturnType<typeof useUpdateSettings>
  onSignIn: () => void
  missing: 'username' | 'password' | null
}) {
  const settings = useQuery(settingsQuery)
  const s = settings.data!.subtitles
  const signedIn = !!s.username && !!s.account
  const refused = signIn.isError ? accountRefusal(status(signIn.error), errorText(signIn.error)) : null
  const ready = !!account.username.trim() && !!account.password
  const username = useRef<HTMLInputElement>(null)
  const password = useRef<HTMLInputElement>(null)
  // The field still to fill takes focus, as a refused login's message does.
  useEffect(() => {
    if (missing) (missing === 'username' ? username : password).current?.focus()
  }, [missing])
  const missingWords = missing === 'username' ? 'Type the username too, or clear the password to carry on without an account.' : 'Type the password too, or clear the username to carry on without an account.'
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
                <Field label="Username" error={missing === 'username' ? missingWords : undefined}>
                  {(p) => <input {...p} ref={username} value={account.username} onChange={(e) => onAccount({ ...account, username: e.target.value })} autoComplete="off" spellCheck={false} autoCapitalize="none" className={fieldInput} />}
                </Field>
              </div>
              <div className="max-sm:mt-4">
                <Field label="Password" error={missing === 'password' ? missingWords : undefined}>
                  {(p) => <input {...p} ref={password} type="password" value={account.password} onChange={(e) => onAccount({ ...account, password: e.target.value })} autoComplete="new-password" className={fieldInput} />}
                </Field>
              </div>
            </div>
            <div className="mt-3.5 flex flex-wrap items-center gap-3">
              <Button onClick={onSignIn} busy={signIn.isPending} busyLabel="Checking with OpenSubtitles…" disabled={!ready}>Sign in to OpenSubtitles</Button>
              {!ready && !signIn.isPending && <span className="text-[13px] text-neutral-400">Type the username and password first.</span>}
            </div>
          </>
        )}
      </Card>
    </section>
  )
}
