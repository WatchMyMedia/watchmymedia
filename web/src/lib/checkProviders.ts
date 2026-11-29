// Sign-in protection's two checks, by the names the server and Settings
// use, and how much room each one's widget takes. Small, so the sign-in page
// and Settings can name them without the code that loads the companies'
// scripts, which signInCheck.ts holds and the sign-in page loads only to
// draw one.

export type CheckProvider = 'turnstile' | 'recaptcha'

export const CHECK_PROVIDERS: readonly CheckProvider[] = ['turnstile', 'recaptcha']

/** How each check is named. */
export const CHECKS: Record<CheckProvider, { title: string; product: string; company: string }> = {
  turnstile: { title: 'Cloudflare Turnstile', product: 'Turnstile', company: 'Cloudflare' },
  recaptcha: { title: 'Google reCAPTCHA', product: 'reCAPTCHA', company: 'Google' },
}

/** The server's name for a check, or null for none or one this page doesn't know. */
export function checkProvider(name: string | null | undefined): CheckProvider | null {
  return CHECK_PROVIDERS.find((p) => p === name) ?? null
}

/** The other check, for Switch to. */
export function otherCheck(check: CheckProvider): CheckProvider {
  return check === 'turnstile' ? 'recaptcha' : 'turnstile'
}

/** Google's checkbox is 304 px wide; narrower than that, its compact one (164 × 144) fits. */
export function recaptchaSize(width: number): 'normal' | 'compact' {
  return width > 0 && width < 304 ? 'compact' : 'normal'
}

/** The height the widget's box keeps from the start, so the form doesn't jump when it draws. */
export function widgetHeight(check: CheckProvider, width: number): number {
  if (check === 'turnstile') return 65
  return recaptchaSize(width) === 'compact' ? 144 : 78
}
