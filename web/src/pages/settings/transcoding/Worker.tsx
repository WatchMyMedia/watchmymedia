import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ApiError } from '../../../api/client'
import { problemOf } from '../../../api/problems'
import { serverQuery } from '../../../api/queries'
import { visibleConfirmationError } from '../../../api/withConfirm'
import { invalidateWorkers, removeWorker, testWorker, updateWorker, WORKERS_KEY, workerQuery, workersHubQuery, type WorkerChange, type WorkerDetail } from '../../../api/workers'
import { ConfirmDialog } from '../../../components/settings/Dialogs'
import { Button, Card, fieldInput, HrefLink, HubPage, ItemRow, LoadingRows, Message, Pill, RemoveSection, SaveNote, Section, Spinner, Switch } from '../../../components/settings/Frame'
import { errorText, useFocusBack, useGo, useInstantSave } from '../../../components/settings/hooks'
import { CommandLine } from '../../../components/CommandLine'
import { MachineLoad } from '../../../components/MachineLoad'
import { RenameForm } from '../../../components/settings/RenameForm'
import { noteRemoved, noteRenamed, useRenamedFrom } from './handedOn'
import { MachineName, Stated } from './Workers'
import { useNow } from '../../../components/useNow'
import { plural } from '../../../lib/format'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'
import { testedAt } from '../../../lib/transcodingSettings'
import { itemWords } from '../../../lib/titles'
import {
  canDoRows, conversionWords, folderLine, installWords, limitChoices, limitLine, isApp, playsForWords, removedWords, removeMachineWords, renameRefusal, takePlaysWords, settingsNote, speedWords, workerLede, workerLine, workerPagePoll, workerPill,
  dockerGpuOf, duplicateWords, notSeenSince, waitingToJoin, workerProblemWords, type Doing,
} from '../../../lib/workers'

const hubHref = settingsHref('transcoding')

