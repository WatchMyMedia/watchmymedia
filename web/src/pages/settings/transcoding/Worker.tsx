import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { itemTitle } from '../../../api/activity'
import { ApiError } from '../../../api/client'
import { problemOf } from '../../../api/problems'
import { serverQuery } from '../../../api/queries'
import { removeWorker, testWorker, updateWorker, WORKERS_KEY, workerQuery, type WorkerChange, type WorkerDetail } from '../../../api/workers'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, fieldInput, HrefLink, HubPage, ItemRow, LoadingRows, Message, Pill, RemoveSection, SaveNote, Section, Spinner, Switch } from '../../../components/settings/Frame'
import { errorText, useGo, useInstantSave } from '../../../components/settings/hooks'
import { MachineLoad } from '../../../components/MachineLoad'
import { useNow } from '../../../components/useNow'
import { plural, relativeTime } from '../../../lib/format'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { testedAt } from '../../../lib/transcodingSettings'
import { canDoRows, conversionWords, dayWords, folderLine, limitChoices, limitLine, speedWords, workerLine, workerPagePoll, workerPill, workerProblemWords } from '../../../lib/workers'

const hubHref = settingsHref('transcoding')

/**
 * A worker's page: what it is converting, Take new plays and its limit
 * (each saved when chosen), what it can do, how it reads each library
 * folder, and Remove, off while it is connected. One request, read again
 * every few seconds only while its test runs or its last plays finish.
 */
export function WorkerPage({ name }: { name: string }) {
  const query = useQuery({ ...workerQuery(name), refetchInterval: (q) => workerPagePoll(q.state.data) })
  const server = useQuery(serverQuery)
  const crumbs = settingsCrumbs('transcoding', { label: name })
  const w = query.data
  if (!w) {
    const gone = query.error instanceof ApiError && query.error.status === 404
    return (
      <HubPage crumbs={crumbs} title={name}>
        {query.isError ? (
          <Message tone={gone ? 'info' : 'err'} title={gone ? `No worker called ${name}` : 'Couldn’t load this worker'} actions={!gone && <Button small onClick={() => void query.refetch()}>Try again</Button>}>
            {gone ? <>It may have been removed, or gone for 7 days and left the list. <HrefLink href={hubHref} className="underline">Back to Transcoding</HrefLink></> : errorText(query.error)}
          </Message>
        ) : <LoadingRows rows={4} />}
      </HubPage>
    )
  }
  return <WorkerSections w={w} serverVersion={server.data?.version ?? ''} />
}

