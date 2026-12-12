import { useSettingsPage } from '../../components/settings/hooks'
import { AddKeyFlow } from './ai/AddKey'
import { AiMain } from './ai/Main'

/** Settings › You › AI: the page, and the Add your key task. */
export function AiSettings() {
  const page = useSettingsPage()
  if (page?.task === 'add-key') return <AddKeyFlow step={page.params.step} />
  return <AiMain />
}
