import { Breadcrumb, Button, Message, AwayChips } from '../../components/settings/Frame'
import { useGo, useMedia, useSettingsPage } from '../../components/settings/hooks'
import { adminAwayWording, type AdminLimit } from '../../lib/adminAway'
import { settingsCrumbs, type Crumb } from '../../lib/settingsRoutes'
import { PlaybackSettings } from './Playback'
import { useSettingsAccess } from './shared'
import { FeaturesHub } from './features/Hub'
import { WhatsNew } from './features/WhatsNew'

/** Settings › Server › Setup & features, and its What’s new page. */
export function FeaturesSettings() {
  const page = useSettingsPage()
  const { admin, adminLimit } = useSettingsAccess()
  if (!admin) return <Closed limit={adminLimit} />
  return page?.task === 'whats-new' ? <WhatsNew /> : <FeaturesHub />
}

/**
 * Settings itself: an admin opens on Setup & features, anyone else, and an
 * admin kept out away from home, on Playback. At phone width Settings is
 * its list of tabs alone, so neither is drawn there, nor asks for anything.
 */
export function SettingsIndex() {
  const { admin } = useSettingsAccess()
  const wide = useMedia('(min-width: 768px)')
  if (!wide) return null
  return admin ? <FeaturesHub /> : <PlaybackSettings />
}

/**
 * The page for someone it isn’t for: an admin kept out away from home reads
 * the approved away wording, a member that only admins change the server.
 */
function Closed({ limit }: { limit?: AdminLimit }) {
  const go = useGo()
  // A member has no Server group, so the trail names no group.
  const crumbs: Crumb[] = limit ? settingsCrumbs('features') : [{ label: 'Settings', href: '/settings' }, { label: 'Setup & features' }]
  const words = limit ? adminAwayWording(limit) : null
  return (
    <div className="settings-fade">
      <div className="mb-3 flex items-start justify-between gap-3">
        <Breadcrumb crumbs={crumbs} className="pt-1" />
        <AwayChips />
      </div>
      <h2 className="mb-6 text-[22px] font-semibold tracking-tight">Setup &amp; features</h2>
      <Message
        tone={words ? 'warn' : 'info'}
        title={words ? words.short : 'Only admins can change this server’s settings.'}
        actions={<Button small onClick={() => go('/settings/playback')}>Go to Playback</Button>}
      >
        {words ? words.long : 'Your own settings are under You. Ask an admin if something on the server needs changing.'}
      </Message>
      {words && <p className="mt-3 text-[13.5px] text-neutral-400">Settings opens on Playback while this is so.</p>}
    </div>
  )
}
