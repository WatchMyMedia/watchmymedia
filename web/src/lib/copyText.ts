/**
 * Puts text on the clipboard, and says whether it got there. Browsers keep
 * `navigator.clipboard` to https and this computer, and many people open the
 * server at a plain http address on their network, so there it is copied the
 * way a person would: selected in a field and copied. The field is put
 * beside `beside`, inside whatever dialog holds it, and focus goes back.
 */
export async function copyText(text: string, beside: HTMLElement): Promise<boolean> {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Refused (a permission, a page without focus): try the other way.
    }
  }
  const field = document.createElement('textarea')
  field.value = text
  field.readOnly = true
  field.tabIndex = -1
  field.setAttribute('aria-hidden', 'true')
  // In view, so nothing scrolls to it, and 16px, so a phone doesn't zoom in.
  field.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;padding:0;border:0;opacity:0;font-size:16px'
  const focused = document.activeElement
  beside.after(field)
  try {
    field.focus({ preventScroll: true })
    field.setSelectionRange(0, text.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    field.remove()
    if (focused instanceof HTMLElement) focused.focus({ preventScroll: true })
  }
}
