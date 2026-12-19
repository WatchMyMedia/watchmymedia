// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { handBack } from './appLink'

afterEach(() => {
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

describe('handing back to the app', () => {
  it('goes to the app’s address in the page itself, which the Mac’s sheet catches', () => {
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    handBack('watchmymedia-worker://closed', false)
    expect(assign).toHaveBeenCalledWith('watchmymedia-worker://closed')
    expect(document.querySelector('iframe')).toBeNull()
  })

  it('in Firefox, through a frame of its own, so the tab keeps the page’s words rather than an error page', () => {
    const assign = vi.spyOn(window.location, 'assign').mockImplementation(() => {})
    handBack('watchmymedia-worker://closed', true)
    expect(assign).not.toHaveBeenCalled()
    const frame = document.querySelector('iframe')
    expect(frame?.getAttribute('src')).toBe('watchmymedia-worker://closed')
    expect(frame?.hidden).toBe(true)
  })
})