/**
 * A worker's page: what it is converting, its settings (Take new plays, its
 * limit and its name, each saved when changed), what it can do, how it
 * reads each library folder, how that kind of install updates and stops,
 * and Remove. Remove is off while a worker joined with a shared key is
 * connected; one approved with a key of its own can go at once, since its
 * key goes with it. One request, read again every few seconds only while
 * its test runs or its last plays finish.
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
          <Message tone={gone ? 'info' : 'err'} title={gone ? <Stated text={`No worker called ${name}`} stated={[name]} /> : 'Couldn’t load this worker'} actions={!gone && <Button small onClick={() => void query.refetch()}>Try again</Button>}>
            {gone ? <>It may have been removed, or been on a shared key and gone for 7 days, which leaves the list. <HrefLink href={hubHref} className="underline">Back to Transcoding</HrefLink></> : errorText(query.error)}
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
  const pill = workerPill(w, now)
  // Remove asks in a dialog, opened from its row or from a banner that says to remove it.
  const [removing, setRemoving] = useState(false)
  // It asks for the password away from home, as the Remove it opens does.
  const removeNow = <Button small variant="danger" guarded onClick={() => setRemoving(true)}>Remove…</Button>
  const named = (text: string) => <Stated text={text} stated={[w.name]} />
  const twice = duplicateWords(w)
  const since = notSeenSince(w, now)
  const put = (x: WorkerDetail | Omit<WorkerDetail, 'plays' | 'keyName'>) => {
    qc.setQueryData<WorkerDetail>(workerQuery(w.name).queryKey, (old) => old && { ...old, ...x })
    // The Transcoding page reads it again when it next opens.
    void qc.invalidateQueries({ queryKey: WORKERS_KEY, refetchType: 'none' })
  }
  const test = useMutation({ mutationFn: () => testWorker(w.name), onSuccess: put })
  const allowSoftware = useMutation({ mutationFn: () => updateWorker(w.name, { allowSoftware: true }), onSuccess: put })
  const install = w.install ? installWords(w.install) : null
  const lede = (
    <>
      {workerLede(w, serverVersion, now)}
      {w.address && <> · at <span className="font-mono text-[0.95em]">{w.address}</span></>}
    </>
  )
  let banner = null
  if (twice) {
    banner = <Message tone="warn" title={named(twice.title)} actions={removeNow}>{named(twice.body)}</Message>
  } else if (w.state === 'no_gpu') {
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
    banner = <Message tone="warn" title={named(`${w.name} needs an update`)}>{workerLine(w, serverVersion, now)}</Message>
  } else if (w.state === 'not_answering') {
    banner = (
      <Message tone="info" title={named(waitingToJoin(w) ? `${w.name} hasn’t joined yet` : since ? `${w.name} hasn’t been seen since ${since}` : `${w.name} isn’t connected`)} actions={since ? removeNow : undefined}>
        {workerLine(w, serverVersion, now)}
      </Message>
    )
  } else if ((w.state === 'paused' || w.state === 'draining') && w.joined) {
    banner = w.safeToStop
      ? <Message tone="ok" title={named(`It’s safe to stop ${w.name} now`)}>It has nothing left to convert, so stopping its machine stops no play.</Message>
      : <Message tone="info" title={named(`${w.name} is finishing ${plural(w.used, 'play')}`)}>No new plays start on it. This page says when it is safe to stop.</Message>
  }
  return (
    <HubPage crumbs={crumbs} title={<MachineName as="span" name={w.name} />} pill={{ tone: pill.tone, label: <>{pill.busy && <Spinner />}{pill.label}</> }} lede={lede} banner={banner}>
      <ConvertingSection w={w} />
      <SettingsSection w={w} onSaved={put} />
      <Section title="What it can do">
        <Card padded>
          {w.capabilities ? (
            <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[8.5rem_minmax(0,1fr)] sm:gap-y-2.5">
              {[...canDoRows(w.capabilities), ...(install?.installedAs ? [['Installed as', install.installedAs] as [string, string]] : []), ['Tested', testedAt(w.capabilities.detected, new Date(now), 24)] as [string, string]].map(([k, v]) => (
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
      {w.install && <UpdatesSection w={w} />}
      <RemoveWorker w={w} asking={removing} onAsking={setRemoving} />
    </HubPage>
  )
}

/** The plays it is converting now, and its share in use. */
function ConvertingSection({ w }: { w: WorkerDetail }) {
  // The app on a Mac or a PC: one line for whom it converts, as its own Settings says it.
  if (isApp(w.install)) {
    const plays = playsForWords(w.plays)
    return (
      <Section title="Converting now">
        <Card>{plays ? <ItemRow title={plays.title} detail={plays.detail} /> : <p className="px-5 py-3.5 text-sm text-neutral-400">Nothing right now.</p>}</Card>
      </Section>
    )
  }
  return (
    <Section title="Converting now" aside={<MachineLoad used={w.used} limit={w.limit} className="w-36 sm:w-44" />}>
      <Card>
        {w.plays.length ? w.plays.map((p) => {
          const { title, subtitle } = itemWords(p.item)
          const who = `${p.user.name} on ${p.device.name || 'a device'}${p.network === 'local' ? '' : ', away from home'}`
          return <ItemRow key={p.id} title={[title, subtitle].filter(Boolean).join(' · ')} detail={[who, conversionWords(p.stream.source, p.stream.stream), p.transcode ? speedWords(p.transcode.speed) : ''].filter(Boolean).join(' · ')} />
        }) : <p className="px-5 py-3.5 text-sm text-neutral-400">Nothing right now.</p>}
      </Card>
      <p className="mt-2.5 text-[13px] text-neutral-400"><Link to="/activity" className="text-neutral-200 underline hover:text-neutral-100">Open Activity</Link> to see or stop a play.</p>
    </Section>
  )
}

