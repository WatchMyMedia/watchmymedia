import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import { householdChange, householdLanguagesOf, householdList } from '../../../api/setup'
import { useAuth } from '../../../authContext'
import { FlowFrame } from '../../../components/settings/Flow'
import { LeaveCheck } from '../../../components/settings/Dialogs'
import { Button, Card, LoadingRows, Message, fieldInput } from '../../../components/settings/Frame'
import { errorText } from '../../../components/settings/hooks'
import { IconButton } from '../../../components/Icon'
import { adminAwayWording } from '../../../lib/adminAway'
import { sameValue } from '../../../lib/drafts'
import { languageName } from '../../../lib/format'
import { commonLanguages, MAX_LANGUAGES, moveLanguage } from '../../../lib/languagePreferences'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { browserLanguage, householdSavedNotice, languageNote } from '../../../lib/setupRules'
import { setFlash, useLeaveAfterSave } from './hooks'


/**
 * The household's languages, in order: one list that is the audio a title
 * starts in, the subtitles offered first, and the languages subtitle
 * searches look for. First-run setup's step three and Languages for the
 * household both draw it. While it is empty it offers the browser's
 * language in one press.
 */
export function HouseholdLanguageList({ languages, onChange, disabled }: { languages: string[]; onChange: (next: string[]) => void; disabled?: boolean }) {
  const id = useId()
  const select = useRef<HTMLSelectElement>(null)
  const [picked, setPicked] = useState('')
  const [hint, setHint] = useState<string | null>(null)
  const full = languages.length >= MAX_LANGUAGES
  const offered = commonLanguages.filter((t) => !languages.includes(t))
  const suggestion = browserLanguage(typeof navigator === 'undefined' ? [] : navigator.languages ?? [], commonLanguages)
  const add = () => {
    if (!picked) {
      setHint('Choose a language from the list first.')
      select.current?.focus()
      return
    }
    onChange([...languages, picked])
    setPicked('')
    setHint(null)
  }
  return (
    <Card>
      {languages.length > 0 ? (
        <ol aria-label="The household’s languages, in order">
          {languages.map((tag, i) => {
            const name = languageName(tag)
            return (
              <li key={tag} className="flex items-center gap-3 border-t border-line py-2 pr-3 pl-5 first:border-t-0">
                <span aria-hidden="true" className="w-[18px] shrink-0 text-[13.5px] text-neutral-400">{i + 1}</span>
                <span className="min-w-0 flex-1 font-semibold break-words">
                  <span className="sr-only">{i + 1}. </span>{name}
                  <small className="block text-[13px] font-normal text-neutral-400">{languageNote(languages, i)}</small>
                </span>
                <IconButton label={`Move ${name} up`} icon="arrow-up" size={18} disabled={disabled || i === 0} onClick={() => onChange(moveLanguage(languages, i, -1))} />
                <IconButton label={`Move ${name} down`} icon="arrow-down" size={18} disabled={disabled || i === languages.length - 1} onClick={() => onChange(moveLanguage(languages, i, 1))} />
                <IconButton label={`Remove ${name}`} icon="close" size={18} disabled={disabled} onClick={() => onChange(languages.filter((t) => t !== tag))} />
              </li>
            )
          })}
        </ol>
      ) : (
        <div className="p-5">
          <p className="text-sm text-neutral-400">No languages chosen yet.</p>
          {suggestion && (
            <Button className="mt-2.5" disabled={disabled} onClick={() => onChange([suggestion])}>
              Use {languageName(suggestion)}, this browser’s language
            </Button>
          )}
        </div>
      )}
      <div className="border-t border-line px-5 py-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <label htmlFor={id} className="sr-only">Add a language</label>
          <select
            id={id}
            ref={select}
            value={picked}
            disabled={disabled || full}
            onChange={(e) => { setPicked(e.target.value); setHint(null) }}
            aria-describedby={hint || full ? `${id}-hint` : undefined}
            className={`${fieldInput} min-w-0 flex-1 basis-52 sm:max-w-xs`}
          >
            <option value="">Add a language…</option>
            {offered.map((t) => <option key={t} value={t}>{languageName(t)}</option>)}
          </select>
          <Button disabled={disabled || full} onClick={add}>Add</Button>
        </div>
        {(hint || full) && (
          <p id={`${id}-hint`} role={hint ? 'status' : undefined} className="mt-2 text-sm text-neutral-400">
            {full ? `That’s ${MAX_LANGUAGES}, the most a household can have. Remove one before adding another.` : hint}
          </p>
        )}
      </div>
    </Card>
  )
}

