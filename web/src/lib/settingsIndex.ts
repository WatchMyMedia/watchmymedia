import { SOUND_ROWS } from './sound'
import { shownTabs, type SettingsCondition, type SettingsTab } from './settingsRoutes'
import type { SearchGroup } from './settingsSearch'
import { SKIP_KINDS } from './youSettings'

// What Search settings finds: every tab, and on each tab's page the settings
// and tasks people look for by name. Rows made of data (a library, a tuner, a
// person), values, the choices inside a menu and helper text are left out.
//
// `id` is the setting's anchor: its row carries `data-setting` with it, and
// `/settings/<tab>#<id>` opens the page there. `heading` is the section it
// sits under on the page; `words` are other names people use for it; `when`
// is the condition its row is shown under, as the page decides it.

export type SettingsEntry = {
  tab: SettingsTab
  id: string
  name: string
  heading?: string
  words?: readonly string[]
  when?: SettingsCondition
}

/** Other words for a whole tab, for when what is typed is what the tab is about. */
export const TAB_WORDS: Partial<Record<SettingsTab, readonly string[]>> = {
  features: ['setup', 'what’s new', 'new features'],
  subtitles: ['captions', 'CC', 'language', 'dub'],
  about: ['version', 'update'],
  'plex-sending': ['send', 'sync', 'scrobble', 'watched'],
  ai: ['Anthropic', 'OpenAI', 'Google', 'Claude', 'ChatGPT', 'Gemini', 'API key', 'recap'],
  'server-ai': ['Anthropic', 'OpenAI', 'Google', 'Claude', 'ChatGPT', 'Gemini', 'API key', 'Fix matches'],
  inbox: ['approve', 'problems', 'reports'],
  libraries: ['folders', 'media'],
  'live-tv': ['tuner', 'antenna', 'HDHomeRun', 'DVR', 'record'],
  users: ['accounts', 'members'],
  integrations: ['Radarr', 'Sonarr', 'Seerr'],
  ratings: ['reviews', 'scores', 'Rotten Tomatoes', 'IMDb', 'Metacritic', 'MDBList'],
  plex: ['import'],
  history: ['plays', 'statistics'],
  transcoding: ['GPU', 'encoder', 'hardware', 'ffmpeg'],
  security: ['captcha'],
}

const soundName = (id: (typeof SOUND_ROWS)[number]['id']) => SOUND_ROWS.find((r) => r.id === id)!.label
const SOUND_WORDS = ['loud', 'night', 'volume', 'dialogue']

