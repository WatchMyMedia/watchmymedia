import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { removeRestoreKey, revokeSession, sessionsQuery, type Session } from '../../api/account'
import { passkeysQuery } from '../../api/queries'
import { useAuth } from '../../authContext'
import { Button, Card, HubPage, ItemRow, LoadingRows, Message, Pill, Section } from '../../components/settings/Frame'
import { ConfirmDialog } from '../../components/settings/Dialogs'
import { useGo, useSettingsPage } from '../../components/settings/hooks'
import { relativeTime } from '../../lib/format'
import { settingsCrumbs, settingsHref } from '../../lib/settingsRoutes'
import { accountLede, deviceName, linkHref, restoreKeyError, restoreKeyTitle, sessionLine, signOutError, signOutTitle } from '../../lib/youSettings'
import { AddPasskeyFlow } from './you/AddPasskey'
import { ChangePasswordFlow } from './you/ChangePassword'
import { LinkTVFlow } from './you/LinkTV'
import { useFlash, without } from './you/hooks'
import { clearAddPasskey } from './you/passkeyStore'
import { PasskeysSection } from './you/Passkeys'
import { Icon } from '../../components/Icon'

/**
 * Settings › You › Account & devices: who you
 * are, your password as a one-step task, your passkeys, and where you are
 * signed in. Link a TV is a flow at /settings/account/link; /link, which a
 * TV's QR code opens, goes to its second step. Add a passkey is a flow at
 * /settings/account/passkeys/add. A phone whose app keeps a restore key here
 * (for signing in again on a new phone) has Remove restore key beside its
 * Sign out.
 */
export function AccountSettings() {
  const page = useSettingsPage()
  if (page?.task === 'password') return <ChangePasswordFlow />
  if (page?.task === 'link') return <LinkTVFlow params={page.params} />
  if (page?.task === 'add-passkey') return <AddPasskeyFlow step={page.params.step} />
  return <AccountHub />
}

