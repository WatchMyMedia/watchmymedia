import { useSettingsPage } from '../../components/settings/hooks'
import { ServerAiHub } from './serverAi/Hub'
import { TurnOnFlow } from './serverAi/TurnOn'
import { ServerOnly } from './SettingsLayout'

/** Settings › Server › AI: the hub, and the Turn on task. Admins only. */
export function ServerAiSettings() {
  const page = useSettingsPage()
  if (page?.task === 'turn-on') return <ServerOnly tab="server-ai"><TurnOnFlow step={page.params.step} /></ServerOnly>
  return <ServerOnly tab="server-ai"><ServerAiHub /></ServerOnly>
}
