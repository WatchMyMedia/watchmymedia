import { useSettingsPage } from '../../components/settings/hooks'
import { personId } from '../../lib/usersSettings'
import { ServerOnly } from './SettingsLayout'
import { AddPersonFlow } from './users/AddFlow'
import { UsersHub } from './users/Hub'
import { PersonPage } from './users/Person'
import { WatchPartFlow, WatchSetupFlow } from './users/WatchFlow'

/**
 * Settings › Users: the hub with everyone and
 * what everyone can do, a page for each person, Add a person as a flow, and
 * what a person can watch: its guided setup, then one part on one screen.
 */
export function UsersSettings() {
  const page = useSettingsPage()
  if (page?.kind === 'flow') {
    if (page.task === 'watch-setup') return <WatchSetupFlow key={page.params.id} id={personId(page.params.id)} step={page.params.step} />
    if (page.task === 'watch-part') return <WatchPartFlow key={`${page.params.id}-${page.params.part}`} id={personId(page.params.id)} part={page.params.part} />
    return <AddPersonFlow step={page.params.step} />
  }
  return (
    <ServerOnly tab="users">
      {page?.kind === 'item' ? <PersonPage key={page.params.id} id={personId(page.params.id)} /> : <UsersHub />}
    </ServerOnly>
  )
}
