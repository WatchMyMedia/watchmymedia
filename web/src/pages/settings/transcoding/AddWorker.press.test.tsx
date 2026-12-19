// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { QueryClient } from '@tanstack/react-query'
import { beforeEach, describe, expect, it } from 'vitest'
import { serverQuery } from '../../../api/queries'
import { workersHubQuery } from '../../../api/workers'
import { draw, fakeServer } from '../../../testing/press'
import { hub, RELEASE, VERSION } from '../../../lib/workersStandIns'
import { JoinStartStep } from './AddWorker'

// Add a worker pressed, against a stand-in server.

let qc: QueryClient
beforeEach(() => {
  fakeServer()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(serverQuery.queryKey, { name: 'Lantern House', version: VERSION, apiLevel: 48 } as never)
})

const start = (version: string) => {
  const h = hub({ version })
  qc.setQueryData(workersHubQuery.queryKey, h)
  return draw(<JoinStartStep place="mac" hub={h} waiting={[]} dockerGpu="dri" onDockerGpu={() => {}} onPlace={() => {}} />, { path: '/settings/transcoding/workers/add/start', qc })
}

describe('Start it on a Mac', () => {
  it('a release, stamped v3.3.0, downloads its own app here and says 3.3.0', async () => {
    const page = await start(VERSION)
    const link = page.button(/^Download for Mac/) as HTMLAnchorElement
    expect(link.href).toBe(`https://github.com/WatchMyMedia/watchmymedia/releases/download/v${RELEASE}/WatchMyMedia-${RELEASE}.dmg`)
    expect(link.target).toBe('')
    expect(page.words()).toContain(`Version ${RELEASE}, the same as this server.`)
    expect(page.words()).not.toContain(VERSION)
  })

  it('a build that isn’t a release opens the download page in a tab of its own', async () => {
    const page = await start('v3.3.0-12-gabc1234')
    const link = page.button(/^Download for Mac/) as HTMLAnchorElement
    expect(link.href).toBe('https://watchmy.media/download')
    expect(link.target).toBe('_blank')
    expect(link.rel).toBe('noreferrer')
  })
})
