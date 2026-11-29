import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { passkeysQuery } from '../../../api/queries'
import { removePasskey, renamePasskey } from '../../../api/passkeys'
import { useAuth } from '../../../authContext'
import { forgetCredential, loadCeremony, rememberedCredential, usePasskeySupport } from '../../../components/passkeys'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, ItemRow, LoadingRows, Message, Pill, Section, fieldInput } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { relativeTime } from '../../../lib/format'
import type { Passkey } from '../../../lib/passkeys'
import { settingsHref } from '../../../lib/settingsRoutes'
import { addOff, canRename, cantUseHere, passkeyLine, passkeyPill, removeWords } from '../../../lib/youSettings'

const GUIDE = 'https://watchmy.media/guide/own-domain'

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
      aside={items && !(none && support.ok) && <Button small disabled={!!off} onClick={add}>Add a passkey</Button>}
    >
      <div className="space-y-3">
        {why && (
          <Message title={why.title}>
            {why.body}
            {why.guide && <> <a href={GUIDE} target="_blank" rel="noreferrer">How to give the server an https address<span className="sr-only"> (opens in a new tab)</span></a></>}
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
              <div className="mt-3"><Button variant="primary" onClick={add}>Add a passkey</Button></div>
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
  const id = useId()
  const qc = useQueryClient()
  const [name, setName] = useState(p.name)
  const rename = useMutation({
    mutationFn: () => renamePasskey(p.id, name.trim()),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: ['passkeys'] }); onDone() },
  })
  const save = () => {
    if (!name.trim() || name.trim() === p.name) return onDone()
    rename.mutate()
  }
  return (
    <form className="px-5 py-3.5" onSubmit={(e) => { e.preventDefault(); save() }} onKeyDown={(e) => { if (e.key === 'Escape' && !rename.isPending) { e.preventDefault(); onDone() } }}>
      <label htmlFor={id} className="block font-medium">Rename {p.name}</label>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <input id={id} value={name} onChange={(e) => setName(e.target.value)} maxLength={64} autoFocus autoComplete="off" spellCheck={false} disabled={rename.isPending}
          aria-describedby={`${id}-hint`} className={`${fieldInput} min-w-0 flex-1 basis-56`} />
        <span className="flex gap-2">
          <Button small onClick={onDone} disabled={rename.isPending}>Cancel</Button>
          <Button small type="submit" variant="primary" busy={rename.isPending}>Save</Button>
        </span>
      </div>
      <p id={`${id}-hint`} className="mt-1.5 text-sm text-neutral-400">Up to 64 characters. Only you see it.</p>
      {rename.isError && <Message tone="err" title="Couldn’t rename it" className="mt-3" focus>The name is as it was. Check your connection and try again.</Message>}
    </form>
  )
}

/**
 * Removing takes one way in away; the password still works. The browser
 * is told when it can be: in a browser that can, for a passkey made in it.
 */
function RemoveDialog({ passkey: p, total, canTell, onClose }: { passkey: Passkey; total: number; canTell: boolean; onClose: () => void }) {
  const auth = useAuth()
  const qc = useQueryClient()
  const credential = rememberedCredential(p.id)
  const told = canTell && p.here && !!credential
  const words = removeWords(p, total, told)
  const remove = useMutation({
    mutationFn: () => removePasskey(p.id),
    onSuccess: () => {
      forgetCredential(p.id)
      if (told) void loadCeremony().then((m) => m.forgetPasskey(credential))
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