/** Take new plays, its limit, whether it may convert without a GPU, and its name: each saved when changed. */
function SettingsSection({ w, onSaved }: { w: WorkerDetail; onSaved: (x: Omit<WorkerDetail, 'plays' | 'keyName'>) => void }) {
  const taking = useInstantSave<boolean>()
  const limit = useInstantSave<number>()
  const software = useInstantSave<boolean>()
  const save = (change: WorkerChange) => async () => onSaved(await updateWorker(w.name, change))
  return (
    <Section title="Settings">
      <Card>
        <ItemRow
          title="Take new plays"
          detail={takePlaysWords(w.install)}
          control={<Switch label={`${w.name} takes new plays`} checked={taking.shown(!w.paused)} disabled={taking.state.status === 'saving'} onChange={(on) => void taking.run(save({ paused: !on }), on ? `${w.name} takes new plays again.` : 'No new plays start on it.', { value: on })} />}
        >
          <div className="mt-1"><SaveNote state={taking.state} /></div>
        </ItemRow>
        <ItemRow
          title="Plays at once"
          detail={limitLine(w)}
          control={(
            <label>
              <span className="sr-only">Plays at once</span>
              <select className={`${fieldInput} w-auto pr-8`} value={limit.shown(w.maxPlays)} disabled={limit.state.status === 'saving'}
                onChange={(e) => { const n = Number(e.target.value); void limit.run(save({ maxPlays: n }), n > 0 ? `${n} at once.` : w.automatic > 0 ? `Automatic: ${w.automatic} at once.` : 'Automatic.', { value: n }) }}>
                {limitChoices(w).map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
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
            control={<Switch label={`${w.name} converts without a GPU`} checked={software.shown(w.allowSoftware)} disabled={software.state.status === 'saving'} onChange={(on) => void software.run(save({ allowSoftware: on }), on ? 'It takes plays on its processor.' : 'It takes no plays until its GPU works.', { value: on })} />}
          >
            <div className="mt-1"><SaveNote state={software.state} /></div>
          </ItemRow>
        )}
        {/* A worker on a shared key goes by the name in its configuration, so only one with a key of its own can be renamed. */}
        {w.ownKey && <NameRow key={w.name} w={w} />}
      </Card>
      <p className="mt-2.5 text-[13px] text-neutral-400">{settingsNote(w.install)}</p>
    </Section>
  )
}

/** Its name, renamed in place. The page moves to the new name's address, as the worker goes by it from now on. */
function NameRow({ w }: { w: WorkerDetail }) {
  const qc = useQueryClient()
  const go = useGo()
  const [renaming, setRenaming] = useState(false)
  // Renamed here: the page at its new address says so, and Rename has focus again.
  const said = useRenamedFrom(w.name)
  const { ref: opener, back } = useFocusBack<HTMLButtonElement>()
  useEffect(() => {
    if (said) back()
  }, [said, back])
  const rename = useMutation({
    mutationFn: (name: string) => updateWorker(w.name, { name }),
    onSuccess: async (x) => {
      noteRenamed(w.name, x.name)
      await invalidateWorkers(qc)
      go(settingsHref('transcoding', 'workers', x.name), { replace: true })
    },
  })
  if (renaming) {
    return (
      <RenameForm label={<Stated text={`Rename ${w.name}`} stated={[w.name]} />} initial={w.name} hint="Up to 64 characters. Its settings and its key stay as they are." busy={rename.isPending}
        error={rename.isError && renameRefusal(rename.error instanceof ApiError ? rename.error.status : undefined, rename.variables ?? '', errorText(rename.error, ''))}
        onSave={(name) => rename.mutate(name)} onCancel={() => { rename.reset(); setRenaming(false); back() }} />
    )
  }
  return (
    <ItemRow title="Name" detail={<><bdi>{w.name}</bdi>{said && <span role="status" className="mt-0.5 block text-[13px] text-neutral-400">Renamed from <bdi>{said}</bdi>. It goes by this name from now on.</span>}</>}
      control={<Button ref={opener} small onClick={() => setRenaming(true)}>Rename</Button>} />
  )
}

/** How that kind of install updates and how to stop it, with the commands to run on its machine. */
function UpdatesSection({ w }: { w: WorkerDetail }) {
  // The update lines are the server's, which the Transcoding page already read.
  const hub = useQuery({ ...workersHubQuery, staleTime: Infinity, enabled: w.install === 'deb' || w.install === 'rpm' || w.install === 'docker' })
  const words = installWords(w.install, hub.data?.commands?.update, dockerGpuOf(w.system?.gpu, w.capabilities?.hwaccel))
  return (
    <Section title="Updates and stopping">
      <Card>
        <ItemRow title="Updates" detail={<DoingWords doing={words.update} />} />
        <ItemRow title="Stopping it" detail={<DoingWords doing={words.stop} />} />
      </Card>
    </Section>
  )
}

function DoingWords({ doing }: { doing: Doing }) {
  return (
    <>
      {doing.text}
      {doing.how && <span className="mt-2 block">{doing.how}</span>}
      {doing.command && (doing.command.includes('\n')
        ? <pre tabIndex={0} aria-label="The commands to run" className="mt-1.5 overflow-x-auto rounded-md border border-line bg-ground px-2.5 py-1.5 font-mono text-[12.5px] leading-relaxed whitespace-pre text-neutral-100">{doing.command}</pre>
        : <CommandLine className="mt-1.5">{doing.command}</CommandLine>)}
    </>
  )
}

/**
 * Remove. A worker with a shared key is off with its reason while it is
 * connected: it would join again. One approved with a key of its own can go
 * at any time: the server revokes its key, and it asks again to come back.
 */
function RemoveWorker({ w, asking, onAsking: setAsking }: { w: WorkerDetail; asking: boolean; onAsking: (asking: boolean) => void }) {
  const qc = useQueryClient()
  const go = useGo()
  const remove = useMutation({
    mutationFn: () => removeWorker(w.name),
    onSuccess: async () => {
      noteRemoved({ name: w.name, ...removedWords(w) })
      await qc.invalidateQueries({ queryKey: WORKERS_KEY, refetchType: 'none' })
      go(hubHref)
    },
  })
  const key = w.keyName ? `the key ${w.keyName}` : 'its key'
  const own = w.ownKey ? removeMachineWords(w) : null
  const named = (text: string) => <Stated text={text} stated={[w.name, w.keyName]} />
  return (
    <RemoveSection>
      <ItemRow
        title={named(`Remove ${w.name}${own ? '' : ' from this list'}`)}
        detail={own ? named(own.detail) : w.joined
          ? <><bdi className="[overflow-wrap:anywhere]">{w.name}</bdi> is running, so it would join again with its key. Stop it first. To cut off every machine that uses {named(key)}, <HrefLink href={`${hubHref}#worker-keys`} className="text-neutral-200 underline">revoke the key</HrefLink>.</>
          : named(`${w.name} isn’t connected. Removing it forgets its settings here. If it starts again with ${key}, it joins again as new.`)}
        control={<Button small variant="danger" guarded disabled={!own && w.joined} onClick={() => { remove.reset(); setAsking(true) }}>Remove…</Button>}
      />
      {asking && (
        <ConfirmDialog
          title={named(`Remove ${w.name}?`)}
          lede={own ? own.lede : `It leaves this list now, not after 7 days away.`}
          stops={own?.stops}
          deleted={own ? own.deleted : ['Its settings here: Take new plays, its limit, and whether it converts without a GPU.']}
          stays={(own ? own.stays : [`${w.keyName ? `The key ${w.keyName}` : 'Its key'}: if ${w.name} starts again with it, it joins again as new.`, 'The other workers.']).map(named)}
          confirmLabel="Remove"
          guarded
          busy={remove.isPending}
          error={remove.isError && visibleConfirmationError(remove.error) ? workerProblemWords(problemOf(remove.error), w.name) ?? errorText(remove.error) : undefined}
          onConfirm={() => remove.mutate()}
          onClose={() => { remove.reset(); setAsking(false) }}
        >
          {own && <p className="mt-4 text-sm text-neutral-400">{own.back}</p>}
        </ConfirmDialog>
      )}
    </RemoveSection>
  )
}
