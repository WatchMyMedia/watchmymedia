import { lazy, Suspense } from 'react'
import { useSettingsPage } from '../../components/settings/hooks'
import { LoadingRows } from '../../components/settings/Frame'
import { ServerOnly } from './SettingsLayout'
import { EncoderFlow } from './transcoding/EncoderFlow'
import { TranscodingHub } from './transcoding/Hub'
import { UploadLimitPage } from './transcoding/UploadLimit'

// Add a worker and a worker's page load only when opened: most servers never have a worker.
const AddWorkerFlow = lazy(() => import('./transcoding/AddWorker').then((m) => ({ default: m.AddWorkerFlow })))
const WorkerPage = lazy(() => import('./transcoding/Worker').then((m) => ({ default: m.WorkerPage })))

/**
 * Settings › Server › Transcoding: the page, the Choose an encoder flow, the
 * Remote upload limit page, Add a worker and each worker's page.
 */
export function TranscodingSettings() {
  const page = useSettingsPage()
  if (page?.task === 'encoder') return <EncoderFlow step={page.params.step} />
  if (page?.task === 'add-worker') return <Suspense fallback={<LoadingRows rows={3} />}><AddWorkerFlow step={page.params.step} /></Suspense>
  return (
    <ServerOnly tab="transcoding">
      {page?.task === 'upload-limit' ? <UploadLimitPage /> : page?.task === 'worker' ? (
        <Suspense fallback={<LoadingRows rows={4} />}><WorkerPage key={page.params.name} name={page.params.name} /></Suspense>
      ) : <TranscodingHub />}
    </ServerOnly>
  )
}
