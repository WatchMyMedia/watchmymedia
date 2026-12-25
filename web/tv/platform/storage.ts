/** The part of the browser's storage that keeps servers, sign-ins and this TV's identity: what a make may keep somewhere else. */
export type KeptStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

/** The page's own local storage, or none where the browser refuses it. */
export function pageStorage(): Storage | undefined {
  try { return window.localStorage } catch { return undefined }
}
