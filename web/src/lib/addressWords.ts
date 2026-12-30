import { ApiError } from '../api/client'
import type { components } from '../api/schema'
import { awayWords, viewingsWords, type CameFrom } from './activityWords'
import { dateFormat } from './dateFormat'
import { dayKey, dayName, midSentence, onDay } from './days'
import { count, relativeTime, sentence } from './format'
import { timeOfDay } from './timeOfDay'

// An address plays came from, in words: the kind of network it is on and when
// it was seen, and, where an admin has turned the lookup on, roughly where it
// is and whose network it is on. The lookup's setting is worded here too, so
// the panel and Settings say the same of it.

/** "On your home network", "Over your tailnet", "Away from home" or "Away · near Leeds"; nothing where the network isn't known. */
export function onNetwork(from: CameFrom): string {
  if (!from.network) return ''
  return from.network === 'local' ? 'On your home network' : from.network === 'tailnet' ? 'Over your tailnet' : awayWords(from)
}

/** "first seen December 13, last on December 14", "first seen yesterday, last today", or "seen only on December 14". */
export function seenWords(firstAt: string, lastAt: string, now: Date, locale?: string): string {
  const last = onDay(lastAt, now, locale)
  if (dayKey(new Date(firstAt)) === dayKey(new Date(lastAt))) return `seen only ${last}`
  return `first seen ${midSentence(dayName(firstAt, now, locale))}, last ${last}`
}

/** "2 viewings · Dec 14", "9 viewings · today": how many came from an address, and when the newest did. */
export function viewingsLast({ viewings, lastAt }: { viewings: number; lastAt: string }, now: Date, locale?: string): string {
  return `${viewingsWords(viewings)} · ${midSentence(dayName(lastAt, now, locale, 'short'))}`
}

/** "See its 11 viewings in History". */
export const inHistoryWords = (viewings: number) => `See its ${viewings === 1 ? 'viewing' : viewingsWords(viewings)} in History`

/** The most the server lists of an address's people, and of a device's addresses, newest first. */
const LISTED = 50

/** Under a list that stops there, that it does. */
export const newestOnly = (rows: readonly unknown[]) => (rows.length < LISTED ? '' : `The ${LISTED} seen last are listed.`)

/** "1 address", "3 addresses"; nothing where there may be more than are listed. */
export const addressesWords = (rows: readonly unknown[]) => (rows.length < LISTED ? `${rows.length} ${rows.length === 1 ? 'address' : 'addresses'}` : '')

// ---------------------------------------------------------------- roughly where it is

export type Place = components['schemas']['AddressPlace']
export type PlacesSetting = components['schemas']['PlacesSettings']
/** Whose databases: DB-IP's free ones, or MaxMind's with an admin's key. */
export type PlacesSource = PlacesSetting['source']

/** A place's names from the town up, each once: a city can be its own region, or its own country. */
const namesOf = ({ town, region, country }: Place) => [...new Set([town, region, country].filter((n): n is string => !!n))]

/** The time in a zone; nothing for one this browser doesn't know. */
function timeThere(timeZone: string | undefined, now: Date, locale?: string): string {
  if (!timeZone) return ''
  try {
    return `${timeOfDay(now.getTime(), locale, timeZone)} there now`
  } catch {
    return ''
  }
}

/**
 * Roughly where an address is: "Near Leeds, England", then "United Kingdom ·
 * within about 20 km · 6:42 PM there now", as much of it as the database has.
 * Nothing where it names no place. How far off is how far from the town, and a
 * country alone can have many times, so neither is said without what it is of.
 */
export function roughlyWhere(place: Place, now: Date, locale?: string): { where: string; more: string } | undefined {
  const names = namesOf(place)
  if (!names.length) return undefined
  const country = names.length > 1 && names[names.length - 1] === place.country ? names.pop() : undefined
  return {
    where: `${place.town ? 'Near ' : ''}${names.join(', ')}`,
    more: [country, place.town && place.withinKm ? `within about ${count(place.withinKm)} km` : '', place.town || place.region ? timeThere(place.timeZone, now, locale) : ''].filter(Boolean).join(' · '),
  }
}

/**
 * The town on a map, or the region where no town is known: a search for it by
 * its names. The address is never in it, nor anything finer than they are.
 */
export function placeOnMap(place: Place): { label: string; href: string } | undefined {
  const name = place.town || place.region
  return name ? { label: `Open ${name} in a map`, href: `https://www.openstreetmap.org/search?query=${encodeURIComponent(namesOf(place).join(', '))}` } : undefined
}

