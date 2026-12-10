/**
 * A random version 4 UUID, made from `getRandomValues`. Browsers give
 * `crypto.randomUUID` only to secure contexts (HTTPS, or http on localhost),
 * and people open the server on a plain `http://` LAN address too, where it
 * is missing and every play failed with "crypto.randomUUID is not a
 * function". `getRandomValues` works in every context, and on the oldest
 * TVs' Chromium 85.
 */
export function randomId(random: Pick<Crypto, 'getRandomValues'> = crypto): string {
  const bytes = random.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
