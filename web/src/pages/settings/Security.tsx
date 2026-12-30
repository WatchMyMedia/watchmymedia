import { useSettingsPage } from '../../components/settings/hooks'
import { ServerOnly } from './SettingsLayout'
import { SecurityHub } from './security/Hub'
import { SignInProtectionFlow } from './security/SignInFlow'
import { AwayFlow } from './security/Away'

/**
 * Settings › Security: the hub says where this
 * browser is and holds both protections; turning sign-in protection on is
 * a flow that ends by trying the check, and Away from home sets up the
 * address, that check and admin settings from anywhere in one task.
 */
export function SecuritySettings() {
  const page = useSettingsPage()
  if (page?.kind === 'flow' && page.task === 'away') return <AwayFlow step={page.params.step} rest={page.params.rest} />
  if (page?.kind === 'flow') return <SignInProtectionFlow step={page.params.step} rest={page.params.rest} />
  return (
    <ServerOnly tab="security">
      <SecurityHub />
    </ServerOnly>
  )
}