export const REGISTERED = 'This is where the provider registers the address. The viewer can be a town or more away.'
export const NO_PLACE = 'The database has no place for this address.'

/** Over what the panel says of the server's own address. */
export const OWN_TITLE = 'This server’s own address'

/** The server's own address: a play made on the server has it, and so does everyone's when a proxy hides theirs. */
export const OWN_ADDRESS = 'A play made on the server itself has this address. If plays from anywhere else have it too, a proxy in front of the server isn’t passing viewers’ addresses on. Have the proxy send them in X-Forwarded-For, add it to trusted_proxies in config.yaml and restart the server.'

/**
 * What a screen reader is told of an address's place as the server's answer
 * comes and changes: its first words, as the panel has them, and not the time
 * there, which changes by itself. Nothing while the lookup is off: that is an
 * offer, there to be read.
 */
export function placeNews(p: components['schemas']['ActivityAddressPlace'], now: Date, locale?: string): string {
  if (p.own) return `${OWN_TITLE}.`
  if (p.network !== 'remote' || p.lookup === 'off') return ''
  if (p.lookup !== 'ready') return p.lookup === 'fetching' ? fetchingWords() : FAILED_WORDS
  return roughlyWhere(p.place ?? {}, now, locale)?.where ?? NO_PLACE
}

/** The credit each source asks for beside its places, word for word, with the part that is a link. */
export const PLACES_CREDIT: Record<PlacesSource, { before?: string; link: string; href: string; after?: string }> = {
  dbip: { link: 'IP Geolocation by DB-IP', href: 'https://db-ip.com' },
  maxmind: { before: 'This product includes GeoLite Data created by MaxMind, available from ', link: 'https://www.maxmind.com', href: 'https://www.maxmind.com', after: '.' },
}

// ---------------------------------------------------------------- when a proxy keeps the addresses

/** A proxy the server has no client's address from, as the lookup's setting names it. */
export type HiddenBy = NonNullable<PlacesSetting['hiddenBy']>[number]

/** Where the guide says how a proxy passes viewers' addresses on, and what to check before it is trusted. */
export const PROXY_ADDRESSES_GUIDE = 'https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/remote-access.md#viewers-addresses-behind-a-proxy'
export const PROXY_ADDRESSES_GUIDE_LABEL = 'Viewers’ addresses behind a proxy, in the guide'

/** In place of an address the server never learned, where an admin would have read one. */
export const NO_ADDRESS = 'Not known'
/**
 * Why, for a play from away: it has none only when a proxy brought it and the
 * server couldn't tell who for. The proxy may be the admin's or the viewer's
 * own, and Settings names only one on this machine or a private network, so
 * this says no more than that.
 */
export const NO_ADDRESS_WHY = 'It came through a proxy the server couldn’t take an address from.'

