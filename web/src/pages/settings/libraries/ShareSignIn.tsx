import { useState, type KeyboardEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../../api/client'
import { libraryFoldersQuery } from '../../../api/libraryAdmin'
import { shareSignInsQuery, useRemoveShareSignIn, useSaveShareSignIn } from '../../../api/shareSignIns'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { ConfirmDialog, LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Card, Field, GuardedCaption, HubPage, ItemRow, LoadingRows, Message, Pill, RemoveSection, Section, fieldInput } from '../../../components/settings/Frame'
import { errorText, useGo } from '../../../components/settings/hooks'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import {
  NO_SIGN_INS,
  foldersOn,
  hostProblem,
  nasUserHelp,
  noFolderOn,
  removeSignInWords,
  sameHost,
  signInError,
  signInHref,
  signInLede,
  signInLine,
  signInRefusal,
  signInSaved,
  splitShare,
  type SignInWords,
} from '../../../lib/windowsService'
import { leaveFlash } from './flash'
import { LinkButton, PathText } from './parts'
import type { components } from '../../../api/schema'

type ShareSignInResult = components['schemas']['ShareSignInResult']

/** What a sign-in that didn't go through says: the computer's refusal, or the server's. */
function failure(error: unknown, host: string): SignInWords {
  return signInError(error) ?? { title: `Couldn’t sign in to ${host}`, body: errorText(error) }
}

/**
 * The server's own sign-in for a NAS or computer: a user that computer knows
 * and its password, tried on `path` (a \\computer\share folder) and kept for
 * every share on that computer when it takes them. Away from home the
 * button asks for the password first. `help` adds how to make such a user.
 */
export function ShareSignInForm({ host, share, path, user: initialUser = '', label, help, leaveCheck, onSignedIn }: {
  host: string
  share?: string
  path: string
  user?: string
  /** The button's words; Sign in to <host> by default. */
  label?: string
  help?: boolean
  /** Ask before leaving the page with a password typed. */
  leaveCheck?: boolean
  onSignedIn: (result: ShareSignInResult) => void
}) {
  const save = useSaveShareSignIn()
  const [user, setUser] = useState(initialUser)
  const [password, setPassword] = useState('')
  const [refusal, setRefusal] = useState<SignInWords | null>(null)
  const ready = user.trim() !== '' && password !== ''
  const submit = () => {
    if (!ready || save.isPending) return
    setRefusal(null)
    save.mutate({ path, user: user.trim(), password }, {
      onSuccess: (result) => {
        if (result.ok) {
          setPassword('')
          onSignedIn(result)
        } else setRefusal(signInRefusal(result, host, share))
      },
      onError: (error) => { if (visibleConfirmationError(error)) setRefusal(failure(error, host)) },
    })
  }
  const helpWords = help ? nasUserHelp(share) : null
  // Not a form of its own: Add a folder's step is one already. Enter signs in, not that step's Continue.
  const enter = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== 'Enter') return
    e.preventDefault()
    submit()
  }
  return (
    <Card padded>
      {leaveCheck && <LeaveCheck when={password !== ''} what={`The password for ${host} isn’t saved.`} />}
      <div role="group" aria-label={`Sign in to ${host}`} className="max-w-md">
        <Field label={`User name on ${host}`}>
          {(p) => <input {...p} value={user} onChange={(e) => { setRefusal(null); setUser(e.target.value) }} onKeyDown={enter} autoComplete="off" spellCheck={false} className={fieldInput} />}
        </Field>
        <Field label="Password">
          {(p) => <input {...p} type="password" value={password} onChange={(e) => { setRefusal(null); setPassword(e.target.value) }} onKeyDown={enter} autoComplete="off" className={fieldInput} />}
        </Field>
        <div className="mt-4 flex flex-wrap items-center gap-3">
          <Button guarded disabled={!ready} busy={save.isPending} busyLabel={`Signing in to ${host}…`} onClick={submit}>{label ?? `Sign in to ${host}`}</Button>
          <GuardedCaption />
        </div>
      </div>
      {refusal && <Message tone="err" focus className="mt-4" title={refusal.title}>{refusal.body}</Message>}
      {helpWords && (
        <div className="mt-5 border-t border-line pt-4 text-[13.5px] text-neutral-400">
          <h4 className="font-semibold text-neutral-300">{helpWords.title}</h4>
          <p className="mt-1">{helpWords.body}</p>
        </div>
      )}
    </Card>
  )
}

/**
 * Network sign-ins, at the foot of the Libraries page: one row a NAS or
 * computer, only while the server runs as a Windows service. Each opens its
 * own page, where it is changed or removed.
 */
export function NetworkSignIns() {
  const list = useQuery(shareSignInsQuery)
  if (!list.data?.service) return null
  const signIns = list.data.signIns
  return (
    <Section title="Network sign-ins" setting="network-sign-ins">
      <Card>
        {signIns.length === 0 && <ItemRow title="No sign-ins" detail={NO_SIGN_INS} />}
        {signIns.map((s) => (
          <ItemRow
            key={s.host}
            title={s.host}
            pill={s.problem && <Pill tone="err">Can’t sign in</Pill>}
            detail={signInLine(s)}
            control={<LinkButton small href={signInHref(s.host)}>Change<span className="sr-only"> the sign-in for {s.host}</span></LinkButton>}
          />
        ))}
      </Card>
    </Section>
  )
}

/**
 * A NAS or computer's own page: the sign-in it uses, changed by signing in
 * again, and Remove, which says which folders stop being read. A computer
 * with a library folder but no sign-in yet (its share refused the server's
 * own account) gets the sign-in's fields and no Remove.
 */
