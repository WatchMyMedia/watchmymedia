import { beforeEach, describe, expect, it, vi } from 'vitest'

// Approving a code asks the server to sign this browser out afterwards only
// when told to: a request without the ask is the one every server has always
// taken. Removing a restore key names the device, never the key. The API is
// a stand-in that records what was sent.

const sent: { path: string; options: Record<string, unknown> }[] = []
vi.mock('./client', () => ({
  api: {
    POST: (path: string, options: Record<string, unknown>) => {
      sent.push({ path, options })
      return Promise.resolve({ data: { code: 'KX7P4M', approved: true }, response: new Response(null, { status: 200 }) })
    },
    DELETE: (path: string, options: Record<string, unknown>) => {
      sent.push({ path, options })
      return Promise.resolve({ data: undefined, response: new Response(null, { status: 204 }) })
    },
  },
  unwrap: (res: { data?: unknown }) => res.data,
}))

const { approvePairing, removeRestoreKey } = await import('./account')

beforeEach(() => {
  sent.length = 0
})

describe('approvePairing', () => {
  it('sends no body unless it is asked to end this browser’s session', async () => {
    await approvePairing('KX7P4M')
    expect(sent).toEqual([{ path: '/api/auth/pair/{code}/approve', options: { params: { path: { code: 'KX7P4M' } } } }])
  })

  it('asks the server to end the session once the device is signed in', async () => {
    await approvePairing('KX7P4M', true)
    expect(sent[0].options).toEqual({ params: { path: { code: 'KX7P4M' } }, body: { endSession: true } })
  })
})

describe('removeRestoreKey', () => {
  it('deletes the key of the device it names, and nothing else', async () => {
    await removeRestoreKey('s-pixel')
    expect(sent).toEqual([{ path: '/api/auth/sessions/{id}/restore-key', options: { params: { path: { id: 's-pixel' } } } }])
  })
})
