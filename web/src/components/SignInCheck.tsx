import { useEffect, useRef, useState } from 'react'
import { CHECKS, widgetHeight, type CheckProvider } from '../lib/checkProviders'
import { lazyLoad } from '../lib/lazyLoad'
import type { Widget } from '../lib/signInCheck'

// The code that loads the companies' scripts, only on a page that draws a
// check; a load that failed is tried again by the next widget.
const loadChecks = lazyLoad(() => import('../lib/signInCheck'))

/**
 * Sign-in protection's check that the person is not a bot: Cloudflare
 * Turnstile or Google reCAPTCHA's "I'm not a robot" checkbox, whichever the
 * server has on. onToken gets a token once the check passes, and null when
 * it expires or fails; onError also gets the widget's error. Tokens are
 * single use: change resetKey for a fresh check.
 */
export function SignInCheck({
  provider,
  siteKey,
  onToken,
  onError,
  resetKey = 0,
  action,
}: {
  provider: CheckProvider
  siteKey: string
  onToken: (token: string | null) => void
  onError?: (code: string) => void
  resetKey?: number
  action?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const latest = useRef({ onToken, onError })
  const widget = useRef<Widget | null>(null)
  const [blocked, setBlocked] = useState(false)

  useEffect(() => {
    latest.current = { onToken, onError }
  })

  useEffect(() => {
    const el = box.current
    if (!el) return
    // Keep the widget's height from the start, so the form doesn't jump.
    el.style.minHeight = `${widgetHeight(provider, el.clientWidth)}px`
    let cancelled = false
    loadChecks()
      .then(({ renderCheck }) => renderCheck(provider, el, {
        siteKey,
        action,
        onToken: (token) => latest.current.onToken(token),
        onError: (code) => latest.current.onError?.(code),
      }))
      .then((w) => {
        if (cancelled) return w.remove()
        widget.current = w
        setBlocked(false)
      })
      .catch(() => {
        if (cancelled) return
        el.style.minHeight = ''
        setBlocked(true)
      })
    return () => {
      cancelled = true
      widget.current?.remove()
      widget.current = null
    }
  }, [provider, siteKey, action])

  // A new resetKey asks for a fresh check in the widget already drawn.
  const shownKey = useRef(resetKey)
  useEffect(() => {
    if (shownKey.current === resetKey) return
    shownKey.current = resetKey
    widget.current?.reset()
  }, [resetKey])

  const company = CHECKS[provider].company
  return (
    <div>
      <div ref={box} />
      {blocked && (
        <p className="text-sm text-warn">
          {company}&rsquo;s check that you&rsquo;re not a bot didn&rsquo;t load. Reload the page; if it still doesn&rsquo;t appear, {company} may be unreachable or blocked by an extension.
        </p>
      )}
    </div>
  )
}