function AccountHub() {
  const auth = useAuth()
  const qc = useQueryClient()
  const go = useGo()
  const isAdmin = auth.user?.isAdmin ?? false
  const canSeeAll = isAdmin && auth.adminAllowed
  const [all, setAll] = useState(false)
  const everyone = all && canSeeAll
  const sessions = useQuery(sessionsQuery(everyone))
  // Passkeys show only while the server has them on, which older servers don't say.
  const passkeysOn = !!auth.passkeysOn
  const passkeys = useQuery({ ...passkeysQuery, enabled: passkeysOn }).data?.items.length ?? 0
  const [flash] = useFlash('account')
  // A passkey added is done with: Add a passkey starts again at its first step.
  useEffect(() => { clearAddPasskey() }, [])
  const [asking, setAsking] = useState<Session | null>(null)
  const [rowErrors, setRowErrors] = useState<Record<string, string>>({})
  const [gone, setGone] = useState(false)
  const [keyAsking, setKeyAsking] = useState<Session | null>(null)
  // The device whose restore key was just removed: its row says so.
  const [keyRemoved, setKeyRemoved] = useState<string | null>(null)
  const revoke = useMutation({
    mutationFn: async (s: Session) => (s.current ? auth.logout() : revokeSession(s.id)),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['sessions'] }),
  })
  const dropKey = useMutation({
    mutationFn: (s: Session) => removeRestoreKey(s.id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['sessions'] }),
  })
  const starting = (s: Session) => {
    setGone(false)
    setKeyRemoved(null)
    setRowErrors((r) => without(r, s.id))
  }
  const failed = (s: Session, result: { gone: true } | { gone: false; text: string }) => {
    if (result.gone) {
      setGone(true)
      void qc.invalidateQueries({ queryKey: ['sessions'] })
    } else setRowErrors((r) => ({ ...r, [s.id]: result.text }))
  }
  const signOut = (s: Session) => {
    starting(s)
    revoke.mutate(s, {
      onSuccess: () => setAsking(null),
      onError: (e) => {
        setAsking(null)
        failed(s, signOutError(e))
      },
    })
  }
  const removeKey = (s: Session) => {
    starting(s)
    dropKey.mutate(s, {
      onSuccess: () => {
        setKeyAsking(null)
        setKeyRemoved(s.id)
      },
      onError: (e) => {
        setKeyAsking(null)
        failed(s, restoreKeyError(e))
      },
    })
  }
  const items = sessions.data?.items
  const theirs = !!asking && asking.userId !== auth.user?.id

  return (
    <HubPage
      crumbs={settingsCrumbs('account')}
      title="Account & devices"
      lede={accountLede(auth.user?.name ?? '', isAdmin, items?.length, everyone, passkeys)}
      banner={
        <>
          {flash && <Message tone="ok" title={flash.title}>{flash.body}</Message>}
          {gone && <Message title="That device was already signed out">It signed out, or someone else signed it out, a moment ago. The list is up to date.</Message>}
        </>
      }
    >
      <Section title="Password">
        <Card>
          <ItemRow
            setting="password"
            title="Your password"
            detail={flash ? 'Changed just now.' : `Changing it signs out every device except this browser.${passkeys ? ' Your passkeys stay.' : ''}`}
            control={<Button small onClick={() => go(settingsHref('account', 'password'))}>Change password</Button>}
          />
        </Card>
      </Section>
      {passkeysOn && <PasskeysSection />}
      <Section
        title="Signed-in devices"
        setting="devices"
        aside={
          <div className="flex flex-wrap items-center justify-end gap-2">
            {canSeeAll ? (
              <>
                <label htmlFor="devices-whose" className="sr-only">Whose devices</label>
                <select id="devices-whose" value={all ? 'all' : 'mine'} onChange={(e) => { setAll(e.target.value === 'all'); setGone(false); setKeyRemoved(null); setRowErrors({}) }}
                  className="min-h-[36px] rounded-md border border-line-2 bg-ground px-2.5 text-sm text-neutral-100">
                  <option value="mine">Yours</option>
                  <option value="all">Everyone’s</option>
                </select>
              </>
            ) : isAdmin && <span className="text-[13px] text-neutral-400">Everyone’s devices are shown on your home network or tailnet.</span>}
            <Button small data-setting="link-tv" onClick={() => go(linkHref('code'))}>Link a TV</Button>
          </div>
        }
      >
        {items ? (
          <Card>
            {items.map((s) => (
              <ItemRow
                key={s.id}
                title={<span className="inline-flex items-center gap-2.5"><DeviceIcon session={s} />{deviceName(s)}</span>}
                pill={<><Pill>{s.kind === 'device' ? 'App' : 'Browser'}</Pill>{s.current && <Pill tone="now">This device</Pill>}</>}
                detail={rowErrors[s.id] ? <span role="alert" className="text-red-300">{rowErrors[s.id]}</span>
                  : keyRemoved === s.id && !s.restoreKey ? `Restore key removed · ${sessionLine(s, everyone, relativeTime)}`
                  : sessionLine(s, everyone, relativeTime)}
                control={
                  <>
                    {s.restoreKey && <Button small onClick={() => setKeyAsking(s)}>Remove restore key…</Button>}
                    <Button small onClick={() => setAsking(s)}>Sign out…</Button>
                  </>
                }
              />
            ))}
            {items.length === 0 && <p className="px-5 py-4 text-sm text-neutral-400">No devices are signed in.</p>}
          </Card>
        ) : sessions.isError ? (
          <Message tone="err" title="Couldn’t load your devices" actions={<Button small onClick={() => void sessions.refetch()}>Try again</Button>}>
            The server didn’t answer. Your devices are as they were.
          </Message>
        ) : <LoadingRows rows={3} />}
        <p className="mt-2.5 text-sm text-neutral-400">Browsers stay signed in for 30 days without use, TV and phone apps for a year.</p>
      </Section>

      {asking && (asking.current ? (
        <ConfirmDialog
          title="Sign out of this browser?"
          lede="You go back to the sign-in page. Your other devices stay signed in."
          confirmLabel="Sign out"
          busy={revoke.isPending}
          onClose={() => setAsking(null)}
          onConfirm={() => signOut(asking)}
        />
      ) : (
        <ConfirmDialog
          title={signOutTitle(asking, auth.user?.id)}
          stops={['It goes back to its sign-in screen at once, even in the middle of a video.']}
          stays={[theirs ? `${asking.userName}’s watch history, settings and other devices.` : 'Your watch history, your settings and your other devices.']}
          confirmLabel="Sign out device"
          busy={revoke.isPending}
          onClose={() => setAsking(null)}
          onConfirm={() => signOut(asking)}
        >
          <p className="mt-3 text-sm text-neutral-400">To use it again, sign in on it, or link it with a code.</p>
        </ConfirmDialog>
      ))}
      {keyAsking && (
        <ConfirmDialog
          title={restoreKeyTitle(keyAsking, auth.user?.id)}
          lede="Its app keeps this key in the phone’s backup, so a new phone restored from that backup can sign in here without a password."
          stops={['Signing in here with the key on a new phone, until this one signs in here again.']}
          stays={[`${deviceName(keyAsking)}, signed in as it is now.`]}
          confirmLabel="Remove restore key"
          busy={dropKey.isPending}
          onClose={() => setKeyAsking(null)}
          onConfirm={() => removeKey(keyAsking)}
        />
      )}
    </HubPage>
  )
}

/** A TV, a phone, or a computer, guessed from the app or browser name. */
function DeviceIcon({ session: s }: { session: Session }) {
  const label = `${s.product ?? ''} ${s.name ?? ''}`
  const kind = /\btv\b/i.test(label) ? 'tv' : s.kind === 'device' || /android|iphone|ipad|ios/i.test(label) ? 'phone' : 'computer'
  return <Icon name={kind} className="shrink-0 text-neutral-400" />
}