function WorkerSections({ w, serverVersion }: { w: WorkerDetail; serverVersion: string }) {
  const qc = useQueryClient()
  const now = useNow(60_000)
  const crumbs = settingsCrumbs('transcoding', { label: w.name })
  const pill = workerPill(w)
  const put = (x: WorkerDetail | Omit<WorkerDetail, 'plays' | 'keyName'>) => {
    qc.setQueryData<WorkerDetail>(workerQuery(w.name).queryKey, (old) => old && { ...old, ...x })
    // The Transcoding page reads it again when it next opens.
    void qc.invalidateQueries({ queryKey: WORKERS_KEY, refetchType: 'none' })
  }
  const test = useMutation({ mutationFn: () => testWorker(w.name), onSuccess: put })
  const allowSoftware = useMutation({ mutationFn: () => updateWorker(w.name, { allowSoftware: true }), onSuccess: put })
  const key = w.keyName ? `the key ${w.keyName}` : 'its key'
  const same = w.state !== 'needs_update'
  const lede = (
    <>
      {[
        'Worker',
        w.joined ? `joined ${dayWords(w.firstSeen)} with ${key}` : `last heard from ${relativeTime(w.lastSeen, now)}`,
        `version ${w.version}${same ? ', the same as this server' : serverVersion ? `, and this server runs ${serverVersion}` : ''}`,
      ].join(' · ')}
      {w.address && <> · at <span className="font-mono text-[0.95em]">{w.address}</span></>}
    </>
  )
  let banner = null
  if (w.state === 'no_gpu') {
    banner = (
      <Message tone="warn" title="Its GPU can’t be used" actions={<>
        <Button small busy={test.isPending} busyLabel="Testing…" disabled={!w.joined} onClick={() => test.mutate()}>Test again</Button>
        <Button small busy={allowSoftware.isPending} onClick={() => allowSoftware.mutate()}>Use it without a GPU</Button>
      </>}>
        {workerLine(w, serverVersion, now)}
        {(test.isError || allowSoftware.isError) && <span role="alert" className="mt-1.5 block text-red-200">{errorText(test.error ?? allowSoftware.error)}</span>}
      </Message>
    )
  } else if (w.state === 'needs_update') {
    banner = <Message tone="warn" title={`${w.name} needs an update`}>{workerLine(w, serverVersion, now)}</Message>
  } else if (w.state === 'not_answering') {
    banner = <Message tone="info" title={`${w.name} isn’t connected`}>{workerLine(w, serverVersion, now)}</Message>
  } else if ((w.state === 'paused' || w.state === 'draining') && w.joined) {
    banner = w.safeToStop
      ? <Message tone="ok" title={`It’s safe to stop ${w.name} now`}>It has nothing left to convert, so stopping its machine stops no play.</Message>
      : <Message tone="info" title={`${w.name} is finishing ${plural(w.used, 'play')}`}>No new plays start on it. This page says when it is safe to stop.</Message>
  }
  return (
    <HubPage crumbs={crumbs} title={w.name} pill={{ tone: pill.tone, label: <>{pill.busy && <Spinner />}{pill.label}</> }} lede={lede} banner={banner}>
      <ConvertingSection w={w} />
      <TakingPlaysSection w={w} onSaved={put} />
      <Section title="What it can do">
        <Card padded>
          {w.capabilities ? (
            <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[8.5rem_minmax(0,1fr)] sm:gap-y-2.5">
              {[...canDoRows(w.capabilities), ['Tested', testedAt(w.capabilities.detected)] as [string, string]].map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-neutral-400">{k}</dt>
                  <dd className="mb-2 text-neutral-200 sm:mb-0 [overflow-wrap:anywhere]">{v}</dd>
                </div>
              ))}
            </dl>
          ) : <p className="text-sm text-neutral-400">It hasn’t reported a test yet.</p>}
          <div className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-2">
            <Button small busy={test.isPending || w.state === 'testing'} busyLabel="Testing…" disabled={!w.joined} onClick={() => test.mutate()}>Test again</Button>
            <span className="text-[13px] text-neutral-400">{w.joined ? 'Takes about half a minute. Its plays carry on.' : `It isn’t connected, so it can’t be tested. It tests itself when it joins again.`}</span>
          </div>
          {test.isError && w.state !== 'no_gpu' && <Message tone="err" className="mt-3" focus title="Couldn’t start the test">{errorText(test.error)}</Message>}
        </Card>
      </Section>
      <Section title="How it reads files">
        {w.folders.length ? (
          <Card>
            {w.folders.map((f) => (
              <ItemRow key={f.folder} title={<span className="font-mono text-[13.5px]">{f.folder}</span>} detail={folderLine(f, w.name)}
                control={f.reads === 'direct' ? <Pill tone="ok">Reads it itself</Pill> : <Pill>Through this server</Pill>} />
            ))}
          </Card>
        ) : <Card padded><p className="text-sm text-neutral-400">It hasn’t been given a file yet. Each library folder shows here once it has.</p></Card>}
        <p className="mt-2.5 text-[13px] text-neutral-400">Either way plays work. Reading a folder itself starts large files sooner. Give the worker the folder at the same path and it notices by itself, checking each file before it uses it.</p>
      </Section>
      <RemoveWorker w={w} />
    </HubPage>
  )
}

/** The plays it is converting now, and its share in use. */
function ConvertingSection({ w }: { w: WorkerDetail }) {
  return (
    <Section title="Converting now" aside={<MachineLoad used={w.used} limit={w.limit} className="w-36 sm:w-44" />}>
      <Card>
        {w.plays.length ? w.plays.map((p) => {
          const { title, subtitle } = itemTitle(p.item)
          const who = `${p.user.name} on ${p.device.name || 'a device'}${p.network === 'local' ? '' : ', away from home'}`
          return <ItemRow key={p.id} title={[title, subtitle].filter(Boolean).join(' · ')} detail={[who, conversionWords(p.stream.source, p.stream.stream), p.transcode ? speedWords(p.transcode.speed) : ''].filter(Boolean).join(' · ')} />
        }) : <p className="px-5 py-3.5 text-sm text-neutral-400">Nothing right now.</p>}
      </Card>
      <p className="mt-2.5 text-[13px] text-neutral-400"><Link to="/activity" className="text-neutral-200 underline hover:text-neutral-100">Open Activity</Link> to see or stop a play.</p>
    </Section>
  )
}

