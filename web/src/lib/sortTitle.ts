// Sort title…: what an admin's dialog says about where a movie or show is
// listed. The server decides the order; these mirror its rule
// (server/internal/sorting) so the dialog can say where a title goes as
// the admin types.

const ARTICLES = ['the ', 'a ', 'an ']

/** The longest sort title the server keeps, in characters. */
export const MAX_SORT_TITLE = 200

/** What a title sorts as without a sort title of its own: without a leading The, A or An while the server leaves them out (skip), as written otherwise. */
export function ruleSortTitle(title: string, skip: boolean): string {
  if (!skip) return title
  for (const a of ARTICLES) {
    if (title.length >= a.length && title.slice(0, a.length).toLowerCase() === a) return title.slice(a.length)
  }
  return title
}

/** The A–Z bar's letter for a sort title: its first letter, or # for a digit, a symbol or a letter outside A to Z. */
export function sortLetter(sortTitle: string): string {
  const c = sortTitle.charAt(0).toLowerCase()
  return c >= 'a' && c <= 'z' ? c.toUpperCase() : '#'
}

/** Why a sort title can't be saved, in the server's words, or null. Spaces around it are trimmed, as the server does. */
export function sortTitleProblem(value: string): string | null {
  const v = value.trim()
  if ([...v].length > MAX_SORT_TITLE) return 'A sort title can be 200 characters at most.'
  if (/\p{Cc}/u.test(v)) return 'A sort title can’t hold line breaks or other control characters.'
  return null
}

/**
 * Where the title is listed while the field holds value: the letter, and
 * when the field is empty why it goes there ("by the title, without The").
 */
export function listedUnder(title: string, value: string, skip: boolean): { letter: string; why: string } {
  const typed = value.trim()
  if (typed) return { letter: sortLetter(typed), why: '' }
  const rule = ruleSortTitle(title, skip)
  const article = title.slice(0, title.length - rule.length).trim()
  return { letter: sortLetter(rule), why: article ? `by the title, without ${article}` : 'by the title' }
}

/** The dialog's help under the field. */
export function sortTitleHelp(skip: boolean): string {
  return skip
    ? 'Leave it empty to sort by the title. Libraries leave out The, A and An when sorting (Settings › Libraries); a sort title is used as you type it. Everyone on this server sees titles in this order.'
    : 'Leave it empty to sort by the title as it is written. Everyone on this server sees titles in this order.'
}

/** What the toast says once saved. */
export function sortTitleSaved(title: string, value: string): string {
  const typed = value.trim()
  return typed ? `${title} is listed as “${typed}”, under ${sortLetter(typed)}.` : `${title} sorts by its title again.`
}
