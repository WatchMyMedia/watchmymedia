// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { copyText } from './copyText'

function clipboard(writeText?: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: writeText && { writeText } })
}

let button: HTMLButtonElement
let selected: string[]
/** What a browser's own copy takes: the field's selection. */
function copies(works: boolean | Error) {
  document.execCommand = vi.fn(() => {
    if (works instanceof Error) throw works
    const field = document.activeElement
    if (field instanceof HTMLTextAreaElement) selected.push(field.value.slice(field.selectionStart, field.selectionEnd))
    return works
  })
}

beforeEach(() => {
  selected = []
  document.body.innerHTML = '<div role="dialog"><button>Copy</button></div>'
  button = document.querySelector('button')!
  button.focus()
  copies(true)
})
afterEach(() => { Reflect.deleteProperty(navigator, 'clipboard'); Reflect.deleteProperty(document, 'execCommand') })

describe('copying text', () => {
  it('uses the browser’s clipboard where there is one', async () => {
    const write = vi.fn(async () => {})
    clipboard(write)
    expect(await copyText('one\ntwo', button)).toBe(true)
    expect(write).toHaveBeenCalledWith('one\ntwo')
    expect(document.execCommand).not.toHaveBeenCalled()
  })

  it('selects and copies on a plain http address, then puts focus back and leaves nothing behind', async () => {
    clipboard()
    const before = document.body.innerHTML
    expect(await copyText('one\ntwo', button)).toBe(true)
    expect(selected).toEqual(['one\ntwo'])
    expect(document.activeElement).toBe(button)
    expect(document.body.innerHTML).toBe(before)
  })

  it('tries the other way when the clipboard refuses', async () => {
    clipboard(async () => { throw new Error('denied') })
    expect(await copyText('one', button)).toBe(true)
    expect(selected).toEqual(['one'])
  })

  it('says when neither worked', async () => {
    clipboard()
    copies(false)
    expect(await copyText('one', button)).toBe(false)
    copies(new Error('not here'))
    expect(await copyText('one', button)).toBe(false)
    expect(document.querySelector('textarea')).toBeNull()
  })
})