/** Take new plays, its limit, and whether it may convert without a GPU: each saved when chosen. */
function TakingPlaysSection({ w, onSaved }: { w: WorkerDetail; onSaved: (x: Omit<WorkerDetail, 'plays' | 'keyName'>) => void }) {
  const taking = useInstantSave()
  const limit = useInstantSave()
  const software = useInstantSave()
  const save = (change: WorkerChange) => async () => onSaved(await updateWorker(w.name, change))
  return (
    <Section title="Taking plays">
      <Card>
        <ItemRow
          title="Take new plays"
          detail="Turn this off before you shut the machine down. The plays it is converting finish here, no new ones start, and this page says when it is safe to stop."
          control={<Switch label={`${w.name} takes new plays`} checked={!w.paused} disabled={taking.state.status === 'saving'} onChange={(on) => void taking.run(save({ paused: !on }), on ? `${w.name} takes new plays again.` : 'No new plays start on it.')} />}
        >
          <div className="mt-1"><SaveNote state={taking.state} /></div>
        </ItemRow>
        <ItemRow
          title="Plays at once"
          detail={limitLine(w)}
          control={(
            <label>
              <span className="sr-only">Plays at once</span>
              <select className={`${fieldInput} w-auto pr-8`} value={w.maxPlays} disabled={limit.state.status === 'saving'}
                onChange={(e) => { const n = Number(e.target.value); void limit.run(save({ maxPlays: n }), n === 0 ? `Automatic: ${w.automatic} at once.` : `${n} at once.`) }}>
                <option value={0}>Automatic ({w.automatic})</option>
                {limitChoices(w).map((n) => <option key={n} value={n}>{n}</option>)}
              </select>
            </label>
          )}
        >
          <div className="mt-1"><SaveNote state={limit.state} /></div>
        </ItemRow>
        {w.software && (
          <ItemRow
            title="Convert without a GPU"
            detail={`It found no GPU it can use. Its processor would convert up to ${w.capabilities && w.capabilities.maxHeight >= 2160 ? '4K' : '1080p'}, ${plural(w.automatic, 'play')} at once.`}
            control={<Switch label={`${w.name} converts without a GPU`} checked={w.allowSoftware} disabled={software.state.status === 'saving'} onChange={(on) => void software.run(save({ allowSoftware: on }), on ? 'It takes plays on its processor.' : 'It takes no plays until its GPU works.')} />}
          >
            <div className="mt-1"><SaveNote state={software.state} /></div>
          </ItemRow>
        )}
      </Card>
    </Section>
  )
}

/** Remove, off with its reason while the worker is connected: it would join again. */
function RemoveWorker({ w }: { w: WorkerDetail }) {
  const qc = useQueryClient()
  const go = useGo()
  const [asking, setAsking] = useState(false)
  const remove = useMutation({
    mutationFn: () => removeWorker(w.name),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: WORKERS_KEY, refetchType: 'none' })
      go(hubHref)
    },
  })
  const key = w.keyName ? `the key ${w.keyName}` : 'its key'
  return (
    <RemoveSection>
      <ItemRow
        title={`Remove ${w.name} from this list`}
        detail={w.joined
          ? <>{w.name} is running, so it would join again with its key. Stop it first. To cut off every machine that uses {key}, <HrefLink href={`${hubHref}#worker-keys`} className="text-neutral-200 underline">revoke the key</HrefLink>.</>
          : `${w.name} isn’t connected. Removing it forgets its settings here. If it starts again with ${key}, it joins again as new.`}
        control={<Button small variant="danger" disabled={w.joined} onClick={() => { remove.reset(); setAsking(true) }}>Remove</Button>}
      />
      {asking && (
        <ConfirmDialog
          title={`Remove ${w.name}?`}
          lede={`It leaves this list now, not after 7 days away.`}
          deleted={['Its settings here: Take new plays, its limit, and whether it converts without a GPU.']}
          stays={[`${w.keyName ? `The key ${w.keyName}` : 'Its key'}: if ${w.name} starts again with it, it joins again as new.`, 'The other workers.']}
          confirmLabel="Remove"
          busy={remove.isPending}
          error={remove.isError ? workerProblemWords(problemOf(remove.error), w.name) ?? errorText(remove.error) : undefined}
          onConfirm={() => remove.mutate()}
          onClose={() => setAsking(false)}
        />
      )}
    </RemoveSection>
  )
}