/** What the household's languages set, and for whom: the help beside the list. */
export function HouseholdHelp() {
  return (
    <>
      <h4>What the languages set</h4>
      <p>The audio a title starts in, the subtitles offered first, and the languages subtitle searches look for.</p>
      <h4>For whom</h4>
      <p>People added from now on, and anyone who hasn’t chosen their own.</p>
      <h4>Each person can change theirs</h4>
      <p>In Settings › Audio &amp; subtitles. Their own list replaces this one for them.</p>
    </>
  )
}

const hub = settingsHref('subtitles')

/**
 * Languages for the household: one step, with the list, what it sets and
 * for whom, and Save languages. It ends on Audio & subtitles, which says
 * what was saved.
 */
export function HouseholdLanguagesFlow() {
  const auth = useAuth()
  const allowed = !!auth.user?.isAdmin && auth.adminAllowed
  const settings = useQuery({ ...settingsQuery, enabled: allowed })
  const update = useUpdateSettings()
  const from = useRouterState({ select: (s) => String((s.location.search as Record<string, unknown>).from ?? '') })
  const { leaving, leave } = useLeaveAfterSave()
  const saved = settings.data ? householdList(settings.data) : null
  const keeps = !!householdLanguagesOf(settings.data)
  const [draft, setDraft] = useState<string[] | null>(null)
  const list = draft ?? saved ?? []
  const dirty = !!saved && !!draft && !sameValue(saved, draft)
  const save = () => {
    if (!dirty) return
    update.mutate(householdChange(list), {
      onSuccess: (after) => {
        const fallback = after.subtitles.languages
        setFlash('subtitles', { ...householdSavedNotice(list, list.length > 0 && sameValue(fallback, list)), ...(from === 'features' ? { back: { label: 'Back to Setup & features', href: '/settings/features' } } : {}) })
        leave(hub)
      },
    })
  }
  let gate: string | null = null
  if (!auth.user?.isAdmin) gate = 'Only admins can change the server’s settings.'
  else if (!auth.adminAllowed) gate = adminAwayWording(auth.adminLimit ?? 'network').long
  else if (settings.data && !keeps) gate = 'This server keeps no languages for the household. Each person chooses their own in Settings › Audio & subtitles.'
  return (
    <FlowFrame
      tab="subtitles"
      crumbs={settingsCrumbs('subtitles', { label: 'Languages for the household' })}
      exit={from === 'features' ? { label: 'Setup & features', href: '/settings/features' } : undefined}
      title="Languages for the household"
      lede="The languages people on this server watch in, in order. The first one a title has is used."
      help={gate || !saved ? undefined : <HouseholdHelp />}
      back={gate ? { label: 'Back to Audio & subtitles', href: hub } : { label: 'Cancel', href: from === 'features' ? '/settings/features' : hub }}
      next={gate || !saved ? undefined : {
        label: 'Save languages',
        onClick: save,
        busy: update.isPending,
        busyLabel: 'Saving…',
        disabled: !dirty,
        reason: !dirty ? (saved.length ? 'Change the list to save it.' : 'Choose a language to save.') : undefined,
      }}
    >
      {gate ? <p className="rounded-xl border border-line bg-surface p-5">{gate}</p> : saved ? (
        <div className="max-w-2xl">
          <LeaveCheck when={dirty && !leaving} what="The languages you chose for the household aren’t saved." />
          <HouseholdLanguageList languages={list} disabled={update.isPending} onChange={(next) => { setDraft(next); update.reset() }} />
          {update.isError && <Message tone="err" focus title="The languages weren’t saved" className="mt-5">{errorText(update.error)}</Message>}
        </div>
      ) : settings.isError ? (
        <Message tone="err" title="Couldn’t load the household’s languages" actions={<Button small onClick={() => void settings.refetch()}>Try again</Button>}>
          {errorText(settings.error)}
        </Message>
      ) : <LoadingRows rows={3} />}
    </FlowFrame>
  )
}
