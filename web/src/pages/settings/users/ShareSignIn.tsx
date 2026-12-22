import { useEffect, useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { Dialog } from '../../../components/Dialog'
import { DoneTick, Icon } from '../../../components/Icon'
import { QrCode } from '../../../components/QrCode'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Field, GuardedCaption, LoadingRows, Message, fieldInput } from '../../../components/settings/Frame'
import { errorText } from '../../../components/settings/hooks'
import { connectLink, connectMessage } from '../../../lib/connectLink'
import { copyText } from '../../../lib/copyText'
import { ADDRESS_MISTAKE, addressNote, isHomeOnly, isThisComputerOnly, pageOrigin, readAddress, typedForm } from '../../../lib/serverAddress'

/**
 * What to send someone so the app opens on this server with their name
 * filled in: the message with the link in it, to copy or to scan. The link
 * uses the address kept for people away from home, or the one the admin is
 * at; where that reaches only people at home it says so and asks for one
 * that works from anywhere, and the link follows once it is saved. The last
 * step of Add a person and each person's page show the same.
 */
export function ShareSignIn({ name }: { name: string }) {
  const settings = useQuery(settingsQuery)
  const here = pageOrigin()
  const kept = settings.data?.outsideAddress ?? ''
  const origin = kept || here
  const link = connectLink(origin, name)
  const message = connectMessage(link, name)
  const texts = { message: [message.before, message.link, message.after].join('\n'), link }
  // The text last copied: a link that changes since is there to copy again.
  const [copied, setCopied] = useState('')
  const [refused, setRefused] = useState(false)
  // The address saved here: the button that saved it has gone, so focus goes on to what it was for.
  const [saved, setSaved] = useState('')
  const box = useRef<HTMLParagraphElement>(null)
  const linkText = useRef<HTMLSpanElement>(null)
  const copyMessage = useRef<HTMLButtonElement>(null)
  const savedLine = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (!saved || isHomeOnly(saved)) return
    copyMessage.current?.focus()
    // On a phone the button can be in sight with the line above it under the page's header.
    savedLine.current?.scrollIntoView?.({ block: 'nearest' })
  }, [saved])

  if (settings.isPending) return <LoadingRows rows={3} />
  const homeOnly = isHomeOnly(origin)
  const savedText = saved && !homeOnly ? `Saved. The link uses ${typedForm(kept)} now.` : ''
  const copy = async (what: 'message' | 'link', button: HTMLElement) => {
    const text = texts[what]
    const done = await copyText(text, button)
    setCopied(done ? text : '')
    setRefused(!done)
    const shown = what === 'link' ? linkText.current : box.current
    if (!done && shown) window.getSelection()?.selectAllChildren(shown)
  }
  return (
    <div className="space-y-3.5">
      {settings.isError && !settings.data && (
        <Message tone="err" title="Couldn’t read the server’s settings" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>
          If an address is kept for people away from home, this link doesn’t use it. It uses the one you’re at.
        </Message>
      )}
      {homeOnly && settings.data && <HomeOnly origin={origin} kept={!!kept} here={here} onSaved={setSaved} />}
      {savedText && <p ref={savedLine} aria-hidden className="settings-fade scroll-mt-28 text-sm text-emerald-300 [overflow-wrap:anywhere]"><DoneTick />{savedText}</p>}
      <p ref={box} className="rounded-[10px] border border-line-2 bg-ground px-4 py-3.5 text-[15px] leading-relaxed text-neutral-200">
        {message.before}<br />
        <span ref={linkText} className="text-accent [overflow-wrap:anywhere]">{message.link}</span><br />
        <span className="[overflow-wrap:anywhere]">{message.after}</span>
      </p>
      <div className="flex flex-wrap gap-2.5">
        <Button ref={copyMessage} variant={homeOnly ? 'secondary' : 'primary'} onClick={(e) => void copy('message', e.currentTarget)}>
          {copied === texts.message ? <span><DoneTick />Copied</span> : <><Icon name="copy" />Copy message</>}
        </Button>
        <Button onClick={(e) => void copy('link', e.currentTarget)}>{copied === texts.link ? <span><DoneTick />Copied</span> : 'Copy link'}</Button>
      </div>
      <p role="status" className="sr-only">{copied === texts.message ? 'Message copied.' : copied === texts.link ? 'Link copied.' : savedText}</p>
      {refused && <p role="alert" className="text-sm text-red-300">This browser didn’t let the page copy it. It’s selected above, to copy yourself.</p>}
      <p className="text-sm text-neutral-400">The password isn’t in the link or the message. Give it to {name} yourself.</p>
      {!isThisComputerOnly(origin) && (
        <div className="flex flex-wrap items-center gap-4 border-t border-line pt-3.5 sm:flex-nowrap">
          <QrCode text={link} label="QR code of the link" />
          <div className="min-w-0 flex-1 basis-32">
            <p className="text-[15px] font-semibold [overflow-wrap:anywhere]">Or have {name} scan this</p>
            <p className="mt-1 text-sm text-neutral-400">With their phone’s camera, if they’re in the room.</p>
          </div>
        </div>
      )}
    </div>
  )
}

