// The link an admin sends someone so the app opens on this server with their
// name filled in, the message around it, and what its page reads back. The
// name travels in the fragment, which browsers never send to a server, and
// the password is in neither.

/** The page the link opens. */
export const CONNECT_PATH = '/connect'

/** The longest name an account can have, in characters. */
const LONGEST_NAME = 64

/**
 * A name as the link carries it: everything but letters, digits and - in
 * %XX, so a messenger can't cut the link at a dot or a bracket or read a *
 * or _ as formatting.
 */
function encodeName(name: string) {
  return encodeURIComponent(name).replace(/[!'()*._~]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`)
}

/** The link for `name` to the server at `origin`; without a name, the page alone. */
export function connectLink(origin: string, name: string): string {
  return `${origin}${CONNECT_PATH}${name ? `#name=${encodeName(name)}` : ''}`
}

/** The message around the link, in its three lines. */
export function connectMessage(link: string, name: string) {
  return {
    before: 'Watch with me on WatchMyMedia. Open this on your phone or tablet:',
    link,
    after: `Your username is ${name}. I’ll give you your password myself.`,
  }
}

/** What Open in WatchMyMedia opens: the app, with this server's address and the name for its fields. */
export function appConnectLink(origin: string, name: string): string {
  return `watchmymedia://connect?address=${encodeURIComponent(origin)}${name ? `&name=${encodeURIComponent(name)}` : ''}`
}

/** Characters that aren't part of a name but change how the words around it read: controls, and marks that turn text right to left. */
const UNSEEN = /[\p{Cc}\u061c\u200e\u200f\u2028-\u202e\u2066-\u2069\ufeff]/gu

/**
 * The name in the page's fragment, "#name=Riley", or '' when there is none.
 * Anyone can write a link, so it is only words to show and to fill in: at
 * most as long as a name can be, with nothing unseen in it. Everything after
 * "name=" is the name: the link writes & as %26, which the router turns back
 * into & in the address bar. A % that escapes nothing is kept as typed.
 */
export function connectName(hash: string): string {
  const raw = /^#?name=(.*)$/s.exec(hash)?.[1]
  if (!raw) return ''
  // URLSearchParams never throws on a broken escape; + stays +, and & and = are the name's own.
  const name = new URLSearchParams(`name=${raw.replace(/[+&]/g, encodeURIComponent)}`).get('name') ?? ''
  return [...name.replace(UNSEEN, '').trim()].slice(0, LONGEST_NAME).join('').trim()
}
