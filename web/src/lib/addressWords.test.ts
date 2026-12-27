import { describe, expect, it } from 'vitest'
import { addressesWords, databasesWords, fetchingWords, inHistoryWords, isAccountId, maxMindRefusal, maxMindSaved, newestOnly, offWords, onNetwork, placeOnMap, PLACES_CREDIT, removeMaxMindWords, roughlyWhere, seenWords, turnOffWords, viewingsLast, type Place, type PlacesSetting } from './addressWords'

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

  it('is a town at most, with its region and country', () => {
    expect(where(leeds)).toEqual({ where: 'Near Leeds, England', more: 'United Kingdom' })
    expect(where({ town: 'Leeds', country: 'United Kingdom' })).toEqual({ where: 'Near Leeds', more: 'United Kingdom' })
    // With no town it is the region, or the country, and near nothing.
    expect(where({ region: 'England', country: 'United Kingdom' })).toEqual({ where: 'England', more: 'United Kingdom' })
    expect(where({ country: 'United Kingdom' })).toEqual({ where: 'United Kingdom', more: '' })
    // A city that is its own region, or its own country, is said once.
    expect(where({ town: 'Berlin', region: 'Berlin', country: 'Germany' })).toEqual({ where: 'Near Berlin', more: 'Germany' })
    expect(where({ town: 'Singapore', region: 'Singapore', country: 'Singapore' })).toEqual({ where: 'Near Singapore', more: '' })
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
    expect([removeMaxMindWords(true).stays.length, removeMaxMindWords(false).stays.length]).toEqual([1, 0])
    expect([maxMindSaved(true), maxMindSaved(false)].map((w) => w.includes('from now on'))).toEqual([true, false])
  })

  it('knows an Account ID, and tells a key turned down from one that couldn’t be checked', () => {
    expect(['123456', ' 123456 ', '', 'abc', '12a', '-1', '1.5'].map(isAccountId)).toEqual([true, true, false, false, false, false, false])
    const said = (status: number) => maxMindRefusal(Object.assign(new Error('x'), { status }), () => 'The server’s words.')
    expect([said(422), said(503), said(500)]).toEqual(['The server’s words. Copy both again from your MaxMind account.', 'The server’s words. Check the server’s internet connection and save again.', 'The server’s words.'])
    expect(maxMindRefusal(new TypeError('x'), () => 'No answer.')).toBe('No answer.')
  })
})
