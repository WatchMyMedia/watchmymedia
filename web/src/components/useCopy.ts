import { useState } from 'react'
import { copyText } from '../lib/copyText'

/**
 * What a page's copy buttons say: `copied` is the text on the clipboard, so a
 * button whose text has changed since is there to press again, and `refused`
 * that the browser didn't let the last one through. `beside` is something next
 * to the button, inside whatever dialog holds it.
 */
export function useCopy() {
  const [copied, setCopied] = useState<string>()
  const [refused, setRefused] = useState(false)
  const copy = async (text: string, beside: HTMLElement) => {
    const done = await copyText(text, beside)
    setCopied(done ? text : undefined)
    setRefused(!done)
    return done
  }
  return { copied, refused, copy }
}