/** The link reaches only people at home: where it goes, and a field for the address that works from anywhere. */
function HomeOnly({ origin, kept, here, onSaved }: { origin: string; kept: boolean; here: string; onSaved: (address: string) => void }) {
  const id = useId()
  const update = useUpdateSettings()
  const [draft, setDraft] = useState('')
  const [checked, setChecked] = useState(false)
  const typed = readAddress(draft)
  const note = addressNote(typed, here)
  const mistake = !checked ? undefined : typed === undefined ? ADDRESS_MISTAKE : typed === '' ? 'Type the address first.' : undefined
  const field = useRef<HTMLInputElement>(null)
  const save = async () => {
    setChecked(true)
    if (update.isPending) return
    if (typed) {
      try {
        await update.mutateAsync({ outsideAddress: typed })
        setDraft('')
        setChecked(false)
        onSaved(typed)
        return
      } catch {
        // Said under the field.
      }
    }
    field.current?.focus()
  }
  const host = <b className="font-semibold text-neutral-100 [overflow-wrap:anywhere]">{typedForm(origin)}</b>
  const alone = isThisComputerOnly(origin)
  return (
    <div role="group" aria-labelledby={id} className="rounded-[10px] border border-orange-900 bg-orange-950/30 px-4 py-3.5 text-sm">
      <LeaveCheck when={draft.trim() !== '' && !update.isPending} what="The address you typed isn’t saved." />
      <p id={id} className="flex items-start gap-2 font-semibold text-warn">
        <Icon name="warning" className="mt-px shrink-0" />
        {alone ? 'This link only works on this computer' : 'This link only works on your home Wi-Fi'}
      </p>
      <p className="mt-2 text-neutral-300">
        {kept ? <>The address kept for people away from home is {host}</> : <>You’re at {host}</>}, which {alone ? 'only this computer can open' : 'only reaches people at home'}.
        {' '}Enter the address that works from anywhere and the link will use it.
      </p>
      <div className="mt-3">
        <Field label="Address for people away from home" error={mistake ?? (update.isError && visibleConfirmationError(update.error) ? errorText(update.error) : undefined)}>
          {(p) => (
            <div className="flex flex-wrap gap-2.5">
              <input {...p} ref={field} type="text" inputMode="url" value={draft} placeholder="tv.example.net" autoComplete="off" autoCapitalize="none" autoCorrect="off" spellCheck={false}
                readOnly={update.isPending}
                onChange={(e) => { setDraft(e.target.value); setChecked(false); update.reset() }}
                // This field may sit in a step's form, whose Enter goes on to the next page.
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); void save() } }}
                className={`${fieldInput} min-w-0 flex-1 basis-52`} />
              <Button variant="primary" guarded busy={update.isPending} busyLabel="Saving…" onClick={() => void save()}>Save address</Button>
            </div>
          )}
        </Field>
        {note && !mistake && <p role="status" className={`mt-1.5 text-[13px] ${note.tone === 'ok' ? 'text-emerald-300' : 'text-warn'}`}>{note.text}</p>}
        <GuardedCaption className="mt-1.5 block" />
      </div>
    </div>
  )
}

/** The same, from a person's page. */
export function ShareSignInDialog({ name, onClose }: { name: string; onClose: () => void }) {
  return (
    <Dialog title={<span className="[overflow-wrap:anywhere]">Share how to sign in with {name}</span>} onClose={onClose} width="max-w-xl">
      <div className="px-6 pt-4 pb-6">
        <ShareSignIn name={name} />
        <div className="mt-5 flex justify-end border-t border-line pt-4">
          <Button onClick={onClose} className="flex-1 sm:flex-none">Done</Button>
        </div>
      </div>
    </Dialog>
  )
}
