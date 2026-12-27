import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { activityDevicesQuery, type DeviceEntry } from '../../api/activity'
import { DevicesTable } from '../../components/activity/DevicesTable'
import { Choice, Failed, Nothing } from '../../components/activity/Parts'
import { TownsCredit } from '../../components/activity/PlacesCredit'
import { useWatchingOn } from '../../components/activity/useWatchingNow'
import { devicesInOrder, devicesLead, devicesOn, everyDevice, splitDevices, type DeviceOrder } from '../../lib/deviceWords'
import { AdminsOnly } from './AdminsOnly'

const ORDERS = [
  ['last', 'Used last'],
  ['most', 'Watched most'],
  ['trouble', 'Most trouble'],
] as const

/** Devices (admins): what everyone plays on, and how it went there in the last 30 days. */
export function Devices() {
  return (
    <AdminsOnly what="everyone’s activity">
      <Everyones />
    </AdminsOnly>
  )
}

function Everyones() {
  const devices = useQuery(activityDevicesQuery)
  const watching = useWatchingOn()
  const [order, setOrder] = useState<DeviceOrder>('last')
  if (devices.isPending) return <p className="mt-6 text-neutral-400">Loading…</p>
  if (devices.isError) return <Failed of={devices} />
  const { items } = devices.data
  if (!items.length) return <Nothing>Nothing played yet. A device shows here once a play on it lasts two minutes or reaches the credits.</Nothing>
  const playing = (e: DeviceEntry) => !!watching(devicesOn(e))
  const { used, idle } = splitDevices(items, playing)
  return (
    <div className="pt-5">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <p className="mr-auto text-[17px] font-semibold tracking-[-.01em]">{devicesLead(used)}</p>
        <Choice label="Order" options={ORDERS} value={order} onPick={setOrder} />
      </div>
      <div className="mt-[18px]">
        <DevicesTable people used={devicesInOrder(used, order, playing)} idle={idle} />
      </div>
      <p className="mt-3.5 max-w-[760px] text-[13px] text-neutral-400">A device is listed once it holds a viewing that History kept. Browsers of one kind that belong to one person share a line.</p>
      <TownsCredit rows={everyDevice(items)} />
    </div>
  )
}
