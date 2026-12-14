import { useSettingsPage } from '../../components/settings/hooks'
import { ServerOnly } from './SettingsLayout'
import { LibrariesHub } from './libraries/Hub'
import { AddLibraryFlow } from './libraries/AddFlow'
import { LibraryPage } from './libraries/LibraryPage'
import { EditLibraryFlow } from './libraries/EditFlow'
import { ReviewUnmatched } from './libraries/ReviewQueue'
import { MoveFoldersFlow } from './libraries/MoveFlow'
import { SignInPage } from './libraries/ShareSignIn'

/**
 * Settings › Libraries: the hub, one page per
 * library, and the tasks under them — Add a folder, moving folders into a
 * library, Name and folder, and Review unmatched — and, on a server that
 * runs as a Windows service, one page per NAS or computer it signs in to.
 * Flows draw their own kept-out and member screens.
 */
export function LibrariesSettings() {
  const page = useSettingsPage()
  const id = Number(page?.params.id)
  if (page?.task === 'add') return <AddLibraryFlow step={page.params.step} />
  if (page?.task === 'add-folder') return <AddLibraryFlow key={id} step={page.params.step} into={id} />
  if (page?.task === 'move') return <MoveFoldersFlow into={id} />
  if (page?.task === 'edit') return <EditLibraryFlow id={id} />
  if (page?.task === 'unmatched') return <ReviewUnmatched id={id} step={page.params.step} />
  if (page?.task === 'library') return <ServerOnly tab="libraries"><LibraryPage id={id} /></ServerOnly>
  if (page?.task === 'sign-in') return <ServerOnly tab="libraries"><SignInPage key={page.params.host} host={page.params.host} /></ServerOnly>
  return <ServerOnly tab="libraries"><LibrariesHub /></ServerOnly>
}