export function SignInPage({ host }: { host: string }) {
  const list = useQuery(shareSignInsQuery)
  const libraries = useQuery(libraryFoldersQuery)
  const crumbs = settingsCrumbs('libraries', { label: host })
  if (list.isPending || libraries.isPending) {
    return (
      <HubPage crumbs={crumbs} title={host}>
        <LoadingRows rows={2} />
      </HubPage>
    )
  }
  const signIn = list.data?.signIns.find((s) => sameHost(s.host, host))
  const folders = foldersOn(host, libraries.data?.items ?? [])
  if (!list.data?.service || (!signIn && folders.length === 0)) {
    const failed = list.isError || libraries.isError
    return (
      <HubPage crumbs={crumbs} title={failed ? host : `No sign-in for ${host}`}>
        <Message tone="info" title={failed ? 'Couldn’t load the network sign-ins' : list.data?.service ? 'It may have been removed' : 'This server keeps no network sign-ins'} actions={<LinkButton small href={settingsHref('libraries')}>Back to Libraries</LinkButton>}>
          {failed
            ? 'The server didn’t answer. Reload the page to try again.'
            : list.data?.service
              ? 'Nothing is lost by opening this address. The other sign-ins are at the foot of the Libraries page.'
              : 'It signs in to network shares only when it runs as a Windows service.'}
        </Message>
      </HubPage>
    )
  }
  return <SignInLoaded host={signIn?.host ?? host} user={signIn?.user} folders={folders} />
}

function SignInLoaded({ host, user, folders }: { host: string; user?: string; folders: ReturnType<typeof foldersOn> }) {
  const [done, setDone] = useState<string | null>(null)
  const [removing, setRemoving] = useState(false)
  const libraries = useQuery(libraryFoldersQuery)
  // Why its shares couldn't be read, from the folders' last scans.
  const problem = hostProblem(host, libraries.data?.items ?? [])
  const none = noFolderOn(host)
  return (
    <HubPage
      crumbs={settingsCrumbs('libraries', { label: host })}
      title={host}
      lede={signInLede(host, user, folders)}
      banner={done ? <Message tone="ok" title={`Signed in to ${host}`}>{done}</Message> : problem ? <Message tone="err" title={problem.title}>{problem.body}</Message> : undefined}
    >
      <Section title={user ? 'Change the sign-in' : 'Sign in'}>
        {folders.length > 0 ? (
          <ShareSignInForm
            key={user}
            host={host}
            path={folders[0].path}
            share={splitShare(folders[0].path)?.share}
            user={user}
            label={user ? 'Save sign-in' : undefined}
            help={!user}
            leaveCheck
            onSignedIn={(result) => setDone(signInSaved(result))}
          />
        ) : (
          <Message tone="info" title={none.title}>{none.body}</Message>
        )}
      </Section>
      {folders.length > 0 && (
        <Section title="Folders it reads">
          <Card>
            {folders.map((f) => (
              <ItemRow
                key={f.path}
                title={<span className="font-mono text-sm font-normal [overflow-wrap:anywhere]">{f.path}</span>}
                detail={f.library.name}
                control={<LinkButton small href={settingsHref('libraries', f.library.id)}>Open<span className="sr-only"> {f.library.name}</span></LinkButton>}
              />
            ))}
          </Card>
        </Section>
      )}
      {user && (
        <RemoveSection>
          <ItemRow
            title="Remove this sign-in"
            detail={`The server stops signing in to ${host}. Its folders there can’t be read until it has a sign-in again; their titles stay.`}
            control={<Button variant="danger" small guarded onClick={() => setRemoving(true)}>Remove…</Button>}
          />
        </RemoveSection>
      )}
      {removing && user && <RemoveSignInDialog host={host} user={user} folders={folders} onClose={() => setRemoving(false)} />}
    </HubPage>
  )
}

/** Remove a sign-in: which folders stop being read, and what stays. Away from home the server asks for the password. */
function RemoveSignInDialog({ host, user, folders, onClose }: { host: string; user: string; folders: ReturnType<typeof foldersOn>; onClose: () => void }) {
  const go = useGo()
  const qc = useQueryClient()
  const remove = useRemoveShareSignIn()
  const [refusal, setRefusal] = useState<SignInWords | null>(null)
  const words = removeSignInWords(host, user, folders)
  const back = () => go(settingsHref('libraries'), { replace: true })
  return (
    <ConfirmDialog
      title={words.title}
      lede={words.lede}
      stops={words.stops.map((line, i) => <PathText key={i} text={line} paths={folders.map((f) => f.path)} />)}
      stays={words.stays}
      confirmLabel="Remove sign-in"
      cancelLabel="Keep the sign-in"
      guarded
      busy={remove.isPending}
      error={refusal && <><b className="block font-semibold text-red-200">{refusal.title}</b>{refusal.body}</>}
      onClose={onClose}
      onConfirm={() => {
        setRefusal(null)
        remove.mutate(host, {
          onSuccess: () => {
            leaveFlash(settingsHref('libraries'), { tone: 'ok', title: `The sign-in for ${host} is removed`, text: folders.length ? 'Its folders can’t be read until the server signs in again. Their titles stay.' : undefined })
            back()
          },
          onError: (error) => {
            if (!visibleConfirmationError(error)) return
            // Someone else removed it: there is nothing left to confirm.
            if (error instanceof ApiError && error.status === 404) {
              void qc.invalidateQueries({ queryKey: ['libraries'] })
              back()
              return
            }
            setRefusal(signInError(error) ?? { title: 'The sign-in wasn’t removed', body: errorText(error) })
          },
        })
      }}
    />
  )
}
