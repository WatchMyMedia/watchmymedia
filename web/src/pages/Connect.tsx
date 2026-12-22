import { useCallback, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useRouter } from '@tanstack/react-router'
import { serverQuery } from '../api/queries'
import { useAuth } from '../authContext'
import { BrandMark } from '../components/BrandMark'
import { OpensElsewhere } from '../components/Icon'
import { QrCode } from '../components/QrCode'
import { appConnectLink, connectLink, connectName } from '../lib/connectLink'
import { APP_STORE_URL, GOOGLE_PLAY_URL, deviceApp } from '../lib/getApp'
import { isThisComputerOnly, pageOrigin, typedForm } from '../lib/serverAddress'

/** The name in the link, read from the address as it was opened, not as the router parses it; another link opened in the tab is read too. */
function useConnectName() {
  const router = useRouter()
  const subscribe = useCallback((changed: () => void) => router.history.subscribe(changed), [router])
  const hash = () => router.history.location.hash
  return connectName(useSyncExternalStore(subscribe, hash, hash))
}

/**
 * /connect#name=Riley, the link an admin sends someone they added. On a
 * phone or tablet it opens the app on this server with the name filled in,
 * with the stores for those who don't have it yet; on a computer it leads
 * with this browser and has a QR code for a phone. Signed in or not it is
 * the same page. The address it hands on is always the page's own: a link
 * says who it is for, never where to go.
 */
export function ConnectPage() {
  const auth = useAuth()
  const server = useQuery(serverQuery)
  const name = useConnectName()
  // A Fire tablet has neither store and no app to open, so it is offered this browser, as a computer is.
  const [phone] = useState(() => deviceApp(navigator.userAgent, navigator.maxTouchPoints ?? 0) !== null)
  if (server.isPending) return <div className="grid min-h-screen place-items-center text-neutral-500">…</div>
  const origin = pageOrigin()
  const address = <b className="font-semibold text-neutral-100 [overflow-wrap:anywhere]">{typedForm(origin)}</b>
  // Signed out, Home is the sign-in card, which fills the name in; signed in, it is Home.
  const browser = (label: string, className: string) => (
    <Link to="/" state={auth.status === 'login' && name ? { signInAs: name } : undefined} className={className}>{label}</Link>
  )
  const head = (does: string) => (
    <>
      <BrandMark size={56} className="shrink-0" />
      <div className="flex flex-col gap-2.5">
        <h1 className="text-[30px] leading-[1.15] font-bold tracking-[-.02em] [overflow-wrap:anywhere]">
          {name ? <><bdi>{name}</bdi>, watch </> : 'Watch '}<bdi>{server.data?.name || typedForm(origin)}</bdi>
        </h1>
        <p className="text-[17px] leading-snug text-neutral-400">You’ve been given an account on this server. {does}</p>
      </div>
    </>
  )

  if (phone) {
    return (
      <main className="mx-auto flex min-h-dvh w-full max-w-md flex-col gap-6 px-6 pt-14 pb-9">
        {head('Open it in the WatchMyMedia app, then sign in with the password you were given.')}
        <a href={appConnectLink(origin, name)} className="btn btn-primary btn-lg w-full text-[17px] font-semibold">Open in WatchMyMedia</a>
        <section aria-labelledby="get-the-app" className="flex flex-col gap-2.5">
          <h2 id="get-the-app" className="text-[15px] font-semibold text-neutral-400">Don’t have the app yet?</h2>
          <div className="flex gap-2.5">
            <Store href={APP_STORE_URL} where="Get it on the">App Store</Store>
            <Store href={GOOGLE_PLAY_URL} where="Get it on">Google Play</Store>
          </div>
          <p className="text-[15px] text-neutral-400">Then come back and open this link again.</p>
        </section>
        {browser('Watch in this browser instead', 'flex min-h-12 w-full items-center justify-center rounded-[10px] text-[17px] font-medium text-accent hover:underline')}
        <p className="mt-auto border-t border-line-2 pt-3.5 text-[15px] leading-normal text-neutral-400">On a TV, or if the app asks for an address, enter {address}</p>
      </main>
    )
  }

  // At localhost there is nothing for another device to open.
  const alone = isThisComputerOnly(origin)
  return (
    <main className="mx-auto grid min-h-dvh w-full max-w-4xl content-center items-center gap-x-24 gap-y-12 px-6 py-14 md:grid-cols-[minmax(0,1fr)_auto]">
      <div className="flex max-w-[470px] flex-col items-start gap-6">
        {head('Sign in with the password you were given.')}
        {browser('Watch in this browser', 'btn btn-primary btn-lg w-full max-w-[300px] text-[17px] font-semibold')}
        {!alone && <p className="text-[15px] leading-normal text-neutral-400">On a TV, open the WatchMyMedia app and enter {address}</p>}
      </div>
      {!alone && (
        <aside aria-labelledby="on-a-phone" className="flex w-full max-w-[300px] flex-col items-center gap-4 rounded-2xl border border-line-2 bg-surface-2 p-6 text-center">
          <QrCode text={connectLink(origin, name)} label="QR code of this page’s link" size={168} />
          <div>
            <h2 id="on-a-phone" className="font-semibold">On a phone or tablet</h2>
            <p className="mt-1 text-[15px] leading-normal text-neutral-400">Scan this with its camera to open the app on this server.</p>
          </div>
        </aside>
      )}
    </main>
  )
}

/** A store in words: the stores' own badges are artwork that can't be cut to fit a phone's half width. */
function Store({ href, where, children }: { href: string; where: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener" className="flex min-h-[52px] flex-1 flex-col justify-center gap-0.5 rounded-xl border border-line-3 bg-surface-2 px-3.5 py-2 hover:bg-raise">
      <span className="text-xs text-neutral-400">{where} </span>
      <span className="font-semibold">{children}<OpensElsewhere /></span>
    </a>
  )
}
