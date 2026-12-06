import type { components } from '../../src/api/schema'
import { from41 } from '../session/features'
import type { FakeServer } from './server'

// Row formats on the fake server (`?fakes=formats`, API level 41): a row of
// titles is drawn as posters or wide cards, as chosen in Settings › Home
// rows, and Home's built-in titles lead with what the row holds. Settings'
// routes keep the choices and Home's and the library's rows are drawn in
// them, so a format chosen in Settings shows on Home.

type ScreenRow = components['schemas']['ScreenRow']

const chosen = new WeakMap<FakeServer, Map<string, string>>()

/** The formats people chose on this server, by `<screen>/<row id>`. A row with none follows its default. */
export function chosenFormats(server: FakeServer): Map<string, string> {
  let map = chosen.get(server)
  if (!map) chosen.set(server, (map = new Map()))
  return map
}

/** Whether a row draws titles, the rows that can be posters or wide cards. */
export const titleRow = (style: string) => style === 'poster' || style === 'wide'

/** A row of titles' built-in format: wide for Recently released, posters for the rest. */
export const defaultFormat = (id: string) => (id === 'recentlyReleased' ? 'wide' : 'poster')

/** Whether the server at `level` keeps formats and words Home's titles type first. */
export const typeFirst = (level: number) => from41(level)

/** A built-in Home row's title as the server sends it: "Movies · Recently added" from level 41, "Recently added · Movies" before. */
export function homeTitle(level: number, holds: string, is: string, before = `${is} · ${holds}`): string {
  return typeFirst(level) ? `${holds} · ${is}` : before
}

/** A screen's rows drawn in the formats chosen for them, from level 41. */
export function inChosenFormats(server: FakeServer, level: number, screen: string, rows: ScreenRow[]): ScreenRow[] {
  if (!typeFirst(level)) return rows
  const formats = chosenFormats(server)
  return rows.map((r) => (titleRow(r.style) ? { ...r, style: formats.get(`${screen}/${r.id}`) ?? r.style } : r))
}
