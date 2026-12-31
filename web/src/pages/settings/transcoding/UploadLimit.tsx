import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { settingsQuery, useUpdateSettings } from '../../../api/settings'
import type { components } from '../../../api/schema'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { Card, Choice, Field, HubPage, ItemRow, LoadingRows, Message, Section, fieldInput } from '../../../components/settings/Frame'
import { Changed, SavedLine } from '../../../components/settings/SaveBar'
import { saveOnEnter, useDraft } from '../../../components/settings/drafts'
import { errorText } from '../../../components/settings/hooks'
import { settingsCrumbs } from '../../../lib/settingsRoutes'
import { mbps, uploadSaveError, uploadSavedLine, uploadTitle, uploadWarning } from '../../../lib/transcodingSettings'
import { parseUploadMbps, uploadMbps } from '../../../lib/uploadSettings'

type Snapshot = components['schemas']['Snapshot']

const crumbs = settingsCrumbs('transcoding', { label: 'Remote upload limit' })
const LEDE = 'How much of your internet upload the server may use for people away from home.'

/** Said by the page and the bar when another admin saved a limit while this one was being changed. */
const MEANWHILE = 'Someone else changed this while you were here'

/** Why a save was refused; null when the password dialog was cancelled, which says nothing. */
const refusal = (error: unknown) => (visibleConfirmationError(error) ? uploadSaveError(error, errorText) : null)

/** Remote upload limit: one draft, whose save asks for the password away from home. */
export function UploadLimitPage() {
  const settings = useQuery({ ...settingsQuery, refetchInterval: 15_000 })
  const upload = settings.data?.upload
  if (!upload) {
    return (
      <HubPage crumbs={crumbs} title="Remote upload limit" lede={LEDE}>
        {settings.isError ? <Message tone="err" title="Couldn’t load the upload limit">{errorText(settings.error)}</Message>
          : settings.data ? <Message tone="info" title="This server doesn’t have an upload limit">Update the server to set one.</Message>
          : <LoadingRows rows={2} />}
      </HubPage>
    )
  }
  return <UploadDraft upload={upload} readAgain={settings.refetch} />
}

type Edits = { mbps: string; enforce: boolean; base: number }

function UploadDraft({ upload, readAgain }: { upload: Snapshot; readAgain: () => Promise<unknown> }) {
  const update = useUpdateSettings()
  const [edits, setEdits] = useState<Edits | null>(null)
  const revision = upload.policyRevision ?? 0
  const shown = edits ?? { mbps: uploadMbps(upload.configuredBps), enforce: upload.enforcing, base: revision }
  const bps = parseUploadMbps(shown.mbps)
  // Only once something is typed: a limit set through the API can be finer than this field takes.
  const limitChanged = !!edits && bps !== upload.configuredBps
  const enforceChanged = shown.enforce !== upload.enforcing
  const dirty = limitChanged || enforceChanged
  // Another browser saved while this draft was open: say so before Save, not after.
  const stale = dirty && shown.base !== revision
  const edit = (patch: Partial<Edits>) => {
    update.reset()
    setEdits({ ...shown, ...patch, base: dirty ? shown.base : revision })
  }
  const save = async (base: number) => {
    if (bps === undefined) return false
    try {
      await update.mutateAsync({ upload: { bps, enforce: shown.enforce, expectedPolicyRevision: base } })
    } catch (error) {
      // Refused because the limit has moved on: the page and Save mine anyway go by what it is now.
      if (refusal(error)?.conflict) await readAgain()
      throw error
    }
    setEdits(null)
    return { said: uploadSavedLine(bps, shown.enforce) }
  }
  const draft = useDraft({
    name: 'Remote upload limit',
    dirty,
    guarded: true,
    invalid: bps === undefined && 'Fix the limit first.',
    save: () => save(shown.base),
    discard: () => { setEdits(null); update.reset() },
    problem: stale && {
      why: `${MEANWHILE}.`,
      fixes: [{ label: 'Use the latest values', discard: true }, { label: 'Save mine anyway', guarded: true, save: () => save(revision) }],
    },
    why: (error) => {
      const refused = refusal(error)
      return refused && (refused.conflict ? `${MEANWHILE}.` : refused.message)
    },
  })
  const refused = refusal(update.error)
  const warning = dirty ? uploadWarning(upload, bps, shown.enforce) : null
  return (
    <HubPage crumbs={crumbs} title="Remote upload limit" lede={LEDE}>
      <Section>
        <div className="max-w-md">
          <Field label={<>Limit <Changed when={limitChanged} /></>} hint="Streams and downloads away from home share it. 0 means no limit; streams at home don’t count." error={bps === undefined ? 'Enter 0 to 1,000,000 Mbps, with up to three decimal places.' : undefined}>
            {(p) => (
              <div className="flex items-center gap-2">
                <input {...p} inputMode="decimal" value={shown.mbps} readOnly={update.isPending} onChange={(e) => edit({ mbps: e.target.value })} onKeyDown={saveOnEnter} className={`${fieldInput} max-w-[10rem] tabular-nums`} />
                <span className="text-sm text-neutral-400">Mbps</span>
              </div>
            )}
          </Field>
        </div>
        <div className="mt-4 max-w-2xl">
          <Choice name="enforce" type="checkbox" checked={shown.enforce} disabled={update.isPending} onChange={(on) => edit({ enforce: on })} title={<>Enforce the limit <Changed when={enforceChanged} /></>}>
            Off: the server only measures. On: streams are paced to fit, quality steps down, and a play that can’t fit is refused.
          </Choice>
        </div>
        <SavedLine draft={draft} />
      </Section>
      {warning && <Message tone="warn" title={warning.title}>{warning.body}</Message>}
      {stale && <Message tone="err" focus={!!refused} title={MEANWHILE}>It’s now {uploadTitle(upload)}. Your change wasn’t saved.</Message>}
      {refused && !refused.conflict && <Message tone="err" focus title="The upload limit wasn’t saved">{refused.message}</Message>}
      <Section title="Now">
        <Card>
          <ItemRow title="Reserved for plays" detail={`${upload.reservedBps > 0 ? mbps(upload.reservedBps) : 'None'} · ${upload.activeViews} remote ${upload.activeViews === 1 ? 'stream' : 'streams'}`} />
          <ItemRow title="Delivered recently" detail={`${mbps(upload.deliveredBps)} · the last 30 seconds on average`} />
        </Card>
      </Section>
    </HubPage>
  )
}
