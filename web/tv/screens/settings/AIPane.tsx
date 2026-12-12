import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { myAIQuery, updateMyAI, type MyAI } from '../../../src/api/ai'
import { useSession } from '../../app/hooks'
import { Icon } from '../../ui/Icon'
import { ME_KEY } from '../../session/viewer'
import { aiKeyNote, aiKeyRow, aiPaneTop, aiSwitchRows } from '../ai/aiWords'
import { useAIRefused, useAIStatus } from '../ai/useAI'
import type { RowSave } from './saves'
import type { PaneProps } from './SettingsScreen'
import { paneRowId } from './settingsGroups'
import '../ai/ai.css'
import { InfoRow, PaneNote, SettingRow } from './SettingRow'

const id = (row: string) => paneRowId('ai', row)

function without(saves: Record<string, RowSave>, key: string): Record<string, RowSave> {
  return Object.fromEntries(Object.entries(saves).filter(([k]) => k !== key))
}

/**
 * Settings › AI (API level 44, only while the server's AI is on): what is
 * on for the person and whose key it uses, a switch for each feature in
 * the TV's order, saved at once, the key in use, and where to add one: on
 * the web or a phone, never on a TV.
 */
export function AIPane({ first }: PaneProps) {
  const session = useSession()
  const qc = useQueryClient()
  const status = useAIStatus()
  const refused = useAIRefused()
  const my = useQuery({ ...myAIQuery, enabled: !!status })
  const [saves, setSaves] = useState<Record<string, RowSave>>({})
  if (!status) return null
  const now = new Date()
  const top = aiPaneTop(my.data, status, session.isAdmin, now)
  const rows = aiSwitchRows(my.data?.switches ?? [])
  const key = aiKeyRow(my.data, status)
  const note = aiKeyNote(my.data)

  const flip = (feature: string, on: boolean) => {
    setSaves((s) => ({ ...s, [feature]: { state: 'saving' } }))
    updateMyAI({ [feature]: on }).then((reply: MyAI) => {
      qc.setQueryData(myAIQuery.queryKey, reply)
      void qc.invalidateQueries({ queryKey: ME_KEY })
      setSaves((s) => without(s, feature))
    }, (e: unknown) => {
      if (refused(e)) { setSaves((s) => without(s, feature)); return }
      setSaves((s) => ({ ...s, [feature]: { state: 'failed', still: on ? 'off' : 'on', retry: {} } }))
    })
  }

  return <>
    {top.lede && <PaneNote>{top.lede}</PaneNote>}
    {top.notice && <div className={`tv-notice ai-notice${top.notice.tone === 'warn' ? ' tv-notice--warn' : ''}`} role={top.notice.tone === 'warn' ? 'alert' : undefined}>
      {top.notice.tone === 'warn' && <Icon name="warning"/>}
      <span className="ai-notice__text"><strong>{top.notice.title}</strong><span>{top.notice.body}</span></span>
    </div>}
    {my.isPending && rows.length === 0 && top.lede && <PaneNote>Loading…</PaneNote>}
    {my.isError && <SettingRow id={id('failed')} label="Couldn’t load your AI settings" detail="Check that the server is on, then try again." value="Try again" autoFocus={first} onPress={() => void my.refetch()}/>}
    {rows.map((r, i) => {
      const save = saves[r.feature]
      return <SettingRow key={r.feature} id={id(`switch/${r.feature}`)} label={r.label} detail={r.detail} stacked toggle={r.on} save={save} autoFocus={first && i === 0}
        onPress={() => { if (save?.state !== 'saving') flip(r.feature, save?.state === 'failed' ? save.still === 'off' : !r.on) }}/>
    })}
    {key && <InfoRow label={key.label} detail={key.detail} value={<span className={key.warn ? 'tv-warn-text' : undefined}>{key.value}</span>}/>}
    {note && <div className="ai-keynote">
      <strong>{note.title}</strong>
      <span>{note.body}</span>
    </div>}
  </>
}
