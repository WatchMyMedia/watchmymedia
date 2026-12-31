// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { ApiError } from '../../api/client'
import { ConfirmationCancelled } from '../../api/withConfirm'
import { draw, held, json, press } from '../../testing/press'
import { SaveNote } from './Frame'
import { useInstantSave, useInstantSaves } from './hooks'

// The one way a switch or a list choice saves the moment it changes and
// says so in its own row, for a page's one row and for several by key.

const refused = (detail: string) => new ApiError(json(409), { detail })
const row = (name: string) => document.querySelector(`[data-row="${name}"]`)!
const said = (name = 'only') => (row(name).textContent ?? '').replace(/\s+/g, ' ').trim()
const turn = async (name = 'only') => press(row(name).querySelector('button')!)

/** One switch, as a page draws it; `save` is what the server does with it. */
function One({ save, why }: { save: () => Promise<unknown>; why?: (e: unknown) => string }) {
  const it = useInstantSave<string>()
  return (
    <div data-row="only">
      <button type="button" disabled={it.state.status === 'saving'} onClick={() => void it.run(save, 'Lamps are lit at dusk.', { value: 'on', why })}>{it.shown('off')}</button>
      <SaveNote state={it.state} idle="When the lamps are lit." />
      <i onClick={it.reset} />
    </div>
  )
}

/** Two switches that share the hook, each its own row. */
function Two({ saves }: { saves: Record<'lamp' | 'bell', () => Promise<unknown>> }) {
  const all = useInstantSaves<string>()
  return (['lamp', 'bell'] as const).map((k) => (
    <div key={k} data-row={k}>
      <button type="button" disabled={all.rows[k]?.status === 'saving'} onClick={() => void all.run(k, saves[k], `The ${k} is on.`, { value: 'on' })}>{all.shown(k, 'off')}</button>
      <SaveNote state={all.rows[k]} />
    </div>
  ))
}

describe('one row that saves at once', () => {
  it('shows the new value while it saves, then what it did', async () => {
    const reply = held()
    await draw(<One save={() => reply.wait} />)
    expect(said()).toBe('offWhen the lamps are lit.')
    await turn()
    expect(said()).toBe('onSaving…')
    expect(row('only').querySelector('button')!.disabled).toBe(true)
    await reply.go()
    // What is saved is what the page reads back; here nothing was read.
    expect(said()).toBe('offSaved. Lamps are lit at dusk.')
    expect(row('only').querySelector('[role="status"]')?.textContent).toContain('Saved.')
    await press(row('only').querySelector('i')!)
    expect(said()).toBe('offWhen the lamps are lit.')
  })

  it('says why it failed and that it is back as it was', async () => {
    await draw(<One save={() => Promise.reject(refused('the lamps are out'))} />)
    await turn()
    expect(said()).toBe('offThe lamps are out. It’s back as it was.')
    expect(row('only').querySelector('[role="alert"]')).toBeTruthy()
  })

  it('says a refusal in the page’s own words where it has them', async () => {
    await draw(<One save={() => Promise.reject(refused('E_LAMP'))} why={() => 'Someone else is lighting them.'} />)
    await turn()
    expect(said()).toBe('offSomeone else is lighting them. It’s back as it was.')
  })

  it('says nothing when the password dialog is canceled', async () => {
    await draw(<One save={() => Promise.reject(new ConfirmationCancelled())} why={() => 'Never said.'} />)
    await turn()
    expect(said()).toBe('offWhen the lamps are lit.')
  })
})

describe('several rows that save at once', () => {
  it('only the row pressed waits and reports, and each keeps its own words', async () => {
    const lamp = held()
    await draw(<Two saves={{ lamp: () => lamp.wait, bell: () => Promise.reject(new TypeError('Failed to fetch')) }} />)
    await turn('lamp')
    expect(said('lamp')).toBe('onSaving…')
    expect(said('bell')).toBe('off')
    await turn('bell')
    expect(said('bell')).toBe('offThe server didn’t answer, so nothing was changed. Check the connection and try again. It’s back as it was.')
    expect(said('lamp')).toBe('onSaving…')
    await lamp.go()
    expect(said('lamp')).toBe('offSaved. The lamp is on.')
    expect(said('bell')).toContain('It’s back as it was.')
  })
})
