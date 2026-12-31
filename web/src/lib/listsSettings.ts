import type { RowLayoutEntry } from './rowLayout'

// Settings › Server › Lists: default rows are a draft, and a save refused for
// a row that no longer exists takes that row out of the draft.

/** The row a 422 names: `this screen has no row "list:12"`. */
export function missingRowId(message: string): string | undefined {
  return /has no row "([^"]+)"/.exec(message)?.[1]
}

/** `why` for the save bar; `title` and `body` for the message under the rows. */
export type MissingRow = { why: string; title: string; body: string }

/** A save refused because a list among the rows was deleted meanwhile. Null for any other refusal, which the save bar words by itself. */
export function missingRow(error: unknown, rows: readonly Pick<RowLayoutEntry, 'id' | 'title'>[]): MissingRow | null {
  const status = error && typeof error === 'object' && 'status' in error ? (error as { status: number }).status : 0
  const id = status === 422 && error instanceof Error ? missingRowId(error.message) : undefined
  if (!id) return null
  const gone = `“${rows.find((r) => r.id === id)?.title ?? 'a row'}” no longer exists`
  return { why: `${gone}.`, title: `Couldn’t save: ${gone}`, body: 'That list was deleted while you were here. It’s been taken out of the draft.' }
}

/**
 * The MDBList key's state for its pill: none stored, stored, or refused,
 * which only the server knows: MDBList turned the key down the last time
 * a list was fetched with it.
 */
export function mdblistKeyState(s: { listsMdblistConfigured?: boolean; listsMdblistKeyRefused?: boolean }): 'none' | 'saved' | 'refused' {
  if (!s.listsMdblistConfigured) return 'none'
  return s.listsMdblistKeyRefused ? 'refused' : 'saved'
}

/** The MDBList key's refusal: MDBList said no (422), or couldn't be reached (503). */
export function mdblistSaveError(error: unknown, words: (e: unknown) => string): { title: string; body: string } {
  const status = error && typeof error === 'object' && 'status' in error ? (error as { status: number }).status : 0
  if (status === 422) return { title: 'MDBList didn’t accept this key', body: 'Copy the API key from your MDBList preferences again.' }
  if (status === 503) return { title: 'Couldn’t reach MDBList, so the key wasn’t saved', body: 'Check the server’s internet connection and save again.' }
  return { title: 'The key wasn’t saved', body: words(error) }
}
