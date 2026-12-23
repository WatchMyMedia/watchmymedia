const made = new Map<string, Intl.DateTimeFormat>()

/**
 * A formatter of dates, made once for each locale and way of saying them: one
 * costs far more to make than to use, and a list says a time on every row. The
 * hours from UTC are part of what it is kept by, so a tab that travels to
 * another zone, or lives through a change of clocks, says the time there.
 */
export function dateFormat(options: Intl.DateTimeFormatOptions, locale?: string): Intl.DateTimeFormat {
  const key = `${locale ?? ''} ${new Date().getTimezoneOffset()} ${JSON.stringify(options)}`
  let format = made.get(key)
  if (!format) made.set(key, (format = new Intl.DateTimeFormat(locale, options)))
  return format
}
