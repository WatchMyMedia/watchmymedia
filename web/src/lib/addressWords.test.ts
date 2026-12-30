import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { errorText } from '../components/settings/hooks'
import { addressesWords, databasesWords, fetchingWords, hiddenByWords, inHistoryWords, isAccountId, maxMindRefusal, maxMindSaved, newestOnly, maxMindRemoved, offWords, onNetwork, placeNews, placeOnMap, PLACES_CREDIT, PLACES_DETAIL, removeMaxMindWords, roughlyWhere, seenWords, turnOffWords, viewingsLast, type Place, type PlacesSetting } from './addressWords'
import { placesFailedWords, placesFetchingWords, placesOnWords, placesScreen, placesTaskFacts } from './addressWords'

const now = new Date(2026, 11, 23, 18, 0)
const at = (month: number, day: number, hour = 12) => new Date(2026, month - 1, day, hour).toISOString()

describe('an address in words', () => {
  it('says which kind of network it is on, and nothing where that isn’t known', () => {
    expect(['local', 'tailnet', 'remote', 'something new', undefined].map((network) => onNetwork({ network }))).toEqual(['On your home network', 'Over your tailnet', 'Away from home', 'Away from home', ''])
    expect([onNetwork({ network: 'remote', near: 'Leeds' }), onNetwork({ network: 'local', near: 'Leeds' })]).toEqual(['Away · near Leeds', 'On your home network'])
  })

  it('says when it was first and last seen, or the one day it was', () => {
    const seen = (from: string, to: string) => seenWords(from, to, now, 'en-US')
    expect(seen(at(12, 13), at(12, 14))).toBe('first seen December 13, last on December 14')
    expect(seen(at(12, 22), at(12, 23))).toBe('first seen yesterday, last today')
    expect(seen(at(12, 20), at(12, 22))).toBe('first seen Sunday, last yesterday')
    expect([seen(at(12, 14, 9), at(12, 14, 21)), seen(at(12, 23), at(12, 23))]).toEqual(['seen only on December 14', 'seen only today'])
  })

  it('counts what came from it, and says when the newest did', () => {
    const last = (viewings: number, lastAt: string) => viewingsLast({ viewings, lastAt }, now, 'en-US')
    expect([last(2, at(12, 14)), last(9, at(12, 23)), last(1, at(12, 20))]).toEqual(['2 viewings · Dec 14', '9 viewings · today', '1 viewing · Sun'])
    expect([inHistoryWords(1), inHistoryWords(1100)]).toEqual(['See its viewing in History', 'See its 1,100 viewings in History'])
  })

  it('says a list that is as long as the server makes one may not be all', () => {
    const rows = (n: number) => Array.from({ length: n })
    expect([1, 3, 50].map((n) => [addressesWords(rows(n)), newestOnly(rows(n))])).toEqual([['1 address', ''], ['3 addresses', ''], ['', 'The 50 seen last are listed.']])
  })
})

const leeds: Place = { town: 'Leeds', region: 'England', country: 'United Kingdom', countryCode: 'GB', provider: 'Example Broadband' }

