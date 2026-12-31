// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import recorded from '../../../lib/features.replies.json'
import { draw, fakeServer, press, select } from '../../../testing/press'
import { EncoderFlow } from './EncoderFlow'

// Choosing an encoder on a server with two NVIDIA GPUs it can name, 0 and 2.

const gpu = (index: number, name: string) => ({ namespace: 'cuda', index, name })

async function page(hwDevice: number) {
  const s = fakeServer()
  const settings = {
    ...recorded.settings, hwaccel: 'nvenc', hwDevice,
    hardwareAdapters: { supported: true, checking: false, adapters: [gpu(0, 'GeForce RTX 4060'), gpu(2, 'Quadro P2000')], diagnostics: [] },
  }
  s.on('GET', '/api/server', () => ({ status: 200, body: { ...recorded.server, platform: 'linux' } }))
  s.on('GET', '/api/settings', () => ({ status: 200, body: settings }))
  s.on('PUT', '/api/settings', ({ body }) => { Object.assign(settings, body); return { status: 200, body: settings } })
  const d = await draw(<EncoderFlow step="choose" />, { path: '/settings/transcoding/encoder/choose' })
  return { d, puts: () => s.to('PUT', '/api/settings').map((r) => r.body) }
}

describe('Choose an encoder: which GPU', () => {
  it('names the one that is saved', async () => {
    await page(2)
    expect(select('GPU').selectedOptions[0].textContent).toBe('Quadro P2000')
  })

  it('keeps a saved number the server can’t name, and never puts the first GPU in its place', async () => {
    const { d, puts } = await page(42)
    expect(select('GPU').selectedOptions[0].textContent).toBe('Enter a number…')
    expect(d.input('CUDA number').value).toBe('42')
    await press(d.button(/^Test /))
    expect(puts()).toEqual([{ hwaccel: 'nvenc', hwDevice: 42 }])
  })
})