export const SETTINGS_ENTRIES: readonly SettingsEntry[] = [
  ...SKIP_KINDS.map((k): SettingsEntry => ({ tab: 'playback', id: `skip-${k.kind}`, name: k.label, heading: 'Skipping' })),
  { tab: 'playback', id: 'autoplay', name: 'Play the next episode by itself', heading: 'Next episode', words: ['autoplay', 'binge'] },
  { tab: 'playback', id: 'reminders', name: 'Remind me', heading: 'Live TV reminders', when: 'reminders' },

  { tab: 'subtitles', id: 'audio-languages', name: 'Audio languages', words: ['dub'] },
  { tab: 'subtitles', id: 'boost-dialogue', name: soundName('dialogueBoost'), heading: 'Sound', words: SOUND_WORDS, when: 'sound' },
  { tab: 'subtitles', id: 'reduce-loud-sounds', name: soundName('reduceLoudSounds'), heading: 'Sound', words: SOUND_WORDS, when: 'sound' },
  { tab: 'subtitles', id: 'subtitle-languages', name: 'Subtitle languages', words: ['captions', 'CC'] },
  { tab: 'subtitles', id: 'start-subtitles', name: 'Start subtitles', words: ['captions', 'CC', 'forced'] },
  { tab: 'subtitles', id: 'automatic-download', name: 'Automatic download', heading: 'Start subtitles', words: ['OpenSubtitles', 'subtitle download'] },
  { tab: 'subtitles', id: 'subtitle-size', name: 'Subtitle size', words: ['captions', 'CC', 'text size', 'font'], when: 'sound' },
  { tab: 'subtitles', id: 'opensubtitles', name: 'OpenSubtitles account', heading: 'Server subtitle service', when: 'admin' },
  { tab: 'subtitles', id: 'fallback-languages', name: 'Fallback languages', heading: 'Server subtitle service', when: 'admin' },
  { tab: 'subtitles', id: 'household-languages', name: 'Languages for the household', heading: 'For the household', words: ['default language', 'household', 'family'], when: 'admin' },
  { tab: 'subtitles', id: 'fix-subtitle-timing', name: 'Fix subtitle timing', heading: 'For the household', words: ['captions', 'CC', 'sync', 'out of sync', 'early', 'late', 'drift', 'frame rate'], when: 'fixTiming' },
  { tab: 'subtitles', id: 'who-can-download-subtitles', name: 'Who can download', heading: 'Server subtitle service', when: 'admin' },

  { tab: 'notifications', id: 'new-episodes', name: 'New episodes', heading: 'On this browser', words: ['alerts'] },
  { tab: 'notifications', id: 'new-episodes-closed', name: 'Even when WatchMyMedia is closed', heading: 'On this browser', words: ['push', 'web push', 'background', 'browsers'], when: 'push' },
  { tab: 'notifications', id: 'shows-you-follow', name: 'Shows you follow' },

  { tab: 'ai', id: 'ai-key', name: 'Your AI key', words: ['API key', 'Anthropic', 'OpenAI', 'Google', 'Claude', 'ChatGPT', 'Gemini', 'model'], when: 'ai' },
  { tab: 'ai', id: 'ai-ask', name: 'Ask the library', heading: 'What you can use', words: ['search in plain words'], when: 'ai' },
  { tab: 'ai', id: 'ai-recap', name: 'Recap', heading: 'What you can use', words: ['story so far'], when: 'ai' },
  { tab: 'ai', id: 'ai-scene', name: 'Questions while you watch', heading: 'What you can use', words: ['who is in this scene', 'player'], when: 'ai' },
  { tab: 'ai', id: 'ai-tonight', name: 'Tonight', heading: 'What you can use', words: ['picks', 'Home row'], when: 'ai' },
  { tab: 'ai', id: 'ai-use', name: 'Your use this month', words: ['tokens', 'cost', 'spend'], when: 'ai' },

  { tab: 'plex-sending', id: 'send-what-i-watch', name: 'Send what I watch to Plex', words: ['sync', 'watched', 'scrobble'], when: 'sending' },

  { tab: 'account', id: 'password', name: 'Your password', heading: 'Password', words: ['change password'] },
  { tab: 'account', id: 'passkeys', name: 'Passkeys', when: 'passkeys' },
  { tab: 'account', id: 'devices', name: 'Signed-in devices', words: ['sign out', 'log out', 'logout', 'sessions', 'restore key'] },
  { tab: 'account', id: 'link-tv', name: 'Link a TV', heading: 'Signed-in devices', words: ['QR', 'pair', 'code'] },

  // Setup & features: its setup guide, and a card for each feature an owner can turn on. A card's id is its entry's in lib/features.ts.
  { tab: 'features', id: 'setup-guide', name: 'Setup guide', heading: 'Setup', words: ['getting started', 'basics', 'checklist', 'first run'] },
  { tab: 'features', id: 'live-tv', name: 'Live TV', heading: 'More this server can do', words: ['antenna', 'HDHomeRun', 'tuner'] },
  { tab: 'features', id: 'requests', name: 'Requests', heading: 'More this server can do', words: ['Radarr', 'Sonarr', 'Seerr'] },
  { tab: 'features', id: 'lists', name: 'Lists and rows', heading: 'More this server can do', words: ['MDBList', 'Home rows'] },
  { tab: 'features', id: 'review-scores', name: 'Review scores', heading: 'More this server can do', words: ['Rotten Tomatoes', 'IMDb', 'Metacritic', 'ratings'] },
  { tab: 'features', id: 'ai', name: 'AI features', heading: 'More this server can do', words: ['Anthropic', 'OpenAI', 'Google'] },
  { tab: 'features', id: 'plex', name: 'Plex', heading: 'More this server can do', words: ['import', 'watched marks'] },
  { tab: 'features', id: 'people', name: 'People and what they can watch', heading: 'More this server can do', words: ['accounts', 'limits', 'parental'] },
  { tab: 'features', id: 'notifications', name: 'New episode notifications', heading: 'More this server can do', words: ['push', 'follow'] },
  { tab: 'features', id: 'workers', name: 'Workers', heading: 'More this server can do', words: ['transcoding', 'GPU'] },
  { tab: 'features', id: 'places', name: 'Where addresses are', heading: 'More this server can do', words: ['location', 'IP address'] },
  { tab: 'general', id: 'server-name', name: 'Name', heading: 'Server name' },
  { tab: 'general', id: 'away-address', name: 'Address for people away from home', words: ['invite', 'link', 'URL', 'domain', 'public address', 'outside', 'remote access', 'reverse proxy', 'share'] },
  { tab: 'general', id: 'updates', name: 'Check for updates', heading: 'Updates', words: ['version', 'upgrade'] },
  { tab: 'general', id: 'tmdb', name: 'TMDB key', heading: 'Metadata', words: ['The Movie Database', 'posters', 'artwork', 'API key'] },
  { tab: 'general', id: 'trailers', name: 'Trailers from YouTube', heading: 'Trailers' },
  { tab: 'general', id: 'casting', name: 'Casting', words: ['Chromecast', 'cast', 'receiver'] },

  { tab: 'libraries', id: 'add-folder', name: 'Add a folder', words: ['add a library'] },
  { tab: 'libraries', id: 'scan', name: 'Scan every folder', heading: 'Scanning', words: ['rescan', 'refresh'] },
  { tab: 'libraries', id: 'sorting', name: 'Leave out The, A and An', heading: 'Sorting', words: ['sort', 'alphabetical', 'order', 'articles', 'A–Z'] },
  { tab: 'libraries', id: 'network-sign-ins', name: 'Network sign-ins', words: ['NAS', 'network share', 'SMB', 'share password', 'Windows service'], when: 'service' },

  { tab: 'lists', id: 'mdblist', name: 'MDBList', heading: 'Sources', words: ['API key'] },
  { tab: 'lists', id: 'household-lists', name: 'The household’s lists', words: ['make a list'] },
  { tab: 'lists', id: 'default-rows', name: 'Default rows', words: ['home rows', 'row format', 'posters', 'wide cards'] },

  { tab: 'ratings', id: 'mdblist-key', name: 'MDBList key', heading: 'MDBList', words: ['API key'] },
  { tab: 'ratings', id: 'ratings-fetch', name: 'Fetch review scores', heading: 'Review scores', words: ['Rotten Tomatoes', 'RT', 'IMDb', 'Metacritic', 'ratings', 'Turn on review scores'] },
  { tab: 'ratings', id: 'ratings-sources', name: 'Scores to show, in this order', words: ['Rotten Tomatoes', 'IMDb', 'Metacritic', 'Letterboxd', 'Trakt', 'ratings'] },

  { tab: 'live-tv', id: 'tuners', name: 'Tuners', words: ['HDHomeRun', 'antenna', 'add a tuner'] },
  { tab: 'live-tv', id: 'who-can-watch', name: 'Who can watch' },
  { tab: 'live-tv', id: 'guide', name: 'Guide listings', words: ['EPG', 'program guide'] },
  { tab: 'live-tv', id: 'recordings', name: 'Recordings', words: ['DVR', 'record'] },
  { tab: 'live-tv', id: 'channels', name: 'Channels' },

  { tab: 'users', id: 'add-person', name: 'Add a person', words: ['new user', 'account'] },
  { tab: 'users', id: 'people', name: 'People', words: ['accounts', 'members'] },
  { tab: 'users', id: 'who-can-delete', name: 'Who can delete movies and episodes', heading: 'What everyone can do' },
  { tab: 'users', id: 'who-can-download', name: 'Who can download to watch offline', heading: 'What everyone can do', words: ['downloads'] },

  { tab: 'integrations', id: 'who-needs-approval', name: 'Who needs approval', heading: 'Requests' },

  { tab: 'plex', id: 'send-to-plex', name: 'Send to Plex', words: ['who sends', 'sync watched', 'scrobble', 'two-way'] },

  { tab: 'history', id: 'keep-plays', name: 'Keep plays longer than' },
  { tab: 'history', id: 'keep-history', name: 'Keep history for' },
  { tab: 'history', id: 'group-plays', name: 'Count a resumed play as one' },
  { tab: 'history', id: 'trim-stats', name: 'Trim statistics along with history' },
  { tab: 'history', id: 'household', name: 'Let everyone see what’s playing', words: ['now playing'] },
  { tab: 'history', id: 'places', name: 'Where addresses are', words: ['location', 'IP address', 'where', 'town', 'geo', 'provider', 'DB-IP', 'MaxMind', 'Turn on Where addresses are'] },
  { tab: 'history', id: 'places-maxmind', name: 'Use MaxMind’s database', heading: 'Where addresses are', words: ['location', 'IP address', 'geo', 'GeoLite', 'license key', 'Account ID'] },

  { tab: 'transcoding', id: 'encoder', name: 'Encoder', words: ['GPU', 'hardware', 'NVENC', 'Quick Sync', 'VAAPI', 'VideoToolbox', 'AMF', 'Rockchip', 'MPP', 'RK3588'] },
  { tab: 'transcoding', id: 'seek-thumbnails', name: 'Make seek thumbnails', heading: 'Seek thumbnails', words: ['trickplay'] },
  { tab: 'transcoding', id: 'upload-limit', name: 'Remote upload limit', words: ['bandwidth'] },
  { tab: 'transcoding', id: 'workers', name: 'Workers', heading: 'Where video is converted', words: ['Add a worker', 'transcoding worker', 'node', 'Kubernetes', 'cluster', 'distributed', 'remote transcoding'] },
  { tab: 'transcoding', id: 'worker-placement', name: 'Which machine takes a play', words: ['Workers first', 'Workers only', 'placement'] },
  { tab: 'transcoding', id: 'worker-keys', name: 'Worker keys', words: ['revoke', 'workers key', 'token'] },

  { tab: 'server-ai', id: 'server-ai-on', name: 'Turn AI features on or off', words: ['enable', 'disable', 'Anthropic', 'OpenAI', 'Google'] },
  { tab: 'server-ai', id: 'server-ai-key', name: 'The server’s key', words: ['API key', 'Anthropic', 'OpenAI', 'Google', 'model'], when: 'ai' },
  { tab: 'server-ai', id: 'server-ai-features', name: 'AI features', words: ['Fix matches', 'Why a play stuttered', 'Ask the library', 'Recap', 'Questions while you watch', 'Tonight'], when: 'ai' },
  { tab: 'server-ai', id: 'server-ai-people', name: 'Who can use them', heading: 'AI features', words: ['own keys', 'access'], when: 'ai' },
  { tab: 'server-ai', id: 'server-ai-limit', name: 'Monthly limit', heading: 'The server key’s limit and use', words: ['tokens', 'share', 'budget', 'spending', 'cost'], when: 'ai' },

  { tab: 'security', id: 'sign-in-protection', name: 'Sign-in protection', words: ['captcha', 'Turnstile', 'reCAPTCHA'] },
  { tab: 'security', id: 'remote-admin', name: 'Let admins change server settings from anywhere, over HTTPS', heading: 'Admin settings away from home', words: ['remote'] },
  { tab: 'security', id: 'away-from-home', name: 'Away from home', words: ['outside address', 'remote access', 'reverse proxy', 'tunnel', 'domain'] },

  { tab: 'backups', id: 'nightly', name: 'Nightly backups to keep', heading: 'Nightly' },
  { tab: 'backups', id: 'back-up-now', name: 'Back up now', heading: 'By hand' },
  { tab: 'backups', id: 'download-backup', name: 'Download a backup', heading: 'By hand' },
  { tab: 'backups', id: 'restore', name: 'Restore from a backup' },
]

/**
 * The tabs this person's sidebar shows and the settings on them that are
 * there for this person, in order, ready for `searchGroups`. Each group's id
 * is its tab; each item's id its anchor.
 */
export function settingsSearchGroups(holds: (c: SettingsCondition) => boolean): SearchGroup[] {
  return shownTabs(holds).map((t) => ({
    id: t.tab,
    name: t.label,
    words: TAB_WORDS[t.tab],
    items: SETTINGS_ENTRIES.filter((e) => e.tab === t.tab && (!e.when || holds(e.when))),
  }))
}
