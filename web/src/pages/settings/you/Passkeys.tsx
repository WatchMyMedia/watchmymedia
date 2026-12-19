import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { passkeysQuery } from '../../../api/queries'
import { removePasskey, renamePasskey } from '../../../api/passkeys'
import { useAuth } from '../../../authContext'
import { loadCeremony, usePasskeySupport } from '../../../components/passkeys'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, ItemRow, LoadingRows, Message, Pill, Section } from '../../../components/settings/Frame'
import { RenameForm } from '../../../components/settings/RenameForm'
import { useGo } from '../../../components/settings/hooks'
import { relativeTime } from '../../../lib/format'
import type { Passkey } from '../../../lib/passkeys'
import { settingsHref } from '../../../lib/settingsRoutes'
import { addOff, canRename, cantUseHere, passkeyLine, passkeyPill, removeTellsBrowser, removeWords } from '../../../lib/youSettings'
import { CantUseHere } from './CantUseHere'
import { Icon } from '../../../components/Icon'

/**
 * Account & devices › Passkeys: each of your passkeys with when it was
 * made and last used, renamed in its row and removed in a dialog, and Add a
 * passkey. At an address or in a browser that can't use passkeys, the
 * section says why, and those already made are listed so they can be removed.
 */
export function PasskeysSection() {
  const go = useGo()
  const list = useQuery(passkeysQuery)
  const { support, canTell } = usePasskeySupport()
  const [renaming, setRenaming] = useState<string | null>(null)
  const [removing, setRemoving] = useState<Passkey | null>(null)
  const items = list.data?.items
  const max = list.data?.max ?? 10
  const off = addOff(support, items?.length ?? 0, max)
  const why = cantUseHere(support, location.origin, !!items?.length)
  const add = () => go(settingsHref('account', 'passkeys', 'add'))
  const none = items?.length === 0
  return (
    <Section
      title="Passkeys"
      setting="passkeys"
      aside={items && !(none && support.ok) && <Button small disabled={!!off} onClick={add}><Icon name="plus" size={16} />Add a passkey</Button>}
    >
      <div className="space-y-3">
        {why && (
          <Message title={why.title}>
            <CantUseHere why={why} />
          </Message>
        )}
        {off === 'limit' && (
          <Message title={`You have ${max} passkeys, the most an account can hold`}>Remove one to add another. Add a passkey is off until then.</Message>
        )}
        {list.isError ? (
          <Message tone="err" title="Couldn’t load your passkeys" actions={<Button small onClick={() => void list.refetch()}>Try again</Button>}>
            The server didn’t answer. Your passkeys are as they were.
          </Message>
        ) : !items ? (
          <LoadingRows rows={2} />
        ) : none ? (
          support.ok && (
            <Card padded>
              <h4 className="font-semibold">No passkeys yet</h4>
              <p className="mt-1 text-sm text-neutral-400">A passkey signs you in with your fingerprint, face or screen lock, with nothing to type. It works at {location.hostname}, and your password still works.</p>
              <div className="mt-3"><Button variant="primary" onClick={add}><Icon name="plus" size={16} />Add a passkey</Button></div>
            </Card>
          )
        ) : (
          <>
            <Card>
              {items.map((p) =>
                renaming === p.id
                  ? <RenameRow key={p.id} passkey={p} onDone={() => setRenaming(null)} />
                  : <PasskeyRow key={p.id} passkey={p} usable={support.ok} onRename={() => setRenaming(p.id)} onRemove={() => setRemoving(p)} />,
              )}
            </Card>
            {support.ok && <p className="text-sm text-neutral-400">A passkey signs you in with your fingerprint, face or screen lock, with nothing to type. These work at {location.hostname}. Your password still works.</p>}
          </>
        )}
      </div>
      {removing && <RemoveDialog passkey={removing} total={items?.length ?? 1} canTell={canTell} onClose={() => setRemoving(null)} />}
    </Section>
  )
}

function PasskeyRow({ passkey: p, usable, onRename, onRemove }: { passkey: Passkey; usable: boolean; onRename: () => void; onRemove: () => void }) {
  const pill = passkeyPill(p, usable)
  return (
    <ItemRow
      title={p.name}
      pill={<Pill tone={pill.tone}>{pill.label}</Pill>}
      detail={passkeyLine(p, usable, relativeTime)}
      control={<>
        {canRename(p, usable) && <Button small onClick={onRename}>Rename</Button>}
        <Button small onClick={onRemove}>Remove…</Button>
      </>}
    />
  )
}

/** Renaming happens in the row: Enter saves, Escape puts it back. */
function RenameRow({ passkey: p, onDone }: { passkey: Passkey; onDone: () => void }) {
  const qc = useQueryClient()
  const rename = useMutation({
    mutationFn: (name: string) => renamePasskey(p.id, name),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: ['passkeys'] }); onDone() },
  })
  return (
    <RenameForm label={`Rename ${p.name}`} initial={p.name} hint="Up to 64 characters. Only you see it." busy={rename.isPending}
      error={rename.isError && 'The name is as it was. Check your connection and try again.'} onSave={(name) => rename.mutate(name)} onCancel={onDone} />
  )
}

/**
 * Removing takes one way in away; the password still works. The browser
 * is told, where it can be (not Firefox), for a passkey made at this
 * address: one made elsewhere belongs to another site, which this page
 * can't speak for.
 */
function RemoveDialog({ passkey: p, total, canTell, onClose }: { passkey: Passkey; total: number; canTell: boolean; onClose: () => void }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const told = removeTellsBrowser(p, canTell)
  const words = removeWords(p, total, told)
  const remove = useMutation({
    mutationFn: () => removePasskey(p.id),
    onSuccess: () => {
      if (told) void loadCeremony().then((m) => m.forgetPasskey(p.credentialId))
      void qc.invalidateQueries({ queryKey: ['passkeys'] })
      // Sign-in's passkey button and the password dialog read how many are here.
      void auth.refresh()
      onClose()
    },
  })
  return (
    <ConfirmDialog
      title={words.title}
      stops={[words.stops]}
      stays={[words.stays]}
      confirmLabel="Remove passkey"
      busy={remove.isPending}
      error={remove.isError && <><b className="block font-semibold">Couldn’t remove it, so it still works</b>Check your connection and try again.</>}
      onConfirm={() => remove.mutate()}
      onClose={onClose}
    >
      <p className="mt-4 text-sm text-neutral-400">{words.browser}</p>
    </ConfirmDialog>
  )
}
