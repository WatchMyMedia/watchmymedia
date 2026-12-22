// The server's address as people type or paste it, and what one reaches.
// Reading follows the server's own rules (server/internal/settings/address.go),
// which are the apps' rules too: what an admin sees as they type is what the
// server keeps, and what a person types from it into an app is read the same
// way. Both sides run server/internal/settings/testdata/addresses.json.

/** The server's own port, which an address on the home network means when it is typed without one. */
const DEFAULT_PORT = 27587

/** A typed address in parts: http or https if typed, the host and port, and whatever follows them. */
const TYPED = /^(?:(https?):\/\/)?([^/\\?#]+)(.*)$/i
/** A last label browsers read as a number: an IPv4 address's end, never a name's. */
const NUMBER = /^(?:\d+|0x[0-9a-f]*)$/
const IPV4 = /^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?:\.|$)){4}$/

/**
 * The origin a typed address means: '' for nothing typed, undefined when it
 * names no server. A path, a query, a fragment and the dot that can end a
 * name are dropped. A typed scheme or port is kept; without either, a name
 * with dots means https, and an IP address, a .local name or a name without
 * dots means http at the server's own port.
 */
export function readAddress(typed: string): string | undefined {
  const text = typed.trim()
  if (!text) return ''
  if (text.length > 2048 || /[\s\p{Cc}]/u.test(text)) return undefined
  const parts = TYPED.exec(text)
  if (!parts) return undefined
  const [, scheme = '', authority] = parts
  // "https:/tv.example.net" and "https://https://…" leave a scheme, and so a colon with no port, where the host goes.
  if (authority.includes('@') || authority.endsWith(':')) return undefined
  const split = /^(.*):([^:\]]*)$/.exec(authority)
  const port = split ? Number(split[2]) : 0
  if (split && (!/^\d{1,5}$/.test(split[2]) || port < 1 || port > 65535)) return undefined
  const host = readHost(split ? split[1] : authority)
  if (!host) return undefined
  const protocol = scheme.toLowerCase() || (!port && isDomain(host) ? 'https' : 'http')
  const at = port || (scheme || protocol === 'https' ? 0 : DEFAULT_PORT)
  return `${protocol}://${host}${!at || at === (protocol === 'https' ? 443 : 80) ? '' : `:${at}`}`
}

/** A typed host as an origin writes it, or undefined. */
function readHost(typed: string): string | undefined {
  // URL would unescape one, and take a second port off the other.
  if (typed.includes('%') || (typed.includes(':') && !typed.startsWith('['))) return undefined
  let host: string
  try { host = new URL(`http://${typed}`).hostname } catch { return undefined }
  if (typed.startsWith('[')) return host.startsWith('[::ffff:') ? undefined : host
  // URL reads "192.168.1" and "0x7f.1" as addresses. A slip in one shouldn't become another.
  const plain = typed.replace(/\.$/, '')
  if (NUMBER.test(plain.toLowerCase().split('.').at(-1)!)) return IPV4.test(plain) ? plain : undefined
  host = host.replace(/\.$/, '')
  return host.length <= 253 && host.split('.').every((label) => /^[a-z0-9_-]{1,63}$/.test(label)) ? host : undefined
}

/** A name with dots that isn't an address or a .local name: one the internet's DNS could answer. */
function isDomain(host: string) {
  return host.includes('.') && !host.endsWith('.local') && !host.startsWith('[') && !IPV4.test(host)
}

/** The origin this page was opened at. */
export function pageOrigin(): string {
  return readAddress(window.location.origin) || window.location.origin
}

/**
 * An address as short as it can be typed and still mean the same: without
 * https:// for a name, whole where leaving it out would mean another
 * address ("https://tv.example.net:8443").
 */
export function typedForm(origin: string): string {
  const bare = origin.replace(/^https?:\/\//, '')
  return readAddress(bare) === origin ? bare : origin
}

const hostOf = (origin: string) => /^https?:\/\/(\[[^\]]*\]|[^:/]*)/.exec(origin)?.[1] ?? ''

/** Whether an origin reaches only the computer it is opened on. */
export function isThisComputerOnly(origin: string): boolean {
  const host = hostOf(origin)
  return host === 'localhost' || host.endsWith('.localhost') || host === '[::1]' || (IPV4.test(host) && host.startsWith('127.'))
}

/** Names that mean something on one network only: mDNS, and those set aside for private networks. */
const PRIVATE_NAME = /\.(?:local|lan|internal|home\.arpa)$/

/**
 * Whether an origin reaches only people at home: this computer, a private or
 * link-local address, a .local name, or a name without dots, which the
 * router answers. A tailnet's addresses (100.64.0.0/10 and
 * fd7a:115c:a1e0::/48) are not: Tailscale carries them anywhere.
 */
export function isHomeOnly(origin: string): boolean {
  const host = hostOf(origin)
  if (isThisComputerOnly(origin)) return true
  if (host.startsWith('[')) {
    const first = parseInt(host.slice(1), 16)
    return ((first & 0xfe00) === 0xfc00 && !host.startsWith('[fd7a:115c:a1e0:')) || (first & 0xffc0) === 0xfe80
  }
  if (IPV4.test(host)) {
    const [a, b] = host.split('.').map(Number)
    return a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254)
  }
  return !host.includes('.') || PRIVATE_NAME.test(host)
}

/** Plain http beyond the home: a password typed there crosses the internet unencrypted. A tailnet encrypts its own. */
export function isNotEncrypted(origin: string): boolean {
  if (!origin.startsWith('http://') || isHomeOnly(origin)) return false
  const host = hostOf(origin)
  const [a, b] = IPV4.test(host) ? host.split('.').map(Number) : []
  return !(a === 100 && b >= 64 && b <= 127) && !host.startsWith('[fd7a:115c:a1e0:') && !host.endsWith('.ts.net')
}

/** What to say under a typed address for people away from home. */
export type AddressNote = { tone: 'ok' | 'warn'; text: string }

/** Whether it is where the admin is now, or can't do what it is for; undefined when there is nothing to say. */
export function addressNote(origin: string | undefined, here: string): AddressNote | undefined {
  if (!origin) return undefined
  if (isThisComputerOnly(origin)) return { tone: 'warn', text: 'Only this computer can open that address.' }
  if (isHomeOnly(origin)) return { tone: 'warn', text: 'That address only reaches people at home.' }
  if (origin === here) return { tone: 'ok', text: 'You’re at this address now.' }
  if (isNotEncrypted(origin)) return { tone: 'warn', text: `People will open ${origin}, which isn’t encrypted. If it has a certificate, type https:// in front.` }
  return undefined
}

export const ADDRESS_MISTAKE = 'That doesn’t look like a server address. Try one like tv.example.net or https://tv.example.net:8443.'