describe('roughly where an address is', () => {
  // Half past one in the afternoon in Leeds, whatever the clock of the machine this runs on.
  const noon = new Date('2026-12-23T13:30:00Z')
  const where = (place: Place) => roughlyWhere(place, noon, 'en-US')

  it('is a town, or a part of a large city, with its region and country', () => {
    expect(where(leeds)).toEqual({ where: 'Near Leeds, England', more: 'United Kingdom' })
    expect(where({ town: 'Leeds', country: 'United Kingdom' })).toEqual({ where: 'Near Leeds', more: 'United Kingdom' })
    // With no town it is the region, or the country, and near nothing.
    expect(where({ region: 'England', country: 'United Kingdom' })).toEqual({ where: 'England', more: 'United Kingdom' })
    expect(where({ country: 'United Kingdom' })).toEqual({ where: 'United Kingdom', more: '' })
    // A city that is its own region, or its own country, is said once.
    expect(where({ town: 'Berlin', region: 'Berlin', country: 'Germany' })).toEqual({ where: 'Near Berlin', more: 'Germany' })
    expect(where({ town: 'Singapore', region: 'Singapore', country: 'Singapore' })).toEqual({ where: 'Near Singapore', more: '' })
    // A database that names a large city by its parts can't be told from one that names a town.
    expect(where({ town: 'Paris 15 Vaugirard', region: 'Île-de-France', country: 'France' })).toEqual({ where: 'Near Paris 15 Vaugirard, Île-de-France', more: 'France' })
    expect(PLACES_DETAIL).toContain('a town or a part of a large city and nothing finer')
  })

  it('is nothing where the database names no place, though it names the network', () => {
    expect(where({ provider: 'Example Broadband' })).toBeUndefined()
    expect(where({})).toBeUndefined()
  })

  it('says how far off the town may be and the time there, where the database does', () => {
    expect(where({ ...leeds, withinKm: 20, timeZone: 'Europe/London' })?.more).toBe('United Kingdom · within about 20 km · 1:30 PM there now')
    expect(where({ ...leeds, withinKm: 1000 })?.more).toBe('United Kingdom · within about 1,000 km')
    // A zone this browser has never heard of is left out, and the page stands.
    expect(where({ ...leeds, timeZone: 'Europe/Nowhere' })?.more).toBe('United Kingdom')
    // How far off is how far from a town, and a country can have many times.
    expect(where({ country: 'United Kingdom', withinKm: 200, timeZone: 'Europe/London' })?.more).toBe('')
  })

  it('opens the town in a map by its names, and gives the map nothing else', () => {
    expect(placeOnMap(leeds)).toEqual({ label: 'Open Leeds in a map', href: 'https://www.openstreetmap.org/search?query=Leeds%2C%20England%2C%20United%20Kingdom' })
    expect(placeOnMap({ region: 'England', country: 'United Kingdom' })?.label).toBe('Open England in a map')
    expect([placeOnMap({ country: 'United Kingdom' }), placeOnMap({ provider: 'Example Broadband' }), placeOnMap({})]).toEqual([undefined, undefined, undefined])
    // Were the server ever to send more than it should, none of it would go.
    const more = { ...leeds, withinKm: 20, timeZone: 'Europe/London', ip: '203.0.113.48', latitude: 53.8, longitude: -1.55, postal: 'LS1' } as Place
    const asked = new URL(placeOnMap(more)!.href)
    expect([...asked.searchParams]).toEqual([['query', 'Leeds, England, United Kingdom']])
    expect(asked.hash).toBe('')
    // A town whose name has the address's own marks in it stays a name.
    expect(new URL(placeOnMap({ town: 'Oak & Ash #2' })!.href).searchParams.get('query')).toBe('Oak & Ash #2')
  })

  it('is told to a screen reader by its first words, and by none that change by themselves', () => {
    const news = (patch: Partial<Parameters<typeof placeNews>[0]>) => placeNews({ ip: '203.0.113.48', network: 'remote', own: false, lookup: 'ready', source: 'dbip', ...patch }, noon, 'en-US')
    expect(news({ place: { ...leeds, withinKm: 20, timeZone: 'Europe/London' } })).toBe('Near Leeds, England')
    expect(news({})).toBe('The database has no place for this address.')
    expect(news({ lookup: 'fetching' })).toMatch(/^The server is fetching the databases/)
    expect(news({ lookup: 'failed' })).toMatch(/^The databases couldn’t be fetched/)
    expect(news({ own: true, network: 'local' })).toBe('This server’s own address.')
    // An offer to turn it on is there to be read, and one at home has no place.
    expect([news({ lookup: 'off' }), news({ network: 'local' })]).toEqual(['', ''])
  })

  it('credits each database in the words it asks for', () => {
    const credit = ({ before = '', link, after = '' }: (typeof PLACES_CREDIT)['dbip']) => `${before}${link}${after}`
    expect([credit(PLACES_CREDIT.dbip), PLACES_CREDIT.dbip.href]).toEqual(['IP Geolocation by DB-IP', 'https://db-ip.com'])
    expect([credit(PLACES_CREDIT.maxmind), PLACES_CREDIT.maxmind.href]).toEqual(['This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.', 'https://www.maxmind.com'])
  })
})