/** "127.0.0.1", "127.0.0.1 and ::1", "10.0.0.2, 10.0.0.3 and ::1". */
const listWords = (names: readonly string[]) => (names.length < 3 ? names.join(' and ') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`)

const proxiesAt = (hidden: readonly HiddenBy[]) => `${hidden.length === 1 ? 'A proxy' : 'Proxies'} at ${listWords(hidden.map((h) => h.proxy))}`

/** Where the list of trusted proxies is set. How an address is written there is the guide's to say: an IPv6 one needs quotes in the file. */
const TRUSTED_PROXIES = 'network.trusted_proxies (WATCHMYMEDIA_TRUSTED_PROXIES in the environment)'

/**
 * Why Activity has no address for the people a proxy brings, and what to do
 * about it: a paragraph for the proxies the server doesn't trust, one for
 * those that send no X-Forwarded-For, and one for those it trusts that named
 * nobody. Nothing where no proxy keeps them.
 *
 * The advice is about a list that decides who counts as at home, so it says
 * what to check before anything is added to it. A proxy that knows one
 * address for everyone (one in Docker Desktop), or that sends no
 * X-Forwarded-For, would have the server take everybody for one machine
 * once trusted, with nothing left to warn of it. One address stands for every
 * proxy at it, and what is listed need not be a proxy of the admin's at all.
 */
export function hiddenByWords(hidden: readonly HiddenBy[] | null | undefined): { title: string; parts: { what: string; todo: string }[]; notes: string[] } | undefined {
  if (!hidden?.length) return undefined
  const untrusted = hidden.filter((h) => h.why === 'untrusted')
  const bare = hidden.filter((h) => h.why === 'no-forwarded-for')
  const unnamed = hidden.filter((h) => h.why !== 'untrusted' && h.why !== 'no-forwarded-for')
  const one = (of: readonly HiddenBy[]) => of.length === 1
  const addresses = (of: readonly HiddenBy[]) => listWords(of.map((h) => h.proxy))
  // The ones nobody listed: whether to list them is the question.
  const unlisted = [...untrusted, ...bare]
  const own = unlisted.filter((h) => h.proxy === '127.0.0.1' || h.proxy === '::1')
  return {
    title: 'Activity has no address for people who come through a proxy',
    parts: [
      ...(untrusted.length
        ? [{
            what: `${proxiesAt(untrusted)} ${one(untrusted) ? 'passes' : 'pass'} people on to this server, and the server isn’t set to believe what ${one(untrusted) ? 'it says' : 'they say'} of who those people are. What they watch is kept with no address, so there is none to show and nothing to look up.`,
            todo: `Before you trust a proxy, see what it knows: its own log should have a different address for each viewer. If it does, list ${addresses(untrusted)} in ${TRUSTED_PROXIES} and restart the server. If it has one address for everyone, as a proxy in Docker Desktop does, don’t: the server would count everyone as at home.`,
          }]
        : []),
      ...(bare.length
        ? [{
            what: `${proxiesAt(bare)} ${one(bare) ? 'passes' : 'pass'} people on to this server without their address in X-Forwarded-For, the one header the server reads it from. What they watch is kept with no address.`,
            todo: `Have ${one(bare) ? 'the proxy' : 'each proxy'} send every viewer’s address in X-Forwarded-For first. Don’t list ${one(bare) ? 'it' : 'them'} in ${TRUSTED_PROXIES} as ${one(bare) ? 'it is' : 'they are'}: the server would count everyone ${one(bare) ? 'it forwards' : 'they forward'} as the proxy’s own machine, at home.`,
          }]
        : []),
      ...(unnamed.length
        ? [{
            what: `${proxiesAt(unnamed)} ${one(unnamed) ? 'is' : 'are'} trusted, but passed people on without saying who they were: ${one(unnamed) ? 'its' : 'their'} X-Forwarded-For named no address. What those people watch is kept with no address.`,
            todo: `Have ${one(unnamed) ? 'the proxy' : 'each proxy'} send every viewer’s address in X-Forwarded-For.`,
          }]
        : []),
    ],
    notes: [
      ...(own.length ? [`${addresses(own)} ${one(own) ? 'is' : 'are'} this machine itself: listing ${one(own) ? 'it' : 'them'} trusts every proxy that runs here, so check each one.`] : []),
      ...(unlisted.length ? [`If you run no proxy at ${one(unlisted) ? 'that address' : 'one of those addresses'}, a viewer’s own proxy sent what came from it, and there is nothing to change.`] : []),
    ],
  }
}

// ---------------------------------------------------------------- looking places up

export const UNAVAILABLE = 'This server is told never to reach the internet, so it can’t fetch the databases it would look addresses up in.'

/** Which settings tell it so: either one, and the server can't say which to a page. */
export const UNAVAILABLE_SETTING = 'To change that, set `updates.enabled` to true in the server’s config.yaml (`WATCHMYMEDIA_UPDATES_ENABLED`), check that `places.url` (`WATCHMYMEDIA_PLACES_URL`) isn’t empty, and restart the server.'

/** What fetching brings down. MaxMind's own databases differ in size, so nothing is said of theirs. */
const downloaded = (source?: PlacesSource) => (source === 'dbip' ? ', about 65 MB' : '')

/** What turning it on does, before anybody has: what it gives, and what it fetches. */
export const offWords = (source: PlacesSource = 'dbip') =>
  `This server can say roughly where an address is, and whose network it’s on. It fetches two databases${source === 'maxmind' ? ' from MaxMind with your key' : downloaded(source)}, and looks addresses up itself, so no address is sent anywhere.`

/** Where the setting is, for whoever can't open it from here. */
export const PLACES_SETTING_AT = 'An admin can turn it on in Settings › Watch history, under Where addresses are.'

/** While the databases are on their way, on an address's panel. */
export const fetchingWords = (source?: PlacesSource) => `The server is fetching the databases it looks addresses up in${downloaded(source)}. The place shows here once they’re in.`

export const FAILED_WORDS = 'The databases couldn’t be fetched, so the server can’t say where this address is.'

/** Megabytes of a thousand, as the sizes said before anything is fetched are: counted in 1,024s the same files would be another number. */
const megabytes = (bytes: number) => `${count(Math.max(1, Math.round(bytes / 1_000_000)))} MB`

/** The setting's switch: what it gives, how fine that is, and that addresses stay here. DB-IP names some large cities by their parts, which can't be told from towns. */
export const PLACES_DETAIL = 'Activity says roughly where an address away from home is, a town or a part of a large city and nothing finer, and whose network it’s on. The server looks each one up on its own disk, so no address leaves it.'

/** What is fetched, from where and how often. */
export const WHAT_IS_FETCHED: Record<PlacesSource, string> = {
  dbip: 'It fetches two free databases by DB-IP from downloads.watchmy.media: about 65 MB to download, 135 MB on disk. It asks for newer ones once a day, and they change once a month.',
  maxmind: 'It fetches MaxMind’s two GeoLite databases from MaxMind, with your key. It asks for newer ones once a day, and they change about twice a week.',
}

/**
 * What the page says of the databases: the ones in place and when newer ones
 * were last asked for, or how fetching them goes, and what went wrong with the
 * last try.
 */
export function databasesWords(p: Pick<PlacesSetting, 'state' | 'source' | 'databaseDate' | 'checkedAt' | 'sizeBytes' | 'error'>, now: number, locale?: string): { line: string; checked?: string; trouble?: string } {
  const why = p.error ? ` ${sentence(p.error)}` : ''
  if (p.state === 'fetching') return { line: `The server is fetching them${downloaded(p.source)}. Activity says where addresses are once they’re in.` }
  if (p.state === 'failed') return { line: '', trouble: `They couldn’t be fetched.${why}` }
  const built = p.databaseDate ? `From ${dateFormat({ month: 'long', day: 'numeric', year: 'numeric', timeZone: 'UTC' }, locale).format(new Date(p.databaseDate))}` : 'In place'
  return {
    line: p.sizeBytes ? `${built} · ${megabytes(p.sizeBytes)} on disk` : built,
    ...(p.checkedAt ? { checked: `checked ${relativeTime(p.checkedAt, now)}` } : {}),
    ...(why ? { trouble: `The last check for newer ones didn’t work.${why} These stay in use.` } : {}),
  }
}

/** What turning it off takes away, and what it leaves. */
export function turnOffWords(p: Pick<PlacesSetting, 'sizeBytes' | 'maxmindKeySet'>) {
  return {
    stops: ['Activity no longer says roughly where an address is, or whose network it’s on.'],
    deleted: [`The databases on this server${p.sizeBytes ? `, ${megabytes(p.sizeBytes)}` : ''}. Turning it on again fetches them again.`],
    stays: ['The history and its addresses, as they are.', ...(p.maxmindKeySet ? ['Your MaxMind account and key, for when it’s turned on again.'] : [])],
  }
}

export const MAXMIND_SIGN_UP = 'https://www.maxmind.com/en/geolite2/signup'
export const MAXMIND_TERMS = 'https://www.maxmind.com/en/geolite/eula'

/** What MaxMind's databases add to DB-IP's, and what they take. */
export const MAXMIND_ADDS = 'MaxMind’s databases also say how far off a town may be and the time there, and newer ones come out about twice a week. They need a free MaxMind account.'

/** An Account ID as MaxMind gives it: a number. */
export const isAccountId = (typed: string) => /^\d+$/.test(typed.trim())

/**
 * Why an account and key weren't kept, in the server's words, and what to do.
 * Only a refusal is about the account and key. For the rest, nothing here
 * blames the server's own connection: MaxMind may have answered with an error.
 */
export function maxMindRefusal(error: unknown, words: (e: unknown) => string): { title: string; text: string } {
  const title = 'The key wasn’t saved'
  const status = error instanceof ApiError ? error.status : 0
  if (status === 422) return { title, text: `${words(error)} Copy both again from your MaxMind account.` }
  // MaxMind's own limit, which names no time to wait: the app's usual words for a 429 would make one up.
  if (error instanceof ApiError && status === 429) return { title, text: sentence(error.message) }
  if (status === 503) return { title: 'MaxMind couldn’t be reached, or didn’t answer as expected', text: `${words(error)} The same key may work later.` }
  return { title, text: words(error) }
}

/** What removing the account and key does. With the lookup off there are no databases, and it takes nothing else. */
export function removeMaxMindWords(on: boolean) {
  const account = 'Your MaxMind account stays as it is.'
  if (!on) return { title: 'Remove the MaxMind key?', deleted: [`Your MaxMind Account ID and license key, from this server. ${account}`] }
  return {
    title: 'Go back to DB-IP’s databases?',
    deleted: [`Your MaxMind Account ID and license key, and MaxMind’s databases, from this server. ${account}`],
    stops: ['Activity no longer says how far off a town may be, or the time there.'],
    stays: ['Roughly where an address is, once the server has fetched DB-IP’s databases again.'],
  }
}

/** What removing them did. */
export const maxMindRemoved = (on: boolean) => (on ? 'Removed. The server uses DB-IP’s databases.' : 'Removed.')

/** What saving an account and key did: with the lookup off nothing is fetched yet. */
export const maxMindSaved = (on: boolean) => (on ? 'Saved. The server fetches MaxMind’s databases from now on.' : 'Saved. MaxMind’s databases are fetched once looking addresses up is on.')

// ---------------------------------------------------------------- Turn on Where addresses are

// The task a feature's card opens: what is fetched and what isn't sent,
// before anything is turned on; the databases on their way; and the end,
// once they are in place or couldn't be fetched. `**…**` is said with
// weight and `` `…` `` is an address, as the page draws them.

/** Which of the task's screens the setting stands at. */
export type PlacesScreen = 'turn-on' | 'unavailable' | 'fetching' | 'failed' | 'on'

export function placesScreen(p: Pick<PlacesSetting, 'enabled' | 'available' | 'state'>): PlacesScreen {
  if (!p.enabled) return p.available ? 'turn-on' : 'unavailable'
  if (p.state === 'ready') return 'on'
  if (p.state === 'failed') return 'failed'
  return 'fetching'
}

export const PLACES_TASK_TITLE = 'Say roughly where addresses are'
export const PLACES_TASK_LEDE = 'In Activity, an address from outside your home opens a panel that says roughly where it is: a town and a provider.'

/** What turning it on does, in four lines, for the source it would fetch from. */
export function placesTaskFacts(source: PlacesSource = 'dbip'): { term: string; text: string }[] {
  return [
    {
      term: 'What is fetched',
      text: source === 'maxmind'
        ? 'MaxMind’s GeoLite town and network databases, from MaxMind with your key: now, and about twice a week as they change.'
        : 'DB-IP’s free town and network databases: **65 MB**, from `downloads.watchmy.media`, now and once a month. They take **135 MB** on disk.',
    },
    { term: 'What leaves the server', text: '**Nothing.** Addresses are looked up here, and none is sent anywhere.' },
    { term: 'Who sees the place', text: 'Admins, in Activity.' },
    { term: 'How exact it is', text: 'A town is a guess from the network. It is often the provider’s nearest city.' },
  ]
}

/**
 * While the databases come: how much, from where, and that the page can be
 * left, naming the page that says when they are in: Setup & features when
 * the task was opened from there, else Watch history.
 */
export function placesFetchingWords(source: PlacesSource = 'dbip', from?: string | null) {
  return {
    title: 'Fetching the databases',
    lede: 'Where addresses are is on. Activity says where an address is once the databases are in place.',
    size: source === 'maxmind' ? 'MaxMind’s two databases' : 'About 65 MB',
    from: source === 'maxmind' ? 'From MaxMind, with your key. It takes a minute or a few.' : 'From `downloads.watchmy.media`. It takes a minute or a few.',
    leave: `You can leave this page. The fetch carries on, and ${from === 'features' ? 'Setup & features' : 'Settings › Watch history'} says when it is done.`,
  }
}

/** The fetch failed: why, in the server's words, and what that leaves. */
export function placesFailedWords(error?: string) {
  return {
    title: 'The databases couldn’t be fetched',
    body: `${error ? `${sentence(error)} ` : ''}Where addresses are is on with nothing to look in yet, so Activity shows addresses without a place.`,
    offline: 'If this server can’t reach the internet at all, turn it off: it has no effect until the databases arrive.',
  }
}

/** Turned off again from the task, before any database was in place. */
export const PLACES_OFF_AGAIN = { title: 'Where addresses are is off again', body: 'Nothing was fetched or kept on this server.' }

/** The end: which databases are in place and what that gives. */
export function placesOnWords(p: Pick<PlacesSetting, 'source' | 'databaseDate' | 'sizeBytes'>, locale?: string) {
  const month = p.databaseDate ? `${dateFormat({ month: 'long', timeZone: 'UTC' }, locale).format(new Date(p.databaseDate))}’s databases` : 'The databases'
  return {
    title: 'Where addresses are is on',
    lede: 'The databases are in place.',
    changed: [`${month} fetched${p.sizeBytes ? `, ${megabytes(p.sizeBytes)} on disk` : ''}`, 'Activity says roughly where an outside address is'],
    next: [
      'Open an address in Activity to see its town and provider.',
      'Earlier plays and sign-ins are looked up the same way, when you open them.',
      p.source === 'maxmind' ? 'Newer databases are fetched about twice a week.' : 'Newer databases are fetched each month.',
    ],
  }
}