describe('looking places up, in words', () => {
  const NOW = Date.parse('2026-12-23T18:00:00Z')
  const ready: PlacesSetting = { available: true, enabled: true, maxmindKeySet: false, source: 'dbip', state: 'ready', databaseDate: '2026-12-01T00:30:00Z', checkedAt: '2026-12-23T16:00:00Z', sizeBytes: 134_995_641 }
  const words = (patch: Partial<PlacesSetting>) => databasesWords({ ...ready, ...patch }, NOW, 'en-US')

  it('says the size of what is fetched for DB-IP’s databases, and claims none for MaxMind’s', () => {
    expect([offWords(), offWords('dbip'), fetchingWords('dbip')].every((w) => w.includes('about 65 MB'))).toBe(true)
    expect([offWords('maxmind'), fetchingWords('maxmind'), fetchingWords()].some((w) => w.includes('MB'))).toBe(false)
    expect(offWords()).toContain('no address is sent anywhere')
    // Two sentences.
    expect(offWords().match(/\.(?= |$)/g)).toHaveLength(2)
  })

  it('says the databases’ own date and their size, in the megabytes said before they were fetched', () => {
    expect(words({})).toEqual({ line: 'From December 1, 2026 · 135 MB on disk', checked: 'checked 2 h ago' })
    expect(words({ databaseDate: undefined, checkedAt: undefined, sizeBytes: undefined })).toEqual({ line: 'In place' })
  })

  it('says how fetching goes, and why it didn’t go, in the server’s words', () => {
    expect(words({ state: 'fetching' }).line).toBe('The server is fetching them, about 65 MB. Activity says where addresses are once they’re in.')
    expect(words({ state: 'failed', error: 'the disk is full' })).toEqual({ line: '', trouble: 'They couldn’t be fetched. The disk is full.' })
    // The last good ones stay when a newer check fails.
    expect(words({ error: 'the list of databases couldn’t be read' })).toMatchObject({ line: 'From December 1, 2026 · 135 MB on disk', trouble: 'The last check for newer ones didn’t work. The list of databases couldn’t be read. These stay in use.' })
  })

  it('says what turning it off, and going back to DB-IP’s, takes and leaves', () => {
    expect(turnOffWords(ready).deleted).toEqual(['The databases on this server, 135 MB. Turning it on again fetches them again.'])
    expect(turnOffWords({ maxmindKeySet: false }).deleted[0]).toMatch(/^The databases on this server\. /)
    expect([turnOffWords(ready).stays.length, turnOffWords({ ...ready, maxmindKeySet: true }).stays.length]).toEqual([1, 2])
    expect(removeMaxMindWords(true)).toMatchObject({ title: 'Go back to DB-IP’s databases?', stops: [expect.stringContaining('how far off a town may be')], stays: [expect.stringContaining('DB-IP’s databases')] })
    // With the lookup off there are no databases to go or to go back to: the key is all there is.
    expect(removeMaxMindWords(false)).toEqual({ title: 'Remove the MaxMind key?', deleted: ['Your MaxMind Account ID and license key, from this server. Your MaxMind account stays as it is.'] })
    expect([maxMindRemoved(true), maxMindRemoved(false)]).toEqual(['Removed. The server uses DB-IP’s databases.', 'Removed.'])
    expect([maxMindSaved(true), maxMindSaved(false)].map((w) => w.includes('from now on'))).toEqual([true, false])
  })

  it('says which proxies keep viewers’ addresses from the server, and what to check before trusting one', () => {
    expect([hiddenByWords(undefined), hiddenByWords(null), hiddenByWords([])]).toEqual([undefined, undefined, undefined])
    const one = hiddenByWords([{ proxy: '127.0.0.1', why: 'untrusted' }])!
    expect(one.title).toBe('Activity has no address for people who come through a proxy')
    expect(one.parts).toEqual([{
      what: 'A proxy at 127.0.0.1 passes people on to this server, and the server isn’t set to believe what it says of who those people are. What they watch is kept with no address, so there is none to show and nothing to look up.',
      todo: 'Before you trust a proxy, see what it knows: its own log should have a different address for each viewer. If it does, list 127.0.0.1 in network.trusted_proxies (WATCHMYMEDIA_TRUSTED_PROXIES in the environment) and restart the server. If it has one address for everyone, as a proxy in Docker Desktop does, don’t: the server would count everyone as at home.',
    }])
    // This machine's own address stands for every proxy on it, and what is listed may be nobody's proxy here.
    expect(one.notes).toEqual([
      '127.0.0.1 is this machine itself: listing it trusts every proxy that runs here, so check each one.',
      'If you run no proxy at that address, a viewer’s own proxy sent what came from it, and there is nothing to change.',
    ])
    // Several are named together, and a trusted one that names nobody has advice of its own.
    const both = hiddenByWords([{ proxy: '10.0.0.2', why: 'untrusted' }, { proxy: '10.9.0.1', why: 'unnamed' }, { proxy: '::1', why: 'untrusted' }, { proxy: '10.0.0.3', why: 'untrusted' }])!
    expect(both.parts.map((p) => p.what.split(',')[0])).toEqual(['Proxies at 10.0.0.2', 'A proxy at 10.9.0.1 is trusted'])
    expect(both.parts[0]).toMatchObject({ what: expect.stringMatching(/^Proxies at 10\.0\.0\.2, ::1 and 10\.0\.0\.3 pass people on to this server, and the server isn’t set to believe what they say /), todo: expect.stringContaining('list 10.0.0.2, ::1 and 10.0.0.3 in network.trusted_proxies') })
    expect(both.parts[1]).toEqual({
      what: 'A proxy at 10.9.0.1 is trusted, but passed people on without saying who they were: its X-Forwarded-For named no address. What those people watch is kept with no address.',
      todo: 'Have the proxy send every viewer’s address in X-Forwarded-For.',
    })
    expect(both.notes).toEqual([
      '::1 is this machine itself: listing it trusts every proxy that runs here, so check each one.',
      'If you run no proxy at one of those addresses, a viewer’s own proxy sent what came from it, and there is nothing to change.',
    ])
    const trusted = hiddenByWords([{ proxy: '10.9.0.1', why: 'unnamed' }, { proxy: '10.9.0.2', why: 'unnamed' }])!
    expect(trusted.parts[0].what).toMatch(/^Proxies at 10\.9\.0\.1 and 10\.9\.0\.2 are trusted, but passed people on without saying who they were: their X-Forwarded-For /)
    // A proxy that is trusted already is the admin's own, and nothing more is to be listed.
    expect(trusted.notes).toEqual([])
    // The config file's own words aren't written here: an IPv6 address needs quotes there, and the guide has them.
    expect(JSON.stringify([one, both, trusted])).not.toMatch(/config\.yaml|\[127/)
  })

  it('never says to trust a proxy that sends no X-Forwarded-For as it is', () => {
    const bare = hiddenByWords([{ proxy: '127.0.0.1', why: 'no-forwarded-for' }])!
    expect(bare.parts).toEqual([{
      what: 'A proxy at 127.0.0.1 passes people on to this server without their address in X-Forwarded-For, the one header the server reads it from. What they watch is kept with no address.',
      todo: 'Have the proxy send every viewer’s address in X-Forwarded-For first. Don’t list it in network.trusted_proxies (WATCHMYMEDIA_TRUSTED_PROXIES in the environment) as it is: the server would count everyone it forwards as the proxy’s own machine, at home.',
    }])
    expect(JSON.stringify(bare.parts)).not.toMatch(/If it does, list/)
    const two = hiddenByWords([{ proxy: '10.0.0.2', why: 'no-forwarded-for' }, { proxy: '10.0.0.3', why: 'no-forwarded-for' }, { proxy: '10.0.0.4', why: 'untrusted' }])!
    expect(two.parts.map((p) => p.what.split(' people on')[0])).toEqual(['A proxy at 10.0.0.4 passes', 'Proxies at 10.0.0.2 and 10.0.0.3 pass'])
    expect(two.parts[1].todo).toBe('Have each proxy send every viewer’s address in X-Forwarded-For first. Don’t list them in network.trusted_proxies (WATCHMYMEDIA_TRUSTED_PROXIES in the environment) as they are: the server would count everyone they forward as the proxy’s own machine, at home.')
    // The advice to list one names only the proxy that sends the header.
    expect(two.parts[0].todo).toContain('list 10.0.0.4 in network.trusted_proxies')
    expect(two.notes).toEqual(['If you run no proxy at one of those addresses, a viewer’s own proxy sent what came from it, and there is nothing to change.'])
  })

  it('knows an Account ID', () => {
    expect(['123456', ' 123456 ', '', 'abc', '12a', '-1', '1.5'].map(isAccountId)).toEqual([true, true, false, false, false, false, false])
  })

  it('tells a key MaxMind turned down from one it couldn’t be asked about, and blames no connection for either', () => {
    const said = (status: number, detail: string) => maxMindRefusal(new ApiError(new Response(null, { status }), { detail }), errorText)
    expect(said(422, 'MaxMind refused the Account ID and license key')).toEqual({ title: 'The key wasn’t saved', text: 'MaxMind refused the Account ID and license key. Copy both again from your MaxMind account.' })
    // MaxMind names no time to wait, and none is made up.
    expect(said(429, 'MaxMind allows no more requests for now; try again later')).toEqual({ title: 'The key wasn’t saved', text: 'MaxMind allows no more requests for now; try again later.' })
    expect(said(503, 'the key couldn’t be checked: could not reach MaxMind; try again')).toEqual({ title: 'MaxMind couldn’t be reached, or didn’t answer as expected', text: 'The key couldn’t be checked: could not reach MaxMind; try again. The same key may work later.' })
    expect(said(409, 'this server is told never to reach the internet')).toEqual({ title: 'The key wasn’t saved', text: 'This server is told never to reach the internet.' })
    // The browser couldn't reach this server, which is the one connection to check.
    expect(maxMindRefusal(new TypeError('x'), errorText).text).toBe('The server didn’t answer, so nothing was changed. Check the connection and try again.')
    expect([422, 429, 503].map((status) => said(status, 'x').text).filter((t) => /connection|seconds/.test(t))).toEqual([])
  })
})

describe('Turn on Where addresses are', () => {
  const off = { available: true, enabled: false, state: 'off' } as const
  it('opens the screen the lookup stands at', () => {
    expect(placesScreen(off)).toBe('turn-on')
    expect(placesScreen({ ...off, available: false })).toBe('unavailable')
    expect(placesScreen({ ...off, enabled: true, state: 'fetching' })).toBe('fetching')
    expect(placesScreen({ ...off, enabled: true, state: 'off' })).toBe('fetching')
    expect(placesScreen({ ...off, enabled: true, state: 'failed' })).toBe('failed')
    expect(placesScreen({ ...off, enabled: true, state: 'ready' })).toBe('on')
  })

  it('says what MaxMind’s databases are when the server fetches those', () => {
    expect(placesTaskFacts('maxmind')[0].text).toContain('MaxMind’s GeoLite town and network databases')
    expect(placesFetchingWords('maxmind').size).toBe('MaxMind’s two databases')
    expect(placesFetchingWords().size).toBe('About 65 MB')
  })

  it('says why a fetch failed in the server’s words, as a sentence', () => {
    expect(placesFailedWords('the disk is full').body).toBe('The disk is full. Where addresses are is on with nothing to look in yet, so Activity shows addresses without a place.')
    expect(placesFailedWords().body).toBe('Where addresses are is on with nothing to look in yet, so Activity shows addresses without a place.')
  })

  it('names the month of the databases in place, and their size', () => {
    const w = placesOnWords({ source: 'dbip', databaseDate: '2026-12-01T00:30:00Z', sizeBytes: 134_995_641 }, 'en-US')
    expect(w.changed[0]).toBe('December’s databases fetched, 135 MB on disk')
    expect(placesOnWords({ source: 'maxmind' }).changed[0]).toBe('The databases fetched')
    expect(placesOnWords({ source: 'maxmind' }).next.at(-1)).toBe('Newer databases are fetched about twice a week.')
  })
})
